//! Lightweight pure-Rust embedded JPEG preview extraction for camera RAW formats
//! (CR2, CR3, NEF, ARW, DNG, RAF, ORF, PEF, RW2) using bounded `Read + Seek` I/O.

use std::io::{Read, Seek, SeekFrom};

use image::{ImageFormat, RgbaImage};

use crate::decode::decode_with_image;

const MAX_RAW_PREVIEW_BYTES: usize = 16 * 1024 * 1024;
const MAX_MOOV_BYTES: usize = 4 * 1024 * 1024;
const MAX_IFDS: usize = 32;
const MAX_IFD_ENTRIES: usize = 512;
const MAX_SCAN_BYTES: usize = 2 * 1024 * 1024;

#[derive(Clone, Copy, PartialEq, Eq)]
pub(crate) enum RawKind {
    Raf,
    Cr3,
    Tiff { big_endian: bool },
}

pub(crate) fn detect_raw_kind(head: &[u8]) -> Option<RawKind> {
    if head.len() >= 15 && head.starts_with(b"FUJIFILMCCD-RAW") {
        return Some(RawKind::Raf);
    }
    if head.len() >= 12 && &head[4..8] == b"ftyp" {
        let box_sz = u32::from_be_bytes([head[0], head[1], head[2], head[3]]) as usize;
        if &head[8..12] == b"crx " {
            return Some(RawKind::Cr3);
        }
        let end = box_sz.min(head.len());
        if end >= 20 {
            for chunk in head[16..end].chunks_exact(4) {
                if chunk == b"crx " {
                    return Some(RawKind::Cr3);
                }
            }
        }
    }
    if head.len() >= 8 {
        match &head[0..4] {
            // Standard TIFF LE (CR2, ARW, DNG, NEF), Olympus ORF (IIRO/IIRS), Panasonic RW2 (IIU\0)
            [b'I', b'I', 0x2A, 0x00]
            | [b'I', b'I', b'R', b'O']
            | [b'I', b'I', b'R', b'S']
            | [b'I', b'I', 0x55, 0x00] => return Some(RawKind::Tiff { big_endian: false }),
            // Standard TIFF BE (NEF, DNG, PEF), Olympus ORF BE (MMOR)
            [b'M', b'M', 0x00, 0x2A] | [b'M', b'M', b'O', b'R'] => {
                return Some(RawKind::Tiff { big_endian: true })
            }
            _ => {}
        }
    }
    None
}

pub(crate) fn decode_raw_preview<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    kind: RawKind,
) -> Option<RgbaImage> {
    match kind {
        RawKind::Raf => decode_raf(reader, file_len),
        RawKind::Cr3 => decode_cr3(reader, file_len),
        RawKind::Tiff { big_endian } => decode_tiff_raw(reader, file_len, big_endian),
    }
}

// ---------------------------------------------------------------------------
// EXIF orientation helpers (JPEG APP1 & TIFF IFD0)
// ---------------------------------------------------------------------------
pub(crate) fn apply_orientation(img: RgbaImage, orientation: u16) -> RgbaImage {
    use image::imageops;
    match orientation {
        2 => imageops::flip_horizontal(&img),
        3 => imageops::rotate180(&img),
        4 => imageops::flip_vertical(&img),
        5 => imageops::flip_horizontal(&imageops::rotate90(&img)),
        6 => imageops::rotate90(&img),
        7 => imageops::flip_horizontal(&imageops::rotate270(&img)),
        8 => imageops::rotate270(&img),
        _ => img,
    }
}

