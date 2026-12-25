use std::io::{BufReader, Cursor, Read, Seek, SeekFrom};
use std::sync::{Arc, OnceLock};

use ddsfile::{AlphaMode, D3DFormat, DxgiFormat, FourCC, Header as DdsHeader, Header10 as DdsHeader10};
use flate2::read::ZlibDecoder;
use image::imageops::FilterType;
use image::{DynamicImage, ImageFormat, RgbaImage};
use jxl_oxide::color::{ColourEncoding, ColourSpace, TransferFunction};
use jxl_oxide::{AllocTracker, EnumColourEncoding, JxlImage, PixelFormat, RenderingIntent};
use resvg::{tiny_skia, usvg};
use zip::ZipArchive;

use crate::bc::{
    decode_bc1_block, decode_bc2_block, decode_bc3_block, decode_bc4_block, decode_bc4_snorm_block,
    decode_bc5_block, decode_bc5_snorm_block, decode_bc6h_sf16_block, decode_bc6h_uf16_block,
    decode_bc7_block, decode_bc_blocks, f16_to_f32,
};
use crate::raw::{
    apply_orientation, decode_jpeg_with_orientation, decode_raw_preview, detect_raw_kind,
    parse_tiff_orientation_from_slice,
};

const MAX_DIM: u32 = 32768;
const MAX_PIXELS: u64 = 64_000_000;
const MAX_DIRECT_RASTER_PIXELS: u64 = 16_000_000;
const MAX_PSD_FULLRES_PIXELS: u64 = 4_000_000;
const MAX_PSD_EMBEDDED_PREVIEW_BYTES: usize = 16 * 1024 * 1024;
const MAX_PSD_ZLIB_COMPRESSED_BYTES: u64 = 64 * 1024 * 1024;
const MAX_EXR_PREVIEW_BYTES: usize = 16 * 1024 * 1024;
const MAX_EXR_FALLBACK_BYTES: u64 = 64 * 1024 * 1024;
const MAX_ZIP_ENTRY_BYTES: u64 = 32 * 1024 * 1024;
const MAX_DDS_MIP_BYTES: usize = 48 * 1024 * 1024;
const MAX_SVG_BYTES: u64 = 16 * 1024 * 1024;
const MAX_JXL_BYTES: u64 = 32 * 1024 * 1024;
const MAX_JXL_ALLOC_BYTES: usize = 128 * 1024 * 1024;
const MAX_BUFFERED_RASTER_BYTES: u64 = 32 * 1024 * 1024;
const MAX_ISOBMFF_META_BYTES: usize = 4 * 1024 * 1024;
const MAX_ISOBMFF_THUMB_BYTES: usize = 16 * 1024 * 1024;
const SNIFF_BYTES: usize = 4096;

/// Decoded thumbnail in premultiplied BGRA8 format ready for Windows `CreateDIBSection`.
pub struct DecodedThumbnail {
    pub width: u32,
    pub height: u32,
    pub bgra: Vec<u8>,
    /// True when every pixel in `bgra` has alpha == 255 (return `WTSAT_RGB`).
    pub opaque: bool,
}

/// Decodes a supported image format from a seekable reader into an aspect-preserving,
/// premultiplied BGRA8 thumbnail with longest side <= `max_side`.
///
/// Streaming formats (PSD, EXR preview/downsample, DDS mip seek, KRA ZIP, Camera RAW)
/// operate directly via `Read + Seek` and support files > 64 MiB while keeping peak RAM bounded.
pub fn decode_thumbnail_reader_premul_bgra<R: Read + Seek>(
    mut reader: R,
    max_side: u32,
) -> Option<DecodedThumbnail> {
    if max_side == 0 {
        return None;
    }
    let file_len = reader.seek(SeekFrom::End(0)).ok()?;
    if file_len < 4 {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;

    let sniff_len = (file_len as usize).min(SNIFF_BYTES);
    let mut head = vec![0u8; sniff_len];
    reader.read_exact(&mut head).ok()?;
    reader.seek(SeekFrom::Start(0)).ok()?;

    // SVG: vector rendering directly at target `max_side` (upscaling allowed).
    if looks_like_svg(&head) {
        if file_len > MAX_SVG_BYTES {
            return None;
        }
        let data = read_bounded(&mut reader, file_len, MAX_SVG_BYTES)?;
        let (w, h, mut rgba) = decode_svg_premul_rgba(&data, max_side)?;
        let opaque = is_opaque_rgba(&rgba);
        rgba_to_bgra_inplace(&mut rgba);
        return Some(DecodedThumbnail {
            width: w,
            height: h,
            bgra: rgba,
            opaque,
        });
    }

    let (mut img, already_premul) = if head.starts_with(b"8BPS") {
        (decode_psd_reader(&mut reader, file_len, max_side)?, false)
    } else if head.starts_with(&[0x76, 0x2f, 0x31, 0x01]) {
        (decode_exr_reader(&mut reader, file_len, max_side)?, false)
    } else if head.starts_with(b"DDS ") {
        decode_dds_reader(&mut reader, file_len, max_side)?
    } else if head.starts_with(b"PK\x03\x04") {
        (decode_kra_reader(&mut reader)?, false)
    } else if head.starts_with(b"qoif") {
        (decode_qoi_reader(&mut reader, file_len)?, false)
    } else if is_webp(&head) {
        (decode_webp_reader(&mut reader, file_len, &head)?, false)
    } else if is_jxl(&head) {
        decode_jxl_reader(&mut reader, file_len, max_side)?
    } else if let Some(raw_kind) = detect_raw_kind(&head) {
        (decode_raw_preview(&mut reader, file_len, raw_kind)?, false)
    } else if is_heif_avif(&head) {
        (decode_heif_avif_thmb_reader(&mut reader, file_len)?, false)
    } else {
        (decode_tga_reader(&mut reader, file_len)?, false)
    };

    let (w, h) = (img.width(), img.height());
    if !dims_safe(w, h) {
        return None;
    }

    // Premultiply straight RGBA *before* resizing to avoid dark/white alpha edge halos.
    let src_opaque = is_opaque_rgba(img.as_raw());
    if !src_opaque && !already_premul {
        premul_rgba_inplace(img.as_mut());
    }

    let (tw, th) = fit_dims(w, h, max_side);
    let out = if tw == w && th == h {
        img
    } else {
        image::imageops::resize(&img, tw, th, FilterType::Triangle)
    };

    let (ow, oh) = (out.width(), out.height());
    let mut buf = out.into_raw();
    let opaque = if src_opaque {
        true
    } else {
        is_opaque_rgba(&buf)
    };

    if opaque {
        rgba_to_bgra_inplace(&mut buf);
    } else {
        premul_rgba_to_bgra_clamped_inplace(&mut buf);
    }

    Some(DecodedThumbnail {
        width: ow,
        height: oh,
        bgra: buf,
        opaque,
    })
}

/// Decodes a supported image format from raw bytes with opaque/alpha metadata.
pub fn decode_thumbnail_premul_bgra_with_alpha(
    data: &[u8],
    max_side: u32,
) -> Option<DecodedThumbnail> {
    if data.len() < 4 || max_side == 0 {
        return None;
    }
    decode_thumbnail_reader_premul_bgra(Cursor::new(data), max_side)
}

/// Decodes a supported image format from raw bytes into an aspect-preserving,
/// premultiplied BGRA8 thumbnail with longest side <= `max_side`.
pub fn decode_thumbnail_premul_bgra(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    let t = decode_thumbnail_premul_bgra_with_alpha(data, max_side)?;
    Some((t.width, t.height, t.bgra))
}

/// Decodes into straight RGBA8 with longest side <= `max_side`.
pub fn decode_thumbnail_rgba(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    let mut t = decode_thumbnail_premul_bgra_with_alpha(data, max_side)?;
    rgba_to_bgra_inplace(&mut t.bgra); // BGRA -> RGBA
    if !t.opaque {
        unpremul_rgba_inplace(&mut t.bgra);
    }
    Some((t.width, t.height, t.bgra))
}

fn read_bounded<R: Read>(r: &mut R, hint_len: u64, max_bytes: u64) -> Option<Vec<u8>> {
    if hint_len > max_bytes {
        return None;
    }
    let cap = (hint_len as usize).min(4 * 1024 * 1024);
    let mut buf = Vec::with_capacity(cap);
    r.take(max_bytes + 1).read_to_end(&mut buf).ok()?;
    if (buf.len() as u64) > max_bytes {
        return None;
    }
    Some(buf)
}

fn fit_dims(w: u32, h: u32, max_side: u32) -> (u32, u32) {
    let m = w.max(h);
    if m <= max_side || max_side == 0 {
        return (w, h);
    }
    let scale = max_side as f64 / m as f64;
    let tw = ((w as f64 * scale).round() as u32).clamp(1, max_side);
    let th = ((h as f64 * scale).round() as u32).clamp(1, max_side);
    (tw, th)
}

fn dims_safe(w: u32, h: u32) -> bool {
    w > 0 && h > 0 && w <= MAX_DIM && h <= MAX_DIM && (w as u64) * (h as u64) <= MAX_PIXELS
}

#[inline]
fn is_opaque_rgba(buf: &[u8]) -> bool {
    buf.chunks_exact(4).all(|px| px[3] == 255)
}

fn premul_rgba_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        let a = px[3] as u32;
        if a == 0 {
            px[0] = 0;
            px[1] = 0;
            px[2] = 0;
        } else if a < 255 {
            px[0] = ((px[0] as u32 * a + 127) / 255) as u8;
            px[1] = ((px[1] as u32 * a + 127) / 255) as u8;
            px[2] = ((px[2] as u32 * a + 127) / 255) as u8;
        }
    }
}

fn rgba_to_bgra_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        px.swap(0, 2);
    }
}

/// Converts premultiplied RGBA to premultiplied BGRA while enforcing `c <= a`
/// after resampling filter rounding (required by Windows AlphaBlend / Explorer).
fn premul_rgba_to_bgra_clamped_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        let a = px[3];
        let r = px[0].min(a);
        let g = px[1].min(a);
        let b = px[2].min(a);
        px[0] = b;
        px[1] = g;
        px[2] = r;
    }
}

fn unpremul_rgba_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        let a = px[3] as u32;
        if a > 0 && a < 255 {
            px[0] = ((px[0] as u32 * 255 + a / 2) / a).min(255) as u8;
            px[1] = ((px[1] as u32 * 255 + a / 2) / a).min(255) as u8;
            px[2] = ((px[2] as u32 * 255 + a / 2) / a).min(255) as u8;
        }
    }
}

const SRGB_LUT_LEN: usize = 4096;

fn srgb_lut() -> &'static [u8; SRGB_LUT_LEN] {
    static LUT: OnceLock<[u8; SRGB_LUT_LEN]> = OnceLock::new();
    LUT.get_or_init(|| {
        let mut t = [0u8; SRGB_LUT_LEN];
        let denom = (SRGB_LUT_LEN - 1) as f32;
        for (i, slot) in t.iter_mut().enumerate() {
            let v = i as f32 / denom;
            let s = if v <= 0.0031308 {
                v * 12.92
            } else {
                1.055 * v.powf(1.0 / 2.4) - 0.055
            };
            *slot = (s.clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
        }
        t
    })
}

#[inline(always)]
pub(crate) fn srgb_u8_from_linear(v: f32) -> u8 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v >= 1.0 {
        return 255;
    }
    let idx = (v * (SRGB_LUT_LEN - 1) as f32 + 0.5) as usize;
    srgb_lut()[idx.min(SRGB_LUT_LEN - 1)]
}

/// Luminance-preserving ACES-like filmic tone-mapper from linear HDR RGB to sRGB8.
///
/// Preserves chromaticity/hue (with soft highlight desaturation when a channel exceeds 1.0)
/// and uses fixed scene-referred exposure so dark night scenes stay dark and bright studios
/// stay bright instead of collapsing to mid-gray.
#[inline]
pub(crate) fn tonemap_hdr_rgb_to_srgb(r: f32, g: f32, b: f32) -> [u8; 3] {
    let r = if r.is_finite() && r > 0.0 { r } else { 0.0 };
    let g = if g.is_finite() && g > 0.0 { g } else { 0.0 };
    let b = if b.is_finite() && b > 0.0 { b } else { 0.0 };
    let lum = 0.2126 * r + 0.7152 * g + 0.0722 * b;
    if lum <= 1e-6 {
        return [0, 0, 0];
    }
    // Canonical Narkowicz ACES filmic exposure (0.6) ensures tm_lum/lum <= 1.0 across
    // SDR luminances so saturated primaries like linear (1, 0, 0) stay hue-accurate
    // without falsely triggering highlight desaturation.
    let x = lum * 0.6;
    let tm_lum = ((x * (2.51 * x + 0.03)) / (x * (2.43 * x + 0.59) + 0.14)).clamp(0.0, 1.0);
    let scale = tm_lum / lum;
    let mut tr = r * scale;
    let mut tg = g * scale;
    let mut tb = b * scale;

    // Soft highlight desaturation preserving hue and target luminance when max channel > 1.0.
    let max_c = tr.max(tg).max(tb);
    if max_c > 1.0 {
        let t = (1.0 - tm_lum) / (max_c - tm_lum).max(1e-6);
        tr = tm_lum + (tr - tm_lum) * t;
        tg = tm_lum + (tg - tm_lum) * t;
        tb = tm_lum + (tb - tm_lum) * t;
    }
    [
        srgb_u8_from_linear(tr),
        srgb_u8_from_linear(tg),
        srgb_u8_from_linear(tb),
    ]
}

pub(crate) fn decode_with_image(data: &[u8], fmt: ImageFormat) -> Option<RgbaImage> {
    let reader = image::ImageReader::with_format(Cursor::new(data), fmt);
    let dyn_img: DynamicImage = reader.decode().ok()?;
    if !dims_safe(dyn_img.width(), dyn_img.height()) {
        return None;
    }
    Some(dyn_img.to_rgba8())
}

// ---------------------------------------------------------------------------
// 1. PSD (streaming 8BIM 1036/1033 JPEG fast path + Raw/PackBits/ZIP composite)
// ---------------------------------------------------------------------------
fn read_be_u16<R: Read>(r: &mut R) -> Option<u16> {
    let mut b = [0u8; 2];
    r.read_exact(&mut b).ok()?;
    Some(u16::from_be_bytes(b))
}

fn read_be_u32<R: Read>(r: &mut R) -> Option<u32> {
    let mut b = [0u8; 4];
    r.read_exact(&mut b).ok()?;
    Some(u32::from_be_bytes(b))
}

fn read_be_u64<R: Read>(r: &mut R) -> Option<u64> {
    let mut b = [0u8; 8];
    r.read_exact(&mut b).ok()?;
    Some(u64::from_be_bytes(b))
}

