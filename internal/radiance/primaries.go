package radiance

import "math"

type matrix [3][3]float64

func (m matrix) mul(v [3]float64) (out [3]float64) {
	for i, row := range m {
		out[i] = row[0]*v[0] + row[1]*v[1] + row[2]*v[2]
	}
	return
}
func (m matrix) inverse() (out matrix, ok bool) {
	a, b, c := m[0], m[1], m[2]
	out = matrix{{b[1]*c[2] - b[2]*c[1], a[2]*c[1] - a[1]*c[2], a[1]*b[2] - a[2]*b[1]}, {b[2]*c[0] - b[0]*c[2], a[0]*c[2] - a[2]*c[0], a[2]*b[0] - a[0]*b[2]}, {b[0]*c[1] - b[1]*c[0], a[1]*c[0] - a[0]*c[1], a[0]*b[1] - a[1]*b[0]}}
	det := a[0]*out[0][0] + a[1]*out[1][0] + a[2]*out[2][0]
	if math.Abs(det) < 1e-12 || math.IsNaN(det) || math.IsInf(det, 0) {
		return matrix{}, false
	}
	for i := range out {
		for j := range out[i] {
			out[i][j] /= det
		}
	}
	return out, true
}

var xyzToSRGB = matrix{{3.2404542, -1.5371385, -.4985314}, {-.969266, 1.8760108, .041556}, {.0556434, -.2040259, 1.0572252}}
var bradford = matrix{{.8951, .2664, -.1614}, {-.7502, 1.7135, .0367}, {.0389, -.0685, 1.0296}}

// ConvertChromaticities transforms premultiplied EXR RGB to the D65 working
// space, including Bradford adaptation for a non-D65 source white.
func (im *Image) ConvertChromaticities(xy [8]float64) bool {
	var basis matrix
	for i := 0; i < 3; i++ {
		x, y := xy[2*i], xy[2*i+1]
		basis[0][i], basis[1][i], basis[2][i] = x, y, 1-x-y
	}
	inv, ok := basis.inverse()
	if !ok || xy[7] <= 0 {
		return false
	}
	white := [3]float64{xy[6] / xy[7], 1, (1 - xy[6] - xy[7]) / xy[7]}
	scales := inv.mul(white)
	sWhite, dWhite := bradford.mul(white), bradford.mul([3]float64{.95047, 1, 1.08883})
	back, _ := bradford.inverse()
	var transform matrix
	for col := 0; col < 3; col++ {
		xyz := bradford.mul([3]float64{basis[0][col] * scales[col], basis[1][col] * scales[col], basis[2][col] * scales[col]})
		for i := range xyz {
			if math.Abs(sWhite[i]) < 1e-12 {
				return false
			}
			xyz[i] *= dWhite[i] / sWhite[i]
		}
		v := xyzToSRGB.mul(back.mul(xyz))
		for i := range v {
			if math.IsNaN(v[i]) || math.IsInf(v[i], 0) {
				return false
			}
			transform[i][col] = v[i]
		}
	}
	for i := range im.R {
		v := transform.mul([3]float64{float64(im.R[i]), float64(im.G[i]), float64(im.B[i])})
		im.R[i], im.G[i], im.B[i] = float32(v[0]), float32(v[1]), float32(v[2])
	}
	return true
}
