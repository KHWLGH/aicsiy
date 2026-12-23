use std::ffi::c_void;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::Path;
use std::ptr;
use std::sync::{Arc, OnceLock};

use rawler::decoders::RawDecodeParams;
use rawler::imgop::chromatic_adaption::adapt_bradford;
use rawler::imgop::develop::{Intermediate, ProcessingStep, RawDevelop};
use rawler::imgop::matrix::{multiply, normalize, pseudo_inverse, transform_1d, IDENTITY_MATRIX_3};
use rawler::imgop::raw::clip_euclidean_norm_avg;
use rawler::imgop::sensor::SensorType;
use rawler::imgop::srgb::srgb_apply_gamma;
use rawler::imgop::xyz::{Illuminant, SRGB_TO_XYZ_D65};
use rawler::imgop::{Dim2, Point, Rect};
use rawler::rawimage::RawPhotometricInterpretation;
use rawler::rawsource::RawSource;
use rawler::{RawImage, RawImageData, CFA};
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
    half_size: bool,
    bayer_fast: bool,
    fuji_bayer_fast: bool,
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
    2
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
        let source = RawSource::new(p).or_else(|_| {
            std::fs::read(p).map(|v| RawSource::new_from_shared_vec(Arc::new(v)))
        }).map_err(|_| -3)?;
        let raw = rawler::decode(&source, &RawDecodeParams::default()).map_err(|_| -4)?;
        drop(source);
        prepare_raw(raw, half_size != 0)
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
        let raw = rawler::decode(&source, &RawDecodeParams::default()).map_err(|_| -4)?;
        drop(source);
        prepare_raw(raw, half_size != 0)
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
    let res = catch_unwind(AssertUnwindSafe(|| demosaic_prepared_into(prep, out_slice)));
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
        let raw = rawler::decode(&source, &RawDecodeParams::default()).map_err(|_| -4)?;
        drop(source);
        let mut prep = prepare_raw(raw, half_size != 0)?;
        let need = (prep.out_w as usize)
            .checked_mul(prep.out_h as usize)
            .and_then(|n| n.checked_mul(4))
            .ok_or(-5)?;
        let mut buf = vec![0u8; need];
        demosaic_prepared_into(&mut prep, &mut buf)?;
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

/// Returns camera-to-linear-sRGB matrix with white balance pre-multiplied into its columns.
fn compute_cam_to_srgb_wb(raw: &RawImage) -> ([[f32; 3]; 3], [[f32; 4]; 3]) {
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
    let mut cam2rgb4 = pseudo_inverse(rgb2cam);
    if !cam2rgb4.iter().flatten().all(|x| x.is_finite()) {
        cam2rgb4 = [
            [1.0, 0.0, 0.0, 0.0],
            [0.0, 1.0, 0.0, 0.0],
            [0.0, 0.0, 1.0, 0.0],
        ];
    }

    let wb = if raw.wb_coeffs[0].is_finite()
        && raw.wb_coeffs[1].is_finite()
        && raw.wb_coeffs[2].is_finite()
        && raw.wb_coeffs[0] > 0.0
        && raw.wb_coeffs[1] > 0.0
        && raw.wb_coeffs[2] > 0.0
    {
        let w3 = if raw.wb_coeffs[3].is_finite() && raw.wb_coeffs[3] > 0.0 {
            raw.wb_coeffs[3]
        } else {
            raw.wb_coeffs[1]
        };
        [raw.wb_coeffs[0], raw.wb_coeffs[1], raw.wb_coeffs[2], w3]
    } else {
        let n = raw.neutralwb();
        if n[0].is_finite() && n[1].is_finite() && n[2].is_finite() && n[0] > 0.0 && n[1] > 0.0 && n[2] > 0.0 {
            [n[0], n[1], n[2], n[1]]
        } else {
            [1.0, 1.0, 1.0, 1.0]
        }
    };

    let m3 = [
        [cam2rgb4[0][0] * wb[0], cam2rgb4[0][1] * wb[1], cam2rgb4[0][2] * wb[2]],
        [cam2rgb4[1][0] * wb[0], cam2rgb4[1][1] * wb[1], cam2rgb4[1][2] * wb[2]],
        [cam2rgb4[2][0] * wb[0], cam2rgb4[2][1] * wb[1], cam2rgb4[2][2] * wb[2]],
    ];
    let m4 = [
        [cam2rgb4[0][0] * wb[0], cam2rgb4[0][1] * wb[1], cam2rgb4[0][2] * wb[2], cam2rgb4[0][3] * wb[3]],
        [cam2rgb4[1][0] * wb[0], cam2rgb4[1][1] * wb[1], cam2rgb4[1][2] * wb[2], cam2rgb4[1][3] * wb[3]],
        [cam2rgb4[2][0] * wb[0], cam2rgb4[2][1] * wb[1], cam2rgb4[2][2] * wb[2], cam2rgb4[2][3] * wb[3]],
    ];
    (m3, m4)
}

