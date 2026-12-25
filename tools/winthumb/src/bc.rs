//! Pure-Rust DirectDraw Surface block decoders (BC1..BC7, BC6H) and half-float helpers.

use crate::decode::tonemap_hdr_rgb_to_srgb;

/// Converts IEEE 754 binary16 (half-float) bits to `f32`.
#[inline]
pub(crate) fn f16_to_f32(h: u16) -> f32 {
    let sign = ((h >> 15) as u32) << 31;
    let exp = ((h >> 10) & 0x1F) as u32;
    let mant = (h & 0x03FF) as u32;
    let bits = if exp == 0 {
        if mant == 0 {
            sign
        } else {
            // Subnormal half-float
            let mut m = mant;
            let mut e = 127u32 - 14;
            while (m & 0x0400) == 0 {
                m <<= 1;
                e -= 1;
            }
            m &= 0x03FF;
            sign | (e << 23) | (m << 13)
        }
    } else if exp == 31 {
        // Inf / NaN
        sign | 0x7F80_0000 | (mant << 13)
    } else {
        sign | ((exp + (127 - 15)) << 23) | (mant << 13)
    };
    f32::from_bits(bits)
}

pub(crate) fn decode_bc_blocks<F: Fn(&[u8], &mut [[u8; 4]; 16])>(
    mip: &[u8],
    w: u32,
    h: u32,
    block_bytes: usize,
    f: F,
) -> Vec<u8> {
    let bw = ((w + 3) / 4) as usize;
    let bh = ((h + 3) / 4) as usize;
    let mut out = vec![0u8; (w as usize) * (h as usize) * 4];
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

#[inline]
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

pub(crate) fn decode_bc1_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc1_color(b, out, true);
}

pub(crate) fn decode_bc2_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc1_color(&b[8..16], out, false);
    for i in 0..16 {
        let nibble = if i % 2 == 0 { b[i / 2] & 0x0F } else { b[i / 2] >> 4 };
        out[i][3] = (nibble << 4) | nibble;
    }
}

pub(crate) fn decode_bc3_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let alpha = decode_bc4_channel(&b[0..8]);
    decode_bc1_color(&b[8..16], out, false);
    for i in 0..16 {
        out[i][3] = alpha[i];
    }
}

pub(crate) fn decode_bc4_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_channel(b);
    for i in 0..16 {
        out[i] = [r[i], r[i], r[i], 255];
    }
}

pub(crate) fn decode_bc4_snorm_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_snorm_channel(b);
    for i in 0..16 {
        out[i] = [r[i], r[i], r[i], 255];
    }
}

pub(crate) fn decode_bc5_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_channel(&b[0..8]);
    let g = decode_bc4_channel(&b[8..16]);
    for i in 0..16 {
        out[i] = [r[i], g[i], 128, 255];
    }
}

pub(crate) fn decode_bc5_snorm_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    let r = decode_bc4_snorm_channel(&b[0..8]);
    let g = decode_bc4_snorm_channel(&b[8..16]);
    for i in 0..16 {
        out[i] = [r[i], g[i], 128, 255];
    }
}

// ---------------------------------------------------------------------------
// Shared BC6H / BC7 tables (Direct3D 11 / Khronos BPTC specification)
// ---------------------------------------------------------------------------
const WEIGHTS_2: [i32; 4] = [0, 21, 43, 64];
const WEIGHTS_3: [i32; 8] = [0, 9, 18, 27, 37, 46, 55, 64];
const WEIGHTS_4: [i32; 16] = [0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64];

