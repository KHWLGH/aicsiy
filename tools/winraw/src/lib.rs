use std::ffi::c_void;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::Path;
use std::ptr;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Arc, OnceLock};

use rawler::decoders::{FormatHint, RawDecodeParams, WellKnownIFD};
use rawler::formats::tiff::{Value as TiffValue, IFD};
use rawler::imgop::chromatic_adaption::{adapt_bradford, BRADFORD_ADAPTION, BRADFORD_ADAPTION_INVERSE};
use rawler::imgop::develop::{Intermediate, ProcessingStep, RawDevelop};
use rawler::imgop::matrix::{multiply, normalize, pseudo_inverse, transform_1d, IDENTITY_MATRIX_3};
use rawler::imgop::sensor::xtrans::markesteijn::XTransMarkesteijnDemosaic;
use rawler::imgop::sensor::{Demosaic, SensorType};
use rawler::imgop::srgb::srgb_apply_gamma;
use rawler::imgop::xyz::{Illuminant, SRGB_TO_XYZ_D65};
use rawler::imgop::{Dim2, Point, Rect};
use rawler::pixarray::PixF32;
use rawler::rawimage::RawPhotometricInterpretation;
use rawler::rawsource::RawSource;
use rawler::tags::DngTag;
use rawler::{RawImage, RawImageData, CFA};
use rayon::prelude::*;

const MAX_PIXELS: u64 = 128 * 1024 * 1024;
const ERR_CANCELLED: i32 = -100;
pub const RAW_QUALITY_MASK: u32 = 0x00FF;
pub const RAW_FLAG_DISABLE_AUTO_EXPOSURE: u32 = 1 << 8;
pub const RAW_FLAG_CHROMA_DENOISE: u32 = 1 << 9;
const MAX_HUE_SAT_HUE_DIVS: usize = 360;
const MAX_HUE_SAT_SAT_DIVS: usize = 256;
const MAX_HUE_SAT_VAL_DIVS: usize = 256;
const MAX_HUE_SAT_ENTRIES: usize = 2_000_000;
const MAX_TONE_CURVE_POINTS: usize = 32_768;
const TONE_CURVE_LUT_LEN: usize = 4097;
const SHOULDER_KNEE: f32 = 0.72;
const EXPOSURE_TARGET_P99: f32 = 0.90;
const EXPOSURE_MAX_GAIN: f32 = 2.60;
const FINE_MAX: f32 = 1.0 / 64.0;
const D65_XYZ: [f32; 3] = [0.95047, 1.0, 1.08883];
const D50_XYZ: [f32; 3] = [0.96422, 1.0, 0.82521];
const PROPHOTO_TO_XYZ_D50: [[f32; 3]; 3] = [
    [0.7976749, 0.1351917, 0.0313534],
    [0.2880402, 0.7118741, 0.0000857],
    [0.0000000, 0.0000000, 0.8252100],
];
const XYZ_D50_TO_PROPHOTO: [[f32; 3]; 3] = [
    [1.3459433, -0.2556075, -0.0511118],
    [-0.5445989, 1.5081673, 0.0205351],
    [0.0000000, 0.0000000, 1.2118128],
];
const XYZ_TO_SRGB_D65: [[f32; 3]; 3] = [
    [3.2404542, -1.5371385, -0.4985314],
    [-0.9692660, 1.8760108, 0.0415560],
    [0.0556434, -0.2040259, 1.0572252],
];
const XYZ_TO_P3_D65: [[f32; 3]; 3] = [
    [2.4934969, -0.9313836, -0.4027108],
    [-0.8294890, 1.7626641, 0.0236247],
    [0.0358458, -0.0761724, 0.9568845],
];
const XYZ_TO_ADOBERGB_D65: [[f32; 3]; 3] = [
    [2.0413690, -0.5649464, -0.3446944],
    [-0.9692660, 1.8760108, 0.0415560],
    [0.0134474, -0.1183897, 1.0154096],
];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum OutputGamut {
    Srgb = 0,
    DisplayP3 = 1,
    AdobeRgb = 2,
}

impl OutputGamut {
    #[inline(always)]
    fn from_u32(v: u32) -> Self {
        match v {
            1 => Self::DisplayP3,
            2 => Self::AdobeRgb,
            _ => Self::Srgb,
        }
    }

    #[inline(always)]
    fn xyz_to_gamut_d65(self) -> [[f32; 3]; 3] {
        match self {
            Self::Srgb => XYZ_TO_SRGB_D65,
            Self::DisplayP3 => XYZ_TO_P3_D65,
            Self::AdobeRgb => XYZ_TO_ADOBERGB_D65,
        }
    }
}

#[derive(Clone, Debug)]
struct DngGainMap {
    top: usize,
    left: usize,
    bottom: usize,
    right: usize,
    row_pitch: usize,
    col_pitch: usize,
    map_points_v: usize,
    map_points_h: usize,
    map_spacing_v: f64,
    map_spacing_h: f64,
    map_origin_v: f64,
    map_origin_h: f64,
    map_planes: usize,
    gains: Vec<f32>,
}

impl DngGainMap {
    #[inline(always)]
    fn gain_at(&self, rel_y: usize, rel_x: usize) -> f32 {
        if rel_y < self.top || rel_y >= self.bottom || rel_x < self.left || rel_x >= self.right {
            return 1.0;
        }
        let dy = rel_y - self.top;
        let dx = rel_x - self.left;
        if (self.row_pitch > 1 && dy % self.row_pitch != 0)
            || (self.col_pitch > 1 && dx % self.col_pitch != 0)
        {
            return 1.0;
        }
        let span_v = (self.bottom - self.top) as f64;
        let span_h = (self.right - self.left) as f64;
        let v_norm = dy as f64 / span_v;
        let h_norm = dx as f64 / span_h;
        let row_f = if self.map_spacing_v > 0.0 && self.map_points_v > 1 {
            ((v_norm - self.map_origin_v) / self.map_spacing_v)
                .clamp(0.0, (self.map_points_v - 1) as f64)
        } else {
            0.0
        };
        let col_f = if self.map_spacing_h > 0.0 && self.map_points_h > 1 {
            ((h_norm - self.map_origin_h) / self.map_spacing_h)
                .clamp(0.0, (self.map_points_h - 1) as f64)
        } else {
            0.0
        };
        let r0 = row_f.floor() as usize;
        let c0 = col_f.floor() as usize;
        let r1 = (r0 + 1).min(self.map_points_v - 1);
        let c1 = (c0 + 1).min(self.map_points_h - 1);
        let fr = (row_f - r0 as f64) as f32;
        let fc = (col_f - c0 as f64) as f32;
        let mp = self.map_planes;
        let stride = self.map_points_h * mp;
        let g00 = self.gains[r0 * stride + c0 * mp];
        let g01 = self.gains[r0 * stride + c1 * mp];
        let g10 = self.gains[r1 * stride + c0 * mp];
        let g11 = self.gains[r1 * stride + c1 * mp];
        let top_g = g00 + (g01 - g00) * fc;
        let bot_g = g10 + (g11 - g10) * fc;
        top_g + (bot_g - top_g) * fr
    }
}

fn parse_opcode_list2_gain_maps(bytes: &[u8]) -> Vec<DngGainMap> {
    let mut out = Vec::new();
    if bytes.len() < 4 {
        return out;
    }
    let count = u32::from_be_bytes([bytes[0], bytes[1], bytes[2], bytes[3]]) as usize;
    let count = count.min(256);
    let mut pos = 4usize;
    for _ in 0..count {
        if pos + 16 > bytes.len() {
            break;
        }
        let op_id = u32::from_be_bytes([bytes[pos], bytes[pos + 1], bytes[pos + 2], bytes[pos + 3]]);
        let param_len = u32::from_be_bytes([bytes[pos + 12], bytes[pos + 13], bytes[pos + 14], bytes[pos + 15]]) as usize;
        pos += 16;
        if pos.checked_add(param_len).map_or(true, |end| end > bytes.len()) {
            break;
        }
        let p = &bytes[pos..pos + param_len];
        pos += param_len;
        if op_id != 9 || p.len() < 76 {
            continue;
        }
        let ru32 = |o: usize| u32::from_be_bytes([p[o], p[o + 1], p[o + 2], p[o + 3]]) as usize;
        let rf64 = |o: usize| f64::from_be_bytes([p[o], p[o + 1], p[o + 2], p[o + 3], p[o + 4], p[o + 5], p[o + 6], p[o + 7]]);
        let top = ru32(0);
        let left = ru32(4);
        let bottom = ru32(8);
        let right = ru32(12);
        let plane = ru32(16);
        let planes = ru32(20);
        let row_pitch = ru32(24);
        let col_pitch = ru32(28);
        let map_points_v = ru32(32);
        let map_points_h = ru32(36);
        let map_spacing_v = rf64(40);
        let map_spacing_h = rf64(48);
        let map_origin_v = rf64(56);
        let map_origin_h = rf64(64);
        let map_planes = ru32(72);
        if top >= bottom
            || left >= right
            || plane != 0
            || planes == 0
            || row_pitch == 0
            || col_pitch == 0
            || map_points_v == 0
            || map_points_h == 0
            || map_points_v > 4096
            || map_points_h > 4096
            || map_planes == 0
            || map_planes > 4
            || !map_spacing_v.is_finite()
            || !map_spacing_h.is_finite()
            || !map_origin_v.is_finite()
            || !map_origin_h.is_finite()
        {
            continue;
        }
        let n_vals = match map_points_v
            .checked_mul(map_points_h)
            .and_then(|n| n.checked_mul(map_planes))
        {
            Some(n) => n,
            None => continue,
        };
        let need_bytes = match n_vals.checked_mul(4).and_then(|b| b.checked_add(76)) {
            Some(b) if b <= p.len() => b,
            _ => continue,
        };
        let _ = need_bytes;
        let mut gains = Vec::with_capacity(n_vals);
        let mut off = 76usize;
        for _ in 0..n_vals {
            let v = f32::from_be_bytes([p[off], p[off + 1], p[off + 2], p[off + 3]]);
            gains.push(if v.is_finite() && v > 0.0 { v.clamp(0.1, 16.0) } else { 1.0 });
            off += 4;
        }
        out.push(DngGainMap {
            top,
            left,
            bottom,
            right,
            row_pitch,
            col_pitch,
            map_points_v,
            map_points_h,
            map_spacing_v,
            map_spacing_h,
            map_origin_v,
            map_origin_h,
            map_planes,
            gains,
        });
    }
    out
}

#[inline(always)]
fn srgb_encode_ext(x: f32) -> f32 {
    if !x.is_finite() || x <= 0.0 {
        0.0
    } else if x <= 0.003_130_8 {
        12.92 * x
    } else if x <= 1.0 {
        1.055 * x.powf(1.0 / 2.4) - 0.055
    } else {
        1.0 + (x - 1.0) * (1.055 / 2.4)
    }
}

#[inline(always)]
fn srgb_decode_ext(y: f32) -> f32 {
    if !y.is_finite() || y <= 0.0 {
        0.0
    } else if y <= 0.040_45 {
        y * (1.0 / 12.92)
    } else if y <= 1.0 {
        ((y + 0.055) * (1.0 / 1.055)).powf(2.4)
    } else {
        1.0 + (y - 1.0) * (2.4 / 1.055)
    }
}

#[inline(always)]
fn rgb_to_hsv(r: f32, g: f32, b: f32) -> (f32, f32, f32) {
    let max_c = r.max(g).max(b);
    let min_c = r.min(g).min(b);
    let gap = max_c - min_c;
    if max_c <= 1e-7 || gap <= 1e-7 {
        return (0.0, 0.0, max_c.max(0.0));
    }
    let s = (gap / max_c).clamp(0.0, 1.0);
    let mut h = if r >= g && r >= b {
        (g - b) / gap
    } else if g >= r && g >= b {
        2.0 + (b - r) / gap
    } else {
        4.0 + (r - g) / gap
    };
    if h < 0.0 {
        h += 6.0;
    } else if h >= 6.0 {
        h -= 6.0;
    }
    (h, s, max_c)
}

#[inline(always)]
fn hsv_to_rgb(h: f32, s: f32, v: f32) -> (f32, f32, f32) {
    if s <= 1e-7 || v <= 0.0 {
        let vc = v.max(0.0);
        return (vc, vc, vc);
    }
    let h = h.rem_euclid(6.0);
    let sector = (h.floor() as i32).clamp(0, 5);
    let f = h - sector as f32;
    let p = v * (1.0 - s);
    let q = v * (1.0 - s * f);
    let t = v * (1.0 - s * (1.0 - f));
    match sector {
        0 => (v, t, p),
        1 => (q, v, p),
        2 => (p, v, t),
        3 => (p, q, v),
        4 => (t, p, v),
        _ => (v, p, q),
    }
}

#[derive(Clone, Debug)]
struct DngHueSatMapData {
    hue_divs: usize,
    sat_divs: usize,
    val_divs: usize,
    encoding: u32,
    data1: Vec<[f32; 3]>,
    data2: Option<Vec<[f32; 3]>>,
}

#[derive(Clone, Debug)]
struct ResolvedHueSatMap {
    hue_divs: usize,
    sat_divs: usize,
    val_divs: usize,
    srgb_encoding: bool,
    table: Vec<[f32; 3]>,
}

impl DngHueSatMapData {
    fn resolve(&self, weight2: f32) -> Option<ResolvedHueSatMap> {
        let expected = self
            .hue_divs
            .checked_mul(self.sat_divs)
            .and_then(|n| n.checked_mul(self.val_divs))?;
        if expected == 0 || self.data1.len() != expected {
            return None;
        }
        let table = match &self.data2 {
            Some(d2) if d2.len() == expected => {
                let w2 = weight2.clamp(0.0, 1.0);
                let w1 = 1.0 - w2;
                let mut blended = Vec::with_capacity(expected);
                for i in 0..expected {
                    let a = self.data1[i];
                    let b = d2[i];
                    blended.push([
                        a[0] * w1 + b[0] * w2,
                        a[1] * w1 + b[1] * w2,
                        a[2] * w1 + b[2] * w2,
                    ]);
                }
                blended
            }
            _ => self.data1.clone(),
        };
        let is_identity = table.iter().all(|e| {
            e[0].abs() < 1e-4 && (e[1] - 1.0).abs() < 1e-4 && (e[2] - 1.0).abs() < 1e-4
        });
        if is_identity {
            return None;
        }
        Some(ResolvedHueSatMap {
            hue_divs: self.hue_divs,
            sat_divs: self.sat_divs,
            val_divs: self.val_divs,
            srgb_encoding: self.encoding == 1,
            table,
        })
    }
}

impl ResolvedHueSatMap {
    #[inline(always)]
    fn lookup(&self, h: f32, s: f32, v: f32) -> [f32; 3] {
        let hd = self.hue_divs;
        let sd = self.sat_divs;
        let vd = self.val_divs;

        let (h0, h1, fh) = if hd <= 1 {
            (0usize, 0usize, 0.0f32)
        } else {
            let hs = (h * (1.0 / 6.0)) * hd as f32;
            let fl = hs.floor();
            let i0 = (fl as isize).rem_euclid(hd as isize) as usize;
            let i1 = (i0 + 1) % hd;
            (i0, i1, (hs - fl).clamp(0.0, 1.0))
        };
        let (s0, s1, fs) = if sd <= 1 {
            (0usize, 0usize, 0.0f32)
        } else {
            let ss = s.clamp(0.0, 1.0) * (sd - 1) as f32;
            let i0 = (ss.floor() as usize).min(sd - 1);
            let i1 = (i0 + 1).min(sd - 1);
            (i0, i1, (ss - i0 as f32).clamp(0.0, 1.0))
        };

        let lerp3 = |a: [f32; 3], b: [f32; 3], t: f32| -> [f32; 3] {
            [
                a[0] + (b[0] - a[0]) * t,
                a[1] + (b[1] - a[1]) * t,
                a[2] + (b[2] - a[2]) * t,
            ]
        };

        if vd <= 1 {
            let c00 = self.table[h0 * sd + s0];
            let c01 = self.table[h0 * sd + s1];
            let c10 = self.table[h1 * sd + s0];
            let c11 = self.table[h1 * sd + s1];
            let c0 = lerp3(c00, c01, fs);
            let c1 = lerp3(c10, c11, fs);
            return lerp3(c0, c1, fh);
        }

        let vs = v.clamp(0.0, 1.0) * (vd - 1) as f32;
        let v0 = (vs.floor() as usize).min(vd - 1);
        let v1 = (v0 + 1).min(vd - 1);
        let fv = (vs - v0 as f32).clamp(0.0, 1.0);
        let plane = hd * sd;
        let p0 = v0 * plane;
        let p1 = v1 * plane;

        let c000 = self.table[p0 + h0 * sd + s0];
        let c001 = self.table[p0 + h0 * sd + s1];
        let c010 = self.table[p0 + h1 * sd + s0];
        let c011 = self.table[p0 + h1 * sd + s1];
        let c0 = lerp3(lerp3(c000, c001, fs), lerp3(c010, c011, fs), fh);

        let c100 = self.table[p1 + h0 * sd + s0];
        let c101 = self.table[p1 + h0 * sd + s1];
        let c110 = self.table[p1 + h1 * sd + s0];
        let c111 = self.table[p1 + h1 * sd + s1];
        let c1 = lerp3(lerp3(c100, c101, fs), lerp3(c110, c111, fs), fh);

        lerp3(c0, c1, fv)
    }

    #[inline(always)]
    fn apply(&self, r: f32, g: f32, b: f32) -> (f32, f32, f32) {
        let mut rr = if r.is_finite() && r > 0.0 { r } else { 0.0 };
        let mut gg = if g.is_finite() && g > 0.0 { g } else { 0.0 };
        let mut bb = if b.is_finite() && b > 0.0 { b } else { 0.0 };
        if self.srgb_encoding {
            rr = srgb_encode_ext(rr);
            gg = srgb_encode_ext(gg);
            bb = srgb_encode_ext(bb);
        }
        let (h, s, v) = rgb_to_hsv(rr, gg, bb);
        let [dh_deg, sat_scale, val_scale] = self.lookup(h, s, v);
        let h_new = (h + dh_deg * (6.0 / 360.0)).rem_euclid(6.0);
        let s_new = (s * sat_scale).clamp(0.0, 1.0);
        let v_new = (v * val_scale).max(0.0);
        let (mut ro, mut go, mut bo) = hsv_to_rgb(h_new, s_new, v_new);
        if self.srgb_encoding {
            ro = srgb_decode_ext(ro);
            go = srgb_decode_ext(go);
            bo = srgb_decode_ext(bo);
        }
        (ro, go, bo)
    }
}

#[derive(Clone, Debug)]
struct DngToneCurve {
    lut: Vec<f32>,
}

impl DngToneCurve {
    fn from_pairs(pairs: &[f32]) -> Option<Self> {
        if pairs.len() < 4 || (pairs.len() & 1) != 0 || pairs.len() > MAX_TONE_CURVE_POINTS * 2 {
            return None;
        }
        let n = pairs.len() / 2;
        let mut xs = Vec::with_capacity(n);
        let mut ys = Vec::with_capacity(n);
        for i in 0..n {
            let x = pairs[i * 2];
            let y = pairs[i * 2 + 1];
            if !x.is_finite() || !y.is_finite() || x < -1e-3 || x > 1.0 + 1e-3 || y < -0.05 || y > 1.05 {
                return None;
            }
            if i > 0 && x <= xs[i - 1] + 1e-7 {
                return None;
            }
            xs.push(x.clamp(0.0, 1.0));
            ys.push(y.clamp(0.0, 1.0));
        }
        if xs[0] > 1e-3 || (xs[n - 1] - 1.0).abs() > 1e-3 {
            return None;
        }
        xs[0] = 0.0;
        xs[n - 1] = 1.0;

        let mut lut = vec![0.0f32; TONE_CURVE_LUT_LEN];
        if n == 2 {
            let y0 = ys[0];
            let y1 = ys[1];
            for (i, slot) in lut.iter_mut().enumerate() {
                let x = i as f32 / (TONE_CURVE_LUT_LEN - 1) as f32;
                *slot = (y0 + (y1 - y0) * x).clamp(0.0, 1.0);
            }
        } else {
            // Fritsch-Carlson / PCHIP monotone cubic Hermite spline
            let mut h = Vec::with_capacity(n - 1);
            let mut d = Vec::with_capacity(n - 1);
            for k in 0..(n - 1) {
                let hk = xs[k + 1] - xs[k];
                h.push(hk);
                d.push((ys[k + 1] - ys[k]) / hk);
            }
            let mut m = vec![0.0f32; n];
            for k in 1..(n - 1) {
                if d[k - 1] * d[k] > 0.0 {
                    let w1 = 2.0 * h[k] + h[k - 1];
                    let w2 = h[k] + 2.0 * h[k - 1];
                    m[k] = (w1 + w2) / (w1 / d[k - 1] + w2 / d[k]);
                } else {
                    m[k] = 0.0;
                }
            }
            // One-sided monotone endpoint slopes
            let mut m0 = ((2.0 * h[0] + h[1]) * d[0] - h[0] * d[1]) / (h[0] + h[1]);
            if d[0] == 0.0 || m0.signum() != d[0].signum() {
                m0 = 0.0;
            } else if m0.abs() > 3.0 * d[0].abs() {
                m0 = 3.0 * d[0];
            }
            m[0] = m0;

            let mut mn = ((2.0 * h[n - 2] + h[n - 3]) * d[n - 2] - h[n - 2] * d[n - 3]) / (h[n - 2] + h[n - 3]);
            if d[n - 2] == 0.0 || mn.signum() != d[n - 2].signum() {
                mn = 0.0;
            } else if mn.abs() > 3.0 * d[n - 2].abs() {
                mn = 3.0 * d[n - 2];
            }
            m[n - 1] = mn;

            // Fritsch-Carlson overshoot prevention
            for k in 0..(n - 1) {
                if d[k].abs() < 1e-12 {
                    m[k] = 0.0;
                    m[k + 1] = 0.0;
                } else {
                    let alpha = m[k] / d[k];
                    let beta = m[k + 1] / d[k];
                    let r2 = alpha * alpha + beta * beta;
                    if r2 > 9.0 {
                        let tau = 3.0 / r2.sqrt();
                        m[k] = tau * alpha * d[k];
                        m[k + 1] = tau * beta * d[k];
                    }
                }
            }

            let mut seg = 0usize;
            for (i, slot) in lut.iter_mut().enumerate() {
                let x = i as f32 / (TONE_CURVE_LUT_LEN - 1) as f32;
                while seg + 1 < n - 1 && x > xs[seg + 1] {
                    seg += 1;
                }
                let hk = h[seg];
                let t = ((x - xs[seg]) / hk).clamp(0.0, 1.0);
                let t2 = t * t;
                let t3 = t2 * t;
                let h00 = 2.0 * t3 - 3.0 * t2 + 1.0;
                let h10 = t3 - 2.0 * t2 + t;
                let h01 = -2.0 * t3 + 3.0 * t2;
                let h11 = t3 - t2;
                let y = h00 * ys[seg] + h10 * hk * m[seg] + h01 * ys[seg + 1] + h11 * hk * m[seg + 1];
                *slot = y.clamp(0.0, 1.0);
            }
        }

        let max_dev = lut
            .iter()
            .enumerate()
            .map(|(i, &y)| (y - i as f32 / (TONE_CURVE_LUT_LEN - 1) as f32).abs())
            .fold(0.0f32, f32::max);
        if max_dev < 1e-3 {
            return None;
        }
        Some(Self { lut })
    }

    #[inline(always)]
    fn eval(&self, x: f32) -> f32 {
        if !x.is_finite() || x <= 0.0 {
            return self.lut[0];
        }
        if x >= 1.0 {
            return self.lut[TONE_CURVE_LUT_LEN - 1];
        }
        let pos = x * (TONE_CURVE_LUT_LEN - 1) as f32;
        let idx = (pos as usize).min(TONE_CURVE_LUT_LEN - 2);
        let frac = pos - idx as f32;
        let a = self.lut[idx];
        let b = self.lut[idx + 1];
        a + (b - a) * frac
    }

    /// Hue-preserving RGB tone curve evaluation (Adobe DNG SDK style):
    /// applies the 1D curve to min and max channels and linearly preserves the mid channel ratio.
    #[inline(always)]
    fn apply_rgb(&self, r: f32, g: f32, b: f32) -> (f32, f32, f32) {
        let mut c = [r.clamp(0.0, 1.0), g.clamp(0.0, 1.0), b.clamp(0.0, 1.0)];
        let mut idx = [0usize, 1, 2];
        if c[idx[0]] > c[idx[1]] {
            idx.swap(0, 1);
        }
        if c[idx[1]] > c[idx[2]] {
            idx.swap(1, 2);
        }
        if c[idx[0]] > c[idx[1]] {
            idx.swap(0, 1);
        }
        let lo = c[idx[0]];
        let mid = c[idx[1]];
        let hi = c[idx[2]];
        let lo_out = self.eval(lo);
        let hi_out = self.eval(hi);
        let mid_out = if hi > lo + 1e-7 {
            lo_out + (hi_out - lo_out) * ((mid - lo) / (hi - lo))
        } else {
            lo_out
        };
        c[idx[0]] = lo_out;
        c[idx[1]] = mid_out;
        c[idx[2]] = hi_out;
        (c[0], c[1], c[2])
    }
}

struct ColorRenderPlan<'a> {
    m_post: [[f32; 3]; 3],
    hue_sat: Option<ResolvedHueSatMap>,
    m_to_prophoto: [[f32; 3]; 3],
    m_gamut_to_prophoto: [[f32; 3]; 3],
    m_prophoto_to_gamut: [[f32; 3]; 3],
    tone_curve: Option<&'a DngToneCurve>,
}

impl<'a> ColorRenderPlan<'a> {
    fn new(
        m_post_scaled: [[f32; 3]; 3],
        gamut: OutputGamut,
        calib: &'a DngColorCalib,
        hue_sat_weight2: f32,
    ) -> Self {
        let hue_sat = calib
            .hue_sat_map
            .as_ref()
            .and_then(|hsm| hsm.resolve(hue_sat_weight2));
        let (m_to_prophoto, m_gamut_to_prophoto, m_prophoto_to_gamut) = if hue_sat.is_some() {
            let xyz_to_gamut = gamut.xyz_to_gamut_d65();
            let gamut_to_xyz = invert_3x3(&xyz_to_gamut).unwrap_or(IDENTITY_MATRIX_3);
            let d65_to_d50 = bradford_adapt_xyz(&D65_XYZ, &D50_XYZ);
            let d50_to_d65 = bradford_adapt_xyz(&D50_XYZ, &D65_XYZ);
            let g2p = mul_3x3(&XYZ_D50_TO_PROPHOTO, &mul_3x3(&d65_to_d50, &gamut_to_xyz));
            let p2g = mul_3x3(&xyz_to_gamut, &mul_3x3(&d50_to_d65, &PROPHOTO_TO_XYZ_D50));
            (mul_3x3(&g2p, &m_post_scaled), g2p, p2g)
        } else {
            (IDENTITY_MATRIX_3, IDENTITY_MATRIX_3, IDENTITY_MATRIX_3)
        };
        Self {
            m_post: m_post_scaled,
            hue_sat,
            m_to_prophoto,
            m_gamut_to_prophoto,
            m_prophoto_to_gamut,
            tone_curve: calib.tone_curve.as_ref(),
        }
    }

    #[inline(always)]
    fn is_fast_path(&self) -> bool {
        self.hue_sat.is_none() && self.tone_curve.is_none()
    }

    #[inline(always)]
    fn map_cam_wb_to_tonemapped(&self, r: f32, g: f32, b: f32) -> (f32, f32, f32) {
        let (sr, sg, sb) = if let Some(ref hsm) = self.hue_sat {
            let m = &self.m_to_prophoto;
            let pr = m[0][0] * r + m[0][1] * g + m[0][2] * b;
            let pg = m[1][0] * r + m[1][1] * g + m[1][2] * b;
            let pb = m[2][0] * r + m[2][1] * g + m[2][2] * b;
            let (ar, ag, ab) = hsm.apply(pr, pg, pb);
            let p2g = &self.m_prophoto_to_gamut;
            (
                p2g[0][0] * ar + p2g[0][1] * ag + p2g[0][2] * ab,
                p2g[1][0] * ar + p2g[1][1] * ag + p2g[1][2] * ab,
                p2g[2][0] * ar + p2g[2][1] * ag + p2g[2][2] * ab,
            )
        } else {
            let m = &self.m_post;
            (
                m[0][0] * r + m[0][1] * g + m[0][2] * b,
                m[1][0] * r + m[1][1] * g + m[1][2] * b,
                m[2][0] * r + m[2][1] * g + m[2][2] * b,
            )
        };
        let (mut or, mut og, mut ob) = shoulder_rgb_linear(sr, sg, sb).unwrap_or((1.0, 1.0, 1.0));
        if let Some(tc) = self.tone_curve {
            (or, og, ob) = tc.apply_rgb(or, og, ob);
        }
        (or, og, ob)
    }

    #[inline(always)]
    fn map_gamut_linear_to_tonemapped(&self, sr: f32, sg: f32, sb: f32) -> (f32, f32, f32) {
        let (sr, sg, sb) = if let Some(ref hsm) = self.hue_sat {
            let g2p = &self.m_gamut_to_prophoto;
            let pr = g2p[0][0] * sr + g2p[0][1] * sg + g2p[0][2] * sb;
            let pg = g2p[1][0] * sr + g2p[1][1] * sg + g2p[1][2] * sb;
            let pb = g2p[2][0] * sr + g2p[2][1] * sg + g2p[2][2] * sb;
            let (ar, ag, ab) = hsm.apply(pr, pg, pb);
            let p2g = &self.m_prophoto_to_gamut;
            (
                p2g[0][0] * ar + p2g[0][1] * ag + p2g[0][2] * ab,
                p2g[1][0] * ar + p2g[1][1] * ag + p2g[1][2] * ab,
                p2g[2][0] * ar + p2g[2][1] * ag + p2g[2][2] * ab,
            )
        } else {
            (sr, sg, sb)
        };
        let (mut or, mut og, mut ob) = shoulder_rgb_linear(sr, sg, sb).unwrap_or((1.0, 1.0, 1.0));
        if let Some(tc) = self.tone_curve {
            (or, og, ob) = tc.apply_rgb(or, og, ob);
        }
        (or, og, ob)
    }
}

#[derive(Clone, Debug)]
struct DngColorCalib {
    illu1: Option<Illuminant>,
    illu2: Option<Illuminant>,
    cm1: Option<[[f32; 3]; 3]>,
    cm2: Option<[[f32; 3]; 3]>,
    cc1: Option<[[f32; 3]; 3]>,
    cc2: Option<[[f32; 3]; 3]>,
    fm1: Option<[[f32; 3]; 3]>,
    fm2: Option<[[f32; 3]; 3]>,
    analog_balance: [f32; 3],
    baseline_exposure: Option<f32>,
    gain_maps: Vec<DngGainMap>,
    hue_sat_map: Option<DngHueSatMapData>,
    tone_curve: Option<DngToneCurve>,
}

impl Default for DngColorCalib {
    fn default() -> Self {
        Self {
            illu1: None,
            illu2: None,
            cm1: None,
            cm2: None,
            cc1: None,
            cc2: None,
            fm1: None,
            fm2: None,
            analog_balance: [1.0, 1.0, 1.0],
            baseline_exposure: None,
            gain_maps: Vec::new(),
            hue_sat_map: None,
            tone_curve: None,
        }
    }
}

#[repr(C)]
pub struct AicsiyRawOutput {
    pub pixels: *mut u8,
    pub pixels_len: usize,
    pub width: u32,
    pub height: u32,
    pub orig_width: u32,
    pub orig_height: u32,
    pub orientation: u32,
    pub err_code: i32,
}

impl Default for AicsiyRawOutput {
    fn default() -> Self {
        Self {
            pixels: ptr::null_mut(),
            pixels_len: 0,
            width: 0,
            height: 0,
            orig_width: 0,
            orig_height: 0,
            orientation: 1,
            err_code: 0,
        }
    }
}

#[repr(C)]
pub struct AicsiyRawMeta {
    pub width: u32,
    pub height: u32,
    pub orig_width: u32,
    pub orig_height: u32,
    pub orientation: u32,
    pub err_code: i32,
}

impl Default for AicsiyRawMeta {
    fn default() -> Self {
        Self {
            width: 0,
            height: 0,
            orig_width: 0,
            orig_height: 0,
            orientation: 1,
            err_code: 0,
        }
    }
}

struct PreparedRaw {
    raw: RawImage,
    calib: DngColorCalib,
    half_size: bool,
    bayer_fast: bool,
    fuji_bayer_fast: bool,
    xtrans_fast: bool,
    fuji_rot_dim: (usize, usize),
    fuji_crop: Rect,
    fuji_extra_rotate: bool,
    roi: Rect,
    out_w: u32,
    out_h: u32,
    orig_w: u32,
    orig_h: u32,
    orient_code: u16,
    pre_inter: Option<Intermediate>,
    disable_auto_exposure: bool,
    chroma_denoise: bool,
}

impl PreparedRaw {
    fn dims_for(&self, half_size: bool) -> (u32, u32) {
        let (un_orig_w, un_orig_h) = if self.orient_code >= 5 {
            (self.orig_h as usize, self.orig_w as usize)
        } else {
            (self.orig_w as usize, self.orig_h as usize)
        };
        let (un_w, un_h) = if half_size && un_orig_w >= 4 && un_orig_h >= 4 {
            (un_orig_w / 2, un_orig_h / 2)
        } else {
            (un_orig_w, un_orig_h)
        };
        if self.orient_code >= 5 {
            (un_h as u32, un_w as u32)
        } else {
            (un_w as u32, un_h as u32)
        }
    }
}

#[derive(Clone, Copy)]
struct CancelToken(*const AtomicU32);
unsafe impl Send for CancelToken {}
unsafe impl Sync for CancelToken {}

impl CancelToken {
    #[inline(always)]
    fn none() -> Self {
        Self(ptr::null())
    }

    #[inline(always)]
    fn from_ptr(p: *const AtomicU32) -> Self {
        Self(p)
    }