pub(crate) fn parse_tiff_orientation_from_slice(tiff: &[u8]) -> Option<u16> {
    if tiff.len() < 8 {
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
    let ifd0 = r32(4)? as usize;
    let count = (r16(ifd0)? as usize).min(MAX_IFD_ENTRIES);
    for i in 0..count {
        let ent = ifd0.checked_add(2)?.checked_add(i * 12)?;
        if ent + 12 > tiff.len() {
            break;
        }
        if r16(ent)? == 0x0112 {
            let orient = r16(ent + 8)?;
            if (1..=8).contains(&orient) {
                return Some(orient);
            }
        }
    }
    None
}

fn parse_jpeg_exif_orientation(jpg: &[u8]) -> Option<u16> {
    if jpg.len() < 4 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
        return None;
    }
    let mut pos = 2usize;
    let limit = jpg.len().min(65536);
    while pos + 4 <= limit {
        if jpg[pos] != 0xFF {
            break;
        }
        while pos < limit && jpg[pos] == 0xFF {
            pos += 1;
        }
        if pos >= limit {
            break;
        }
        let marker = jpg[pos];
        pos += 1;
        if marker == 0xDA || marker == 0xD9 {
            break; // SOS / EOI
        }
        if (0xD0..=0xD7).contains(&marker) || marker == 0x01 {
            continue;
        }
        if pos + 2 > limit {
            break;
        }
        let seg_len = u16::from_be_bytes([jpg[pos], jpg[pos + 1]]) as usize;
        if seg_len < 2 || pos + seg_len > jpg.len() {
            break;
        }
        if marker == 0xE1 && seg_len >= 16 && &jpg[pos + 2..pos + 8] == b"Exif\0\0" {
            if let Some(o) = parse_tiff_orientation_from_slice(&jpg[pos + 8..pos + seg_len]) {
                return Some(o);
            }
        }
        pos += seg_len;
    }
    None
}

/// Checks that the JPEG stream is baseline/progressive (not Lossless JPEG SOF3 `FF C3`).
fn is_decodable_jpeg_header(jpg: &[u8]) -> bool {
    if jpg.len() < 16 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
        return false;
    }
    let mut pos = 2usize;
    let limit = jpg.len().min(65536);
    while pos + 4 <= limit {
        if jpg[pos] != 0xFF {
            return true;
        }
        while pos < limit && jpg[pos] == 0xFF {
            pos += 1;
        }
        if pos >= limit {
            return false;
        }
        let m = jpg[pos];
        pos += 1;
        if m == 0xC3 || m == 0xC7 || m == 0xCB || m == 0xCF {
            return false; // Lossless JPEG (common in DNG/CR2 main sensor data)
        }
        if matches!(m, 0xC0 | 0xC1 | 0xC2) {
            return true;
        }
        if m == 0xDA || m == 0xD9 {
            return true;
        }
        if (0xD0..=0xD7).contains(&m) || m == 0x01 {
            continue;
        }
        if pos + 2 > limit {
            return false;
        }
        let seg_len = u16::from_be_bytes([jpg[pos], jpg[pos + 1]]) as usize;
        if seg_len < 2 || pos + seg_len > jpg.len() {
            return false;
        }
        pos += seg_len;
    }
    true
}

pub(crate) fn decode_jpeg_with_orientation(jpg: &[u8], fallback_orientation: Option<u16>) -> Option<RgbaImage> {
    if !is_decodable_jpeg_header(jpg) {
        return None;
    }
    let img = decode_with_image(jpg, ImageFormat::Jpeg)?;
    let orient = parse_jpeg_exif_orientation(jpg).or(fallback_orientation).unwrap_or(1);
    Some(apply_orientation(img, orient))
}

// ---------------------------------------------------------------------------
// 1. Fujifilm RAF (`FUJIFILMCCD-RAW`, JPEG offset/length at bytes 84..92)
// ---------------------------------------------------------------------------
fn decode_raf<R: Read + Seek>(reader: &mut R, file_len: u64) -> Option<RgbaImage> {
    if file_len < 92 {
        return None;
    }
    reader.seek(SeekFrom::Start(84)).ok()?;
    let mut b = [0u8; 8];
    reader.read_exact(&mut b).ok()?;
    let off = u32::from_be_bytes([b[0], b[1], b[2], b[3]]) as u64;
    let len = u32::from_be_bytes([b[4], b[5], b[6], b[7]]) as usize;
    if len < 128 || len > MAX_RAW_PREVIEW_BYTES || off.checked_add(len as u64)? > file_len {
        return None;
    }
    reader.seek(SeekFrom::Start(off)).ok()?;
    let mut jpg = vec![0u8; len];
    reader.read_exact(&mut jpg).ok()?;
    decode_jpeg_with_orientation(&jpg, None)
}

