package radiance

import "math"

// Half converts float32 to IEEE-754 binary16 with round-to-nearest-even in pure integer ops.
func Half(v float32) uint16 {
	bits := math.Float32bits(v)
	sign := uint16((bits >> 16) & 0x8000)
	abs := bits & 0x7fffffff
	if abs > 0x7f800000 { // NaN
		return 0
	}
	if abs >= 0x477fe000 { // >= 65504 -> clamp to max finite half (avoid Inf in shaders)
		return sign | 0x7bff
	}
	if abs < 0x33000000 { // < 2^-25 -> underflows to signed zero
		return sign
	}
	if abs < 0x38800000 { // Subnormal half: [2^-25, 2^-14)
		shift := uint32(113 - (abs >> 23))
		mant := 0x00800000 | (abs & 0x007fffff)
		roundBit := uint32(1) << (shift - 1)
		oddBit := (mant >> shift) & 1
		return sign | uint16((mant+roundBit-1+oddBit)>>shift)
	}
	exp := ((abs >> 23) - 112) << 10
	mant := abs & 0x007fffff
	rounded := (mant + 0x00000fff + ((mant >> 13) & 1)) >> 13
	return sign | uint16(exp+rounded)
}