fn decode_psd_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    max_side: u32,
) -> Option<RgbaImage> {
    if file_len < 34 {
        return None;
    }
    let mut hdr = [0u8; 26];
    reader.read_exact(&mut hdr).ok()?;
    if &hdr[0..4] != b"8BPS" {
        return None;
    }
    let version = u16::from_be_bytes([hdr[4], hdr[5]]);
    if version != 1 && version != 2 {
        return None;
    }
    let channels = u16::from_be_bytes([hdr[12], hdr[13]]) as usize;
    let height = u32::from_be_bytes([hdr[14], hdr[15], hdr[16], hdr[17]]);
    let width = u32::from_be_bytes([hdr[18], hdr[19], hdr[20], hdr[21]]);
    let depth = u16::from_be_bytes([hdr[22], hdr[23]]);
    let color_mode = u16::from_be_bytes([hdr[24], hdr[25]]);

    // Skip Color Mode Data section
    let color_mode_len = read_be_u32(reader)? as u64;
    let res_len_pos = 26u64.checked_add(4)?.checked_add(color_mode_len)?;
    if res_len_pos.checked_add(4)? > file_len {
        return None;
    }
    reader.seek(SeekFrom::Start(res_len_pos)).ok()?;

    // Stream-parse Image Resources looking for 8BIM 1036 (RGB JPEG) or 1033 (legacy BGR JPEG)
    let res_len = read_be_u32(reader)? as u64;
    let res_start = res_len_pos + 4;
    let res_end = res_start.checked_add(res_len)?;
    if res_end > file_len {
        return None;
    }

    let mut rp = res_start;
    let mut block_count = 0usize;
    while rp + 12 <= res_end && block_count < 4096 {
        block_count += 1;
        reader.seek(SeekFrom::Start(rp)).ok()?;
        let mut sig_id_nl = [0u8; 7];
        reader.read_exact(&mut sig_id_nl).ok()?;
        if &sig_id_nl[0..4] != b"8BIM" {
            break;
        }
        let id = u16::from_be_bytes([sig_id_nl[4], sig_id_nl[5]]);
        let name_len = sig_id_nl[6] as u64;
        let name_total = (1 + name_len + 1) & !1; // Pascal string padded to even length
        let sz_off = rp.checked_add(6)?.checked_add(name_total)?;
        if sz_off + 4 > res_end {
            break;
        }
        reader.seek(SeekFrom::Start(sz_off)).ok()?;
        let sz = read_be_u32(reader)? as u64;
        let d_off = sz_off + 4;
        let d_end = d_off.checked_add(sz)?;
        if d_end > res_end {
            break;
        }

        if (id == 1036 || id == 1033) && sz > 28 && sz <= MAX_PSD_EMBEDDED_PREVIEW_BYTES as u64 {
            let mut th_hdr = [0u8; 28];
            reader.read_exact(&mut th_hdr).ok()?;
            let fmt_code = u32::from_be_bytes([th_hdr[0], th_hdr[1], th_hdr[2], th_hdr[3]]);
            if fmt_code == 1 {
                let jpg_len = (sz - 28) as usize;
                let mut jpg = vec![0u8; jpg_len];
                if reader.read_exact(&mut jpg).is_ok() && jpg.starts_with(&[0xFF, 0xD8]) {
                    if let Some(mut img) = decode_with_image(&jpg, ImageFormat::Jpeg) {
                        if id == 1033 {
                            for px in img.as_mut().chunks_exact_mut(4) {
                                px.swap(0, 2);
                            }
                        }
                        return Some(img);
                    }
                }
            }
        }
        rp = d_end.checked_add(sz & 1)?;
    }

    // Fallback: flattened composite Image Data section (only within safe dimension bounds)
    if !dims_safe(width, height) || (depth != 8 && depth != 16) || channels == 0 || channels > 16 {
        return None;
    }
    let need_ch = match color_mode {
        1 => 1usize, // Grayscale
        3 => 3usize, // RGB
        4 => 4usize, // CMYK
        _ => return None,
    };

    reader.seek(SeekFrom::Start(res_end)).ok()?;
    let (lm_len, lm_start) = if version == 2 {
        (read_be_u64(reader)?, res_end.checked_add(8)?)
    } else {
        (read_be_u32(reader)? as u64, res_end.checked_add(4)?)
    };
    let img_data_pos = lm_start.checked_add(lm_len)?;
    if img_data_pos.checked_add(2)? > file_len {
        return None;
    }

    // Inspect Layer Info layerCount (< 0 means composite has real transparency matted on white)
    let mut composite_has_alpha = false;
    if version == 2 && lm_len >= 10 {
        let li_len = read_be_u64(reader).unwrap_or(0);
        if li_len >= 2 {
            let lc = read_be_u16(reader).unwrap_or(0) as i16;
            composite_has_alpha = lc < 0;
        }
    } else if version == 1 && lm_len >= 6 {
        let li_len = read_be_u32(reader).unwrap_or(0);
        if li_len >= 2 {
            let lc = read_be_u16(reader).unwrap_or(0) as i16;
            composite_has_alpha = lc < 0;
        }
    }

    let read_ch = if composite_has_alpha {
        channels.min(need_ch + 1)
    } else {
        channels.min(need_ch)
    };

    reader.seek(SeekFrom::Start(img_data_pos)).ok()?;
    let compression = read_be_u16(reader)?;
    let data_pos = img_data_pos + 2;

    let bps = (depth / 8) as usize;
    let w = width as usize;
    let h = height as usize;
    let row_bytes = w.checked_mul(bps)?;

    // For large PSDs (> 4 MP), box-downsample row-by-row on-the-fly into a compact intermediate
    // plane buffer so peak RAM stays well below 64 MiB.
    let (tw, th) = fit_dims(width, height, max_side);
    let (out_w, out_h) = if (width as u64) * (height as u64) <= MAX_PSD_FULLRES_PIXELS {
        (w, h)
    } else {
        (((tw as usize) * 2).min(w).max(1), ((th as usize) * 2).min(h).max(1))
    };

    let planes = decode_psd_composite_planes(
        reader,
        file_len,
        data_pos,
        version,
        compression,
        channels,
        read_ch,
        w,
        h,
        bps,
        row_bytes,
        out_w,
        out_h,
    )?;

    let unmatte_white = |c_u8: u8, a_u8: u8| -> u8 {
        if a_u8 == 0 {
            return 0;
        }
        if a_u8 == 255 {
            return c_u8;
        }
        let a = a_u8 as f32 / 255.0;
        let c = c_u8 as f32 / 255.0;
        (((c - (1.0 - a)) / a).clamp(0.0, 1.0) * 255.0 + 0.5) as u8
    };

    let mut rgba = vec![255u8; out_w * out_h * 4];
    for i in 0..out_w * out_h {
        let di = i * 4;
        match color_mode {
            1 => {
                let a = if composite_has_alpha && read_ch >= 2 { planes[1][i] } else { 255 };
                let v = if composite_has_alpha && read_ch >= 2 {
                    unmatte_white(planes[0][i], a)
                } else {
                    planes[0][i]
                };
                rgba[di] = v;
                rgba[di + 1] = v;
                rgba[di + 2] = v;
                rgba[di + 3] = a;
            }
            3 => {
                let a = if composite_has_alpha && read_ch >= 4 { planes[3][i] } else { 255 };
                if composite_has_alpha && read_ch >= 4 {
                    rgba[di] = unmatte_white(planes[0][i], a);
                    rgba[di + 1] = unmatte_white(planes[1][i], a);
                    rgba[di + 2] = unmatte_white(planes[2][i], a);
                } else {
                    rgba[di] = planes[0][i];
                    rgba[di + 1] = planes[1][i];
                    rgba[di + 2] = planes[2][i];
                }
                rgba[di + 3] = a;
            }
            4 => {
                // PSD stores CMYK inverted (0 = full ink, 255 = no ink).
                let a = if composite_has_alpha && read_ch >= 5 { planes[4][i] } else { 255 };
                let c = planes[0][i] as f32 / 255.0;
                let m = planes[1][i] as f32 / 255.0;
                let y = planes[2][i] as f32 / 255.0;
                let k = planes[3][i] as f32 / 255.0;
                let r = (c * k * 255.0 + 0.5) as u8;
                let g = (m * k * 255.0 + 0.5) as u8;
                let b = (y * k * 255.0 + 0.5) as u8;
                if composite_has_alpha && read_ch >= 5 {
                    rgba[di] = unmatte_white(r, a);
                    rgba[di + 1] = unmatte_white(g, a);
                    rgba[di + 2] = unmatte_white(b, a);
                } else {
                    rgba[di] = r;
                    rgba[di + 1] = g;
                    rgba[di + 2] = b;
                }
                rgba[di + 3] = a;
            }
            _ => return None,
        }
    }
    RgbaImage::from_raw(out_w as u32, out_h as u32, rgba)
}

#[allow(clippy::too_many_arguments)]
fn decode_psd_composite_planes<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    data_pos: u64,
    version: u16,
    compression: u16,
    channels: usize,
    read_ch: usize,
    w: usize,
    h: usize,
    bps: usize,
    row_bytes: usize,
    out_w: usize,
    out_h: usize,
) -> Option<Vec<Vec<u8>>> {
    let direct = out_w == w && out_h == h;
    let mut planes = Vec::with_capacity(read_ch);
    let mut row_buf = vec![0u8; row_bytes];
    let mut acc_sum = if direct { Vec::new() } else { vec![0u32; out_w * out_h] };
    let mut acc_cnt = if direct { Vec::new() } else { vec![0u32; out_w * out_h] };

    let accum_row = |y: usize, row: &[u8], direct_dst: &mut [u8], sum: &mut [u32], cnt: &mut [u32]| {
        if direct {
            let base = y * w;
            if bps == 1 {
                direct_dst[base..base + w].copy_from_slice(&row[..w]);
            } else {
                for x in 0..w {
                    direct_dst[base + x] = row[x * 2];
                }
            }
        } else {
            let dy = (y * out_h / h).min(out_h - 1);
            let row_off = dy * out_w;
            for x in 0..w {
                let dx = (x * out_w / w).min(out_w - 1);
                let v = if bps == 1 { row[x] } else { row[x * 2] } as u32;
                sum[row_off + dx] += v;
                cnt[row_off + dx] += 1;
            }
        }
    };

    let finalize_plane = |direct_dst: Vec<u8>, sum: &mut [u32], cnt: &mut [u32]| -> Vec<u8> {
        if direct {
            direct_dst
        } else {
            let mut out = vec![0u8; out_w * out_h];
            for i in 0..out.len() {
                if cnt[i] > 0 {
                    out[i] = ((sum[i] + cnt[i] / 2) / cnt[i]).min(255) as u8;
                }
                sum[i] = 0;
                cnt[i] = 0;
            }
            out
        }
    };

    match compression {
        0 => {
            // Uncompressed raw planar data
            let plane_bytes = (row_bytes as u64).checked_mul(h as u64)?;
            let total_need = plane_bytes.checked_mul(read_ch as u64)?;
            if data_pos.checked_add(total_need)? > file_len {
                return None;
            }
            reader.seek(SeekFrom::Start(data_pos)).ok()?;
            for _c in 0..read_ch {
                let mut direct_dst = if direct { vec![0u8; w * h] } else { Vec::new() };
                for y in 0..h {
                    reader.read_exact(&mut row_buf).ok()?;
                    accum_row(y, &row_buf, &mut direct_dst, &mut acc_sum, &mut acc_cnt);
                }
                planes.push(finalize_plane(direct_dst, &mut acc_sum, &mut acc_cnt));
            }
            Some(planes)
        }
        1 => {
            // PackBits RLE per scanline (byte counts table for channels*h rows first)
            let cnt_bytes = if version == 2 { 4usize } else { 2usize };
            let total_rows = channels.checked_mul(h)?;
            let table_bytes = total_rows.checked_mul(cnt_bytes)?;
            if table_bytes > 16 * 1024 * 1024 || data_pos.checked_add(table_bytes as u64)? > file_len {
                return None;
            }
            reader.seek(SeekFrom::Start(data_pos)).ok()?;
            let mut counts_raw = vec![0u8; table_bytes];
            reader.read_exact(&mut counts_raw).ok()?;

            let mut rle_row = Vec::new();
            for c in 0..read_ch {
                let mut direct_dst = if direct { vec![0u8; w * h] } else { Vec::new() };
                for y in 0..h {
                    let row_idx = c * h + y;
                    let c_off = row_idx * cnt_bytes;
                    let rlen = if version == 2 {
                        u32::from_be_bytes([
                            counts_raw[c_off],
                            counts_raw[c_off + 1],
                            counts_raw[c_off + 2],
                            counts_raw[c_off + 3],
                        ]) as usize
                    } else {
                        u16::from_be_bytes([counts_raw[c_off], counts_raw[c_off + 1]]) as usize
                    };
                    if rlen > row_bytes.saturating_mul(2).saturating_add(128) {
                        return None;
                    }
                    rle_row.resize(rlen, 0);
                    reader.read_exact(&mut rle_row).ok()?;
                    decode_packbits_row(&rle_row, &mut row_buf)?;
                    accum_row(y, &row_buf, &mut direct_dst, &mut acc_sum, &mut acc_cnt);
                }
                planes.push(finalize_plane(direct_dst, &mut acc_sum, &mut acc_cnt));
            }
            Some(planes)
        }
        2 | 3 => {
            // ZIP without prediction (2) or ZIP with horizontal delta prediction (3).
            // All channel planes are concatenated into a single zlib stream.
            let avail = file_len.checked_sub(data_pos)?;
            if avail == 0 {
                return None;
            }
            reader.seek(SeekFrom::Start(data_pos)).ok()?;
            let limited = reader.take(avail.min(MAX_PSD_ZLIB_COMPRESSED_BYTES));
            let mut z = ZlibDecoder::new(limited);
            for _c in 0..read_ch {
                let mut direct_dst = if direct { vec![0u8; w * h] } else { Vec::new() };
                for y in 0..h {
                    z.read_exact(&mut row_buf).ok()?;
                    if compression == 3 {
                        unpredict_psd_row(&mut row_buf, bps);
                    }
                    accum_row(y, &row_buf, &mut direct_dst, &mut acc_sum, &mut acc_cnt);
                }
                planes.push(finalize_plane(direct_dst, &mut acc_sum, &mut acc_cnt));
            }
            Some(planes)
        }
        _ => None,
    }
}

fn unpredict_psd_row(row: &mut [u8], bps: usize) {
    if bps == 1 {
        for i in 1..row.len() {
            row[i] = row[i].wrapping_add(row[i - 1]);
        }
    } else if bps == 2 && row.len() >= 4 {
        let mut prev = u16::from_be_bytes([row[0], row[1]]);
        for chunk in row[2..].chunks_exact_mut(2) {
            let cur = u16::from_be_bytes([chunk[0], chunk[1]]).wrapping_add(prev);
            let b = cur.to_be_bytes();
            chunk[0] = b[0];
            chunk[1] = b[1];
            prev = cur;
        }
    }
}

fn decode_packbits_row(src: &[u8], dst: &mut [u8]) -> Option<()> {
    let mut si = 0usize;
    let mut di = 0usize;
    while di < dst.len() {
        let n = *src.get(si)? as i8;
        si += 1;
        if n >= 0 {
            let count = (n as usize) + 1;
            let end_s = si.checked_add(count)?;
            let end_d = di.checked_add(count)?;
            if end_s > src.len() || end_d > dst.len() {
                return None;
            }
            dst[di..end_d].copy_from_slice(&src[si..end_s]);
            si = end_s;
            di = end_d;
        } else if n != -128 {
            let count = (-n as usize) + 1;
            let val = *src.get(si)?;
            si += 1;
            let end_d = di.checked_add(count)?;
            if end_d > dst.len() {
                return None;
            }
            dst[di..end_d].fill(val);
            di = end_d;
        }
    }
    Some(())
}

// ---------------------------------------------------------------------------
// 2. OpenEXR (streaming header `preview` fast path + streaming downsampled fallback)
// ---------------------------------------------------------------------------
fn read_cstr_bounded<R: Read>(r: &mut R, max_len: usize) -> Option<Vec<u8>> {
    let mut out = Vec::new();
    let mut byte = [0u8; 1];
    for _ in 0..=max_len {
        r.read_exact(&mut byte).ok()?;
        if byte[0] == 0 {
            return Some(out);
        }
        out.push(byte[0]);
    }
    None
}