// ---------------------------------------------------------------------------
// 2. Canon CR3 (ISO BMFF `PRVW` / `moov`->`THMB` + `CMT1` orientation)
// ---------------------------------------------------------------------------
const CANON_UUID_MOOV: [u8; 16] = [
    0x85, 0xC0, 0xB6, 0x87, 0x82, 0x0F, 0x11, 0xE0,
    0x81, 0x11, 0xF4, 0xCE, 0x46, 0x2B, 0x6A, 0x48,
];
const CANON_UUID_PRVW: [u8; 16] = [
    0xEA, 0xF4, 0x2B, 0x5E, 0x1C, 0x98, 0x4B, 0x88,
    0xB9, 0xFB, 0xB7, 0xDC, 0x40, 0x6E, 0x4D, 0x16,
];

fn decode_cr3<R: Read + Seek>(reader: &mut R, file_len: u64) -> Option<RgbaImage> {
    let mut pos = 0u64;
    let mut orientation: Option<u16> = None;
    let mut prvw_range: Option<(u64, usize)> = None;
    let mut thmb_jpg: Option<Vec<u8>> = None;

    for _ in 0..64 {
        if pos + 8 > file_len {
            break;
        }
        reader.seek(SeekFrom::Start(pos)).ok()?;
        let mut hdr = [0u8; 16];
        reader.read_exact(&mut hdr[..8]).ok()?;
        let raw_sz = u32::from_be_bytes([hdr[0], hdr[1], hdr[2], hdr[3]]) as u64;
        let box_type = [hdr[4], hdr[5], hdr[6], hdr[7]];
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
        let payload_start = pos + hdr_len;
        let payload_len = box_sz - hdr_len;

        if &box_type == b"moov" && payload_len <= MAX_MOOV_BYTES as u64 {
            let mut moov = vec![0u8; payload_len as usize];
            reader.read_exact(&mut moov).ok()?;
            parse_cr3_moov(&moov, &mut orientation, &mut thmb_jpg);
        } else if &box_type == b"uuid" && payload_len >= 40 && payload_len <= MAX_RAW_PREVIEW_BYTES as u64 {
            let mut uuid = [0u8; 16];
            reader.read_exact(&mut uuid).ok()?;
            if uuid == CANON_UUID_PRVW {
                // Skip 8-byte container header, inspect PRVW sub-box header (up to 48 bytes)
                let probe_len = (payload_len - 16).min(64) as usize;
                let mut probe = vec![0u8; probe_len];
                reader.read_exact(&mut probe).ok()?;
                if let Some((rel_off, jpg_len)) = locate_prvw_jpeg(&probe, (payload_len - 16) as usize) {
                    prvw_range = Some((payload_start + 16 + rel_off as u64, jpg_len));
                }
            }
        }
        pos += box_sz;
    }

    if let Some((off, len)) = prvw_range {
        if len >= 128 && len <= MAX_RAW_PREVIEW_BYTES && off.checked_add(len as u64)? <= file_len {
            reader.seek(SeekFrom::Start(off)).ok()?;
            let mut jpg = vec![0u8; len];
            if reader.read_exact(&mut jpg).is_ok() {
                if let Some(img) = decode_jpeg_with_orientation(&jpg, orientation) {
                    return Some(img);
                }
            }
        }
    }
    if let Some(jpg) = thmb_jpg {
        if let Some(img) = decode_jpeg_with_orientation(&jpg, orientation) {
            return Some(img);
        }
    }
    None
}

