use std::ffi::c_void;
use std::panic::{catch_unwind, AssertUnwindSafe};
use std::path::Path;
use std::ptr;
use std::sync::{Arc, OnceLock};

use rawler::decoders::{FormatHint, RawDecodeParams, WellKnownIFD};
use rawler::formats::tiff::IFD;
use rawler::imgop::chromatic_adaption::{adapt_bradford, BRADFORD_ADAPTION, BRADFORD_ADAPTION_INVERSE};
use rawler::imgop::develop::{Intermediate, ProcessingStep, RawDevelop};
use rawler::imgop::matrix::{multiply, normalize, pseudo_inverse, transform_1d, IDENTITY_MATRIX_3};
use rawler::imgop::sensor::SensorType;
use rawler::imgop::srgb::srgb_apply_gamma;
use rawler::imgop::xyz::{Illuminant, SRGB_TO_XYZ_D65};
use rawler::imgop::{Dim2, Point, Rect};
use rawler::rawimage::RawPhotometricInterpretation;
use rawler::rawsource::RawSource;
use rawler::tags::DngTag;
use rawler::{RawImage, RawImageData, CFA};
use rayon::prelude::*;

const MAX_PIXELS: u64 = 128 * 1024 * 1024;
const SHOULDER_KNEE: f32 = 0.72;
const EXPOSURE_TARGET_P99: f32 = 0.90;
const EXPOSURE_MAX_GAIN: f32 = 2.60;
const FINE_MAX: f32 = 1.0 / 64.0;
const D65_XYZ: [f32; 3] = [0.95047, 1.0, 1.08883];
const D50_XYZ: [f32; 3] = [0.96422, 1.0, 0.82521];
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

#[derive(Clone, Copy, Debug)]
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
    3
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
    fn encode_mono(self, v: f32, dst: &mut [u8]);
}

