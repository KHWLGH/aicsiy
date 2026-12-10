package decoder

import (
	"context"
	"image"
)

// developRAW decodes full-resolution camera RAW sensor pixels using OS-native codecs
// (e.g. Microsoft Raw Image Decoder / WIC on Windows) with zero CGo dependencies.
var developRAW func(context.Context, string, []byte) image.Image