fn locate_prvw_jpeg(probe: &[u8], total_after_uuid: usize) -> Option<(usize, usize)> {
    // Standard Canon PRVW layout: 8 bytes unk + 4 bytes box_sz + "PRVW" + 12 bytes meta + 4 bytes jpg_sz + FF D8
    if probe.len() >= 34 && &probe[12..16] == b"PRVW" {
        let jpg_sz = u32::from_be_bytes([probe[28], probe[29], probe[30], probe[31]]) as usize;
        if probe[32] == 0xFF && probe[33] == 0xD8 && 32 + jpg_sz <= total_after_uuid {
            return Some((32, jpg_sz));
        }
    }
    // Fallback: locate FF D8 FF inside probe
    for i in 0..probe.len().saturating_sub(2) {
        if probe[i] == 0xFF && probe[i + 1] == 0xD8 && probe[i + 2] == 0xFF {
            return Some((i, total_after_uuid - i));
        }
    }
    None
}

fn parse_cr3_moov(moov: &[u8], orientation: &mut Option<u16>, thmb_jpg: &mut Option<Vec<u8>>) {
    let mut pos = 0usize;
    while pos + 8 <= moov.len() {
        let sz = u32::from_be_bytes([moov[pos], moov[pos + 1], moov[pos + 2], moov[pos + 3]]) as usize;
        if sz < 8 || pos + sz > moov.len() {
            break;
        }
        let bt = &moov[pos + 4..pos + 8];
        if bt == b"uuid" && sz >= 24 && &moov[pos + 8..pos + 24] == &CANON_UUID_MOOV {
            let sub = &moov[pos + 24..pos + sz];
            let mut sp = 0usize;
            while sp + 8 <= sub.len() {
                let ssz = u32::from_be_bytes([sub[sp], sub[sp + 1], sub[sp + 2], sub[sp + 3]]) as usize;
                if ssz < 8 || sp + ssz > sub.len() {
                    break;
                }
                let sbt = &sub[sp + 4..sp + 8];
                let payload = &sub[sp + 8..sp + ssz];
                if sbt == b"CMT1" && orientation.is_none() {
                    *orientation = parse_tiff_orientation_from_slice(payload);
                } else if sbt == b"THMB" && thmb_jpg.is_none() && payload.len() >= 18 {
                    if let Some(rel) = payload.windows(3).take(32).position(|w| w == [0xFF, 0xD8, 0xFF]) {
                        *thmb_jpg = Some(payload[rel..].to_vec());
                    }
                }
                sp += ssz;
            }
        }
        pos += sz;
    }
}

// ---------------------------------------------------------------------------
// 3. TIFF-based RAWs (CR2, NEF, ARW, DNG, ORF, PEF, RW2)
// ---------------------------------------------------------------------------
fn read_u16_end(b: &[u8], be: bool) -> u16 {
    if be { u16::from_be_bytes([b[0], b[1]]) } else { u16::from_le_bytes([b[0], b[1]]) }
}

fn read_u32_end(b: &[u8], be: bool) -> u32 {
    if be { u32::from_be_bytes([b[0], b[1], b[2], b[3]]) } else { u32::from_le_bytes([b[0], b[1], b[2], b[3]]) }
}

fn read_scalar_u32(ent: &[u8], be: bool) -> u32 {
    let typ = read_u16_end(&ent[2..4], be);
    match typ {
        3 => read_u16_end(&ent[8..10], be) as u32,
        4 | 13 => read_u32_end(&ent[8..12], be),
        _ => read_u32_end(&ent[8..12], be),
    }
}