impl PixelEnc for &TransferLut {
    #[inline(always)]
    fn encode_rgb(self, sr: f32, sg: f32, sb: f32, dst: &mut [u8]) {
        let px = tonemap_linear_rgb_to_rgba(sr, sg, sb, self);
        dst[..4].copy_from_slice(&px);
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
/// and legacy 4-channel pre-WB matrix (`cam_raw -> Linear target gamut`).
fn compute_cam_color_pipeline(
    raw: &RawImage,
    calib: &DngColorCalib,
    gamut: OutputGamut,
) -> ([f32; 4], [[f32; 3]; 3], [[f32; 4]; 3]) {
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
    if let (Some(i1), Some(cm1)) = (calib.illu1, calib.cm1) {
        if let Some(cct) = illuminant_cct(i1) {
            entries.push((cct, cm1, calib.cc1.unwrap_or(IDENTITY_MATRIX_3), calib.fm1));
        }
    }
    if let (Some(i2), Some(cm2)) = (calib.illu2, calib.cm2) {
        if let Some(cct) = illuminant_cct(i2) {
            entries.push((cct, cm2, calib.cc2.unwrap_or(IDENTITY_MATRIX_3), calib.fm2));
        }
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
    (wb, m_post, m4)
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
        calib,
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
fn demosaic_bayer_half_row_core<const BPP: usize, E: PixelEnc>(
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
    m_post: &[[f32; 3]; 3],
    enc: E,
    row_dst: &mut [u8],
) {
    let n2 = out_w * 2;
    let r0 = &r0[..n2];
    let r1 = &r1[..n2];
    let row_dst = &mut row_dst[..out_w * BPP];
    match phase {
        0 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let r = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let g0 = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let g1 = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let b = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                mat_wb_to_enc(r, (g0 + g1) * 0.5, b, m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
            }
        }
        1 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let b = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let g0 = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let g1 = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let r = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                mat_wb_to_enc(r, (g0 + g1) * 0.5, b, m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
            }
        }
        2 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let g0 = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let r = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let b = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let g1 = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                mat_wb_to_enc(r, (g0 + g1) * 0.5, b, m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
            }
        }
        3 => {
            for ox in 0..out_w {
                let sx = ox * 2;
                let g0 = ((r0[sx] as f32 - b00) * s00).max(0.0);
                let b = ((r0[sx + 1] as f32 - b01) * s01).max(0.0);
                let r = ((r1[sx] as f32 - b10) * s10).max(0.0);
                let g1 = ((r1[sx + 1] as f32 - b11) * s11).max(0.0);
                mat_wb_to_enc(r, (g0 + g1) * 0.5, b, m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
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
                mat_wb_to_enc(r, g, b, m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
            }
        }
    }
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn demosaic_bayer_half_row_avx2<const BPP: usize, E: PixelEnc>(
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
    m_post: &[[f32; 3]; 3],
    enc: E,
    row_dst: &mut [u8],
) {
    demosaic_bayer_half_row_core::<BPP, E>(
        r0, r1, out_w, phase, colors, b00, s00, b01, s01, b10, s10, b11, s11, m_post, enc, row_dst,
    );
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
    m_post: &[[f32; 3]; 3],
    enc: E,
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
    let phase = match colors {
        [0, 1, 1, 2] => 0u8,
        [2, 1, 1, 0] => 1u8,
        [1, 0, 2, 1] => 2u8,
        [1, 2, 0, 1] => 3u8,
        _ => 4u8,
    };
    let row_bytes = out_w * BPP;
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
                demosaic_bayer_half_row_avx2::<BPP, E>(
                    r0, r1, out_w, phase, colors, bl[i00], scale[i00], bl[i01], scale[i01],
                    bl[i10], scale[i10], bl[i11], scale[i11], m_post, enc, row_dst,
                );
            }
            return;
        }
        demosaic_bayer_half_row_core::<BPP, E>(
            r0, r1, out_w, phase, colors, bl[i00], scale[i00], bl[i01], scale[i01],
            bl[i10], scale[i10], bl[i11], scale[i11], m_post, enc, row_dst,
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
                write_oriented_row_1_to_4::<BPP>(&tmp, dst_ptr, out_w, out_h, oy, orient);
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
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    Ok(())
}

#[inline(always)]
fn mhc_row_interior_core<const BPP: usize, E: PixelEnc>(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    m_post: &[[f32; 3]; 3],
    enc: E,
    out_row: &mut [u8],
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
                mat_wb_to_enc(c, g, b, m_post, enc, &mut out_row[x * BPP..x * BPP + BPP]);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                mat_wb_to_enc(r, c, b, m_post, enc, &mut out_row[x1 * BPP..x1 * BPP + BPP]);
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
                mat_wb_to_enc(r, c, b, m_post, enc, &mut out_row[x * BPP..x * BPP + BPP]);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let b = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                mat_wb_to_enc(c, g, b, m_post, enc, &mut out_row[x1 * BPP..x1 * BPP + BPP]);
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
                mat_wb_to_enc(r, g, c, m_post, enc, &mut out_row[x * BPP..x * BPP + BPP]);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let r = ((5.0 * c + 4.0 * (n + s) - (nn + ss) + 0.5 * (www + ee) - (nw + ne + sw + se)) * 0.125).max(0.0);
                let b = ((5.0 * c + 4.0 * (ww + e) - (www + ee) + 0.5 * (nn + ss) - (nw + ne + sw + se)) * 0.125).max(0.0);
                mat_wb_to_enc(r, c, b, m_post, enc, &mut out_row[x1 * BPP..x1 * BPP + BPP]);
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
                mat_wb_to_enc(r, c, b, m_post, enc, &mut out_row[x * BPP..x * BPP + BPP]);

                let x1 = x + 1;
                let (c, n, s, ww, e) = (r0[x1], rm1[x1], rp1[x1], r0[x1 - 1], r0[x1 + 1]);
                let (nn, ss, www, ee) = (rm2[x1], rp2[x1], r0[x1 - 2], r0[x1 + 2]);
                let (nw, ne, sw, se) = (rm1[x1 - 1], rm1[x1 + 1], rp1[x1 - 1], rp1[x1 + 1]);
                let g = ((4.0 * c + 2.0 * (n + s + ww + e) - (nn + ss + www + ee)) * 0.125).max(0.0);
                let r = ((6.0 * c + 2.0 * (nw + ne + sw + se) - 1.5 * (nn + ss + www + ee)) * 0.125).max(0.0);
                mat_wb_to_enc(r, g, c, m_post, enc, &mut out_row[x1 * BPP..x1 * BPP + BPP]);
                x += 2;
            }
        }
    }
    x
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2", enable = "fma")]
unsafe fn mhc_row_interior_avx2<const BPP: usize, E: PixelEnc>(
    rm2: &[f32],
    rm1: &[f32],
    r0: &[f32],
    rp1: &[f32],
    rp2: &[f32],
    w: usize,
    row_kind: u8,
    m_post: &[[f32; 3]; 3],
    enc: E,
    out_row: &mut [u8],
) -> usize {
    mhc_row_interior_core::<BPP, E>(rm2, rm1, r0, rp1, rp2, w, row_kind, m_post, enc, out_row)
}

/// 5-row L2-cache-resident streaming Malvar-He-Cutler 5x5 demosaic with pre-demosaic WB,
/// branch-free row-parity specialization, and fused orientation directly into `dst`.
fn demosaic_bayer_full_mhc_into<const BPP: usize, E: PixelEnc>(
    data: &[u16],
    raw_w: usize,
    raw_h: usize,
    roi: Rect,
    cfa: &CFA,
    bl: &[f32; 4],
    wl: &[f32; 4],
    wb: &[f32; 4],
    m_post: &[[f32; 3]; 3],
    enc: E,
    orient: u16,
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
    let cfa_ox = roi.p.x & 1;
    let cfa_oy = roi.p.y & 1;
    let row0_has_r = cfa.color_at(cfa_oy, cfa_ox) == 0 || cfa.color_at(cfa_oy, cfa_ox + 1) == 0;
    let row_bytes = w * BPP;
    let dst_ptr = dst.as_mut_ptr() as usize;

    const BAND: usize = 32;
    let num_bands = (h + BAND - 1) / BAND;

    (0..num_bands).into_par_iter().for_each(|bi| {
        let y_start = bi * BAND;
        let rows = (h - y_start).min(BAND);
        let mut ring = vec![0.0f32; w * 5];
        let mut slot = [0usize, 1, 2, 3, 4];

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
                    let di = x * BPP;
                    mat_wb_to_enc(rgb[0], rgb[1], rgb[2], m_post, enc, &mut out_row[di..di + BPP]);
                }
            } else {
                let row_at = |ny: usize| -> *const f32 {
                    let dy = ny as isize - y as isize;
                    let si = (dy + 2).clamp(0, 4) as usize;
                    ring[slot[si] * w..].as_ptr()
                };
                for x in 0..2 {
                    let rgb = sample_border_bilinear(row_at, w, h, x, y, cfa, cfa_ox, cfa_oy);
                    let di = x * BPP;
                    mat_wb_to_enc(rgb[0], rgb[1], rgb[2], m_post, enc, &mut out_row[di..di + BPP]);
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
                    unsafe { mhc_row_interior_avx2::<BPP, E>(rm2, rm1, r0, rp1, rp2, w, row_kind, m_post, enc, out_row) }
                } else {
                    mhc_row_interior_core::<BPP, E>(rm2, rm1, r0, rp1, rp2, w, row_kind, m_post, enc, out_row)
                };
                #[cfg(not(target_arch = "x86_64"))]
                let x = mhc_row_interior_core::<BPP, E>(rm2, rm1, r0, rp1, rp2, w, row_kind, m_post, enc, out_row);

                for bx in x..w {
                    let rgb = sample_border_bilinear(row_at, w, h, bx, y, cfa, cfa_ox, cfa_oy);
                    let di = bx * BPP;
                    mat_wb_to_enc(rgb[0], rgb[1], rgb[2], m_post, enc, &mut out_row[di..di + BPP]);
                }
            }

            if (2..=4).contains(&orient) {
                write_oriented_row_1_to_4::<BPP>(&row_tmp, dst_ptr, w, h, y, orient);
            }
        }