    #[inline(always)]
    fn is_cancelled(self) -> bool {
        if self.0.is_null() {
            false
        } else {
            unsafe { (*self.0).load(Ordering::Relaxed) != 0 }
        }
    }
}

fn read_ifd_matrix3(ifd: &IFD, tag: DngTag) -> Option<[[f32; 3]; 3]> {
    let entry = ifd.get_entry(tag)?;
    if entry.count() != 9 {
        return None;
    }
    let mut m = [[0.0f32; 3]; 3];
    for r in 0..3 {
        for c in 0..3 {
            let v = entry.force_f32(r * 3 + c);
            if !v.is_finite() {
                return None;
            }
            m[r][c] = v;
        }
    }
    Some(m)
}

fn read_ifd_illuminant(ifd: &IFD, tag: DngTag) -> Option<Illuminant> {
    let entry = ifd.get_entry(tag)?;
    if entry.count() == 0 {
        return None;
    }
    Illuminant::try_from(entry.force_u16(0)).ok()
}

fn read_ifd_f32_vec(entry: &rawler::formats::tiff::Entry, max_len: usize) -> Option<Vec<f32>> {
    let n = entry.count() as usize;
    if n == 0 || n > max_len {
        return None;
    }
    let out: Vec<f32> = match &entry.value {
        TiffValue::Float(v) => v.clone(),
        TiffValue::Double(v) => v.iter().map(|&x| x as f32).collect(),
        TiffValue::Rational(v) => v
            .iter()
            .map(|r| if r.d != 0 { r.n as f32 / r.d as f32 } else { f32::NAN })
            .collect(),
        TiffValue::SRational(v) => v
            .iter()
            .map(|r| if r.d != 0 { r.n as f32 / r.d as f32 } else { f32::NAN })
            .collect(),
        _ => return None,
    };
    if out.len() != n || !out.iter().all(|v| v.is_finite()) {
        return None;
    }
    Some(out)
}

fn parse_hue_sat_triples(raw_floats: &[f32], expected_entries: usize) -> Option<Vec<[f32; 3]>> {
    let expected_floats = expected_entries.checked_mul(3)?;
    if raw_floats.len() != expected_floats {
        return None;
    }
    let mut out = Vec::with_capacity(expected_entries);
    for chunk in raw_floats.chunks_exact(3) {
        let dh = chunk[0];
        let ds = chunk[1];
        let dv = chunk[2];
        if !dh.is_finite() || !ds.is_finite() || !dv.is_finite() || ds < 0.0 || dv < 0.0 {
            return None;
        }
        out.push([dh.clamp(-360.0, 360.0), ds.clamp(0.0, 4.0), dv.clamp(0.0, 4.0)]);
    }
    Some(out)
}

fn read_dng_hue_sat_map_from_ifds(root: Option<&IFD>, raw: Option<&IFD>) -> Option<DngHueSatMapData> {
    let get_entry = |t: DngTag| {
        root.and_then(|i| i.get_entry(t))
            .or_else(|| raw.and_then(|i| i.get_entry(t)))
    };
    let dims_entry = get_entry(DngTag::ProfileHueSatMapDims)?;
    if dims_entry.count() != 3 {
        return None;
    }
    let hue_divs = dims_entry.value.get_u32(0).ok()?? as usize;
    let sat_divs = dims_entry.value.get_u32(1).ok()?? as usize;
    let val_divs = dims_entry.value.get_u32(2).ok()?? as usize;
    if hue_divs == 0
        || sat_divs == 0
        || val_divs == 0
        || hue_divs > MAX_HUE_SAT_HUE_DIVS
        || sat_divs > MAX_HUE_SAT_SAT_DIVS
        || val_divs > MAX_HUE_SAT_VAL_DIVS
    {
        return None;
    }
    let entries = hue_divs.checked_mul(sat_divs)?.checked_mul(val_divs)?;
    if entries > MAX_HUE_SAT_ENTRIES {
        return None;
    }
    let expected_floats = entries.checked_mul(3)?;

    let encoding = match get_entry(DngTag::ProfileHueSatMapEncoding) {
        Some(e) if e.count() >= 1 => match e.value.get_u32(0).ok().flatten() {
            Some(v @ (0 | 1)) => v,
            _ => return None,
        },
        _ => 0,
    };

    let d1_entry = get_entry(DngTag::ProfileHueSatMapData1)?;
    if d1_entry.count() as usize != expected_floats {
        return None;
    }
    let d1_raw = read_ifd_f32_vec(d1_entry, expected_floats)?;
    let data1 = parse_hue_sat_triples(&d1_raw, entries)?;

    let data2 = get_entry(DngTag::ProfileHueSatMapData2)
        .filter(|e| e.count() as usize == expected_floats)
        .and_then(|e| read_ifd_f32_vec(e, expected_floats))
        .and_then(|raw_f| parse_hue_sat_triples(&raw_f, entries));

    Some(DngHueSatMapData {
        hue_divs,
        sat_divs,
        val_divs,
        encoding,
        data1,
        data2,
    })
}

fn read_dng_calib_from_ifds(root: Option<&IFD>, raw: Option<&IFD>) -> DngColorCalib {
    let mut cal = DngColorCalib::default();
    let get_illu = |t: DngTag| root.and_then(|i| read_ifd_illuminant(i, t)).or_else(|| raw.and_then(|i| read_ifd_illuminant(i, t)));
    let get_mat = |t: DngTag| root.and_then(|i| read_ifd_matrix3(i, t)).or_else(|| raw.and_then(|i| read_ifd_matrix3(i, t)));
    cal.illu1 = get_illu(DngTag::CalibrationIlluminant1);
    cal.illu2 = get_illu(DngTag::CalibrationIlluminant2);
    cal.cm1 = get_mat(DngTag::ColorMatrix1);
    cal.cm2 = get_mat(DngTag::ColorMatrix2);
    cal.cc1 = get_mat(DngTag::CameraCalibration1);
    cal.cc2 = get_mat(DngTag::CameraCalibration2);
    cal.fm1 = get_mat(DngTag::ForwardMatrix1);
    cal.fm2 = get_mat(DngTag::ForwardMatrix2);
    if let Some(entry) = root.and_then(|i| i.get_entry(DngTag::AnalogBalance)).or_else(|| raw.and_then(|i| i.get_entry(DngTag::AnalogBalance))) {
        if entry.count() >= 3 {
            let a0 = entry.force_f32(0);
            let a1 = entry.force_f32(1);
            let a2 = entry.force_f32(2);
            if a0.is_finite() && a1.is_finite() && a2.is_finite() && a0 > 0.0 && a1 > 0.0 && a2 > 0.0 {
                cal.analog_balance = [a0, a1, a2];
            }
        }
    }
    if let Some(entry) = root.and_then(|i| i.get_entry(DngTag::BaselineExposure)).or_else(|| raw.and_then(|i| i.get_entry(DngTag::BaselineExposure))) {
        if entry.count() >= 1 {
            let ev = entry.force_f32(0);
            if ev.is_finite() {
                cal.baseline_exposure = Some(ev);
            }
        }
    }
    if let Some(entry) = raw
        .and_then(|i| i.get_entry(DngTag::OpcodeList2))
        .or_else(|| root.and_then(|i| i.get_entry(DngTag::OpcodeList2)))
    {
        let raw_bytes: Option<&[u8]> = match &entry.value {
            TiffValue::Undefined(v) | TiffValue::Byte(v) | TiffValue::Unknown(_, v) => Some(v.as_slice()),
            _ => None,
        };
        if let Some(b) = raw_bytes {
            cal.gain_maps = parse_opcode_list2_gain_maps(b);
        }
    }
    cal.hue_sat_map = read_dng_hue_sat_map_from_ifds(root, raw);
    if let Some(entry) = root
        .and_then(|i| i.get_entry(DngTag::ProfileToneCurve))
        .or_else(|| raw.and_then(|i| i.get_entry(DngTag::ProfileToneCurve)))
    {
        if let Some(pairs) = read_ifd_f32_vec(entry, MAX_TONE_CURVE_POINTS * 2) {
            cal.tone_curve = DngToneCurve::from_pairs(&pairs);
        }
    }
    cal
}

fn decode_raw_with_calib(source: &RawSource) -> Result<(RawImage, DngColorCalib), i32> {
    let decoder = rawler::get_decoder(source).map_err(|_| -4)?;
    let raw = decoder
        .raw_image(source, &RawDecodeParams::default(), false)
        .map_err(|_| -4)?;
    let calib = if decoder.format_hint() == FormatHint::DNG {
        let root_ifd = decoder
            .ifd(WellKnownIFD::Root)
            .ok()
            .flatten()
            .or_else(|| decoder.ifd(WellKnownIFD::VirtualDngRootTags).ok().flatten());
        let raw_ifd = decoder
            .ifd(WellKnownIFD::Raw)
            .ok()
            .flatten()
            .or_else(|| decoder.ifd(WellKnownIFD::VirtualDngRawTags).ok().flatten());
        read_dng_calib_from_ifds(root_ifd.as_deref(), raw_ifd.as_deref())
    } else {
        DngColorCalib::default()
    };
    Ok((raw, calib))
}

#[cfg(target_arch = "x86_64")]
#[inline(always)]
fn has_avx2_fma() -> bool {
    static HAS: OnceLock<bool> = OnceLock::new();
    *HAS.get_or_init(|| {
        std::arch::is_x86_feature_detected!("avx2")
            && std::arch::is_x86_feature_detected!("fma")
    })
}