fn read_exr_preview_reader<R: Read + Seek>(reader: &mut R, file_len: u64) -> Option<RgbaImage> {
    if file_len < 16 {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;
    let mut hdr = [0u8; 8];
    reader.read_exact(&mut hdr).ok()?;
    if hdr[0..4] != [0x76, 0x2f, 0x31, 0x01] {
        return None;
    }
    let flags = u32::from_le_bytes([hdr[4], hdr[5], hdr[6], hdr[7]]);
    let multipart = (flags & 0x1000) != 0;
    let max_parts = if multipart { 16 } else { 1 };

    for _part in 0..max_parts {
        let mut attrs_in_part = 0usize;
        while attrs_in_part < 512 {
            let name = read_cstr_bounded(reader, 256)?;
            if name.is_empty() {
                if attrs_in_part == 0 && multipart {
                    return None; // end of multipart header list
                }
                break;
            }
            attrs_in_part += 1;
            let typ = read_cstr_bounded(reader, 256)?;
            let mut sz_b = [0u8; 4];
            reader.read_exact(&mut sz_b).ok()?;
            let sz = u32::from_le_bytes(sz_b) as u64;
            let val_pos = reader.stream_position().ok()?;
            let end = val_pos.checked_add(sz)?;
            if end > file_len {
                return None;
            }
            if name == b"preview" && typ == b"preview" && sz >= 8 && sz <= MAX_EXR_PREVIEW_BYTES as u64 {
                let mut wh = [0u8; 8];
                reader.read_exact(&mut wh).ok()?;
                let pw = u32::from_le_bytes([wh[0], wh[1], wh[2], wh[3]]);
                let ph = u32::from_le_bytes([wh[4], wh[5], wh[6], wh[7]]);
                let need = (pw as u64).checked_mul(ph as u64)?.checked_mul(4)?;
                if dims_safe(pw, ph) && need.checked_add(8)? <= sz {
                    let mut pixels = vec![0u8; need as usize];
                    reader.read_exact(&mut pixels).ok()?;
                    return RgbaImage::from_raw(pw, ph, pixels);
                }
            }
            reader.seek(SeekFrom::Start(end)).ok()?;
        }
    }
    None
}

struct ExrDownsampleAccum {
    src_w: usize,
    src_h: usize,
    dst_w: usize,
    dst_h: usize,
    /// Per destination pixel: `[r_sum, g_sum, b_sum, a_sum, sample_count]`.
    buf: Vec<[f32; 5]>,
}

fn decode_exr_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    max_side: u32,
) -> Option<RgbaImage> {
    if let Some(prev) = read_exr_preview_reader(reader, file_len) {
        return Some(prev);
    }
    if file_len > MAX_EXR_FALLBACK_BYTES {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;

    use exr::prelude::{ReadChannels, ReadLayers};
    let decoded = exr::prelude::read()
        .no_deep_data()
        .largest_resolution_level()
        .rgba_channels(
            |res, _| {
                let src_w = res.width();
                let src_h = res.height();
                if !dims_safe(src_w as u32, src_h as u32) {
                    return ExrDownsampleAccum {
                        src_w: 0,
                        src_h: 0,
                        dst_w: 0,
                        dst_h: 0,
                        buf: Vec::new(),
                    };
                }
                let (tw, th) = fit_dims(src_w as u32, src_h as u32, max_side);
                let dst_w = tw as usize;
                let dst_h = th as usize;
                ExrDownsampleAccum {
                    src_w,
                    src_h,
                    dst_w,
                    dst_h,
                    buf: vec![[0.0f32; 5]; dst_w * dst_h],
                }
            },
            |acc, pos, (r, g, b, a): (f32, f32, f32, f32)| {
                if acc.buf.is_empty() {
                    return;
                }
                let dx = (pos.x() * acc.dst_w / acc.src_w).min(acc.dst_w - 1);
                let dy = (pos.y() * acc.dst_h / acc.src_h).min(acc.dst_h - 1);
                let slot = &mut acc.buf[dy * acc.dst_w + dx];
                slot[0] += if r.is_finite() && r > 0.0 { r } else { 0.0 };
                slot[1] += if g.is_finite() && g > 0.0 { g } else { 0.0 };
                slot[2] += if b.is_finite() && b > 0.0 { b } else { 0.0 };
                slot[3] += if a.is_finite() { a.clamp(0.0, 1.0) } else { 1.0 };
                slot[4] += 1.0;
            },
        )
        .first_valid_layer()
        .all_attributes()
        .from_buffered(reader)
        .ok()?;

    let mut acc = decoded.layer_data.channel_data.pixels;
    if acc.buf.is_empty() || !dims_safe(acc.dst_w as u32, acc.dst_h as u32) {
        return None;
    }

    // Normalize box-averaged samples & check RGB-only EXRs with all-zero alpha.
    let mut any_alpha = false;
    let mut any_rgb = false;
    for px in &mut acc.buf {
        if px[4] > 0.0 {
            let inv = 1.0 / px[4];
            px[0] *= inv;
            px[1] *= inv;
            px[2] *= inv;
            px[3] *= inv;
        }
        if px[3] > 1e-4 {
            any_alpha = true;
        }
        if px[0] > 0.0 || px[1] > 0.0 || px[2] > 0.0 {
            any_rgb = true;
        }
    }
    if !any_alpha && any_rgb {
        for px in &mut acc.buf {
            px[3] = 1.0;
        }
    }

    // Un-premultiply linear RGB before tone-mapping (EXR channels are premultiplied linear).
    let mut rgba = vec![255u8; acc.dst_w * acc.dst_h * 4];
    for (s, d) in acc.buf.iter().zip(rgba.chunks_exact_mut(4)) {
        let a = s[3].clamp(0.0, 1.0);
        let (r, g, b) = if a > 1e-4 && a < 0.9999 {
            let inv = 1.0 / a;
            (s[0] * inv, s[1] * inv, s[2] * inv)
        } else {
            (s[0], s[1], s[2])
        };
        let tm = tonemap_hdr_rgb_to_srgb(r, g, b);
        d[0] = tm[0];
        d[1] = tm[1];
        d[2] = tm[2];
        d[3] = (a * 255.0 + 0.5) as u8;
    }
    RgbaImage::from_raw(acc.dst_w as u32, acc.dst_h as u32, rgba)
}

// ---------------------------------------------------------------------------
// 3. DDS (streaming header + direct seek to smallest mip >= max_side; BC1..BC7 + BC6H + F16/F32)
// ---------------------------------------------------------------------------
#[derive(Clone, Copy)]
enum DdsPixKind {
    Rgba8,
    Bgra8,
    Rgb8,
    Bgr8,
    Rgba16F,
    Rgba32F,
    Bc1,
    Bc2,
    Bc3,
    Bc4,
    Bc4Snorm,
    Bc5,
    Bc5Snorm,
    Bc6hUf16,
    Bc6hSf16,
    Bc7,
}

fn dds_header_format(
    header: &DdsHeader,
    header10: Option<&DdsHeader10>,
) -> Option<(DdsPixKind, bool, bool)> {
    let dxgi = header10
        .map(|h10| h10.dxgi_format)
        .or_else(|| DxgiFormat::try_from_pixel_format(&header.spf));
    let d3d = D3DFormat::try_from_pixel_format(&header.spf);
    let h10_premul = header10.map_or(false, |h| h.alpha_mode == AlphaMode::PreMultiplied);
    let h10_opaque = header10.map_or(false, |h| h.alpha_mode == AlphaMode::Opaque);

    if let Some(dxgi) = dxgi {
        let (kind, fmt_opaque) = match dxgi {
            DxgiFormat::R8G8B8A8_UNorm
            | DxgiFormat::R8G8B8A8_UNorm_sRGB
            | DxgiFormat::R8G8B8A8_Typeless => (DdsPixKind::Rgba8, false),
            DxgiFormat::B8G8R8A8_UNorm
            | DxgiFormat::B8G8R8A8_UNorm_sRGB
            | DxgiFormat::B8G8R8A8_Typeless => (DdsPixKind::Bgra8, false),
            DxgiFormat::B8G8R8X8_UNorm
            | DxgiFormat::B8G8R8X8_UNorm_sRGB
            | DxgiFormat::B8G8R8X8_Typeless => (DdsPixKind::Bgra8, true),
            DxgiFormat::R16G16B16A16_Float => (DdsPixKind::Rgba16F, false),
            DxgiFormat::R32G32B32A32_Float => (DdsPixKind::Rgba32F, false),
            DxgiFormat::BC1_UNorm | DxgiFormat::BC1_UNorm_sRGB | DxgiFormat::BC1_Typeless => {
                (DdsPixKind::Bc1, false)
            }
            DxgiFormat::BC2_UNorm | DxgiFormat::BC2_UNorm_sRGB | DxgiFormat::BC2_Typeless => {
                (DdsPixKind::Bc2, false)
            }
            DxgiFormat::BC3_UNorm | DxgiFormat::BC3_UNorm_sRGB | DxgiFormat::BC3_Typeless => {
                (DdsPixKind::Bc3, false)
            }
            DxgiFormat::BC4_UNorm | DxgiFormat::BC4_Typeless => (DdsPixKind::Bc4, true),
            DxgiFormat::BC4_SNorm => (DdsPixKind::Bc4Snorm, true),
            DxgiFormat::BC5_UNorm | DxgiFormat::BC5_Typeless => (DdsPixKind::Bc5, true),
            DxgiFormat::BC5_SNorm => (DdsPixKind::Bc5Snorm, true),
            DxgiFormat::BC6H_UF16 | DxgiFormat::BC6H_Typeless => (DdsPixKind::Bc6hUf16, true),
            DxgiFormat::BC6H_SF16 => (DdsPixKind::Bc6hSf16, true),
            DxgiFormat::BC7_UNorm | DxgiFormat::BC7_UNorm_sRGB | DxgiFormat::BC7_Typeless => {
                (DdsPixKind::Bc7, false)
            }
            _ => return None,
        };
        return Some((kind, h10_premul, fmt_opaque || h10_opaque));
    }

    if let Some(d3d) = d3d {
        return match d3d {
            D3DFormat::A8B8G8R8 => Some((DdsPixKind::Rgba8, false, false)),
            D3DFormat::X8B8G8R8 => Some((DdsPixKind::Rgba8, false, true)),
            D3DFormat::A8R8G8B8 => Some((DdsPixKind::Bgra8, false, false)),
            D3DFormat::X8R8G8B8 => Some((DdsPixKind::Bgra8, false, true)),
            D3DFormat::R8G8B8 => Some((DdsPixKind::Bgr8, false, true)),
            D3DFormat::A16B16G16R16F => Some((DdsPixKind::Rgba16F, false, false)),
            D3DFormat::A32B32G32R32F => Some((DdsPixKind::Rgba32F, false, false)),
            D3DFormat::DXT1 => Some((DdsPixKind::Bc1, false, false)),
            D3DFormat::DXT2 => Some((DdsPixKind::Bc2, true, false)),
            D3DFormat::DXT3 => Some((DdsPixKind::Bc2, false, false)),
            D3DFormat::DXT4 => Some((DdsPixKind::Bc3, true, false)),
            D3DFormat::DXT5 => Some((DdsPixKind::Bc3, false, false)),
            _ => None,
        };
    }

    let spf = &header.spf;
    if let Some(ref cc) = spf.fourcc {
        return match cc.0 {
            0x31545844 => Some((DdsPixKind::Bc1, false, false)), // DXT1
            0x32545844 => Some((DdsPixKind::Bc2, true, false)),  // DXT2
            0x33545844 => Some((DdsPixKind::Bc2, false, false)), // DXT3
            0x34545844 => Some((DdsPixKind::Bc3, true, false)),  // DXT4
            0x35545844 => Some((DdsPixKind::Bc3, false, false)), // DXT5
            0x31495441 => Some((DdsPixKind::Bc4, false, true)),  // ATI1
            0x32495441 => Some((DdsPixKind::Bc5, false, true)),  // ATI2
            113 => Some((DdsPixKind::Rgba16F, false, false)),    // D3DFMT_A16B16G16R16F
            116 => Some((DdsPixKind::Rgba32F, false, false)),    // D3DFMT_A32B32G32R32F
            _ => None,
        };
    }

    let opaque = spf.a_bit_mask.unwrap_or(0) == 0;
    match (spf.rgb_bit_count, spf.r_bit_mask, spf.g_bit_mask, spf.b_bit_mask) {
        (Some(32), Some(0x00FF0000), Some(0x0000FF00), Some(0x000000FF)) => {
            Some((DdsPixKind::Bgra8, false, opaque))
        }
        (Some(32), Some(0x000000FF), Some(0x0000FF00), Some(0x00FF0000)) => {
            Some((DdsPixKind::Rgba8, false, opaque))
        }
        (Some(24), Some(0x00FF0000), Some(0x0000FF00), Some(0x000000FF)) => {
            Some((DdsPixKind::Bgr8, false, true))
        }
        (Some(24), Some(0x000000FF), Some(0x0000FF00), Some(0x00FF0000)) => {
            Some((DdsPixKind::Rgb8, false, true))
        }
        _ => None,
    }
}

fn dds_mip_size_u64(kind: DdsPixKind, w: u32, h: u32) -> Option<u64> {
    let w = w.max(1) as u64;
    let h = h.max(1) as u64;
    match kind {
        DdsPixKind::Rgba8 | DdsPixKind::Bgra8 => w.checked_mul(h)?.checked_mul(4),
        DdsPixKind::Rgb8 | DdsPixKind::Bgr8 => w.checked_mul(h)?.checked_mul(3),
        DdsPixKind::Rgba16F => w.checked_mul(h)?.checked_mul(8),
        DdsPixKind::Rgba32F => w.checked_mul(h)?.checked_mul(16),
        DdsPixKind::Bc1 | DdsPixKind::Bc4 | DdsPixKind::Bc4Snorm => {
            ((w + 3) / 4).checked_mul((h + 3) / 4)?.checked_mul(8)
        }
        DdsPixKind::Bc2
        | DdsPixKind::Bc3
        | DdsPixKind::Bc5
        | DdsPixKind::Bc5Snorm
        | DdsPixKind::Bc6hUf16
        | DdsPixKind::Bc6hSf16
        | DdsPixKind::Bc7 => ((w + 3) / 4).checked_mul((h + 3) / 4)?.checked_mul(16),
    }
}

fn decode_dds_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    max_side: u32,
) -> Option<(RgbaImage, bool)> {
    if file_len < 128 {
        return None;
    }
    let mut magic = [0u8; 4];
    reader.read_exact(&mut magic).ok()?;
    if &magic != b"DDS " {
        return None;
    }
    let header = DdsHeader::read(&mut *reader).ok()?;
    let header10 = if header.spf.fourcc == Some(FourCC(FourCC::DX10)) {
        if file_len < 148 {
            return None;
        }
        Some(DdsHeader10::read(&mut *reader).ok()?)
    } else {
        None
    };

    let data_start: u64 = if header10.is_some() { 148 } else { 128 };
    let avail = file_len.checked_sub(data_start)?;
    let w0 = header.width;
    let h0 = header.height;
    if w0 == 0 || h0 == 0 || w0 > MAX_DIM || h0 > MAX_DIM {
        return None;
    }

    let (kind, premul, opaque_x) = dds_header_format(&header, header10.as_ref())?;
    let mip_count = header.mip_map_count.unwrap_or(1).clamp(1, 32);

    // Compute offset of the smallest mip whose longest side >= max_side (or mip 0 if none).
    let mut best: Option<(u32, u32, u64, u64)> = None;
    let mut off = 0u64;
    let (mut mw, mut mh) = (w0, h0);
    for level in 0..mip_count {
        let sz = dds_mip_size_u64(kind, mw, mh)?;
        if off.checked_add(sz)? > avail {
            break;
        }
        if level == 0 || mw.max(mh) >= max_side {
            best = Some((mw, mh, off, sz));
        }
        if mw == 1 && mh == 1 {
            break;
        }
        off = off.checked_add(sz)?;
        mw = (mw / 2).max(1);
        mh = (mh / 2).max(1);
    }

    let (w, h, start, len_u64) = best?;
    if !dims_safe(w, h) || len_u64 > MAX_DDS_MIP_BYTES as u64 {
        return None;
    }
    let len = len_u64 as usize;

    // Seek directly to the chosen mip and read ONLY that mip slice.
    reader.seek(SeekFrom::Start(data_start.checked_add(start)?)).ok()?;
    let mut mip = vec![0u8; len];
    reader.read_exact(&mut mip).ok()?;

    let mut rgba = match kind {
        DdsPixKind::Rgba8 => mip[..(w as usize * h as usize * 4)].to_vec(),
        DdsPixKind::Bgra8 => {
            let mut out = mip[..(w as usize * h as usize * 4)].to_vec();
            rgba_to_bgra_inplace(&mut out);
            out
        }
        DdsPixKind::Rgb8 => {
            let mut out = vec![255u8; (w as usize) * (h as usize) * 4];
            for (s, d) in mip.chunks_exact(3).zip(out.chunks_exact_mut(4)) {
                d[0] = s[0];
                d[1] = s[1];
                d[2] = s[2];
            }
            out
        }
        DdsPixKind::Bgr8 => {
            let mut out = vec![255u8; (w as usize) * (h as usize) * 4];
            for (s, d) in mip.chunks_exact(3).zip(out.chunks_exact_mut(4)) {
                d[0] = s[2];
                d[1] = s[1];
                d[2] = s[0];
            }
            out
        }
        DdsPixKind::Rgba16F => {
            let mut out = vec![255u8; (w as usize) * (h as usize) * 4];
            for (s, d) in mip.chunks_exact(8).zip(out.chunks_exact_mut(4)) {
                let r = f16_to_f32(u16::from_le_bytes([s[0], s[1]]));
                let g = f16_to_f32(u16::from_le_bytes([s[2], s[3]]));
                let b = f16_to_f32(u16::from_le_bytes([s[4], s[5]]));
                let a = f16_to_f32(u16::from_le_bytes([s[6], s[7]]));
                let tm = tonemap_hdr_rgb_to_srgb(r, g, b);
                d[0] = tm[0];
                d[1] = tm[1];
                d[2] = tm[2];
                d[3] = if a.is_finite() { (a.clamp(0.0, 1.0) * 255.0 + 0.5) as u8 } else { 255 };
            }
            out
        }
        DdsPixKind::Rgba32F => {
            let mut out = vec![255u8; (w as usize) * (h as usize) * 4];
            for (s, d) in mip.chunks_exact(16).zip(out.chunks_exact_mut(4)) {
                let r = f32::from_le_bytes([s[0], s[1], s[2], s[3]]);
                let g = f32::from_le_bytes([s[4], s[5], s[6], s[7]]);
                let b = f32::from_le_bytes([s[8], s[9], s[10], s[11]]);
                let a = f32::from_le_bytes([s[12], s[13], s[14], s[15]]);
                let tm = tonemap_hdr_rgb_to_srgb(r, g, b);
                d[0] = tm[0];
                d[1] = tm[1];
                d[2] = tm[2];
                d[3] = if a.is_finite() { (a.clamp(0.0, 1.0) * 255.0 + 0.5) as u8 } else { 255 };
            }
            out
        }
        DdsPixKind::Bc1 => decode_bc_blocks(&mip, w, h, 8, decode_bc1_block),
        DdsPixKind::Bc2 => decode_bc_blocks(&mip, w, h, 16, decode_bc2_block),
        DdsPixKind::Bc3 => decode_bc_blocks(&mip, w, h, 16, decode_bc3_block),
        DdsPixKind::Bc4 => decode_bc_blocks(&mip, w, h, 8, decode_bc4_block),
        DdsPixKind::Bc4Snorm => decode_bc_blocks(&mip, w, h, 8, decode_bc4_snorm_block),
        DdsPixKind::Bc5 => decode_bc_blocks(&mip, w, h, 16, decode_bc5_block),
        DdsPixKind::Bc5Snorm => decode_bc_blocks(&mip, w, h, 16, decode_bc5_snorm_block),
        DdsPixKind::Bc6hUf16 => decode_bc_blocks(&mip, w, h, 16, decode_bc6h_uf16_block),
        DdsPixKind::Bc6hSf16 => decode_bc_blocks(&mip, w, h, 16, decode_bc6h_sf16_block),
        DdsPixKind::Bc7 => decode_bc_blocks(&mip, w, h, 16, decode_bc7_block),
    };

    if opaque_x {
        for px in rgba.chunks_exact_mut(4) {
            px[3] = 255;
        }
    }
    Some((RgbaImage::from_raw(w, h, rgba)?, premul && !opaque_x))
}