/// 2-subset partition table (64 patterns, bit `i` = subset of pixel `i`).
/// BC6H uses entries 0..32; BC7 uses all 0..64.
const PART2: [u16; 64] = [
    0xCCCC, 0x8888, 0xEEEE, 0xECC8, 0xC880, 0xFEEC, 0xFEC8, 0xEC80,
    0xC800, 0xFFEC, 0xFE80, 0xE800, 0xFFE8, 0xFF00, 0xFFF0, 0xF000,
    0xF710, 0x008E, 0x7100, 0x08CE, 0x008C, 0x7310, 0x3100, 0x8CCE,
    0x088C, 0x3110, 0x6666, 0x366C, 0x17E8, 0x0FF0, 0x718E, 0x399C,
    0xAAAA, 0xF0F0, 0x5A5A, 0x33CC, 0x3C3C, 0x55AA, 0x9696, 0xA55A,
    0x73CE, 0x13C8, 0x324C, 0x3BDC, 0x6996, 0xC33C, 0x9966, 0x0660,
    0x0272, 0x04E4, 0x4E40, 0x2720, 0xC936, 0x936C, 0x39C6, 0x639C,
    0x9336, 0x9CC6, 0x817E, 0xE718, 0xCCF0, 0x0FCC, 0x7744, 0xEE22,
];

/// 3-subset partition table for BC7 (64 patterns, 2 bits per pixel at `i * 2`).
const PART3: [u32; 64] = [
    0xAA685050, 0x6A5A5040, 0x5A5A4200, 0x5450A0A8,
    0xA5A50000, 0xA0A05050, 0x5555A0A0, 0x5A5A5050,
    0xAA550000, 0xAA555500, 0xAAAA5500, 0x90909090,
    0x94949494, 0xA4A4A4A4, 0xA9A59450, 0x2A0A4250,
    0xA5945040, 0x0A425054, 0xA5A5A500, 0x55A0A0A0,
    0xA8A85454, 0x6A6A4040, 0xA4A45000, 0x1A1A0500,
    0x0050A4A4, 0xAAA59090, 0x14696914, 0x69691400,
    0xA08585A0, 0xAA821414, 0x50A4A450, 0x6A5A0200,
    0xA9A58000, 0x5090A0A8, 0xA8A09050, 0x24242424,
    0x00AA5500, 0x24924924, 0x24499224, 0x50A50A50,
    0x500AA550, 0xAAAA4444, 0x66660000, 0xA5A0A5A0,
    0x50A050A0, 0x69286928, 0x44AAAA44, 0x66666600,
    0xAA444444, 0x54A854A8, 0x95809580, 0x96969600,
    0xA85454A8, 0x80959580, 0xAA141414, 0x96960000,
    0xAAAA1414, 0xA05050A0, 0xA0A5A5A0, 0x96000000,
    0x40804080, 0xA9A8A9A8, 0xAAAAAA44, 0x2A4A5254,
];

/// Second-subset anchor index for 2-subset partitions (BC6H 0..32, BC7 0..64).
const ANCHOR2: [u8; 64] = [
    15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15,
    15,  2,  8,  2,  2,  8,  8, 15,  2,  8,  2,  2,  8,  8,  2,  2,
    15, 15,  6,  8,  2,  8, 15, 15,  2,  8,  2,  2,  2, 15, 15,  6,
     6,  2,  6,  8, 15, 15,  2,  2, 15, 15, 15, 15, 15,  2,  2, 15,
];

/// Second- and third-subset anchor indices for 3-subset BC7 partitions.
const ANCHOR3_A: [u8; 64] = [
     3,  3, 15, 15,  8,  3, 15, 15,  8,  8,  6,  6,  6,  5,  3,  3,
     3,  3,  8, 15,  3,  3,  6, 10,  5,  8,  8,  6,  8,  5, 15, 15,
     8, 15,  3,  5,  6, 10,  8, 15, 15,  3, 15,  5, 15, 15, 15, 15,
     3, 15,  5,  5,  5,  8,  5, 10,  5, 10,  8, 13, 15, 12,  3,  3,
];
const ANCHOR3_B: [u8; 64] = [
    15,  8,  8,  3, 15, 15,  3,  8, 15, 15, 15, 15, 15, 15, 15,  8,
    15,  8, 15,  3, 15,  8, 15,  8,  3, 15,  6, 10, 15, 15, 10,  8,
    15,  3, 15, 10, 10,  8,  9, 10,  6, 15,  8, 15,  3,  6,  6,  8,
    15,  3, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15,  3, 15, 15,  8,
];