fn decode_tiff_raw<R: Read + Seek>(reader: &mut R, file_len: u64, be: bool) -> Option<RgbaImage> {
    if file_len < 16 {
        return None;
    }
    reader.seek(SeekFrom::Start(4)).ok()?;
    let mut b4 = [0u8; 4];
    reader.read_exact(&mut b4).ok()?;
    let ifd0_off = read_u32_end(&b4, be) as u64;

    let mut queue: Vec<u64> = vec![ifd0_off];
    let mut visited: Vec<u64> = Vec::new();
    let mut candidates: Vec<(u64, usize)> = Vec::new();
    let mut orientation: Option<u16> = None;
    let mut makernote_info: Option<(u64, usize)> = None;

    while let Some(ifd_off) = queue.pop() {
        if visited.len() >= MAX_IFDS || ifd_off < 8 || ifd_off + 2 > file_len {
            continue;
        }
        if visited.contains(&ifd_off) {
            continue;
        }
        visited.push(ifd_off);

        if reader.seek(SeekFrom::Start(ifd_off)).is_err() {
            continue;
        }
        let mut cnt_b = [0u8; 2];
        if reader.read_exact(&mut cnt_b).is_err() {
            continue;
        }
        let count = (read_u16_end(&cnt_b, be) as usize).min(MAX_IFD_ENTRIES);
        let need = count * 12 + 4;
        if ifd_off + 2 + need as u64 > file_len {
            continue;
        }
        let mut raw_ifd = vec![0u8; need];
        if reader.read_exact(&mut raw_ifd).is_err() {
            continue;
        }

        let mut jpeg_off: Option<u64> = None;
        let mut jpeg_len: Option<usize> = None;
        let mut strip_off: Option<u64> = None;
        let mut strip_len: Option<usize> = None;
        let mut strip_count: u32 = 0;
        let mut compression: u32 = 0;

        for i in 0..count {
            let ent = &raw_ifd[i * 12..(i + 1) * 12];
            let tag = read_u16_end(&ent[0..2], be);
            let typ = read_u16_end(&ent[2..4], be);
            let cnt = read_u32_end(&ent[4..8], be);
            let val_or_off = read_u32_end(&ent[8..12], be);

            match tag {
                // Panasonic RW2 JpgFromRaw (tag 0x002E, UNDEFINED array)
                0x002E if cnt >= 128 && (cnt as usize) <= MAX_RAW_PREVIEW_BYTES => {
                    candidates.push((val_or_off as u64, cnt as usize));
                }
                // Compression
                0x0103 if cnt == 1 => {
                    compression = read_scalar_u32(ent, be);
                }
                // Orientation (take from first IFD that has it)
                0x0112 if cnt == 1 && orientation.is_none() => {
                    let o = read_scalar_u32(ent, be) as u16;
                    if (1..=8).contains(&o) {
                        orientation = Some(o);
                    }
                }
                // StripOffsets (single strip JPEG in CR2/DNG/NEF)
                0x0111 if cnt == 1 => {
                    strip_off = Some(read_scalar_u32(ent, be) as u64);
                    strip_count = 1;
                }
                // StripByteCounts
                0x0117 if cnt == 1 => {
                    strip_len = Some(read_scalar_u32(ent, be) as usize);
                }
                // SubIFDs
                0x014A if cnt >= 1 && cnt <= 16 => {
                    if cnt == 1 {
                        queue.push(read_scalar_u32(ent, be) as u64);
                    } else if matches!(typ, 4 | 13) {
                        let arr_off = val_or_off as u64;
                        let arr_bytes = (cnt as usize) * 4;
                        if arr_off + arr_bytes as u64 <= file_len
                            && reader.seek(SeekFrom::Start(arr_off)).is_ok()
                        {
                            let mut ab = vec![0u8; arr_bytes];
                            if reader.read_exact(&mut ab).is_ok() {
                                for c in ab.chunks_exact(4) {
                                    queue.push(read_u32_end(c, be) as u64);
                                }
                            }
                        }
                    }
                }
                // JPEGInterchangeFormat & Length
                0x0201 if cnt == 1 => {
                    jpeg_off = Some(read_scalar_u32(ent, be) as u64);
                }
                0x0202 if cnt == 1 => {
                    jpeg_len = Some(read_scalar_u32(ent, be) as usize);
                }
                // ExifIFD (needed to reach Olympus MakerNote preview)
                0x8769 if cnt == 1 => {
                    queue.push(read_scalar_u32(ent, be) as u64);
                }
                // MakerNote (for Olympus ORF PreviewImageStart/Length; may embed the preview itself)
                0x927C if cnt >= 16 => {
                    makernote_info = Some((val_or_off as u64, cnt as usize));
                }
                _ => {}
            }
        }

        if let (Some(off), Some(len)) = (jpeg_off, jpeg_len) {
            if len >= 128 && len <= MAX_RAW_PREVIEW_BYTES {
                candidates.push((off, len));
            }
        }
        if strip_count == 1 && (compression == 6 || compression == 7) {
            if let (Some(off), Some(len)) = (strip_off, strip_len) {
                if len >= 128 && len <= MAX_RAW_PREVIEW_BYTES {
                    candidates.push((off, len));
                }
            }
        }

        let next_ifd = read_u32_end(&raw_ifd[count * 12..count * 12 + 4], be) as u64;
        if next_ifd >= 8 && next_ifd < file_len {
            queue.push(next_ifd);
        }
    }

    // Olympus ORF MakerNote preview extraction (OLYMPUS\0II + CameraSettings 0x2020 -> 0x0101/0x0102)
    if let Some((mn_off, mn_len)) = makernote_info {
        if mn_off.checked_add(mn_len as u64).map_or(false, |e| e <= file_len) {
            extract_olympus_makernote_preview(reader, file_len, mn_off, mn_len, &mut candidates);
        }
    }

    // Deduplicate & sort candidates: prefer crisp preview (~32 KiB..4 MiB) over tiny 8 KiB thumb
    // and avoid huge >4 MiB full-size JPEGs when a medium preview exists.
    candidates.retain(|&(off, len)| {
        len >= 128 && len <= MAX_RAW_PREVIEW_BYTES && off.checked_add(len as u64).map_or(false, |e| e <= file_len)
    });
    candidates.sort_by_key(|&(_, len)| {
        if (24 * 1024..=2 * 1024 * 1024).contains(&len) {
            (0u8, len) // ideal preview: crisp and fast
        } else if len > 2 * 1024 * 1024 {
            (1u8, len)
        } else {
            (2u8, usize::MAX - len) // larger small-thumb first
        }
    });
    candidates.dedup();

    for (off, len) in candidates {
        if reader.seek(SeekFrom::Start(off)).is_err() {
            continue;
        }
        let mut magic = [0u8; 2];
        if reader.read_exact(&mut magic).is_err() || magic != [0xFF, 0xD8] {
            continue;
        }
        let mut jpg = vec![0u8; len];
        jpg[0] = 0xFF;
        jpg[1] = 0xD8;
        if reader.read_exact(&mut jpg[2..]).is_err() {
            continue;
        }
        if let Some(img) = decode_jpeg_with_orientation(&jpg, orientation) {
            return Some(img);
        }
    }

    // Bounded SOI..EOI fallback scan within the first 2 MiB (covers exotic MakerNote layouts)
    scan_bounded_embedded_jpeg(reader, file_len, orientation)
}