#[no_mangle]
pub extern "C" fn aicsiy_raw_abi_version() -> u32 {
    4
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_open_file_v4(
    path_utf8: *const u8,
    path_len: usize,
    cancel_flag: *const AtomicU32,
    out_meta: *mut AicsiyRawMeta,
) -> *mut c_void {
    if out_meta.is_null() {
        return ptr::null_mut();
    }
    *out_meta = AicsiyRawMeta::default();
    let cancel = CancelToken::from_ptr(cancel_flag);
    if cancel.is_cancelled() {
        (*out_meta).err_code = ERR_CANCELLED;
        return ptr::null_mut();
    }
    if path_utf8.is_null() || path_len == 0 {
        (*out_meta).err_code = -2;
        return ptr::null_mut();
    }
    let slice = std::slice::from_raw_parts(path_utf8, path_len);
    let path_str = match std::str::from_utf8(slice) {
        Ok(s) => s,
        Err(_) => {
            (*out_meta).err_code = -2;
            return ptr::null_mut();
        }
    };
    let res = catch_unwind(AssertUnwindSafe(|| {
        if cancel.is_cancelled() {
            return Err(ERR_CANCELLED);
        }
        let p = Path::new(path_str);
        let source = RawSource::new(p)
            .or_else(|_| std::fs::read(p).map(|v| RawSource::new_from_shared_vec(Arc::new(v))))
            .map_err(|_| -3)?;
        if cancel.is_cancelled() {
            return Err(ERR_CANCELLED);
        }
        let (raw, calib) = decode_raw_with_calib(&source)?;
        drop(source);
        if cancel.is_cancelled() {
            return Err(ERR_CANCELLED);
        }
        prepare_raw(raw, calib, false)
    }));
    finish_open(res, out_meta)
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_open_bytes_v4(
    data: *const u8,
    len: usize,
    cancel_flag: *const AtomicU32,
    out_meta: *mut AicsiyRawMeta,
) -> *mut c_void {
    if out_meta.is_null() {
        return ptr::null_mut();
    }
    *out_meta = AicsiyRawMeta::default();
    let cancel = CancelToken::from_ptr(cancel_flag);
    if cancel.is_cancelled() {
        (*out_meta).err_code = ERR_CANCELLED;
        return ptr::null_mut();
    }
    if data.is_null() || len < 16 {
        (*out_meta).err_code = -2;
        return ptr::null_mut();
    }
    let slice = std::slice::from_raw_parts(data, len);
    let res = catch_unwind(AssertUnwindSafe(|| {
        if cancel.is_cancelled() {
            return Err(ERR_CANCELLED);
        }
        let source = RawSource::new_from_slice(slice);
        let (raw, calib) = decode_raw_with_calib(&source)?;
        drop(source);
        if cancel.is_cancelled() {
            return Err(ERR_CANCELLED);
        }
        prepare_raw(raw, calib, false)
    }));
    finish_open(res, out_meta)
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_query_dims(
    handle: *const c_void,
    half_size: u8,
    out_meta: *mut AicsiyRawMeta,
) -> i32 {
    if handle.is_null() || out_meta.is_null() {
        return -1;
    }
    let prep = &*(handle as *const PreparedRaw);
    let (w, h) = prep.dims_for(half_size != 0);
    *out_meta = AicsiyRawMeta {
        width: w,
        height: h,
        orig_width: prep.orig_w,
        orig_height: prep.orig_h,
        orientation: 1,
        err_code: 0,
    };
    0
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_demosaic_v4(
    handle: *mut c_void,
    half_size: u8,
    gamut: u32,
    bits: u32,
    quality: u32,
    cancel_flag: *const AtomicU32,
    dst: *mut u8,
    dst_len: usize,
) -> i32 {
    if handle.is_null() || dst.is_null() {
        return -1;
    }
    let cancel = CancelToken::from_ptr(cancel_flag);
    if cancel.is_cancelled() {
        return ERR_CANCELLED;
    }
    let prep = &mut *(handle as *mut PreparedRaw);
    let half = half_size != 0;
    let (w, h) = prep.dims_for(half);
    let bpp = if bits == 16 { 8usize } else { 4usize };
    let need = (w as usize)
        .checked_mul(h as usize)
        .and_then(|n| n.checked_mul(bpp));
    let need = match need {
        Some(n) if n > 0 && dst_len >= n => n,
        _ => return -6,
    };
    let out_slice = std::slice::from_raw_parts_mut(dst, need);
    let g = OutputGamut::from_u32(gamut);
    let res = catch_unwind(AssertUnwindSafe(|| {
        if bpp == 8 {
            demosaic_prepared_with_opts::<8, _>(prep, half, g, lut16_for_gamut(g), quality, cancel, out_slice)
        } else {
            demosaic_prepared_with_opts::<4, _>(prep, half, g, lut_for_gamut(g), quality, cancel, out_slice)
        }
    }));
    match res {
        Ok(Ok(())) => 0,
        Ok(Err(code)) => code,
        Err(_) => -99,
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_set_disable_auto_exposure(
    handle: *mut c_void,
    disable: u8,
) -> i32 {
    if handle.is_null() {
        return -1;
    }
    let prep = &mut *(handle as *mut PreparedRaw);
    prep.disable_auto_exposure = disable != 0;
    0
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_set_chroma_denoise(
    handle: *mut c_void,
    enable: u8,
) -> i32 {
    if handle.is_null() {
        return -1;
    }
    let prep = &mut *(handle as *mut PreparedRaw);
    prep.chroma_denoise = enable != 0;
    0
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_open_file(
    path_utf8: *const u8,
    path_len: usize,
    half_size: u8,
    out_meta: *mut AicsiyRawMeta,
) -> *mut c_void {
    if out_meta.is_null() {
        return ptr::null_mut();
    }
    *out_meta = AicsiyRawMeta::default();
    if path_utf8.is_null() || path_len == 0 {
        (*out_meta).err_code = -2;
        return ptr::null_mut();
    }
    let slice = std::slice::from_raw_parts(path_utf8, path_len);
    let path_str = match std::str::from_utf8(slice) {
        Ok(s) => s,
        Err(_) => {
            (*out_meta).err_code = -2;
            return ptr::null_mut();
        }
    };
    let res = catch_unwind(AssertUnwindSafe(|| {
        let p = Path::new(path_str);
        // Open via OS mmap and drop RawSource immediately after decode so Windows never locks the file.
        let source = RawSource::new(p)
            .or_else(|_| std::fs::read(p).map(|v| RawSource::new_from_shared_vec(Arc::new(v))))
            .map_err(|_| -3)?;
        let (raw, calib) = decode_raw_with_calib(&source)?;
        drop(source);
        prepare_raw(raw, calib, half_size != 0)
    }));
    finish_open(res, out_meta)
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_open_bytes(
    data: *const u8,
    len: usize,
    half_size: u8,
    out_meta: *mut AicsiyRawMeta,
) -> *mut c_void {
    if out_meta.is_null() {
        return ptr::null_mut();
    }
    *out_meta = AicsiyRawMeta::default();
    if data.is_null() || len < 16 {
        (*out_meta).err_code = -2;
        return ptr::null_mut();
    }
    let slice = std::slice::from_raw_parts(data, len);
    let res = catch_unwind(AssertUnwindSafe(|| {
        let source = RawSource::new_from_slice(slice);
        let (raw, calib) = decode_raw_with_calib(&source)?;
        drop(source);
        prepare_raw(raw, calib, half_size != 0)
    }));
    finish_open(res, out_meta)
}

unsafe fn finish_open(
    res: std::thread::Result<Result<PreparedRaw, i32>>,
    out_meta: *mut AicsiyRawMeta,
) -> *mut c_void {
    match res {
        Ok(Ok(prep)) => {
            *out_meta = AicsiyRawMeta {
                width: prep.out_w,
                height: prep.out_h,
                orig_width: prep.orig_w,
                orig_height: prep.orig_h,
                orientation: 1,
                err_code: 0,
            };
            Box::into_raw(Box::new(prep)) as *mut c_void
        }
        Ok(Err(code)) => {
            (*out_meta).err_code = code;
            ptr::null_mut()
        }
        Err(_) => {
            (*out_meta).err_code = -99;
            ptr::null_mut()
        }
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_demosaic_into(
    handle: *mut c_void,
    dst: *mut u8,
    dst_len: usize,
) -> i32 {
    aicsiy_raw_demosaic_into_gamut(handle, dst, dst_len, OutputGamut::Srgb as u32)
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_demosaic_into_gamut(
    handle: *mut c_void,
    dst: *mut u8,
    dst_len: usize,
    gamut: u32,
) -> i32 {
    if handle.is_null() || dst.is_null() {
        return -1;
    }
    let prep = &mut *(handle as *mut PreparedRaw);
    let need = (prep.out_w as usize)
        .checked_mul(prep.out_h as usize)
        .and_then(|n| n.checked_mul(4));
    let need = match need {
        Some(n) if n > 0 && dst_len >= n => n,
        _ => return -6,
    };
    let out_slice = std::slice::from_raw_parts_mut(dst, need);
    let g = OutputGamut::from_u32(gamut);
    let res = catch_unwind(AssertUnwindSafe(|| {
        demosaic_prepared_into::<4, _>(prep, g, lut_for_gamut(g), out_slice)
    }));
    match res {
        Ok(Ok(())) => 0,
        Ok(Err(code)) => code,
        Err(_) => -99,
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_demosaic_16_into(
    handle: *mut c_void,
    dst: *mut u8,
    dst_len: usize,
    gamut: u32,
) -> i32 {
    if handle.is_null() || dst.is_null() {
        return -1;
    }
    let prep = &mut *(handle as *mut PreparedRaw);
    let need = (prep.out_w as usize)
        .checked_mul(prep.out_h as usize)
        .and_then(|n| n.checked_mul(8));
    let need = match need {
        Some(n) if n > 0 && dst_len >= n => n,
        _ => return -6,
    };
    let out_slice = std::slice::from_raw_parts_mut(dst, need);
    let g = OutputGamut::from_u32(gamut);
    let res = catch_unwind(AssertUnwindSafe(|| {
        demosaic_prepared_into::<8, _>(prep, g, lut16_for_gamut(g), out_slice)
    }));
    match res {
        Ok(Ok(())) => 0,
        Ok(Err(code)) => code,
        Err(_) => -99,
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_close(handle: *mut c_void) {
    if !handle.is_null() {
        drop(Box::from_raw(handle as *mut PreparedRaw));
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_decode(
    data: *const u8,
    len: usize,
    half_size: u8,
    out: *mut AicsiyRawOutput,
) -> i32 {
    if out.is_null() {
        return -1;
    }
    *out = AicsiyRawOutput::default();
    if data.is_null() || len == 0 {
        (*out).err_code = -2;
        return -2;
    }
    let slice = std::slice::from_raw_parts(data, len);
    let res = catch_unwind(AssertUnwindSafe(|| {
        let source = RawSource::new_from_slice(slice);
        let (raw, calib) = decode_raw_with_calib(&source)?;
        drop(source);
        let mut prep = prepare_raw(raw, calib, half_size != 0)?;
        let need = (prep.out_w as usize)
            .checked_mul(prep.out_h as usize)
            .and_then(|n| n.checked_mul(4))
            .ok_or(-5)?;
        let mut buf = vec![0u8; need];
        demosaic_prepared_into::<4, _>(&mut prep, OutputGamut::Srgb, srgb_lut(), &mut buf)?;
        Ok((buf, prep.out_w, prep.out_h, prep.orig_w, prep.orig_h))
    }));
    match res {
        Ok(Ok((buf, w, h, ow, oh))) => {
            let boxed: Box<[u8]> = buf.into_boxed_slice();
            let plen = boxed.len();
            let pptr = Box::into_raw(boxed) as *mut u8;
            *out = AicsiyRawOutput {
                pixels: pptr,
                pixels_len: plen,
                width: w,
                height: h,
                orig_width: ow,
                orig_height: oh,
                orientation: 1,
                err_code: 0,
            };
            0
        }
        Ok(Err(code)) => {
            (*out).err_code = code;
            code
        }
        Err(_) => {
            (*out).err_code = -99;
            -99
        }
    }
}

#[no_mangle]
pub unsafe extern "C" fn aicsiy_raw_free(pixels: *mut u8, pixels_len: usize) {
    if pixels.is_null() || pixels_len == 0 {
        return;
    }
    let slice_ptr = ptr::slice_from_raw_parts_mut(pixels, pixels_len);
    drop(Box::from_raw(slice_ptr));
}

struct TransferLut {
    fine: [u8; 1025],
    coarse: [u8; 4097],
}

impl TransferLut {
    fn new(encode_fn: fn(f32) -> f32) -> Self {
        let mut fine = [0u8; 1025];
        for (i, slot) in fine.iter_mut().enumerate() {
            let v = encode_fn(i as f32 / 65536.0).clamp(0.0, 1.0);
            *slot = (v * 255.0 + 0.5) as u8;
        }
        let mut coarse = [0u8; 4097];
        for (i, slot) in coarse.iter_mut().enumerate() {
            let v = encode_fn(i as f32 / 4096.0).clamp(0.0, 1.0);
            *slot = (v * 255.0 + 0.5) as u8;
        }
        Self { fine, coarse }
    }

    #[inline(always)]
    fn encode(&self, v: f32) -> u8 {
        if !v.is_finite() || v <= 0.0 {
            return 0;
        }
        if v <= FINE_MAX {
            let idx = (v * 65536.0 + 0.5) as usize;
            return self.fine[idx.min(1024)];
        }
        if v >= 1.0 {
            return 255;
        }
        let idx = (v * 4096.0 + 0.5) as usize;
        self.coarse[idx.min(4096)]
    }
}

struct TransferLut16 {
    fine: [u16; 1025],
    coarse: [u16; 4097],
}

impl TransferLut16 {
    fn new(encode_fn: fn(f32) -> f32) -> Self {
        let mut fine = [0u16; 1025];
        for (i, slot) in fine.iter_mut().enumerate() {
            let v = encode_fn(i as f32 / 65536.0).clamp(0.0, 1.0);
            *slot = (v * 65535.0 + 0.5) as u16;
        }
        let mut coarse = [0u16; 4097];
        for (i, slot) in coarse.iter_mut().enumerate() {
            let v = encode_fn(i as f32 / 4096.0).clamp(0.0, 1.0);
            *slot = (v * 65535.0 + 0.5) as u16;
        }
        Self { fine, coarse }
    }

    #[inline(always)]
    fn encode(&self, v: f32) -> u16 {
        if !v.is_finite() || v <= 0.0 {
            return 0;
        }
        if v >= 1.0 {
            return 65535;
        }
        if v <= FINE_MAX {
            let pos = v * 65536.0;
            let lo = (pos as usize).min(1023);
            let frac = pos - lo as f32;
            let a = self.fine[lo] as f32;
            let b = self.fine[lo + 1] as f32;
            return (a + (b - a) * frac + 0.5).clamp(0.0, 65535.0) as u16;
        }
        let pos = v * 4096.0;
        let lo = (pos as usize).min(4095);
        let frac = pos - lo as f32;
        let a = self.coarse[lo] as f32;
        let b = self.coarse[lo + 1] as f32;
        (a + (b - a) * frac + 0.5).clamp(0.0, 65535.0) as u16
    }
}

#[inline(always)]
fn adobe_rgb_encode(x: f32) -> f32 {
    x.clamp(0.0, 1.0).powf(1.0 / 2.199_218_8)
}

fn srgb_lut() -> &'static TransferLut {
    static LUT: OnceLock<TransferLut> = OnceLock::new();
    LUT.get_or_init(|| TransferLut::new(srgb_apply_gamma))
}

fn adobe_rgb_lut() -> &'static TransferLut {
    static LUT: OnceLock<TransferLut> = OnceLock::new();
    LUT.get_or_init(|| TransferLut::new(adobe_rgb_encode))
}

fn srgb_lut16() -> &'static TransferLut16 {
    static LUT: OnceLock<TransferLut16> = OnceLock::new();
    LUT.get_or_init(|| TransferLut16::new(srgb_apply_gamma))
}

fn adobe_rgb_lut16() -> &'static TransferLut16 {
    static LUT: OnceLock<TransferLut16> = OnceLock::new();
    LUT.get_or_init(|| TransferLut16::new(adobe_rgb_encode))
}

#[inline(always)]
fn lut_for_gamut(g: OutputGamut) -> &'static TransferLut {
    match g {
        OutputGamut::AdobeRgb => adobe_rgb_lut(),
        OutputGamut::Srgb | OutputGamut::DisplayP3 => srgb_lut(),
    }
}

#[inline(always)]
fn lut16_for_gamut(g: OutputGamut) -> &'static TransferLut16 {
    match g {
        OutputGamut::AdobeRgb => adobe_rgb_lut16(),
        OutputGamut::Srgb | OutputGamut::DisplayP3 => srgb_lut16(),
    }
}

trait PixelEnc: Copy + Sync {
    fn encode_rgb(self, sr: f32, sg: f32, sb: f32, dst: &mut [u8]);
    fn encode_tonemapped_rgb(self, r: f32, g: f32, b: f32, dst: &mut [u8]);
    fn encode_mono(self, v: f32, dst: &mut [u8]);
}

impl PixelEnc for &TransferLut {
    #[inline(always)]
    fn encode_rgb(self, sr: f32, sg: f32, sb: f32, dst: &mut [u8]) {
        let px = tonemap_linear_rgb_to_rgba(sr, sg, sb, self);
        dst[..4].copy_from_slice(&px);
    }

    #[inline(always)]
    fn encode_tonemapped_rgb(self, r: f32, g: f32, b: f32, dst: &mut [u8]) {
        dst[0] = self.encode(r);
        dst[1] = self.encode(g);
        dst[2] = self.encode(b);
        dst[3] = 255;
    }

    #[inline(always)]
    fn encode_mono(self, v: f32, dst: &mut [u8]) {
        let y = tonemap_linear_mono_u8(v, self);
        dst[..4].copy_from_slice(&[y, y, y, 255]);
    }
}

impl PixelEnc for &TransferLut16 {
    #[inline(always)]
    fn encode_rgb(self, sr: f32, sg: f32, sb: f32, dst: &mut [u8]) {
        let px = tonemap_linear_rgb_to_rgba16(sr, sg, sb, self);
        dst[..8].copy_from_slice(&px);
    }

    #[inline(always)]
    fn encode_tonemapped_rgb(self, r: f32, g: f32, b: f32, dst: &mut [u8]) {
        let [rh, rl] = self.encode(r).to_be_bytes();
        let [gh, gl] = self.encode(g).to_be_bytes();
        let [bh, bl] = self.encode(b).to_be_bytes();
        dst[..8].copy_from_slice(&[rh, rl, gh, gl, bh, bl, 0xFF, 0xFF]);
    }

    #[inline(always)]
    fn encode_mono(self, v: f32, dst: &mut [u8]) {
        let y = tonemap_linear_mono_u16(v, self);
        let [hi, lo] = y.to_be_bytes();
        dst[..8].copy_from_slice(&[hi, lo, hi, lo, hi, lo, 0xFF, 0xFF]);
    }
}

fn safe_bayer_black(raw: &RawImage) -> [f32; 4] {
    let lv = &raw.blacklevel.levels;
    if lv.is_empty() {
        return [0.0; 4];
    }
    if lv.len() == 4 {
        [lv[0].as_f32(), lv[1].as_f32(), lv[2].as_f32(), lv[3].as_f32()]
    } else {
        let v = lv[0].as_f32();
        [v, v, v, v]
    }
}

fn safe_bayer_white(raw: &RawImage) -> [f32; 4] {
    let lv = &raw.whitelevel.0;
    if lv.is_empty() {
        return [65535.0; 4];
    }
    if lv.len() == 4 {
        [lv[0] as f32, lv[1] as f32, lv[2] as f32, lv[3] as f32]
    } else {
        let v = lv[0] as f32;
        [v, v, v, v]
    }
}

fn roi_count_in_range(
    samples: &[u16],
    raw_w: usize,
    roi: Rect,
    lo: u16,
    hi: u16,
    stop_at: usize,
) -> usize {
    if raw_w == 0 || roi.d.w == 0 || roi.d.h == 0 || stop_at == 0 {
        return 0;
    }
    let y0 = roi.p.y;
    let y1 = y0.saturating_add(roi.d.h);
    let x0 = roi.p.x;
    let x1 = x0.saturating_add(roi.d.w);
    let mut count = 0usize;
    for y in y0..y1 {
        let row_start = match y.checked_mul(raw_w) {
            Some(s) => s,
            None => break,
        };
        let start = match row_start.checked_add(x0) {
            Some(s) => s,
            None => break,
        };
        let end = match row_start.checked_add(x1) {
            Some(e) if e <= samples.len() => e,
            _ => break,
        };
        for &v in &samples[start..end] {
            if v >= lo && v <= hi {
                count += 1;
                if count >= stop_at {
                    return count;
                }
            }
        }
    }
    count
}

fn resolve_bayer_levels(raw: &RawImage, samples: &[u16], roi: Rect) -> ([f32; 4], [f32; 4]) {
    let bl = safe_bayer_black(raw);
    let mut wl = safe_bayer_white(raw);
    let bl_max = bl[0].max(bl[1]).max(bl[2]).max(bl[3]);
    let wl_max = wl[0].max(wl[1]).max(wl[2]).max(wl[3]);
    let is_canon_12bit_bug =
        raw.camera.find_hint("invalid_blacklevel") && wl_max > 8192.0 && bl_max <= 512.0;
    let is_sony_arw1_bug = raw.clean_make.eq_ignore_ascii_case("Sony")
        && raw.clean_model.starts_with("DSLR-A")
        && wl_max > 8192.0
        && bl_max <= 64.0;
    if (is_canon_12bit_bug || is_sony_arw1_bug)
        && roi_count_in_range(samples, raw.width, roi, 4096, 32767, 32) < 32
    {
        for slot in &mut wl {
            *slot *= 0.25;
        }
    } else if wl_max >= 65500.0 && (10..=15).contains(&raw.bps) {
        let bit_max = ((1u32 << raw.bps) - 1) as u16;
        if roi_count_in_range(samples, raw.width, roi, bit_max.saturating_add(1), 65534, 32) < 32 {
            for slot in &mut wl {
                if *slot >= 65500.0 {
                    *slot = bit_max as f32;
                }
            }
        }
    }
    (bl, wl)
}

#[inline(always)]
fn smoothstep(edge0: f32, edge1: f32, x: f32) -> f32 {
    let t = ((x - edge0) / (edge1 - edge0)).clamp(0.0, 1.0);
    t * t * (3.0 - 2.0 * t)
}

fn exposure_gain_from_p99(p99_max: f32) -> f32 {
    if !p99_max.is_finite() || p99_max <= 1e-4 {
        return 1.0;
    }
    let max_gain = 1.0 + (EXPOSURE_MAX_GAIN - 1.0) * smoothstep(0.015, 0.14, p99_max);
    (EXPOSURE_TARGET_P99 / p99_max).clamp(1.0, max_gain)
}

fn percentile_99(vals: &mut [f32]) -> f32 {
    if vals.is_empty() {
        return 0.0;
    }
    let idx = ((vals.len() - 1) * 99) / 100;
    let (_, slot, _) = vals.select_nth_unstable_by(idx, |a, b| a.total_cmp(b));
    *slot
}

fn scale_mat3(m: &[[f32; 3]; 3], gain: f32) -> [[f32; 3]; 3] {
    [
        [m[0][0] * gain, m[0][1] * gain, m[0][2] * gain],
        [m[1][0] * gain, m[1][1] * gain, m[1][2] * gain],
        [m[2][0] * gain, m[2][1] * gain, m[2][2] * gain],
    ]
}

fn scale_mat4(m: &[[f32; 4]; 3], gain: f32) -> [[f32; 4]; 3] {
    [
        [m[0][0] * gain, m[0][1] * gain, m[0][2] * gain, m[0][3] * gain],
        [m[1][0] * gain, m[1][1] * gain, m[1][2] * gain, m[1][3] * gain],
        [m[2][0] * gain, m[2][1] * gain, m[2][2] * gain, m[2][3] * gain],
    ]
}

fn exposure_gain_from_p99_with_baseline(p99_max: f32, baseline_ev: Option<f32>) -> f32 {
    let gain = exposure_gain_from_p99(p99_max);
    if let Some(ev) = baseline_ev {
        if ev.is_finite() && ev > 0.0 && p99_max.is_finite() && p99_max > 0.005 {
            let min_gain = 2.0_f32.powf(ev.clamp(0.0, 2.5));
            return gain.max(min_gain).min(3.0);
        }
    }
    gain
}

#[inline(always)]
fn manual_exposure_gain(baseline_ev: Option<f32>) -> f32 {
    match baseline_ev {
        Some(ev) if ev.is_finite() => 2.0_f32.powf(ev.clamp(-4.0, 2.5)),
        _ => 1.0,
    }
}

fn estimate_bayer_exposure_gain(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
    m_post: &[[f32; 3]; 3],
    baseline_ev: Option<f32>,
) -> f32 {
    let x0 = roi.p.x;
    let y0 = roi.p.y;
    let half_w = roi.d.w / 2;
    let half_h = roi.d.h / 2;
    if half_w == 0 || half_h == 0 || x0 + half_w * 2 > raw_w || y0 + half_h * 2 > raw_h {
        return 1.0;
    }
    let scale = [
        wb[cfa.color_at(0, 0).min(3)] / (wl[0] - bl[0]).max(1.0),
        wb[cfa.color_at(0, 1).min(3)] / (wl[1] - bl[1]).max(1.0),
        wb[cfa.color_at(1, 0).min(3)] / (wl[2] - bl[2]).max(1.0),
        wb[cfa.color_at(1, 1).min(3)] / (wl[3] - bl[3]).max(1.0),
    ];
    let cfa_x = x0 & 1;
    let cfa_y = y0 & 1;
    let colors = [
        cfa.color_at(cfa_y, cfa_x),
        cfa.color_at(cfa_y, cfa_x + 1),
        cfa.color_at(cfa_y + 1, cfa_x),
        cfa.color_at(cfa_y + 1, cfa_x + 1),
    ];
    let sy_step = (half_h / 64).max(1);
    let sx_step = (half_w / 64).max(1);
    let mut vals = Vec::with_capacity(4225);
    let mut oy = 0usize;
    while oy < half_h {
        let sy0 = y0 + oy * 2;
        let sy1 = sy0 + 1;
        let br0 = (sy0 & 1) * 2;
        let br1 = (sy1 & 1) * 2;
        let i00 = br0 + cfa_x;
        let i01 = br0 + (cfa_x ^ 1);
        let i10 = br1 + cfa_x;
        let i11 = br1 + (cfa_x ^ 1);
        let row0 = sy0 * raw_w;
        let row1 = sy1 * raw_w;
        let mut ox = 0usize;
        while ox < half_w {
            let sx0 = x0 + ox * 2;
            let q = [
                ((data[row0 + sx0] as f32 - bl[i00]) * scale[i00]).max(0.0),
                ((data[row0 + sx0 + 1] as f32 - bl[i01]) * scale[i01]).max(0.0),
                ((data[row1 + sx0] as f32 - bl[i10]) * scale[i10]).max(0.0),
                ((data[row1 + sx0 + 1] as f32 - bl[i11]) * scale[i11]).max(0.0),
            ];
            let mut r = 0.0f32;
            let mut g = 0.0f32;
            let mut g_cnt = 0.0f32;
            let mut b = 0.0f32;
            for i in 0..4 {
                match colors[i] {
                    0 => r += q[i],
                    1 => {
                        g += q[i];
                        g_cnt += 1.0;
                    }
                    2 => b += q[i],
                    _ => {}
                }
            }
            if g_cnt > 0.0 {
                g /= g_cnt;
            }
            let sr = m_post[0][0] * r + m_post[0][1] * g + m_post[0][2] * b;
            let sg = m_post[1][0] * r + m_post[1][1] * g + m_post[1][2] * b;
            let sb = m_post[2][0] * r + m_post[2][1] * g + m_post[2][2] * b;
            let mx = sr.max(sg).max(sb).max(0.0);
            vals.push(if mx.is_finite() { mx } else { 0.0 });
            ox += sx_step;
        }
        oy += sy_step;
    }
    exposure_gain_from_p99_with_baseline(percentile_99(&mut vals), baseline_ev)
}

fn estimate_fuji_exposure_gain(
    src: &[[f32; 3]],
    raw_w: usize,
    raw_h: usize,
    extra_rotate: bool,
    rot_dim: (usize, usize),
    fuji_crop: Rect,
    m_post: &[[f32; 3]; 3],
    baseline_ev: Option<f32>,
) -> f32 {
    if fuji_crop.d.w == 0 || fuji_crop.d.h == 0 {
        return 1.0;
    }
    let (rot_w, rot_h) = rot_dim;
    let rot_src_w = if extra_rotate { raw_h } else { raw_w };
    let rot_src_h = if extra_rotate { raw_w } else { raw_h };
    let src_cx = rot_src_w as f64 / 2.0;
    let src_cy = rot_src_h as f64 / 2.0;
    let crop_cx = rot_w as f64 / 2.0;
    let crop_cy = rot_h as f64 / 2.0;
    let sy_step = (fuji_crop.d.h / 64).max(1);
    let sx_step = (fuji_crop.d.w / 64).max(1);
    let mut vals = Vec::with_capacity(4225);
    let mut oy = 0usize;
    while oy < fuji_crop.d.h {
        let row = fuji_crop.p.y + oy;
        let mut ox = 0usize;
        while ox < fuji_crop.d.w {
            let col = fuji_crop.p.x + ox;
            let p = sample_fuji_rot_rgb(
                src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx,
                crop_cy, row, col,
            );
            let sr = m_post[0][0] * p[0] + m_post[0][1] * p[1] + m_post[0][2] * p[2];
            let sg = m_post[1][0] * p[0] + m_post[1][1] * p[1] + m_post[1][2] * p[2];
            let sb = m_post[2][0] * p[0] + m_post[2][1] * p[1] + m_post[2][2] * p[2];
            let mx = sr.max(sg).max(sb).max(0.0);
            vals.push(if mx.is_finite() { mx } else { 0.0 });
            ox += sx_step;
        }
        oy += sy_step;
    }
    exposure_gain_from_p99_with_baseline(percentile_99(&mut vals), baseline_ev)
}

fn estimate_intermediate_exposure_gain(
    inter: &Intermediate,
    m3: &[[f32; 3]; 3],
    m4: &[[f32; 4]; 3],
    baseline_ev: Option<f32>,
) -> f32 {
    let dim = inter.dim();
    if dim.w == 0 || dim.h == 0 {
        return 1.0;
    }
    let sy_step = (dim.h / 64).max(1);
    let sx_step = (dim.w / 64).max(1);
    let mut vals = Vec::with_capacity(4225);
    match inter {
        Intermediate::ThreeColor(pix) => {
            let mut y = 0usize;
            while y < dim.h {
                let row = y * dim.w;
                let mut x = 0usize;
                while x < dim.w {
                    let p = pix.data[row + x];
                    let sr = m3[0][0] * p[0] + m3[0][1] * p[1] + m3[0][2] * p[2];
                    let sg = m3[1][0] * p[0] + m3[1][1] * p[1] + m3[1][2] * p[2];
                    let sb = m3[2][0] * p[0] + m3[2][1] * p[1] + m3[2][2] * p[2];
                    let mx = sr.max(sg).max(sb).max(0.0);
                    vals.push(if mx.is_finite() { mx } else { 0.0 });
                    x += sx_step;
                }
                y += sy_step;
            }
        }
        Intermediate::FourColor(pix) => {
            let mut y = 0usize;
            while y < dim.h {
                let row = y * dim.w;
                let mut x = 0usize;
                while x < dim.w {
                    let p = pix.data[row + x];
                    let sr = m4[0][0] * p[0] + m4[0][1] * p[1] + m4[0][2] * p[2] + m4[0][3] * p[3];
                    let sg = m4[1][0] * p[0] + m4[1][1] * p[1] + m4[1][2] * p[2] + m4[1][3] * p[3];
                    let sb = m4[2][0] * p[0] + m4[2][1] * p[1] + m4[2][2] * p[2] + m4[2][3] * p[3];
                    let mx = sr.max(sg).max(sb).max(0.0);
                    vals.push(if mx.is_finite() { mx } else { 0.0 });
                    x += sx_step;
                }
                y += sy_step;
            }
        }
        Intermediate::Monochrome(pix) => {
            let mut y = 0usize;
            while y < dim.h {
                let row = y * dim.w;
                let mut x = 0usize;
                while x < dim.w {
                    let v = pix.data[row + x];
                    vals.push(if v.is_finite() && v > 0.0 { v } else { 0.0 });
                    x += sx_step;
                }
                y += sy_step;
            }
        }
    }
    exposure_gain_from_p99_with_baseline(percentile_99(&mut vals), baseline_ev)
}

#[inline(always)]
fn mul_3x3(a: &[[f32; 3]; 3], b: &[[f32; 3]; 3]) -> [[f32; 3]; 3] {
    let mut r = [[0.0f32; 3]; 3];
    for i in 0..3 {
        for j in 0..3 {
            r[i][j] = a[i][0] * b[0][j] + a[i][1] * b[1][j] + a[i][2] * b[2][j];
        }
    }
    r
}

#[inline(always)]
fn mul_3x3_vec(a: &[[f32; 3]; 3], v: &[f32; 3]) -> [f32; 3] {
    [
        a[0][0] * v[0] + a[0][1] * v[1] + a[0][2] * v[2],
        a[1][0] * v[0] + a[1][1] * v[1] + a[1][2] * v[2],
        a[2][0] * v[0] + a[2][1] * v[1] + a[2][2] * v[2],
    ]
}

#[inline(always)]
fn diag_mat3(d: &[f32; 3]) -> [[f32; 3]; 3] {
    [[d[0], 0.0, 0.0], [0.0, d[1], 0.0], [0.0, 0.0, d[2]]]
}

#[inline(always)]
fn lerp_mat3(a: &[[f32; 3]; 3], b: &[[f32; 3]; 3], t: f32) -> [[f32; 3]; 3] {
    let u = 1.0 - t;
    let mut r = [[0.0f32; 3]; 3];
    for i in 0..3 {
        for j in 0..3 {
            r[i][j] = a[i][j] * u + b[i][j] * t;
        }
    }
    r
}

fn invert_3x3(m: &[[f32; 3]; 3]) -> Option<[[f32; 3]; 3]> {
    let c00 = m[1][1] * m[2][2] - m[1][2] * m[2][1];
    let c01 = m[0][2] * m[2][1] - m[0][1] * m[2][2];
    let c02 = m[0][1] * m[1][2] - m[0][2] * m[1][1];
    let c10 = m[1][2] * m[2][0] - m[1][0] * m[2][2];
    let c11 = m[0][0] * m[2][2] - m[0][2] * m[2][0];
    let c12 = m[0][2] * m[1][0] - m[0][0] * m[1][2];
    let c20 = m[1][0] * m[2][1] - m[1][1] * m[2][0];
    let c21 = m[0][1] * m[2][0] - m[0][0] * m[2][1];
    let c22 = m[0][0] * m[1][1] - m[0][1] * m[1][0];
    let det = m[0][0] * c00 + m[0][1] * c10 + m[0][2] * c20;
    if !det.is_finite() || det.abs() < 1e-8 {
        return None;
    }
    let inv = 1.0 / det;
    let out = [
        [c00 * inv, c01 * inv, c02 * inv],
        [c10 * inv, c11 * inv, c12 * inv],
        [c20 * inv, c21 * inv, c22 * inv],
    ];
    if out.iter().flatten().all(|x| x.is_finite()) {
        Some(out)
    } else {
        None
    }
}

fn bradford_adapt_xyz(src_xyz: &[f32; 3], dst_xyz: &[f32; 3]) -> [[f32; 3]; 3] {
    let s = mul_3x3_vec(&BRADFORD_ADAPTION, src_xyz);
    let d = mul_3x3_vec(&BRADFORD_ADAPTION, dst_xyz);
    if s.iter().any(|&v| !v.is_finite() || v.abs() < 1e-6) {
        return IDENTITY_MATRIX_3;
    }
    let diag = diag_mat3(&[d[0] / s[0], d[1] / s[1], d[2] / s[2]]);
    mul_3x3(&BRADFORD_ADAPTION_INVERSE, &mul_3x3(&diag, &BRADFORD_ADAPTION))
}

fn illuminant_cct(illu: Illuminant) -> Option<f32> {
    match illu {
        Illuminant::A => Some(2856.0),
        Illuminant::Tungsten | Illuminant::IsoStudioTungsten => Some(3200.0),
        Illuminant::Fluorescent => Some(3800.0),
        Illuminant::B => Some(4874.0),
        Illuminant::D50 => Some(5003.0),
        Illuminant::D55 | Illuminant::Flash | Illuminant::FineWeather => Some(5503.0),
        Illuminant::Daylight | Illuminant::D65 => Some(6504.0),
        Illuminant::C => Some(6774.0),
        Illuminant::D75 => Some(7504.0),
        _ => None,
    }
}

/// McCamy CCT approximation from CIE 1931 chromaticity (x, y).
#[inline(always)]
fn xy_to_cct(x: f32, y: f32) -> f32 {
    let n = (0.3320 - x) / (y - 0.1858).max(1e-4);
    (449.0 * n * n * n + 3525.0 * n * n + 6823.3 * n + 5520.33).clamp(1800.0, 25000.0)
}

fn normalize_rows_to_unit_sum(mut m: [[f32; 3]; 3]) -> [[f32; 3]; 3] {
    for row in &mut m {
        let sum = row[0] + row[1] + row[2];
        if sum.is_finite() && sum.abs() > 1e-4 {
            row[0] /= sum;
            row[1] /= sum;
            row[2] /= sum;
        }
    }
    m
}

/// Computes normalized camera WB, post-WB 3x3 matrix (`cam_wb -> Linear target gamut`, row sums 1.0),
/// legacy 4-channel pre-WB matrix (`cam_raw -> Linear target gamut`), and dual-illuminant weight
/// `w2 in [0.0, 1.0]` for interpolating DNG `ProfileHueSatMapData1` (1-w2) vs `Data2` (w2).
fn compute_cam_color_pipeline(
    raw: &RawImage,
    calib: &DngColorCalib,
    gamut: OutputGamut,
) -> ([f32; 4], [[f32; 3]; 3], [[f32; 4]; 3], f32) {
    let wb = if raw.wb_coeffs[0].is_finite()
        && raw.wb_coeffs[1].is_finite()
        && raw.wb_coeffs[2].is_finite()
        && raw.wb_coeffs[0] > 0.0
        && raw.wb_coeffs[1] > 0.0
        && raw.wb_coeffs[2] > 0.0
    {
        let g = raw.wb_coeffs[1];
        let w3 = if raw.wb_coeffs[3].is_finite() && raw.wb_coeffs[3] > 0.0 {
            raw.wb_coeffs[3]
        } else {
            g
        };
        [raw.wb_coeffs[0] / g, 1.0, raw.wb_coeffs[2] / g, w3 / g]
    } else {
        let n = raw.neutralwb();
        if n[0].is_finite()
            && n[1].is_finite()
            && n[2].is_finite()
            && n[0] > 0.0
            && n[1] > 0.0
            && n[2] > 0.0
        {
            [n[0] / n[1], 1.0, n[2] / n[1], 1.0]
        } else {
            [1.0, 1.0, 1.0, 1.0]
        }
    };
    let cam_neutral = [1.0 / wb[0], 1.0 / wb[1], 1.0 / wb[2]];
    let xyz_to_gamut = gamut.xyz_to_gamut_d65();
    let ab = calib.analog_balance;
    let diag_ab = diag_mat3(&ab);

    // Build candidate (cct, cm, cc, fm) calibration entries from DNG tags first, then raw.color_matrix.
    type CalEntry = (f32, [[f32; 3]; 3], [[f32; 3]; 3], Option<[[f32; 3]; 3]>);
    let mut entries: Vec<CalEntry> = Vec::new();
    let calib_cct1 = calib.illu1.and_then(illuminant_cct);
    let calib_cct2 = calib.illu2.and_then(illuminant_cct);
    if let (Some(cct), Some(cm1)) = (calib_cct1, calib.cm1) {
        entries.push((cct, cm1, calib.cc1.unwrap_or(IDENTITY_MATRIX_3), calib.fm1));
    }
    if let (Some(cct), Some(cm2)) = (calib_cct2, calib.cm2) {
        entries.push((cct, cm2, calib.cc2.unwrap_or(IDENTITY_MATRIX_3), calib.fm2));
    }
    if entries.is_empty() {
        for (&illu, mat) in &raw.color_matrix {
            if mat.len() == 9 {
                if let (Some(cct), Some(m3)) = (illuminant_cct(illu), transform_1d::<3, 3>(mat)) {
                    entries.push((cct, m3, IDENTITY_MATRIX_3, None));
                }
            }
        }
    }
    entries.sort_by(|a, b| a.0.total_cmp(&b.0));

    let mut solved_cct: Option<f32> = None;
    let m_post = if entries.len() >= 2 && entries.last().unwrap().0 - entries[0].0 >= 500.0 {
        let lo = entries[0];
        let hi = *entries.last().unwrap();
        let inv_lo = 1.0 / lo.0;
        let inv_hi = 1.0 / hi.0;
        let mut cct = 6504.0f32;
        for _ in 0..8 {
            let g = ((1.0 / cct - inv_lo) / (inv_hi - inv_lo)).clamp(0.0, 1.0);
            let cm = lerp_mat3(&lo.1, &hi.1, g);
            let cc = lerp_mat3(&lo.2, &hi.2, g);
            let xyz2cam = mul_3x3(&diag_ab, &mul_3x3(&cc, &cm));
            if let Some(cam2xyz) = invert_3x3(&xyz2cam) {
                let xyz = mul_3x3_vec(&cam2xyz, &cam_neutral);
                let sum = xyz[0] + xyz[1] + xyz[2];
                if sum.is_finite() && sum > 1e-5 {
                    cct = xy_to_cct(xyz[0] / sum, xyz[1] / sum);
                } else {
                    break;
                }
            } else {
                break;
            }
        }
        solved_cct = Some(cct);
        let g = ((1.0 / cct - inv_lo) / (inv_hi - inv_lo)).clamp(0.0, 1.0);
        let cm = lerp_mat3(&lo.1, &hi.1, g);
        let cc = lerp_mat3(&lo.2, &hi.2, g);
        let fm_opt = match (lo.3, hi.3) {
            (Some(f1), Some(f2)) => Some(lerp_mat3(&f1, &f2, g)),
            (Some(f1), None) => Some(f1),
            (None, Some(f2)) => Some(f2),
            (None, None) => None,
        };
        solve_post_wb_matrix(&cm, &cc, &ab, fm_opt, &cam_neutral, &xyz_to_gamut)
    } else if let Some(only) = entries.first() {
        solve_post_wb_matrix(&only.1, &only.2, &ab, only.3, &cam_neutral, &xyz_to_gamut)
    } else {
        let mut cm = IDENTITY_MATRIX_3;
        if let Some((illu, mat)) = raw.color_matrix_find_first([
            Illuminant::D65,
            Illuminant::A,
            Illuminant::B,
            Illuminant::C,
            Illuminant::D50,
            Illuminant::D55,
            Illuminant::D75,
            Illuminant::Daylight,
            Illuminant::Flash,
        ]) {
            if mat.len() == 9 {
                if let Some(m3) = transform_1d::<3, 3>(&mat) {
                    cm = if illu == Illuminant::D65 {
                        m3
                    } else {
                        adapt_bradford(&illu, &Illuminant::D65, &m3)
                    };
                }
            }
        }
        solve_post_wb_matrix(&cm, &IDENTITY_MATRIX_3, &ab, None, &cam_neutral, &xyz_to_gamut)
    };

    // 4-channel fallback matrix (for rare 4-color CFA sensors) mapped to target gamut.
    let mut xyz2cam4: [[f32; 3]; 4] = [[0.0; 3]; 4];
    if let Some((illu, mat)) = raw.color_matrix_find_first([
        Illuminant::D65,
        Illuminant::A,
        Illuminant::B,
        Illuminant::C,
        Illuminant::D50,
        Illuminant::D55,
        Illuminant::D75,
        Illuminant::Daylight,
        Illuminant::Flash,
    ]) {
        let d65_mat = if illu == Illuminant::D65 || mat.len() != 9 {
            mat
        } else if let Some(m3) = transform_1d::<3, 3>(&mat) {
            adapt_bradford(&illu, &Illuminant::D65, &m3).as_flattened().to_vec()
        } else {
            IDENTITY_MATRIX_3.as_flattened().to_vec()
        };
        let components = (d65_mat.len() / 3).min(4);
        if d65_mat.len() >= 9 && d65_mat.len() % 3 == 0 {
            for i in 0..components {
                for j in 0..3 {
                    xyz2cam4[i][j] = d65_mat[i * 3 + j];
                }
            }
        } else {
            xyz2cam4[0][0] = 1.0;
            xyz2cam4[1][1] = 1.0;
            xyz2cam4[2][2] = 1.0;
        }
    } else {
        xyz2cam4[0][0] = 1.0;
        xyz2cam4[1][1] = 1.0;
        xyz2cam4[2][2] = 1.0;
    }
    let rgb2cam4 = normalize(multiply(&xyz2cam4, &SRGB_TO_XYZ_D65));
    let mut cam2srgb4 = pseudo_inverse(rgb2cam4);
    if !cam2srgb4.iter().flatten().all(|x| x.is_finite()) {
        cam2srgb4 = [
            [1.0, 0.0, 0.0, 0.0],
            [0.0, 1.0, 0.0, 0.0],
            [0.0, 0.0, 1.0, 0.0],
        ];
    }
    let srgb_to_gamut = mul_3x3(&xyz_to_gamut, &SRGB_TO_XYZ_D65);
    let mut m4 = [[0.0f32; 4]; 3];
    for r in 0..3 {
        for c in 0..4 {
            let v = srgb_to_gamut[r][0] * cam2srgb4[0][c]
                + srgb_to_gamut[r][1] * cam2srgb4[1][c]
                + srgb_to_gamut[r][2] * cam2srgb4[2][c];
            m4[r][c] = v * wb[c];
        }
    }
    let hue_sat_w2 = match (solved_cct, calib_cct1, calib_cct2) {
        (Some(cct), Some(c1), Some(c2)) if (c2 - c1).abs() >= 100.0 => {
            let inv1 = 1.0 / c1;
            let inv2 = 1.0 / c2;
            ((1.0 / cct - inv1) / (inv2 - inv1)).clamp(0.0, 1.0)
        }
        _ => 0.0,
    };
    (wb, m_post, m4, hue_sat_w2)
}

fn solve_post_wb_matrix(
    cm: &[[f32; 3]; 3],
    cc: &[[f32; 3]; 3],
    ab: &[f32; 3],
    fm_opt: Option<[[f32; 3]; 3]>,
    cam_neutral: &[f32; 3],
    xyz_to_gamut: &[[f32; 3]; 3],
) -> [[f32; 3]; 3] {
    let diag_ab = diag_mat3(ab);
    if let Some(fm) = fm_opt {
        // Path A: DNG ForwardMatrix1/2 (maps WB-corrected camera RGB -> XYZ D50).
        let ab_cc = mul_3x3(&diag_ab, cc);
        if let Some(inv_ab_cc) = invert_3x3(&ab_cc) {
            let ref_n = mul_3x3_vec(&inv_ab_cc, cam_neutral);
            if ref_n.iter().all(|&v| v.is_finite() && v > 1e-5) {
                let d_inv = diag_mat3(&[1.0 / ref_n[0], 1.0 / ref_n[1], 1.0 / ref_n[2]]);
                let cam_to_xyz_d50 = mul_3x3(&fm, &mul_3x3(&d_inv, &inv_ab_cc));
                let xyz_d50_to_gamut =
                    mul_3x3(xyz_to_gamut, &bradford_adapt_xyz(&D50_XYZ, &D65_XYZ));
                let m_raw = mul_3x3(&xyz_d50_to_gamut, &cam_to_xyz_d50);
                let mut m_post = [[0.0f32; 3]; 3];
                for r in 0..3 {
                    for c in 0..3 {
                        m_post[r][c] = m_raw[r][c] * cam_neutral[c];
                    }
                }
                if m_post.iter().flatten().all(|x| x.is_finite()) {
                    return normalize_rows_to_unit_sum(m_post);
                }
            }
        }
    }
    // Path B: Dual/single ColorMatrix with exact Bradford adaptation to D65.
    let xyz2cam = mul_3x3(&diag_ab, &mul_3x3(cc, cm));
    if let Some(cam2xyz) = invert_3x3(&xyz2cam) {
        let xyz_n = mul_3x3_vec(&cam2xyz, cam_neutral);
        let scale_y = xyz_n[1];
        if scale_y.is_finite() && scale_y > 1e-5 {
            let xyz_wp = [xyz_n[0] / scale_y, 1.0, xyz_n[2] / scale_y];
            let adapt = bradford_adapt_xyz(&xyz_wp, &D65_XYZ);
            let m_raw = mul_3x3(xyz_to_gamut, &mul_3x3(&adapt, &cam2xyz));
            let inv_y = 1.0 / scale_y;
            let mut m_post = [[0.0f32; 3]; 3];
            for r in 0..3 {
                for c in 0..3 {
                    m_post[r][c] = m_raw[r][c] * cam_neutral[c] * inv_y;
                }
            }
            if m_post.iter().flatten().all(|x| x.is_finite()) {
                return normalize_rows_to_unit_sum(m_post);
            }
        }
    }
    IDENTITY_MATRIX_3
}

#[inline(always)]
fn reconstruct_highlight_rgb(r: f32, g: f32, b: f32, clip: [f32; 3]) -> (f32, f32, f32) {
    let tr = clip[0];
    let tg = clip[1];
    let tb = clip[2];
    if r < tr * 0.94 && g < tg * 0.94 && b < tb * 0.94 {
        return (r, g, b);
    }
    let cr = smoothstep(tr * 0.94, tr * 0.995, r);
    let cg = smoothstep(tg * 0.94, tg * 0.995, g);
    let cb = smoothstep(tb * 0.94, tb * 0.995, b);
    let clip_sum = cr + cg + cb;
    if clip_sum <= 0.0 {
        return (r, g, b);
    }
    let peak = r.max(g).max(b);
    let nr = if cr > 0.0 && peak > r { r + (peak - r) * cr } else { r };
    let ng = if cg > 0.0 && peak > g { g + (peak - g) * cg } else { g };
    let nb = if cb > 0.0 && peak > b { b + (peak - b) * cb } else { b };
    if clip_sum > 1.5 {
        let w = ((clip_sum - 1.5) * (1.0 / 1.5)).clamp(0.0, 1.0);
        let l = nr.max(ng).max(nb);
        return (nr + (l - nr) * w, ng + (l - ng) * w, nb + (l - nb) * w);
    }
    (nr, ng, nb)
}

#[inline(always)]
fn apply_dng_gain_maps_row(
    gain_maps: &[DngGainMap],
    active_origin: Point,
    sy: usize,
    x0: usize,
    dst: &mut [f32],
) {
    if gain_maps.is_empty() || sy < active_origin.y {
        return;
    }
    let rel_y = sy - active_origin.y;
    for gm in gain_maps {
        if rel_y < gm.top || rel_y >= gm.bottom {
            continue;
        }
        if gm.row_pitch > 1 && (rel_y - gm.top) % gm.row_pitch != 0 {
            continue;
        }
        for (x, slot) in dst.iter_mut().enumerate() {
            let sx = x0 + x;
            if sx >= active_origin.x {
                let rel_x = sx - active_origin.x;
                let g = gm.gain_at(rel_y, rel_x);
                if g != 1.0 {
                    *slot *= g;
                }
            }
        }
    }
}

#[inline(always)]
fn process_rgb_strip_scalar(
    r_buf: &mut [f32],
    g_buf: &mut [f32],
    b_buf: &mut [f32],
    clip: [f32; 3],
    m: &[[f32; 3]; 3],
) {
    let n = r_buf.len().min(g_buf.len()).min(b_buf.len());
    for i in 0..n {
        let (r, g, b) = reconstruct_highlight_rgb(r_buf[i], g_buf[i], b_buf[i], clip);
        let sr = m[0][0] * r + m[0][1] * g + m[0][2] * b;
        let sg = m[1][0] * r + m[1][1] * g + m[1][2] * b;
        let sb = m[2][0] * r + m[2][1] * g + m[2][2] * b;
        match shoulder_rgb_linear(sr, sg, sb) {
            Some((or, og, ob)) => {
                r_buf[i] = or;
                g_buf[i] = og;
                b_buf[i] = ob;
            }
            None => {
                r_buf[i] = 1.0;
                g_buf[i] = 1.0;
                b_buf[i] = 1.0;
            }
        }
    }
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn process_rgb_strip_avx2(
    r_buf: &mut [f32],
    g_buf: &mut [f32],
    b_buf: &mut [f32],
    clip: [f32; 3],
    m: &[[f32; 3]; 3],
) {
    use std::arch::x86_64::*;
    let n = r_buf.len().min(g_buf.len()).min(b_buf.len());
    let zero = _mm256_setzero_ps();
    let one = _mm256_set1_ps(1.0);
    let three = _mm256_set1_ps(3.0);
    let two = _mm256_set1_ps(2.0);
    let knee = _mm256_set1_ps(SHOULDER_KNEE);
    let span = _mm256_set1_ps(1.0 - SHOULDER_KNEE);
    let inv_span = _mm256_set1_ps(1.0 / (1.0 - SHOULDER_KNEE));
    let desat_lo = _mm256_set1_ps(1.2);
    let desat_max = _mm256_set1_ps(0.40);
    let eps = _mm256_set1_ps(1e-20);

    let tr0 = _mm256_set1_ps(clip[0] * 0.94);
    let tg0 = _mm256_set1_ps(clip[1] * 0.94);
    let tb0 = _mm256_set1_ps(clip[2] * 0.94);
    let inv_tr = _mm256_set1_ps(1.0 / (clip[0] * 0.055).max(1e-5));
    let inv_tg = _mm256_set1_ps(1.0 / (clip[1] * 0.055).max(1e-5));
    let inv_tb = _mm256_set1_ps(1.0 / (clip[2] * 0.055).max(1e-5));
    let c15 = _mm256_set1_ps(1.5);
    let inv_15 = _mm256_set1_ps(1.0 / 1.5);

    let m00 = _mm256_set1_ps(m[0][0]);
    let m01 = _mm256_set1_ps(m[0][1]);
    let m02 = _mm256_set1_ps(m[0][2]);
    let m10 = _mm256_set1_ps(m[1][0]);
    let m11 = _mm256_set1_ps(m[1][1]);
    let m12 = _mm256_set1_ps(m[1][2]);
    let m20 = _mm256_set1_ps(m[2][0]);
    let m21 = _mm256_set1_ps(m[2][1]);
    let m22 = _mm256_set1_ps(m[2][2]);

    let rp = r_buf.as_mut_ptr();
    let gp = g_buf.as_mut_ptr();
    let bp = b_buf.as_mut_ptr();

    let mut i = 0usize;
    while i + 8 <= n {
        let mut r = _mm256_loadu_ps(rp.add(i));
        let mut g = _mm256_loadu_ps(gp.add(i));
        let mut b = _mm256_loadu_ps(bp.add(i));

        // Fast mask check: skip highlight reconstruction when all 8 lanes are below 94% clip
        let any_clip_mask = _mm256_movemask_ps(_mm256_or_ps(
            _mm256_or_ps(_mm256_cmp_ps::<_CMP_GE_OQ>(r, tr0), _mm256_cmp_ps::<_CMP_GE_OQ>(g, tg0)),
            _mm256_cmp_ps::<_CMP_GE_OQ>(b, tb0),
        ));
        if any_clip_mask != 0 {
            let ur = _mm256_min_ps(one, _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(r, tr0), inv_tr)));
            let ug = _mm256_min_ps(one, _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(g, tg0), inv_tg)));
            let ub = _mm256_min_ps(one, _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(b, tb0), inv_tb)));
            let cr = _mm256_mul_ps(_mm256_mul_ps(ur, ur), _mm256_fnmadd_ps(two, ur, three));
            let cg = _mm256_mul_ps(_mm256_mul_ps(ug, ug), _mm256_fnmadd_ps(two, ug, three));
            let cb = _mm256_mul_ps(_mm256_mul_ps(ub, ub), _mm256_fnmadd_ps(two, ub, three));
            let peak = _mm256_max_ps(r, _mm256_max_ps(g, b));
            r = _mm256_fmadd_ps(_mm256_sub_ps(peak, r), cr, r);
            g = _mm256_fmadd_ps(_mm256_sub_ps(peak, g), cg, g);
            b = _mm256_fmadd_ps(_mm256_sub_ps(peak, b), cb, b);
            let csum = _mm256_add_ps(_mm256_add_ps(cr, cg), cb);
            let w = _mm256_min_ps(one, _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(csum, c15), inv_15)));
            let l = _mm256_max_ps(r, _mm256_max_ps(g, b));
            r = _mm256_fmadd_ps(_mm256_sub_ps(l, r), w, r);
            g = _mm256_fmadd_ps(_mm256_sub_ps(l, g), w, g);
            b = _mm256_fmadd_ps(_mm256_sub_ps(l, b), w, b);
        }

        // 8-wide FMA 3x3 color matrix multiply (camera WB -> target gamut linear)
        let mut sr = _mm256_max_ps(zero, _mm256_fmadd_ps(m00, r, _mm256_fmadd_ps(m01, g, _mm256_mul_ps(m02, b))));
        let mut sg = _mm256_max_ps(zero, _mm256_fmadd_ps(m10, r, _mm256_fmadd_ps(m11, g, _mm256_mul_ps(m12, b))));
        let mut sb = _mm256_max_ps(zero, _mm256_fmadd_ps(m20, r, _mm256_fmadd_ps(m21, g, _mm256_mul_ps(m22, b))));

        let maxv = _mm256_max_ps(sr, _mm256_max_ps(sg, sb));
        let over_mask = _mm256_cmp_ps::<_CMP_GT_OQ>(maxv, knee);
        if _mm256_movemask_ps(over_mask) != 0 {
            let t = _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(maxv, knee), inv_span));
            let out_max = _mm256_fmadd_ps(span, _mm256_div_ps(t, _mm256_add_ps(one, t)), knee);
            let sc = _mm256_div_ps(out_max, _mm256_max_ps(maxv, eps));
            let mut tr = _mm256_mul_ps(sr, sc);
            let mut tg = _mm256_mul_ps(sg, sc);
            let mut tb = _mm256_mul_ps(sb, sc);
            let desat = _mm256_min_ps(
                desat_max,
                _mm256_max_ps(zero, _mm256_div_ps(_mm256_sub_ps(maxv, desat_lo), _mm256_add_ps(maxv, two))),
            );
            tr = _mm256_fmadd_ps(_mm256_sub_ps(out_max, tr), desat, tr);
            tg = _mm256_fmadd_ps(_mm256_sub_ps(out_max, tg), desat, tg);
            tb = _mm256_fmadd_ps(_mm256_sub_ps(out_max, tb), desat, tb);
            sr = _mm256_blendv_ps(sr, tr, over_mask);
            sg = _mm256_blendv_ps(sg, tg, over_mask);
            sb = _mm256_blendv_ps(sb, tb, over_mask);
        }

        _mm256_storeu_ps(rp.add(i), sr);
        _mm256_storeu_ps(gp.add(i), sg);
        _mm256_storeu_ps(bp.add(i), sb);
        i += 8;
    }
    if i < n {
        process_rgb_strip_scalar(&mut r_buf[i..n], &mut g_buf[i..n], &mut b_buf[i..n], clip, m);
    }
}

#[inline(always)]
fn process_rgb_strip(
    r_buf: &mut [f32],
    g_buf: &mut [f32],
    b_buf: &mut [f32],
    clip: [f32; 3],
    m: &[[f32; 3]; 3],
) {
    #[cfg(target_arch = "x86_64")]
    {
        if has_avx2_fma() {
            unsafe { process_rgb_strip_avx2(r_buf, g_buf, b_buf, clip, m) };
            return;
        }
    }
    process_rgb_strip_scalar(r_buf, g_buf, b_buf, clip, m);
}

#[inline(always)]
fn process_rgb_strip_plan(
    r_buf: &mut [f32],
    g_buf: &mut [f32],
    b_buf: &mut [f32],
    clip: [f32; 3],
    plan: &ColorRenderPlan<'_>,
) {
    if plan.is_fast_path() {
        process_rgb_strip(r_buf, g_buf, b_buf, clip, &plan.m_post);
        return;
    }
    let n = r_buf.len().min(g_buf.len()).min(b_buf.len());
    for i in 0..n {
        let (r, g, b) = reconstruct_highlight_rgb(r_buf[i], g_buf[i], b_buf[i], clip);
        let (or, og, ob) = plan.map_cam_wb_to_tonemapped(r, g, b);
        r_buf[i] = or;
        g_buf[i] = og;
        b_buf[i] = ob;
    }
}

#[inline(always)]
fn encode_tonemapped_strip<const BPP: usize, E: PixelEnc>(
    r_buf: &[f32],
    g_buf: &[f32],
    b_buf: &[f32],
    enc: E,
    out_row: &mut [u8],
) {
    let n = r_buf.len().min(g_buf.len()).min(b_buf.len());
    for i in 0..n {
        enc.encode_tonemapped_rgb(r_buf[i], g_buf[i], b_buf[i], &mut out_row[i * BPP..i * BPP + BPP]);
    }
}

#[inline(always)]
fn shoulder_rgb_linear(sr: f32, sg: f32, sb: f32) -> Option<(f32, f32, f32)> {
    let sr = if sr > 0.0 { sr } else { 0.0 };
    let sg = if sg > 0.0 { sg } else { 0.0 };
    let sb = if sb > 0.0 { sb } else { 0.0 };
    let max_val = sr.max(sg).max(sb);
    if max_val <= SHOULDER_KNEE {
        return Some((sr, sg, sb));
    }
    if !max_val.is_finite() {
        return None;
    }
    let t = (max_val - SHOULDER_KNEE) * (1.0 / (1.0 - SHOULDER_KNEE));
    let out_max = SHOULDER_KNEE + (1.0 - SHOULDER_KNEE) * (t / (1.0 + t));
    let sc = out_max / max_val;
    let mut r = sr * sc;
    let mut g = sg * sc;
    let mut b = sb * sc;
    if max_val > 1.2 {
        let desat = ((max_val - 1.2) / (max_val + 2.0)).min(0.40);
        r += (out_max - r) * desat;
        g += (out_max - g) * desat;
        b += (out_max - b) * desat;
    }
    Some((r, g, b))
}

#[inline(always)]
fn tonemap_linear_rgb_to_rgba(sr: f32, sg: f32, sb: f32, lut: &TransferLut) -> [u8; 4] {
    match shoulder_rgb_linear(sr, sg, sb) {
        Some((r, g, b)) => [lut.encode(r), lut.encode(g), lut.encode(b), 255],
        None => [255, 255, 255, 255],
    }
}

#[inline(always)]
fn tonemap_linear_rgb_to_rgba16(sr: f32, sg: f32, sb: f32, lut: &TransferLut16) -> [u8; 8] {
    match shoulder_rgb_linear(sr, sg, sb) {
        Some((r, g, b)) => {
            let [rh, rl] = lut.encode(r).to_be_bytes();
            let [gh, gl] = lut.encode(g).to_be_bytes();
            let [bh, bl] = lut.encode(b).to_be_bytes();
            [rh, rl, gh, gl, bh, bl, 0xFF, 0xFF]
        }
        None => [0xFF; 8],
    }
}

#[inline(always)]
fn tonemap_linear_mono_u8(v: f32, lut: &TransferLut) -> u8 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v <= SHOULDER_KNEE {
        return lut.encode(v);
    }
    let t = (v - SHOULDER_KNEE) * (1.0 / (1.0 - SHOULDER_KNEE));
    let out = SHOULDER_KNEE + (1.0 - SHOULDER_KNEE) * (t / (1.0 + t));
    lut.encode(out)
}

#[inline(always)]
fn tonemap_linear_mono_u16(v: f32, lut: &TransferLut16) -> u16 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v <= SHOULDER_KNEE {
        return lut.encode(v);
    }
    let t = (v - SHOULDER_KNEE) * (1.0 / (1.0 - SHOULDER_KNEE));
    let out = SHOULDER_KNEE + (1.0 - SHOULDER_KNEE) * (t / (1.0 + t));
    lut.encode(out)
}

#[inline(always)]
fn mat_wb_to_enc<E: PixelEnc>(r: f32, g: f32, b: f32, m: &[[f32; 3]; 3], enc: E, dst: &mut [u8]) {
    let sr = m[0][0] * r + m[0][1] * g + m[0][2] * b;
    let sg = m[1][0] * r + m[1][1] * g + m[1][2] * b;
    let sb = m[2][0] * r + m[2][1] * g + m[2][2] * b;
    enc.encode_rgb(sr, sg, sb, dst);
}

#[inline(always)]
fn mat_wb_to_enc_plan<E: PixelEnc>(
    r: f32,
    g: f32,
    b: f32,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    dst: &mut [u8],
) {
    if plan.is_fast_path() {
        mat_wb_to_enc(r, g, b, &plan.m_post, enc, dst);
        return;
    }
    let (or, og, ob) = plan.map_cam_wb_to_tonemapped(r, g, b);
    enc.encode_tonemapped_rgb(or, og, ob, dst);
}

#[inline(always)]
fn shoulder_mono_linear(v: f32) -> f32 {
    if !v.is_finite() || v <= 0.0 {
        return 0.0;
    }
    if v <= SHOULDER_KNEE {
        return v;
    }
    let t = (v - SHOULDER_KNEE) * (1.0 / (1.0 - SHOULDER_KNEE));
    SHOULDER_KNEE + (1.0 - SHOULDER_KNEE) * (t / (1.0 + t))
}

#[inline(always)]
fn sort2_f32(a: &mut f32, b: &mut f32) {
    let lo = a.min(*b);
    let hi = a.max(*b);
    *a = lo;
    *b = hi;
}

/// Exact 19-comparison branchless median of 9 floats (Paeth, Graphics Gems I).
#[inline(always)]
fn median9_f32(p: [f32; 9]) -> f32 {
    let [mut p0, mut p1, mut p2, mut p3, mut p4, mut p5, mut p6, mut p7, mut p8] = p;
    sort2_f32(&mut p1, &mut p2);
    sort2_f32(&mut p4, &mut p5);
    sort2_f32(&mut p7, &mut p8);
    sort2_f32(&mut p0, &mut p1);
    sort2_f32(&mut p3, &mut p4);
    sort2_f32(&mut p6, &mut p7);
    sort2_f32(&mut p1, &mut p2);
    sort2_f32(&mut p4, &mut p5);
    sort2_f32(&mut p7, &mut p8);
    sort2_f32(&mut p0, &mut p3);
    sort2_f32(&mut p5, &mut p8);
    sort2_f32(&mut p4, &mut p7);
    sort2_f32(&mut p3, &mut p6);
    sort2_f32(&mut p1, &mut p4);
    sort2_f32(&mut p2, &mut p5);
    sort2_f32(&mut p4, &mut p7);
    sort2_f32(&mut p4, &mut p2);
    sort2_f32(&mut p6, &mut p4);
    sort2_f32(&mut p4, &mut p2);
    p4
}

const CHROMA_SPATIAL_5X5: [[f32; 5]; 5] = [
    [0.1690, 0.3292, 0.4111, 0.3292, 0.1690],
    [0.3292, 0.6412, 0.8007, 0.6412, 0.3292],
    [0.4111, 0.8007, 1.0000, 0.8007, 0.4111],
    [0.3292, 0.6412, 0.8007, 0.6412, 0.3292],
    [0.1690, 0.3292, 0.4111, 0.3292, 0.1690],
];

const YCBCR_KR: f32 = 0.2126;
const YCBCR_KG: f32 = 0.7152;
const YCBCR_KB: f32 = 0.0722;
const YCBCR_KR_OVER_KG: f32 = YCBCR_KR / YCBCR_KG;
const YCBCR_KB_OVER_KG: f32 = YCBCR_KB / YCBCR_KG;
const CHROMA_INV_SIGMA_Y_SQ: f32 = 1.0 / (0.075 * 0.075);
const CHROMA_INV_SIGMA_C_SQ: f32 = 1.0 / (0.14 * 0.14);

#[inline(always)]
fn rgba_row_to_ycbcr<const BPP: usize>(
    row_bytes: &[u8],
    w: usize,
    y_dst: &mut [f32],
    cb_dst: &mut [f32],
    cr_dst: &mut [f32],
) {
    if BPP == 8 {
        const INV16: f32 = 1.0 / 65535.0;
        for x in 0..w {
            let o = x * 8;
            let r = u16::from_be_bytes([row_bytes[o], row_bytes[o + 1]]) as f32 * INV16;
            let g = u16::from_be_bytes([row_bytes[o + 2], row_bytes[o + 3]]) as f32 * INV16;
            let b = u16::from_be_bytes([row_bytes[o + 4], row_bytes[o + 5]]) as f32 * INV16;
            let y = YCBCR_KR * r + YCBCR_KG * g + YCBCR_KB * b;
            y_dst[x] = y;
            cb_dst[x] = b - y;
            cr_dst[x] = r - y;
        }
    } else {
        const INV8: f32 = 1.0 / 255.0;
        for x in 0..w {
            let o = x * 4;
            let r = row_bytes[o] as f32 * INV8;
            let g = row_bytes[o + 1] as f32 * INV8;
            let b = row_bytes[o + 2] as f32 * INV8;
            let y = YCBCR_KR * r + YCBCR_KG * g + YCBCR_KB * b;
            y_dst[x] = y;
            cb_dst[x] = b - y;
            cr_dst[x] = r - y;
        }
    }
}

#[inline(always)]
fn write_ycbcr_px<const BPP: usize>(yc: f32, cb: f32, cr: f32, dst: &mut [u8]) {
    let r = (yc + cr).clamp(0.0, 1.0);
    let b = (yc + cb).clamp(0.0, 1.0);
    let g = (yc - YCBCR_KR_OVER_KG * cr - YCBCR_KB_OVER_KG * cb).clamp(0.0, 1.0);
    if BPP == 8 {
        let [rh, rl] = ((r * 65535.0 + 0.5) as u16).to_be_bytes();
        let [gh, gl] = ((g * 65535.0 + 0.5) as u16).to_be_bytes();
        let [bh, bl] = ((b * 65535.0 + 0.5) as u16).to_be_bytes();
        dst[0] = rh;
        dst[1] = rl;
        dst[2] = gh;
        dst[3] = gl;
        dst[4] = bh;
        dst[5] = bl;
        dst[6] = 0xFF;
        dst[7] = 0xFF;
    } else {
        dst[0] = (r * 255.0 + 0.5) as u8;
        dst[1] = (g * 255.0 + 0.5) as u8;
        dst[2] = (b * 255.0 + 0.5) as u8;
        dst[3] = 255;
    }
}

/// Fast parallel 5x5 edge-aware YCbCr chroma denoise (3x3 robust median reference +
/// 5x5 luma/chroma bilateral average). Preserves luminance Y strictly while suppressing
/// high-ISO color speckle in both 8-bit (BPP=4) and 16-bit big-endian (BPP=8) RGBA buffers.
fn apply_chroma_denoise_rgba<const BPP: usize>(
    buf: &mut [u8],
    w: usize,
    h: usize,
    cancel: CancelToken,
) -> Result<(), i32> {
    if w == 0 || h == 0 || (w == 1 && h == 1) {
        return Ok(());
    }
    let row_bytes = w * BPP;
    if buf.len() < row_bytes * h {
        return Err(-6);
    }
    const BAND: usize = 64;
    let num_bands = (h + BAND - 1) / BAND;

    // Pre-snapshot the 2 top and 2 bottom halo rows per band so bands execute in parallel with zero races.
    let mut halos = vec![0u8; num_bands * 4 * row_bytes];
    for bi in 0..num_bands {
        let y0 = bi * BAND;
        let y1 = (y0 + BAND).min(h);
        let base = bi * 4 * row_bytes;
        let r_m2 = y0.saturating_sub(2);
        let r_m1 = y0.saturating_sub(1);
        let r_p0 = y1.min(h - 1);
        let r_p1 = (y1 + 1).min(h - 1);
        halos[base..base + row_bytes].copy_from_slice(&buf[r_m2 * row_bytes..(r_m2 + 1) * row_bytes]);
        halos[base + row_bytes..base + 2 * row_bytes].copy_from_slice(&buf[r_m1 * row_bytes..(r_m1 + 1) * row_bytes]);
        halos[base + 2 * row_bytes..base + 3 * row_bytes].copy_from_slice(&buf[r_p0 * row_bytes..(r_p0 + 1) * row_bytes]);
        halos[base + 3 * row_bytes..base + 4 * row_bytes].copy_from_slice(&buf[r_p1 * row_bytes..(r_p1 + 1) * row_bytes]);
    }

    let cancelled = AtomicBool::new(false);
    buf[..row_bytes * h]
        .par_chunks_mut(BAND * row_bytes)
        .enumerate()
        .for_each(|(bi, band_dst)| {
            if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
                cancelled.store(true, Ordering::Relaxed);
                return;
            }
            let rows = band_dst.len() / row_bytes;
            let sh = rows + 4;
            let mut y_buf = vec![0.0f32; sh * w];
            let mut cb_buf = vec![0.0f32; sh * w];
            let mut cr_buf = vec![0.0f32; sh * w];

            let hbase = bi * 4 * row_bytes;
            rgba_row_to_ycbcr::<BPP>(&halos[hbase..hbase + row_bytes], w, &mut y_buf[0..w], &mut cb_buf[0..w], &mut cr_buf[0..w]);
            rgba_row_to_ycbcr::<BPP>(&halos[hbase + row_bytes..hbase + 2 * row_bytes], w, &mut y_buf[w..2 * w], &mut cb_buf[w..2 * w], &mut cr_buf[w..2 * w]);
            for ly in 0..rows {
                let soff = ly * row_bytes;
                let doff = (ly + 2) * w;
                rgba_row_to_ycbcr::<BPP>(
                    &band_dst[soff..soff + row_bytes],
                    w,
                    &mut y_buf[doff..doff + w],
                    &mut cb_buf[doff..doff + w],
                    &mut cr_buf[doff..doff + w],
                );
            }
            let b0 = (rows + 2) * w;
            let b1 = (rows + 3) * w;
            rgba_row_to_ycbcr::<BPP>(&halos[hbase + 2 * row_bytes..hbase + 3 * row_bytes], w, &mut y_buf[b0..b0 + w], &mut cb_buf[b0..b0 + w], &mut cr_buf[b0..b0 + w]);
            rgba_row_to_ycbcr::<BPP>(&halos[hbase + 3 * row_bytes..hbase + 4 * row_bytes], w, &mut y_buf[b1..b1 + w], &mut cb_buf[b1..b1 + w], &mut cr_buf[b1..b1 + w]);

            let filter_border_px = |cy: usize, x: usize, dst_px: &mut [u8]| {
                let cidx = cy * w + x;
                let yc = y_buf[cidx];
                let xm1 = x.saturating_sub(1);
                let xp1 = (x + 1).min(w - 1);
                let rm1 = (cy - 1) * w;
                let r0 = cy * w;
                let rp1 = (cy + 1) * w;
                let cb_ref = median9_f32([
                    cb_buf[rm1 + xm1], cb_buf[rm1 + x], cb_buf[rm1 + xp1],
                    cb_buf[r0 + xm1],  cb_buf[r0 + x],  cb_buf[r0 + xp1],
                    cb_buf[rp1 + xm1], cb_buf[rp1 + x], cb_buf[rp1 + xp1],
                ]);
                let cr_ref = median9_f32([
                    cr_buf[rm1 + xm1], cr_buf[rm1 + x], cr_buf[rm1 + xp1],
                    cr_buf[r0 + xm1],  cr_buf[r0 + x],  cr_buf[r0 + xp1],
                    cr_buf[rp1 + xm1], cr_buf[rp1 + x], cr_buf[rp1 + xp1],
                ]);
                let xs = [
                    x.saturating_sub(2),
                    xm1,
                    x,
                    xp1,
                    (x + 2).min(w - 1),
                ];
                let mut sum_w = 0.0f32;
                let mut sum_cb = 0.0f32;
                let mut sum_cr = 0.0f32;
                for ky in 0..5 {
                    let row_off = (cy + ky - 2) * w;
                    let sw_row = CHROMA_SPATIAL_5X5[ky];
                    for kx in 0..5 {
                        let ni = row_off + xs[kx];
                        let dy = y_buf[ni] - yc;
                        let dcb = cb_buf[ni] - cb_ref;
                        let dcr = cr_buf[ni] - cr_ref;
                        let wy = 1.0 / (1.0 + dy * dy * CHROMA_INV_SIGMA_Y_SQ);
                        let wc = 1.0 / (1.0 + (dcb * dcb + dcr * dcr) * CHROMA_INV_SIGMA_C_SQ);
                        let wt = sw_row[kx] * wy * wc;
                        sum_w += wt;
                        sum_cb += wt * cb_buf[ni];
                        sum_cr += wt * cr_buf[ni];
                    }
                }
                let inv_w = if sum_w > 1e-12 { 1.0 / sum_w } else { 0.0 };
                let cb_out = if inv_w > 0.0 { sum_cb * inv_w } else { cb_ref };
                let cr_out = if inv_w > 0.0 { sum_cr * inv_w } else { cr_ref };
                write_ycbcr_px::<BPP>(yc, cb_out, cr_out, dst_px);
            };

            for ly in 0..rows {
                let cy = ly + 2;
                let dst_row = &mut band_dst[ly * row_bytes..(ly + 1) * row_bytes];
                if w <= 4 {
                    for x in 0..w {
                        filter_border_px(cy, x, &mut dst_row[x * BPP..x * BPP + BPP]);
                    }
                    continue;
                }
                for x in 0..2 {
                    filter_border_px(cy, x, &mut dst_row[x * BPP..x * BPP + BPP]);
                }
                let rm2 = (cy - 2) * w;
                let rm1 = (cy - 1) * w;
                let r0 = cy * w;
                let rp1 = (cy + 1) * w;
                let rp2 = (cy + 2) * w;
                let row_offs = [rm2, rm1, r0, rp1, rp2];
                for x in 2..(w - 2) {
                    let yc = y_buf[r0 + x];
                    let cb_ref = median9_f32([
                        cb_buf[rm1 + x - 1], cb_buf[rm1 + x], cb_buf[rm1 + x + 1],
                        cb_buf[r0 + x - 1],  cb_buf[r0 + x],  cb_buf[r0 + x + 1],
                        cb_buf[rp1 + x - 1], cb_buf[rp1 + x], cb_buf[rp1 + x + 1],
                    ]);
                    let cr_ref = median9_f32([
                        cr_buf[rm1 + x - 1], cr_buf[rm1 + x], cr_buf[rm1 + x + 1],
                        cr_buf[r0 + x - 1],  cr_buf[r0 + x],  cr_buf[r0 + x + 1],
                        cr_buf[rp1 + x - 1], cr_buf[rp1 + x], cr_buf[rp1 + x + 1],
                    ]);
                    let mut sum_w = 0.0f32;
                    let mut sum_cb = 0.0f32;
                    let mut sum_cr = 0.0f32;
                    for ky in 0..5 {
                        let base = row_offs[ky] + x - 2;
                        let sw_row = CHROMA_SPATIAL_5X5[ky];
                        for kx in 0..5 {
                            let ni = base + kx;
                            let dy = y_buf[ni] - yc;
                            let dcb = cb_buf[ni] - cb_ref;
                            let dcr = cr_buf[ni] - cr_ref;
                            let wy = 1.0 / (1.0 + dy * dy * CHROMA_INV_SIGMA_Y_SQ);
                            let wc = 1.0 / (1.0 + (dcb * dcb + dcr * dcr) * CHROMA_INV_SIGMA_C_SQ);
                            let wt = sw_row[kx] * wy * wc;
                            sum_w += wt;
                            sum_cb += wt * cb_buf[ni];
                            sum_cr += wt * cr_buf[ni];
                        }
                    }
                    let inv_w = if sum_w > 1e-12 { 1.0 / sum_w } else { 0.0 };
                    let cb_out = if inv_w > 0.0 { sum_cb * inv_w } else { cb_ref };
                    let cr_out = if inv_w > 0.0 { sum_cr * inv_w } else { cr_ref };
                    write_ycbcr_px::<BPP>(yc, cb_out, cr_out, &mut dst_row[x * BPP..x * BPP + BPP]);
                }
                for x in (w - 2)..w {
                    filter_border_px(cy, x, &mut dst_row[x * BPP..x * BPP + BPP]);
                }
            }
        });
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

fn clamp_rect(rect: Rect, full_w: usize, full_h: usize) -> Option<Rect> {
    if full_w == 0 || full_h == 0 {
        return None;
    }
    let x0 = rect.p.x.min(full_w);
    let y0 = rect.p.y.min(full_h);
    let x1 = rect.p.x.saturating_add(rect.d.w).min(full_w);
    let y1 = rect.p.y.saturating_add(rect.d.h).min(full_h);
    if x1 <= x0 || y1 <= y0 {
        return None;
    }
    Some(Rect::new(Point::new(x0, y0), Dim2::new(x1 - x0, y1 - y0)))
}

fn resolve_crop_rect(raw: &RawImage) -> Rect {
    let full = Rect::new(Point::new(0, 0), Dim2::new(raw.width, raw.height));
    let active = raw
        .active_area
        .and_then(|r| clamp_rect(r, raw.width, raw.height))
        .unwrap_or(full);
    match raw.crop_area {
        Some(crop) => clamp_rect(crop, raw.width, raw.height).unwrap_or(active),
        None => active,
    }
}

fn develop_intermediate_linear(raw: &RawImage) -> Result<Intermediate, i32> {
    let dev = RawDevelop::new_with(&[
        ProcessingStep::Rescale,
        ProcessingStep::Demosaic,
        ProcessingStep::FujiRotate,
        ProcessingStep::CropActiveArea,
        ProcessingStep::CropDefault,
    ]);
    dev.develop_intermediate(raw).map_err(|_| -20)
}

fn fuji_calc_dimension(width: usize, fuji_rotation_width: usize) -> (usize, usize) {
    let t = fuji_rotation_width as f64;
    let s = width as f64;
    let crop_w = (t * std::f64::consts::SQRT_2).floor() as usize;
    let crop_h = ((s - t) * std::f64::consts::SQRT_2).floor() as usize;
    if crop_w > crop_h {
        (crop_w, crop_h)
    } else {
        (crop_h, crop_w)
    }
}

fn prepare_raw(raw: RawImage, calib: DngColorCalib, half_size: bool) -> Result<PreparedRaw, i32> {
    if raw.width == 0 || raw.height == 0 || (raw.width as u64) * (raw.height as u64) > MAX_PIXELS {
        return Err(-5);
    }
    let bayer_fast = matches!(
        (&raw.photometric, &raw.data),
        (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples))
            if raw.cpp == 1
                && raw.fuji_rotation_width.is_none()
                && cfg.cfa.is_rgb()
                && cfg.sensor == SensorType::Bayer
                && samples.len() >= raw.width * raw.height
    );
    let fuji_bayer_fast = !bayer_fast
        && matches!(
            (&raw.photometric, &raw.data),
            (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples))
                if raw.cpp == 1
                    && raw.fuji_rotation_width.is_some()
                    && raw.active_area.is_none()
                    && cfg.cfa.is_rgb()
                    && cfg.sensor == SensorType::Bayer
                    && samples.len() >= raw.width * raw.height
        );
    let xtrans_fast = !bayer_fast
        && !fuji_bayer_fast
        && matches!(
            (&raw.photometric, &raw.data),
            (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples))
                if raw.cpp == 1
                    && raw.fuji_rotation_width.is_none()
                    && cfg.cfa.is_rgb()
                    && cfg.sensor == SensorType::Xtrans
                    && samples.len() >= raw.width * raw.height
        );
    let roi = resolve_crop_rect(&raw);
    let orient_code = raw.orientation.to_u16();
    let orient_code = if (2..=8).contains(&orient_code) { orient_code } else { 1 };

    let mut fuji_rot_dim = (0usize, 0usize);
    let mut fuji_crop = Rect::new(Point::new(0, 0), Dim2::new(0, 0));
    let mut fuji_extra_rotate = false;

    let (un_w, un_h, orig_w, orig_h, pre_inter) = if bayer_fast || xtrans_fast {
        let (ow, oh) = if half_size && roi.d.w >= 4 && roi.d.h >= 4 {
            (roi.d.w / 2, roi.d.h / 2)
        } else {
            (roi.d.w, roi.d.h)
        };
        (ow, oh, roi.d.w, roi.d.h, None)
    } else if fuji_bayer_fast {
        fuji_extra_rotate = raw.camera.find_hint("fuji_rotate_90cw");
        let rot_src_w = if fuji_extra_rotate { raw.height } else { raw.width };
        let fuji_w = raw.fuji_rotation_width.unwrap();
        let (rot_w, rot_h) = fuji_calc_dimension(rot_src_w, fuji_w);
        if rot_w == 0 || rot_h == 0 || (rot_w as u64) * (rot_h as u64) > MAX_PIXELS {
            return Err(-21);
        }
        fuji_rot_dim = (rot_w, rot_h);
        let full_rot = Rect::new(Point::new(0, 0), Dim2::new(rot_w, rot_h));
        fuji_crop = match raw.crop_area {
            Some(c) => clamp_rect(c, rot_w, rot_h).unwrap_or(full_rot),
            None => full_rot,
        };
        let (ow, oh) = if half_size && fuji_crop.d.w >= 4 && fuji_crop.d.h >= 4 {
            (fuji_crop.d.w / 2, fuji_crop.d.h / 2)
        } else {
            (fuji_crop.d.w, fuji_crop.d.h)
        };
        (ow, oh, fuji_crop.d.w, fuji_crop.d.h, None)
    } else {
        let inter = develop_intermediate_linear(&raw)?;
        let dim = inter.dim();
        if dim.w == 0 || dim.h == 0 || (dim.w as u64) * (dim.h as u64) > MAX_PIXELS {
            return Err(-21);
        }
        let (ow, oh) = if half_size && dim.w >= 4 && dim.h >= 4 {
            (dim.w / 2, dim.h / 2)
        } else {
            (dim.w, dim.h)
        };
        (ow, oh, dim.w, dim.h, Some(inter))
    };

    if un_w == 0 || un_h == 0 || (un_w as u64) * (un_h as u64) > MAX_PIXELS {
        return Err(-10);
    }
    let (out_w, out_h, f_orig_w, f_orig_h) = if orient_code >= 5 {
        (un_h as u32, un_w as u32, orig_h as u32, orig_w as u32)
    } else {
        (un_w as u32, un_h as u32, orig_w as u32, orig_h as u32)
    };
    Ok(PreparedRaw {
        raw,
        calib,
        half_size,
        bayer_fast,
        fuji_bayer_fast,
        xtrans_fast,
        fuji_rot_dim,
        fuji_crop,
        fuji_extra_rotate,
        roi,
        out_w,
        out_h,
        orig_w: f_orig_w,
        orig_h: f_orig_h,
        orient_code,
        pre_inter,
        disable_auto_exposure: false,
        chroma_denoise: false,
    })
}

