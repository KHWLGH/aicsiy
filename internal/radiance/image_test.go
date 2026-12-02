package radiance

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestHLGReferenceAndPeak(t *testing.T) {
	src := image.NewGray16(image.Rect(0, 0, 2, 1))
	src.SetGray16(0, 0, color.Gray16{Y: 49151})
	src.SetGray16(1, 0, color.Gray16{Y: 65535})
	im := FromCICP(src, 9, 18).(*Image)
	for i, nits := range []float64{203, 1000} {
		r, g, b, a := im.Straight(i)
		for _, v := range []float64{r, g, b} {
			if math.Abs(v*White-nits) > 1 {
				t.Fatalf("sample %d: %.2f nits instead of %.0f", i, v*White, nits)
			}
		}
		if a != 1 {
			t.Fatalf("alpha=%v", a)
		}
	}
}