// ---------------------------------------------------------------------------
// 4. KRA (streaming ZIP `preview.png` fast path + `mergedimage.png` fallback)
// ---------------------------------------------------------------------------
fn decode_kra_reader<R: Read + Seek>(reader: &mut R) -> Option<RgbaImage> {
    let mut arc = ZipArchive::new(reader).ok()?;
    for entry in ["preview.png", "mergedimage.png"] {
        if let Ok(f) = arc.by_name(entry) {
            if f.size() == 0 || f.size() > MAX_ZIP_ENTRY_BYTES {
                continue;
            }
            let mut buf = Vec::with_capacity(f.size().min(4 * 1024 * 1024) as usize);
            if f.take(MAX_ZIP_ENTRY_BYTES + 1).read_to_end(&mut buf).is_ok()
                && (buf.len() as u64) <= MAX_ZIP_ENTRY_BYTES
            {
                if let Some(img) = decode_with_image(&buf, ImageFormat::Png) {
                    return Some(img);
                }
            }
        }
    }
    None
}

// ---------------------------------------------------------------------------
// 5. JXL (pure-Rust jxl-oxide with sRGB color management & bounded AllocTracker)
// ---------------------------------------------------------------------------
fn is_jxl(data: &[u8]) -> bool {
    data.starts_with(&[0xFF, 0x0A])
        || (data.len() >= 12 && &data[0..12] == b"\x00\x00\x00\x0CJXL \x0D\x0A\x87\x0A")
}

fn decode_jxl_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    max_side: u32,
) -> Option<(RgbaImage, bool)> {
    let data = read_bounded(reader, file_len, MAX_JXL_BYTES)?;
    decode_jxl_bytes(&data, max_side)
}

fn pq_to_linear_nits(v: f32) -> f32 {
    let v = v.clamp(0.0, 1.0);
    let m1 = 0.1593017578125_f32;
    let m2 = 78.84375_f32;
    let c1 = 0.8359375_f32;
    let c2 = 18.8515625_f32;
    let c3 = 18.6875_f32;
    let p = v.powf(1.0 / m2);
    let num = (p - c1).max(0.0);
    let den = (c2 - c3 * p).max(1e-6);
    (num / den).powf(1.0 / m1) * 10000.0 / 203.0
}

fn hlg_to_linear(v: f32) -> f32 {
    let v = v.clamp(0.0, 1.0);
    let a = 0.17883277_f32;
    let b = 0.28466892_f32;
    let c = 0.55991073_f32;
    if v <= 0.5 {
        (v * v) / 3.0
    } else {
        (((v - c) / a).exp() + b) / 12.0
    }
}