fn extract_olympus_makernote_preview<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    mn_off: u64,
    mn_len: usize,
    candidates: &mut Vec<(u64, usize)>,
) {
    if reader.seek(SeekFrom::Start(mn_off)).is_err() {
        return;
    }
    let header_read = mn_len.min(4096).min((file_len - mn_off) as usize);
    if header_read < 16 {
        return;
    }
    let mut mn = vec![0u8; header_read];
    if reader.read_exact(&mut mn).is_err() {
        return;
    }
    // Modern Olympus header: "OLYMPUS\0" + "II"/"MM" + 2 bytes version + IFD entries
    let (base, ifd_rel, be) = if mn.len() >= 14 && &mn[0..8] == b"OLYMPUS\0" {
        let be = &mn[8..10] == b"MM";
        (mn_off, 12usize, be)
    } else if mn.len() >= 10 && &mn[0..6] == b"OLYMP\0" {
        (0u64, 8usize, false)
    } else {
        return;
    };
    if ifd_rel + 2 > mn.len() {
        return;
    }
    let cnt = (read_u16_end(&mn[ifd_rel..ifd_rel + 2], be) as usize).min(MAX_IFD_ENTRIES);
    for i in 0..cnt {
        let ent_off = ifd_rel + 2 + i * 12;
        if ent_off + 12 > mn.len() {
            break;
        }
        let ent = &mn[ent_off..ent_off + 12];
        let tag = read_u16_end(&ent[0..2], be);
        let val = read_u32_end(&ent[8..12], be) as u64;
        if tag == 0x2020 {
            // CameraSettings IFD containing PreviewImageStart (0x0101) & PreviewImageLength (0x0102)
            let cs_off = base.saturating_add(val);
            if cs_off + 2 > file_len || reader.seek(SeekFrom::Start(cs_off)).is_err() {
                continue;
            }
            let mut cb = [0u8; 2];
            if reader.read_exact(&mut cb).is_err() {
                continue;
            }
            let cs_cnt = (read_u16_end(&cb, be) as usize).min(256);
            if cs_off + 2 + (cs_cnt * 12) as u64 > file_len {
                continue;
            }
            let mut cs_buf = vec![0u8; cs_cnt * 12];
            if reader.read_exact(&mut cs_buf).is_err() {
                continue;
            }
            let mut p_off: Option<u64> = None;
            let mut p_len: Option<usize> = None;
            for j in 0..cs_cnt {
                let ce = &cs_buf[j * 12..(j + 1) * 12];
                match read_u16_end(&ce[0..2], be) {
                    0x0101 => p_off = Some(base.saturating_add(read_u32_end(&ce[8..12], be) as u64)),
                    0x0102 => p_len = Some(read_u32_end(&ce[8..12], be) as usize),
                    _ => {}
                }
            }
            if let (Some(off), Some(len)) = (p_off, p_len) {
                if len >= 128 && len <= MAX_RAW_PREVIEW_BYTES {
                    candidates.push((off, len));
                }
            }
        }
    }
}

