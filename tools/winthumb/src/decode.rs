use std::io::{Cursor, Read};
use std::sync::OnceLock;

use ddsfile::{D3DFormat, Dds, DxgiFormat};
use image::imageops::FilterType;
use image::{DynamicImage, ImageFormat, RgbaImage};
use jxl_oxide::JxlImage;
use resvg::{tiny_skia, usvg};
use zip::ZipArchive;

const MAX_DIM: u32 = 32768;
const MAX_PIXELS: u64 = 64_000_000;

/// Decodes a supported image format from raw bytes into an aspect-preserving,
/// premultiplied BGRA8 thumbnail with longest side <= `max_side` (never upscaling).
pub fn decode_thumbnail_premul_bgra(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    if data.len() < 4 || max_side == 0 {
        return None;
    }
    if looks_like_svg(data) {
        let (w, h, mut rgba) = decode_svg_premul_rgba(data, max_side)?;
        rgba_to_bgra_inplace(&mut rgba);
        return Some((w, h, rgba));
    }
    let (w, h, mut rgba, already_premul) = decode_thumbnail_rgba_inner(data, max_side)?;
    if already_premul {
        rgba_to_bgra_inplace(&mut rgba);
    } else {
        straight_rgba_to_premul_bgra_inplace(&mut rgba);
    }
    Some((w, h, rgba))
}

/// Decodes into straight RGBA8 with longest side <= `max_side` (never upscaling).
pub fn decode_thumbnail_rgba(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    if data.len() < 4 || max_side == 0 {
        return None;
    }
    if looks_like_svg(data) {
        let (w, h, mut premul) = decode_svg_premul_rgba(data, max_side)?;
        unpremul_rgba_inplace(&mut premul);
        return Some((w, h, premul));
    }
    let (w, h, mut rgba, already_premul) = decode_thumbnail_rgba_inner(data, max_side)?;
    if already_premul {
        unpremul_rgba_inplace(&mut rgba);
    }
    Some((w, h, rgba))
}

fn decode_thumbnail_rgba_inner(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>, bool)> {
    let (img, already_premul) = if data.starts_with(b"8BPS") {
        (decode_psd(data)?, false)
    } else if data.starts_with(&[0x76, 0x2f, 0x31, 0x01]) {
        (decode_exr(data)?, false)
    } else if data.starts_with(b"DDS ") {
        decode_dds(data, max_side)?
    } else if data.starts_with(b"PK\x03\x04") {
        (decode_kra(data)?, false)
    } else if data.starts_with(b"qoif") {
        (decode_with_image(data, ImageFormat::Qoi)?, false)
    } else if is_jxl(data) {
        decode_jxl(data)?
    } else {
        (decode_tga(data)?, false)
    };
    let (w, h) = (img.width(), img.height());
    if !dims_safe(w, h) {
        return None;
    }
    let (tw, th) = fit_dims(w, h, max_side);
    let out = if tw == w && th == h {
        img
    } else {
        image::imageops::resize(&img, tw, th, FilterType::Triangle)
    };
    Some((out.width(), out.height(), out.into_raw(), already_premul))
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

fn straight_rgba_to_premul_bgra_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        let a = px[3] as u32;
        if a == 255 {
            px.swap(0, 2);
        } else if a == 0 {
            px[0] = 0;
            px[1] = 0;
            px[2] = 0;
        } else {
            let r = px[0] as u32;
            let b = px[2] as u32;
            px[0] = ((b * a + 127) / 255) as u8;
            px[1] = ((px[1] as u32 * a + 127) / 255) as u8;
            px[2] = ((r * a + 127) / 255) as u8;
        }
    }
}

