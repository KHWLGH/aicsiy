//go:build !windows && !darwin && !linux

package decoder

import (
	"context"
	"image"
)

// HasFastRAWBackend reports whether the pure-Rust multi-core true-RAW companion library is active.
func HasFastRAWBackend() bool { return false }

// RAWBackendName returns the human-readable active RAW development engine label.
func RAWBackendName() string { return "Embedded Preview" }

// IsRAWFastProxyCandidate reports whether path should use fast half-size true-RAW first-paint.
func IsRAWFastProxyCandidate(string) bool { return false }

// ClearPreparedRAWCache is a no-op on targets without the native Rust RAW backend.
func ClearPreparedRAWCache() {}

const (
	RAWFlagDisableAutoExposure uint32 = 1 << 8
	RAWFlagChromaDenoise       uint32 = 1 << 9
)

func SetRAWDisableAutoExposure(bool) {}
func RAWDisableAutoExposure() bool   { return false }
func SetRAWChromaDenoise(bool)       {}
func RAWChromaDenoise() bool         { return false }

func decodeFastRAWFile(context.Context, string, bool) (*image.RGBA, int, int, uint32, bool) {
	return nil, 0, 0, 0, false
}

func decodeFastRAW(context.Context, []byte, bool) (*image.RGBA, int, int, uint32, bool) {
	return nil, 0, 0, 0, false
}

func decodeFastRAWWithGamut(context.Context, []byte, bool, uint32) (*image.RGBA, int, int, uint32, bool) {
	return nil, 0, 0, 0, false
}

func decodeFastRAW16(context.Context, []byte) (*image.NRGBA64, bool) {
	return nil, false
}

func decodeFastRAWFile16(context.Context, string) (*image.NRGBA64, bool) {
	return nil, false
}