struct Bits128 {
    v: u128,
    pos: u32,
}

impl Bits128 {
    #[inline]
    fn new(b: &[u8]) -> Self {
        let mut arr = [0u8; 16];
        arr.copy_from_slice(&b[..16]);
        Self {
            v: u128::from_le_bytes(arr),
            pos: 0,
        }
    }

    #[inline]
    fn read(&mut self, n: u32) -> u32 {
        if n == 0 {
            return 0;
        }
        let out = ((self.v >> self.pos) & ((1u128 << n) - 1)) as u32;
        self.pos += n;
        out
    }
}

// ---------------------------------------------------------------------------
// BC7 (BPTC UNorm / UNorm_sRGB) pure-Rust decoder
// ---------------------------------------------------------------------------
struct Bc7Mode {
    ns: usize,     // subsets (1..=3)
    pb: u32,       // partition bits
    rb: u32,       // rotation bits
    isb: u32,      // index selection bit
    cb: u32,       // color component bits (excluding P-bit)
    ab: u32,       // alpha component bits (excluding P-bit)
    epb: bool,     // endpoint P-bits
    spb: bool,     // shared subset P-bits
    ib: u32,       // primary index bits
    ib2: u32,      // secondary index bits
}

const BC7_MODES: [Bc7Mode; 8] = [
    Bc7Mode { ns: 3, pb: 4, rb: 0, isb: 0, cb: 4, ab: 0, epb: true,  spb: false, ib: 3, ib2: 0 },
    Bc7Mode { ns: 2, pb: 6, rb: 0, isb: 0, cb: 6, ab: 0, epb: false, spb: true,  ib: 3, ib2: 0 },
    Bc7Mode { ns: 3, pb: 6, rb: 0, isb: 0, cb: 5, ab: 0, epb: false, spb: false, ib: 2, ib2: 0 },
    Bc7Mode { ns: 2, pb: 6, rb: 0, isb: 0, cb: 7, ab: 0, epb: true,  spb: false, ib: 2, ib2: 0 },
    Bc7Mode { ns: 1, pb: 0, rb: 2, isb: 1, cb: 5, ab: 6, epb: false, spb: false, ib: 2, ib2: 3 },
    Bc7Mode { ns: 1, pb: 0, rb: 2, isb: 0, cb: 7, ab: 8, epb: false, spb: false, ib: 2, ib2: 2 },
    Bc7Mode { ns: 1, pb: 0, rb: 0, isb: 0, cb: 7, ab: 7, epb: true,  spb: false, ib: 4, ib2: 0 },
    Bc7Mode { ns: 2, pb: 6, rb: 0, isb: 0, cb: 5, ab: 5, epb: true,  spb: false, ib: 2, ib2: 0 },
];

#[inline]
fn bc7_unquantize(val: u32, prec: u32) -> u8 {
    debug_assert!((5..=8).contains(&prec));
    let shifted = val << (8 - prec);
    (shifted | (shifted >> prec)) as u8
}

#[inline]
fn bc7_interp(e0: u8, e1: u8, idx: usize, prec: u32) -> u8 {
    let w = match prec {
        2 => WEIGHTS_2[idx & 3],
        3 => WEIGHTS_3[idx & 7],
        _ => WEIGHTS_4[idx & 15],
    };
    (((64 - w) * e0 as i32 + w * e1 as i32 + 32) >> 6) as u8
}