/// Writes an unoriented band of rows `[y_base..y_base+rows)` into `dst` with orientation fused.
/// For `orient 1..4`, callers write straight into `dst`; for `orient 5..8`, this scatters via 32x32
/// L1-hot tiles so transpose never thrashes DRAM or allocates a full-frame temporary image.
#[inline]
fn scatter_band_transposed<const BPP: usize>(
    band: &[u8],
    dst: &mut [u8],
    sw: usize,
    sh: usize,
    y_base: usize,
    rows: usize,
    orient: u16,
) {
    let dw = sh;
    let dst_stride = dw * BPP;
    let flip_x = orient == 6 || orient == 7; // dx = sh - 1 - (y_base + ly)
    let flip_y = orient == 7 || orient == 8; // dy = sw - 1 - sx
    let (dx_start, dx_end) = if flip_x {
        (sh - y_base - rows, sh - y_base)
    } else {
        (y_base, y_base + rows)
    };
    const TILE: usize = 32;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let band_stride = sw * BPP;
    let mut ty = 0;
    while ty < sw {
        let ty_end = (ty + TILE).min(sw);
        let mut tx = dx_start;
        while tx < dx_end {
            let tx_end = (tx + TILE).min(dx_end);
            for dy in ty..ty_end {
                let sx = if flip_y { sw - 1 - dy } else { dy };
                let row_ptr = (dst_ptr + dy * dst_stride + tx * BPP) as *mut u8;
                let mut ly = if flip_x {
                    (sh - 1 - y_base) - tx
                } else {
                    tx - y_base
                };
                let step = if flip_x { -1isize } else { 1isize };
                for dx_off in 0..(tx_end - tx) {
                    let si = ly * band_stride + sx * BPP;
                    unsafe {
                        ptr::copy_nonoverlapping(band.as_ptr().add(si), row_ptr.add(dx_off * BPP), BPP);
                    }
                    ly = (ly as isize + step) as usize;
                }
            }
            tx = tx_end;
        }
        ty = ty_end;
    }
}

#[inline(always)]
fn write_oriented_row_1_to_4<const BPP: usize>(
    src_row: &[u8],
    dst_ptr: usize,
    sw: usize,
    sh: usize,
    y: usize,
    orient: u16,
) {
    let row_bytes = sw * BPP;
    let dy = if orient == 3 || orient == 4 { sh - 1 - y } else { y };
    let drow = unsafe { std::slice::from_raw_parts_mut((dst_ptr + dy * row_bytes) as *mut u8, row_bytes) };
    if orient == 2 || orient == 3 {
        for x in 0..sw {
            let si = (sw - 1 - x) * BPP;
            let di = x * BPP;
            drow[di..di + BPP].copy_from_slice(&src_row[si..si + BPP]);
        }
    } else {
        drow.copy_from_slice(src_row);
    }
}

