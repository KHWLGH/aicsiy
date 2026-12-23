use std::panic::{catch_unwind, AssertUnwindSafe};
use std::ptr;
use std::sync::OnceLock;

use rawler::imgop::chromatic_adaption::adapt_bradford;
use rawler::imgop::develop::{Intermediate, RawDevelop};
use rawler::imgop::matrix::{multiply, normalize, pseudo_inverse, transform_1d, IDENTITY_MATRIX_3};
use rawler::imgop::raw::clip_euclidean_norm_avg;
use rawler::imgop::sensor::SensorType;
use rawler::imgop::srgb::srgb_apply_gamma;
use rawler::imgop::xyz::{Illuminant, SRGB_TO_XYZ_D65};
use rawler::imgop::{Dim2, Point, Rect};
use rawler::rawimage::RawPhotometricInterpretation;
use rawler::rawsource::RawSource;
use rawler::decoders::RawDecodeParams;
use rawler::{Orientation, RawImage, RawImageData, CFA};
use rayon::prelude::*;

const MAX_PIXELS: u64 = 128 * 1024 * 1024;
const LUT_SIZE: usize = 4096;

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

struct DecodedRGBA {
    pixels: Vec<u8>,
    width: u32,
    height: u32,
    orig_width: u32,
    orig_height: u32,
}

