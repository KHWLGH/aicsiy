//go:build !windows

package decoder

import (
	"context"
	"image"
)

// HasFastRAWBackend reports whether the pure-Rust multi-core true-RAW companion DLL is active.
func HasFastRAWBackend() bool { return false }

// RAWBackendName returns the human-readable active RAW development engine label.
func RAWBackendName() string { return "Embedded Preview" }

// IsRAWFastProxyCandidate reports whether path should use fast half-size true-RAW first-paint.
func IsRAWFastProxyCandidate(string) bool { return false }

func decodeFastRAWFile(context.Context, string, bool) (*image.RGBA, int, int, bool) {
	return nil, 0, 0, false
}

func decodeFastRAW(context.Context, []byte, bool) (*image.RGBA, int, int, bool) {
	return nil, 0, 0, false
}