#[inline(always)]
fn normalize_bayer_row_core(
    src_u16: &[u16],
    raw_w: usize,
    x0: usize,
    w: usize,
    sy: usize,
    bl: &[f32; 4],
    scale: &[f32; 4],
    dst: &mut [f32],
) {
    let srow = &src_u16[sy * raw_w + x0..sy * raw_w + x0 + w];
    let dst = &mut dst[..w];
    let b_row = (sy & 1) * 2;
    let px0 = x0 & 1;
    let b0 = bl[b_row + px0];
    let s0 = scale[b_row + px0];
    let b1 = bl[b_row + (px0 ^ 1)];
    let s1 = scale[b_row + (px0 ^ 1)];
    let mut x = 0;
    while x + 1 < w {
        let v0 = (srow[x] as f32 - b0) * s0;
        let v1 = (srow[x + 1] as f32 - b1) * s1;
        dst[x] = if v0 > 0.0 { v0 } else { 0.0 };
        dst[x + 1] = if v1 > 0.0 { v1 } else { 0.0 };
        x += 2;
    }
    if x < w {
        let v0 = (srow[x] as f32 - b0) * s0;
        dst[x] = if v0 > 0.0 { v0 } else { 0.0 };
    }
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn normalize_bayer_row_avx2(
    src_u16: &[u16],
    raw_w: usize,
    x0: usize,
    w: usize,
    sy: usize,
    bl: &[f32; 4],
    scale: &[f32; 4],
    dst: &mut [f32],
) {
    use std::arch::x86_64::*;
    let srow = &src_u16[sy * raw_w + x0..sy * raw_w + x0 + w];
    let dst = &mut dst[..w];
    let b_row = (sy & 1) * 2;
    let px0 = x0 & 1;
    let b0 = bl[b_row + px0];
    let s0 = scale[b_row + px0];
    let b1 = bl[b_row + (px0 ^ 1)];
    let s1 = scale[b_row + (px0 ^ 1)];
    let vb = _mm256_setr_ps(b0, b1, b0, b1, b0, b1, b0, b1);
    let vs = _mm256_setr_ps(s0, s1, s0, s1, s0, s1, s0, s1);
    let zero = _mm256_setzero_ps();
    let sp = srow.as_ptr();
    let dp = dst.as_mut_ptr();
    let mut x = 0usize;
    while x + 8 <= w {
        let u16v = _mm_loadu_si128(sp.add(x) as *const __m128i);
        let i32v = _mm256_cvtepu16_epi32(u16v);
        let f32v = _mm256_cvtepi32_ps(i32v);
        let norm = _mm256_max_ps(zero, _mm256_mul_ps(_mm256_sub_ps(f32v, vb), vs));
        _mm256_storeu_ps(dp.add(x), norm);
        x += 8;
    }
    while x + 1 < w {
        let v0 = (srow[x] as f32 - b0) * s0;
        let v1 = (srow[x + 1] as f32 - b1) * s1;
        dst[x] = if v0 > 0.0 { v0 } else { 0.0 };
        dst[x + 1] = if v1 > 0.0 { v1 } else { 0.0 };
        x += 2;
    }
    if x < w {
        let v0 = (srow[x] as f32 - b0) * s0;
        dst[x] = if v0 > 0.0 { v0 } else { 0.0 };
    }
}

#[inline(always)]
fn normalize_bayer_row_with_gain(
    src_u16: &[u16],
    raw_w: usize,
    x0: usize,
    w: usize,
    sy: usize,
    bl: &[f32; 4],
    scale: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    dst: &mut [f32],
) {
    normalize_bayer_row(src_u16, raw_w, x0, w, sy, bl, scale, dst);
    apply_dng_gain_maps_row(gain_maps, active_origin, sy, x0, &mut dst[..w]);
}

#[inline(always)]
fn normalize_bayer_row(
    src_u16: &[u16],
    raw_w: usize,
    x0: usize,
    w: usize,
    sy: usize,
    bl: &[f32; 4],
    scale: &[f32; 4],
    dst: &mut [f32],
) {
    #[cfg(target_arch = "x86_64")]
    {
        if has_avx2_fma() {
            unsafe { normalize_bayer_row_avx2(src_u16, raw_w, x0, w, sy, bl, scale, dst) };
            return;
        }
    }
    normalize_bayer_row_core(src_u16, raw_w, x0, w, sy, bl, scale, dst);
}

#[inline(always)]
fn sample_border_bilinear(
    plane_row: impl Fn(usize) -> *const f32,
    w: usize,
    h: usize,
    x: usize,
    y: usize,
    cfa: &CFA,
    cfa_ox: usize,
    cfa_oy: usize,
) -> [f32; 3] {
    let mut sum = [0.0f32; 3];
    let mut cnt = [0.0f32; 3];
    let cc = cfa.color_at(y + cfa_oy, x + cfa_ox);
    if cc < 3 {
        let v = unsafe { *plane_row(y).add(x) };
        sum[cc] = v;
        cnt[cc] = 1.0;
    }
    let y0 = y.saturating_sub(1);
    let y1 = (y + 1).min(h - 1);
    let x0 = x.saturating_sub(1);
    let x1 = (x + 1).min(w - 1);
    for ny in y0..=y1 {
        let p = plane_row(ny);
        for nx in x0..=x1 {
            if nx == x && ny == y {
                continue;
            }
            let c = cfa.color_at(ny + cfa_oy, nx + cfa_ox);
            if c < 3 && c != cc {
                sum[c] += unsafe { *p.add(nx) };
                cnt[c] += 1.0;
            }
        }
    }
    [
        if cnt[0] > 0.0 { sum[0] / cnt[0] } else { 0.0 },
        if cnt[1] > 0.0 { sum[1] / cnt[1] } else { 0.0 },
        if cnt[2] > 0.0 { sum[2] / cnt[2] } else { 0.0 },
    ]
}

#[inline(always)]
fn bayer_half_row_rgb(
    n0: &[f32],
    n1: &[f32],
    out_w: usize,
    phase: u8,
    colors: [usize; 4],
    r_out: &mut [f32],
    g_out: &mut [f32],
    b_out: &mut [f32],
) {
    match phase {
        0 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                r_out[ox] = n0[sx];
                g_out[ox] = (n0[sx + 1] + n1[sx]) * 0.5;
                b_out[ox] = n1[sx + 1];
            }
        }
        1 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                b_out[ox] = n0[sx];
                g_out[ox] = (n0[sx + 1] + n1[sx]) * 0.5;
                r_out[ox] = n1[sx + 1];
            }
        }
        2 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                g_out[ox] = (n0[sx] + n1[sx + 1]) * 0.5;
                r_out[ox] = n0[sx + 1];
                b_out[ox] = n1[sx];
            }
        }
        3 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                g_out[ox] = (n0[sx] + n1[sx + 1]) * 0.5;
                b_out[ox] = n0[sx + 1];
                r_out[ox] = n1[sx];
            }
        }
        _ => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let vals = [n0[sx], n0[sx + 1], n1[sx], n1[sx + 1]];
                let (mut r, mut g, mut gc, mut b) = (0.0f32, 0.0f32, 0.0f32, 0.0f32);
                for i in 0..4 {
                    match colors[i] {
                        0 => r += vals[i],
                        1 => {
                            g += vals[i];
                            gc += 1.0;
                        }
                        2 => b += vals[i],
                        _ => {}
                    }
                }
                r_out[ox] = r;
                g_out[ox] = if gc > 0.0 { g / gc } else { 0.0 };
                b_out[ox] = b;
            }
        }
    }
}

fn demosaic_bayer_half_into<const BPP: usize, E: PixelEnc>(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    let x0 = roi.p.x;
    let y0 = roi.p.y;
    let out_w = roi.d.w / 2;
    let out_h = roi.d.h / 2;
    if out_w == 0 || out_h == 0 || x0 + out_w * 2 > raw_w || y0 + out_h * 2 > raw_h {
        return Err(-10);
    }
    let scale = [
        wb[cfa.color_at(0, 0).min(3)] / (wl[0] - bl[0]).max(1.0),
        wb[cfa.color_at(0, 1).min(3)] / (wl[1] - bl[1]).max(1.0),
        wb[cfa.color_at(1, 0).min(3)] / (wl[2] - bl[2]).max(1.0),
        wb[cfa.color_at(1, 1).min(3)] / (wl[3] - bl[3]).max(1.0),
    ];
    let clip = [wb[0], wb[1], wb[2]];
    let cfa_x = x0 & 1;
    let cfa_y = y0 & 1;
    let colors = [
        cfa.color_at(cfa_y, cfa_x),
        cfa.color_at(cfa_y, cfa_x + 1),
        cfa.color_at(cfa_y + 1, cfa_x),
        cfa.color_at(cfa_y + 1, cfa_x + 1),
    ];
    let phase = match colors {
        [0, 1, 1, 2] => 0u8,
        [2, 1, 1, 0] => 1u8,
        [1, 0, 2, 1] => 2u8,
        [1, 2, 0, 1] => 3u8,
        _ => 4u8,
    };
    let row_bytes = out_w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let cancelled = AtomicBool::new(false);
    const BAND: usize = 32;
    let num_bands = (out_h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let y_start = bi * BAND;
        let rows = (out_h - y_start).min(BAND);
        let mut n0 = vec![0.0f32; out_w * 2];
        let mut n1 = vec![0.0f32; out_w * 2];
        let mut r_row = vec![0.0f32; out_w];
        let mut g_row = vec![0.0f32; out_w];
        let mut b_row = vec![0.0f32; out_w];
        let mut band_tmp = if orient >= 5 { vec![0u8; row_bytes * rows] } else { Vec::new() };
        let mut row_tmp = if (2..=4).contains(&orient) { vec![0u8; row_bytes] } else { Vec::new() };

        for ly in 0..rows {
            let oy = y_start + ly;
            let sy0 = y0 + oy * 2;
            let sy1 = sy0 + 1;
            normalize_bayer_row_with_gain(data, raw_w, x0, out_w * 2, sy0, bl, &scale, gain_maps, active_origin, &mut n0);
            normalize_bayer_row_with_gain(data, raw_w, x0, out_w * 2, sy1, bl, &scale, gain_maps, active_origin, &mut n1);
            bayer_half_row_rgb(&n0, &n1, out_w, phase, colors, &mut r_row, &mut g_row, &mut b_row);
            process_rgb_strip_plan(&mut r_row, &mut g_row, &mut b_row, clip, plan);

            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + oy * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };
            encode_tonemapped_strip::<BPP, E>(&r_row, &g_row, &b_row, enc, out_row);
            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        }
        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, out_w, out_h, y_start, rows, orient);
        }
    });
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

#[inline(always)]
fn mhc_strip_interior_core(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    r_out: &mut [f32],
    g_out: &mut [f32],
    b_out: &mut [f32],
) -> usize {
    let mut x = 2usize;
    match row_kind {
        0 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                r_out[x] = c;
                g_out[x] = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                b_out[x] = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                r_out[x1] = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                g_out[x1] = c;
                b_out[x1] = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                x += 2;
            }
        }
        1 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                r_out[x] = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                g_out[x] = c;
                b_out[x] = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                r_out[x1] = c;
                g_out[x1] = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                b_out[x1] = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                x += 2;
            }
        }
        2 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                r_out[x] = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                g_out[x] = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                b_out[x] = c;

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                r_out[x1] = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                g_out[x1] = c;
                b_out[x1] = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                x += 2;
            }
        }
        _ => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                r_out[x] = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                g_out[x] = c;
                b_out[x] = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                r_out[x1] = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                g_out[x1] = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                b_out[x1] = c;
                x += 2;
            }
        }
    }
    x
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn mhc_strip_interior_avx2(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    r_out: &mut [f32],
    g_out: &mut [f32],
    b_out: &mut [f32],
) -> usize {
    mhc_strip_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, r_out, g_out, b_out)
}

/// 5-row L2-cache-resident streaming Malvar-He-Cutler 5x5 demosaic with pre-demosaic WB,
/// decoupled 8-wide AVX2+FMA highlight+matrix strip pipeline, and fused orientation.
fn demosaic_bayer_full_mhc_into<const BPP: usize, E: PixelEnc>(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    let w = roi.d.w;
    let h = roi.d.h;
    if w == 0 || h == 0 || roi.p.x + w > raw_w || roi.p.y + h > raw_h {
        return Err(-12);
    }
    let scale = [
        wb[cfa.color_at(0, 0).min(3)] / (wl[0] - bl[0]).max(1.0),
        wb[cfa.color_at(0, 1).min(3)] / (wl[1] - bl[1]).max(1.0),
        wb[cfa.color_at(1, 0).min(3)] / (wl[2] - bl[2]).max(1.0),
        wb[cfa.color_at(1, 1).min(3)] / (wl[3] - bl[3]).max(1.0),
    ];
    let clip = [wb[0], wb[1], wb[2]];
    let cfa_ox = roi.p.x & 1;
    let cfa_oy = roi.p.y & 1;
    let row0_has_r = cfa.color_at(cfa_oy, cfa_ox) == 0 || cfa.color_at(cfa_oy, cfa_ox + 1) == 0;
    let row_bytes = w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let cancelled = AtomicBool::new(false);

    const BAND: usize = 32;
    let num_bands = (h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let y_start = bi * BAND;
        let rows = (h - y_start).min(BAND);
        let mut ring = vec![0.0f32; w * 5];
        let mut slot = [0usize, 1, 2, 3, 4];
        let mut r_row = vec![0.0f32; w];
        let mut g_row = vec![0.0f32; w];
        let mut b_row = vec![0.0f32; w];

        let load_row = |ry: isize, buf: &mut [f32]| {
            let cy = ry.clamp(0, (h - 1) as isize) as usize;
            normalize_bayer_row_with_gain(data, raw_w, roi.p.x, w, roi.p.y + cy, bl, &scale, gain_maps, active_origin, buf);
        };
        for k in 0..5isize {
            let ry = y_start as isize + k - 2;
            let off = slot[k as usize] * w;
            load_row(ry, &mut ring[off..off + w]);
        }

        let mut band_tmp = if orient >= 5 { vec![0u8; row_bytes * rows] } else { Vec::new() };
        let mut row_tmp = if (2..=4).contains(&orient) { vec![0u8; row_bytes] } else { Vec::new() };

        for ly in 0..rows {
            let y = y_start + ly;
            if ly > 0 {
                slot.rotate_left(1);
                let new_off = slot[4] * w;
                load_row(y as isize + 2, &mut ring[new_off..new_off + w]);
            }

            let rm2 = &ring[slot[0] * w..slot[0] * w + w];
            let rm1 = &ring[slot[1] * w..slot[1] * w + w];
            let r0 = &ring[slot[2] * w..slot[2] * w + w];
            let rp1 = &ring[slot[3] * w..slot[3] * w + w];
            let rp2 = &ring[slot[4] * w..slot[4] * w + w];
            let row_at = |ny: usize| -> *const f32 {
                let dy = ny as isize - y as isize;
                let si = (dy + 2).clamp(0, 4) as usize;
                ring[slot[si] * w..].as_ptr()
            };

            if y < 2 || y + 2 >= h || w <= 4 {
                for x in 0..w {
                    let rgb = sample_border_bilinear(row_at, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    r_row[x] = rgb[0];
                    g_row[x] = rgb[1];
                    b_row[x] = rgb[2];
                }
            } else {
                for x in 0..2 {
                    let rgb = sample_border_bilinear(row_at, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    r_row[x] = rgb[0];
                    g_row[x] = rgb[1];
                    b_row[x] = rgb[2];
                }
                let is_r_row = if (y & 1) == 0 { row0_has_r } else { !row0_has_r };
                let c0 = cfa.color_at(y + cfa_oy, cfa_ox);
                let row_kind = match (is_r_row, c0) {
                    (true, 0) => 0u8,
                    (true, _) => 1u8,
                    (false, 2) => 2u8,
                    (false, _) => 3u8,
                };
                #[cfg(target_arch = "x86_64")]
                let x = if has_avx2_fma() {
                    unsafe { mhc_strip_interior_avx2(rm2, rm1, r0, rp1, rp2, w, row_kind, &mut r_row, &mut g_row, &mut b_row) }
                } else {
                    mhc_strip_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, &mut r_row, &mut g_row, &mut b_row)
                };
                #[cfg(not(target_arch = "x86_64"))]
                let x = mhc_strip_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, &mut r_row, &mut g_row, &mut b_row);
                for bx in x..w {
                    let rgb = sample_border_bilinear(row_at, w, h, bx, y, cfa, cfa_ox, cfa_oy);
                    r_row[bx] = rgb[0];
                    g_row[bx] = rgb[1];
                    b_row[bx] = rgb[2];
                }
            }

            process_rgb_strip_plan(&mut r_row, &mut g_row, &mut b_row, clip, plan);
            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + y * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };
            encode_tonemapped_strip::<BPP, E>(&r_row, &g_row, &b_row, enc, out_row);
            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, w, h, y, orient);
            }
        }

        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, w * h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, w, h, y_start, rows, orient);
        }
    });

    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

#[inline(always)]
fn reflect_cfa_coord(i: isize, len: usize) -> usize {
    if i < 0 {
        ((-i) as usize).min(len - 1)
    } else if (i as usize) >= len {
        let over = (i as usize) - (len - 1);
        let t = (len - 1).saturating_sub(over);
        if ((t ^ (i as usize)) & 1) != 0 {
            if t > 0 { t - 1 } else if t + 1 < len { t + 1 } else { t }
        } else {
            t
        }
    } else {
        i as usize
    }
}

#[inline(always)]
fn rcd_tile_core(
    cfa_tile: &[f32],
    tw: usize,
    th: usize,
    tile_cfa_ox: usize,
    tile_cfa_oy: usize,
    cfa: &CFA,
    vh_raw: &mut [f32],
    vh_dir: &mut [f32],
    r_plane: &mut [f32],
    g_plane: &mut [f32],
    b_plane: &mut [f32],
) {
    let eps = 1e-10f32;
    // Pass 1: Vertical vs Horizontal directional discrimination
    for y in 3..(th - 3) {
        let row = y * tw;
        let rm3 = (y - 3) * tw;
        let rm2 = (y - 2) * tw;
        let rm1 = (y - 1) * tw;
        let rp1 = (y + 1) * tw;
        let rp2 = (y + 2) * tw;
        let rp3 = (y + 3) * tw;
        for x in 3..(tw - 3) {
            let c = cfa_tile[row + x];
            let v1 = cfa_tile[rm1 + x] - cfa_tile[rp1 + x];
            let v2 = cfa_tile[rm2 + x] - c;
            let v3 = cfa_tile[rp2 + x] - c;
            let v4 = cfa_tile[rm3 + x] - cfa_tile[rm1 + x];
            let v5 = cfa_tile[rp3 + x] - cfa_tile[rp1 + x];
            let v_stat = v1 * v1 + 0.5 * (v2 * v2 + v3 * v3) + 0.25 * (v4 * v4 + v5 * v5);

            let h1 = cfa_tile[row + x - 1] - cfa_tile[row + x + 1];
            let h2 = cfa_tile[row + x - 2] - c;
            let h3 = cfa_tile[row + x + 2] - c;
            let h4 = cfa_tile[row + x - 3] - cfa_tile[row + x - 1];
            let h5 = cfa_tile[row + x + 3] - cfa_tile[row + x + 1];
            let h_stat = h1 * h1 + 0.5 * (h2 * h2 + h3 * h3) + 0.25 * (h4 * h4 + h5 * h5);

            vh_raw[row + x] = v_stat / (v_stat + h_stat + eps);
        }
    }

    // Pass 2: 3x3 smoothing of VH_Dir for coherent edge locking
    for y in 4..(th - 4) {
        let row = y * tw;
        let rm1 = (y - 1) * tw;
        let rp1 = (y + 1) * tw;
        for x in 4..(tw - 4) {
            let s = vh_raw[row + x] * 4.0
                + (vh_raw[rm1 + x] + vh_raw[rp1 + x] + vh_raw[row + x - 1] + vh_raw[row + x + 1]) * 2.0
                + (vh_raw[rm1 + x - 1] + vh_raw[rm1 + x + 1] + vh_raw[rp1 + x - 1] + vh_raw[rp1 + x + 1]);
            vh_dir[row + x] = s * (1.0 / 16.0);
        }
    }

    // Copy known CFA values into G/R/B planes
    for y in 3..(th - 3) {
        let row = y * tw;
        let c0 = cfa.color_at(y + tile_cfa_oy, tile_cfa_ox);
        let c1 = cfa.color_at(y + tile_cfa_oy, tile_cfa_ox + 1);
        for x in 3..(tw - 3) {
            let col = if (x & 1) == 0 { c0 } else { c1 };
            let v = cfa_tile[row + x];
            match col {
                0 => r_plane[row + x] = v,
                1 => g_plane[row + x] = v,
                _ => b_plane[row + x] = v,
            }
        }
    }

    // Pass 3: Directional inverse-gradient Green interpolation at R/B pixels
    for y in 4..(th - 4) {
        let row = y * tw;
        let rm3 = (y - 3) * tw;
        let rm2 = (y - 2) * tw;
        let rm1 = (y - 1) * tw;
        let rp1 = (y + 1) * tw;
        let rp2 = (y + 2) * tw;
        let rp3 = (y + 3) * tw;
        let c0 = cfa.color_at(y + tile_cfa_oy, tile_cfa_ox);
        let start_x = if c0 == 1 { 5 } else { 4 };
        let mut x = start_x;
        while x < tw - 4 {
            let c = cfa_tile[row + x];
            let gn = cfa_tile[rm1 + x];
            let gs = cfa_tile[rp1 + x];
            let gw = cfa_tile[row + x - 1];
            let ge = cfa_tile[row + x + 1];
            let cn2 = cfa_tile[rm2 + x];
            let cs2 = cfa_tile[rp2 + x];
            let cw2 = cfa_tile[row + x - 2];
            let ce2 = cfa_tile[row + x + 2];
            let gn3 = cfa_tile[rm3 + x];
            let gs3 = cfa_tile[rp3 + x];
            let gw3 = cfa_tile[row + x - 3];
            let ge3 = cfa_tile[row + x + 3];

            let g_ns = (gn - gs).abs();
            let g_we = (gw - ge).abs();
            let n_grad = 1e-6 + g_ns + (c - cn2).abs() + 0.5 * (gn - gn3).abs();
            let s_grad = 1e-6 + g_ns + (c - cs2).abs() + 0.5 * (gs - gs3).abs();
            let w_grad = 1e-6 + g_we + (c - cw2).abs() + 0.5 * (gw - gw3).abs();
            let e_grad = 1e-6 + g_we + (c - ce2).abs() + 0.5 * (ge - ge3).abs();

            let n_est = gn + 0.5 * (c - cn2);
            let s_est = gs + 0.5 * (c - cs2);
            let w_est = gw + 0.5 * (c - cw2);
            let e_est = ge + 0.5 * (c - ce2);

            let ng2 = n_grad * n_grad;
            let sg2 = s_grad * s_grad;
            let wg2 = w_grad * w_grad;
            let eg2 = e_grad * e_grad;

            let g_v = (n_est * sg2 + s_est * ng2) / (ng2 + sg2);
            let g_h = (w_est * eg2 + e_est * wg2) / (wg2 + eg2);
            let d = vh_dir[row + x];
            g_plane[row + x] = (g_v * (1.0 - d) + g_h * d).max(0.0);
            x += 2;
        }
    }

    // Pass 4: Diagonal PQ-directional R-at-B and B-at-R color-difference interpolation
    for y in 5..(th - 5) {
        let row = y * tw;
        let rm2 = (y - 2) * tw;
        let rm1 = (y - 1) * tw;
        let rp1 = (y + 1) * tw;
        let rp2 = (y + 2) * tw;
        let c0 = cfa.color_at(y + tile_cfa_oy, tile_cfa_ox);
        let is_r_row = c0 == 0 || cfa.color_at(y + tile_cfa_oy, tile_cfa_ox + 1) == 0;
        let start_x = if c0 == 1 { 5 } else { 6 };
        let mut x = start_x;
        while x < tw - 5 {
            let c = cfa_tile[row + x];
            let gc = g_plane[row + x];
            let nw = cfa_tile[rm1 + x - 1] - g_plane[rm1 + x - 1];
            let ne = cfa_tile[rm1 + x + 1] - g_plane[rm1 + x + 1];
            let sw = cfa_tile[rp1 + x - 1] - g_plane[rp1 + x - 1];
            let se = cfa_tile[rp1 + x + 1] - g_plane[rp1 + x + 1];

            let p_grad = 1e-6 + (nw - se).abs() + (c - cfa_tile[rm2 + x - 2]).abs() + (c - cfa_tile[rp2 + x + 2]).abs();
            let q_grad = 1e-6 + (ne - sw).abs() + (c - cfa_tile[rm2 + x + 2]).abs() + (c - cfa_tile[rp2 + x - 2]).abs();
            let pg2 = p_grad * p_grad;
            let qg2 = q_grad * q_grad;
            let diff = (0.5 * (nw + se) * qg2 + 0.5 * (ne + sw) * pg2) / (pg2 + qg2);
            let val = (gc + diff).max(0.0);
            if is_r_row {
                b_plane[row + x] = val;
            } else {
                r_plane[row + x] = val;
            }
            x += 2;
        }
    }

    // Pass 5: VH-directional R and B interpolation at G sites using full color differences
    for y in 6..(th - 6) {
        let row = y * tw;
        let rm1 = (y - 1) * tw;
        let rp1 = (y + 1) * tw;
        let c0 = cfa.color_at(y + tile_cfa_oy, tile_cfa_ox);
        let start_x = if c0 == 1 { 6 } else { 7 };
        let mut x = start_x;
        while x < tw - 6 {
            let gc = g_plane[row + x];
            let d = vh_dir[row + x];
            let dr_v = 0.5 * ((r_plane[rm1 + x] - g_plane[rm1 + x]) + (r_plane[rp1 + x] - g_plane[rp1 + x]));
            let dr_h = 0.5 * ((r_plane[row + x - 1] - g_plane[row + x - 1]) + (r_plane[row + x + 1] - g_plane[row + x + 1]));
            let db_v = 0.5 * ((b_plane[rm1 + x] - g_plane[rm1 + x]) + (b_plane[rp1 + x] - g_plane[rp1 + x]));
            let db_h = 0.5 * ((b_plane[row + x - 1] - g_plane[row + x - 1]) + (b_plane[row + x + 1] - g_plane[row + x + 1]));
            r_plane[row + x] = (gc + dr_v * (1.0 - d) + dr_h * d).max(0.0);
            b_plane[row + x] = (gc + db_v * (1.0 - d) + db_h * d).max(0.0);
            x += 2;
        }
    }
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn rcd_tile_avx2(
    cfa_tile: &[f32],
    tw: usize,
    th: usize,
    tile_cfa_ox: usize,
    tile_cfa_oy: usize,
    cfa: &CFA,
    vh_raw: &mut [f32],
    vh_dir: &mut [f32],
    r_plane: &mut [f32],
    g_plane: &mut [f32],
    b_plane: &mut [f32],
) {
    rcd_tile_core(cfa_tile, tw, th, tile_cfa_ox, tile_cfa_oy, cfa, vh_raw, vh_dir, r_plane, g_plane, b_plane);
}

/// L2-cache-resident tiled Ratio Corrected Demosaicing (RCD) for Bayer sensors with
/// DNG GainMap flat-field correction, highlight clipping reconstruction, 8-wide AVX2+FMA
/// matrix/tonemap pipeline, fused orientation, and per-band cancellation.
fn demosaic_bayer_full_rcd_into<const BPP: usize, E: PixelEnc>(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    let w = roi.d.w;
    let h = roi.d.h;
    if w < 12 || h < 12 {
        return demosaic_bayer_full_mhc_into::<BPP, E>(
            data, raw_w, raw_h, roi, cfa, bl, wl, wb, gain_maps, active_origin, plan, enc, orient, cancel, dst,
        );
    }
    if roi.p.x + w > raw_w || roi.p.y + h > raw_h {
        return Err(-12);
    }
    let scale = [
        wb[cfa.color_at(0, 0).min(3)] / (wl[0] - bl[0]).max(1.0),
        wb[cfa.color_at(0, 1).min(3)] / (wl[1] - bl[1]).max(1.0),
        wb[cfa.color_at(1, 0).min(3)] / (wl[2] - bl[2]).max(1.0),
        wb[cfa.color_at(1, 1).min(3)] / (wl[3] - bl[3]).max(1.0),
    ];
    let clip = [wb[0], wb[1], wb[2]];
    let cfa_ox = roi.p.x & 1;
    let cfa_oy = roi.p.y & 1;
    let row_bytes = w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let cancelled = AtomicBool::new(false);

    const PAD: usize = 6;
    const BAND_H: usize = 32;
    const TILE_W: usize = 256;
    let num_bands = (h + BAND_H - 1) / BAND_H;
    #[cfg(target_arch = "x86_64")]
    let use_avx2 = has_avx2_fma();

    (0..num_bands).into_par_iter().for_each(|bi| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let y_start = bi * BAND_H;
        let rows = (h - y_start).min(BAND_H);
        let th = rows + 2 * PAD;
        let max_tw = TILE_W.min(w) + 2 * PAD;
        let max_sz = th * max_tw;

        // Pre-normalize full-width band rows once into L2-hot strip (avoids re-normalizing overlaps)
        let mut norm_band = vec![0.0f32; th * w];
        for ty in 0..th {
            let gy = reflect_cfa_coord(y_start as isize + ty as isize - PAD as isize, h);
            normalize_bayer_row_with_gain(
                data,
                raw_w,
                roi.p.x,
                w,
                roi.p.y + gy,
                bl,
                &scale,
                gain_maps,
                active_origin,
                &mut norm_band[ty * w..(ty + 1) * w],
            );
        }

        let mut cfa_tile = vec![0.0f32; max_sz];
        let mut vh_raw = vec![0.0f32; max_sz];
        let mut vh_dir = vec![0.0f32; max_sz];
        let mut r_plane = vec![0.0f32; max_sz];
        let mut g_plane = vec![0.0f32; max_sz];
        let mut b_plane = vec![0.0f32; max_sz];

        let mut r_out = vec![0.0f32; rows * w];
        let mut g_out = vec![0.0f32; rows * w];
        let mut b_out = vec![0.0f32; rows * w];

        let mut x_start = 0usize;
        while x_start < w {
            let cols = (w - x_start).min(TILE_W);
            let tw = cols + 2 * PAD;
            let sz = th * tw;

            for ty in 0..th {
                let src_row = &norm_band[ty * w..(ty + 1) * w];
                let dst_row = &mut cfa_tile[ty * tw..(ty + 1) * tw];
                // Left pad
                for tx in 0..PAD {
                    let gx = reflect_cfa_coord(x_start as isize + tx as isize - PAD as isize, w);
                    dst_row[tx] = src_row[gx];
                }
                // Interior copy
                dst_row[PAD..PAD + cols].copy_from_slice(&src_row[x_start..x_start + cols]);
                // Right pad
                for tx in 0..PAD {
                    let gx = reflect_cfa_coord((x_start + cols + tx) as isize, w);
                    dst_row[PAD + cols + tx] = src_row[gx];
                }
            }

            // Tile origin parity: (y_start - PAD) & 1 == y_start & 1 because PAD=6 is even!
            let tile_cfa_ox = (cfa_ox + x_start) & 1;
            let tile_cfa_oy = (cfa_oy + y_start) & 1;

            #[cfg(target_arch = "x86_64")]
            if use_avx2 {
                unsafe {
                    rcd_tile_avx2(
                        &cfa_tile[..sz],
                        tw,
                        th,
                        tile_cfa_ox,
                        tile_cfa_oy,
                        cfa,
                        &mut vh_raw[..sz],
                        &mut vh_dir[..sz],
                        &mut r_plane[..sz],
                        &mut g_plane[..sz],
                        &mut b_plane[..sz],
                    );
                }
            } else {
                rcd_tile_core(
                    &cfa_tile[..sz],
                    tw,
                    th,
                    tile_cfa_ox,
                    tile_cfa_oy,
                    cfa,
                    &mut vh_raw[..sz],
                    &mut vh_dir[..sz],
                    &mut r_plane[..sz],
                    &mut g_plane[..sz],
                    &mut b_plane[..sz],
                );
            }
            #[cfg(not(target_arch = "x86_64"))]
            rcd_tile_core(
                &cfa_tile[..sz],
                tw,
                th,
                tile_cfa_ox,
                tile_cfa_oy,
                cfa,
                &mut vh_raw[..sz],
                &mut vh_dir[..sz],
                &mut r_plane[..sz],
                &mut g_plane[..sz],
                &mut b_plane[..sz],
            );

            for ly in 0..rows {
                let soff = (ly + PAD) * tw + PAD;
                let doff = ly * w + x_start;
                r_out[doff..doff + cols].copy_from_slice(&r_plane[soff..soff + cols]);
                g_out[doff..doff + cols].copy_from_slice(&g_plane[soff..soff + cols]);
                b_out[doff..doff + cols].copy_from_slice(&b_plane[soff..soff + cols]);
            }
            x_start += cols;
        }

        let mut band_tmp = if orient >= 5 { vec![0u8; row_bytes * rows] } else { Vec::new() };
        let mut row_tmp = if (2..=4).contains(&orient) { vec![0u8; row_bytes] } else { Vec::new() };

        for ly in 0..rows {
            let y = y_start + ly;
            let off = ly * w;
            process_rgb_strip_plan(
                &mut r_out[off..off + w],
                &mut g_out[off..off + w],
                &mut b_out[off..off + w],
                clip,
                plan,
            );
            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + y * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };
            encode_tonemapped_strip::<BPP, E>(
                &r_out[off..off + w],
                &g_out[off..off + w],
                &b_out[off..off + w],
                enc,
                out_row,
            );
            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, w, h, y, orient);
            }
        }
        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, w * h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, w, h, y_start, rows, orient);
        }
    });

    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

struct XTransLevels {
    bl: Vec<f32>,
    bl_w: usize,
    bl_h: usize,
    wl: Vec<f32>,
}

impl XTransLevels {
    fn from_raw(raw: &RawImage) -> Self {
        let bl: Vec<f32> = if raw.blacklevel.levels.is_empty() {
            vec![0.0]
        } else {
            raw.blacklevel.levels.iter().map(|r| r.as_f32()).collect()
        };
        let bl_w = raw.blacklevel.width.max(1);
        let bl_h = raw.blacklevel.height.max(1);
        let wl: Vec<f32> = if raw.whitelevel.0.is_empty() {
            vec![65535.0]
        } else {
            raw.whitelevel.0.iter().map(|&v| v as f32).collect()
        };
        Self { bl, bl_w, bl_h, wl }
    }

    #[inline(always)]
    fn bl_at(&self, y: usize, x: usize) -> f32 {
        if self.bl.len() >= self.bl_w * self.bl_h {
            self.bl[(y % self.bl_h) * self.bl_w + (x % self.bl_w)]
        } else {
            self.bl[0]
        }
    }

    #[inline(always)]
    fn wl_at(&self, y: usize, x: usize) -> f32 {
        match self.wl.len() {
            36 => self.wl[(y % 6) * 6 + (x % 6)],
            4 => self.wl[(y & 1) * 2 + (x & 1)],
            _ => self.wl[0],
        }
    }
}

fn estimate_xtrans_exposure_gain(
    samples: &[u16],
    raw_w: usize,
    roi: Rect,
    cfa: &CFA,
    lvl: &XTransLevels,
    wb: &[f32; 4],
    m_post: &[[f32; 3]; 3],
    baseline_ev: Option<f32>,
) -> f32 {
    let half_w = roi.d.w / 2;
    let half_h = roi.d.h / 2;
    if half_w < 2 || half_h < 2 {
        return 1.0;
    }
    let sy_step = (half_h / 64).max(1);
    let sx_step = (half_w / 64).max(1);
    let mut vals = Vec::with_capacity(4225);
    let mut oy = 1usize;
    while oy + 1 < half_h {
        let cy = roi.p.y + oy * 2;
        let mut ox = 1usize;
        while ox + 1 < half_w {
            let cx = roi.p.x + ox * 2;
            let mut sum = [0.0f32; 3];
            let mut cnt = [0.0f32; 3];
            for dy in 0..3 {
                let sy = cy + dy - 1;
                let row_off = sy * raw_w;
                for dx in 0..3 {
                    let sx = cx + dx - 1;
                    let c = cfa.color_at(sy, sx);
                    if c < 3 {
                        let b = lvl.bl_at(sy, sx);
                        let w = lvl.wl_at(sy, sx);
                        let v = ((samples[row_off + sx] as f32 - b) * wb[c] / (w - b).max(1.0)).max(0.0);
                        sum[c] += v;
                        cnt[c] += 1.0;
                    }
                }
            }
            let r = if cnt[0] > 0.0 { sum[0] / cnt[0] } else { 0.0 };
            let g = if cnt[1] > 0.0 { sum[1] / cnt[1] } else { 0.0 };
            let b = if cnt[2] > 0.0 { sum[2] / cnt[2] } else { 0.0 };
            let sr = m_post[0][0] * r + m_post[0][1] * g + m_post[0][2] * b;
            let sg = m_post[1][0] * r + m_post[1][1] * g + m_post[1][2] * b;
            let sb = m_post[2][0] * r + m_post[2][1] * g + m_post[2][2] * b;
            let mx = sr.max(sg).max(sb).max(0.0);
            vals.push(if mx.is_finite() { mx } else { 0.0 });
            ox += sx_step;
        }
        oy += sy_step;
    }
    exposure_gain_from_p99_with_baseline(percentile_99(&mut vals), baseline_ev)
}

