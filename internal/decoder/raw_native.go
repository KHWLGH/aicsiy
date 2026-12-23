package decoder

import (
	"context"
	"image"
)

// developRAW decodes full-resolution camera RAW sensor pixels using OS-native codecs
// (e.g. Microsoft Raw Image Decoder / WIC on Windows) with zero CGo dependencies.
// When orient (1..8) is fused directly into the decode pass, the second return value is true.
var developRAW func(ctx context.Context, path string, data []byte, orient int) (img image.Image, oriented bool)