fn decode_jxl_bytes(data: &[u8], max_side: u32) -> Option<(RgbaImage, bool)> {
    let mut img = JxlImage::builder()
        .alloc_tracker(AllocTracker::with_limit(MAX_JXL_ALLOC_BYTES))
        .read(Cursor::new(data))
        .ok()?;
    let hdr = img.image_header();
    let (w, h) = (hdr.size.width, hdr.size.height);
    if !dims_safe(w, h) || (w as u64) * (h as u64) > MAX_DIRECT_RASTER_PIXELS {
        return None;
    }

    let is_gray = hdr.metadata.colour_encoding.colour_space() == ColourSpace::Grey;
    let target = if is_gray {
        EnumColourEncoding::gray_srgb(RenderingIntent::Perceptual)
    } else {
        EnumColourEncoding::srgb(RenderingIntent::Perceptual)
    };
    img.request_color_encoding(target);

    // Attempt full sRGB color-managed render first (handles Linear, PQ, HLG, P3, BT.2100, XYB,
    // and matrix ICC profiles purely in Rust via jxl-color). If an arbitrary LUT/CMYK ICC profile
    // fails because no external CMS is attached, fall back to native rendering + manual TF mapping.
    let (img, render, converted_to_srgb) = match img.render_frame(0) {
        Ok(r) => (img, r, true),
        Err(_) => {
            let fallback_img = JxlImage::builder()
                .alloc_tracker(AllocTracker::with_limit(MAX_JXL_ALLOC_BYTES))
                .read(Cursor::new(data))
                .ok()?;
            let r = fallback_img.render_frame(0).ok()?;
            (fallback_img, r, false)
        }
    };

    let hdr = img.image_header();
    let alpha_associated = hdr
        .metadata
        .ec_info
        .iter()
        .find_map(|info| info.alpha_associated())
        .unwrap_or(false);
    let pix_fmt = img.pixel_format();
    let has_alpha = matches!(pix_fmt, PixelFormat::Rgba | PixelFormat::Graya | PixelFormat::Cmyka);

    let fallback_tf = if converted_to_srgb {
        TransferFunction::Srgb
    } else {
        match &hdr.metadata.colour_encoding {
            ColourEncoding::Enum(e) => e.tf,
            ColourEncoding::IccProfile(_) => TransferFunction::Srgb,
        }
    };

    // Stream scanlines via `render.stream()` (avoids allocating a full-res f32 FrameBuffer)
    // and box-downsample on-the-fly for large images to keep peak RAM low.
    let mut stream = render.stream();
    let fw = stream.width() as usize;
    let fh = stream.height() as usize;
    let ch = stream.channels() as usize;
    let min_ch = match pix_fmt {
        PixelFormat::Gray => 1,
        PixelFormat::Graya => 2,
        PixelFormat::Rgb => 3,
        PixelFormat::Rgba => 4,
        PixelFormat::Cmyk => 4,
        PixelFormat::Cmyka => 5,
    };
    if !dims_safe(fw as u32, fh as u32) || ch < min_ch {
        return None;
    }

    let (tw, th) = fit_dims(fw as u32, fh as u32, max_side);
    let direct = (fw as u64) * (fh as u64) <= 1_000_000;
    let (out_w, out_h) = if direct {
        (fw, fh)
    } else {
        (((tw as usize) * 2).min(fw).max(1), ((th as usize) * 2).min(fh).max(1))
    };

    let mut row_f32 = vec![0.0f32; fw * ch];
    let mut rgba = if direct { vec![255u8; out_w * out_h * 4] } else { Vec::new() };
    let mut acc = if direct { Vec::new() } else { vec![[0.0f32; 5]; out_w * out_h] };

    let map_pixel = |s: &[f32]| -> [f32; 4] {
        let a = match pix_fmt {
            PixelFormat::Graya => s[1].clamp(0.0, 1.0),
            PixelFormat::Rgba => s[3].clamp(0.0, 1.0),
            PixelFormat::Cmyka => s[4].clamp(0.0, 1.0),
            _ => 1.0,
        };
        let rgb = match pix_fmt {
            PixelFormat::Gray | PixelFormat::Graya => {
                let v = s[0];
                match fallback_tf {
                    TransferFunction::Linear => {
                        let u = srgb_u8_from_linear(v) as f32 / 255.0;
                        [u, u, u]
                    }
                    TransferFunction::Pq => {
                        let lin = pq_to_linear_nits(v);
                        let t = tonemap_hdr_rgb_to_srgb(lin, lin, lin);
                        [t[0] as f32 / 255.0, t[1] as f32 / 255.0, t[2] as f32 / 255.0]
                    }
                    TransferFunction::Hlg => {
                        let lin = hlg_to_linear(v) * 4.0;
                        let t = tonemap_hdr_rgb_to_srgb(lin, lin, lin);
                        [t[0] as f32 / 255.0, t[1] as f32 / 255.0, t[2] as f32 / 255.0]
                    }
                    _ => {
                        let u = v.clamp(0.0, 1.0);
                        [u, u, u]
                    }
                }
            }
            PixelFormat::Rgb | PixelFormat::Rgba => {
                let (r, g, b) = (s[0], s[1], s[2]);
                match fallback_tf {
                    TransferFunction::Linear => [
                        srgb_u8_from_linear(r) as f32 / 255.0,
                        srgb_u8_from_linear(g) as f32 / 255.0,
                        srgb_u8_from_linear(b) as f32 / 255.0,
                    ],
                    TransferFunction::Pq => {
                        let t = tonemap_hdr_rgb_to_srgb(
                            pq_to_linear_nits(r),
                            pq_to_linear_nits(g),
                            pq_to_linear_nits(b),
                        );
                        [t[0] as f32 / 255.0, t[1] as f32 / 255.0, t[2] as f32 / 255.0]
                    }
                    TransferFunction::Hlg => {
                        let t = tonemap_hdr_rgb_to_srgb(
                            hlg_to_linear(r) * 4.0,
                            hlg_to_linear(g) * 4.0,
                            hlg_to_linear(b) * 4.0,
                        );
                        [t[0] as f32 / 255.0, t[1] as f32 / 255.0, t[2] as f32 / 255.0]
                    }
                    _ => [r.clamp(0.0, 1.0), g.clamp(0.0, 1.0), b.clamp(0.0, 1.0)],
                }
            }
            PixelFormat::Cmyk | PixelFormat::Cmyka => {
                let c = s[0].clamp(0.0, 1.0);
                let m = s[1].clamp(0.0, 1.0);
                let y = s[2].clamp(0.0, 1.0);
                let k = s[3].clamp(0.0, 1.0);
                [
                    ((1.0 - c) * (1.0 - k)).clamp(0.0, 1.0),
                    ((1.0 - m) * (1.0 - k)).clamp(0.0, 1.0),
                    ((1.0 - y) * (1.0 - k)).clamp(0.0, 1.0),
                ]
            }
        };
        [rgb[0], rgb[1], rgb[2], a]
    };

    for y in 0..fh {
        let mut filled = 0usize;
        while filled < row_f32.len() {
            let n = stream.write_to_buffer(&mut row_f32[filled..]);
            if n == 0 {
                return None;
            }
            filled += n;
        }
        if direct {
            let row_base = y * fw * 4;
            for x in 0..fw {
                let p = map_pixel(&row_f32[x * ch..(x + 1) * ch]);
                let di = row_base + x * 4;
                rgba[di] = (p[0] * 255.0 + 0.5) as u8;
                rgba[di + 1] = (p[1] * 255.0 + 0.5) as u8;
                rgba[di + 2] = (p[2] * 255.0 + 0.5) as u8;
                rgba[di + 3] = (p[3] * 255.0 + 0.5) as u8;
            }
        } else {
            let dy = (y * out_h / fh).min(out_h - 1);
            let row_off = dy * out_w;
            for x in 0..fw {
                let dx = (x * out_w / fw).min(out_w - 1);
                let mut p = map_pixel(&row_f32[x * ch..(x + 1) * ch]);
                if has_alpha && !alpha_associated {
                    p[0] *= p[3];
                    p[1] *= p[3];
                    p[2] *= p[3];
                }
                let slot = &mut acc[row_off + dx];
                slot[0] += p[0];
                slot[1] += p[1];
                slot[2] += p[2];
                slot[3] += p[3];
                slot[4] += 1.0;
            }
        }
    }

    let out_premul = if direct {
        alpha_associated && has_alpha
    } else {
        rgba = vec![255u8; out_w * out_h * 4];
        for (s, d) in acc.iter().zip(rgba.chunks_exact_mut(4)) {
            if s[4] > 0.0 {
                let inv = 1.0 / s[4];
                d[0] = ((s[0] * inv).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                d[1] = ((s[1] * inv).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                d[2] = ((s[2] * inv).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                d[3] = ((s[3] * inv).clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
            }
        }
        has_alpha
    };

    Some((RgbaImage::from_raw(out_w as u32, out_h as u32, rgba)?, out_premul))
}

// ---------------------------------------------------------------------------
// 6. SVG (pure-Rust resvg with cached Windows system fontdb, 4096B sniff, upscaling allowed)
// ---------------------------------------------------------------------------
fn system_fontdb() -> &'static (Arc<usvg::fontdb::Database>, String) {
    static FONT_CFG: OnceLock<(Arc<usvg::fontdb::Database>, String)> = OnceLock::new();
    FONT_CFG.get_or_init(|| {
        let mut db = usvg::fontdb::Database::new();
        db.load_system_fonts();
        let default_family = ["Segoe UI", "Arial", "Times New Roman"]
            .into_iter()
            .find(|&name| {
                db.query(&usvg::fontdb::Query {
                    families: &[usvg::fontdb::Family::Name(name)],
                    ..Default::default()
                })
                .is_some()
            })
            .map(str::to_owned)
            .or_else(|| {
                db.faces()
                    .next()
                    .and_then(|f| f.families.first().map(|(n, _)| n.clone()))
            })
            .unwrap_or_else(|| "Arial".to_owned());
        (Arc::new(db), default_family)
    })
}

fn looks_like_svg(data: &[u8]) -> bool {
    let mut s = data;
    if s.starts_with(&[0xEF, 0xBB, 0xBF]) {
        s = &s[3..];
    }
    let slice = &s[..s.len().min(SNIFF_BYTES)];
    let text = match std::str::from_utf8(slice) {
        Ok(v) => v,
        Err(e) => std::str::from_utf8(&slice[..e.valid_up_to()]).unwrap_or(""),
    };
    let head = text.trim_start().to_ascii_lowercase();
    head.starts_with("<svg")
        || ((head.starts_with("<?xml")
            || head.starts_with("<!doctype")
            || head.starts_with("<!--"))
            && head.contains("<svg"))
}

fn decode_svg_premul_rgba(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    let (fontdb, default_family) = system_fontdb();
    let mut opts = usvg::Options::default();
    opts.fontdb = Arc::clone(fontdb);
    opts.font_family = default_family.clone();

    let tree = usvg::Tree::from_data(data, &opts).ok()?;
    let sz = tree.size();
    let sw = sz.width() as f64;
    let sh = sz.height() as f64;
    if !(sw.is_finite() && sh.is_finite() && sw > 0.0 && sh > 0.0) {
        return None;
    }
    // Vector SVG: scale UP or DOWN so small icons (e.g. 24x24) render crisp at `max_side`.
    let scale = max_side as f64 / sw.max(sh);
    let tw = ((sw * scale).round() as u32).clamp(1, max_side);
    let th = ((sh * scale).round() as u32).clamp(1, max_side);
    let mut pixmap = tiny_skia::Pixmap::new(tw, th)?;
    let sx = tw as f32 / sz.width();
    let sy = th as f32 / sz.height();
    let tf = tiny_skia::Transform::from_scale(sx, sy);
    resvg::render(&tree, tf, &mut pixmap.as_mut());
    Some((tw, th, pixmap.take()))
}

// ---------------------------------------------------------------------------
// 7. QOI & TGA (header dimension validation before decode so decompression bombs can't OOM)
// ---------------------------------------------------------------------------
fn decode_qoi_reader<R: Read + Seek>(reader: &mut R, file_len: u64) -> Option<RgbaImage> {
    if file_len < 14 || file_len > MAX_BUFFERED_RASTER_BYTES {
        return None;
    }
    let mut hdr = [0u8; 14];
    reader.read_exact(&mut hdr).ok()?;
    if &hdr[0..4] != b"qoif" {
        return None;
    }
    let w = u32::from_be_bytes([hdr[4], hdr[5], hdr[6], hdr[7]]);
    let h = u32::from_be_bytes([hdr[8], hdr[9], hdr[10], hdr[11]]);
    if !dims_safe(w, h) || (w as u64) * (h as u64) > MAX_DIRECT_RASTER_PIXELS {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;
    let data = read_bounded(reader, file_len, MAX_BUFFERED_RASTER_BYTES)?;
    decode_with_image(&data, ImageFormat::Qoi)
}

fn decode_tga_reader<R: Read + Seek>(reader: &mut R, file_len: u64) -> Option<RgbaImage> {
    if file_len < 18 || file_len > MAX_BUFFERED_RASTER_BYTES {
        return None;
    }
    let mut hdr = [0u8; 18];
    reader.read_exact(&mut hdr).ok()?;
    let image_type = hdr[2];
    let w = u16::from_le_bytes([hdr[12], hdr[13]]) as u32;
    let h = u16::from_le_bytes([hdr[14], hdr[15]]) as u32;
    let bpp = hdr[16];
    let valid_hdr = matches!(image_type, 1 | 2 | 3 | 9 | 10 | 11)
        && matches!(bpp, 8 | 15 | 16 | 24 | 32)
        && dims_safe(w, h)
        && (w as u64) * (h as u64) <= MAX_DIRECT_RASTER_PIXELS;

    let mut has_footer = false;
    if file_len >= 26 {
        reader.seek(SeekFrom::Start(file_len - 18)).ok()?;
        let mut foot = [0u8; 16];
        if reader.read_exact(&mut foot).is_ok() {
            has_footer = &foot == b"TRUEVISION-XFILE";
        }
    }
    if (!has_footer && !valid_hdr) || !dims_safe(w, h) || (w as u64) * (h as u64) > MAX_DIRECT_RASTER_PIXELS {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;
    let data = read_bounded(reader, file_len, MAX_BUFFERED_RASTER_BYTES)?;
    decode_with_image(&data, ImageFormat::Tga)
}

// ---------------------------------------------------------------------------
// 8. WebP (pure-Rust `image-webp` fallback for Win10/LTSC without Store extension)
// ---------------------------------------------------------------------------
fn is_webp(head: &[u8]) -> bool {
    head.len() >= 12 && &head[0..4] == b"RIFF" && &head[8..12] == b"WEBP"
}

fn parse_webp_dimensions(head: &[u8]) -> Option<(u32, u32)> {
    if head.len() < 30 || &head[0..4] != b"RIFF" || &head[8..12] != b"WEBP" {
        return None;
    }
    match &head[12..16] {
        b"VP8X" => {
            let w = 1u32 + (head[24] as u32 | ((head[25] as u32) << 8) | ((head[26] as u32) << 16));
            let h = 1u32 + (head[27] as u32 | ((head[28] as u32) << 8) | ((head[29] as u32) << 16));
            Some((w, h))
        }
        b"VP8L" => {
            if head[20] != 0x2F {
                return None;
            }
            let bits = u32::from_le_bytes([head[21], head[22], head[23], head[24]]);
            let w = (bits & 0x3FFF) + 1;
            let h = ((bits >> 14) & 0x3FFF) + 1;
            Some((w, h))
        }
        b"VP8 " => {
            if head[23] != 0x9D || head[24] != 0x01 || head[25] != 0x2A {
                return None;
            }
            let w = (u16::from_le_bytes([head[26], head[27]]) & 0x3FFF) as u32;
            let h = (u16::from_le_bytes([head[28], head[29]]) & 0x3FFF) as u32;
            Some((w, h))
        }
        _ => None,
    }
}

fn decode_webp_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    head: &[u8],
) -> Option<RgbaImage> {
    if file_len < 30 || file_len > MAX_BUFFERED_RASTER_BYTES {
        return None;
    }
    let (w, h) = parse_webp_dimensions(head)?;
    if !dims_safe(w, h) || (w as u64) * (h as u64) > MAX_DIRECT_RASTER_PIXELS {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;
    let data = read_bounded(reader, file_len, MAX_BUFFERED_RASTER_BYTES)?;
    decode_with_image(&data, ImageFormat::WebP)
}

// ---------------------------------------------------------------------------
// 9. HEIC / HEIF / AVIF (zero-heavy-dependency streaming ISOBMFF `thmb` box extractor)
// ---------------------------------------------------------------------------
fn is_heif_avif_brand(b: &[u8]) -> bool {
    matches!(
        b,
        b"avif"
            | b"avis"
            | b"heic"
            | b"heix"
            | b"hevc"
            | b"hevx"
            | b"heim"
            | b"heis"
            | b"hevm"
            | b"hevs"
            | b"mif1"
            | b"msf1"
    )
}

fn is_heif_avif(head: &[u8]) -> bool {
    if head.len() < 12 || &head[4..8] != b"ftyp" {
        return false;
    }
    if is_heif_avif_brand(&head[8..12]) {
        return true;
    }
    let box_sz = u32::from_be_bytes([head[0], head[1], head[2], head[3]]) as usize;
    let end = box_sz.min(head.len());
    if end >= 20 {
        for chunk in head[16..end].chunks_exact(4) {
            if is_heif_avif_brand(chunk) {
                return true;
            }
        }
    }
    false
}

struct IlocItem {
    item_id: u32,
    construction_method: u8, // 0 = file offset, 1 = idat offset
    base_offset: u64,
    extents: Vec<(u64, u64)>, // (offset, length)
}

fn read_be_var(buf: &[u8], pos: &mut usize, size: u8) -> Option<u64> {
    match size {
        0 => Some(0),
        4 => {
            let b: [u8; 4] = buf.get(*pos..*pos + 4)?.try_into().ok()?;
            *pos += 4;
            Some(u32::from_be_bytes(b) as u64)
        }
        8 => {
            let b: [u8; 8] = buf.get(*pos..*pos + 8)?.try_into().ok()?;
            *pos += 8;
            Some(u64::from_be_bytes(b))
        }
        _ => None,
    }
}

fn decode_embedded_thumb_bytes(
    payload: &[u8],
    fallback_orientation: Option<u16>,
) -> Option<RgbaImage> {
    if payload.len() < 16 || payload.len() > MAX_ISOBMFF_THUMB_BYTES {
        return None;
    }
    if payload.starts_with(&[0xFF, 0xD8]) {
        return decode_jpeg_with_orientation(payload, fallback_orientation);
    }
    if payload.starts_with(&[0x89, b'P', b'N', b'G', 0x0D, 0x0A, 0x1A, 0x0A]) {
        let img = decode_with_image(payload, ImageFormat::Png)?;
        return Some(match fallback_orientation {
            Some(o) => apply_orientation(img, o),
            None => img,
        });
    }
    if is_webp(payload) {
        let (w, h) = parse_webp_dimensions(payload)?;
        if !dims_safe(w, h) || (w as u64) * (h as u64) > MAX_DIRECT_RASTER_PIXELS {
            return None;
        }
        let img = decode_with_image(payload, ImageFormat::WebP)?;
        return Some(match fallback_orientation {
            Some(o) => apply_orientation(img, o),
            None => img,
        });
    }
    None
}

fn extract_tiff_ifd_jpeg_thumb(tiff: &[u8]) -> Option<RgbaImage> {
    if tiff.len() < 16 {
        return None;
    }
    let be = match &tiff[0..4] {
        [b'I', b'I', 0x2A, 0x00] => false,
        [b'M', b'M', 0x00, 0x2A] => true,
        _ => return None,
    };
    let r16 = |off: usize| -> Option<u16> {
        let b: [u8; 2] = tiff.get(off..off + 2)?.try_into().ok()?;
        Some(if be { u16::from_be_bytes(b) } else { u16::from_le_bytes(b) })
    };
    let r32 = |off: usize| -> Option<u32> {
        let b: [u8; 4] = tiff.get(off..off + 4)?.try_into().ok()?;
        Some(if be { u32::from_be_bytes(b) } else { u32::from_le_bytes(b) })
    };
    let orientation = parse_tiff_orientation_from_slice(tiff);
    let mut ifd_off = r32(4)? as usize;
    for _ in 0..8 {
        if ifd_off < 8 || ifd_off + 2 > tiff.len() {
            break;
        }
        let count = (r16(ifd_off)? as usize).min(256);
        let next_pos = ifd_off.checked_add(2)?.checked_add(count.checked_mul(12)?)?;
        if next_pos + 4 > tiff.len() {
            break;
        }
        let mut jpg_off: Option<usize> = None;
        let mut jpg_len: Option<usize> = None;
        for i in 0..count {
            let ent = ifd_off + 2 + i * 12;
            let tag = r16(ent)?;
            let typ = r16(ent + 2)?;
            let val = if typ == 3 { r16(ent + 8)? as usize } else { r32(ent + 8)? as usize };
            match tag {
                0x0201 => jpg_off = Some(val),
                0x0202 => jpg_len = Some(val),
                _ => {}
            }
        }
        if let (Some(off), Some(len)) = (jpg_off, jpg_len) {
            if len >= 128 && len <= MAX_ISOBMFF_THUMB_BYTES {
                if let Some(slice) = tiff.get(off..off.checked_add(len)?) {
                    if let Some(img) = decode_embedded_thumb_bytes(slice, orientation) {
                        return Some(img);
                    }
                }
            }
        }
        let next_ifd = r32(next_pos)? as usize;
        if next_ifd == 0 || next_ifd == ifd_off {
            break;
        }
        ifd_off = next_ifd;
    }
    None
}

fn read_iloc_item_payload<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    idat: &[u8],
    item: &IlocItem,
) -> Option<Vec<u8>> {
    if item.extents.is_empty() || item.extents.len() > 64 {
        return None;
    }
    let mut total_len = 0usize;
    for &(_, len) in &item.extents {
        if len == 0 || len > MAX_ISOBMFF_THUMB_BYTES as u64 {
            return None;
        }
        total_len = total_len.checked_add(len as usize)?;
        if total_len > MAX_ISOBMFF_THUMB_BYTES {
            return None;
        }
    }
    let mut out = Vec::with_capacity(total_len);
    for &(ext_off, ext_len) in &item.extents {
        let abs_off = item.base_offset.checked_add(ext_off)?;
        let len_usize = ext_len as usize;
        match item.construction_method {
            0 => {
                if abs_off.checked_add(ext_len)? > file_len {
                    return None;
                }
                reader.seek(SeekFrom::Start(abs_off)).ok()?;
                let start = out.len();
                out.resize(start + len_usize, 0);
                reader.read_exact(&mut out[start..]).ok()?;
            }
            1 => {
                let start = usize::try_from(abs_off).ok()?;
                let end = start.checked_add(len_usize)?;
                out.extend_from_slice(idat.get(start..end)?);
            }
            _ => return None,
        }
    }
    Some(out)
}

fn parse_isobmff_meta_boxes(
    meta: &[u8],
    primary_id: &mut Option<u32>,
    item_types: &mut Vec<(u32, [u8; 4])>,
    thmb_refs: &mut Vec<(u32, u32)>,
    iloc_items: &mut Vec<IlocItem>,
    idat: &mut Vec<u8>,
    direct_thmb: &mut Option<Vec<u8>>,
) {
    // `meta` is a FullBox: 1 byte version + 3 bytes flags followed by child boxes.
    let mut pos = 4usize;
    let mut boxes_seen = 0usize;
    while pos + 8 <= meta.len() && boxes_seen < 256 {
        boxes_seen += 1;
        let raw_sz = u32::from_be_bytes([meta[pos], meta[pos + 1], meta[pos + 2], meta[pos + 3]]) as u64;
        let bt = [meta[pos + 4], meta[pos + 5], meta[pos + 6], meta[pos + 7]];
        let (box_sz, hdr_len) = if raw_sz == 1 && pos + 16 <= meta.len() {
            let sz64 = u64::from_be_bytes(meta[pos + 8..pos + 16].try_into().unwrap());
            (sz64 as usize, 16usize)
        } else if raw_sz == 0 {
            (meta.len() - pos, 8usize)
        } else {
            (raw_sz as usize, 8usize)
        };
        if box_sz < hdr_len || pos.checked_add(box_sz).map_or(true, |e| e > meta.len()) {
            break;
        }
        let body = &meta[pos + hdr_len..pos + box_sz];
        match &bt {
            b"pitm" if body.len() >= 6 => {
                let ver = body[0];
                if ver == 0 {
                    *primary_id = Some(u16::from_be_bytes([body[4], body[5]]) as u32);
                } else if body.len() >= 8 {
                    *primary_id = Some(u32::from_be_bytes([body[4], body[5], body[6], body[7]]));
                }
            }
            b"iinf" if body.len() >= 6 => {
                let ver = body[0];
                let mut ip = if ver == 0 { 6usize } else { 8usize };
                let mut cnt = 0usize;
                while ip + 8 <= body.len() && cnt < 4096 {
                    cnt += 1;
                    let esz = u32::from_be_bytes([body[ip], body[ip + 1], body[ip + 2], body[ip + 3]]) as usize;
                    if esz < 8 || ip + esz > body.len() {
                        break;
                    }
                    if &body[ip + 4..ip + 8] == b"infe" && esz >= 20 {
                        let ib = &body[ip + 8..ip + esz];
                        let iver = ib[0];
                        if iver == 2 && ib.len() >= 12 {
                            let id = u16::from_be_bytes([ib[4], ib[5]]) as u32;
                            let typ = [ib[8], ib[9], ib[10], ib[11]];
                            item_types.push((id, typ));
                        } else if iver == 3 && ib.len() >= 14 {
                            let id = u32::from_be_bytes([ib[4], ib[5], ib[6], ib[7]]);
                            let typ = [ib[10], ib[11], ib[12], ib[13]];
                            item_types.push((id, typ));
                        }
                    }
                    ip += esz;
                }
            }
            b"iref" if body.len() >= 4 => {
                let ver = body[0];
                let mut rp = 4usize;
                let mut rcnt = 0usize;
                while rp + 8 <= body.len() && rcnt < 1024 {
                    rcnt += 1;
                    let rsz = u32::from_be_bytes([body[rp], body[rp + 1], body[rp + 2], body[rp + 3]]) as usize;
                    if rsz < 8 || rp + rsz > body.len() {
                        break;
                    }
                    if &body[rp + 4..rp + 8] == b"thmb" {
                        let rb = &body[rp + 8..rp + rsz];
                        if ver == 0 && rb.len() >= 4 {
                            let from_id = u16::from_be_bytes([rb[0], rb[1]]) as u32;
                            let ref_count = (u16::from_be_bytes([rb[2], rb[3]]) as usize).min(64);
                            for k in 0..ref_count {
                                let off = 4 + k * 2;
                                if off + 2 > rb.len() {
                                    break;
                                }
                                let to_id = u16::from_be_bytes([rb[off], rb[off + 1]]) as u32;
                                thmb_refs.push((from_id, to_id));
                            }
                        } else if ver >= 1 && rb.len() >= 6 {
                            let from_id = u32::from_be_bytes([rb[0], rb[1], rb[2], rb[3]]);
                            let ref_count = (u16::from_be_bytes([rb[4], rb[5]]) as usize).min(64);
                            for k in 0..ref_count {
                                let off = 6 + k * 4;
                                if off + 4 > rb.len() {
                                    break;
                                }
                                let to_id = u32::from_be_bytes([rb[off], rb[off + 1], rb[off + 2], rb[off + 3]]);
                                thmb_refs.push((from_id, to_id));
                            }
                        }
                    }
                    rp += rsz;
                }
            }
            b"iloc" if body.len() >= 8 => {
                let ver = body[0];
                let off_sz = body[4] >> 4;
                let len_sz = body[4] & 0x0F;
                let base_sz = body[5] >> 4;
                let idx_sz = if ver == 1 || ver == 2 { body[5] & 0x0F } else { 0 };
                let mut lp = 6usize;
                let item_count = if ver < 2 {
                    if lp + 2 > body.len() {
                        0
                    } else {
                        let c = u16::from_be_bytes([body[lp], body[lp + 1]]) as usize;
                        lp += 2;
                        c
                    }
                } else if lp + 4 <= body.len() {
                    let c = u32::from_be_bytes([body[lp], body[lp + 1], body[lp + 2], body[lp + 3]]) as usize;
                    lp += 4;
                    c
                } else {
                    0
                };
                for _ in 0..item_count.min(4096) {
                    let item_id = if ver < 2 {
                        if lp + 2 > body.len() {
                            break;
                        }
                        let v = u16::from_be_bytes([body[lp], body[lp + 1]]) as u32;
                        lp += 2;
                        v
                    } else {
                        if lp + 4 > body.len() {
                            break;
                        }
                        let v = u32::from_be_bytes([body[lp], body[lp + 1], body[lp + 2], body[lp + 3]]);
                        lp += 4;
                        v
                    };
                    let method = if ver == 1 || ver == 2 {
                        if lp + 2 > body.len() {
                            break;
                        }
                        let m = body[lp + 1] & 0x0F;
                        lp += 2;
                        m
                    } else {
                        0
                    };
                    if lp + 2 > body.len() {
                        break;
                    }
                    let _data_ref_idx = u16::from_be_bytes([body[lp], body[lp + 1]]);
                    lp += 2;
                    let Some(base_offset) = read_be_var(body, &mut lp, base_sz) else {
                        break;
                    };
                    if lp + 2 > body.len() {
                        break;
                    }
                    let ext_count = u16::from_be_bytes([body[lp], body[lp + 1]]) as usize;
                    lp += 2;
                    let mut extents = Vec::with_capacity(ext_count.min(64));
                    let mut ok_ext = true;
                    for _ in 0..ext_count.min(64) {
                        if (ver == 1 || ver == 2) && idx_sz > 0 {
                            if read_be_var(body, &mut lp, idx_sz).is_none() {
                                ok_ext = false;
                                break;
                            }
                        }
                        let (Some(eo), Some(el)) =
                            (read_be_var(body, &mut lp, off_sz), read_be_var(body, &mut lp, len_sz))
                        else {
                            ok_ext = false;
                            break;
                        };
                        extents.push((eo, el));
                    }
                    if !ok_ext {
                        break;
                    }
                    iloc_items.push(IlocItem {
                        item_id,
                        construction_method: method,
                        base_offset,
                        extents,
                    });
                }
            }
            b"idat" => {
                if body.len() <= MAX_ISOBMFF_META_BYTES && idat.is_empty() {
                    idat.extend_from_slice(body);
                }
            }
            b"thmb" => {
                if direct_thmb.is_none() && body.len() >= 16 && body.len() <= MAX_ISOBMFF_THUMB_BYTES {
                    *direct_thmb = Some(body.to_vec());
                }
            }
            _ => {}
        }
        pos += box_sz;
    }
}

fn decode_heif_avif_thmb_reader<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
) -> Option<RgbaImage> {
    let mut pos = 0u64;
    let mut meta_buf: Option<Vec<u8>> = None;
    let mut direct_thmb: Option<Vec<u8>> = None;

    for _ in 0..64 {
        if pos + 8 > file_len {
            break;
        }
        reader.seek(SeekFrom::Start(pos)).ok()?;
        let mut hdr = [0u8; 16];
        reader.read_exact(&mut hdr[..8]).ok()?;
        let raw_sz = u32::from_be_bytes([hdr[0], hdr[1], hdr[2], hdr[3]]) as u64;
        let bt = [hdr[4], hdr[5], hdr[6], hdr[7]];
        let (box_sz, hdr_len) = if raw_sz == 1 {
            if pos + 16 > file_len {
                break;
            }
            reader.read_exact(&mut hdr[8..16]).ok()?;
            (u64::from_be_bytes(hdr[8..16].try_into().ok()?), 16u64)
        } else if raw_sz == 0 {
            (file_len - pos, 8u64)
        } else {
            (raw_sz, 8u64)
        };
        if box_sz < hdr_len || pos.checked_add(box_sz)? > file_len {
            break;
        }
        let payload_len = box_sz - hdr_len;
        if &bt == b"meta" && meta_buf.is_none() && payload_len >= 12 && payload_len <= MAX_ISOBMFF_META_BYTES as u64 {
            let mut buf = vec![0u8; payload_len as usize];
            reader.read_exact(&mut buf).ok()?;
            meta_buf = Some(buf);
        } else if &bt == b"thmb" && direct_thmb.is_none() && payload_len >= 16 && payload_len <= MAX_ISOBMFF_THUMB_BYTES as u64 {
            let mut buf = vec![0u8; payload_len as usize];
            reader.read_exact(&mut buf).ok()?;
            direct_thmb = Some(buf);
        }
        pos += box_sz;
    }

    if let Some(meta) = meta_buf {
        let mut primary_id: Option<u32> = None;
        let mut item_types: Vec<(u32, [u8; 4])> = Vec::new();
        let mut thmb_refs: Vec<(u32, u32)> = Vec::new();
        let mut iloc_items: Vec<IlocItem> = Vec::new();
        let mut idat: Vec<u8> = Vec::new();

        parse_isobmff_meta_boxes(
            &meta,
            &mut primary_id,
            &mut item_types,
            &mut thmb_refs,
            &mut iloc_items,
            &mut idat,
            &mut direct_thmb,
        );

        // 1. Standard ISO/IEC 23008-12 `iref` -> `thmb` referenced thumbnail items (preferring primary_id match).
        let mut thmb_ids: Vec<u32> = Vec::new();
        if let Some(pid) = primary_id {
            for &(from_id, to_id) in &thmb_refs {
                if to_id == pid && !thmb_ids.contains(&from_id) {
                    thmb_ids.push(from_id);
                }
            }
        }
        for &(from_id, _) in &thmb_refs {
            if !thmb_ids.contains(&from_id) {
                thmb_ids.push(from_id);
            }
        }
        for tid in thmb_ids {
            if let Some(loc) = iloc_items.iter().find(|it| it.item_id == tid) {
                if let Some(payload) = read_iloc_item_payload(reader, file_len, &idat, loc) {
                    if let Some(img) = decode_embedded_thumb_bytes(&payload, None) {
                        return Some(img);
                    }
                }
            }
        }

        // 2. Embedded EXIF item (`iinf` `Exif`) IFD1 JPEG thumbnail fallback (common in camera/phone HEICs).
        for &(id, typ) in &item_types {
            if &typ != b"Exif" {
                continue;
            }
            if let Some(loc) = iloc_items.iter().find(|it| it.item_id == id) {
                if let Some(payload) = read_iloc_item_payload(reader, file_len, &idat, loc) {
                    if payload.len() > 16 {
                        let tiff_off = u32::from_be_bytes([payload[0], payload[1], payload[2], payload[3]]) as usize;
                        if let Some(tiff) = payload.get(4usize.checked_add(tiff_off)?..) {
                            if let Some(img) = extract_tiff_ifd_jpeg_thumb(tiff) {
                                return Some(img);
                            }
                        }
                    }
                }
            }
        }
    }

    // 3. Direct `thmb` box containing raw JPEG/PNG/WebP bytes.
    if let Some(raw) = direct_thmb {
        if let Some(img) = decode_embedded_thumb_bytes(&raw, None) {
            return Some(img);
        }
    }
    None
}

/// Convenience wrapper for `BufReader<File>` callers to avoid unnecessary small syscalls.
pub fn decode_thumbnail_file_premul_bgra(
    file: std::fs::File,
    max_side: u32,
) -> Option<DecodedThumbnail> {
    decode_thumbnail_reader_premul_bgra(BufReader::with_capacity(64 * 1024, file), max_side)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;
    use std::path::PathBuf;

    fn repo_file(rel: &str) -> PathBuf {
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("..").join("..").join(rel)
    }

    fn make_minimal_jpeg(w: u32, h: u32, rgb: [u8; 3]) -> Vec<u8> {
        let mut img = image::RgbImage::new(w, h);
        for px in img.pixels_mut() {
            *px = image::Rgb(rgb);
        }
        let mut out = Cursor::new(Vec::new());
        img.write_to(&mut out, ImageFormat::Jpeg).unwrap();
        out.into_inner()
    }

    fn make_minimal_png(w: u32, h: u32, rgba: [u8; 4]) -> Vec<u8> {
        let mut img = RgbaImage::new(w, h);
        for px in img.pixels_mut() {
            *px = image::Rgba(rgba);
        }
        let mut out = Cursor::new(Vec::new());
        img.write_to(&mut out, ImageFormat::Png).unwrap();
        out.into_inner()
    }

    /// Seekable virtual sparse stream that can simulate >64 MiB (e.g. 128 MiB) files
    /// using only a few KB of memory by storing placed byte chunks on top of zeros.
    struct SparseStream {
        len: u64,
        pos: u64,
        chunks: Vec<(u64, Vec<u8>)>,
    }

    impl SparseStream {
        fn new(len: u64) -> Self {
            Self { len, pos: 0, chunks: Vec::new() }
        }
        fn put(&mut self, offset: u64, data: Vec<u8>) {
            self.chunks.push((offset, data));
        }
    }

    impl Read for SparseStream {
        fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
            if self.pos >= self.len {
                return Ok(0);
            }
            let avail = (self.len - self.pos).min(buf.len() as u64) as usize;
            buf[..avail].fill(0);
            let r_start = self.pos;
            let r_end = self.pos + avail as u64;
            for (c_off, c_data) in &self.chunks {
                let c_end = *c_off + c_data.len() as u64;
                let lo = r_start.max(*c_off);
                let hi = r_end.min(c_end);
                if lo < hi {
                    let dst_lo = (lo - r_start) as usize;
                    let src_lo = (lo - *c_off) as usize;
                    let n = (hi - lo) as usize;
                    buf[dst_lo..dst_lo + n].copy_from_slice(&c_data[src_lo..src_lo + n]);
                }
            }
            self.pos += avail as u64;
            Ok(avail)
        }
    }

    impl Seek for SparseStream {
        fn seek(&mut self, pos: SeekFrom) -> std::io::Result<u64> {
            let next = match pos {
                SeekFrom::Start(n) => n as i128,
                SeekFrom::Current(d) => self.pos as i128 + d as i128,
                SeekFrom::End(d) => self.len as i128 + d as i128,
            };
            if next < 0 {
                return Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, "neg seek"));
            }
            self.pos = next as u64;
            Ok(self.pos)
        }
    }

    #[test]
    fn test_decode_all_8_supported_formats() {
        let cases = [
            "testdata/compat/01_layered_rgba.psd",
            "testdata/compat/02_cmyk_16bit.psd",
            "testdata/compat/17_exr_preview.exr",
            "testdata/samples/13_hdr_carrots_aswf.exr",
            "testdata/samples/14_beach_mountain.dds",
            "testdata/samples/15_salt_lake_peaks_rle.tga",
            "testdata/samples/17_fog_mountain_forest.qoi",
            "testdata/samples/18_mailboxes_krita_doc.kra",
            "testdata/samples/06_bird_wing_skeleton.svg",
            "testdata/samples/12_forest_clearing_aerial.jxl",
            "testdata/compat/18_small_vardct.jxl",
        ];
        for rel in cases {
            let p = repo_file(rel);
            let data = std::fs::read(&p).unwrap_or_else(|e| panic!("read {}: {}", p.display(), e));
            let res = decode_thumbnail_premul_bgra_with_alpha(&data, 256)
                .unwrap_or_else(|| panic!("decode_thumbnail_premul_bgra failed for {}", rel));
            println!(
                "{rel}: thumb={}x{} opaque={} ({} bytes)",
                res.width,
                res.height,
                res.opaque,
                res.bgra.len()
            );
            assert!(res.width > 0 && res.height > 0 && res.width.max(res.height) <= 256);
            assert_eq!(res.bgra.len(), (res.width as usize) * (res.height as usize) * 4);
            if rel.ends_with("13_hdr_carrots_aswf.exr") {
                let non_zero_alpha = res.bgra.chunks_exact(4).filter(|p| p[3] > 0).count();
                let visible_rgb = res
                    .bgra
                    .chunks_exact(4)
                    .filter(|p| p[0] > 20 || p[1] > 20 || p[2] > 20)
                    .count();
                assert!(non_zero_alpha > 0 && visible_rgb > 100, "EXR carrots rendered blank/too dark");
            }
        }
    }

    #[test]
    fn test_decode_all_9_camera_raw_samples() {
        let raws = [
            "testdata/samples/20_canon_eos_1000d.cr2",
            "testdata/samples/21_canon_eos_r6.cr3",
            "testdata/samples/22_nikon_d3.nef",
            "testdata/samples/23_sony_alpha_a200.arw",
            "testdata/samples/24_apple_iphone_se.dng",
            "testdata/samples/25_fujifilm_finepix_s5200.raf",
            "testdata/samples/26_olympus_e510.orf",
            "testdata/samples/27_panasonic_lumix_lx7.rw2",
            "testdata/samples/28_pentax_k200d.pef",
        ];
        for rel in raws {
            let p = repo_file(rel);
            let f = std::fs::File::open(&p).unwrap_or_else(|e| panic!("open {}: {}", p.display(), e));
            let res = decode_thumbnail_file_premul_bgra(f, 256)
                .unwrap_or_else(|| panic!("RAW preview extraction failed for {}", rel));
            println!("{rel}: raw_thumb={}x{} opaque={}", res.width, res.height, res.opaque);
            assert!(res.width > 0 && res.height > 0 && res.width.max(res.height) <= 256);
            assert!(res.opaque, "RAW JPEG preview should be opaque");
        }
    }

    #[test]
    fn test_malformed_inputs_never_panic() {
        let dir = repo_file("testdata/compat/malformed");
        let entries = std::fs::read_dir(&dir).expect("read malformed dir");
        for ent in entries.flatten() {
            let p = ent.path();
            if p.is_file() {
                let data = std::fs::read(&p).unwrap();
                let res = decode_thumbnail_premul_bgra(&data, 256);
                assert!(res.is_none(), "expected None for malformed {}", p.display());
            }
        }
        // Synthetic malformed RAW/PSD/EXR/DDS/SVG edge cases
        let fuzz: &[&[u8]] = &[
            b"",
            b"8BPS\x00\x01",
            b"\x76\x2f\x31\x01\x02\x00\x00\x00",
            b"DDS \x7C\x00\x00\x00",
            b"FUJIFILMCCD-RAW truncated",
            b"\x00\x00\x00\x18ftypcrx \x00\x00\x00\x00",
            b"II*\x00\xFF\xFF\xFF\xFF",
            b"<!-- not svg -->",
            b"qoif\xFF\xFF\xFF\xFF\xFF\xFF\xFF\xFF\x04\x00",
        ];
        for sample in fuzz {
            assert!(decode_thumbnail_premul_bgra(sample, 256).is_none());
        }
    }

    #[test]
    fn test_streaming_over_64mib_sparse_psd_exr_dds_kra() {
        // 1. > 64 MiB (128 MiB) PSD with 8BIM 1036 JPEG preview
        let jpg = make_minimal_jpeg(64, 48, [220, 40, 30]);
        let mut psd_hdr = Vec::new();
        psd_hdr.extend_from_slice(b"8BPS");
        psd_hdr.extend_from_slice(&1u16.to_be_bytes()); // v1
        psd_hdr.extend_from_slice(&[0u8; 6]);
        psd_hdr.extend_from_slice(&3u16.to_be_bytes()); // 3 ch
        psd_hdr.extend_from_slice(&8000u32.to_be_bytes()); // height
        psd_hdr.extend_from_slice(&8000u32.to_be_bytes()); // width
        psd_hdr.extend_from_slice(&8u16.to_be_bytes()); // depth
        psd_hdr.extend_from_slice(&3u16.to_be_bytes()); // RGB
        psd_hdr.extend_from_slice(&0u32.to_be_bytes()); // color mode data len
        let mut res_block = Vec::new();
        res_block.extend_from_slice(b"8BIM");
        res_block.extend_from_slice(&1036u16.to_be_bytes());
        res_block.extend_from_slice(&[0u8, 0u8]); // empty name padded to even
        let payload_len = 28 + jpg.len();
        res_block.extend_from_slice(&(payload_len as u32).to_be_bytes());
        res_block.extend_from_slice(&1u32.to_be_bytes()); // kJpegRGB
        res_block.extend_from_slice(&[0u8; 24]);
        res_block.extend_from_slice(&jpg);
        if payload_len & 1 != 0 {
            res_block.push(0);
        }
        psd_hdr.extend_from_slice(&(res_block.len() as u32).to_be_bytes());
        psd_hdr.extend_from_slice(&res_block);
        let mut s_psd = SparseStream::new(128 * 1024 * 1024);
        s_psd.put(0, psd_hdr);
        let psd_thumb = decode_thumbnail_reader_premul_bgra(s_psd, 256).expect("128 MiB PSD failed");
        assert_eq!((psd_thumb.width, psd_thumb.height), (64, 48));
        assert!(psd_thumb.opaque);

        // 2. > 64 MiB (128 MiB) EXR with header `preview`
        let mut exr_hdr = Vec::new();
        exr_hdr.extend_from_slice(&[0x76, 0x2f, 0x31, 0x01]);
        exr_hdr.extend_from_slice(&2u32.to_le_bytes()); // version 2, single-part
        exr_hdr.extend_from_slice(b"preview\0preview\0");
        let (pw, ph) = (16u32, 12u32);
        let p_sz = 8 + pw * ph * 4;
        exr_hdr.extend_from_slice(&p_sz.to_le_bytes());
        exr_hdr.extend_from_slice(&pw.to_le_bytes());
        exr_hdr.extend_from_slice(&ph.to_le_bytes());
        for _ in 0..(pw * ph) {
            exr_hdr.extend_from_slice(&[20, 180, 90, 255]);
        }
        exr_hdr.push(0); // end of header
        let mut s_exr = SparseStream::new(128 * 1024 * 1024);
        s_exr.put(0, exr_hdr);
        let exr_thumb = decode_thumbnail_reader_premul_bgra(s_exr, 256).expect("128 MiB EXR preview failed");
        assert_eq!((exr_thumb.width, exr_thumb.height), (16, 12));
        assert!(exr_thumb.opaque);

        // 3. > 64 MiB (342 MiB) mipmapped RGBA8 DDS: mip0=8192x8192 (256 MiB), seek straight to mip5=256x256
        let mut dds_hdr = Vec::new();
        dds_hdr.extend_from_slice(b"DDS ");
        let h = DdsHeader::new_dxgi(
            8192,
            8192,
            None,
            DxgiFormat::R8G8B8A8_UNorm,
            Some(6), // 8192, 4096, 2048, 1024, 512, 256
            Some(1),
            None,
        )
        .unwrap();
        let h10 = DdsHeader10::new(
            DxgiFormat::R8G8B8A8_UNorm,
            false,
            ddsfile::D3D10ResourceDimension::Texture2D,
            1,
            AlphaMode::Opaque,
        );
        h.write(&mut dds_hdr).unwrap();
        h10.write(&mut dds_hdr).unwrap();
        assert_eq!(dds_hdr.len(), 148);
        // Offset of mip5 (256x256): sum of 8192^2 + 4096^2 + 2048^2 + 1024^2 + 512^2 times 4
        let mip5_off: u64 = 148
            + (8192u64 * 8192 + 4096 * 4096 + 2048 * 2048 + 1024 * 1024 + 512 * 512) * 4;
        let mip5_sz = 256usize * 256 * 4;
        let mut mip5 = vec![0u8; mip5_sz];
        for px in mip5.chunks_exact_mut(4) {
            px[0] = 30;
            px[1] = 120;
            px[2] = 240;
            px[3] = 255;
        }
        let mut s_dds = SparseStream::new(mip5_off + mip5_sz as u64);
        s_dds.put(0, dds_hdr);
        s_dds.put(mip5_off, mip5);
        let dds_thumb = decode_thumbnail_reader_premul_bgra(s_dds, 256).expect("342 MiB DDS mip seek failed");
        assert_eq!((dds_thumb.width, dds_thumb.height), (256, 256));
        assert!(dds_thumb.opaque);
        assert_eq!(&dds_thumb.bgra[0..4], &[240, 120, 30, 255]); // BGRA

        // 4. > 64 MiB (80 MiB) KRA (ZIP) where `preview.png` sits after a huge sparse file
        let png = make_minimal_png(32, 24, [10, 200, 50, 255]);
        let tmp_kra = std::env::temp_dir().join(format!("aicsiy_big_kra_{}.kra", std::process::id()));
        {
            let f = std::fs::File::create(&tmp_kra).unwrap();
            let mut zw = zip::ZipWriter::new(f);
            let opts = zip::write::SimpleFileOptions::default()
                .compression_method(zip::CompressionMethod::Stored);
            zw.start_file("big_layer.bin", opts).unwrap();
            let zero_mb = vec![0u8; 1024 * 1024];
            for _ in 0..70 {
                zw.write_all(&zero_mb).unwrap();
            }
            zw.start_file("preview.png", opts).unwrap();
            zw.write_all(&png).unwrap();
            zw.finish().unwrap();
        }
        let kra_len = std::fs::metadata(&tmp_kra).unwrap().len();
        assert!(kra_len > 64 * 1024 * 1024);
        let kra_file = std::fs::File::open(&tmp_kra).unwrap();
        let kra_thumb = decode_thumbnail_file_premul_bgra(kra_file, 256).expect("70 MiB KRA failed");
        let _ = std::fs::remove_file(&tmp_kra);
        assert_eq!((kra_thumb.width, kra_thumb.height), (32, 24));
        assert!(kra_thumb.opaque);
    }

    #[test]
    fn test_svg_text_long_comment_and_upscale() {
        // 1. Long >512B XML comment + <text> element + small 24x24 icon upscaling to 256x256
        let comment = "x".repeat(1200);
        let svg = format!(
            "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- {comment} -->\n\
             <svg xmlns=\"http://www.w3.org/2000/svg\" width=\"24\" height=\"24\" viewBox=\"0 0 24 24\">\
             <text x=\"2\" y=\"18\" font-size=\"16\" font-family=\"Arial, sans-serif\" fill=\"#FF0000\">A</text>\
             </svg>"
        );
        assert!(looks_like_svg(svg.as_bytes()), "SVG with >512B comment must be detected");
        let res = decode_thumbnail_premul_bgra_with_alpha(svg.as_bytes(), 256)
            .expect("SVG text decode failed");
        assert_eq!((res.width, res.height), (256, 256), "24x24 SVG icon must upscale to 256x256");
        assert!(!res.opaque, "transparent SVG icon must report opaque=false");
        // Verify <text> actually rendered red pixels (BGRA: R at byte 2)!
        let red_pixels = res
            .bgra
            .chunks_exact(4)
            .filter(|px| px[3] > 128 && px[2] > 128 && px[0] < 32)
            .count();
        assert!(red_pixels > 50, "expected <text> glyph to render visible red pixels, got {red_pixels}");

        // 2. Opaque SVG background -> opaque=true
        let opaque_svg = b"<svg xmlns='http://www.w3.org/2000/svg' width='32' height='32'><rect width='32' height='32' fill='#112233'/></svg>";
        let res2 = decode_thumbnail_premul_bgra_with_alpha(opaque_svg, 128).unwrap();
        assert_eq!((res2.width, res2.height), (128, 128));
        assert!(res2.opaque, "solid opaque SVG must report opaque=true");
    }

    #[test]
    fn test_premul_before_resize_avoids_black_halo() {
        // Construct a 4x4 TGA where left 2 cols are opaque red (255,0,0,255)
        // and right 2 cols are transparent black (0,0,0,0).
        // When downscaled to 2x2:
        // - Correct premul-before-resize: boundary mixes (255,0,0,255) and (0,0,0,0) -> (128,0,0,128) -> straight R = 255!
        // - Also test transparent white (255,255,255,0) adjacent to opaque red (255,0,0,255):
        //   Wrong straight-resize mixes RGB=(255,128,128) then premul -> G=64, B=64 (white halo!).
        //   Correct premul-before-resize zeroes transparent RGB to (0,0,0,0) FIRST -> G=0, B=0!
        let mut img = RgbaImage::new(8, 8);
        for y in 0..8 {
            for x in 0..8 {
                let px = if x < 4 {
                    image::Rgba([255, 0, 0, 255])
                } else {
                    image::Rgba([255, 255, 255, 0]) // transparent white!
                };
                img.put_pixel(x, y, px);
            }
        }
        let mut qoi_bytes = Cursor::new(Vec::new());
        img.write_to(&mut qoi_bytes, ImageFormat::Qoi).unwrap();
        let thumb = decode_thumbnail_premul_bgra_with_alpha(&qoi_bytes.into_inner(), 3)
            .expect("QOI alpha decode failed");
        assert!(!thumb.opaque);
        // No pixel should have leaked green or blue from transparent white pixels!
        for px in thumb.bgra.chunks_exact(4) {
            assert_eq!(px[0], 0, "blue halo leaked from transparent pixels: {:?}", px);
            assert_eq!(px[1], 0, "green halo leaked from transparent pixels: {:?}", px);
            assert!(px[2] <= px[3], "premul invariant violated: {:?}", px);
        }
    }

    #[test]
    fn test_dds_bc7_and_bc6h_and_float() {
        // 1. BC7 Mode 6 (1 subset, 7-bit RGBA + 1 P-bit = exact 8-bit endpoints, 4-bit indices).
        // Encode solid color (R=200, G=100, B=50, A=180) with e0 = e1 = (200, 100, 50, 180) (all even -> P-bit 0).
        let mut bits: u128 = 0;
        let mut pos = 0u32;
        let mut push = |val: u32, n: u32| {
            bits |= ((val as u128) & ((1u128 << n) - 1)) << pos;
            pos += n;
        };
        push(1 << 6, 7); // Mode 6: bits 0..6 = 0000001 -> trailing_zeros = 6
        push(200 >> 1, 7); push(200 >> 1, 7); // R0, R1
        push(100 >> 1, 7); push(100 >> 1, 7); // G0, G1
        push(50 >> 1, 7);  push(50 >> 1, 7);  // B0, B1
        push(180 >> 1, 7); push(180 >> 1, 7); // A0, A1
        push(0, 1); push(0, 1); // P0, P1
        assert_eq!(pos, 65);
        // Remaining 63 index bits = 0 (all pixels pick e0)
        let block = bits.to_le_bytes();
        let mut dds_bc7 = Vec::new();
        dds_bc7.extend_from_slice(b"DDS ");
        DdsHeader::new_dxgi(4, 4, None, DxgiFormat::BC7_UNorm, Some(1), Some(1), None)
            .unwrap()
            .write(&mut dds_bc7)
            .unwrap();
        DdsHeader10::new(
            DxgiFormat::BC7_UNorm,
            false,
            ddsfile::D3D10ResourceDimension::Texture2D,
            1,
            AlphaMode::Straight,
        )
        .write(&mut dds_bc7)
        .unwrap();
        dds_bc7.extend_from_slice(&block);

        let t7 = decode_thumbnail_premul_bgra_with_alpha(&dds_bc7, 64).expect("BC7 decode failed");
        assert_eq!((t7.width, t7.height), (4, 4));
        assert!(!t7.opaque);
        // Straight (200, 100, 50, 180) -> premul BGRA: B=35, G=71, R=141, A=180
        let px = &t7.bgra[0..4];
        assert_eq!(px[3], 180);
        assert!((px[2] as i32 - 141).abs() <= 1, "BC7 R mismatch: {:?}", px);
        assert!((px[1] as i32 - 71).abs() <= 1, "BC7 G mismatch: {:?}", px);
        assert!((px[0] as i32 - 35).abs() <= 1, "BC7 B mismatch: {:?}", px);

        // 2. BC6H UF16 Mode 10 (0x03: 1 region, non-transformed 10-bit endpoints)
        // Encode bright warm HDR color: R=0x200 (~1.0), G=0x100 (~0.06), B=0x080
        let mut bc6_bits: u128 = 0x03; // Mode 10 (5 bits: 00011)
        let rw = 0x1E0u128; // ~1.0 linear
        let gw = 0x1E0u128;
        let bw = 0x1E0u128;
        bc6_bits |= rw << 5;
        bc6_bits |= gw << 15;
        bc6_bits |= bw << 25;
        bc6_bits |= rw << 35;
        bc6_bits |= gw << 45;
        bc6_bits |= bw << 55;
        let mut dds_bc6 = Vec::new();
        dds_bc6.extend_from_slice(b"DDS ");
        DdsHeader::new_dxgi(4, 4, None, DxgiFormat::BC6H_UF16, Some(1), Some(1), None)
            .unwrap()
            .write(&mut dds_bc6)
            .unwrap();
        DdsHeader10::new(
            DxgiFormat::BC6H_UF16,
            false,
            ddsfile::D3D10ResourceDimension::Texture2D,
            1,
            AlphaMode::Opaque,
        )
        .write(&mut dds_bc6)
        .unwrap();
        dds_bc6.extend_from_slice(&bc6_bits.to_le_bytes());

        let t6 = decode_thumbnail_premul_bgra_with_alpha(&dds_bc6, 64).expect("BC6H decode failed");
        assert_eq!((t6.width, t6.height), (4, 4));
        assert!(t6.opaque);
        assert!(t6.bgra[0] > 100 && t6.bgra[0] == t6.bgra[1] && t6.bgra[1] == t6.bgra[2]);

        // 3. R32G32B32A32_Float DDS
        let mut dds_f32 = Vec::new();
        dds_f32.extend_from_slice(b"DDS ");
        DdsHeader::new_dxgi(2, 2, None, DxgiFormat::R32G32B32A32_Float, Some(1), Some(1), None)
            .unwrap()
            .write(&mut dds_f32)
            .unwrap();
        DdsHeader10::new(
            DxgiFormat::R32G32B32A32_Float,
            false,
            ddsfile::D3D10ResourceDimension::Texture2D,
            1,
            AlphaMode::Opaque,
        )
        .write(&mut dds_f32)
        .unwrap();
        for _ in 0..4 {
            for c in [1.0f32, 0.2f32, 0.05f32, 1.0f32] {
                dds_f32.extend_from_slice(&c.to_le_bytes());
            }
        }
        let tf32 = decode_thumbnail_premul_bgra_with_alpha(&dds_f32, 64).expect("F32 DDS failed");
        assert!(tf32.opaque);
        assert!(tf32.bgra[2] > tf32.bgra[1] && tf32.bgra[1] > tf32.bgra[0]); // R > G > B in BGRA
    }

    #[test]
    fn test_exr_tonemap_preserves_dark_bright_and_hue() {
        // Dark night scene (linear 0.015) stays dark (NOT lifted to mid-gray!)
        let dark = tonemap_hdr_rgb_to_srgb(0.015, 0.015, 0.015);
        assert!(dark[0] < 50, "dark scene should stay dark, got {:?}", dark);

        // Bright white studio (linear 1.5) stays bright white (NOT crushed to mid-gray!)
        let bright = tonemap_hdr_rgb_to_srgb(1.5, 1.5, 1.5);
        assert!(bright[0] > 220, "bright white should stay bright, got {:?}", bright);

        // Saturated HDR orange (linear 4.0, 1.0, 0.1) preserves R > G > B ordering without yellow shift
        let orange = tonemap_hdr_rgb_to_srgb(4.0, 1.0, 0.1);
        assert!(orange[0] > orange[1] && orange[1] > orange[2], "hue distorted: {:?}", orange);
    }

    #[test]
    fn test_psd_zip_compressed_composite_fallback() {
        use flate2::write::ZlibEncoder;
        use flate2::Compression;

        // Build a minimal 8x8 RGB 8-bit PSD with NO 8BIM preview and compression = 3 (ZIP + prediction)
        let (w, h) = (8usize, 8usize);
        let mut raw_planes = Vec::with_capacity(w * h * 3);
        let target_rgb = [210u8, 80u8, 40u8];
        for &val in &target_rgb {
            for _y in 0..h {
                // Horizontal delta prediction: first pixel = val, subsequent deltas = 0
                raw_planes.push(val);
                for _x in 1..w {
                    raw_planes.push(0);
                }
            }
        }
        let mut enc = ZlibEncoder::new(Vec::new(), Compression::default());
        enc.write_all(&raw_planes).unwrap();
        let compressed = enc.finish().unwrap();

        let mut psd = Vec::new();
        psd.extend_from_slice(b"8BPS");
        psd.extend_from_slice(&1u16.to_be_bytes());
        psd.extend_from_slice(&[0u8; 6]);
        psd.extend_from_slice(&3u16.to_be_bytes()); // 3 channels
        psd.extend_from_slice(&(h as u32).to_be_bytes());
        psd.extend_from_slice(&(w as u32).to_be_bytes());
        psd.extend_from_slice(&8u16.to_be_bytes()); // 8-bit
        psd.extend_from_slice(&3u16.to_be_bytes()); // RGB
        psd.extend_from_slice(&0u32.to_be_bytes()); // color mode len
        psd.extend_from_slice(&0u32.to_be_bytes()); // image resources len (no 8BIM preview)
        psd.extend_from_slice(&0u32.to_be_bytes()); // layer/mask len
        psd.extend_from_slice(&3u16.to_be_bytes()); // compression = 3 (ZIP with prediction)
        psd.extend_from_slice(&compressed);

        let res = decode_thumbnail_premul_bgra_with_alpha(&psd, 64).expect("PSD ZIP+pred failed");
        assert_eq!((res.width, res.height), (8, 8));
        assert!(res.opaque);
        assert_eq!(&res.bgra[0..4], &[40, 80, 210, 255]); // BGRA

        // Also test compression = 2 (ZIP without prediction) with alpha (layerCount = -1)
        let mut raw_rgba = Vec::with_capacity(w * h * 4);
        for &val in &[100u8, 150u8, 200u8, 128u8] {
            raw_rgba.resize(raw_rgba.len() + w * h, val);
        }
        let mut enc2 = ZlibEncoder::new(Vec::new(), Compression::default());
        enc2.write_all(&raw_rgba).unwrap();
        let comp2 = enc2.finish().unwrap();

        let mut psd2 = Vec::new();
        psd2.extend_from_slice(b"8BPS");
        psd2.extend_from_slice(&1u16.to_be_bytes());
        psd2.extend_from_slice(&[0u8; 6]);
        psd2.extend_from_slice(&4u16.to_be_bytes()); // 4 channels (RGBA)
        psd2.extend_from_slice(&(h as u32).to_be_bytes());
        psd2.extend_from_slice(&(w as u32).to_be_bytes());
        psd2.extend_from_slice(&8u16.to_be_bytes());
        psd2.extend_from_slice(&3u16.to_be_bytes()); // RGB
        psd2.extend_from_slice(&0u32.to_be_bytes()); // color mode len
        psd2.extend_from_slice(&0u32.to_be_bytes()); // image resources len
        // Layer & Mask Info with layerCount = -1 (signals composite alpha)
        psd2.extend_from_slice(&6u32.to_be_bytes()); // lm_len
        psd2.extend_from_slice(&2u32.to_be_bytes()); // li_len
        psd2.extend_from_slice(&(-1i16).to_be_bytes()); // layerCount < 0
        psd2.extend_from_slice(&2u16.to_be_bytes()); // compression = 2 (ZIP raw)
        psd2.extend_from_slice(&comp2);

        let res2 = decode_thumbnail_premul_bgra_with_alpha(&psd2, 64).expect("PSD ZIP+alpha failed");
        assert_eq!((res2.width, res2.height), (8, 8));
        assert!(!res2.opaque, "composite alpha PSD must report opaque=false");
        assert_eq!(res2.bgra[3], 128);
    }

    #[test]
    fn test_exr_streaming_downsample_and_raw_over_64mib() {
        // 1. Real 512x512 EXR without `preview` attribute -> streaming downsampled to 64x64
        let mut exr_bytes = Cursor::new(Vec::new());
        {
            use exr::prelude::*;
            let img = Image::from_channels(
                (512, 512),
                SpecificChannels::rgb(|Vec2(x, _y)| {
                    if x < 256 {
                        (0.015f32, 0.015f32, 0.015f32) // dark half
                    } else {
                        (2.5f32, 0.7f32, 0.1f32) // bright orange half
                    }
                }),
            );
            img.write().to_buffered(&mut exr_bytes).unwrap();
        }
        let exr_data = exr_bytes.into_inner();
        let exr_thumb = decode_thumbnail_premul_bgra_with_alpha(&exr_data, 64)
            .expect("EXR streaming downsample failed");
        assert_eq!((exr_thumb.width, exr_thumb.height), (64, 64));
        assert!(exr_thumb.opaque);
        // Sample dark left side (x=10, y=32) and bright orange right side (x=54, y=32) in BGRA
        let left = &exr_thumb.bgra[(32 * 64 + 10) * 4..(32 * 64 + 10) * 4 + 4];
        let right = &exr_thumb.bgra[(32 * 64 + 54) * 4..(32 * 64 + 54) * 4 + 4];
        assert!(left[2] < 50 && left[1] < 50 && left[0] < 50, "dark EXR side lifted: {:?}", left);
        assert!(right[2] > 180 && right[2] > right[1] && right[1] > right[0], "orange EXR side wrong: {:?}", right);

        // 2. > 64 MiB (100 MiB) sparse Fujifilm RAF with embedded JPEG at offset 96 MiB
        let jpg = make_minimal_jpeg(48, 32, [60, 200, 120]);
        let jpg_off: u32 = 96 * 1024 * 1024;
        let mut raf_hdr = vec![0u8; 92];
        raf_hdr[..15].copy_from_slice(b"FUJIFILMCCD-RAW");
        raf_hdr[84..88].copy_from_slice(&jpg_off.to_be_bytes());
        raf_hdr[88..92].copy_from_slice(&(jpg.len() as u32).to_be_bytes());
        let mut s_raf = SparseStream::new(100 * 1024 * 1024);
        s_raf.put(0, raf_hdr);
        s_raf.put(jpg_off as u64, jpg);
        let raf_thumb = decode_thumbnail_reader_premul_bgra(s_raf, 256).expect("100 MiB RAF failed");
        assert_eq!((raf_thumb.width, raf_thumb.height), (48, 32));
        assert!(raf_thumb.opaque);

        // 3. JXL HDR fallback transfer-function helpers sanity
        assert!(pq_to_linear_nits(0.5) > pq_to_linear_nits(0.2));
        assert!(hlg_to_linear(0.75) > hlg_to_linear(0.25));
        assert!(srgb_u8_from_linear(0.18) >= 115 && srgb_u8_from_linear(0.18) <= 122);
    }

    #[test]
    fn test_bc7_bc6h_multisubset_and_f16_dds() {
        // 1. BC7 Mode 1 (2 subsets, partition 0 = left 2 cols subset 0 / right 2 cols subset 1, shared P-bit)
        let mut bits: u128 = 0;
        let mut pos = 0u32;
        let mut push = |val: u32, n: u32| {
            bits |= ((val as u128) & ((1u128 << n) - 1)) << pos;
            pos += n;
        };
        push(0b10, 2); // Mode 1
        push(0, 6); // partition 0: 0xCCCC -> cols 0,1 = subset 0; cols 2,3 = subset 1
        // 4 endpoints (e0,e1 for subset 0 = red; e2,e3 for subset 1 = blue), 6-bit CB
        push(63, 6); push(63, 6); push(0, 6);  push(0, 6);  // R: s0=max, s1=0
        push(0, 6);  push(0, 6);  push(0, 6);  push(0, 6);  // G: 0
        push(0, 6);  push(0, 6);  push(63, 6); push(63, 6); // B: s0=0, s1=max
        push(1, 1); push(1, 1); // shared P-bits for s0, s1
        assert_eq!(pos, 82);
        let mut blk = [[0u8; 4]; 16];
        decode_bc7_block(&bits.to_le_bytes(), &mut blk);
        // Pixel (0,0) = subset 0 -> pure red; pixel (2,0) = subset 1 -> pure blue
        assert_eq!(blk[0], [255, 2, 2, 255]); // 6-bit 0 + pbit 1 -> 7-bit 1 -> 8-bit 2
        assert_eq!(blk[2], [2, 2, 255, 255]);

        // 2. BC6H SF16 Mode 10 (signed non-transformed: 0x0F8 ~= 1.0 linear in 10-bit SF16, negative clipped to 0)
        let mut sf_bits: u128 = 0x03; // Mode 10
        let pos_val = 0x0F8u128; // ~1.0 linear in 10-bit SF16 (f16 ~0x3C00)
        let neg_val = 0x3F0u128; // negative 10-bit signed (-16)
        sf_bits |= pos_val << 5;  // RW ~= 1.0
        sf_bits |= neg_val << 15; // GW < 0 (clamps to 0 in tonemap)
        sf_bits |= neg_val << 25; // BW < 0
        sf_bits |= pos_val << 35; // RX
        sf_bits |= neg_val << 45; // GX
        sf_bits |= neg_val << 55; // BX
        decode_bc6h_sf16_block(&sf_bits.to_le_bytes(), &mut blk);
        assert!(
            blk[0][0] > 180 && blk[0][1] < 40 && blk[0][2] < 40 && blk[0][3] == 255,
            "unexpected SF16 pixel: {:?}",
            blk[0]
        );

        // 3. R16G16B16A16_Float DDS (IEEE 754 f16: 1.0 = 0x3C00, 0.0 = 0x0000, 0.5 = 0x3800)
        let mut dds_f16 = Vec::new();
        dds_f16.extend_from_slice(b"DDS ");
        DdsHeader::new_dxgi(2, 2, None, DxgiFormat::R16G16B16A16_Float, Some(1), Some(1), None)
            .unwrap()
            .write(&mut dds_f16)
            .unwrap();
        DdsHeader10::new(
            DxgiFormat::R16G16B16A16_Float,
            false,
            ddsfile::D3D10ResourceDimension::Texture2D,
            1,
            AlphaMode::Straight,
        )
        .write(&mut dds_f16)
        .unwrap();
        for _ in 0..4 {
            for h in [0x3C00u16, 0x0000u16, 0x0000u16, 0x3800u16] {
                dds_f16.extend_from_slice(&h.to_le_bytes());
            }
        }
        let tf16 = decode_thumbnail_premul_bgra_with_alpha(&dds_f16, 64).expect("F16 DDS failed");
        assert!(!tf16.opaque);
        assert_eq!(tf16.bgra[3], 128);
        assert!(tf16.bgra[2] > 80 && tf16.bgra[1] == 0 && tf16.bgra[0] == 0);
    }

    fn make_isobmff_box(typ: &[u8; 4], body: &[u8]) -> Vec<u8> {
        let mut out = Vec::with_capacity(8 + body.len());
        out.extend_from_slice(&((8 + body.len()) as u32).to_be_bytes());
        out.extend_from_slice(typ);
        out.extend_from_slice(body);
        out
    }

    #[test]
    fn test_decode_webp_samples_and_bomb_guard() {
        let cases = [
            ("testdata/samples/03_clouds_ocean_drone.webp", true),
            ("testdata/compat/16_alpha_transparent.webp", false),
            ("testdata/compat/11_animated_vp8x.webp", false),
        ];
        for (rel, expect_opaque) in cases {
            let p = repo_file(rel);
            let f = std::fs::File::open(&p).unwrap_or_else(|e| panic!("open {}: {}", p.display(), e));
            let res = decode_thumbnail_file_premul_bgra(f, 256)
                .unwrap_or_else(|| panic!("WebP decode failed for {}", rel));
            assert!(res.width > 0 && res.height > 0 && res.width.max(res.height) <= 256);
            assert_eq!(res.bgra.len(), (res.width as usize) * (res.height as usize) * 4);
            if expect_opaque {
                assert!(res.opaque, "expected opaque WebP for {}", rel);
            }
        }
        // Synthetic WebP VP8X dimension bomb (16000x16000 = 256MP > MAX_DIRECT_RASTER_PIXELS) must be rejected.
        let mut bomb = Vec::new();
        bomb.extend_from_slice(b"RIFF");
        bomb.extend_from_slice(&26u32.to_le_bytes());
        bomb.extend_from_slice(b"WEBP");
        bomb.extend_from_slice(b"VP8X");
        bomb.extend_from_slice(&10u32.to_le_bytes());
        bomb.extend_from_slice(&[0u8; 4]);
        let dim_m1: u32 = 15999;
        bomb.extend_from_slice(&dim_m1.to_le_bytes()[0..3]);
        bomb.extend_from_slice(&dim_m1.to_le_bytes()[0..3]);
        assert!(decode_thumbnail_premul_bgra(&bomb, 256).is_none());
    }

    #[test]
    fn test_decode_heic_and_avif_isobmff_thmb_streaming() {
        // 1. Standard ISO/IEC 23008-12 HEIC with iref(thmb) + iloc(v0, mdat) pointing to embedded JPEG
        // inside a >64 MiB (96 MiB) sparse stream!
        let jpg = make_minimal_jpeg(48, 32, [230, 80, 30]);
        let jpg_off: u32 = 80 * 1024 * 1024;
        let ftyp = make_isobmff_box(b"ftyp", b"heic\x00\x00\x00\x00mif1heic");
        let pitm = make_isobmff_box(b"pitm", &[0, 0, 0, 0, 0, 1]); // primary item = 1
        let mut thmb_ref = Vec::new();
        thmb_ref.extend_from_slice(&2u16.to_be_bytes()); // from_item_id = 2 (thumbnail)
        thmb_ref.extend_from_slice(&1u16.to_be_bytes()); // ref_count = 1
        thmb_ref.extend_from_slice(&1u16.to_be_bytes()); // to_item_id = 1 (primary)
        let mut iref_body = vec![0u8; 4]; // version 0, flags 0
        iref_body.extend_from_slice(&make_isobmff_box(b"thmb", &thmb_ref));
        let iref = make_isobmff_box(b"iref", &iref_body);

        let mut iloc_body = vec![
            0, 0, 0, 0, // version 0, flags 0
            0x44,       // offset_size=4, length_size=4
            0x00,       // base_offset_size=0, reserved=0
            0, 1,       // item_count = 1
        ];
        iloc_body.extend_from_slice(&2u16.to_be_bytes()); // item_id = 2
        iloc_body.extend_from_slice(&0u16.to_be_bytes()); // data_ref_index = 0
        iloc_body.extend_from_slice(&1u16.to_be_bytes()); // extent_count = 1
        iloc_body.extend_from_slice(&jpg_off.to_be_bytes());
        iloc_body.extend_from_slice(&(jpg.len() as u32).to_be_bytes());
        let iloc = make_isobmff_box(b"iloc", &iloc_body);

        let mut meta_body = vec![0u8; 4]; // FullBox version/flags
        meta_body.extend_from_slice(&pitm);
        meta_body.extend_from_slice(&iref);
        meta_body.extend_from_slice(&iloc);
        let meta = make_isobmff_box(b"meta", &meta_body);

        let mut hdr = Vec::new();
        hdr.extend_from_slice(&ftyp);
        hdr.extend_from_slice(&meta);

        let mut sparse_heic = SparseStream::new(96 * 1024 * 1024);
        sparse_heic.put(0, hdr);
        sparse_heic.put(jpg_off as u64, jpg);
        let res_heic = decode_thumbnail_reader_premul_bgra(sparse_heic, 256)
            .expect("96 MiB HEIC thmb JPEG extraction failed");
        assert_eq!((res_heic.width, res_heic.height), (48, 32));
        assert!(res_heic.opaque);

        // 2. Standard AVIF with iref(thmb) + iloc(v1, construction_method=1 idat) pointing to transparent PNG!
        let png = make_minimal_png(24, 16, [40, 200, 100, 128]);
        let ftyp_avif = make_isobmff_box(b"ftyp", b"avif\x00\x00\x00\x00avifmif1");
        let idat_box = make_isobmff_box(b"idat", &png);
        let mut iloc_v1 = vec![
            1, 0, 0, 0, // version 1, flags 0
            0x44,       // offset_size=4, length_size=4
            0x00,       // base_offset_size=0, index_size=0
            0, 1,       // item_count = 1
        ];
        iloc_v1.extend_from_slice(&2u16.to_be_bytes()); // item_id = 2
        iloc_v1.extend_from_slice(&1u16.to_be_bytes()); // construction_method = 1 (idat)
        iloc_v1.extend_from_slice(&0u16.to_be_bytes()); // data_ref_index = 0
        iloc_v1.extend_from_slice(&1u16.to_be_bytes()); // extent_count = 1
        iloc_v1.extend_from_slice(&0u32.to_be_bytes()); // offset 0 in idat
        iloc_v1.extend_from_slice(&(png.len() as u32).to_be_bytes());
        let iloc_avif = make_isobmff_box(b"iloc", &iloc_v1);

        let mut meta_avif_body = vec![0u8; 4];
        meta_avif_body.extend_from_slice(&pitm);
        meta_avif_body.extend_from_slice(&iref);
        meta_avif_body.extend_from_slice(&iloc_avif);
        meta_avif_body.extend_from_slice(&idat_box);
        let mut avif_bytes = Vec::new();
        avif_bytes.extend_from_slice(&ftyp_avif);
        avif_bytes.extend_from_slice(&make_isobmff_box(b"meta", &meta_avif_body));

        let res_avif = decode_thumbnail_premul_bgra_with_alpha(&avif_bytes, 256)
            .expect("AVIF idat thmb PNG extraction failed");
        assert_eq!((res_avif.width, res_avif.height), (24, 16));
        assert!(!res_avif.opaque);
        assert_eq!(res_avif.bgra[3], 128);

        // 3. Real testdata HEIC/AVIF without embedded JPEG/PNG thmb must fail gracefully (never panic).
        for rel in [
            "testdata/samples/09_sea_of_clouds_peaks.avif",
            "testdata/samples/10_ocean_shore_waves.heic",
        ] {
            let f = std::fs::File::open(repo_file(rel)).unwrap();
            let _ = decode_thumbnail_file_premul_bgra(f, 256);
        }

        // 4. Truncated/malformed ISOBMFF must never panic.
        for bad in [
            &b"\x00\x00\x00\x14ftypheic\x00\x00\x00\x00mif1\x00\x00\x00\x08meta"[..],
            &b"\x00\x00\x00\x10ftypavif\x00\x00\x00\x00\xFF\xFF\xFF\xFFmeta"[..],
        ] {
            assert!(decode_thumbnail_premul_bgra(bad, 256).is_none());
        }
    }
}