/// Fast streaming 6x6-superpixel half-size demosaic for Fujifilm X-Trans sensors.
/// Eliminates the ~480 MiB full-frame f32 intermediate allocation previously paid for half-res previews.
fn demosaic_xtrans_half_into<const BPP: usize, E: PixelEnc>(
    samples: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    lvl: &XTransLevels,
    wb: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    let out_w = roi.d.w / 2;
    let out_h = roi.d.h / 2;
    if out_w == 0 || out_h == 0 || roi.p.x + out_w * 2 > raw_w || roi.p.y + out_h * 2 > raw_h {
        return Err(-10);
    }
    let clip = [wb[0], wb[1], wb[2]];
    // Precompute 6x6-periodic 3x3 phase kernel (every 3 half-res pixels = 6 full-res X-Trans period).
    // Each half-res pixel (ox, oy) covers the 2x2 cell centered at (2*ox + 0.5, 2*oy + 0.5),
    // sampling the surrounding 4x4 window [-1..=2] with inverse-distance weights per color channel.
    // Every 4x4 window in X-Trans 6x6 is mathematically guaranteed to contain R, G, and B!
    #[derive(Clone, Copy)]
    struct Tap {
        dy: isize,
        dx: isize,
        col: u8,
        weight: f32,
    }
    let mut phase_taps: [[[Tap; 16]; 3]; 3] = [[[Tap { dy: 0, dx: 0, col: 0, weight: 0.0 }; 16]; 3]; 3];
    for py in 0..3usize {
        for px in 0..3usize {
            let base_y = roi.p.y + py * 2;
            let base_x = roi.p.x + px * 2;
            let mut ch_sum = [0.0f32; 3];
            let mut raw_taps = [Tap { dy: 0, dx: 0, col: 0, weight: 0.0 }; 16];
            let mut idx = 0usize;
            for dy in -1isize..=2 {
                for dx in -1isize..=2 {
                    let sy = (base_y as isize + dy).rem_euclid(6) as usize;
                    let sx = (base_x as isize + dx).rem_euclid(6) as usize;
                    let col = cfa.color_at(sy, sx).min(2);
                    // Inner 2x2 gets high weight (1.0), 1px halo gets 0.35 (corners 0.15)
                    let inner_y = dy == 0 || dy == 1;
                    let inner_x = dx == 0 || dx == 1;
                    let w = match (inner_y, inner_x) {
                        (true, true) => 1.0f32,
                        (true, false) | (false, true) => 0.35f32,
                        (false, false) => 0.15f32,
                    };
                    raw_taps[idx] = Tap { dy, dx, col: col as u8, weight: w };
                    ch_sum[col] += w;
                    idx += 1;
                }
            }
            for t in &mut raw_taps {
                let s = ch_sum[t.col as usize];
                if s > 0.0 {
                    t.weight /= s;
                }
            }
            phase_taps[py][px] = raw_taps;
        }
    }

    let row_bytes = out_w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let cancelled = AtomicBool::new(false);
    const BAND: usize = 32;
    let num_bands = (out_h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let y_start = bi * BAND;
        let rows = (out_h - y_start).min(BAND);
        let mut r_row = vec![0.0f32; out_w];
        let mut g_row = vec![0.0f32; out_w];
        let mut b_row = vec![0.0f32; out_w];
        let mut band_tmp = if orient >= 5 { vec![0u8; row_bytes * rows] } else { Vec::new() };
        let mut row_tmp = if (2..=4).contains(&orient) { vec![0u8; row_bytes] } else { Vec::new() };

        // Normalize the 4*rows-wide strip? Faster: normalize the exact needed full-res rows once per band!
        let sy_min = (roi.p.y + y_start * 2).saturating_sub(1);
        let sy_max = (roi.p.y + (y_start + rows - 1) * 2 + 2).min(raw_h - 1);
        let strip_h = sy_max - sy_min + 1;
        let sx_min = roi.p.x.saturating_sub(1);
        let sx_max = (roi.p.x + (out_w - 1) * 2 + 2).min(raw_w - 1);
        let strip_w = sx_max - sx_min + 1;
        let mut norm = vec![0.0f32; strip_h * strip_w];
        for sy in sy_min..=sy_max {
            let srow = &samples[sy * raw_w + sx_min..sy * raw_w + sx_min + strip_w];
            let nrow = &mut norm[(sy - sy_min) * strip_w..(sy - sy_min + 1) * strip_w];
            for (lx, &raw_v) in srow.iter().enumerate() {
                let sx = sx_min + lx;
                let c = cfa.color_at(sy, sx).min(2);
                let b = lvl.bl_at(sy, sx);
                let w = lvl.wl_at(sy, sx);
                let v = (raw_v as f32 - b) * wb[c] / (w - b).max(1.0);
                nrow[lx] = if v > 0.0 { v } else { 0.0 };
            }
            apply_dng_gain_maps_row(gain_maps, active_origin, sy, sx_min, nrow);
        }

        for ly in 0..rows {
            let oy = y_start + ly;
            let py = oy % 3;
            let base_y = (roi.p.y + oy * 2) as isize;
            for ox in 0..out_w {
                let px = ox % 3;
                let base_x = (roi.p.x + ox * 2) as isize;
                let taps = &phase_taps[py][px];
                let mut acc = [0.0f32; 3];
                for t in taps {
                    let sy = (base_y + t.dy).clamp(sy_min as isize, sy_max as isize) as usize;
                    let sx = (base_x + t.dx).clamp(sx_min as isize, sx_max as isize) as usize;
                    acc[t.col as usize] += norm[(sy - sy_min) * strip_w + (sx - sx_min)] * t.weight;
                }
                r_row[ox] = acc[0];
                g_row[ox] = acc[1];
                b_row[ox] = acc[2];
            }
            process_rgb_strip_plan(&mut r_row, &mut g_row, &mut b_row, clip, plan);
            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + oy * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };
            encode_tonemapped_strip::<BPP, E>(&r_row, &g_row, &b_row, enc, out_row);
            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        }
        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, out_w, out_h, y_start, rows, orient);
        }
    });
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

/// Full-resolution Fujifilm X-Trans demosaic invoking rawler's built-in Markesteijn algorithm
/// directly (1-pass for 8-bit viewing, 3-pass for 16-bit export or highest quality).
fn demosaic_xtrans_markesteijn_into<const BPP: usize, E: PixelEnc>(
    samples: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    colors: &rawler::cfa::PlaneColor,
    lvl: &XTransLevels,
    wb: &[f32; 4],
    gain_maps: &[DngGainMap],
    active_origin: Point,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    passes: usize,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    let w = roi.d.w;
    let h = roi.d.h;
    if w == 0 || h == 0 || roi.p.x + w > raw_w || roi.p.y + h > raw_h {
        return Err(-12);
    }
    if cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }
    let clip = [wb[0], wb[1], wb[2]];

    // Normalize ROI into WB-balanced f32 mosaic for Markesteijn CIELab homogeneity voting
    let mut norm = vec![0.0f32; w * h];
    let cancelled = AtomicBool::new(false);
    norm.par_chunks_exact_mut(w).enumerate().for_each(|(ly, nrow)| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let sy = roi.p.y + ly;
        let srow = &samples[sy * raw_w + roi.p.x..sy * raw_w + roi.p.x + w];
        for (lx, &raw_v) in srow.iter().enumerate() {
            let sx = roi.p.x + lx;
            let c = cfa.color_at(sy, sx).min(2);
            let b = lvl.bl_at(sy, sx);
            let wl = lvl.wl_at(sy, sx);
            let v = (raw_v as f32 - b) * wb[c] / (wl - b).max(1.0);
            nrow[lx] = if v > 0.0 { v } else { 0.0 };
        }
        apply_dng_gain_maps_row(gain_maps, active_origin, sy, roi.p.x, nrow);
    });
    if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }

    let pix = PixF32::new_with(norm, w, h);
    let shifted_cfa = cfa.shift(roi.p.x, roi.p.y);
    let mark = if passes >= 3 {
        XTransMarkesteijnDemosaic::new_pass_3()
    } else {
        XTransMarkesteijnDemosaic::new_pass_1()
    };
    let rgb2d = mark.demosaic(&pix, &shifted_cfa, colors, Rect::new(Point::new(0, 0), Dim2::new(w, h)));
    drop(pix);
    if cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }

    let row_bytes = w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    const BAND: usize = 32;
    let num_bands = (h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
            cancelled.store(true, Ordering::Relaxed);
            return;
        }
        let y_start = bi * BAND;
        let rows = (h - y_start).min(BAND);
        let mut r_row = vec![0.0f32; w];
        let mut g_row = vec![0.0f32; w];
        let mut b_row = vec![0.0f32; w];
        let mut band_tmp = if orient >= 5 { vec![0u8; row_bytes * rows] } else { Vec::new() };
        let mut row_tmp = if (2..=4).contains(&orient) { vec![0u8; row_bytes] } else { Vec::new() };

        for ly in 0..rows {
            let y = y_start + ly;
            let src_row = &rgb2d.data[y * w..(y + 1) * w];
            for x in 0..w {
                r_row[x] = src_row[x][0];
                g_row[x] = src_row[x][1];
                b_row[x] = src_row[x][2];
            }
            process_rgb_strip_plan(&mut r_row, &mut g_row, &mut b_row, clip, plan);
            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + y * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };
            encode_tonemapped_strip::<BPP, E>(&r_row, &g_row, &b_row, enc, out_row);
            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, w, h, y, orient);
            }
        }
        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, w * h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, w, h, y_start, rows, orient);
        }
    });
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

fn render_linear_intermediate_into<const BPP: usize, E: PixelEnc>(
    inter: &Intermediate,
    raw: &RawImage,
    calib: &DngColorCalib,
    gamut: OutputGamut,
    enc: E,
    half_size: bool,
    disable_auto_exposure: bool,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    if cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }
    let dim = inter.dim();
    let (out_w, out_h) = if half_size && dim.w >= 4 && dim.h >= 4 {
        (dim.w / 2, dim.h / 2)
    } else {
        (dim.w, dim.h)
    };
    let (wb, m_post, m4, hue_sat_w2) = compute_cam_color_pipeline(raw, calib, gamut);
    let m3 = [
        [m_post[0][0] * wb[0], m_post[0][1] * wb[1], m_post[0][2] * wb[2]],
        [m_post[1][0] * wb[0], m_post[1][1] * wb[1], m_post[1][2] * wb[2]],
        [m_post[2][0] * wb[0], m_post[2][1] * wb[1], m_post[2][2] * wb[2]],
    ];
    let gain = if disable_auto_exposure {
        manual_exposure_gain(calib.baseline_exposure)
    } else {
        estimate_intermediate_exposure_gain(inter, &m3, &m4, calib.baseline_exposure)
    };
    let m3 = scale_mat3(&m3, gain);
    let m4 = scale_mat4(&m4, gain);
    let plan = ColorRenderPlan::new(m3, gamut, calib, hue_sat_w2);
    let row_bytes = out_w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let is_half = out_w != dim.w || out_h != dim.h;
    let cancelled = AtomicBool::new(false);

    let render_row = |oy: usize, row_dst: &mut [u8]| match inter {
        Intermediate::ThreeColor(pix) => {
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    let (a, b, c, d) = (r0[x0], r0[x0 + 1], r1[x0], r1[x0 + 1]);
                    mat_wb_to_enc_plan(
                        (a[0] + b[0] + c[0] + d[0]) * 0.25,
                        (a[1] + b[1] + c[1] + d[1]) * 0.25,
                        (a[2] + b[2] + c[2] + d[2]) * 0.25,
                        &plan,
                        enc,
                        &mut row_dst[ox * BPP..ox * BPP + BPP],
                    );
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    mat_wb_to_enc_plan(p[0], p[1], p[2], &plan, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
                }
            }
        }
        Intermediate::FourColor(pix) => {
            let conv4 = |p: [f32; 4], out: &mut [u8]| {
                let sr = m4[0][0] * p[0] + m4[0][1] * p[1] + m4[0][2] * p[2] + m4[0][3] * p[3];
                let sg = m4[1][0] * p[0] + m4[1][1] * p[1] + m4[1][2] * p[2] + m4[1][3] * p[3];
                let sb = m4[2][0] * p[0] + m4[2][1] * p[1] + m4[2][2] * p[2] + m4[2][3] * p[3];
                if plan.is_fast_path() {
                    enc.encode_rgb(sr, sg, sb, out);
                } else {
                    let (or, og, ob) = plan.map_gamut_linear_to_tonemapped(sr, sg, sb);
                    enc.encode_tonemapped_rgb(or, og, ob, out);
                }
            };
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    let (a, b, c, d) = (r0[x0], r0[x0 + 1], r1[x0], r1[x0 + 1]);
                    let avg = [
                        (a[0] + b[0] + c[0] + d[0]) * 0.25,
                        (a[1] + b[1] + c[1] + d[1]) * 0.25,
                        (a[2] + b[2] + c[2] + d[2]) * 0.25,
                        (a[3] + b[3] + c[3] + d[3]) * 0.25,
                    ];
                    conv4(avg, &mut row_dst[ox * BPP..ox * BPP + BPP]);
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    conv4(*p, &mut row_dst[ox * BPP..ox * BPP + BPP]);
                }
            }
        }
        Intermediate::Monochrome(pix) => {
            let conv_mono = |v: f32, out: &mut [u8]| {
                if let Some(tc) = plan.tone_curve {
                    let mapped = tc.eval(shoulder_mono_linear(v));
                    enc.encode_tonemapped_rgb(mapped, mapped, mapped, out);
                } else {
                    enc.encode_mono(v, out);
                }
            };
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    conv_mono(
                        (r0[x0] + r0[x0 + 1] + r1[x0] + r1[x0 + 1]) * 0.25 * gain,
                        &mut row_dst[ox * BPP..ox * BPP + BPP],
                    );
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    conv_mono(*p * gain, &mut row_dst[ox * BPP..ox * BPP + BPP]);
                }
            }
        }
    };

    if orient == 1 {
        dst.par_chunks_exact_mut(row_bytes)
            .enumerate()
            .for_each(|(oy, row_dst)| {
                if cancelled.load(Ordering::Relaxed) || ((oy & 31) == 0 && cancel.is_cancelled()) {
                    cancelled.store(true, Ordering::Relaxed);
                    return;
                }
                render_row(oy, row_dst);
            });
    } else if orient <= 4 {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
                cancelled.store(true, Ordering::Relaxed);
                return;
            }
            let y_start = bi * BAND;
            let y_end = (y_start + BAND).min(out_h);
            let mut tmp = vec![0u8; row_bytes];
            for oy in y_start..y_end {
                render_row(oy, &mut tmp);
                write_oriented_row_1_to_4::<BPP>(&tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        });
    } else {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
                cancelled.store(true, Ordering::Relaxed);
                return;
            }
            let y_start = bi * BAND;
            let rows = (out_h - y_start).min(BAND);
            let mut band = vec![0u8; row_bytes * rows];
            for ly in 0..rows {
                render_row(y_start + ly, &mut band[ly * row_bytes..(ly + 1) * row_bytes]);
            }
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

#[inline(always)]
fn mhc_linear_row_interior_core(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    out_row: &mut [[f32; 3]],
) -> usize {
    let mut x = 2usize;
    match row_kind {
        0 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let b = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                out_row[x] = [c, g, b];

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                out_row[x1] = [r, c, b];
                x += 2;
            }
        }
        1 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let r = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                out_row[x] = [r, c, b];

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let b = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                out_row[x1] = [c, g, b];
                x += 2;
            }
        }
        2 => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let r = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                out_row[x] = [r, g, c];

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                out_row[x1] = [r, c, b];
                x += 2;
            }
        }
        _ => {
            while x + 1 < w - 2 {
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let r = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                out_row[x] = [r, c, b];

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let r = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                out_row[x1] = [r, g, c];
                x += 2;
            }
        }
    }
    x
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn mhc_linear_row_interior_avx2(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    out_row: &mut [[f32; 3]],
) -> usize {
    mhc_linear_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, out_row)
}

fn demosaic_bayer_to_linear_rgb(
    data: &[u16],
    w: usize,
    h: usize,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
) -> Vec<[f32; 3]> {
    let scale = [
        wb[cfa.color_at(0, 0).min(3)] / (wl[0] - bl[0]).max(1.0),
        wb[cfa.color_at(0, 1).min(3)] / (wl[1] - bl[1]).max(1.0),
        wb[cfa.color_at(1, 0).min(3)] / (wl[2] - bl[2]).max(1.0),
        wb[cfa.color_at(1, 1).min(3)] / (wl[3] - bl[3]).max(1.0),
    ];
    let row0_has_r = cfa.color_at(0, 0) == 0 || cfa.color_at(0, 1) == 0;
    let mut rgb = vec![[0.0f32; 3]; w * h];
    let rgb_ptr = rgb.as_mut_ptr() as usize;

    const BAND: usize = 32;
    let num_bands = (h + BAND - 1) / BAND;
    #[cfg(target_arch = "x86_64")]
    let use_avx2 = has_avx2_fma();

    (0..num_bands).into_par_iter().for_each(|bi| {
        let y_start = bi * BAND;
        let rows = (h - y_start).min(BAND);
        let mut ring = vec![0.0f32; w * 5];
        let mut slot = [0usize, 1, 2, 3, 4];
        let load_row = |ry: isize, buf: &mut [f32]| {
            let cy = ry.clamp(0, (h - 1) as isize) as usize;
            normalize_bayer_row(data, w, 0, w, cy, bl, &scale, buf);
        };
        for k in 0..5isize {
            let off = slot[k as usize] * w;
            load_row(y_start as isize + k - 2, &mut ring[off..off + w]);
        }
        for ly in 0..rows {
            let y = y_start + ly;
            if ly > 0 {
                slot.rotate_left(1);
                let new_off = slot[4] * w;
                load_row(y as isize + 2, &mut ring[new_off..new_off + w]);
            }
            let out_row = unsafe {
                std::slice::from_raw_parts_mut((rgb_ptr as *mut [f32; 3]).add(y * w), w)
            };
            let rm2 = &ring[slot[0] * w..slot[0] * w + w];
            let rm1 = &ring[slot[1] * w..slot[1] * w + w];
            let r0 = &ring[slot[2] * w..slot[2] * w + w];
            let rp1 = &ring[slot[3] * w..slot[3] * w + w];
            let rp2 = &ring[slot[4] * w..slot[4] * w + w];
            let row_at = |ny: usize| -> *const f32 {
                let dy = ny as isize - y as isize;
                let si = (dy + 2).clamp(0, 4) as usize;
                ring[slot[si] * w..].as_ptr()
            };
            if y < 2 || y + 2 >= h || w <= 4 {
                for x in 0..w {
                    out_row[x] = sample_border_bilinear(row_at, w, h, x, y, cfa, 0, 0);
                }
            } else {
                for x in 0..2 {
                    out_row[x] = sample_border_bilinear(row_at, w, h, x, y, cfa, 0, 0);
                }
                let is_r_row = if (y & 1) == 0 { row0_has_r } else { !row0_has_r };
                let c0 = cfa.color_at(y, 0);
                let row_kind = match (is_r_row, c0) {
                    (true, 0) => 0u8,
                    (true, _) => 1u8,
                    (false, 2) => 2u8,
                    (false, _) => 3u8,
                };
                #[cfg(target_arch = "x86_64")]
                let x = if use_avx2 {
                    unsafe { mhc_linear_row_interior_avx2(rm2, rm1, r0, rp1, rp2, w, row_kind, out_row) }
                } else {
                    mhc_linear_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, out_row)
                };
                #[cfg(not(target_arch = "x86_64"))]
                let x = mhc_linear_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, out_row);
                for bx in x..w {
                    out_row[bx] = sample_border_bilinear(row_at, w, h, bx, y, cfa, 0, 0);
                }
            }
        }
    });
    rgb
}

#[inline(always)]
fn catmull_rom_weights(t: f32) -> [f32; 4] {
    let t2 = t * t;
    let t3 = t2 * t;
    [
        -0.5 * t3 + t2 - 0.5 * t,
        1.5 * t3 - 2.5 * t2 + 1.0,
        -1.5 * t3 + 2.0 * t2 + 0.5 * t,
        0.5 * t3 - 0.5 * t2,
    ]
}

/// 4x4 separable Catmull-Rom cubic sampler for Fujifilm SuperCCD 45° clockwise rotation,
/// with boundary clamping and 2x2 local-extrema anti-ringing / non-negative protection.
#[inline(always)]
fn sample_fuji_rot_rgb(
    src: &[[f32; 3]],
    raw_w: usize,
    raw_h: usize,
    extra_rotate: bool,
    rot_src_w: usize,
    rot_src_h: usize,
    src_cx: f64,
    src_cy: f64,
    crop_cx: f64,
    crop_cy: f64,
    row: usize,
    col: usize,
) -> [f32; 3] {
    if rot_src_w == 0 || rot_src_h == 0 {
        return [0.0, 0.0, 0.0];
    }
    let dx = col as f64 - crop_cx;
    let dy = row as f64 - crop_cy;
    let inv_sqrt2 = std::f64::consts::FRAC_1_SQRT_2;
    let src_x = (dx + dy) * inv_sqrt2 + src_cx;
    let src_y = (dy - dx) * inv_sqrt2 + src_cy;

    let sx = src_x.round() as isize;
    let sy = src_y.round() as isize;
    let max_x = (rot_src_w - 1) as isize;
    let max_y = (rot_src_h - 1) as isize;
    if sx < 0 || sx > max_x || sy < 0 || sy > max_y {
        return [0.0, 0.0, 0.0];
    }
    let at = |ry: usize, rx: usize| -> [f32; 3] {
        if extra_rotate {
            // Color2D::rotate_90cw: out[ry][rx] = orig[raw_h - 1 - rx][ry]
            src[(raw_h - 1 - rx) * raw_w + ry]
        } else {
            src[ry * raw_w + rx]
        }
    };

    let x0 = src_x.floor() as isize;
    let y0 = src_y.floor() as isize;
    let fx = (src_x - x0 as f64).clamp(0.0, 1.0) as f32;
    let fy = (src_y - y0 as f64).clamp(0.0, 1.0) as f32;
    let wx = catmull_rom_weights(fx);
    let wy = catmull_rom_weights(fy);

    let rxs = [
        (x0 - 1).clamp(0, max_x) as usize,
        x0.clamp(0, max_x) as usize,
        (x0 + 1).clamp(0, max_x) as usize,
        (x0 + 2).clamp(0, max_x) as usize,
    ];
    let rys = [
        (y0 - 1).clamp(0, max_y) as usize,
        y0.clamp(0, max_y) as usize,
        (y0 + 1).clamp(0, max_y) as usize,
        (y0 + 2).clamp(0, max_y) as usize,
    ];

    let mut acc = [0.0f32; 3];
    let mut min2 = [f32::INFINITY; 3];
    let mut max2 = [f32::NEG_INFINITY; 3];
    for j in 0..4 {
        let ry = rys[j];
        let mut row_c = [0.0f32; 3];
        let inner_y = j == 1 || j == 2;
        for i in 0..4 {
            let p = at(ry, rxs[i]);
            if inner_y && (i == 1 || i == 2) {
                for c in 0..3 {
                    if p[c] < min2[c] {
                        min2[c] = p[c];
                    }
                    if p[c] > max2[c] {
                        max2[c] = p[c];
                    }
                }
            }
            let wi = wx[i];
            row_c[0] += p[0] * wi;
            row_c[1] += p[1] * wi;
            row_c[2] += p[2] * wi;
        }
        let wj = wy[j];
        acc[0] += row_c[0] * wj;
        acc[1] += row_c[1] * wj;
        acc[2] += row_c[2] * wj;
    }

    // Anti-ringing clamp to the surrounding 2x2 neighborhood extrema + non-negative protection.
    [
        acc[0].clamp(min2[0].max(0.0), max2[0].max(0.0)),
        acc[1].clamp(min2[1].max(0.0), max2[1].max(0.0)),
        acc[2].clamp(min2[2].max(0.0), max2[2].max(0.0)),
    ]
}

fn fuji_rotate_45cw_into<const BPP: usize, E: PixelEnc>(
    src: &[[f32; 3]],
    raw_w: usize,
    raw_h: usize,
    extra_rotate: bool,
    rot_dim: (usize, usize),
    fuji_crop: Rect,
    half_size: bool,
    plan: &ColorRenderPlan<'_>,
    enc: E,
    orient: u16,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    if cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }
    let (rot_w, rot_h) = rot_dim;
    let rot_src_w = if extra_rotate { raw_h } else { raw_w };
    let rot_src_h = if extra_rotate { raw_w } else { raw_h };
    let src_cx = rot_src_w as f64 / 2.0;
    let src_cy = rot_src_h as f64 / 2.0;
    let crop_cx = rot_w as f64 / 2.0;
    let crop_cy = rot_h as f64 / 2.0;
    let is_half = half_size && fuji_crop.d.w >= 4 && fuji_crop.d.h >= 4;
    let (out_w, out_h) = if is_half {
        (fuji_crop.d.w / 2, fuji_crop.d.h / 2)
    } else {
        (fuji_crop.d.w, fuji_crop.d.h)
    };
    let row_bytes = out_w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let cancelled = AtomicBool::new(false);

    let render_row = |oy: usize, row_dst: &mut [u8]| {
        if is_half {
            let r0 = fuji_crop.p.y + oy * 2;
            let r1 = r0 + 1;
            for ox in 0..out_w {
                let c0 = fuji_crop.p.x + ox * 2;
                let c1 = c0 + 1;
                let a = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, r0, c0);
                let b = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, r0, c1);
                let c = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, r1, c0);
                let d = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, r1, c1);
                mat_wb_to_enc_plan(
                    (a[0] + b[0] + c[0] + d[0]) * 0.25,
                    (a[1] + b[1] + c[1] + d[1]) * 0.25,
                    (a[2] + b[2] + c[2] + d[2]) * 0.25,
                    plan,
                    enc,
                    &mut row_dst[ox * BPP..ox * BPP + BPP],
                );
            }
        } else {
            let row = fuji_crop.p.y + oy;
            for ox in 0..out_w {
                let col = fuji_crop.p.x + ox;
                let p = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, row, col);
                mat_wb_to_enc_plan(p[0], p[1], p[2], plan, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
            }
        }
    };

    if orient == 1 {
        dst.par_chunks_exact_mut(row_bytes)
            .enumerate()
            .for_each(|(oy, row_dst)| {
                if cancelled.load(Ordering::Relaxed) || ((oy & 31) == 0 && cancel.is_cancelled()) {
                    cancelled.store(true, Ordering::Relaxed);
                    return;
                }
                render_row(oy, row_dst);
            });
    } else if orient <= 4 {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
                cancelled.store(true, Ordering::Relaxed);
                return;
            }
            let y_start = bi * BAND;
            let y_end = (y_start + BAND).min(out_h);
            let mut tmp = vec![0u8; row_bytes];
            for oy in y_start..y_end {
                render_row(oy, &mut tmp);
                write_oriented_row_1_to_4::<BPP>(&tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        });
    } else {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            if cancelled.load(Ordering::Relaxed) || cancel.is_cancelled() {
                cancelled.store(true, Ordering::Relaxed);
                return;
            }
            let y_start = bi * BAND;
            let rows = (out_h - y_start).min(BAND);
            let mut band = vec![0u8; row_bytes * rows];
            for ly in 0..rows {
                render_row(y_start + ly, &mut band[ly * row_bytes..(ly + 1) * row_bytes]);
            }
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    if cancelled.load(Ordering::Relaxed) {
        return Err(ERR_CANCELLED);
    }
    Ok(())
}

fn demosaic_prepared_into<const BPP: usize, E: PixelEnc>(
    prep: &mut PreparedRaw,
    gamut: OutputGamut,
    enc: E,
    dst: &mut [u8],
) -> Result<(), i32> {
    demosaic_prepared_with_opts::<BPP, E>(prep, prep.half_size, gamut, enc, 0, CancelToken::none(), dst)
}