fn rgba_to_bgra_inplace(buf: &mut [u8]) {
    for px in buf.chunks_exact_mut(4) {
        px.swap(0, 2);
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
fn srgb_u8_from_linear(v: f32) -> u8 {
    if !v.is_finite() || v <= 0.0 {
        return 0;
    }
    if v >= 1.0 {
        return 255;
    }
    let idx = (v * (SRGB_LUT_LEN - 1) as f32 + 0.5) as usize;
    srgb_lut()[idx.min(SRGB_LUT_LEN - 1)]
}

fn decode_with_image(data: &[u8], fmt: ImageFormat) -> Option<RgbaImage> {
    let reader = image::ImageReader::with_format(Cursor::new(data), fmt);
    let dyn_img: DynamicImage = reader.decode().ok()?;
    if !dims_safe(dyn_img.width(), dyn_img.height()) {
        return None;
    }
    Some(dyn_img.to_rgba8())
}

// ---------------------------------------------------------------------------
// 1. PSD (8BIM 1036/1033 JPEG thumbnail fast path + flattened composite fallback)
// ---------------------------------------------------------------------------
fn be_u16(b: &[u8], off: usize) -> Option<u16> {
    Some(u16::from_be_bytes(b.get(off..off + 2)?.try_into().ok()?))
}
fn be_u32(b: &[u8], off: usize) -> Option<u32> {
    Some(u32::from_be_bytes(b.get(off..off + 4)?.try_into().ok()?))
}

fn decode_psd(data: &[u8]) -> Option<RgbaImage> {
    if data.len() < 26 || &data[0..4] != b"8BPS" {
        return None;
    }
    let version = be_u16(data, 4)?;
    if version != 1 && version != 2 {
        return None;
    }
    let channels = be_u16(data, 12)? as usize;
    let height = be_u32(data, 14)?;
    let width = be_u32(data, 18)?;
    let depth = be_u16(data, 22)?;
    let color_mode = be_u16(data, 24)?;
    if !dims_safe(width, height) {
        return None;
    }

    let mut pos = 26usize;
    let color_mode_len = be_u32(data, pos)? as usize;
    pos = pos.checked_add(4)?.checked_add(color_mode_len)?;
    let res_len = be_u32(data, pos)? as usize;
    pos = pos.checked_add(4)?;
    let res_end = pos.checked_add(res_len)?;
    if res_end > data.len() {
        return None;
    }

    // Fast path: scan Image Resources for 8BIM 1036 (JPEG RGB) or 1033 (old JPEG).
    let mut rp = pos;
    while rp + 12 <= res_end {
        if &data[rp..rp + 4] != b"8BIM" {
            break;
        }
        let id = be_u16(data, rp + 4)?;
        let name_len = *data.get(rp + 6)? as usize;
        let name_total = (1 + name_len + 1) & !1; // padded to even
        let sz_off = rp.checked_add(6)?.checked_add(name_total)?;
        let sz = be_u32(data, sz_off)? as usize;
        let d_off = sz_off.checked_add(4)?;
        let d_end = d_off.checked_add(sz)?;
        if d_end > res_end {
            break;
        }
        if (id == 1036 || id == 1033) && sz > 28 {
            let fmt_code = be_u32(data, d_off).unwrap_or(0);
            let jpg = &data[d_off + 28..d_end];
            if fmt_code == 1 && jpg.starts_with(&[0xFF, 0xD8]) {
                if let Some(mut img) = decode_with_image(jpg, ImageFormat::Jpeg) {
                    if id == 1033 {
                        // Legacy Photoshop resource 1033 stores BGR channel order.
                        for px in img.as_mut().chunks_exact_mut(4) {
                            px.swap(0, 2);
                        }
                    }
                    return Some(img);
                }
            }
        }
        rp = d_end.checked_add(sz & 1)?;
    }

    // Fallback: inspect Layer & Mask Info layerCount (< 0 means composite has real transparency
    // matted against white) and skip to flattened composite Image Data.
    pos = res_end;
    let lm_len = if version == 2 {
        let hi = be_u32(data, pos)? as u64;
        let lo = be_u32(data, pos + 4)? as u64;
        pos = pos.checked_add(8)?;
        ((hi << 32) | lo) as usize
    } else {
        let l = be_u32(data, pos)? as usize;
        pos = pos.checked_add(4)?;
        l
    };
    let mut composite_has_alpha = false;
    if lm_len >= 10 {
        let li_len = if version == 2 {
            let hi = be_u32(data, pos).unwrap_or(0) as u64;
            let lo = be_u32(data, pos + 4).unwrap_or(0) as u64;
            if hi == 0 && lo >= 2 && pos + 10 <= data.len() {
                let lc = be_u16(data, pos + 8).unwrap_or(0) as i16;
                composite_has_alpha = lc < 0;
            }
            hi | lo
        } else {
            let l = be_u32(data, pos).unwrap_or(0) as u64;
            if l >= 2 && pos + 6 <= data.len() {
                let lc = be_u16(data, pos + 4).unwrap_or(0) as i16;
                composite_has_alpha = lc < 0;
            }
            l
        };
        let _ = li_len;
    }
    pos = pos.checked_add(lm_len)?;
    if pos + 2 > data.len() {
        return None;
    }

    let compression = be_u16(data, pos)?;
    pos += 2;
    if (depth != 8 && depth != 16) || channels == 0 || channels > 16 {
        return None;
    }
    let bps = (depth / 8) as usize;
    let w = width as usize;
    let h = height as usize;
    let row_bytes = w.checked_mul(bps)?;
    let plane_bytes = row_bytes.checked_mul(h)?;
    let need_ch = match color_mode {
        1 => 1usize,          // Grayscale
        3 => 3usize,          // RGB
        4 => 4usize,          // CMYK
        _ => return None,
    };
    let read_ch = if composite_has_alpha {
        channels.min(need_ch + 1)
    } else {
        channels.min(need_ch)
    };

    let planes = match compression {
        0 => {
            // Raw uncompressed planar data
            let mut pl = Vec::with_capacity(read_ch);
            for c in 0..read_ch {
                let start = pos.checked_add(c.checked_mul(plane_bytes)?)?;
                let end = start.checked_add(plane_bytes)?;
                pl.push(data.get(start..end)?.to_vec());
            }
            pl
        }
        1 => {
            // PackBits RLE per scanline (preceded by byte counts table for channels*height rows)
            let cnt_bytes = if version == 2 { 4 } else { 2 };
            let total_rows = channels.checked_mul(h)?;
            let counts_start = pos;
            let mut rpos = counts_start.checked_add(total_rows.checked_mul(cnt_bytes)?)?;
            if rpos > data.len() {
                return None;
            }
            let mut pl = vec![vec![0u8; plane_bytes]; read_ch];
            for c in 0..read_ch {
                for y in 0..h {
                    let row_idx = c * h + y;
                    let c_off = counts_start + row_idx * cnt_bytes;
                    let rlen = if version == 2 {
                        be_u32(data, c_off)? as usize
                    } else {
                        be_u16(data, c_off)? as usize
                    };
                    let end = rpos.checked_add(rlen)?;
                    let src = data.get(rpos..end)?;
                    let dst = &mut pl[c][y * row_bytes..(y + 1) * row_bytes];
                    decode_packbits_row(src, dst)?;
                    rpos = end;
                }
            }
            pl
        }
        _ => return None,
    };

    let sample_u8 = |ch: usize, idx: usize| -> u8 {
        if bps == 1 {
            planes[ch][idx]
        } else {
            // 16-bit big-endian MSB
            planes[ch][idx * 2]
        }
    };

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
    let mut rgba = vec![255u8; w * h * 4];
    for i in 0..w * h {
        let di = i * 4;
        match color_mode {
            1 => {
                let a = if composite_has_alpha && read_ch >= 2 { sample_u8(1, i) } else { 255 };
                let v = if composite_has_alpha && read_ch >= 2 { unmatte_white(sample_u8(0, i), a) } else { sample_u8(0, i) };
                rgba[di] = v;
                rgba[di + 1] = v;
                rgba[di + 2] = v;
                rgba[di + 3] = a;
            }
            3 => {
                let a = if composite_has_alpha && read_ch >= 4 { sample_u8(3, i) } else { 255 };
                if composite_has_alpha && read_ch >= 4 {
                    rgba[di] = unmatte_white(sample_u8(0, i), a);
                    rgba[di + 1] = unmatte_white(sample_u8(1, i), a);
                    rgba[di + 2] = unmatte_white(sample_u8(2, i), a);
                } else {
                    rgba[di] = sample_u8(0, i);
                    rgba[di + 1] = sample_u8(1, i);
                    rgba[di + 2] = sample_u8(2, i);
                }
                rgba[di + 3] = a;
            }
            4 => {
                // PSD stores CMYK inverted (0 = full ink, 255 = no ink).
                let a = if composite_has_alpha && read_ch >= 5 { sample_u8(4, i) } else { 255 };
                let c = sample_u8(0, i) as f32 / 255.0;
                let m = sample_u8(1, i) as f32 / 255.0;
                let y = sample_u8(2, i) as f32 / 255.0;
                let k = sample_u8(3, i) as f32 / 255.0;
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
    RgbaImage::from_raw(width, height, rgba)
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
// 2. OpenEXR (header `preview` fast path + `exr` Reinhard tone-map fallback)
// ---------------------------------------------------------------------------
fn read_exr_preview(data: &[u8]) -> Option<RgbaImage> {
    if data.len() < 16 || &data[0..4] != &[0x76, 0x2f, 0x31, 0x01] {
        return None;
    }
    let flags = u32::from_le_bytes(data[4..8].try_into().ok()?);
    if (flags & 0x1000) != 0 {
        return None; // multipart header skipped to full decoder
    }
    let mut pos = 8usize;
    while pos < data.len() {
        let name_end = data[pos..].iter().position(|&b| b == 0)?;
        if name_end == 0 {
            break;
        }
        let name = &data[pos..pos + name_end];
        pos += name_end + 1;
        let type_end = data[pos..].iter().position(|&b| b == 0)?;
        let typ = &data[pos..pos + type_end];
        pos += type_end + 1;
        let sz = u32::from_le_bytes(data.get(pos..pos + 4)?.try_into().ok()?) as usize;
        pos += 4;
        let end = pos.checked_add(sz)?;
        if end > data.len() {
            return None;
        }
        if name == b"preview" && typ == b"preview" && sz >= 8 {
            let pw = u32::from_le_bytes(data[pos..pos + 4].try_into().ok()?);
            let ph = u32::from_le_bytes(data[pos + 4..pos + 8].try_into().ok()?);
            let need = (pw as usize).checked_mul(ph as usize)?.checked_mul(4)?;
            if dims_safe(pw, ph) && pos + 8 + need <= end {
                return RgbaImage::from_raw(pw, ph, data[pos + 8..pos + 8 + need].to_vec());
            }
        }
        pos = end;
    }
    None
}

fn decode_exr(data: &[u8]) -> Option<RgbaImage> {
    if let Some(prev) = read_exr_preview(data) {
        return Some(prev);
    }
    use exr::prelude::{ReadChannels, ReadLayers};
    let decoded = exr::prelude::read()
        .no_deep_data()
        .largest_resolution_level()
        .rgba_channels(
            |res, _| {
                let w = res.width();
                let h = res.height();
                let ok = dims_safe(w as u32, h as u32);
                (w, h, if ok { vec![0.0f32; w * h * 4] } else { vec![] })
            },
            |(w, _h, buf), pos, (r, g, b, a): (f32, f32, f32, f32)| {
                if buf.is_empty() {
                    return;
                }
                let i = (pos.y() * *w + pos.x()) * 4;
                if i + 3 < buf.len() {
                    buf[i] = if r.is_finite() && r > 0.0 { r } else { 0.0 };
                    buf[i + 1] = if g.is_finite() && g > 0.0 { g } else { 0.0 };
                    buf[i + 2] = if b.is_finite() && b > 0.0 { b } else { 0.0 };
                    buf[i + 3] = if a.is_finite() { a.clamp(0.0, 1.0) } else { 1.0 };
                }
            },
        )
        .first_valid_layer()
        .all_attributes()
        .from_buffered(Cursor::new(data))
        .ok()?;

    let (w, h, mut buf) = decoded.layer_data.channel_data.pixels;
    if buf.is_empty() || !dims_safe(w as u32, h as u32) {
        return None;
    }

    // Match Go's normalizeEXRAlpha: RGB-only EXRs populated with all-zero A should render opaque.
    let mut any_alpha = false;
    let mut any_rgb = false;
    for px in buf.chunks_exact(4) {
        if px[3] > 1e-4 {
            any_alpha = true;
            break;
        }
        if px[0] > 0.0 || px[1] > 0.0 || px[2] > 0.0 {
            any_rgb = true;
        }
    }
    if !any_alpha && any_rgb {
        for px in buf.chunks_exact_mut(4) {
            px[3] = 1.0;
        }
    }

    // Un-premultiply before tone-mapping (EXR channels are premultiplied linear).
    for px in buf.chunks_exact_mut(4) {
        let a = px[3];
        if a > 1e-4 && a < 0.9999 {
            let inv = 1.0 / a;
            px[0] *= inv;
            px[1] *= inv;
            px[2] *= inv;
        }
    }

    // Simple Reinhard tone mapping with median/mean exposure anchor -> sRGB8 LUT.
    let mut sum_l = 0.0f64;
    let mut cnt = 0usize;
    let step = ((w * h) / 4096).max(1);
    for px in buf.chunks_exact(4).step_by(step) {
        if px[3] <= 1e-4 {
            continue;
        }
        let l: f32 = 0.2126 * px[0] + 0.7152 * px[1] + 0.0722 * px[2];
        if l.is_finite() && l > 1e-4 {
            sum_l += (l as f64).ln();
            cnt += 1;
        }
    }
    let key = if cnt > 0 { (sum_l / cnt as f64).exp() as f32 } else { 0.18 };
    let exposure = (0.18 / key.max(1e-3)).clamp(0.05, 16.0);

    let mut rgba = vec![255u8; w * h * 4];
    for (s, d) in buf.chunks_exact(4).zip(rgba.chunks_exact_mut(4)) {
        let r = s[0] * exposure;
        let g = s[1] * exposure;
        let b = s[2] * exposure;
        d[0] = srgb_u8_from_linear(r / (1.0 + r));
        d[1] = srgb_u8_from_linear(g / (1.0 + g));
        d[2] = srgb_u8_from_linear(b / (1.0 + b));
        d[3] = (s[3] * 255.0 + 0.5) as u8;
    }
    RgbaImage::from_raw(w as u32, h as u32, rgba)
}

// ---------------------------------------------------------------------------
// 3. DDS (smallest mip >= max_side; uncompressed RGBA/BGRA/RGB + pure-Rust BC1/BC2/BC3/BC4/BC5)
// ---------------------------------------------------------------------------
#[derive(Clone, Copy)]
enum DdsPixKind {
    Rgba8,
    Bgra8,
    Rgb8,
    Bgr8,
    Bc1,
    Bc2,
    Bc3,
    Bc4,
    Bc4Snorm,
    Bc5,
    Bc5Snorm,
}

fn dds_kind(dds: &Dds) -> Option<(DdsPixKind, bool)> {
    if let Some(dxgi) = dds.get_dxgi_format() {
        return match dxgi {
            DxgiFormat::R8G8B8A8_UNorm | DxgiFormat::R8G8B8A8_UNorm_sRGB => Some((DdsPixKind::Rgba8, false)),
            DxgiFormat::B8G8R8A8_UNorm
            | DxgiFormat::B8G8R8A8_UNorm_sRGB
            | DxgiFormat::B8G8R8X8_UNorm
            | DxgiFormat::B8G8R8X8_UNorm_sRGB => Some((DdsPixKind::Bgra8, false)),
            DxgiFormat::BC1_UNorm | DxgiFormat::BC1_UNorm_sRGB => Some((DdsPixKind::Bc1, false)),
            DxgiFormat::BC2_UNorm | DxgiFormat::BC2_UNorm_sRGB => Some((DdsPixKind::Bc2, false)),
            DxgiFormat::BC3_UNorm | DxgiFormat::BC3_UNorm_sRGB => Some((DdsPixKind::Bc3, false)),
            DxgiFormat::BC4_UNorm => Some((DdsPixKind::Bc4, false)),
            DxgiFormat::BC4_SNorm => Some((DdsPixKind::Bc4Snorm, false)),
            DxgiFormat::BC5_UNorm => Some((DdsPixKind::Bc5, false)),
            DxgiFormat::BC5_SNorm => Some((DdsPixKind::Bc5Snorm, false)),
            _ => None,
        };
    }
    if let Some(d3d) = dds.get_d3d_format() {
        return match d3d {
            D3DFormat::A8B8G8R8 | D3DFormat::X8B8G8R8 => Some((DdsPixKind::Rgba8, false)),
            D3DFormat::A8R8G8B8 | D3DFormat::X8R8G8B8 => Some((DdsPixKind::Bgra8, false)),
            D3DFormat::R8G8B8 => Some((DdsPixKind::Bgr8, false)),
            D3DFormat::DXT1 => Some((DdsPixKind::Bc1, false)),
            D3DFormat::DXT2 => Some((DdsPixKind::Bc2, true)),
            D3DFormat::DXT3 => Some((DdsPixKind::Bc2, false)),
            D3DFormat::DXT4 => Some((DdsPixKind::Bc3, true)),
            D3DFormat::DXT5 => Some((DdsPixKind::Bc3, false)),
            _ => None,
        };
    }
    let spf = &dds.header.spf;
    if let Some(ref cc) = spf.fourcc {
        return match cc.0 {
            0x31545844 => Some((DdsPixKind::Bc1, false)), // DXT1
            0x32545844 => Some((DdsPixKind::Bc2, true)),  // DXT2 (premul)
            0x33545844 => Some((DdsPixKind::Bc2, false)), // DXT3
            0x34545844 => Some((DdsPixKind::Bc3, true)),  // DXT4 (premul)
            0x35545844 => Some((DdsPixKind::Bc3, false)), // DXT5
            0x31495441 => Some((DdsPixKind::Bc4, false)), // ATI1
            0x32495441 => Some((DdsPixKind::Bc5, false)), // ATI2
            _ => None,
        };
    }
    match (spf.rgb_bit_count, spf.r_bit_mask, spf.g_bit_mask, spf.b_bit_mask) {
        (Some(32), Some(0x00FF0000), Some(0x0000FF00), Some(0x000000FF)) => Some((DdsPixKind::Bgra8, false)),
        (Some(32), Some(0x000000FF), Some(0x0000FF00), Some(0x00FF0000)) => Some((DdsPixKind::Rgba8, false)),
        (Some(24), Some(0x00FF0000), Some(0x0000FF00), Some(0x000000FF)) => Some((DdsPixKind::Bgr8, false)),
        (Some(24), Some(0x000000FF), Some(0x0000FF00), Some(0x00FF0000)) => Some((DdsPixKind::Rgb8, false)),
        _ => None,
    }
}

fn dds_mip_size(kind: DdsPixKind, w: u32, h: u32) -> usize {
    let w = w.max(1) as usize;
    let h = h.max(1) as usize;
    match kind {
        DdsPixKind::Rgba8 | DdsPixKind::Bgra8 => w * h * 4,
        DdsPixKind::Rgb8 | DdsPixKind::Bgr8 => w * h * 3,
        DdsPixKind::Bc1 | DdsPixKind::Bc4 | DdsPixKind::Bc4Snorm => ((w + 3) / 4) * ((h + 3) / 4) * 8,
        DdsPixKind::Bc2 | DdsPixKind::Bc3 | DdsPixKind::Bc5 | DdsPixKind::Bc5Snorm => ((w + 3) / 4) * ((h + 3) / 4) * 16,
    }
}

fn decode_dds(data: &[u8], max_side: u32) -> Option<(RgbaImage, bool)> {
    let dds = Dds::read(&mut Cursor::new(data)).ok()?;
    let w0 = dds.get_width();
    let h0 = dds.get_height();
    if !dims_safe(w0, h0) {
        return None;
    }
    let (kind, premul) = dds_kind(&dds)?;
    let mip_count = dds.get_num_mipmap_levels().max(1);
    let layer0 = dds.get_data(0).ok()?;

    // Pick smallest mip whose longest side >= max_side (or mip 0 if none).
    let mut best = (w0, h0, 0usize, dds_mip_size(kind, w0, h0));
    let mut off = 0usize;
    let (mut mw, mut mh) = (w0, h0);
    for _ in 0..mip_count {
        let sz = dds_mip_size(kind, mw, mh);
        if off + sz > layer0.len() {
            break;
        }
        if mw.max(mh) >= max_side {
            best = (mw, mh, off, sz);
        }
        off += sz;
        mw = (mw / 2).max(1);
        mh = (mh / 2).max(1);
    }
    let (w, h, start, len) = best;
    if start + len > layer0.len() {
        return None;
    }
    let mip = &layer0[start..start + len];
    let has_alpha_mask = dds.header.spf.a_bit_mask.unwrap_or(0) != 0;
    let opaque_x = matches!(dds.get_d3d_format(), Some(D3DFormat::X8R8G8B8 | D3DFormat::X8B8G8R8))
        || matches!(dds.get_dxgi_format(), Some(DxgiFormat::B8G8R8X8_UNorm | DxgiFormat::B8G8R8X8_UNorm_sRGB))
        || (dds.get_dxgi_format().is_none() && dds.get_d3d_format().is_none() && !has_alpha_mask);

    let rgba = match kind {
        DdsPixKind::Rgba8 => {
            let mut out = mip[..(w * h * 4) as usize].to_vec();
            if opaque_x {
                for px in out.chunks_exact_mut(4) {
                    px[3] = 255;
                }
            }
            out
        }
        DdsPixKind::Bgra8 => {
            let mut out = mip[..(w * h * 4) as usize].to_vec();
            for px in out.chunks_exact_mut(4) {
                px.swap(0, 2);
                if opaque_x {
                    px[3] = 255;
                }
            }
            out
        }
        DdsPixKind::Rgb8 => {
            let mut out = vec![255u8; (w * h * 4) as usize];
            for (s, d) in mip.chunks_exact(3).zip(out.chunks_exact_mut(4)) {
                d[0] = s[0];
                d[1] = s[1];
                d[2] = s[2];
            }
            out
        }
        DdsPixKind::Bgr8 => {
            let mut out = vec![255u8; (w * h * 4) as usize];
            for (s, d) in mip.chunks_exact(3).zip(out.chunks_exact_mut(4)) {
                d[0] = s[2];
                d[1] = s[1];
                d[2] = s[0];
            }
            out
        }
        DdsPixKind::Bc1 => decode_bc_blocks(mip, w, h, 8, decode_bc1_block),
        DdsPixKind::Bc2 => decode_bc_blocks(mip, w, h, 16, decode_bc2_block),
        DdsPixKind::Bc3 => decode_bc_blocks(mip, w, h, 16, decode_bc3_block),
        DdsPixKind::Bc4 => decode_bc_blocks(mip, w, h, 8, decode_bc4_block),
        DdsPixKind::Bc4Snorm => decode_bc_blocks(mip, w, h, 8, decode_bc4_snorm_block),
        DdsPixKind::Bc5 => decode_bc_blocks(mip, w, h, 16, decode_bc5_block),
        DdsPixKind::Bc5Snorm => decode_bc_blocks(mip, w, h, 16, decode_bc5_snorm_block),
    };
    Some((RgbaImage::from_raw(w, h, rgba)?, premul))
}

fn rgb565(c: u16) -> [u8; 3] {
    let r = ((c >> 11) & 0x1F) as u32;
    let g = ((c >> 5) & 0x3F) as u32;
    let b = (c & 0x1F) as u32;
    [
        ((r << 3) | (r >> 2)) as u8,
        ((g << 2) | (g >> 4)) as u8,
        ((b << 3) | (b >> 2)) as u8,
    ]
}

fn decode_bc_blocks<F: Fn(&[u8], &mut [[u8; 4]; 16])>(mip: &[u8], w: u32, h: u32, block_bytes: usize, f: F) -> Vec<u8> {
    let bw = ((w + 3) / 4) as usize;
    let bh = ((h + 3) / 4) as usize;
    let mut out = vec![0u8; (w * h * 4) as usize];
    let mut blk = [[0u8; 4]; 16];
    for by in 0..bh {
        for bx in 0..bw {
            let off = (by * bw + bx) * block_bytes;
            if off + block_bytes > mip.len() {
                break;
            }
            f(&mip[off..off + block_bytes], &mut blk);
            for py in 0..4usize {
                let y = by * 4 + py;
                if y >= h as usize {
                    break;
                }
                for px in 0..4usize {
                    let x = bx * 4 + px;
                    if x >= w as usize {
                        break;
                    }
                    let di = (y * w as usize + x) * 4;
                    out[di..di + 4].copy_from_slice(&blk[py * 4 + px]);
                }
            }
        }
    }
    out
}

fn decode_bc1_color(b: &[u8], out: &mut [[u8; 4]; 16], allow_punch: bool) {
    let c0 = u16::from_le_bytes([b[0], b[1]]);
    let c1 = u16::from_le_bytes([b[2], b[3]]);
    let p0 = rgb565(c0);
    let p1 = rgb565(c1);
    let mut pal = [[0u8; 4]; 4];
    pal[0] = [p0[0], p0[1], p0[2], 255];
    pal[1] = [p1[0], p1[1], p1[2], 255];
    if c0 > c1 || !allow_punch {
        pal[2] = [
            ((2 * p0[0] as u32 + p1[0] as u32 + 1) / 3) as u8,
            ((2 * p0[1] as u32 + p1[1] as u32 + 1) / 3) as u8,
            ((2 * p0[2] as u32 + p1[2] as u32 + 1) / 3) as u8,
            255,
        ];
        pal[3] = [
            ((p0[0] as u32 + 2 * p1[0] as u32 + 1) / 3) as u8,
            ((p0[1] as u32 + 2 * p1[1] as u32 + 1) / 3) as u8,
            ((p0[2] as u32 + 2 * p1[2] as u32 + 1) / 3) as u8,
            255,
        ];
    } else {
        pal[2] = [
            ((p0[0] as u32 + p1[0] as u32) / 2) as u8,
            ((p0[1] as u32 + p1[1] as u32) / 2) as u8,
            ((p0[2] as u32 + p1[2] as u32) / 2) as u8,
            255,
        ];
        pal[3] = [0, 0, 0, 0];
    }
    let bits = u32::from_le_bytes([b[4], b[5], b[6], b[7]]);
    for i in 0..16 {
        out[i] = pal[((bits >> (i * 2)) & 3) as usize];
    }
}

fn decode_bc4_channel(b: &[u8]) -> [u8; 16] {
    let a0 = b[0] as u32;
    let a1 = b[1] as u32;
    let mut pal = [0u8; 8];
    pal[0] = a0 as u8;
    pal[1] = a1 as u8;
    if a0 > a1 {
        for i in 1..=6u32 {
            pal[(i + 1) as usize] = (((7 - i) * a0 + i * a1 + 3) / 7) as u8;
        }
    } else {
        for i in 1..=4u32 {
            pal[(i + 1) as usize] = (((5 - i) * a0 + i * a1 + 2) / 5) as u8;
        }
        pal[6] = 0;
        pal[7] = 255;
    }
    let mut bits = 0u64;
    for i in 0..6 {
        bits |= (b[2 + i] as u64) << (i * 8);
    }
    let mut out = [0u8; 16];
    for i in 0..16 {
        out[i] = pal[((bits >> (i * 3)) & 7) as usize];
    }
    out
}

fn decode_bc1_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc1_color(b, out, true);
}

fn decode_bc2_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc1_color(&b[8..16], out, false);
    for i in 0..16 {
        let nibble = if i % 2 == 0 { b[i / 2] & 0x0F } else { b[i / 2] >> 4 };
        out[i][3] = (nibble << 4) | nibble;
    }
}

fn decode_bc3_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let alpha = decode_bc4_channel(&b[0..8]);
    decode_bc1_color(&b[8..16], out, false);
    for i in 0..16 {
        out[i][3] = alpha[i];
    }
}

fn decode_bc4_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_channel(b);
    for i in 0..16 {
        out[i] = [r[i], r[i], r[i], 255];
    }
}

fn decode_bc4_snorm_channel(b: &[u8]) -> [u8; 16] {
    let a0 = (b[0] as i8).max(-127) as i32;
    let a1 = (b[1] as i8).max(-127) as i32;
    let mut pal = [0i32; 8];
    pal[0] = a0;
    pal[1] = a1;
    if a0 > a1 {
        for i in 1..=6i32 {
            pal[(i + 1) as usize] = ((7 - i) * a0 + i * a1) / 7;
        }
    } else {
        for i in 1..=4i32 {
            pal[(i + 1) as usize] = ((5 - i) * a0 + i * a1) / 5;
        }
        pal[6] = -127;
        pal[7] = 127;
    }
    let mut bits = 0u64;
    for i in 0..6 {
        bits |= (b[2 + i] as u64) << (i * 8);
    }
    let mut out = [0u8; 16];
    for i in 0..16 {
        let v = pal[((bits >> (i * 3)) & 7) as usize];
        out[i] = (v + 128).clamp(0, 255) as u8;
    }
    out
}

fn decode_bc4_snorm_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_snorm_channel(b);
    for i in 0..16 {
        out[i] = [r[i], r[i], r[i], 255];
    }
}

fn decode_bc5_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_channel(&b[0..8]);
    let g = decode_bc4_channel(&b[8..16]);
    for i in 0..16 {
        out[i] = [r[i], g[i], 128, 255];
    }
}

