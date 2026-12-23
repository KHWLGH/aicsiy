package imgmeta

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func FuzzReadBytes(f *testing.F) {
	if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "05_exif_orient6_p3.jpeg")); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4<<20 {
			return
		}
		_, _ = ReadBytes(data)
		_, _ = ExtractEmbeddedThumbReader(bytes.NewReader(data), int64(len(data)))
	})
}