fn demosaic_prepared_with_opts<const BPP: usize, E: PixelEnc>(
    prep: &mut PreparedRaw,
    half_size: bool,
    gamut: OutputGamut,
    enc: E,
    quality: u32,
    cancel: CancelToken,
    dst: &mut [u8],
) -> Result<(), i32> {
    if cancel.is_cancelled() {
        return Err(ERR_CANCELLED);
    }
    let quality_level = quality & RAW_QUALITY_MASK;
    let disable_auto_exposure =
        prep.disable_auto_exposure || (quality & RAW_FLAG_DISABLE_AUTO_EXPOSURE) != 0;
    let chroma_denoise = prep.chroma_denoise || (quality & RAW_FLAG_CHROMA_DENOISE) != 0;
    let active_origin = prep.raw.active_area.map(|r| r.p).unwrap_or(Point::new(0, 0));

    let res = if prep.bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let (bl, wl) = resolve_bayer_levels(&prep.raw, samples, prep.roi);
            let (wb, m_post, _, hue_sat_w2) = compute_cam_color_pipeline(&prep.raw, &prep.calib, gamut);
            if cancel.is_cancelled() {
                return Err(ERR_CANCELLED);
            }
            let gain = if disable_auto_exposure {
                manual_exposure_gain(prep.calib.baseline_exposure)
            } else {
                estimate_bayer_exposure_gain(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &wb,
                    &m_post,
                    prep.calib.baseline_exposure,
                )
            };
            let plan = ColorRenderPlan::new(scale_mat3(&m_post, gain), gamut, &prep.calib, hue_sat_w2);
            if half_size && prep.roi.d.w >= 4 && prep.roi.d.h >= 4 {
                demosaic_bayer_half_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &wb,
                    &prep.calib.gain_maps,
                    active_origin,
                    &plan,
                    enc,
                    prep.orient_code,
                    cancel,
                    dst,
                )
            } else if quality_level == 1 {
                demosaic_bayer_full_mhc_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &wb,
                    &prep.calib.gain_maps,
                    active_origin,
                    &plan,
                    enc,
                    prep.orient_code,
                    cancel,
                    dst,
                )
            } else {
                demosaic_bayer_full_rcd_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &wb,
                    &prep.calib.gain_maps,
                    active_origin,
                    &plan,
                    enc,
                    prep.orient_code,
                    cancel,
                    dst,
                )
            }
        } else {
            Err(-22)
        }
    } else if prep.xtrans_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let lvl = XTransLevels::from_raw(&prep.raw);
            let (wb, m_post, _, hue_sat_w2) = compute_cam_color_pipeline(&prep.raw, &prep.calib, gamut);
            if cancel.is_cancelled() {
                return Err(ERR_CANCELLED);
            }
            let gain = if disable_auto_exposure {
                manual_exposure_gain(prep.calib.baseline_exposure)
            } else {
                estimate_xtrans_exposure_gain(
                    samples,
                    prep.raw.width,
                    prep.roi,
                    &cfg.cfa,
                    &lvl,
                    &wb,
                    &m_post,
                    prep.calib.baseline_exposure,
                )
            };
            let plan = ColorRenderPlan::new(scale_mat3(&m_post, gain), gamut, &prep.calib, hue_sat_w2);
            if half_size && prep.roi.d.w >= 4 && prep.roi.d.h >= 4 {
                demosaic_xtrans_half_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &lvl,
                    &wb,
                    &prep.calib.gain_maps,
                    active_origin,
                    &plan,
                    enc,
                    prep.orient_code,
                    cancel,
                    dst,
                )
            } else {
                let passes = if BPP == 8 || quality_level >= 2 { 3 } else { 1 };
                demosaic_xtrans_markesteijn_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &cfg.colors,
                    &lvl,
                    &wb,
                    &prep.calib.gain_maps,
                    active_origin,
                    &plan,
                    enc,
                    passes,
                    prep.orient_code,
                    cancel,
                    dst,
                )
            }
        } else {
            Err(-22)
        }
    } else if prep.fuji_bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let full_roi = Rect::new(Point::new(0, 0), Dim2::new(prep.raw.width, prep.raw.height));
            let (bl, wl) = resolve_bayer_levels(&prep.raw, samples, full_roi);
            let (wb, m_post, _, hue_sat_w2) = compute_cam_color_pipeline(&prep.raw, &prep.calib, gamut);
            if cancel.is_cancelled() {
                return Err(ERR_CANCELLED);
            }
            let linear_rgb = demosaic_bayer_to_linear_rgb(
                samples,
                prep.raw.width,
                prep.raw.height,
                &cfg.cfa,
                &bl,
                &wl,
                &wb,
            );
            if cancel.is_cancelled() {
                return Err(ERR_CANCELLED);
            }
            let gain = if disable_auto_exposure {
                manual_exposure_gain(prep.calib.baseline_exposure)
            } else {
                estimate_fuji_exposure_gain(
                    &linear_rgb,
                    prep.raw.width,
                    prep.raw.height,
                    prep.fuji_extra_rotate,
                    prep.fuji_rot_dim,
                    prep.fuji_crop,
                    &m_post,
                    prep.calib.baseline_exposure,
                )
            };
            let plan = ColorRenderPlan::new(scale_mat3(&m_post, gain), gamut, &prep.calib, hue_sat_w2);
            fuji_rotate_45cw_into::<BPP, E>(
                &linear_rgb,
                prep.raw.width,
                prep.raw.height,
                prep.fuji_extra_rotate,
                prep.fuji_rot_dim,
                prep.fuji_crop,
                half_size,
                &plan,
                enc,
                prep.orient_code,
                cancel,
                dst,
            )
        } else {
            Err(-22)
        }
    } else {
        let inter = match prep.pre_inter.as_ref() {
            Some(i) => i,
            None => return Err(-22),
        };
        render_linear_intermediate_into::<BPP, E>(
            inter,
            &prep.raw,
            &prep.calib,
            gamut,
            enc,
            half_size,
            disable_auto_exposure,
            prep.orient_code,
            cancel,
            dst,
        )
    };
    res?;
    if chroma_denoise {
        let (out_w, out_h) = prep.dims_for(half_size);
        apply_chroma_denoise_rgba::<BPP>(dst, out_w as usize, out_h as usize, cancel)?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;
    use std::time::Instant;

    fn sample_path(name: &str) -> PathBuf {
        PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("..")
            .join("..")
            .join("testdata")
            .join("samples")
            .join(name)
    }

    fn decode_via_file(path: &Path, half_size: bool) -> Result<(Vec<u8>, u32, u32, u32, u32), i32> {
        let s = path.to_str().ok_or(-2)?;
        let mut meta = AicsiyRawMeta::default();
        unsafe {
            let h = aicsiy_raw_open_file(s.as_ptr(), s.len(), if half_size { 1 } else { 0 }, &mut meta);
            if h.is_null() {
                return Err(meta.err_code);
            }
            let mut buf = vec![0u8; (meta.width as usize) * (meta.height as usize) * 4];
            let rc = aicsiy_raw_demosaic_into(h, buf.as_mut_ptr(), buf.len());
            aicsiy_raw_close(h);
            if rc != 0 {
                return Err(rc);
            }
            Ok((buf, meta.width, meta.height, meta.orig_width, meta.orig_height))
        }
    }

    fn mean_luma_and_std(rgba: &[u8]) -> (f64, f64) {
        let n = (rgba.len() / 4) as f64;
        if n == 0.0 {
            return (0.0, 0.0);
        }
        let step = ((rgba.len() / 4) / 4096).max(1);
        let (mut sum, mut sum2, mut cnt) = (0.0, 0.0, 0.0);
        for px in rgba.chunks_exact(4).step_by(step) {
            let l = 0.2126 * px[0] as f64 + 0.7152 * px[1] as f64 + 0.0722 * px[2] as f64;
            sum += l;
            sum2 += l * l;
            cnt += 1.0;
        }
        let mean = sum / cnt;
        (mean, (sum2 / cnt - mean * mean).max(0.0).sqrt())
    }

    #[test]
    fn test_malformed_and_empty_inputs() {
        unsafe {
            assert_eq!(aicsiy_raw_abi_version(), 4);
            let mut out = AicsiyRawOutput::default();
            assert_ne!(aicsiy_raw_decode(ptr::null(), 0, 1, &mut out), 0);
            let garbage = b"not a raw image at all!";
            assert_ne!(aicsiy_raw_decode(garbage.as_ptr(), garbage.len(), 0, &mut out), 0);
            assert!(out.pixels.is_null());
            let mut meta = AicsiyRawMeta::default();
            assert!(aicsiy_raw_open_bytes(garbage.as_ptr(), garbage.len(), 0, &mut meta).is_null());
            assert_ne!(meta.err_code, 0);
            aicsiy_raw_close(ptr::null_mut());
            aicsiy_raw_free(ptr::null_mut(), 0);
        }
    }

    #[test]
    fn test_all_9_raw_samples_parity_and_speed() {
        let samples = [
            "20_canon_eos_1000d.cr2",
            "21_canon_eos_r6.cr3",
            "22_nikon_d3.nef",
            "23_sony_alpha_a200.arw",
            "24_apple_iphone_se.dng",
            "25_fujifilm_finepix_s5200.raf",
            "26_olympus_e510.orf",
            "27_panasonic_lumix_lx7.rw2",
            "28_pentax_k200d.pef",
        ];
        let mut failures = Vec::new();
        for name in samples {
            let path = sample_path(name);
            let t0 = Instant::now();
            let (hpix, hw, hh, how, hoh) = decode_via_file(&path, true).unwrap_or_else(|c| panic!("half {} failed: {}", name, c));
            let half_ms = t0.elapsed().as_secs_f64() * 1000.0;

            let t1 = Instant::now();
            let (fpix, fw, fh, fow, foh) = decode_via_file(&path, false).unwrap_or_else(|c| panic!("full {} failed: {}", name, c));
            let full_ms = t1.elapsed().as_secs_f64() * 1000.0;

            assert!(hw > 0 && hh > 0 && fw > 0 && fh > 0);
            assert!(fow == fw && foh == fh && how == fow && hoh == foh);
            let (mean, std) = mean_luma_and_std(&fpix);

            let w = (hw.min(fw / 2)) as usize;
            let h = (hh.min(fh / 2)) as usize;
            let (mut sum2, mut cnt2) = (0.0f64, 0.0f64);
            for y in (0..h).step_by((h / 64).max(1)) {
                for x in (0..w).step_by((w / 64).max(1)) {
                    let hi = (y * hw as usize + x) * 4;
                    let (mut fr, mut fg, mut fb) = (0.0, 0.0, 0.0);
                    for dy in 0..2 {
                        for dx in 0..2 {
                            let fi = ((y * 2 + dy) * fw as usize + (x * 2 + dx)) * 4;
                            fr += fpix[fi] as f64;
                            fg += fpix[fi + 1] as f64;
                            fb += fpix[fi + 2] as f64;
                        }
                    }
                    sum2 += ((hpix[hi] as f64 - fr * 0.25).abs()
                        + (hpix[hi + 1] as f64 - fg * 0.25).abs()
                        + (hpix[hi + 2] as f64 - fb * 0.25).abs())
                        / 3.0;
                    cnt2 += 1.0;
                }
            }
            let mae2 = sum2 / cnt2.max(1.0);
            let (mut h_sum, mut f_sum) = ([0.0f64; 3], [0.0f64; 3]);
            let (mut blk_diff, mut blk_cnt) = (0.0f64, 0.0f64);
            let (bw, bh) = (w / 4, h / 4);
            for by in (0..bh).step_by((bh / 16).max(1)) {
                for bx in (0..bw).step_by((bw / 16).max(1)) {
                    let (mut hs, mut fs) = ([0.0f64; 3], [0.0f64; 3]);
                    for dy in 0..4 {
                        for dx in 0..4 {
                            let hi = ((by * 4 + dy) * hw as usize + (bx * 4 + dx)) * 4;
                            for c in 0..3 {
                                hs[c] += hpix[hi + c] as f64;
                            }
                        }
                    }
                    for dy in 0..8 {
                        for dx in 0..8 {
                            let fi = ((by * 8 + dy) * fw as usize + (bx * 8 + dx)) * 4;
                            for c in 0..3 {
                                fs[c] += fpix[fi + c] as f64;
                            }
                        }
                    }
                    for c in 0..3 {
                        let hm = hs[c] / 16.0;
                        let fm = fs[c] / 64.0;
                        h_sum[c] += hm;
                        f_sum[c] += fm;
                        blk_diff += (hm - fm).abs();
                    }
                    blk_cnt += 1.0;
                }
            }
            let mae8 = blk_diff / (blk_cnt * 3.0).max(1.0);
            let shift = ((h_sum[0] - f_sum[0]).abs() + (h_sum[1] - f_sum[1]).abs() + (h_sum[2] - f_sum[2]).abs())
                / (blk_cnt * 3.0).max(1.0);
            println!("{name}: half={hw}x{hh} ({half_ms:.1}ms) full={fw}x{fh} ({full_ms:.1}ms) luma={mean:.1}±{std:.1} shift={shift:.2} mae8x8={mae8:.2} mae2x2={mae2:.2}");
            let min_luma = match name {
                "20_canon_eos_1000d.cr2" => 100.0,
                "23_sony_alpha_a200.arw" => 85.0,
                "24_apple_iphone_se.dng" => 78.0,
                "21_canon_eos_r6.cr3" => 95.0,
                _ => 78.0,
            };
            if mean < min_luma || mean > 185.0 || std <= 1.0 || shift >= 2.0 || mae8 >= 2.0 || mae2 >= 10.0 {
                failures.push(format!("{name}: luma={mean:.1} (want [{min_luma:.0}, 185]) std={std:.2} shift={shift:.2} mae8={mae8:.2} mae2={mae2:.2}"));
            }
        }
        assert!(failures.is_empty(), "failures: {}", failures.join("; "));
    }

    #[test]
    fn test_exposure_gain_and_shoulder_invariants() {
        assert_eq!(exposure_gain_from_p99(0.0), 1.0);
        assert_eq!(exposure_gain_from_p99(0.002), 1.0);
        assert!(exposure_gain_from_p99(0.03) < 1.15, "dark night gain too high: {}", exposure_gain_from_p99(0.03));
        assert_eq!(exposure_gain_from_p99(0.95), 1.0);
        assert_eq!(exposure_gain_from_p99(1.5), 1.0);
        let g45 = exposure_gain_from_p99(0.45);
        assert!((g45 - 2.0).abs() < 0.02, "expected ~2.0 at p99=0.45, got {g45}");
        let g20 = exposure_gain_from_p99(0.20);
        assert!((g20 - EXPOSURE_MAX_GAIN).abs() < 1e-4, "expected max gain at p99=0.20, got {g20}");

        let lut = srgb_lut();
        let levels = [0.0f32, 0.5, 0.71, 0.72, 0.73, 1.0, 2.0, 5.0];
        let mut prev = 0u8;
        for &v in &levels {
            let px = tonemap_linear_rgb_to_rgba(v, v, v, lut);
            assert_eq!(px[3], 255);
            assert!(px[0] >= prev, "non-monotonic shoulder at v={v}: {} < {prev}", px[0]);
            prev = px[0];
        }
        let nan_px = tonemap_linear_rgb_to_rgba(f32::NAN, -1.0, -0.5, lut);
        assert_eq!(nan_px, [0, 0, 0, 255]);
        let inf_px = tonemap_linear_rgb_to_rgba(f32::INFINITY, 0.5, 0.5, lut);
        assert_eq!(inf_px, [255, 255, 255, 255]);
    }

    #[test]
    fn test_fused_orientations_2_to_8() {
        let sw = 8usize;
        let sh = 6usize;
        let mut src = vec![0u8; sw * sh * 4];
        for y in 0..sh {
            for x in 0..sw {
                let i = (y * sw + x) * 4;
                src[i] = x as u8;
                src[i + 1] = y as u8;
                src[i + 2] = 0;
                src[i + 3] = 255;
            }
        }
        for orient in 2..=8u16 {
            let (dw, dh) = if orient >= 5 { (sh, sw) } else { (sw, sh) };
            let mut dst = vec![0u8; dw * dh * 4];
            if orient <= 4 {
                for y in 0..sh {
                    write_oriented_row_1_to_4::<4>(&src[y * sw * 4..(y + 1) * sw * 4], dst.as_mut_ptr() as usize, sw, sh, y, orient);
                }
            } else {
                scatter_band_transposed::<4>(&src, &mut dst, sw, sh, 0, sh, orient);
            }
            for dy in 0..dh {
                for dx in 0..dw {
                    let (sx, sy) = match orient {
                        2 => (sw - 1 - dx, dy),
                        3 => (sw - 1 - dx, sh - 1 - dy),
                        4 => (dx, sh - 1 - dy),
                        5 => (dy, dx),
                        6 => (dy, sh - 1 - dx),
                        7 => (sw - 1 - dy, sh - 1 - dx),
                        8 => (sw - 1 - dy, dx),
                        _ => (dx, dy),
                    };
                    let i = (dy * dw + dx) * 4;
                    assert_eq!((dst[i], dst[i + 1]), (sx as u8, sy as u8), "orient={orient} ({dx},{dy})");
                }
            }
        }
    }

    #[test]
    fn test_fuji_superccd_fast_matches_rawler() {
        let path = sample_path("25_fujifilm_finepix_s5200.raf");
        let source = RawSource::new(&path).expect("open RAF");
        let (raw, calib) = decode_raw_with_calib(&source).expect("decode RAF");
        drop(source);
        let mut prep = prepare_raw(raw.clone(), calib.clone(), false).expect("prepare RAF");
        assert!(prep.fuji_bayer_fast, "expected fuji_bayer_fast=true for S5200 RAF");
        let (fw, fh) = (prep.out_w as usize, prep.out_h as usize);
        let mut fast_buf = vec![0u8; fw * fh * 4];
        demosaic_prepared_into::<4, _>(&mut prep, OutputGamut::Srgb, srgb_lut(), &mut fast_buf).expect("fast fuji demosaic");

        let inter = develop_intermediate_linear(&raw).expect("rawler develop");
        let dim = inter.dim();
        let orient_code = prep.orient_code;
        let (rw, rh) = if orient_code >= 5 { (dim.h, dim.w) } else { (dim.w, dim.h) };
        assert_eq!((fw, fh), (rw, rh), "fuji fast dims mismatch vs rawler");
        let mut ref_buf = vec![0u8; rw * rh * 4];
        render_linear_intermediate_into::<4, _>(
            &inter,
            &raw,
            &calib,
            OutputGamut::Srgb,
            srgb_lut(),
            false,
            false,
            orient_code,
            CancelToken::none(),
            &mut ref_buf,
        )
        .expect("render ref");

        let bw = fw / 8;
        let bh = fh / 8;
        let mut diff_sum = 0.0f64;
        let mut cnt = 0.0f64;
        for by in (0..bh).step_by((bh / 16).max(1)) {
            for bx in (0..bw).step_by((bw / 16).max(1)) {
                let (mut fs, mut rs) = ([0.0f64; 3], [0.0f64; 3]);
                for dy in 0..8 {
                    for dx in 0..8 {
                        let i = ((by * 8 + dy) * fw + (bx * 8 + dx)) * 4;
                        for c in 0..3 {
                            fs[c] += fast_buf[i + c] as f64;
                            rs[c] += ref_buf[i + c] as f64;
                        }
                    }
                }
                for c in 0..3 {
                    diff_sum += (fs[c] / 64.0 - rs[c] / 64.0).abs();
                }
                cnt += 3.0;
            }
        }
        let mae8 = diff_sum / cnt.max(1.0);
        println!("fuji fast vs rawler: {fw}x{fh} mae8x8={mae8:.3}");
        assert!(mae8 < 2.0, "fuji fast mae8x8={mae8:.3} >= 2.0");
    }

    #[test]
    fn test_dual_illuminant_cct_and_bradford_neutrality() {
        assert!((xy_to_cct(0.44757, 0.40745) - 2856.0).abs() <= 5.0);
        assert!((xy_to_cct(0.34567, 0.35850) - 5003.0).abs() <= 5.0);
        assert!((xy_to_cct(0.31271, 0.32902) - 6504.0).abs() <= 5.0);
        assert!((xy_to_cct(0.29902, 0.31485) - 7504.0).abs() <= 5.0);

        let cm_a = [[1.0492, -0.481, 0.0274], [-0.3519, 1.0911, 0.3009], [-0.0143, 0.1025, 0.6822]];
        let cm_d65 = [[0.8293, -0.1611, -0.1132], [-0.4759, 1.2711, 0.2275], [-0.1013, 0.2415, 0.5509]];
        for wb in [[2.0f32, 1.0, 1.5], [1.2, 1.0, 2.4], [2.8, 1.0, 1.1]] {
            let cn = [1.0 / wb[0], 1.0 / wb[1], 1.0 / wb[2]];
            let m_b = solve_post_wb_matrix(&cm_d65, &IDENTITY_MATRIX_3, &[1.0, 1.0, 1.0], None, &cn, &XYZ_TO_SRGB_D65);
            for r in 0..3 {
                let s = m_b[r][0] + m_b[r][1] + m_b[r][2];
                assert!((s - 1.0).abs() < 1e-4, "ColorMatrix row {r} sum={s} != 1.0");
            }
            let m_a = solve_post_wb_matrix(&cm_a, &IDENTITY_MATRIX_3, &[1.0, 1.0, 1.0], Some(cm_d65), &cn, &XYZ_TO_P3_D65);
            for r in 0..3 {
                let s = m_a[r][0] + m_a[r][1] + m_a[r][2];
                assert!((s - 1.0).abs() < 1e-4, "ForwardMatrix row {r} sum={s} != 1.0");
            }
        }
    }

    #[test]
    fn test_two_tier_srgb_lut_exactness() {
        let lut = srgb_lut();
        for i in 0..=1024 {
            let v = i as f32 / 65536.0;
            let exact = (srgb_apply_gamma(v).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
            let got = lut.encode(v);
            assert_eq!(got, exact, "shadow LUT mismatch at v={v}: got={got} exact={exact}");
        }
        for i in 0..=4096 {
            let v = i as f32 / 4096.0;
            let exact = (srgb_apply_gamma(v).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
            let got = lut.encode(v);
            assert!((got as i32 - exact as i32).abs() <= 1, "coarse LUT mismatch at v={v}: got={got} exact={exact}");
        }
    }

    #[test]
    fn test_abi_v3_gamut_and_16bit_decode() {
        let path = sample_path("21_canon_eos_r6.cr3");
        let s = path.to_str().unwrap();
        let mut meta = AicsiyRawMeta::default();
        unsafe {
            let h = aicsiy_raw_open_file(s.as_ptr(), s.len(), 1, &mut meta);
            assert!(!h.is_null());
            let npx = (meta.width as usize) * (meta.height as usize);
            let mut srgb8 = vec![0u8; npx * 4];
            let mut p3_8 = vec![0u8; npx * 4];
            let mut adobe8 = vec![0u8; npx * 4];
            let mut srgb16 = vec![0u8; npx * 8];
            assert_eq!(aicsiy_raw_demosaic_into_gamut(h, srgb8.as_mut_ptr(), srgb8.len(), 0), 0);
            assert_eq!(aicsiy_raw_demosaic_into_gamut(h, p3_8.as_mut_ptr(), p3_8.len(), 1), 0);
            assert_eq!(aicsiy_raw_demosaic_into_gamut(h, adobe8.as_mut_ptr(), adobe8.len(), 2), 0);
            assert_eq!(aicsiy_raw_demosaic_16_into(h, srgb16.as_mut_ptr(), srgb16.len(), 0), 0);
            aicsiy_raw_close(h);

            let mut max_8_vs_16 = 0i32;
            let mut nonzero_low = 0usize;
            let mut p3_diff = 0usize;
            for i in (0..npx).step_by((npx / 4096).max(1)) {
                let r8 = srgb8[i * 4];
                let g8 = srgb8[i * 4 + 1];
                let b8 = srgb8[i * 4 + 2];
                let r16 = u16::from_be_bytes([srgb16[i * 8], srgb16[i * 8 + 1]]);
                let g16 = u16::from_be_bytes([srgb16[i * 8 + 2], srgb16[i * 8 + 3]]);
                let b16 = u16::from_be_bytes([srgb16[i * 8 + 4], srgb16[i * 8 + 5]]);
                if (r16 & 0xFF) != 0 && (r16 & 0xFF) != (r16 >> 8) {
                    nonzero_low += 1;
                }
                for (a, b) in [(r8, (r16 + 128) / 257), (g8, (g16 + 128) / 257), (b8, (b16 + 128) / 257)] {
                    max_8_vs_16 = max_8_vs_16.max((a as i32 - b as i32).abs());
                }
                if (r8 as i32 - p3_8[i * 4] as i32).abs() > 1
                    || (g8 as i32 - p3_8[i * 4 + 1] as i32).abs() > 1
                    || (b8 as i32 - p3_8[i * 4 + 2] as i32).abs() > 1
                {
                    p3_diff += 1;
                }
            }
            assert!(nonzero_low > 64, "16-bit decode lacks true 16-bit precision: nonzero_low={nonzero_low}");
            assert!(max_8_vs_16 <= 1, "8-bit vs 16-bit mismatch: max_diff={max_8_vs_16}");
            assert!(p3_diff > 16, "Display P3 output unexpectedly identical to sRGB: p3_diff={p3_diff}");
            assert!(adobe8.chunks_exact(4).any(|px| px[3] == 255));
        }
    }

    #[test]
    fn test_abi_v4_handle_reuse_and_cancellation() {
        let path = sample_path("20_canon_eos_1000d.cr2");
        let s = path.to_str().unwrap();
        let cancel = AtomicU32::new(0);
        let mut meta = AicsiyRawMeta::default();
        unsafe {
            let h = aicsiy_raw_open_file_v4(s.as_ptr(), s.len(), &cancel, &mut meta);
            assert!(!h.is_null(), "open_file_v4 failed: err={}", meta.err_code);
            let (full_w, full_h) = (meta.width, meta.height);
            assert!(full_w > 100 && full_h > 100);

            let mut half_meta = AicsiyRawMeta::default();
            assert_eq!(aicsiy_raw_query_dims(h, 1, &mut half_meta), 0);
            assert_eq!(half_meta.width, full_w / 2);
            assert_eq!(half_meta.height, full_h / 2);
            assert_eq!(half_meta.orig_width, full_w);
            assert_eq!(half_meta.orig_height, full_h);

            // Reuse same handle: half 8-bit -> full 8-bit (RCD) -> full 16-bit (RCD)
            let mut half_buf = vec![0u8; (half_meta.width as usize) * (half_meta.height as usize) * 4];
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 8, 0, &cancel, half_buf.as_mut_ptr(), half_buf.len()), 0);

            let mut full_buf = vec![0u8; (full_w as usize) * (full_h as usize) * 4];
            assert_eq!(aicsiy_raw_demosaic_v4(h, 0, 0, 8, 0, &cancel, full_buf.as_mut_ptr(), full_buf.len()), 0);

            let mut full16_buf = vec![0u8; (full_w as usize) * (full_h as usize) * 8];
            assert_eq!(aicsiy_raw_demosaic_v4(h, 0, 0, 16, 2, &cancel, full16_buf.as_mut_ptr(), full16_buf.len()), 0);

            // Cancellation check: pre-set cancel flag must return ERR_CANCELLED immediately
            cancel.store(1, Ordering::Relaxed);
            assert_eq!(aicsiy_raw_demosaic_v4(h, 0, 0, 8, 0, &cancel, full_buf.as_mut_ptr(), full_buf.len()), ERR_CANCELLED);
            aicsiy_raw_close(h);

            let mut cmeta = AicsiyRawMeta::default();
            let ch = aicsiy_raw_open_file_v4(s.as_ptr(), s.len(), &cancel, &mut cmeta);
            assert!(ch.is_null());
            assert_eq!(cmeta.err_code, ERR_CANCELLED);
        }
    }

    #[test]
    fn test_highlight_reconstruction_eliminates_magenta() {
        // Classic clipped neutral white: WB = [2.1, 1.0, 1.6], sensor raw = [0.85, 1.0 (clipped), 1.0 (clipped)]
        // Post-WB before reconstruction = [1.785, 1.0, 1.6] -> would be strongly magenta without reconstruction!
        let clip = [2.1f32, 1.0, 1.6];
        let (r, g, b) = reconstruct_highlight_rgb(1.785, 1.0, 1.6, clip);
        assert!((r - g).abs() < 0.05 && (r - b).abs() < 0.05, "expected neutral reconstructed highlight, got ({r}, {g}, {b})");
        // Verify unclipped saturated red stays untouched
        let (sr, sg, sb) = reconstruct_highlight_rgb(1.5, 0.1, 0.08, clip);
        assert!((sr - 1.5).abs() < 1e-6 && (sg - 0.1).abs() < 1e-6 && (sb - 0.08).abs() < 1e-6);
        // Verify AVX2+scalar strip parity
        let mut r_avx = vec![0.3, 1.785, 1.5, 0.5, 2.1, 0.0, 0.9, 1.2, 0.4];
        let mut g_avx = vec![0.4, 1.0, 0.1, 0.5, 1.0, 0.0, 0.95, 1.0, 0.4];
        let mut b_avx = vec![0.2, 1.6, 0.08, 0.5, 1.6, 0.0, 0.85, 1.1, 0.4];
        let mut r_sc = r_avx.clone();
        let mut g_sc = g_avx.clone();
        let mut b_sc = b_avx.clone();
        process_rgb_strip(&mut r_avx, &mut g_avx, &mut b_avx, clip, &IDENTITY_MATRIX_3);
        process_rgb_strip_scalar(&mut r_sc, &mut g_sc, &mut b_sc, clip, &IDENTITY_MATRIX_3);
        for i in 0..r_avx.len() {
            assert!((r_avx[i] - r_sc[i]).abs() < 1e-4 && (g_avx[i] - g_sc[i]).abs() < 1e-4 && (b_avx[i] - b_sc[i]).abs() < 1e-4,
                "AVX2 vs scalar mismatch at {i}: avx=({},{},{}) sc=({},{},{})", r_avx[i], g_avx[i], b_avx[i], r_sc[i], g_sc[i], b_sc[i]);
        }
    }

    #[test]
    fn test_dng_opcode_list2_gain_map_parse_and_eval() {
        let mut buf = Vec::new();
        buf.extend_from_slice(&1u32.to_be_bytes()); // count = 1
        buf.extend_from_slice(&9u32.to_be_bytes()); // opcode_id = 9 (GainMap)
        buf.extend_from_slice(&0x01030000u32.to_be_bytes()); // dng_version
        buf.extend_from_slice(&0u32.to_be_bytes()); // flags
        let param_len = 76u32 + 4 * 4;
        buf.extend_from_slice(&param_len.to_be_bytes());
        // top=0, left=0, bottom=100, right=100, plane=0, planes=1, row_pitch=1, col_pitch=1, mpv=2, mph=2
        for v in [0u32, 0, 100, 100, 0, 1, 1, 1, 2, 2] {
            buf.extend_from_slice(&v.to_be_bytes());
        }
        // spacing_v=1.0, spacing_h=1.0, origin_v=0.0, origin_h=0.0
        for v in [1.0f64, 1.0, 0.0, 0.0] {
            buf.extend_from_slice(&v.to_be_bytes());
        }
        buf.extend_from_slice(&1u32.to_be_bytes()); // map_planes = 1
        // 2x2 gains: TL=1.0, TR=2.0, BL=2.0, BR=3.0
        for v in [1.0f32, 2.0, 2.0, 3.0] {
            buf.extend_from_slice(&v.to_be_bytes());
        }
        let gms = parse_opcode_list2_gain_maps(&buf);
        assert_eq!(gms.len(), 1);
        assert!((gms[0].gain_at(0, 0) - 1.0).abs() < 1e-5);
        assert!((gms[0].gain_at(50, 50) - 2.0).abs() < 1e-4);
        assert!((gms[0].gain_at(0, 50) - 1.5).abs() < 1e-4);
    }

    #[test]
    fn test_xtrans_6x6_superpixel_and_markesteijn_parity() {
        // Canonical Fujifilm X-Trans 6x6 CFA:
        // row 0: G B G G R G
        // row 1: R G R B G B
        // row 2: G B G G R G
        // row 3: G R G G B G
        // row 4: B G B R G R
        // row 5: G R G G B G
        let cfa = CFA::new("GBGGRGRGRBGBGBGGRGGRGGBGBGBRGRGRGGBG");
        assert_eq!(cfa.width, 6);
        assert_eq!(cfa.height, 6);
        let w = 120usize;
        let h = 120usize;
        let mut samples = vec![0u16; w * h];
        // Synthetic smooth neutral gradient + colored square so both half & Markesteijn can be verified
        for y in 0..h {
            for x in 0..w {
                let c = cfa.color_at(y, x);
                let base = 2000.0 + (x as f32 / w as f32) * 8000.0;
                let v = match c {
                    0 => base * 0.5, // will be balanced by wb=[2,1,1.5]
                    1 => base,
                    _ => base / 1.5,
                };
                samples[y * w + x] = (v as u16).min(16383);
            }
        }
        let roi = Rect::new(Point::new(0, 0), Dim2::new(w, h));
        let lvl = XTransLevels { bl: vec![0.0], bl_w: 1, bl_h: 1, wl: vec![16383.0] };
        let wb = [2.0f32, 1.0, 1.5, 1.0];
        let colors = rawler::cfa::PlaneColor::default();
        let calib_empty = DngColorCalib::default();
        let plan = ColorRenderPlan::new(IDENTITY_MATRIX_3, OutputGamut::Srgb, &calib_empty, 0.0);

        let mut half_buf = vec![0u8; (w / 2) * (h / 2) * 4];
        demosaic_xtrans_half_into::<4, _>(
            &samples, w, h, roi, &cfa, &lvl, &wb, &[], Point::new(0, 0),
            &plan, srgb_lut(), 1, CancelToken::none(), &mut half_buf,
        ).expect("xtrans half");

        let mut full1_buf = vec![0u8; w * h * 4];
        demosaic_xtrans_markesteijn_into::<4, _>(
            &samples, w, h, roi, &cfa, &colors, &lvl, &wb, &[], Point::new(0, 0),
            &plan, srgb_lut(), 1, 1, CancelToken::none(), &mut full1_buf,
        ).expect("xtrans markesteijn 1-pass");

        let mut full3_buf = vec![0u8; w * h * 8];
        demosaic_xtrans_markesteijn_into::<8, _>(
            &samples, w, h, roi, &cfa, &colors, &lvl, &wb, &[], Point::new(0, 0),
            &plan, srgb_lut16(), 3, 1, CancelToken::none(), &mut full3_buf,
        ).expect("xtrans markesteijn 3-pass 16-bit");

        // Center pixel should be neutral gray (R ≈ G ≈ B) and half ≈ full1 ≈ full3
        let ci_h = ((h / 4) * (w / 2) + (w / 4)) * 4;
        let ci_f = ((h / 2) * w + (w / 2)) * 4;
        let ci_16 = ((h / 2) * w + (w / 2)) * 8;
        let hr = half_buf[ci_h] as i32;
        let hg = half_buf[ci_h + 1] as i32;
        let hb = half_buf[ci_h + 2] as i32;
        let fr = full1_buf[ci_f] as i32;
        let fg = full1_buf[ci_f + 1] as i32;
        let fb = full1_buf[ci_f + 2] as i32;
        let r16 = (u16::from_be_bytes([full3_buf[ci_16], full3_buf[ci_16 + 1]]) >> 8) as i32;
        assert!((hr - hg).abs() <= 4 && (hg - hb).abs() <= 4, "xtrans half not neutral: ({hr},{hg},{hb})");
        assert!((fr - fg).abs() <= 4 && (fg - fb).abs() <= 4, "xtrans mark1 not neutral: ({fr},{fg},{fb})");
        assert!((hr - fr).abs() <= 6 && (fr - r16).abs() <= 4, "xtrans half/mark1/mark3 mismatch: {hr}/{fr}/{r16}");
    }

    #[test]
    fn test_chroma_denoise_5x5_ycbcr_8bit_and_16bit() {
        // 1. Verify exactness of 9-element median network across deterministic pseudo-random permutations
        let mut seed = 0x1234_5678u32;
        let mut next_f32 = || -> f32 {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            ((seed >> 8) as f32) / (1u32 << 24) as f32 * 2.0 - 1.0
        };
        for _ in 0..200 {
            let mut arr = [0.0f32; 9];
            for slot in &mut arr {
                *slot = next_f32();
            }
            let got = median9_f32(arr);
            arr.sort_by(|a, b| a.total_cmp(b));
            assert_eq!(got, arr[4], "median9_f32 mismatch");
        }

        // 2. Multi-band (h=136 crosses 64-row band boundaries at y=64,128) test image:
        //    Left half: dark neutral gray (Y=0.20) + strong zero-mean chroma noise
        //    Right half: bright neutral gray (Y=0.80) + strong zero-mean chroma noise
        //    Bottom strip (y >= 96): isoluminant red vs blue edge (Y=0.45 on both sides)
        let w = 64usize;
        let h = 136usize;
        let mut rgba8 = vec![0u8; w * h * 4];
        let mut rgba16 = vec![0u8; w * h * 8];
        let mut orig_y = vec![0.0f32; w * h];
        for y in 0..h {
            for x in 0..w {
                let (yc, mut cb, mut cr) = if y < 96 {
                    let base_y = if x < w / 2 { 0.22f32 } else { 0.78f32 };
                    // Deterministic high-ISO salt-and-pepper / uniform chroma noise
                    let n_cb = next_f32() * 0.11;
                    let n_cr = next_f32() * 0.11;
                    (base_y, n_cb, n_cr)
                } else {
                    // Clean isoluminant color edge: reddish on left, bluish on right, both Y=0.45
                    if x < w / 2 {
                        (0.45f32, -0.22, 0.30)
                    } else {
                        (0.45f32, 0.32, -0.20)
                    }
                };
                // Clamp Cb/Cr slightly so RGB stays strictly inside [0, 1] and Y is exact
                let r = (yc + cr).clamp(0.0, 1.0);
                let b = (yc + cb).clamp(0.0, 1.0);
                let g = (yc - YCBCR_KR_OVER_KG * cr - YCBCR_KB_OVER_KG * cb).clamp(0.0, 1.0);
                let actual_y = YCBCR_KR * r + YCBCR_KG * g + YCBCR_KB * b;
                cb = b - actual_y;
                cr = r - actual_y;
                let _ = (cb, cr);
                orig_y[y * w + x] = actual_y;
                let i8 = (y * w + x) * 4;
                rgba8[i8] = (r * 255.0 + 0.5) as u8;
                rgba8[i8 + 1] = (g * 255.0 + 0.5) as u8;
                rgba8[i8 + 2] = (b * 255.0 + 0.5) as u8;
                rgba8[i8 + 3] = 255;
                let i16 = (y * w + x) * 8;
                let [rh, rl] = ((r * 65535.0 + 0.5) as u16).to_be_bytes();
                let [gh, gl] = ((g * 65535.0 + 0.5) as u16).to_be_bytes();
                let [bh, bl] = ((b * 65535.0 + 0.5) as u16).to_be_bytes();
                rgba16[i16..i16 + 8].copy_from_slice(&[rh, rl, gh, gl, bh, bl, 0xFF, 0xFF]);
            }
        }

        let chroma_rms8 = |buf: &[u8], y0: usize, y1: usize, x0: usize, x1: usize| -> f32 {
            let mut sum2 = 0.0f64;
            let mut cnt = 0.0f64;
            for y in y0..y1 {
                for x in x0..x1 {
                    let i = (y * w + x) * 4;
                    let r = buf[i] as f64 / 255.0;
                    let g = buf[i + 1] as f64 / 255.0;
                    let b = buf[i + 2] as f64 / 255.0;
                    let yy = 0.2126 * r + 0.7152 * g + 0.0722 * b;
                    sum2 += (b - yy).powi(2) + (r - yy).powi(2);
                    cnt += 1.0;
                }
            }
            (sum2 / cnt).sqrt() as f32
        };
        let chroma_rms16 = |buf: &[u8], y0: usize, y1: usize, x0: usize, x1: usize| -> f32 {
            let mut sum2 = 0.0f64;
            let mut cnt = 0.0f64;
            for y in y0..y1 {
                for x in x0..x1 {
                    let i = (y * w + x) * 8;
                    let r = u16::from_be_bytes([buf[i], buf[i + 1]]) as f64 / 65535.0;
                    let g = u16::from_be_bytes([buf[i + 2], buf[i + 3]]) as f64 / 65535.0;
                    let b = u16::from_be_bytes([buf[i + 4], buf[i + 5]]) as f64 / 65535.0;
                    let yy = 0.2126 * r + 0.7152 * g + 0.0722 * b;
                    sum2 += (b - yy).powi(2) + (r - yy).powi(2);
                    cnt += 1.0;
                }
            }
            (sum2 / cnt).sqrt() as f32
        };

        let before8_left = chroma_rms8(&rgba8, 4, 92, 4, 28);
        let before8_right = chroma_rms8(&rgba8, 4, 92, 36, 60);
        let before16_left = chroma_rms16(&rgba16, 4, 92, 4, 28);

        apply_chroma_denoise_rgba::<4>(&mut rgba8, w, h, CancelToken::none()).expect("denoise 8-bit");
        apply_chroma_denoise_rgba::<8>(&mut rgba16, w, h, CancelToken::none()).expect("denoise 16-bit");

        let after8_left = chroma_rms8(&rgba8, 4, 92, 4, 28);
        let after8_right = chroma_rms8(&rgba8, 4, 92, 36, 60);
        let after16_left = chroma_rms16(&rgba16, 4, 92, 4, 28);

        assert!(
            after8_left < before8_left * 0.40 && after8_right < before8_right * 0.40,
            "8-bit chroma noise not sufficiently suppressed: left {before8_left:.4}->{after8_left:.4}, right {before8_right:.4}->{after8_right:.4}"
        );
        assert!(
            after16_left < before16_left * 0.40,
            "16-bit chroma noise not sufficiently suppressed: {before16_left:.4}->{after16_left:.4}"
        );

        // Verify luminance Y preservation across the entire image including the sharp edge at x=31/32
        let mut max_dy8 = 0.0f32;
        let mut max_dy16 = 0.0f32;
        for y in 0..h {
            for x in 0..w {
                let i8 = (y * w + x) * 4;
                assert_eq!(rgba8[i8 + 3], 255);
                let y8 = YCBCR_KR * (rgba8[i8] as f32 / 255.0)
                    + YCBCR_KG * (rgba8[i8 + 1] as f32 / 255.0)
                    + YCBCR_KB * (rgba8[i8 + 2] as f32 / 255.0);
                max_dy8 = max_dy8.max((y8 - orig_y[y * w + x]).abs());

                let i16 = (y * w + x) * 8;
                assert_eq!((rgba16[i16 + 6], rgba16[i16 + 7]), (0xFF, 0xFF));
                let r16 = u16::from_be_bytes([rgba16[i16], rgba16[i16 + 1]]) as f32 / 65535.0;
                let g16 = u16::from_be_bytes([rgba16[i16 + 2], rgba16[i16 + 3]]) as f32 / 65535.0;
                let b16 = u16::from_be_bytes([rgba16[i16 + 4], rgba16[i16 + 5]]) as f32 / 65535.0;
                let y16 = YCBCR_KR * r16 + YCBCR_KG * g16 + YCBCR_KB * b16;
                max_dy16 = max_dy16.max((y16 - orig_y[y * w + x]).abs());
            }
        }
        assert!(max_dy8 < 0.015, "8-bit luma Y drifted too much: max_dy8={max_dy8}");
        assert!(max_dy16 < 0.005, "16-bit luma Y drifted too much: max_dy16={max_dy16}");

        // Verify sharp luminance edge step at x=31 -> x=32 stayed razor sharp
        let edge_left_y = {
            let i = (40 * w + 31) * 4;
            YCBCR_KR * (rgba8[i] as f32 / 255.0)
                + YCBCR_KG * (rgba8[i + 1] as f32 / 255.0)
                + YCBCR_KB * (rgba8[i + 2] as f32 / 255.0)
        };
        let edge_right_y = {
            let i = (40 * w + 32) * 4;
            YCBCR_KR * (rgba8[i] as f32 / 255.0)
                + YCBCR_KG * (rgba8[i + 1] as f32 / 255.0)
                + YCBCR_KB * (rgba8[i + 2] as f32 / 255.0)
        };
        assert!(
            (edge_right_y - edge_left_y) > 0.54,
            "sharp luma edge degraded: left={edge_left_y:.3}, right={edge_right_y:.3}"
        );

        // Verify isoluminant red/blue color edge at y=115, x=31 vs x=32 stayed distinct (no color bleed)
        let red_side = &rgba8[(115 * w + 31) * 4..(115 * w + 31) * 4 + 4];
        let blue_side = &rgba8[(115 * w + 32) * 4..(115 * w + 32) * 4 + 4];
        assert!(
            red_side[0] > red_side[2] + 90 && blue_side[2] > blue_side[0] + 90,
            "isoluminant color edge bled: red_side={red_side:?}, blue_side={blue_side:?}"
        );

        // 3. Boundary stability on tiny images (1x1, 2x2, 3x3, 5x5)
        for (tw, th) in [(1usize, 1usize), (2, 2), (3, 3), (5, 5), (7, 3)] {
            let mut b8 = vec![128u8; tw * th * 4];
            let mut b16 = vec![0x80u8; tw * th * 8];
            apply_chroma_denoise_rgba::<4>(&mut b8, tw, th, CancelToken::none()).expect("tiny 8");
            apply_chroma_denoise_rgba::<8>(&mut b16, tw, th, CancelToken::none()).expect("tiny 16");
        }
    }

    #[test]
    fn test_dng_hue_sat_map_and_tone_curve_parse_and_eval() {
        use rawler::formats::tiff::Entry;

        // 1. ProPhoto <-> XYZ D50 exact inverse check + neutral preservation across all gamuts
        let prod = mul_3x3(&XYZ_D50_TO_PROPHOTO, &PROPHOTO_TO_XYZ_D50);
        for r in 0..3 {
            for c in 0..3 {
                let want = if r == c { 1.0 } else { 0.0 };
                assert!((prod[r][c] - want).abs() < 1e-4, "ProPhoto inverse mismatch at ({r},{c}): {}", prod[r][c]);
            }
        }
        // Extended sRGB encode/decode exact round-trip including >1.0 HDR headroom
        for &x in &[0.0f32, 0.001, 0.0031308, 0.05, 0.25, 0.5, 0.9, 1.0, 1.5, 2.5] {
            let rt = srgb_decode_ext(srgb_encode_ext(x));
            assert!((rt - x).abs() < 1e-5, "srgb_ext round-trip mismatch at {x}: got {rt}");
        }

        // 2. Construct valid IFD with dual-illuminant ProfileHueSatMap (dims 6x2x2) + ProfileToneCurve
        let make_entry = |tag: DngTag, val: TiffValue| Entry {
            tag: tag as u16,
            value: val,
            embedded: None,
        };
        let mut ifd = IFD::default();
        // dims: hue=6, sat=2, val=2 -> 24 entries -> 72 floats
        let (hd, sd, vd) = (6usize, 2usize, 2usize);
        let mut d1 = Vec::with_capacity(hd * sd * vd * 3);
        let mut d2 = Vec::with_capacity(hd * sd * vd * 3);
        for v in 0..vd {
            for h in 0..hd {
                for s in 0..sd {
                    // Data1: shift hue +30 deg on saturated red/yellow, boost sat 1.2x; val=1 scales val 1.1x
                    let dh1 = if s == 1 { 30.0 } else { 0.0 };
                    let ds1 = if s == 1 { 1.2 } else { 1.0 };
                    let dv1 = if v == 1 && s == 1 { 1.1 } else { 1.0 };
                    d1.extend_from_slice(&[dh1, ds1, dv1]);
                    // Data2: shift hue -30 deg, scale sat 0.8x; val=1 scales val 0.9x
                    let dh2 = if s == 1 { -30.0 } else { 0.0 };
                    let ds2 = if s == 1 { 0.8 } else { 1.0 };
                    let dv2 = if v == 1 && s == 1 { 0.9 } else { 1.0 };
                    d2.extend_from_slice(&[dh2, ds2, dv2]);
                    let _ = h;
                }
            }
        }
        ifd.entries.insert(
            DngTag::ProfileHueSatMapDims as u16,
            make_entry(DngTag::ProfileHueSatMapDims, TiffValue::Long(vec![6, 2, 2])),
        );
        ifd.entries.insert(
            DngTag::ProfileHueSatMapData1 as u16,
            make_entry(DngTag::ProfileHueSatMapData1, TiffValue::Float(d1.clone())),
        );
        ifd.entries.insert(
            DngTag::ProfileHueSatMapData2 as u16,
            make_entry(DngTag::ProfileHueSatMapData2, TiffValue::Float(d2.clone())),
        );
        ifd.entries.insert(
            DngTag::ProfileHueSatMapEncoding as u16,
            make_entry(DngTag::ProfileHueSatMapEncoding, TiffValue::Long(vec![0])),
        );
        // Smooth S-curve tone curve
        let curve_pts = vec![0.0f32, 0.0, 0.25, 0.18, 0.5, 0.52, 0.75, 0.84, 1.0, 1.0];
        ifd.entries.insert(
            DngTag::ProfileToneCurve as u16,
            make_entry(DngTag::ProfileToneCurve, TiffValue::Float(curve_pts)),
        );

        let calib = read_dng_calib_from_ifds(Some(&ifd), None);
        let hsm_data = calib.hue_sat_map.as_ref().expect("parsed hue_sat_map");
        assert_eq!((hsm_data.hue_divs, hsm_data.sat_divs, hsm_data.val_divs), (6, 2, 2));
        assert_eq!(hsm_data.encoding, 0);
        assert!(hsm_data.data2.is_some());

        // Dual-illuminant interpolation: w2=0 -> Data1 (+30°), w2=1 -> Data2 (-30°), w2=0.5 -> cancels to identity!
        let r_d1 = hsm_data.resolve(0.0).expect("Data1 non-identity");
        let r_d2 = hsm_data.resolve(1.0).expect("Data2 non-identity");
        assert!(hsm_data.resolve(0.5).is_none(), "50/50 blend of opposite maps should collapse to identity None");

        // Pure red (hue=0°, s=1, v=1): Data1 shifts hue +30° -> orange (r > g > b, g ≈ 0.5*v)
        let (r1, g1, b1) = r_d1.apply(1.0, 0.0, 0.0);
        assert!(r1 > 1.05 && g1 > 0.45 && b1 < 1e-4, "Data1 +30 deg shift unexpected: ({r1},{g1},{b1})");
        // Data2 shifts hue -30° (wraps 360° -> 330° magenta/rose: r > b > g) and scales sat 0.8, val 0.9
        let (r2, g2, b2) = r_d2.apply(1.0, 0.0, 0.0);
        assert!(r2 > b2 && b2 > g2 && (r2 - 0.9).abs() < 1e-3, "Data2 -30 deg wrap unexpected: ({r2},{g2},{b2})");
        // Neutral gray stays strictly neutral under hue/sat map
        let (ng_r, ng_g, ng_b) = r_d1.apply(0.4, 0.4, 0.4);
        assert!((ng_r - 0.4).abs() < 1e-5 && (ng_g - 0.4).abs() < 1e-5 && (ng_b - 0.4).abs() < 1e-5);

        // Verify sRGB encoding mode (encoding = 1)
        let mut ifd_srgb = ifd.clone();
        ifd_srgb.entries.insert(
            DngTag::ProfileHueSatMapEncoding as u16,
            make_entry(DngTag::ProfileHueSatMapEncoding, TiffValue::Long(vec![1])),
        );
        let calib_srgb = read_dng_calib_from_ifds(Some(&ifd_srgb), None);
        let r_srgb = calib_srgb.hue_sat_map.as_ref().unwrap().resolve(0.0).unwrap();
        assert!(r_srgb.srgb_encoding);
        // For mid-dark linear red (0.2, 0.0, 0.0), sRGB encoding raises V to ~0.48 so val-axis interpolation differs from linear!
        let lin_out = r_d1.apply(0.2, 0.0, 0.0);
        let srgb_out = r_srgb.apply(0.2, 0.0, 0.0);
        assert!((lin_out.0 - srgb_out.0).abs() > 0.005, "sRGB encoding should affect val interpolation: lin={lin_out:?} srgb={srgb_out:?}");

        // Verify ToneCurve knots, monotonicity, and hue preservation
        let tc = calib.tone_curve.as_ref().expect("parsed tone_curve");
        assert!((tc.eval(0.0) - 0.0).abs() < 1e-5);
        assert!((tc.eval(0.25) - 0.18).abs() < 1e-3);
        assert!((tc.eval(0.5) - 0.52).abs() < 1e-3);
        assert!((tc.eval(0.75) - 0.84).abs() < 1e-3);
        assert!((tc.eval(1.0) - 1.0).abs() < 1e-5);
        let mut prev = 0.0f32;
        for i in 0..=256 {
            let y = tc.eval(i as f32 / 256.0);
            assert!(y >= prev - 1e-6 && y <= 1.0, "non-monotonic tone curve at i={i}: {y} < {prev}");
            prev = y;
        }
        // Hue preservation in apply_rgb
        let (tr, tg, tb) = tc.apply_rgb(0.8, 0.5, 0.2);
        let ratio_in = (0.5 - 0.2) / (0.8 - 0.2);
        let ratio_out = (tg - tb) / (tr - tb);
        assert!((ratio_in - ratio_out).abs() < 1e-5, "tone curve shifted hue ratio: in={ratio_in} out={ratio_out}");

        // Verify ColorRenderPlan combines HueSatMap + Shoulder + ToneCurve cleanly across all gamuts
        for gamut in [OutputGamut::Srgb, OutputGamut::DisplayP3, OutputGamut::AdobeRgb] {
            let plan = ColorRenderPlan::new(IDENTITY_MATRIX_3, gamut, &calib, 0.0);
            assert!(!plan.is_fast_path());
            let (hr, hg, hb) = plan.map_cam_wb_to_tonemapped(2.5, 2.5, 2.5);
            assert!(hr.is_finite() && hr > 0.85 && hr <= 1.0 && (hr - hg).abs() < 1e-3 && (hr - hb).abs() < 1e-3,
                "highlight protection failed for {gamut:?}: ({hr},{hg},{hb})");
        }

        // 3. Malformed DNG protection checks (must reject cleanly without panic)
        let mut bad_dims = IFD::default();
        bad_dims.entries.insert(
            DngTag::ProfileHueSatMapDims as u16,
            make_entry(DngTag::ProfileHueSatMapDims, TiffValue::Long(vec![0, 10, 1])),
        );
        bad_dims.entries.insert(
            DngTag::ProfileHueSatMapData1 as u16,
            make_entry(DngTag::ProfileHueSatMapData1, TiffValue::Float(vec![0.0; 30])),
        );
        assert!(read_dng_calib_from_ifds(Some(&bad_dims), None).hue_sat_map.is_none());

        let mut huge_dims = IFD::default();
        huge_dims.entries.insert(
            DngTag::ProfileHueSatMapDims as u16,
            make_entry(DngTag::ProfileHueSatMapDims, TiffValue::Long(vec![100_000, 100_000, 100])),
        );
        assert!(read_dng_calib_from_ifds(Some(&huge_dims), None).hue_sat_map.is_none());

        // Truncated Data2 falls back cleanly to valid Data1
        let mut trunc_d2 = ifd.clone();
        trunc_d2.entries.insert(
            DngTag::ProfileHueSatMapData2 as u16,
            make_entry(DngTag::ProfileHueSatMapData2, TiffValue::Float(vec![0.0; 9])),
        );
        let cal_trunc = read_dng_calib_from_ifds(Some(&trunc_d2), None);
        assert!(cal_trunc.hue_sat_map.as_ref().is_some_and(|m| m.data2.is_none()));

        // Negative sat_scale rejected
        let mut neg_sat = ifd.clone();
        let mut bad_d1 = d1.clone();
        bad_d1[1] = -0.5;
        neg_sat.entries.insert(
            DngTag::ProfileHueSatMapData1 as u16,
            make_entry(DngTag::ProfileHueSatMapData1, TiffValue::Float(bad_d1)),
        );
        assert!(read_dng_calib_from_ifds(Some(&neg_sat), None).hue_sat_map.is_none());

        // Unknown encoding > 1 rejected
        let mut bad_enc = ifd.clone();
        bad_enc.entries.insert(
            DngTag::ProfileHueSatMapEncoding as u16,
            make_entry(DngTag::ProfileHueSatMapEncoding, TiffValue::Long(vec![7])),
        );
        assert!(read_dng_calib_from_ifds(Some(&bad_enc), None).hue_sat_map.is_none());

        // Invalid & identity tone curves return None
        assert!(DngToneCurve::from_pairs(&[0.0, 0.0, 1.0]).is_none()); // odd length
        assert!(DngToneCurve::from_pairs(&[0.0, 0.0, 0.6, 0.5, 0.4, 0.7, 1.0, 1.0]).is_none()); // non-monotonic x
        assert!(DngToneCurve::from_pairs(&[0.0, 0.0, f32::NAN, 0.5, 1.0, 1.0]).is_none());
        assert!(DngToneCurve::from_pairs(&[0.0, 0.0, 0.25, 0.25, 0.75, 0.75, 1.0, 1.0]).is_none()); // identity
    }

    #[test]
    fn test_fuji_superccd_catmull_rom_precision_and_anti_ringing() {
        // 1. Verify Catmull-Rom weights sum to 1 and reproduce linear & quadratic polynomials
        for i in 0..=20 {
            let t = i as f32 / 20.0;
            let w = catmull_rom_weights(t);
            let sum = w[0] + w[1] + w[2] + w[3];
            assert!((sum - 1.0).abs() < 1e-6, "weight sum != 1 at t={t}: {sum}");
            let lin = w[0] * (-1.0) + w[1] * 0.0 + w[2] * 1.0 + w[3] * 2.0;
            assert!((lin - t).abs() < 1e-6, "linear reproduction failed at t={t}: {lin}");
            let quad = w[0] * 1.0 + w[1] * 0.0 + w[2] * 1.0 + w[3] * 4.0;
            assert!((quad - t * t).abs() < 1e-6, "quadratic reproduction failed at t={t}: {quad}");
        }

        let (raw_w, raw_h) = (64usize, 64usize);
        let (rot_w, rot_h) = (44usize, 44usize);
        let src_cx = raw_w as f64 / 2.0;
        let src_cy = raw_h as f64 / 2.0;
        let crop_cx = rot_w as f64 / 2.0;
        let crop_cy = rot_h as f64 / 2.0;

        // 2. Constant field preservation (including extra_rotate=false & true, all boundary coords)
        let const_img = vec![[0.25f32, 0.55, 0.85]; raw_w * raw_h];
        for extra_rot in [false, true] {
            for r in 0..rot_h {
                for c in 0..rot_w {
                    let p = sample_fuji_rot_rgb(
                        &const_img, raw_w, raw_h, extra_rot, raw_w, raw_h, src_cx, src_cy, crop_cx, crop_cy, r, c,
                    );
                    assert!(
                        (p[0] - 0.25).abs() < 1e-5 && (p[1] - 0.55).abs() < 1e-5 && (p[2] - 0.85).abs() < 1e-5,
                        "constant mismatch extra_rot={extra_rot} at ({r},{c}): {p:?}"
                    );
                }
            }
        }

        // 3. Linear ramp precision under 45-degree rotation
        let mut ramp_img = vec![[0.0f32; 3]; raw_w * raw_h];
        for y in 0..raw_h {
            for x in 0..raw_w {
                let v = (x as f32 * 0.01 + y as f32 * 0.005).clamp(0.0, 1.0);
                ramp_img[y * raw_w + x] = [v, v * 0.8, v * 0.5];
            }
        }
        let inv_sqrt2 = std::f64::consts::FRAC_1_SQRT_2;
        for r in 4..(rot_h - 4) {
            for c in 4..(rot_w - 4) {
                let p = sample_fuji_rot_rgb(
                    &ramp_img, raw_w, raw_h, false, raw_w, raw_h, src_cx, src_cy, crop_cx, crop_cy, r, c,
                );
                let sx = ((c as f64 - crop_cx) + (r as f64 - crop_cy)) * inv_sqrt2 + src_cx;
                let sy = ((r as f64 - crop_cy) - (c as f64 - crop_cx)) * inv_sqrt2 + src_cy;
                let want = (sx as f32 * 0.01 + sy as f32 * 0.005).clamp(0.0, 1.0);
                assert!((p[0] - want).abs() < 1e-3, "ramp accuracy error at ({r},{c}): got={} want={want}", p[0]);
            }
        }

        // 4. High-contrast step edge anti-ringing & non-negative protection
        let mut step_img = vec![[0.0f32; 3]; raw_w * raw_h];
        for y in 0..raw_h {
            for x in 0..raw_w {
                step_img[y * raw_w + x] = if x + y >= raw_w { [1.0, 1.0, 1.0] } else { [0.0, 0.0, 0.0] };
            }
        }
        for r in 0..rot_h {
            for c in 0..rot_w {
                let p = sample_fuji_rot_rgb(
                    &step_img, raw_w, raw_h, false, raw_w, raw_h, src_cx, src_cy, crop_cx, crop_cy, r, c,
                );
                for ch in 0..3 {
                    assert!(
                        p[ch].is_finite() && p[ch] >= 0.0 && p[ch] <= 1.0,
                        "step edge ringing/negative overshoot at ({r},{c}): {p:?}"
                    );
                }
            }
        }
        // Out-of-bounds query returns [0, 0, 0] cleanly
        let oob = sample_fuji_rot_rgb(&step_img, raw_w, raw_h, false, raw_w, raw_h, src_cx, src_cy, 0.0, 0.0, 200, 200);
        assert_eq!(oob, [0.0, 0.0, 0.0]);
    }

    #[test]
    fn test_disable_auto_exposure_all_paths_and_dark_scene() {
        // 1. Unit-test manual_exposure_gain
        assert_eq!(manual_exposure_gain(None), 1.0);
        assert!((manual_exposure_gain(Some(0.0)) - 1.0).abs() < 1e-6);
        assert!((manual_exposure_gain(Some(1.0)) - 2.0).abs() < 1e-5);
        assert!((manual_exposure_gain(Some(-1.0)) - 0.5).abs() < 1e-5);
        assert_eq!(manual_exposure_gain(Some(f32::NAN)), 1.0);

        // Helper: create a synthetic dark night-scene RawImage (linear ~0.12 so auto-exposure lifts 2.6x!)
        let make_dark_raw = |w: usize, h: usize, cfa_str: &str, sensor: SensorType, fuji_rot: Option<usize>| -> RawImage {
            let mut cam = rawler::decoders::Camera::default();
            cam.color_matrix.insert(Illuminant::D65, vec![1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0]);
            cam.bps = Some(14);
            let samples = vec![1966u16; w * h];
            let pix = rawler::pixarray::PixU16::new_with(samples, w, h);
            let cfa = CFA::new(cfa_str);
            let photo = RawPhotometricInterpretation::Cfa(rawler::rawimage::CFAConfig {
                cfa,
                colors: rawler::cfa::PlaneColor::default(),
                sensor,
            });
            let mut raw = RawImage::new(
                cam,
                pix,
                1,
                [1.0, 1.0, 1.0, 1.0],
                photo,
                Some(rawler::rawimage::BlackLevel::new(&[0u16], 1, 1, 1)),
                Some(rawler::rawimage::WhiteLevel(vec![16383u32])),
                false,
            );
            raw.bps = 14;
            raw.fuji_rotation_width = fuji_rot;
            raw
        };

        // 2. Bayer path (half, full MHC quality=1, full RCD quality=0) + setter + flag
        let raw_bayer = make_dark_raw(48, 48, "RGGB", SensorType::Bayer, None);
        let mut prep_bayer = prepare_raw(raw_bayer, DngColorCalib::default(), false).expect("prep bayer");
        assert!(prep_bayer.bayer_fast);
        let mut auto_rcd = vec![0u8; 48 * 48 * 4];
        let mut noae_flag_rcd = vec![0u8; 48 * 48 * 4];
        let mut noae_flag_mhc = vec![0u8; 48 * 48 * 4];
        let mut noae_setter_rcd = vec![0u8; 48 * 48 * 4];
        let mut auto_half = vec![0u8; 24 * 24 * 4];
        let mut noae_half = vec![0u8; 24 * 24 * 4];

        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, false, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut auto_rcd).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, false, OutputGamut::Srgb, srgb_lut(), RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut noae_flag_rcd).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, false, OutputGamut::Srgb, srgb_lut(), 1 | RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut noae_flag_mhc).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, true, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut auto_half).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, true, OutputGamut::Srgb, srgb_lut(), RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut noae_half).unwrap();

        let h_ptr = &mut prep_bayer as *mut PreparedRaw as *mut c_void;
        unsafe {
            assert_eq!(aicsiy_raw_set_disable_auto_exposure(h_ptr, 1), 0);
        }
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, false, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut noae_setter_rcd).unwrap();
        assert_eq!(noae_flag_rcd, noae_setter_rcd, "setter and quality flag must produce identical output");

        let (auto_l, _) = mean_luma_and_std(&auto_rcd);
        let (noae_l, _) = mean_luma_and_std(&noae_flag_rcd);
        let (noae_mhc_l, _) = mean_luma_and_std(&noae_flag_mhc);
        let (auto_hl, _) = mean_luma_and_std(&auto_half);
        let (noae_hl, _) = mean_luma_and_std(&noae_half);
        // Expected sRGB(0.12) * 255 ≈ 97, while auto-lifted sRGB(0.12 * 2.6) * 255 ≈ 151
        assert!(auto_l > noae_l + 35.0, "Bayer RCD auto={auto_l:.1} vs noae={noae_l:.1}");
        assert!((noae_l - noae_mhc_l).abs() < 2.0, "Bayer MHC noae={noae_mhc_l:.1} vs RCD={noae_l:.1}");
        assert!(auto_hl > noae_hl + 35.0, "Bayer half auto={auto_hl:.1} vs noae={noae_hl:.1}");

        // Re-enabling via setter restores auto-exposure
        let mut restored = vec![0u8; 48 * 48 * 4];
        unsafe {
            assert_eq!(aicsiy_raw_set_disable_auto_exposure(h_ptr, 0), 0);
        }
        demosaic_prepared_with_opts::<4, _>(&mut prep_bayer, false, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut restored).unwrap();
        assert_eq!(auto_rcd, restored);

        // 3. X-Trans path (half + Markesteijn)
        let raw_xt = make_dark_raw(48, 48, "GBGGRGRGRBGBGBGGRGGRGGBGBGBRGRGRGGBG", SensorType::Xtrans, None);
        let mut prep_xt = prepare_raw(raw_xt, DngColorCalib::default(), false).expect("prep xtrans");
        assert!(prep_xt.xtrans_fast);
        let mut xt_auto = vec![0u8; 48 * 48 * 4];
        let mut xt_noae = vec![0u8; 48 * 48 * 4];
        let mut xt_h_auto = vec![0u8; 24 * 24 * 4];
        let mut xt_h_noae = vec![0u8; 24 * 24 * 4];
        demosaic_prepared_with_opts::<4, _>(&mut prep_xt, false, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut xt_auto).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_xt, false, OutputGamut::Srgb, srgb_lut(), RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut xt_noae).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_xt, true, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut xt_h_auto).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_xt, true, OutputGamut::Srgb, srgb_lut(), RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut xt_h_noae).unwrap();
        assert!(mean_luma_and_std(&xt_auto).0 > mean_luma_and_std(&xt_noae).0 + 35.0, "X-Trans full must obey disable_auto_exposure");
        assert!(mean_luma_and_std(&xt_h_auto).0 > mean_luma_and_std(&xt_h_noae).0 + 35.0, "X-Trans half must obey disable_auto_exposure");

        // 4. Fuji SuperCCD path
        let raw_fuji = make_dark_raw(64, 64, "RGGB", SensorType::Bayer, Some(32));
        let mut prep_fuji = prepare_raw(raw_fuji, DngColorCalib::default(), false).expect("prep fuji");
        assert!(prep_fuji.fuji_bayer_fast);
        let npx_f = (prep_fuji.out_w as usize) * (prep_fuji.out_h as usize);
        let mut fj_auto = vec![0u8; npx_f * 4];
        let mut fj_noae = vec![0u8; npx_f * 4];
        demosaic_prepared_with_opts::<4, _>(&mut prep_fuji, false, OutputGamut::Srgb, srgb_lut(), 0, CancelToken::none(), &mut fj_auto).unwrap();
        demosaic_prepared_with_opts::<4, _>(&mut prep_fuji, false, OutputGamut::Srgb, srgb_lut(), RAW_FLAG_DISABLE_AUTO_EXPOSURE, CancelToken::none(), &mut fj_noae).unwrap();
        assert!(mean_luma_and_std(&fj_auto).0 > mean_luma_and_std(&fj_noae).0 + 35.0, "Fuji SuperCCD must obey disable_auto_exposure");

        // 5. General Intermediate path (ThreeColor & Monochrome)
        let raw_dummy = make_dark_raw(16, 16, "RGGB", SensorType::Bayer, None);
        let inter_rgb = Intermediate::ThreeColor(rawler::pixarray::Color2D::new_with(vec![[0.12, 0.12, 0.12]; 16 * 16], 16, 16));
        let mut ir_auto = vec![0u8; 16 * 16 * 4];
        let mut ir_noae = vec![0u8; 16 * 16 * 4];
        render_linear_intermediate_into::<4, _>(&inter_rgb, &raw_dummy, &DngColorCalib::default(), OutputGamut::Srgb, srgb_lut(), false, false, 1, CancelToken::none(), &mut ir_auto).unwrap();
        render_linear_intermediate_into::<4, _>(&inter_rgb, &raw_dummy, &DngColorCalib::default(), OutputGamut::Srgb, srgb_lut(), false, true, 1, CancelToken::none(), &mut ir_noae).unwrap();
        assert!(mean_luma_and_std(&ir_auto).0 > mean_luma_and_std(&ir_noae).0 + 35.0, "Intermediate ThreeColor must obey disable_auto_exposure");

        let inter_mono = Intermediate::Monochrome(PixF32::new_with(vec![0.12; 16 * 16], 16, 16));
        let mut im_auto = vec![0u8; 16 * 16 * 4];
        let mut im_noae = vec![0u8; 16 * 16 * 4];
        render_linear_intermediate_into::<4, _>(&inter_mono, &raw_dummy, &DngColorCalib::default(), OutputGamut::Srgb, srgb_lut(), false, false, 1, CancelToken::none(), &mut im_auto).unwrap();
        render_linear_intermediate_into::<4, _>(&inter_mono, &raw_dummy, &DngColorCalib::default(), OutputGamut::Srgb, srgb_lut(), false, true, 1, CancelToken::none(), &mut im_noae).unwrap();
        assert!(mean_luma_and_std(&im_auto).0 > mean_luma_and_std(&im_noae).0 + 35.0, "Intermediate Monochrome must obey disable_auto_exposure");
    }

    #[test]
    fn test_abi_v4_backward_compatibility_and_new_controls() {
        let path = sample_path("21_canon_eos_r6.cr3");
        let s = path.to_str().unwrap();
        let cancel = AtomicU32::new(0);
        let mut meta = AicsiyRawMeta::default();
        unsafe {
            assert_eq!(aicsiy_raw_abi_version(), 4);
            assert_eq!(aicsiy_raw_set_disable_auto_exposure(ptr::null_mut(), 1), -1);
            assert_eq!(aicsiy_raw_set_chroma_denoise(ptr::null_mut(), 1), -1);

            let h = aicsiy_raw_open_file_v4(s.as_ptr(), s.len(), &cancel, &mut meta);
            assert!(!h.is_null());
            let mut hmeta = AicsiyRawMeta::default();
            assert_eq!(aicsiy_raw_query_dims(h, 1, &mut hmeta), 0);
            let npx = (hmeta.width as usize) * (hmeta.height as usize);

            // Default v4 (quality=0) matches v3 demosaic_into_gamut on half-size handle? Test via v4 flags vs setters:
            let mut def8 = vec![0u8; npx * 4];
            let mut flags_both_8 = vec![0u8; npx * 4];
            let mut setters_both_8 = vec![0u8; npx * 4];
            let mut flags_both_16 = vec![0u8; npx * 8];
            let mut setters_both_16 = vec![0u8; npx * 8];

            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 8, 0, &cancel, def8.as_mut_ptr(), def8.len()), 0);
            let both_flags = 1 | RAW_FLAG_DISABLE_AUTO_EXPOSURE | RAW_FLAG_CHROMA_DENOISE;
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 8, both_flags, &cancel, flags_both_8.as_mut_ptr(), flags_both_8.len()), 0);
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 16, both_flags, &cancel, flags_both_16.as_mut_ptr(), flags_both_16.len()), 0);

            assert_eq!(aicsiy_raw_set_disable_auto_exposure(h, 1), 0);
            assert_eq!(aicsiy_raw_set_chroma_denoise(h, 1), 0);
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 8, 1, &cancel, setters_both_8.as_mut_ptr(), setters_both_8.len()), 0);
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 16, 1, &cancel, setters_both_16.as_mut_ptr(), setters_both_16.len()), 0);

            assert_eq!(flags_both_8, setters_both_8, "8-bit flag bits and setter API must match bit-for-bit");
            assert_eq!(flags_both_16, setters_both_16, "16-bit flag bits and setter API must match bit-for-bit");
            assert_ne!(def8, flags_both_8, "flags should visibly alter output vs default");

            // Reset setters back to default and confirm exact restoration
            assert_eq!(aicsiy_raw_set_disable_auto_exposure(h, 0), 0);
            assert_eq!(aicsiy_raw_set_chroma_denoise(h, 0), 0);
            let mut restored = vec![0u8; npx * 4];
            assert_eq!(aicsiy_raw_demosaic_v4(h, 1, 0, 8, 0, &cancel, restored.as_mut_ptr(), restored.len()), 0);
            assert_eq!(def8, restored, "resetting setters must restore default output identically");
            aicsiy_raw_close(h);
        }
    }
}
