//go:build !windows

package platform

import (
	"context"
	"image"
)

// CloudPlaceholderThumbnail 在非 Windows 平台始终返回 (nil, nil)，表示无 Shell 缩略图能力。
func CloudPlaceholderThumbnail(_ context.Context, _ string, _ int) (*image.NRGBA, error) {
	return nil, nil
}

// CachedShellThumbnail 在非 Windows 平台始终返回 (nil, nil)。
func CachedShellThumbnail(_ context.Context, _ string, _ int) (*image.NRGBA, error) {
	return nil, nil
}