pub(crate) fn decode_bc7_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    if b[0] == 0 {
        *out = [[0, 0, 0, 0]; 16];
        return;
    }
    let mode_idx = b[0].trailing_zeros() as usize;
    let m = &BC7_MODES[mode_idx];
    let mut br = Bits128::new(b);
    let _ = br.read((mode_idx + 1) as u32);

    let partition = br.read(m.pb) as usize;
    let rotation = br.read(m.rb);
    let idx_sel = br.read(m.isb);

    let num_ep = m.ns * 2;
    let mut ep = [[0u32; 4]; 6];
    for c in 0..3 {
        for e in 0..num_ep {
            ep[e][c] = br.read(m.cb);
        }
    }
    if m.ab > 0 {
        for e in 0..num_ep {
            ep[e][3] = br.read(m.ab);
        }
    }

    let c_prec = m.cb + u32::from(m.epb || m.spb);
    let a_prec = if m.ab > 0 { m.ab + u32::from(m.epb || m.spb) } else { 0 };

    if m.epb {
        for e in 0..num_ep {
            let p = br.read(1);
            for c in 0..3 {
                ep[e][c] = (ep[e][c] << 1) | p;
            }
            if m.ab > 0 {
                ep[e][3] = (ep[e][3] << 1) | p;
            }
        }
    } else if m.spb {
        for s in 0..m.ns {
            let p = br.read(1);
            for k in 0..2 {
                let e = s * 2 + k;
                for c in 0..3 {
                    ep[e][c] = (ep[e][c] << 1) | p;
                }
            }
        }
    }

    let mut ep8 = [[255u8; 4]; 6];
    for e in 0..num_ep {
        for c in 0..3 {
            ep8[e][c] = bc7_unquantize(ep[e][c], c_prec);
        }
        if a_prec > 0 {
            ep8[e][3] = bc7_unquantize(ep[e][3], a_prec);
        }
    }

    let anchor1 = match m.ns {
        2 => ANCHOR2[partition] as usize,
        3 => ANCHOR3_A[partition] as usize,
        _ => 0,
    };
    let anchor2 = if m.ns == 3 { ANCHOR3_B[partition] as usize } else { 0 };

    let mut idx1 = [0usize; 16];
    for i in 0..16 {
        let is_anchor = i == 0 || (m.ns >= 2 && i == anchor1) || (m.ns == 3 && i == anchor2);
        let bits = m.ib - u32::from(is_anchor);
        idx1[i] = br.read(bits) as usize;
    }

    let mut idx2 = [0usize; 16];
    if m.ib2 > 0 {
        for i in 0..16 {
            let bits = m.ib2 - u32::from(i == 0);
            idx2[i] = br.read(bits) as usize;
        }
    }

    for i in 0..16 {
        let subset = match m.ns {
            1 => 0usize,
            2 => ((PART2[partition] >> i) & 1) as usize,
            _ => ((PART3[partition] >> (i * 2)) & 3) as usize,
        };
        let e0 = ep8[subset * 2];
        let e1 = ep8[subset * 2 + 1];

        let (c_idx, c_iprec, a_idx, a_iprec) = if m.ib2 == 0 {
            (idx1[i], m.ib, idx1[i], m.ib)
        } else if idx_sel == 0 {
            (idx1[i], m.ib, idx2[i], m.ib2)
        } else {
            (idx2[i], m.ib2, idx1[i], m.ib)
        };

        let mut px = [
            bc7_interp(e0[0], e1[0], c_idx, c_iprec),
            bc7_interp(e0[1], e1[1], c_idx, c_iprec),
            bc7_interp(e0[2], e1[2], c_idx, c_iprec),
            if m.ab > 0 { bc7_interp(e0[3], e1[3], a_idx, a_iprec) } else { 255 },
        ];
        match rotation {
            1 => px.swap(0, 3),
            2 => px.swap(1, 3),
            3 => px.swap(2, 3),
            _ => {}
        }
        out[i] = px;
    }
}