        if orient >= 5 {
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, w * h * BPP) };
            scatter_band_transposed::<BPP>(&band_tmp, dst_mut, w, h, y_start, rows, orient);
        }
    });

    Ok(())
}

fn render_linear_intermediate_into<const BPP: usize, E: PixelEnc>(
    inter: &Intermediate,
    raw: &RawImage,
    calib: &DngColorCalib,
    gamut: OutputGamut,
    enc: E,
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
    let (wb, m_post, m4) = compute_cam_color_pipeline(raw, calib, gamut);
    let m3 = [
        [m_post[0][0] * wb[0], m_post[0][1] * wb[1], m_post[0][2] * wb[2]],
        [m_post[1][0] * wb[0], m_post[1][1] * wb[1], m_post[1][2] * wb[2]],
        [m_post[2][0] * wb[0], m_post[2][1] * wb[1], m_post[2][2] * wb[2]],
    ];
    let gain = estimate_intermediate_exposure_gain(inter, &m3, &m4, calib.baseline_exposure);
    let m3 = scale_mat3(&m3, gain);
    let m4 = scale_mat4(&m4, gain);
    let row_bytes = out_w * BPP;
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
                    mat_wb_to_enc(
                        (a[0] + b[0] + c[0] + d[0]) * 0.25,
                        (a[1] + b[1] + c[1] + d[1]) * 0.25,
                        (a[2] + b[2] + c[2] + d[2]) * 0.25,
                        &m3,
                        enc,
                        &mut row_dst[ox * BPP..ox * BPP + BPP],
                    );
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    mat_wb_to_enc(p[0], p[1], p[2], &m3, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
                }
            }
        }
        Intermediate::FourColor(pix) => {
            let conv4 = |p: [f32; 4], out: &mut [u8]| {
                let sr = m4[0][0] * p[0] + m4[0][1] * p[1] + m4[0][2] * p[2] + m4[0][3] * p[3];
                let sg = m4[1][0] * p[0] + m4[1][1] * p[1] + m4[1][2] * p[2] + m4[1][3] * p[3];
                let sb = m4[2][0] * p[0] + m4[2][1] * p[1] + m4[2][2] * p[2] + m4[2][3] * p[3];
                enc.encode_rgb(sr, sg, sb, out);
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
            if is_half {
                let y0 = oy * 2;
                let r0 = &pix.data[y0 * dim.w..(y0 + 1) * dim.w];
                let r1 = &pix.data[(y0 + 1) * dim.w..(y0 + 2) * dim.w];
                for ox in 0..out_w {
                    let x0 = ox * 2;
                    enc.encode_mono(
                        (r0[x0] + r0[x0 + 1] + r1[x0] + r1[x0 + 1]) * 0.25 * gain,
                        &mut row_dst[ox * BPP..ox * BPP + BPP],
                    );
                }
            } else {
                let row = &pix.data[oy * dim.w..(oy + 1) * dim.w];
                for (ox, p) in row.iter().enumerate() {
                    enc.encode_mono(*p * gain, &mut row_dst[ox * BPP..ox * BPP + BPP]);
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
                write_oriented_row_1_to_4::<BPP>(&tmp, dst_ptr, out_w, out_h, oy, orient);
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
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band, dst_mut, out_w, out_h, y_start, rows, orient);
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

fn fuji_rotate_45cw_into<const BPP: usize, E: PixelEnc>(
    src: &[[f32; 3]],
    raw_w: usize,
    raw_h: usize,
    extra_rotate: bool,
    rot_dim: (usize, usize),
    fuji_crop: Rect,
    half_size: bool,
    m_post: &[[f32; 3]; 3],
    enc: E,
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
    let row_bytes = out_w * BPP;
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
                mat_wb_to_enc(
                    (a[0] + b[0] + c[0] + d[0]) * 0.25,
                    (a[1] + b[1] + c[1] + d[1]) * 0.25,
                    (a[2] + b[2] + c[2] + d[2]) * 0.25,
                    m_post,
                    enc,
                    &mut row_dst[ox * BPP..ox * BPP + BPP],
                );
            }
        } else {
            let row = fuji_crop.p.y + oy;
            for ox in 0..out_w {
                let col = fuji_crop.p.x + ox;
                let p = sample_fuji_rot_rgb(src, raw_w, raw_h, extra_rotate, rot_src_w, rot_src_h, src_cx, src_cy, crop_cx, crop_cy, row, col);
                mat_wb_to_enc(p[0], p[1], p[2], m_post, enc, &mut row_dst[ox * BPP..ox * BPP + BPP]);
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
                write_oriented_row_1_to_4::<BPP>(&tmp, dst_ptr, out_w, out_h, oy, orient);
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
            let dst_mut = unsafe { std::slice::from_raw_parts_mut(dst_ptr as *mut u8, out_w * out_h * BPP) };
            scatter_band_transposed::<BPP>(&band, dst_mut, out_w, out_h, y_start, rows, orient);
        });
    }
    Ok(())
}

