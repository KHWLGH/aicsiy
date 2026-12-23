package radiance

import "testing"

func FuzzParseICC(f *testing.F) {
	f.Add(buildTestRGBICC("sRGB", [3]float64{0.436, 0.222, 0.014}, [3]float64{0.385, 0.717, 0.097}, [3]float64{0.143, 0.061, 0.714}, 2.2))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 2<<20 {
			return
		}
		_, _ = ParseICC(data)
	})
}