// ---------------------------------------------------------------------------
// BC6H (BPTC_FLOAT UF16 / SF16) pure-Rust decoder
// ---------------------------------------------------------------------------
struct Bc6hMode {
    two_regions: bool,
    transformed: bool,
    ep_bits: u32,
    delta_bits: [u32; 3],
}

const BC6H_MODES: [Bc6hMode; 14] = [
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits: 10, delta_bits: [5, 5, 5] }, // 0: 0x00
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits:  7, delta_bits: [6, 6, 6] }, // 1: 0x01
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits: 11, delta_bits: [5, 4, 4] }, // 2: 0x02
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits: 11, delta_bits: [4, 5, 4] }, // 3: 0x06
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits: 11, delta_bits: [4, 4, 5] }, // 4: 0x0a
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits:  9, delta_bits: [5, 5, 5] }, // 5: 0x0e
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits:  8, delta_bits: [6, 5, 5] }, // 6: 0x12
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits:  8, delta_bits: [5, 6, 5] }, // 7: 0x16
    Bc6hMode { two_regions: true,  transformed: true,  ep_bits:  8, delta_bits: [5, 5, 6] }, // 8: 0x1a
    Bc6hMode { two_regions: true,  transformed: false, ep_bits:  6, delta_bits: [6, 6, 6] }, // 9: 0x1e
    Bc6hMode { two_regions: false, transformed: false, ep_bits: 10, delta_bits: [10, 10, 10] }, // 10: 0x03
    Bc6hMode { two_regions: false, transformed: true,  ep_bits: 11, delta_bits: [9, 9, 9] }, // 11: 0x07
    Bc6hMode { two_regions: false, transformed: true,  ep_bits: 12, delta_bits: [8, 8, 8] }, // 12: 0x0b
    Bc6hMode { two_regions: false, transformed: true,  ep_bits: 16, delta_bits: [4, 4, 4] }, // 13: 0x0f
];

/// Packed BC6H header bit descriptors: high nibble = field (0=NA,1=M,2=D,3=RW..6=RZ,7=GW..10=GZ,11=BW..14=BZ),
/// low nibble = destination bit index (0..15). Verified 1:1 against Direct3D 11 BC6H specification.
#[rustfmt::skip]
const BC6H_DESC: [[u8; 82]; 14] = [
    [0x10,0x11,0x94,0xD4,0xE4,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x44,0xA4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0xE2,0x60,0x61,0x62,0x63,0x64,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x95,0xA4,0xA5,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0xE0,0xE1,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0xD5,0xE2,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xE3,0xE5,0xE4,0x40,0x41,0x42,0x43,0x44,0x45,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0x85,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0x55,0x60,0x61,0x62,0x63,0x64,0x65,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x44,0x3A,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x7A,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xBA,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0xE2,0x60,0x61,0x62,0x63,0x64,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x3A,0xA4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0x7A,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xBA,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0xE0,0xE2,0x60,0x61,0x62,0x63,0x94,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x3A,0xD4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x7A,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xBA,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0xE1,0xE2,0x60,0x61,0x62,0x63,0xE4,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xE4,0x40,0x41,0x42,0x43,0x44,0xA4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0xE2,0x60,0x61,0x62,0x63,0x64,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0xA4,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0xE2,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xE3,0xE4,0x40,0x41,0x42,0x43,0x44,0x45,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0x55,0x60,0x61,0x62,0x63,0x64,0x65,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0xE0,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x95,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xA5,0xE4,0x40,0x41,0x42,0x43,0x44,0xA4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0x85,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xE1,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0xE2,0x60,0x61,0x62,0x63,0x64,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0xE1,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0xD5,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xE5,0xE4,0x40,0x41,0x42,0x43,0x44,0xA4,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0xE0,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0xE2,0x60,0x61,0x62,0x63,0x64,0xE3,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0xA4,0xE0,0xE1,0xD4,0x70,0x71,0x72,0x73,0x74,0x75,0x95,0xD5,0xE2,0x94,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xA5,0xE3,0xE5,0xE4,0x40,0x41,0x42,0x43,0x44,0x45,0x90,0x91,0x92,0x93,0x80,0x81,0x82,0x83,0x84,0x85,0xA0,0xA1,0xA2,0xA3,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xD0,0xD1,0xD2,0xD3,0x50,0x51,0x52,0x53,0x54,0x55,0x60,0x61,0x62,0x63,0x64,0x65,0x20,0x21,0x22,0x23,0x24],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x44,0x45,0x46,0x47,0x48,0x49,0x80,0x81,0x82,0x83,0x84,0x85,0x86,0x87,0x88,0x89,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xC6,0xC7,0xC8,0xC9,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x44,0x45,0x46,0x47,0x48,0x3A,0x80,0x81,0x82,0x83,0x84,0x85,0x86,0x87,0x88,0x7A,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xC6,0xC7,0xC8,0xBA,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x44,0x45,0x46,0x47,0x3B,0x3A,0x80,0x81,0x82,0x83,0x84,0x85,0x86,0x87,0x7B,0x7A,0xC0,0xC1,0xC2,0xC3,0xC4,0xC5,0xC6,0xC7,0xBB,0xBA,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00],
    [0x10,0x11,0x12,0x13,0x14,0x30,0x31,0x32,0x33,0x34,0x35,0x36,0x37,0x38,0x39,0x70,0x71,0x72,0x73,0x74,0x75,0x76,0x77,0x78,0x79,0xB0,0xB1,0xB2,0xB3,0xB4,0xB5,0xB6,0xB7,0xB8,0xB9,0x40,0x41,0x42,0x43,0x3F,0x3E,0x3D,0x3C,0x3B,0x3A,0x80,0x81,0x82,0x83,0x7F,0x7E,0x7D,0x7C,0x7B,0x7A,0xC0,0xC1,0xC2,0xC3,0xBF,0xBE,0xBD,0xBC,0xBB,0xBA,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00,0x00],
];