fn demosaic_prepared_into<const BPP: usize, E: PixelEnc>(
    prep: &mut PreparedRaw,
    gamut: OutputGamut,
    enc: E,
    dst: &mut [u8],
) -> Result<(), i32> {
    if prep.bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let (bl, wl) = resolve_bayer_levels(&prep.raw, samples, prep.roi);
            let (wb, m_post, _) = compute_cam_color_pipeline(&prep.raw, &prep.calib, gamut);
            let gain = estimate_bayer_exposure_gain(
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
            );
            let m_post = scale_mat3(&m_post, gain);
            if prep.half_size && prep.roi.d.w >= 4 && prep.roi.d.h >= 4 {
                return demosaic_bayer_half_into::<BPP, E>(
                    samples,
                    prep.raw.width,
                    prep.raw.height,
                    prep.roi,
                    &cfg.cfa,
                    &bl,
                    &wl,
                    &wb,
                    &m_post,
                    enc,
                    prep.orient_code,
                    dst,
                );
            }
            return demosaic_bayer_full_mhc_into::<BPP, E>(
                samples,
                prep.raw.width,
                prep.raw.height,
                prep.roi,
                &cfg.cfa,
                &bl,
                &wl,
                &wb,
                &m_post,
                enc,
                prep.orient_code,
                dst,
            );
        }
    }
    if prep.fuji_bayer_fast {
        if let (RawPhotometricInterpretation::Cfa(cfg), RawImageData::Integer(samples)) =
            (&prep.raw.photometric, &prep.raw.data)
        {
            let full_roi = Rect::new(Point::new(0, 0), Dim2::new(prep.raw.width, prep.raw.height));
            let (bl, wl) = resolve_bayer_levels(&prep.raw, samples, full_roi);
            let (wb, m_post, _) = compute_cam_color_pipeline(&prep.raw, &prep.calib, gamut);
            let linear_rgb = demosaic_bayer_to_linear_rgb(
                samples,
                prep.raw.width,
                prep.raw.height,
                &cfg.cfa,
                &bl,
                &wl,
                &wb,
            );
            let gain = estimate_fuji_exposure_gain(
                &linear_rgb,
                prep.raw.width,
                prep.raw.height,
                prep.fuji_extra_rotate,
                prep.fuji_rot_dim,
                prep.fuji_crop,
                &m_post,
                prep.calib.baseline_exposure,
            );
            let m_post = scale_mat3(&m_post, gain);
            return fuji_rotate_45cw_into::<BPP, E>(
                &linear_rgb,
                prep.raw.width,
                prep.raw.height,
                prep.fuji_extra_rotate,
                prep.fuji_rot_dim,
                prep.fuji_crop,
                prep.half_size,
                &m_post,
                enc,
                prep.orient_code,
                dst,
            );
        }
    }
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
        prep.half_size,
        prep.orient_code,
        dst,
    )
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
            assert_eq!(aicsiy_raw_abi_version(), 3);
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
        let mut prep = prepare_raw(raw.clone(), calib, false).expect("prepare RAF");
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
        render_linear_intermediate_into::<4, _>(&inter, &raw, &calib, OutputGamut::Srgb, srgb_lut(), false, orient_code, &mut ref_buf).expect("render ref");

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
}