#[no_mangle]
pub extern "C" fn aicsiy_raw_abi_version() -> u32 {
    1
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
    let res = catch_unwind(AssertUnwindSafe(|| decode_raw_bytes(slice, half_size != 0)));
    match res {
        Ok(Ok(img)) => {
            let boxed: Box<[u8]> = img.pixels.into_boxed_slice();
            let plen = boxed.len();
            let pptr = Box::into_raw(boxed) as *mut u8;
            *out = AicsiyRawOutput {
                pixels: pptr,
                pixels_len: plen,
                width: img.width,
                height: img.height,
                orig_width: img.orig_width,
                orig_height: img.orig_height,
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

fn srgb_lut() -> &'static [u8; LUT_SIZE] {
    static LUT: OnceLock<[u8; LUT_SIZE]> = OnceLock::new();
    LUT.get_or_init(|| {
        let mut t = [0u8; LUT_SIZE];
        let denom = (LUT_SIZE - 1) as f32;
        for (i, slot) in t.iter_mut().enumerate() {
            let v = srgb_apply_gamma(i as f32 / denom).clamp(0.0, 1.0);
            *slot = (v * 255.0 + 0.5) as u8;
        }
        t
    })
}

#[inline(always)]
fn linear_to_srgb_u8(v: f32, lut: &[u8; LUT_SIZE]) -> u8 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v >= 1.0 {
        return 255;
    }
    let idx = (v * (LUT_SIZE - 1) as f32 + 0.5) as usize;
    lut[idx.min(LUT_SIZE - 1)]
}

#[inline(always)]
fn srgb_f32_to_u8(v: f32) -> u8 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v >= 1.0 {
        return 255;
    }
    (v * 255.0 + 0.5) as u8
}

fn compute_cam_to_srgb(raw: &RawImage) -> ([[f32; 3]; 3], [f32; 3]) {
    let mut xyz2cam: [[f32; 3]; 4] = [[0.0; 3]; 4];
    let (illu, matrix) = raw
        .color_matrix_find_first([
            Illuminant::D65,
            Illuminant::A,
            Illuminant::B,
            Illuminant::C,
            Illuminant::D50,
            Illuminant::D55,
            Illuminant::D75,
            Illuminant::Daylight,
            Illuminant::Flash,
        ])
        .unwrap_or_else(|| (Illuminant::D65, IDENTITY_MATRIX_3.as_flattened().to_vec()));

    let d65_matrix = if illu == Illuminant::D65 {
        matrix
    } else if matrix.len() == 9 {
        if let Some(m3) = transform_1d::<3, 3>(&matrix) {
            adapt_bradford(&illu, &Illuminant::D65, &m3)
                .as_flattened()
                .to_vec()
        } else {
            IDENTITY_MATRIX_3.as_flattened().to_vec()
        }
    } else {
        IDENTITY_MATRIX_3.as_flattened().to_vec()
    };

    let components = (d65_matrix.len() / 3).min(4);
    if d65_matrix.len() >= 9 && d65_matrix.len() % 3 == 0 {
        for i in 0..components {
            for j in 0..3 {
                xyz2cam[i][j] = d65_matrix[i * 3 + j];
            }
        }
    } else {
        xyz2cam[0][0] = 1.0;
        xyz2cam[1][1] = 1.0;
        xyz2cam[2][2] = 1.0;
    }

    let rgb2cam = normalize(multiply(&xyz2cam, &SRGB_TO_XYZ_D65));
    let cam2rgb4 = pseudo_inverse(rgb2cam);
    let mut cam2rgb = [
        [cam2rgb4[0][0], cam2rgb4[0][1], cam2rgb4[0][2]],
        [cam2rgb4[1][0], cam2rgb4[1][1], cam2rgb4[1][2]],
        [cam2rgb4[2][0], cam2rgb4[2][1], cam2rgb4[2][2]],
    ];
    let finite = cam2rgb
        .iter()
        .flatten()
        .all(|x| x.is_finite());
    if !finite {
        cam2rgb = IDENTITY_MATRIX_3;
    }

    let wb = if raw.wb_coeffs[0].is_finite()
        && raw.wb_coeffs[1].is_finite()
        && raw.wb_coeffs[2].is_finite()
        && raw.wb_coeffs[0] > 0.0
        && raw.wb_coeffs[1] > 0.0
        && raw.wb_coeffs[2] > 0.0
    {
        [raw.wb_coeffs[0], raw.wb_coeffs[1], raw.wb_coeffs[2]]
    } else {
        let n = raw.neutralwb();
        if n[0].is_finite() && n[1].is_finite() && n[2].is_finite() && n[0] > 0.0 && n[1] > 0.0 && n[2] > 0.0 {
            [n[0], n[1], n[2]]
        } else {
            [1.0, 1.0, 1.0]
        }
    };
    (cam2rgb, wb)
}

#[inline(always)]
fn color_to_rgba(raw_rgb: [f32; 3], wb: &[f32; 3], m: &[[f32; 3]; 3], lut: &[u8; LUT_SIZE]) -> [u8; 4] {
    let r = raw_rgb[0] * wb[0];
    let g = raw_rgb[1] * wb[1];
    let b = raw_rgb[2] * wb[2];
    let srgb = [
        m[0][0] * r + m[0][1] * g + m[0][2] * b,
        m[1][0] * r + m[1][1] * g + m[1][2] * b,
        m[2][0] * r + m[2][1] * g + m[2][2] * b,
    ];
    let clipped = clip_euclidean_norm_avg(&srgb);
    [
        linear_to_srgb_u8(clipped[0], lut),
        linear_to_srgb_u8(clipped[1], lut),
        linear_to_srgb_u8(clipped[2], lut),
        255,
    ]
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

fn decode_bayer_u16_half(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 3],
    cam2rgb: &[[f32; 3]; 3],
) -> Result<(Vec<u8>, usize, usize), i32> {
    // Align start to 2x2 boundary inside roi so every binned cell matches exact CFA colors.
    let x0 = roi.p.x;
    let y0 = roi.p.y;
    let out_w = roi.d.w / 2;
    let out_h = roi.d.h / 2;
    if out_w == 0 || out_h == 0 || (out_w as u64) * (out_h as u64) > MAX_PIXELS {
        return Err(-10);
    }
    let scale = [
        1.0 / (wl[0] - bl[0]).max(1.0),
        1.0 / (wl[1] - bl[1]).max(1.0),
        1.0 / (wl[2] - bl[2]).max(1.0),
        1.0 / (wl[3] - bl[3]).max(1.0),
    ];
    let cfa_x = x0 & 1;
    let cfa_y = y0 & 1;
    let colors = [
        cfa.color_at(cfa_y, cfa_x),
        cfa.color_at(cfa_y, cfa_x + 1),
        cfa.color_at(cfa_y + 1, cfa_x),
        cfa.color_at(cfa_y + 1, cfa_x + 1),
    ];
    let lut = srgb_lut();
    let row_bytes = out_w * 4;
    let mut out = vec![0u8; row_bytes * out_h];

    out.par_chunks_exact_mut(row_bytes)
        .enumerate()
        .for_each(|(oy, dst)| {
            let sy0 = y0 + oy * 2;
            let sy1 = sy0 + 1;
            if sy1 >= raw_h {
                return;
            }
            let r0 = &data[sy0 * raw_w..sy0 * raw_w + raw_w];
            let r1 = &data[sy1 * raw_w..sy1 * raw_w + raw_w];
            let b0 = (sy0 & 1) * 2;
            let b1 = (sy1 & 1) * 2;
            for ox in 0..out_w {
                let sx0 = x0 + ox * 2;
                let sx1 = sx0 + 1;
                if sx1 >= raw_w {
                    break;
                }
                let idx0 = b0 + (sx0 & 1);
                let idx1 = b0 + (sx1 & 1);
                let idx2 = b1 + (sx0 & 1);
                let idx3 = b1 + (sx1 & 1);
                let vals = [
                    ((r0[sx0] as f32 - bl[idx0]) * scale[idx0]).max(0.0),
                    ((r0[sx1] as f32 - bl[idx1]) * scale[idx1]).max(0.0),
                    ((r1[sx0] as f32 - bl[idx2]) * scale[idx2]).max(0.0),
                    ((r1[sx1] as f32 - bl[idx3]) * scale[idx3]).max(0.0),
                ];
                let mut r = 0.0f32;
                let mut g = 0.0f32;
                let mut g_cnt = 0.0f32;
                let mut b = 0.0f32;
                for i in 0..4 {
                    match colors[i] {
                        0 => r += vals[i],
                        1 => {
                            g += vals[i];
                            g_cnt += 1.0;
                        }
                        2 => b += vals[i],
                        _ => {}
                    }
                }
                if g_cnt > 0.0 {
                    g /= g_cnt;
                }
                let rgba = color_to_rgba([r, g, b], wb, cam2rgb, lut);
                let di = ox * 4;
                dst[di..di + 4].copy_from_slice(&rgba);
            }
        });

    Ok((out, out_w, out_h))
}

#[inline(always)]
fn sample_border_bilinear(
    plane: &[f32],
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
        let v = plane[y * w + x];
        sum[cc] = v;
        cnt[cc] = 1.0;
    }
    let y0 = y.saturating_sub(1);
    let y1 = (y + 1).min(h - 1);
    let x0 = x.saturating_sub(1);
    let x1 = (x + 1).min(w - 1);
    for ny in y0..=y1 {
        for nx in x0..=x1 {
            if nx == x && ny == y {
                continue;
            }
            let c = cfa.color_at(ny + cfa_oy, nx + cfa_ox);
            if c < 3 && (c != cc) {
                sum[c] += plane[ny * w + nx];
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

fn decode_bayer_u16_full_mhc(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 3],
    cam2rgb: &[[f32; 3]; 3],
) -> Result<(Vec<u8>, usize, usize), i32> {
    let w = roi.d.w;
    let h = roi.d.h;
    if w == 0 || h == 0 || (w as u64) * (h as u64) > MAX_PIXELS {
        return Err(-11);
    }
    if roi.p.x + w > raw_w || roi.p.y + h > raw_h {
        return Err(-12);
    }
    let scale = [
        1.0 / (wl[0] - bl[0]).max(1.0),
        1.0 / (wl[1] - bl[1]).max(1.0),
        1.0 / (wl[2] - bl[2]).max(1.0),
        1.0 / (wl[3] - bl[3]).max(1.0),
    ];

    // Normalize active ROI into contiguous linear f32 Bayer plane using full-frame black/white parity.
    let mut plane = vec![0.0f32; w * h];
    plane
        .par_chunks_exact_mut(w)
        .enumerate()
        .for_each(|(y, dst)| {
            let sy = roi.p.y + y;
            let src_row = &data[sy * raw_w + roi.p.x..sy * raw_w + roi.p.x + w];
            let b_row = (sy & 1) * 2;
            let px0 = roi.p.x & 1;
            for x in 0..w {
                let idx = b_row + ((x + px0) & 1);
                dst[x] = ((src_row[x] as f32 - bl[idx]) * scale[idx]).max(0.0);
            }
        });

    let cfa_ox = roi.p.x & 1;
    let cfa_oy = roi.p.y & 1;
    // Determine row colors (true = row has R, false = row has B) for G interpolation parity.
    let row0_has_r = cfa.color_at(cfa_oy, cfa_ox) == 0 || cfa.color_at(cfa_oy, cfa_ox + 1) == 0;
    let lut = srgb_lut();
    let row_bytes = w * 4;
    let mut out = vec![0u8; row_bytes * h];

    out.par_chunks_exact_mut(row_bytes)
        .enumerate()
        .for_each(|(y, dst)| {
            if y < 2 || y + 2 >= h || w <= 4 {
                for x in 0..w {
                    let rgb = sample_border_bilinear(&plane, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    let rgba = color_to_rgba(rgb, wb, cam2rgb, lut);
                    let di = x * 4;
                    dst[di..di + 4].copy_from_slice(&rgba);
                }
                return;
            }

            // Left 2 border pixels
            for x in 0..2 {
                let rgb = sample_border_bilinear(&plane, w, h, x, y, cfa, cfa_ox, cfa_oy);
                let rgba = color_to_rgba(rgb, wb, cam2rgb, lut);
                let di = x * 4;
                dst[di..di + 4].copy_from_slice(&rgba);
            }

            let rm2 = &plane[(y - 2) * w..(y - 2) * w + w];
            let rm1 = &plane[(y - 1) * w..(y - 1) * w + w];
            let r0 = &plane[y * w..y * w + w];
            let rp1 = &plane[(y + 1) * w..(y + 1) * w + w];
            let rp2 = &plane[(y + 2) * w..(y + 2) * w + w];
            let is_r_row = if (y & 1) == 0 { row0_has_r } else { !row0_has_r };
            let c0 = cfa.color_at(y + cfa_oy, cfa_ox);
            let c1 = cfa.color_at(y + cfa_oy, cfa_ox + 1);

            for x in 2..(w - 2) {
                let color = if (x & 1) == 0 { c0 } else { c1 };
                let c = r0[x];
                let n = rm1[x];
                let s = rp1[x];
                let ww = r0[x - 1];
                let e = r0[x + 1];
                let nn = rm2[x];
                let ss = rp2[x];
                let www = r0[x - 2];
                let ee = r0[x + 2];
                let nw = rm1[x - 1];
                let ne = rm1[x + 1];
                let sw = rp1[x - 1];
                let se = rp1[x + 1];

                // Malvar-He-Cutler (2004) 5x5 high-quality linear interpolation (scale = 1/8)
                let rgb = match color {
                    0 => {
                        // R location
                        let g = (4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125;
                        let b = (6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125;
                        [c, g.max(0.0), b.max(0.0)]
                    }
                    2 => {
                        // B location
                        let g = (4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125;
                        let r = (6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125;
                        [r.max(0.0), g.max(0.0), c]
                    }
                    _ => {
                        // G location
                        let h_interp = (5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125;
                        let v_interp = (5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125;
                        if is_r_row {
                            [h_interp.max(0.0), c, v_interp.max(0.0)]
                        } else {
                            [v_interp.max(0.0), c, h_interp.max(0.0)]
                        }
                    }
                };
                let rgba = color_to_rgba(rgb, wb, cam2rgb, lut);
                let di = x * 4;
                dst[di..di + 4].copy_from_slice(&rgba);
            }

            // Right 2 border pixels
            for x in (w - 2)..w {
                let rgb = sample_border_bilinear(&plane, w, h, x, y, cfa, cfa_ox, cfa_oy);
                let rgba = color_to_rgba(rgb, wb, cam2rgb, lut);
                let di = x * 4;
                dst[di..di + 4].copy_from_slice(&rgba);
            }
        });

    Ok((out, w, h))
}

fn decode_with_rawler_develop(raw: &RawImage, half_size: bool) -> Result<(Vec<u8>, usize, usize, usize, usize), i32> {
    let dev = RawDevelop::default();
    let inter = dev.develop_intermediate(raw).map_err(|_| -20)?;
    let dim = inter.dim();
    if dim.w == 0 || dim.h == 0 || (dim.w as u64) * (dim.h as u64) > MAX_PIXELS {
        return Err(-21);
    }
    let orig_w = dim.w;
    let orig_h = dim.h;

    if half_size && dim.w >= 4 && dim.h >= 4 {
        let out_w = dim.w / 2;
        let out_h = dim.h / 2;
        let row_bytes = out_w * 4;
        let mut out = vec![0u8; row_bytes * out_h];
        match inter {
            Intermediate::ThreeColor(pix) => {
                out.par_chunks_exact_mut(row_bytes)
                    .enumerate()
                    .for_each(|(oy, dst)| {
                        let y0 = oy * 2;
                        let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                        let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                        for ox in 0..out_w {
                            let x0 = ox * 2;
                            let a = r0[x0];
                            let b = r0[x0 + 1];
                            let c = r1[x0];
                            let d = r1[x0 + 1];
                            let di = ox * 4;
                            dst[di + 0] = srgb_f32_to_u8((a[0] + b[0] + c[0] + d[0]) * 0.25);
                            dst[di + 1] = srgb_f32_to_u8((a[1] + b[1] + c[1] + d[1]) * 0.25);
                            dst[di + 2] = srgb_f32_to_u8((a[2] + b[2] + c[2] + d[2]) * 0.25);
                            dst[di + 3] = 255;
                        }
                    });
            }
            Intermediate::FourColor(pix) => {
                out.par_chunks_exact_mut(row_bytes)
                    .enumerate()
                    .for_each(|(oy, dst)| {
                        let y0 = oy * 2;
                        let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                        let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                        for ox in 0..out_w {
                            let x0 = ox * 2;
                            let a = r0[x0];
                            let b = r0[x0 + 1];
                            let c = r1[x0];
                            let d = r1[x0 + 1];
                            let di = ox * 4;
                            dst[di + 0] = srgb_f32_to_u8((a[0] + b[0] + c[0] + d[0]) * 0.25);
                            dst[di + 1] = srgb_f32_to_u8((a[1] + b[1] + c[1] + d[1]) * 0.25);
                            dst[di + 2] = srgb_f32_to_u8((a[2] + b[2] + c[2] + d[2]) * 0.25);
                            dst[di + 3] = 255;
                        }
                    });
            }
            Intermediate::Monochrome(pix) => {
                out.par_chunks_exact_mut(row_bytes)
                    .enumerate()
                    .for_each(|(oy, dst)| {
                        let y0 = oy * 2;
                        let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                        let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                        for ox in 0..out_w {
                            let x0 = ox * 2;
                            let v = srgb_f32_to_u8((r0[x0] + r0[x0 + 1] + r1[x0] + r1[x0 + 1]) * 0.25);
                            let di = ox * 4;
                            dst[di + 0] = v;
                            dst[di + 1] = v;
                            dst[di + 2] = v;
                            dst[di + 3] = 255;
                        }
                    });
            }
        }
        return Ok((out, out_w, out_h, orig_w, orig_h));
    }

    let row_bytes = dim.w * 4;
    let mut out = vec![0u8; row_bytes * dim.h];
    match inter {
        Intermediate::ThreeColor(pix) => {
            out.par_chunks_exact_mut(row_bytes)
                .enumerate()
                .for_each(|(y, dst)| {
                    let row = &pix.data[y * dim.w..(y + 1) * dim.w];
                    for (x, p) in row.iter().enumerate() {
                        let di = x * 4;
                        dst[di + 0] = srgb_f32_to_u8(p[0]);
                        dst[di + 1] = srgb_f32_to_u8(p[1]);
                        dst[di + 2] = srgb_f32_to_u8(p[2]);
                        dst[di + 3] = 255;
                    }
                });
        }
        Intermediate::FourColor(pix) => {
            out.par_chunks_exact_mut(row_bytes)
                .enumerate()
                .for_each(|(y, dst)| {
                    let row = &pix.data[y * dim.w..(y + 1) * dim.w];
                    for (x, p) in row.iter().enumerate() {
                        let di = x * 4;
                        dst[di + 0] = srgb_f32_to_u8(p[0]);
                        dst[di + 1] = srgb_f32_to_u8(p[1]);
                        dst[di + 2] = srgb_f32_to_u8(p[2]);
                        dst[di + 3] = 255;
                    }
                });
        }
        Intermediate::Monochrome(pix) => {
            out.par_chunks_exact_mut(row_bytes)
                .enumerate()
                .for_each(|(y, dst)| {
                    let row = &pix.data[y * dim.w..(y + 1) * dim.w];
                    for (x, p) in row.iter().enumerate() {
                        let v = srgb_f32_to_u8(*p);
                        let di = x * 4;
                        dst[di + 0] = v;
                        dst[di + 1] = v;
                        dst[di + 2] = v;
                        dst[di + 3] = 255;
                    }
                });
        }
    }
    Ok((out, dim.w, dim.h, orig_w, orig_h))
}

fn orient_rgba(src: Vec<u8>, sw: usize, sh: usize, orient: Orientation) -> (Vec<u8>, usize, usize) {
    let code = orient.to_u16();
    if code <= 1 || code > 8 {
        return (src, sw, sh);
    }
    let swapped = code >= 5;
    let (dw, dh) = if swapped { (sh, sw) } else { (sw, sh) };
    let mut dst = vec![0u8; dw * dh * 4];
    let dst_stride = dw * 4;

    dst.par_chunks_exact_mut(dst_stride)
        .enumerate()
        .for_each(|(dy, drow)| {
            for dx in 0..dw {
                let (sx, sy) = match code {
                    2 => (sw - 1 - dx, dy),
                    3 => (sw - 1 - dx, sh - 1 - dy),
                    4 => (dx, sh - 1 - dy),
                    5 => (dy, dx),
                    6 => (dy, sh - 1 - dx),
                    7 => (sw - 1 - dy, sh - 1 - dx),
                    8 => (sw - 1 - dy, dx),
                    _ => (dx, dy),
                };
                let si = (sy * sw + sx) * 4;
                let di = dx * 4;
                drow[di..di + 4].copy_from_slice(&src[si..si + 4]);
            }
        });
    (dst, dw, dh)
}

fn decode_raw_bytes(data: &[u8], half_size: bool) -> Result<DecodedRGBA, i32> {
    if data.len() < 16 {
        return Err(-3);
    }
    let source = RawSource::new_from_slice(data);
    let raw = rawler::decode(&source, &RawDecodeParams::default()).map_err(|_| -4)?;
    if raw.width == 0 || raw.height == 0 || (raw.width as u64) * (raw.height as u64) > MAX_PIXELS {
        return Err(-5);
    }

    let (mut pixels, mut out_w, mut out_h, mut orig_w, mut orig_h) = match (&raw.photometric, &raw.data) {
        (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples))
            if raw.cpp == 1
                && raw.fuji_rotation_width.is_none()
                && cfg.cfa.is_rgb()
                && cfg.sensor == SensorType::Bayer
                && samples.len() >= raw.width * raw.height =>
        {
            let roi = resolve_crop_rect(&raw);
            let bl = raw.blacklevel.as_bayer_array();
            let wl = raw.whitelevel.as_bayer_array();
            let (cam2rgb, wb) = compute_cam_to_srgb(&raw);
            let (p, w, h) = if half_size && roi.d.w >= 4 && roi.d.h >= 4 {
                decode_bayer_u16_half(samples, raw.width, raw.height, roi, &cfg.cfa, &bl, &wl, &wb, &cam2rgb)?
            } else {
                decode_bayer_u16_full_mhc(samples, raw.width, raw.height, roi, &cfg.cfa, &bl, &wl, &wb, &cam2rgb)?
            };
            (p, w, h, roi.d.w, roi.d.h)
        }
        _ => decode_with_rawler_develop(&raw, half_size)?,
    };

    let orient = raw.orientation;
    let code = orient.to_u16();
    if code >= 2 && code <= 8 {
        let (opix, ow, oh) = orient_rgba(pixels, out_w, out_h, orient);
        pixels = opix;
        out_w = ow;
        out_h = oh;
        if code >= 5 {
            std::mem::swap(&mut orig_w, &mut orig_h);
        }
    }

    Ok(DecodedRGBA {
        pixels,
        width: out_w as u32,
        height: out_h as u32,
        orig_width: orig_w as u32,
        orig_height: orig_h as u32,
    })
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

    fn mean_luma_and_std(rgba: &[u8]) -> (f64, f64) {
        let n = (rgba.len() / 4) as f64;
        if n == 0.0 {
            return (0.0, 0.0);
        }
        let step = ((rgba.len() / 4) / 4096).max(1);
        let mut sum = 0.0;
        let mut sum2 = 0.0;
        let mut cnt = 0.0f64;
        for px in rgba.chunks_exact(4).step_by(step) {
            let l = 0.2126 * px[0] as f64 + 0.7152 * px[1] as f64 + 0.0722 * px[2] as f64;
            sum += l;
            sum2 += l * l;
            cnt += 1.0;
        }
        let mean = sum / cnt;
        let var = (sum2 / cnt - mean * mean).max(0.0);
        (mean, var.sqrt())
    }

    fn compare_half_vs_full(half: &DecodedRGBA, full: &DecodedRGBA) -> f64 {
        let mut sum = 0.0;
        let mut cnt = 0.0f64;
        let w = half.width.min(full.width / 2) as usize;
        let h = half.height.min(full.height / 2) as usize;
        let step_y = (h / 64).max(1);
        let step_x = (w / 64).max(1);
        for y in (0..h).step_by(step_y) {
            for x in (0..w).step_by(step_x) {
                let hi = (y * half.width as usize + x) * 4;
                let fx = x * 2;
                let fy = y * 2;
                let mut fr = 0.0;
                let mut fg = 0.0;
                let mut fb = 0.0;
                for dy in 0..2 {
                    for dx in 0..2 {
                        let fi = ((fy + dy) * full.width as usize + (fx + dx)) * 4;
                        fr += full.pixels[fi + 0] as f64;
                        fg += full.pixels[fi + 1] as f64;
                        fb += full.pixels[fi + 2] as f64;
                    }
                }
                fr *= 0.25;
                fg *= 0.25;
                fb *= 0.25;
                sum += ((half.pixels[hi + 0] as f64 - fr).abs()
                    + (half.pixels[hi + 1] as f64 - fg).abs()
                    + (half.pixels[hi + 2] as f64 - fb).abs())
                    / 3.0;
                cnt += 1.0;
            }
        }
        sum / cnt.max(1.0)
    }

    #[test]
    fn test_malformed_and_empty_inputs() {
        unsafe {
            assert_eq!(aicsiy_raw_abi_version(), 1);
            let mut out = AicsiyRawOutput::default();
            assert_ne!(aicsiy_raw_decode(ptr::null(), 0, 1, &mut out), 0);
            let garbage = b"not a raw image at all!";
            assert_ne!(aicsiy_raw_decode(garbage.as_ptr(), garbage.len(), 0, &mut out), 0);
            assert!(out.pixels.is_null());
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
            let data = std::fs::read(&path).unwrap_or_else(|e| panic!("read {}: {}", path.display(), e));
            let source = RawSource::new_from_slice(&data);
            let info = rawler::decode(&source, &RawDecodeParams::default()).unwrap();
            let bayer_fast = matches!((&info.photometric, &info.data), (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(_)) if info.cpp == 1 && info.fuji_rotation_width.is_none() && cfg.cfa.is_rgb() && cfg.sensor == SensorType::Bayer);
            let orient = info.orientation.to_u16();
            let wb = info.wb_coeffs;

            let t0 = Instant::now();
            let half = decode_raw_bytes(&data, true).unwrap_or_else(|c| panic!("half {} failed: {}", name, c));
            let half_ms = t0.elapsed().as_secs_f64() * 1000.0;

            let t1 = Instant::now();
            let full = decode_raw_bytes(&data, false).unwrap_or_else(|c| panic!("full {} failed: {}", name, c));
            let full_ms = t1.elapsed().as_secs_f64() * 1000.0;

            assert!(half.width > 0 && half.height > 0, "{} empty half dims", name);
            assert!(full.width > 0 && full.height > 0, "{} empty full dims", name);
            assert!(full.orig_width == full.width && full.orig_height == full.height, "{} full orig mismatch", name);
            assert!(half.orig_width == full.orig_width && half.orig_height == full.orig_height, "{} half/full orig mismatch", name);
            let (mean, std) = mean_luma_and_std(&full.pixels);
            let (h_mean, _) = mean_luma_and_std(&half.pixels);
            let diff = compare_half_vs_full(&half, &full);
            let chan_mean = |px: &[u8]| -> [f64; 3] {
                let step = ((px.len() / 4) / 8192).max(1);
                let mut s = [0.0f64; 3];
                let mut c = 0.0f64;
                for p in px.chunks_exact(4).step_by(step) {
                    s[0] += p[0] as f64;
                    s[1] += p[1] as f64;
                    s[2] += p[2] as f64;
                    c += 1.0;
                }
                [s[0] / c, s[1] / c, s[2] / c]
            };
            let fm = chan_mean(&full.pixels);
            let hm = chan_mean(&half.pixels);
            let mean_rgb_shift = ((fm[0] - hm[0]).abs() + (fm[1] - hm[1]).abs() + (fm[2] - hm[2]).abs()) / 3.0;
            // Check 8x8 downsampled MAE (eliminates sub-pixel/high-freq MHC sharpening noise while catching any real color shift)
            let mut blk_diff = 0.0f64;
            let mut blk_cnt = 0.0f64;
            let bw = (half.width as usize).min(full.width as usize / 2) / 4;
            let bh = (half.height as usize).min(full.height as usize / 2) / 4;
            let sy = (bh / 16).max(1);
            let sx = (bw / 16).max(1);
            for by in (0..bh).step_by(sy) {
                for bx in (0..bw).step_by(sx) {
                    let mut hs = [0.0f64; 3];
                    let mut fs = [0.0f64; 3];
                    for dy in 0..4 {
                        for dx in 0..4 {
                            let hi = ((by * 4 + dy) * half.width as usize + (bx * 4 + dx)) * 4;
                            hs[0] += half.pixels[hi] as f64;
                            hs[1] += half.pixels[hi + 1] as f64;
                            hs[2] += half.pixels[hi + 2] as f64;
                        }
                    }
                    for dy in 0..8 {
                        for dx in 0..8 {
                            let fi = ((by * 8 + dy) * full.width as usize + (bx * 8 + dx)) * 4;
                            fs[0] += full.pixels[fi] as f64;
                            fs[1] += full.pixels[fi + 1] as f64;
                            fs[2] += full.pixels[fi + 2] as f64;
                        }
                    }
                    blk_diff += ((hs[0] / 16.0 - fs[0] / 64.0).abs()
                        + (hs[1] / 16.0 - fs[1] / 64.0).abs()
                        + (hs[2] / 16.0 - fs[2] / 64.0).abs())
                        / 3.0;
                    blk_cnt += 1.0;
                }
            }
            blk_diff /= blk_cnt.max(1.0);
            println!(
                "{name}: path={} orient={orient} wb={wb:?} half={}x{} ({half_ms:.1}ms) full={}x{} ({full_ms:.1}ms) luma={mean:.1}±{std:.1} h_luma={h_mean:.1} mae2x2={diff:.2} mae8x8={blk_diff:.2} meanRGBShift={mean_rgb_shift:.2} (F={:.1},{:.1},{:.1} H={:.1},{:.1},{:.1})",
                if bayer_fast { "bayer" } else { "rawler" },
                half.width, half.height, full.width, full.height,
                fm[0], fm[1], fm[2], hm[0], hm[1], hm[2]
            );
            if std <= 1.0 {
                failures.push(format!("{} flat/degenerate image (luma={}, std={})", name, mean, std));
            }
            if mean_rgb_shift >= 2.0 || blk_diff >= 2.0 || diff >= 6.0 {
                failures.push(format!(
                    "{} half vs full parity exceeded (shift={:.2}, mae8x8={:.2}, mae2x2={:.2})",
                    name, mean_rgb_shift, blk_diff, diff
                ));
            }
        }
        assert!(failures.is_empty(), "failures: {}", failures.join("; "));
    }
}