#[inline]
fn sign_extend(val: i32, bits: u32) -> i32 {
    let shift = 32 - bits;
    (val << shift) >> shift
}

#[inline]
fn bc6h_unquantize(mut comp: i32, prec: u32, signed: bool) -> i32 {
    if !signed {
        if prec >= 15 {
            comp
        } else if comp == 0 {
            0
        } else if comp == (1 << prec) - 1 {
            0xFFFF
        } else {
            ((comp << 16) + 0x8000) >> prec
        }
    } else if prec >= 16 {
        comp
    } else {
        let neg = comp < 0;
        if neg {
            comp = -comp;
        }
        let unq = if comp == 0 {
            0
        } else if comp >= (1 << (prec - 1)) - 1 {
            0x7FFF
        } else {
            ((comp << 15) + 0x4000) >> (prec - 1)
        };
        if neg { -unq } else { unq }
    }
}

#[inline]
fn bc6h_finish_unquantize(comp: i32, signed: bool) -> u16 {
    if !signed {
        (((comp * 31) >> 6).clamp(0, 0x7BFF)) as u16
    } else {
        let scaled = if comp < 0 {
            -(((-comp) * 31) >> 5)
        } else {
            (comp * 31) >> 5
        };
        if scaled < 0 {
            ((-scaled).min(0x7BFF) as u16) | 0x8000
        } else {
            scaled.min(0x7BFF) as u16
        }
    }
}

