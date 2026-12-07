//go:build !windows

package resources

import _ "embed"

// IconPNG is the embedded 256x256 aicsiy application icon.
//
//go:embed icon.png
var IconPNG []byte