#[inline(always)]
fn mat_wb_to_rgba(r: f32, g: f32, b: f32, m: &[[f32; 3]; 3], lut: &[u8; LUT_SIZE]) -> [u8; 4] {
    let sr = m[0][0] * r + m[0][1] * g + m[0][2] * b;
    let sg = m[1][0] * r + m[1][1] * g + m[1][2] * b;
    let sb = m[2][0] * r + m[2][1] * g + m[2][2] * b;
    let sr = if sr > 0.0 { sr } else { 0.0 };
    let sg = if sg > 0.0 { sg } else { 0.0 };
    let sb = if sb > 0.0 { sb } else { 0.0 };
    let max_val = sr.max(sg).max(sb);
    if max_val <= 1.0 {
        const SCALE: f32 = (LUT_SIZE - 1) as f32;
        let ir = (sr * SCALE + 0.5) as usize;
        let ig = (sg * SCALE + 0.5) as usize;
        let ib = (sb * SCALE + 0.5) as usize;
        return [lut[ir], lut[ig], lut[ib], 255];
    }
    const INV_SQRT3: f32 = 0.577_350_26;
    let inv_max = 1.0 / max_val;
    let eucl = (sr * sr + sg * sg + sb * sb).sqrt() * INV_SQRT3;
    [
        linear_to_srgb_u8((sr * inv_max + eucl) * 0.5, lut),
        linear_to_srgb_u8((sg * inv_max + eucl) * 0.5, lut),
        linear_to_srgb_u8((sb * inv_max + eucl) * 0.5, lut),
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

fn prepare_raw(raw: RawImage, half_size: bool) -> Result<PreparedRaw, i32> {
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
    let roi = resolve_crop_rect(&raw);
    let orient_code = raw.orientation.to_u16();
    let orient_code = if (2..=8).contains(&orient_code) { orient_code } else { 1 };

    let mut fuji_rot_dim = (0usize, 0usize);
    let mut fuji_crop = Rect::new(Point::new(0, 0), Dim2::new(0, 0));
    let mut fuji_extra_rotate = false;

    let (un_w, un_h, orig_w, orig_h, pre_inter) = if bayer_fast {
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
        half_size,
        bayer_fast,
        fuji_bayer_fast,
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
    })
}

/// Writes an unoriented band of rows `[y_base..y_base+rows)` into `dst` with orientation fused.
/// For `orient 1..4`, callers write straight into `dst`; for `orient 5..8`, this scatters via 32x32
/// L1-hot tiles so transpose never thrashes DRAM or allocates a full-frame temporary image.
#[inline]
fn scatter_band_transposed(
    band: &[u8],
    dst: &mut [u8],
    sw: usize,
    sh: usize,
    y_base: usize,
    rows: usize,
    orient: u16,
) {
    let dw = sh;
    let dst_stride = dw * 4;
    let flip_x = orient == 6 || orient == 7; // dx = sh - 1 - (y_base + ly)
    let flip_y = orient == 7 || orient == 8; // dy = sw - 1 - sx
    let (dx_start, dx_end) = if flip_x {
        (sh - y_base - rows, sh - y_base)
    } else {
        (y_base, y_base + rows)
    };
    const TILE: usize = 32;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let band_stride = sw * 4;
    let mut ty = 0;
    while ty < sw {
        let ty_end = (ty + TILE).min(sw);
        let mut tx = dx_start;
        while tx < dx_end {
            let tx_end = (tx + TILE).min(dx_end);
            for dy in ty..ty_end {
                let sx = if flip_y { sw - 1 - dy } else { dy };
                let row_ptr = (dst_ptr + dy * dst_stride + tx * 4) as *mut u8;
                let mut ly = if flip_x {
                    (sh - 1 - y_base) - tx
                } else {
                    tx - y_base
                };
                let step = if flip_x { -1isize } else { 1isize };
                for dx_off in 0..(tx_end - tx) {
                    let si = ly * band_stride + sx * 4;
                    unsafe {
                        ptr::copy_nonoverlapping(band.as_ptr().add(si), row_ptr.add(dx_off * 4), 4);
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
fn write_oriented_row_1_to_4(
    src_row: &[u8],
    dst_ptr: usize,
    sw: usize,
    sh: usize,
    y: usize,
    orient: u16,
) {
    let row_bytes = sw * 4;
    let dy = if orient == 3 || orient == 4 { sh - 1 - y } else { y };
    let drow = unsafe { std::slice::from_raw_parts_mut((dst_ptr + dy * row_bytes) as *mut u8, row_bytes) };
    if orient == 2 || orient == 3 {
        for x in 0..sw {
            let si = (sw - 1 - x) * 4;
            let di = x * 4;
            drow[di..di + 4].copy_from_slice(&src_row[si..si + 4]);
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
    normalize_bayer_row_core(src_u16, raw_w, x0, w, sy, bl, scale, dst);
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
fn demosaic_bayer_half_row_core(
    r0: &[u16],
    r1: &[u16],
    out_w: usize,
    phase: u8,
    colors: [usize; 4],
    b00: f32,
    s00: f32,
    b01: f32,
    s01: f32,
    b10: f32,
    s10: f32,
    b11: f32,
    s11: f32,
    m_wb: &[[f32; 3]; 3],
    lut: &[u8; LUT_SIZE],
    row_dst: &mut [u8],
) {
    let n2 = out_w * 2;
    let r0 = &r0[..n2];
    let r1 = &r1[..n2];
    let row_dst = &mut row_dst[..out_w * 4];
    match phase {
        0 => {
            // RGGB
            for ox in 0..out_w {
                let sx = ox * 2;
                let r = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let g0 = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let g1 = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let b = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                let rgba = mat_wb_to_rgba(r, (g0 + g1) * 0.5, b, m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
        1 => {
            // BGGR
            for ox in 0..out_w {
                let sx = ox * 2;
                let b = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let g0 = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let g1 = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let r = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                let rgba = mat_wb_to_rgba(r, (g0 + g1) * 0.5, b, m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
        2 => {
            // GRBG
            for ox in 0..out_w {
                let sx = ox * 2;
                let g0 = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let r = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let b = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let g1 = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                let rgba = mat_wb_to_rgba(r, (g0 + g1) * 0.5, b, m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
        3 => {
            // GBRG
            for ox in 0..out_w {
                let sx = ox * 2;
                let g0 = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let b = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let r = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let g1 = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                let rgba = mat_wb_to_rgba(r, (g0 + g1) * 0.5, b, m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
        _ => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let vals = [
                    ((r0[sx] as f32 - b00) * s00).max(0.0),
                    ((r0[sx + 1] as f32 - b01) * s01).max(0.0),
                    ((r1[sx] as f32 - b10) * s10).max(0.0),
                    ((r1[sx + 1] as f32 - b11) * s11).max(0.0),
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
                let rgba = mat_wb_to_rgba(r, g, b, m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
    }
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn demosaic_bayer_half_row_avx2(
    r0: &[u16],
    r1: &[u16],
    out_w: usize,
    phase: u8,
    colors: [usize; 4],
    b00: f32,
    s00: f32,
    b01: f32,
    s01: f32,
    b10: f32,
    s10: f32,
    b11: f32,
    s11: f32,
    m_wb: &[[f32; 3]; 3],
    lut: &[u8; LUT_SIZE],
    row_dst: &mut [u8],
) {
    demosaic_bayer_half_row_core(
        r0, r1, out_w, phase, colors, b00, s00, b01, s01, b10, s10, b11, s11, m_wb, lut, row_dst,
    );
}

fn demosaic_bayer_half_into(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    m_wb: &[[f32; 3]; 3],
    orient: u16,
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
    let phase = match colors {
        [0, 1, 1, 2] => 0u8,
        [2, 1, 1, 0] => 1u8,
        [1, 0, 2, 1] => 2u8,
        [1, 2, 0, 1] => 3u8,
        _ => 4u8,
    };
    let lut = srgb_lut();
    let row_bytes = out_w * 4;
    let dst_ptr = dst.as_mut_ptr() as usize;
    #[cfg(target_arch = "x86_64")]
    let use_avx2 = has_avx2_fma();

    let render_half_row = |oy: usize, row_dst: &mut [u8]| {
        let sy0 = y0 + oy * 2;
        let sy1 = sy0 + 1;
        let r0 = &data[sy0 * raw_w + x0..sy0 * raw_w + x0 + out_w * 2];
        let r1 = &data[sy1 * raw_w + x0..sy1 * raw_w + x0 + out_w * 2];
        let br0 = (sy0 & 1) * 2;
        let br1 = (sy1 & 1) * 2;
        let i00 = br0 + cfa_x;
        let i01 = br0 + (cfa_x ^ 1);
        let i10 = br1 + cfa_x;
        let i11 = br1 + (cfa_x ^ 1);
        #[cfg(target_arch = "x86_64")]
        if use_avx2 {
            unsafe {
                demosaic_bayer_half_row_avx2(
                    r0, r1, out_w, phase, colors, bl[i00], scale[i00], bl[i01], scale[i01],
                    bl[i10], scale[i10], bl[i11], scale[i11], m_wb, lut, row_dst,
                );
            }
            return;
        }
        demosaic_bayer_half_row_core(
            r0, r1, out_w, phase, colors, bl[i00], scale[i00], bl[i01], scale[i01],
            bl[i10], scale[i10], bl[i11], scale[i11], m_wb, lut, row_dst,
        );
    };

    if orient == 1 {
        dst.par_chunks_exact_mut(row_bytes)
            .enumerate()
            .for_each(|(oy, row_dst)| render_half_row(oy, row_dst));
    } else if orient <= 4 {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let y_end = (y_start + BAND).min(out_h);
            let mut tmp = vec![0u8; row_bytes];
            for oy in y_start..y_end {
                render_half_row(oy, &mut tmp);
                write_oriented_row_1_to_4(&tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        });
    } else {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let rows = (out_h - y_start).min(BAND);
            let mut band = vec![0u8; row_bytes * rows];
            for ly in 0..rows {
                render_half_row(y_start + ly, &mut band[ly * row_bytes..(ly + 1) * row_bytes]);
            }
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * 4) };
            scatter_band_transposed(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    Ok(())
}

#[inline(always)]
fn mhc_row_interior_core(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    m_wb: &[[f32; 3]; 3],
    lut: &[u8; LUT_SIZE],
    out_row: &mut [u8],
) -> usize {
    let mut x = 2usize;
    match row_kind {
        0 => {
            while x + 1 < w - 2 {
                // Even x: R
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let b = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                let p0 = mat_wb_to_rgba(c, g, b, m_wb, lut);
                out_row[x * 4..x * 4 + 4].copy_from_slice(&p0);

                // Odd x+1: G on R row
                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let p1 = mat_wb_to_rgba(r, c, b, m_wb, lut);
                out_row[x1 * 4..x1 * 4 + 4].copy_from_slice(&p1);
                x += 2;
            }
        }
        1 => {
            while x + 1 < w - 2 {
                // Even x: G on R row
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let r = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let p0 = mat_wb_to_rgba(r, c, b, m_wb, lut);
                out_row[x * 4..x * 4 + 4].copy_from_slice(&p0);

                // Odd x+1: R
                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let b = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                let p1 = mat_wb_to_rgba(c, g, b, m_wb, lut);
                out_row[x1 * 4..x1 * 4 + 4].copy_from_slice(&p1);
                x += 2;
            }
        }
        2 => {
            while x + 1 < w - 2 {
                // Even x: B
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let r = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                let p0 = mat_wb_to_rgba(r, g, c, m_wb, lut);
                out_row[x * 4..x * 4 + 4].copy_from_slice(&p0);

                // Odd x+1: G on B row
                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let p1 = mat_wb_to_rgba(r, c, b, m_wb, lut);
                out_row[x1 * 4..x1 * 4 + 4].copy_from_slice(&p1);
                x += 2;
            }
        }
        _ => {
            while x + 1 < w - 2 {
                // Even x: G on B row
                let (c, n, s, ww, e) = (r0[x], rm1[x], rp1[x], r0[x - 1], r0[x + 1]);
                let (nn, ss, www, ee) = (rm2[x], rp2[x], r0[x - 2], r0[x + 2]);
                let (nw, ne, sw, se) = (rm1[x - 1], rm1[x + 1], rp1[x - 1], rp1[x + 1]);
                let r = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let p0 = mat_wb_to_rgba(r, c, b, m_wb, lut);
                out_row[x * 4..x * 4 + 4].copy_from_slice(&p0);

                // Odd x+1: B
                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let r = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                let p1 = mat_wb_to_rgba(r, g, c, m_wb, lut);
                out_row[x1 * 4..x1 * 4 + 4].copy_from_slice(&p1);
                x += 2;
            }
        }
    }
    x
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn mhc_row_interior_avx2(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    m_wb: &[[f32; 3]; 3],
    lut: &[u8; LUT_SIZE],
    out_row: &mut [u8],
) -> usize {
    mhc_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, m_wb, lut, out_row)
}

/// 5-row L2-cache-resident streaming Malvar-He-Cutler 5x5 demosaic with branch-free
/// row-parity specialization and fused orientation directly into `dst`.
fn demosaic_bayer_full_mhc_into(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    m_wb: &[[f32; 3]; 3],
    orient: u16,
    dst: &mut [u8],
) -> Result<(), i32> {
    let w = roi.d.w;
    let h = roi.d.h;
    if w == 0 || h == 0 || roi.p.x + w > raw_w || roi.p.y + h > raw_h {
        return Err(-12);
    }
    let scale = [
        1.0 / (wl[0] - bl[0]).max(1.0),
        1.0 / (wl[1] - bl[1]).max(1.0),
        1.0 / (wl[2] - bl[2]).max(1.0),
        1.0 / (wl[3] - bl[3]).max(1.0),
    ];
    let cfa_ox = roi.p.x & 1;
    let cfa_oy = roi.p.y & 1;
    let row0_has_r = cfa.color_at(cfa_oy, cfa_ox) == 0 || cfa.color_at(cfa_oy, cfa_ox + 1) == 0;
    let lut = srgb_lut();
    let row_bytes = w * 4;
    let dst_ptr = dst.as_mut_ptr() as usize;

    const BAND: usize = 32;
    let num_bands = (h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        let y_start = bi * BAND;
        let rows = (h - y_start).min(BAND);
        // 5-row L2-hot ring buffer: ~110 KB for 5472px wide sensor (zero full-frame 80 MB allocation!).
        let mut ring = vec![0.0f32; w * 5];
        let mut slot = [0usize, 1, 2, 3, 4];

        // Load initial rows for y_start: [y_start-2, y_start-1, y_start, y_start+1, y_start+2]
        let load_row = |ry: isize, buf: &mut [f32]| {
            let cy = ry.clamp(0, (h - 1) as isize) as usize;
            normalize_bayer_row(data, raw_w, roi.p.x, w, roi.p.y + cy, bl, &scale, buf);
        };
        for k in 0..5isize {
            let ry = y_start as isize + k - 2;
            let off = slot[k as usize] * w;
            load_row(ry, &mut ring[off..off + w]);
        }

        let mut band_tmp = if orient >= 5 {
            vec![0u8; row_bytes * rows]
        } else {
            Vec::new()
        };
        let mut row_tmp = if (2..=4).contains(&orient) {
            vec![0u8; row_bytes]
        } else {
            Vec::new()
        };

        for ly in 0..rows {
            let y = y_start + ly;
            if ly > 0 {
                slot.rotate_left(1);
                let new_off = slot[4] * w;
                load_row(y as isize + 2, &mut ring[new_off..new_off + w]);
            }

            let out_row: &mut [u8] = if orient == 1 {
                unsafe { std::slice::from_raw_parts_mut((dst_ptr + y * row_bytes) as *mut u8, row_bytes) }
            } else if orient <= 4 {
                &mut row_tmp
            } else {
                &mut band_tmp[ly * row_bytes..(ly + 1) * row_bytes]
            };

            let rm2 = &ring[slot[0] * w..slot[0] * w + w];
            let rm1 = &ring[slot[1] * w..slot[1] * w + w];
            let r0 = &ring[slot[2] * w..slot[2] * w + w];
            let rp1 = &ring[slot[3] * w..slot[3] * w + w];
            let rp2 = &ring[slot[4] * w..slot[4] * w + w];

            if y < 2 || y + 2 >= h || w <= 4 {
                let row_at = |ny: usize| -> *const f32 {
                    let dy = ny as isize - y as isize;
                    let si = (dy + 2).clamp(0, 4) as usize;
                    ring[slot[si] * w..].as_ptr()
                };
                for x in 0..w {
                    let rgb = sample_border_bilinear(row_at, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    let rgba = mat_wb_to_rgba(rgb[0], rgb[1], rgb[2], m_wb, lut);
                    let di = x * 4;
                    out_row[di..di + 4].copy_from_slice(&rgba);
                }
            } else {
                // Left 2 border pixels
                let row_at = |ny: usize| -> *const f32 {
                    let dy = ny as isize - y as isize;
                    let si = (dy + 2).clamp(0, 4) as usize;
                    ring[slot[si] * w..].as_ptr()
                };
                for x in 0..2 {
                    let rgb = sample_border_bilinear(row_at, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    let rgba = mat_wb_to_rgba(rgb[0], rgb[1], rgb[2], m_wb, lut);
                    let di = x * 4;
                    out_row[di..di + 4].copy_from_slice(&rgba);
                }

                // Branch-free 2-pixel-at-a-time interior loop specialized by exact row CFA parity.
                let is_r_row = if (y & 1) == 0 { row0_has_r } else { !row0_has_r };
                let c0 = cfa.color_at(y + cfa_oy, cfa_ox);
                let row_kind = match (is_r_row, c0) {
                    (true, 0) => 0u8,  // R G R G ...
                    (true, _) => 1u8,  // G R G R ...
                    (false, 2) => 2u8, // B G B G ...
                    (false, _) => 3u8, // G B G B ...
                };

                #[cfg(target_arch = "x86_64")]
                let x = if has_avx2_fma() {
                    unsafe { mhc_row_interior_avx2(rm2, rm1, r0, rp1, rp2, w, row_kind, m_wb, lut, out_row) }
                } else {
                    mhc_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, m_wb, lut, out_row)
                };
                #[cfg(not(target_arch = "x86_64"))]
                let x = mhc_row_interior_core(rm2, rm1, r0, rp1, rp2, w, row_kind, m_wb, lut, out_row);

                // Remaining odd interior pixel + right 2 border pixels
                for bx in x..w {
                    let rgb = sample_border_bilinear(row_at, w, h, bx, y, cfa, cfa_ox, cfa_oy);
                    let rgba = mat_wb_to_rgba(rgb[0], rgb[1], rgb[2], m_wb, lut);
                    let di = bx * 4;
                    out_row[di..di + 4].copy_from_slice(&rgba);
                }
            }

            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4(&row_tmp, dst_ptr, w, h, y, orient);
            }
        }

        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, w * h * 4) };
            scatter_band_transposed(&band_tmp, dst_mut, w, h, y_start, rows, orient);
        }
    });

    Ok(())
}

fn render_linear_intermediate_into(
    inter: &Intermediate,
    raw: &RawImage,
    half_size: bool,
    orient: u16,
    dst: &mut [u8],
) -> Result<(), i32> {
    let dim = inter.dim();
    let (out_w, out_h) = if half_size && dim.w >= 4 && dim.h >= 4 {
        (dim.w / 2, dim.h / 2)
    } else {
        (dim.w, dim.h)
    };
    let (m3, m4) = compute_cam_to_srgb_wb(raw);
    let lut = srgb_lut();
    let row_bytes = out_w * 4;
    let dst_ptr = dst.as_mut_ptr() as usize;
    let is_half = out_w != dim.w || out_h != dim.h;

    let render_row = |oy: usize, row_dst: &mut [u8]| match inter {
        Intermediate::ThreeColor(pix) => {
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    let (a, b, c, d) = (r0[x0], r0[x0 + 1], r1[x0], r1[x0 + 1]);
                    let rgba = mat_wb_to_rgba(
                        (a[0] + b[0] + c[0] + d[0]) * 0.25,
                        (a[1] + b[1] + c[1] + d[1]) * 0.25,
                        (a[2] + b[2] + c[2] + d[2]) * 0.25,
                        &m3,
                        lut,
                    );
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    let rgba = mat_wb_to_rgba(p[0], p[1], p[2], &m3, lut);
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
                }
            }
        }
        Intermediate::FourColor(pix) => {
            let conv4 = |p: [f32; 4]| -> [u8; 4] {
                let srgb = [
                    m4[0][0] * p[0] + m4[0][1] * p[1] + m4[0][2] * p[2] + m4[0][3] * p[3],
                    m4[1][0] * p[0] + m4[1][1] * p[1] + m4[1][2] * p[2] + m4[1][3] * p[3],
                    m4[2][0] * p[0] + m4[2][1] * p[1] + m4[2][2] * p[2] + m4[2][3] * p[3],
                ];
                let c = clip_euclidean_norm_avg(&srgb);
                [
                    linear_to_srgb_u8(c[0], lut),
                    linear_to_srgb_u8(c[1], lut),
                    linear_to_srgb_u8(c[2], lut),
                    255,
                ]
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
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&conv4(avg));
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&conv4(*p));
                }
            }
        }
        Intermediate::Monochrome(pix) => {
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    let v = linear_to_srgb_u8((r0[x0] + r0[x0 + 1] + r1[x0] + r1[x0 + 1]) * 0.25, lut);
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&[v, v, v, 255]);
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    let v = linear_to_srgb_u8(*p, lut);
                    row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&[v, v, v, 255]);
                }
            }
        }
    };

    if orient == 1 {
        dst.par_chunks_exact_mut(row_bytes)
            .enumerate()
            .for_each(|(oy, row_dst)| render_row(oy, row_dst));
    } else if orient <= 4 {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let y_end = (y_start + BAND).min(out_h);
            let mut tmp = vec![0u8; row_bytes];
            for oy in y_start..y_end {
                render_row(oy, &mut tmp);
                write_oriented_row_1_to_4(&tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        });
    } else {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let rows = (out_h - y_start).min(BAND);
            let mut band = vec![0u8; row_bytes * rows];
            for ly in 0..rows {
                render_row(y_start + ly, &mut band[ly * row_bytes..(ly + 1) * row_bytes]);
            }
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * 4) };
            scatter_band_transposed(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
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
) -> Vec<[f32; 3]> {
    let scale = [
        1.0 / (wl[0] - bl[0]).max(1.0),
        1.0 / (wl[1] - bl[1]).max(1.0),
        1.0 / (wl[2] - bl[2]).max(1.0),
        1.0 / (wl[3] - bl[3]).max(1.0),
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
    let dx = col as f64 - crop_cx;
    let dy = row as f64 - crop_cy;
    let inv_sqrt2 = std::f64::consts::FRAC_1_SQRT_2;
    let src_x = (dx + dy) * inv_sqrt2 + src_cx;
    let src_y = (dy - dx) * inv_sqrt2 + src_cy;

    let sx = src_x.round() as isize;
    let sy = src_y.round() as isize;
    if sx < 0 || sx >= rot_src_w as isize || sy < 0 || sy >= rot_src_h as isize {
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
    let x1 = x0 + 1;
    let y1 = y0 + 1;
    if x0 < 0 || y0 < 0 || x1 >= rot_src_w as isize || y1 >= rot_src_h as isize {
        return at(sy as usize, sx as usize);
    }
    let fx = (src_x - x0 as f64) as f32;
    let fy = (src_y - y0 as f64) as f32;
    let w00 = (1.0 - fx) * (1.0 - fy);
    let w10 = fx * (1.0 - fy);
    let w01 = (1.0 - fx) * fy;
    let w11 = fx * fy;
    let p00 = at(y0 as usize, x0 as usize);
    let p10 = at(y0 as usize, x1 as usize);
    let p01 = at(y1 as usize, x0 as usize);
    let p11 = at(y1 as usize, x1 as usize);
    [
        p00[0] * w00 + p10[0] * w10 + p01[0] * w01 + p11[0] * w11,
        p00[1] * w00 + p10[1] * w10 + p01[1] * w01 + p11[1] * w11,
        p00[2] * w00 + p10[2] * w10 + p01[2] * w01 + p11[2] * w11,
    ]
}

fn fuji_rotate_45cw_into(
    src: &[[f32; 3]],
    raw_w: usize,
    raw_h: usize,
    extra_rotate: bool,
    rot_dim: (usize, usize),
    fuji_crop: Rect,
    half_size: bool,
    m_wb: &[[f32; 3]; 3],
    orient: u16,
    dst: &mut [u8],
) -> Result<(), i32> {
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
    let lut = srgb_lut();
    let row_bytes = out_w * 4;
    let dst_ptr = dst.as_mut_ptr() as usize;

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
                let rgba = mat_wb_to_rgba(
                    (a[0] + b[0] + c[0] + d[0]) * 0.25,
                    (a[1] + b[1] + c[1] + d[1]) * 0.25,
                    (a[2] + b[2] + c[2] + d[2]) * 0.25,
                    m_wb,
                    lut,
                );
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        } else {
            let row = fuji_crop.p.y + oy;
            for ox in 0..out_w {
                let col = fuji_crop.p.x + ox;
                let p = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, row, col);
                let rgba = mat_wb_to_rgba(p[0], p[1], p[2], m_wb, lut);
                row_dst[ox * 4..ox * 4 + 4].copy_from_slice(&rgba);
            }
        }
    };

    if orient == 1 {
        dst.par_chunks_exact_mut(row_bytes)
            .enumerate()
            .for_each(|(oy, row_dst)| render_row(oy, row_dst));
    } else if orient <= 4 {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let y_end = (y_start + BAND).min(out_h);
            let mut tmp = vec![0u8; row_bytes];
            for oy in y_start..y_end {
                render_row(oy, &mut tmp);
                write_oriented_row_1_to_4(&tmp, dst_ptr, out_w, out_h, oy, orient);
            }
        });
    } else {
        const BAND: usize = 32;
        let num_bands = (out_h + BAND - 1) / BAND;
        (0..num_bands).into_par_iter().for_each(|bi| {
            let y_start = bi * BAND;
            let rows = (out_h - y_start).min(BAND);
            let mut band = vec![0u8; row_bytes * rows];
            for ly in 0..rows {
                render_row(y_start + ly, &mut band[ly * row_bytes..(ly + 1) * row_bytes]);
            }
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * 4) };
            scatter_band_transposed(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    Ok(())
}

fn demosaic_prepared_into(prep: &mut PreparedRaw, dst: &mut [u8]) -> Result<(), i32> {
    if prep.bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let bl = safe_bayer_black(&prep.raw);
            let wl = safe_bayer_white(&prep.raw);
            let (m_wb, _) = compute_cam_to_srgb_wb(&prep.raw);
            if prep.half_size && prep.roi.d.w >= 4 && prep.roi.d.h >= 4 {
                return demosaic_bayer_half_into(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &m_wb,
                    prep.orient_code,
                    dst,
                );
            }
            return demosaic_bayer_full_mhc_into(
                samples,
                prep.raw.width,
                prep.raw.height,
                prep.roi,
                &cfg.cfa,
                &bl,
                &wl,
                &m_wb,
                prep.orient_code,
                dst,
            );
        }
    }
    if prep.fuji_bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let bl = safe_bayer_black(&prep.raw);
            let wl = safe_bayer_white(&prep.raw);
            let (m_wb, _) = compute_cam_to_srgb_wb(&prep.raw);
            let linear_rgb = demosaic_bayer_to_linear_rgb(
                samples,
                prep.raw.width,
                prep.raw.height,
                &cfg.cfa,
                &bl,
                &wl,
            );
            return fuji_rotate_45cw_into(
                &linear_rgb,
                prep.raw.width,
                prep.raw.height,
                prep.fuji_extra_rotate,
                prep.fuji_rot_dim,
                prep.fuji_crop,
                prep.half_size,
                &m_wb,
                prep.orient_code,
                dst,
            );
        }
    }
    let inter = match prep.pre_inter.as_ref() {
        Some(i) => i,
        None => return Err(-22),
    };
    render_linear_intermediate_into(inter, &prep.raw, prep.half_size, prep.orient_code, dst)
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
            assert_eq!(aicsiy_raw_abi_version(), 2);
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
            if std <= 1.0 || shift >= 2.0 || mae8 >= 2.0 || mae2 >= 6.0 {
                failures.push(format!("{name}: std={std:.2} shift={shift:.2} mae8={mae8:.2} mae2={mae2:.2}"));
            }
        }
        assert!(failures.is_empty(), "failures: {}", failures.join("; "));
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
                    write_oriented_row_1_to_4(&src[y * sw * 4..(y + 1) * sw * 4], dst.as_mut_ptr() as usize, sw, sh, y, orient);
                }
            } else {
                scatter_band_transposed(&src, &mut dst, sw, sh, 0, sh, orient);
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
        let raw = rawler::decode(&source, &RawDecodeParams::default()).expect("decode RAF");
        drop(source);
        let mut prep = prepare_raw(raw.clone(), false).expect("prepare RAF");
        assert!(prep.fuji_bayer_fast, "expected fuji_bayer_fast=true for S5200 RAF");
        let (fw, fh) = (prep.out_w as usize, prep.out_h as usize);
        let mut fast_buf = vec![0u8; fw * fh * 4];
        demosaic_prepared_into(&mut prep, &mut fast_buf).expect("fast fuji demosaic");

        let inter = develop_intermediate_linear(&raw).expect("rawler develop");
        let dim = inter.dim();
        let orient_code = prep.orient_code;
        let (rw, rh) = if orient_code >= 5 { (dim.h, dim.w) } else { (dim.w, dim.h) };
        assert_eq!((fw, fh), (rw, rh), "fuji fast dims mismatch vs rawler");
        let mut ref_buf = vec![0u8; rw * rh * 4];
        render_linear_intermediate_into(&inter, &raw, false, orient_code, &mut ref_buf).expect("render ref");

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
}