fn decode_bc6h_block(b: &[u8], out: &mut [[u8; 4]; 16], signed: bool) {
    let mut br = Bits128::new(b);
    let mode_idx = match (br.v & 3) as u8 {
        0 => 0usize,
        1 => 1usize,
        _ => match (br.v & 0x1F) as u8 {
            0x02 => 2,
            0x06 => 3,
            0x0a => 4,
            0x0e => 5,
            0x12 => 6,
            0x16 => 7,
            0x1a => 8,
            0x1e => 9,
            0x03 => 10,
            0x07 => 11,
            0x0b => 12,
            0x0f => 13,
            _ => {
                *out = [[0, 0, 0, 255]; 16];
                return;
            }
        },
    };

    let m = &BC6H_MODES[mode_idx];
    let header_bits = if m.two_regions { 82usize } else { 65usize };
    let desc = &BC6H_DESC[mode_idx];
    let mut fields = [0u32; 16];
    for bit_idx in 0..header_bits {
        if ((br.v >> bit_idx) & 1) != 0 {
            let d = desc[bit_idx];
            let f = (d >> 4) as usize;
            let shift = (d & 0x0F) as u32;
            fields[f] |= 1u32 << shift;
        }
    }
    br.pos = header_bits as u32;

    let partition = (fields[2] & 0x1F) as usize;
    let mut ep = [[0i32; 3]; 4]; // [W=0.A, X=0.B, Y=1.A, Z=1.B][r, g, b]
    for ch in 0..3 {
        let base_f = 3 + ch * 4;
        ep[0][ch] = fields[base_f] as i32;
        ep[1][ch] = fields[base_f + 1] as i32;
        if m.two_regions {
            ep[2][ch] = fields[base_f + 2] as i32;
            ep[3][ch] = fields[base_f + 3] as i32;
        }
    }

    // Sign-extend & delta-untransform
    let ep_count = if m.two_regions { 4 } else { 2 };
    let mask = if m.ep_bits >= 32 { -1 } else { (1i32 << m.ep_bits) - 1 };
    for ch in 0..3 {
        if signed {
            ep[0][ch] = sign_extend(ep[0][ch], m.ep_bits);
        }
        if m.transformed {
            let db = m.delta_bits[ch];
            for e in 1..ep_count {
                let delta = sign_extend(ep[e][ch], db);
                let mut v = (ep[0][ch].wrapping_add(delta)) & mask;
                if signed {
                    v = sign_extend(v, m.ep_bits);
                }
                ep[e][ch] = v;
            }
        } else if signed {
            for e in 1..ep_count {
                ep[e][ch] = sign_extend(ep[e][ch], m.ep_bits);
            }
        }
    }

    // Unquantize endpoints
    for e in 0..ep_count {
        for ch in 0..3 {
            ep[e][ch] = bc6h_unquantize(ep[e][ch], m.ep_bits, signed);
        }
    }

    let idx_bits = if m.two_regions { 3u32 } else { 4u32 };
    let anchor1 = if m.two_regions { ANCHOR2[partition] as usize } else { 0 };
    for i in 0..16 {
        let is_anchor = i == 0 || (m.two_regions && i == anchor1);
        let idx = br.read(idx_bits - u32::from(is_anchor)) as usize;
        let subset = if m.two_regions { ((PART2[partition] >> i) & 1) as usize } else { 0 };
        let w = if m.two_regions { WEIGHTS_3[idx & 7] } else { WEIGHTS_4[idx & 15] };
        let e0 = ep[subset * 2];
        let e1 = ep[subset * 2 + 1];

        let mut rgb = [0.0f32; 3];
        for ch in 0..3 {
            let interp = ((64 - w) * e0[ch] + w * e1[ch] + 32) >> 6;
            let h16 = bc6h_finish_unquantize(interp, signed);
            rgb[ch] = f16_to_f32(h16);
        }
        let srgb = tonemap_hdr_rgb_to_srgb(rgb[0], rgb[1], rgb[2]);
        out[i] = [srgb[0], srgb[1], srgb[2], 255];
    }
}

pub(crate) fn decode_bc6h_uf16_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc6h_block(b, out, false);
}

pub(crate) fn decode_bc6h_sf16_block(b: &[u8], out: &mut [[u8; 4]; 16]) {
    decode_bc6h_block(b, out, true);
}