fn decode_bc5_snorm_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_snorm_channel(&b[0..8]);
    let g = decode_bc4_snorm_channel(&b[8..16]);
    for i in 0..16 {
        out[i] = [r[i], g[i], 128, 255];
    }
}

// ---------------------------------------------------------------------------
// 4. KRA (ZIP `preview.png` fast path + `mergedimage.png` fallback)
// ---------------------------------------------------------------------------
const MAX_ZIP_ENTRY_BYTES: u64 = 64 * 1024 * 1024;

fn decode_kra(data: &[u8]) -> Option<RgbaImage> {
    let mut arc = ZipArchive::new(Cursor::new(data)).ok()?;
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
// 5. JXL (pure-Rust jxl-oxide)
// ---------------------------------------------------------------------------
fn is_jxl(data: &[u8]) -> bool {
    data.starts_with(&[0xFF, 0x0A]) || (data.len() >= 12 && &data[0..12] == b"\x00\x00\x00\x0CJXL \x0D\x0A\x87\x0A")
}

fn decode_jxl(data: &[u8]) -> Option<(RgbaImage, bool)> {
    let img = JxlImage::builder().read(Cursor::new(data)).ok()?;
    let hdr = img.image_header();
    let (w, h) = (hdr.size.width, hdr.size.height);
    if !dims_safe(w, h) {
        return None;
    }
    let alpha_associated = hdr
        .metadata
        .ec_info
        .iter()
        .find_map(|info| info.alpha_associated())
        .unwrap_or(false);
    let render = img.render_frame(0).ok()?;
    let fb = render.image_all_channels();
    let ch = fb.channels();
    let fw = fb.width();
    let fh = fb.height();
    if !dims_safe(fw as u32, fh as u32) || ch == 0 {
        return None;
    }
    let buf = fb.buf();
    let mut rgba = vec![255u8; fw * fh * 4];
    for y in 0..fh {
        for x in 0..fw {
            let si = (y * fw + x) * ch;
            let di = (y * fw + x) * 4;
            if ch >= 3 {
                rgba[di] = (buf[si].clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                rgba[di + 1] = (buf[si + 1].clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                rgba[di + 2] = (buf[si + 2].clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                rgba[di + 3] = if ch >= 4 { (buf[si + 3].clamp(0.0, 1.0) * 255.0 + 0.5) as u8 } else { 255 };
            } else {
                let v = (buf[si].clamp(0.0, 1.0) * 255.0 + 0.5) as u8;
                rgba[di] = v;
                rgba[di + 1] = v;
                rgba[di + 2] = v;
                rgba[di + 3] = if ch >= 2 { (buf[si + 1].clamp(0.0, 1.0) * 255.0 + 0.5) as u8 } else { 255 };
            }
        }
    }
    Some((RgbaImage::from_raw(fw as u32, fh as u32, rgba)?, alpha_associated && ch >= 4))
}

// ---------------------------------------------------------------------------
// 6. SVG (pure-Rust resvg rendered directly at <= max_side)
// ---------------------------------------------------------------------------
fn looks_like_svg(data: &[u8]) -> bool {
    let mut s = data;
    if s.starts_with(&[0xEF, 0xBB, 0xBF]) {
        s = &s[3..];
    }
    let trim_end = s.len().min(512);
    let head = std::str::from_utf8(&s[..trim_end]).unwrap_or("").trim_start().to_ascii_lowercase();
    head.starts_with("<svg") || (head.starts_with("<?xml") && head.contains("<svg"))
}

fn decode_svg_premul_rgba(data: &[u8], max_side: u32) -> Option<(u32, u32, Vec<u8>)> {
    let opts = usvg::Options::default();
    let tree = usvg::Tree::from_data(data, &opts).ok()?;
    let sz = tree.size();
    let sw = sz.width() as f64;
    let sh = sz.height() as f64;
    if !(sw.is_finite() && sh.is_finite() && sw > 0.0 && sh > 0.0) {
        return None;
    }
    let scale = max_side as f64 / sw.max(sh);
    let scale = if scale > 1.0 { 1.0 } else { scale };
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
// 7. TGA (footer or strict header sniff so malformed non-TGA blobs fail cleanly)
// ---------------------------------------------------------------------------
fn decode_tga(data: &[u8]) -> Option<RgbaImage> {
    if data.len() < 18 {
        return None;
    }
    let has_footer = data.len() >= 26 && &data[data.len() - 18..data.len() - 2] == b"TRUEVISION-XFILE";
    let image_type = data[2];
    let bpp = data[16];
    let valid_hdr = matches!(image_type, 1 | 2 | 3 | 9 | 10 | 11) && matches!(bpp, 8 | 15 | 16 | 24 | 32);
    if !has_footer && !valid_hdr {
        return None;
    }
    decode_with_image(data, ImageFormat::Tga)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;

    fn repo_file(rel: &str) -> PathBuf {
        PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("..").join("..").join(rel)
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
            let res = decode_thumbnail_premul_bgra(&data, 256)
                .unwrap_or_else(|| panic!("decode_thumbnail_premul_bgra failed for {}", rel));
            let (w, h, bgra) = res;
            println!("{rel}: thumb={}x{} ({} bytes)", w, h, bgra.len());
            assert!(w > 0 && h > 0 && w.max(h) <= 256, "{rel}: invalid dims {w}x{h}");
            assert_eq!(bgra.len(), (w as usize) * (h as usize) * 4);
            if rel.ends_with("13_hdr_carrots_aswf.exr") {
                let non_zero_alpha = bgra.chunks_exact(4).filter(|p| p[3] > 0).count();
                let visible_rgb = bgra.chunks_exact(4).filter(|p| p[0] > 0 || p[1] > 0 || p[2] > 0).count();
                assert!(non_zero_alpha > 0 && visible_rgb > 0, "EXR carrots rendered invisible/blank!");
            }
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
    }
}