fn scan_bounded_embedded_jpeg<R: Read + Seek>(
    reader: &mut R,
    file_len: u64,
    orientation: Option<u16>,
) -> Option<RgbaImage> {
    let scan_len = (file_len as usize).min(MAX_SCAN_BYTES);
    if scan_len < 256 {
        return None;
    }
    reader.seek(SeekFrom::Start(0)).ok()?;
    let mut buf = vec![0u8; scan_len];
    reader.read_exact(&mut buf).ok()?;

    let mut pos = 16usize;
    let mut attempts = 0usize;
    while pos + 128 < buf.len() && attempts < 8 {
        let Some(rel) = buf[pos..].windows(3).position(|w| w == [0xFF, 0xD8, 0xFF]) else {
            break;
        };
        let soi = pos + rel;
        pos = soi + 3;
        if !matches!(buf.get(soi + 3), Some(0xDB | 0xE0 | 0xE1 | 0xC0 | 0xC2 | 0xC4)) {
            continue;
        }
        // Find matching EOI after minimum plausible JPEG size
        if let Some(eoi_rel) = buf[soi + 64..].windows(2).position(|w| w == [0xFF, 0xD9]) {
            let eoi = soi + 64 + eoi_rel + 2;
            attempts += 1;
            if let Some(img) = decode_jpeg_with_orientation(&buf[soi..eoi], orientation) {
                return Some(img);
            }
            pos = eoi;
        }
    }
    None
}
