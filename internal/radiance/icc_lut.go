package radiance

import (
	"encoding/binary"
	"image"
	"math"
	"sync"
)

// ICCLUT represents a parsed ICC v2 (mft1 / mft2) or ICC v4 (mAB / mBA) multi-dimensional
// color lookup table mapping InCh input channels to OutCh output channels.
type ICCLUT struct {
	InCh  int
	OutCh int
	// Optional 3x3 matrix + 3 offset (used by mft1/mft2 on input, or mAB/mBA on M-channels)
	HasMatrix bool
	Mat       matrix
	Offset    [3]float64
	// Optional 1D curves:
	//   - For mft1/mft2: InCurves applied before CLUT, OutCurves applied after CLUT
	//   - For mAB: ACurves -> CLUT -> MCurves -> Matrix -> BCurves
	//   - For mBA: BCurves -> Matrix -> MCurves -> CLUT -> ACurves
	IsV4      bool
	IsBToA    bool
	InCurves  [][]float64 // mft1/2 input tables OR v4 A-curves
	MidCurves [][]float64 // v4 M-curves
	OutCurves [][]float64 // mft1/2 output tables OR v4 B-curves
	// N-dimensional CLUT
	GridPts [4]int    // Grid size per input channel (up to 4D for CMYK)
	CLUT    []float64 // Flattened [g0][g1]...[g_{n-1}][OutCh] normalized [0..1]
}

// Eval evaluates the ICC LUT on normalized channel values in [0..1], returning normalized [0..1] outputs.
func (l *ICCLUT) Eval(in [4]float64) [3]float64 {
	if l == nil {
		return [3]float64{in[0], in[1], in[2]}
	}
	if !l.IsV4 {
		// ICC v2 mft1 / mft2 pipeline:
		// Optional 3x3 matrix (only when InCh == 3) -> Input 1D curves -> CLUT -> Output 1D curves.
		v := in
		if l.HasMatrix && l.InCh == 3 {
			m := l.Mat.mul([3]float64{v[0], v[1], v[2]})
			v[0], v[1], v[2] = clamp01F(m[0]), clamp01F(m[1]), clamp01F(m[2])
		}
		for c := 0; c < l.InCh && c < len(l.InCurves); c++ {
			v[c] = evalCurveTable(l.InCurves[c], v[c])
		}
		out := l.evalCLUT(v)
		for c := 0; c < l.OutCh && c < 3 && c < len(l.OutCurves); c++ {
			out[c] = evalCurveTable(l.OutCurves[c], out[c])
		}
		return out
	}

	if !l.IsBToA {
		// ICC v4 mAB (Device -> PCS): A-curves -> CLUT -> M-curves -> Matrix+Offset -> B-curves
		v := in
		for c := 0; c < l.InCh && c < len(l.InCurves); c++ {
			v[c] = evalCurveTable(l.InCurves[c], v[c])
		}
		var out [3]float64
		if len(l.CLUT) > 0 {
			out = l.evalCLUT(v)
		} else {
			out = [3]float64{v[0], v[1], v[2]}
		}
		for c := 0; c < 3 && c < len(l.MidCurves); c++ {
			out[c] = evalCurveTable(l.MidCurves[c], out[c])
		}
		if l.HasMatrix {
			m := l.Mat.mul(out)
			out = [3]float64{
				clamp01F(m[0] + l.Offset[0]),
				clamp01F(m[1] + l.Offset[1]),
				clamp01F(m[2] + l.Offset[2]),
			}
		}
		for c := 0; c < 3 && c < len(l.OutCurves); c++ {
			out[c] = evalCurveTable(l.OutCurves[c], out[c])
		}
		return out
	}

	// ICC v4 mBA (PCS -> Device): B-curves -> Matrix+Offset -> M-curves -> CLUT -> A-curves
	cur := [3]float64{in[0], in[1], in[2]}
	for c := 0; c < 3 && c < len(l.OutCurves); c++ {
		cur[c] = evalCurveTable(l.OutCurves[c], cur[c])
	}
	if l.HasMatrix {
		m := l.Mat.mul(cur)
		cur = [3]float64{
			clamp01F(m[0] + l.Offset[0]),
			clamp01F(m[1] + l.Offset[1]),
			clamp01F(m[2] + l.Offset[2]),
		}
	}
	for c := 0; c < 3 && c < len(l.MidCurves); c++ {
		cur[c] = evalCurveTable(l.MidCurves[c], cur[c])
	}
	out := cur
	if len(l.CLUT) > 0 {
		out = l.evalCLUT([4]float64{cur[0], cur[1], cur[2], 0})
	}
	for c := 0; c < 3 && c < len(l.InCurves); c++ {
		out[c] = evalCurveTable(l.InCurves[c], out[c])
	}
	return out
}

func (l *ICCLUT) evalCLUT(v [4]float64) [3]float64 {
	if len(l.CLUT) == 0 {
		return [3]float64{v[0], v[1], v[2]}
	}
	switch l.InCh {
	case 3:
		g0, g1, g2 := l.GridPts[0], l.GridPts[1], l.GridPts[2]
		if g0 < 2 || g1 < 2 || g2 < 2 {
			return [3]float64{v[0], v[1], v[2]}
		}
		p0 := clamp01F(v[0]) * float64(g0-1)
		p1 := clamp01F(v[1]) * float64(g1-1)
		p2 := clamp01F(v[2]) * float64(g2-1)
		i0, i1, i2 := min(int(p0), g0-2), min(int(p1), g1-2), min(int(p2), g2-2)
		f0, f1, f2 := p0-float64(i0), p1-float64(i1), p2-float64(i2)
		s2 := l.OutCh
		s1 := g2 * s2
		s0 := g1 * s1
		base := i0*s0 + i1*s1 + i2*s2
		var out [3]float64
		for c := 0; c < 3 && c < l.OutCh; c++ {
			c000 := l.CLUT[base+c]
			c001 := l.CLUT[base+s2+c]
			c010 := l.CLUT[base+s1+c]
			c011 := l.CLUT[base+s1+s2+c]
			c100 := l.CLUT[base+s0+c]
			c101 := l.CLUT[base+s0+s2+c]
			c110 := l.CLUT[base+s0+s1+c]
			c111 := l.CLUT[base+s0+s1+s2+c]
			c00 := c000 + (c001-c000)*f2
			c01 := c010 + (c011-c010)*f2
			c10 := c100 + (c101-c100)*f2
			c11 := c110 + (c111-c110)*f2
			c0 := c00 + (c01-c00)*f1
			c1 := c10 + (c11-c10)*f1
			out[c] = c0 + (c1-c0)*f0
		}
		return out
	case 4:
		g0, g1, g2, g3 := l.GridPts[0], l.GridPts[1], l.GridPts[2], l.GridPts[3]
		if g0 < 2 || g1 < 2 || g2 < 2 || g3 < 2 {
			return [3]float64{}
		}
		p0 := clamp01F(v[0]) * float64(g0-1)
		p1 := clamp01F(v[1]) * float64(g1-1)
		p2 := clamp01F(v[2]) * float64(g2-1)
		p3 := clamp01F(v[3]) * float64(g3-1)
		i0, i1, i2, i3 := min(int(p0), g0-2), min(int(p1), g1-2), min(int(p2), g2-2), min(int(p3), g3-2)
		f0, f1, f2, f3 := p0-float64(i0), p1-float64(i1), p2-float64(i2), p3-float64(i3)
		s3 := l.OutCh
		s2 := g3 * s3
		s1 := g2 * s2
		s0 := g1 * s1
		base := i0*s0 + i1*s1 + i2*s2 + i3*s3
		w0 := [2]float64{1 - f0, f0}
		w1 := [2]float64{1 - f1, f1}
		w2 := [2]float64{1 - f2, f2}
		w3 := [2]float64{1 - f3, f3}
		var out [3]float64
		for d0 := 0; d0 < 2; d0++ {
			for d1 := 0; d1 < 2; d1++ {
				w01 := w0[d0] * w1[d1]
				for d2 := 0; d2 < 2; d2++ {
					w012 := w01 * w2[d2]
					off := base + d0*s0 + d1*s1 + d2*s2
					wA := w012 * w3[0]
					wB := w012 * w3[1]
					for c := 0; c < 3 && c < l.OutCh; c++ {
						out[c] += l.CLUT[off+c]*wA + l.CLUT[off+s3+c]*wB
					}
				}
			}
		}
		return out
	default:
		return [3]float64{v[0], v[1], v[2]}
	}
}

func evalCurveTable(tbl []float64, x float64) float64 {
	n := len(tbl)
	if n == 0 {
		return clamp01F(x)
	}
	if n == 1 {
		return tbl[0]
	}
	pos := clamp01F(x) * float64(n-1)
	lo := int(pos)
	if lo >= n-1 {
		return tbl[n-1]
	}
	frac := pos - float64(lo)
	return tbl[lo]*(1-frac) + tbl[lo+1]*frac
}

func clamp01F(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// parseICCLUT parses ICC v2 mft1/mft2 and ICC v4 mAB/mBA tags.
func parseICCLUT(b []byte) (*ICCLUT, bool) {
	if len(b) < 16 {
		return nil, false
	}
	switch string(b[0:4]) {
	case "mft1":
		return parseMFT1(b)
	case "mft2":
		return parseMFT2(b)
	case "mAB ":
		return parseMAB(b, false)
	case "mBA ":
		return parseMAB(b, true)
	default:
		return nil, false
	}
}

func isIdentityMat(m matrix) bool {
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1.0
			}
			if math.Abs(m[i][j]-want) > 1e-4 {
				return false
			}
		}
	}
	return true
}

func parseMFT1(b []byte) (*ICCLUT, bool) {
	if len(b) < 48 {
		return nil, false
	}
	inCh := int(b[8])
	outCh := int(b[9])
	grid := int(b[10])
	if (inCh != 3 && inCh != 4) || outCh != 3 || grid < 2 || grid > 65 {
		return nil, false
	}
	l := &ICCLUT{InCh: inCh, OutCh: outCh}
	for i := 0; i < inCh; i++ {
		l.GridPts[i] = grid
	}
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			off := 12 + (r*3+c)*4
			l.Mat[r][c] = s15Fixed16(b[off : off+4])
		}
	}
	l.HasMatrix = !isIdentityMat(l.Mat)

	clutNodes := 1
	for i := 0; i < inCh; i++ {
		clutNodes *= grid
	}
	inBytes := inCh * 256
	clutBytes := clutNodes * outCh
	outBytes := outCh * 256
	if 48+inBytes+clutBytes+outBytes > len(b) {
		return nil, false
	}

	pos := 48
	l.InCurves = make([][]float64, inCh)
	for c := 0; c < inCh; c++ {
		tbl := make([]float64, 256)
		for i := 0; i < 256; i++ {
			tbl[i] = float64(b[pos+i]) / 255.0
		}
		l.InCurves[c] = tbl
		pos += 256
	}
	l.CLUT = make([]float64, clutBytes)
	for i := 0; i < clutBytes; i++ {
		l.CLUT[i] = float64(b[pos+i]) / 255.0
	}
	pos += clutBytes
	l.OutCurves = make([][]float64, outCh)
	for c := 0; c < outCh; c++ {
		tbl := make([]float64, 256)
		for i := 0; i < 256; i++ {
			tbl[i] = float64(b[pos+i]) / 255.0
		}
		l.OutCurves[c] = tbl
		pos += 256
	}
	return l, true
}

func parseMFT2(b []byte) (*ICCLUT, bool) {
	if len(b) < 52 {
		return nil, false
	}
	inCh := int(b[8])
	outCh := int(b[9])
	grid := int(b[10])
	inEnt := int(binary.BigEndian.Uint16(b[48:50]))
	outEnt := int(binary.BigEndian.Uint16(b[50:52]))
	if (inCh != 3 && inCh != 4) || outCh != 3 || grid < 2 || grid > 65 || inEnt < 2 || inEnt > 4096 || outEnt < 2 || outEnt > 4096 {
		return nil, false
	}
	l := &ICCLUT{InCh: inCh, OutCh: outCh}
	for i := 0; i < inCh; i++ {
		l.GridPts[i] = grid
	}
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			off := 12 + (r*3+c)*4
			l.Mat[r][c] = s15Fixed16(b[off : off+4])
		}
	}
	l.HasMatrix = !isIdentityMat(l.Mat)

	clutNodes := 1
	for i := 0; i < inCh; i++ {
		clutNodes *= grid
	}
	if clutNodes > 2_000_000 {
		return nil, false
	}
	inBytes := inCh * inEnt * 2
	clutSamples := clutNodes * outCh
	clutBytes := clutSamples * 2
	outBytes := outCh * outEnt * 2
	if 52+inBytes+clutBytes+outBytes > len(b) {
		return nil, false
	}

	pos := 52
	l.InCurves = make([][]float64, inCh)
	for c := 0; c < inCh; c++ {
		tbl := make([]float64, inEnt)
		for i := 0; i < inEnt; i++ {
			tbl[i] = float64(binary.BigEndian.Uint16(b[pos+i*2:pos+i*2+2])) / 65535.0
		}
		l.InCurves[c] = tbl
		pos += inEnt * 2
	}
	l.CLUT = make([]float64, clutSamples)
	for i := 0; i < clutSamples; i++ {
		l.CLUT[i] = float64(binary.BigEndian.Uint16(b[pos+i*2:pos+i*2+2])) / 65535.0
	}
	pos += clutBytes
	l.OutCurves = make([][]float64, outCh)
	for c := 0; c < outCh; c++ {
		tbl := make([]float64, outEnt)
		for i := 0; i < outEnt; i++ {
			tbl[i] = float64(binary.BigEndian.Uint16(b[pos+i*2:pos+i*2+2])) / 65535.0
		}
		l.OutCurves[c] = tbl
		pos += outEnt * 2
	}
	return l, true
}

func parseMAB(b []byte, isBToA bool) (*ICCLUT, bool) {
	if len(b) < 32 {
		return nil, false
	}
	inCh := int(b[8])
	outCh := int(b[9])
	if (inCh != 3 && inCh != 4) || outCh != 3 {
		return nil, false
	}
	offB := int(binary.BigEndian.Uint32(b[12:16]))
	offMat := int(binary.BigEndian.Uint32(b[16:20]))
	offM := int(binary.BigEndian.Uint32(b[20:24]))
	offCLUT := int(binary.BigEndian.Uint32(b[24:28]))
	offA := int(binary.BigEndian.Uint32(b[28:32]))

	l := &ICCLUT{InCh: inCh, OutCh: outCh, IsV4: true, IsBToA: isBToA}

	if offMat >= 32 && offMat+48 <= len(b) {
		for r := 0; r < 3; r++ {
			for c := 0; c < 3; c++ {
				o := offMat + (r*3+c)*4
				l.Mat[r][c] = s15Fixed16(b[o : o+4])
			}
		}
		for i := 0; i < 3; i++ {
			o := offMat + 36 + i*4
			l.Offset[i] = s15Fixed16(b[o : o+4])
		}
		l.HasMatrix = !isIdentityMat(l.Mat) || l.Offset != [3]float64{}
	}

	if offB >= 32 && offB < len(b) {
		bCount := outCh
		if isBToA {
			bCount = inCh
		}
		if curves, ok := parseCurveSequence(b[offB:], bCount); ok {
			l.OutCurves = curves
		}
	}
	if offM >= 32 && offM < len(b) {
		if curves, ok := parseCurveSequence(b[offM:], 3); ok {
			l.MidCurves = curves
		}
	}
	if offA >= 32 && offA < len(b) {
		aCount := inCh
		if isBToA {
			aCount = outCh
		}
		if curves, ok := parseCurveSequence(b[offA:], aCount); ok {
			l.InCurves = curves
		}
	}
	if offCLUT >= 32 && offCLUT+20 <= len(b) {
		cb := b[offCLUT:]
		nodes := 1
		for i := 0; i < inCh; i++ {
			gp := int(cb[i])
			if gp < 2 || gp > 65 {
				return nil, false
			}
			l.GridPts[i] = gp
			nodes *= gp
		}
		prec := int(cb[16])
		if (prec != 1 && prec != 2) || nodes > 2_000_000 {
			return nil, false
		}
		samples := nodes * outCh
		if 20+samples*prec > len(cb) {
			return nil, false
		}
		l.CLUT = make([]float64, samples)
		data := cb[20:]
		if prec == 1 {
			for i := 0; i < samples; i++ {
				l.CLUT[i] = float64(data[i]) / 255.0
			}
		} else {
			for i := 0; i < samples; i++ {
				l.CLUT[i] = float64(binary.BigEndian.Uint16(data[i*2:i*2+2])) / 65535.0
			}
		}
	}
	if len(l.CLUT) == 0 && !l.HasMatrix && len(l.OutCurves) == 0 {
		return nil, false
	}
	return l, true
}

func parseCurveSequence(b []byte, count int) ([][]float64, bool) {
	out := make([][]float64, 0, count)
	pos := 0
	for i := 0; i < count; i++ {
		if pos+12 > len(b) {
			return nil, false
		}
		tag := string(b[pos : pos+4])
		var sz int
		switch tag {
		case "curv":
			cnt := int(binary.BigEndian.Uint32(b[pos+8 : pos+12]))
			sz = 12 + cnt*2
		case "para":
			fnType := int(binary.BigEndian.Uint16(b[pos+8 : pos+10]))
			need := []int{1, 3, 4, 5, 7}
			if fnType >= len(need) {
				return nil, false
			}
			sz = 12 + need[fnType]*4
		default:
			return nil, false
		}
		if pos+sz > len(b) {
			return nil, false
		}
		trc, ok := parseICCTRC(b[pos : pos+sz])
		if !ok {
			return nil, false
		}
		tbl := make([]float64, 256)
		copy(tbl, trc.inLUT[:])
		out = append(out, tbl)
		pos += sz
		if rem := pos & 3; rem != 0 {
			pos += 4 - rem
		}
	}
	return out, true
}

// ICC PCS XYZ encoding scales [0..1.99997] into [0..1] (u1Fixed15: value * 65535 / 32768).
const iccXYZMax = 65535.0 / 32768.0

func pcsToXYZD50(pcs string, v [3]float64, isV4 bool) [3]float64 {
	if pcs == "Lab " {
		var L, a, b float64
		if isV4 {
			L = v[0] * 100.0
			a = v[1]*255.0 - 128.0
			b = v[2]*255.0 - 128.0
		} else {
			// ICC v2 16-bit Lab encoding: L = 0..100*(65535/65280), a/b = -128..+127.996
			L = v[0] * (100.0 * 65535.0 / 65280.0)
			a = v[1]*(255.0*65535.0/65280.0) - 128.0
			b = v[2]*(255.0*65535.0/65280.0) - 128.0
		}
		return labToXYZD50(L, a, b)
	}
	return [3]float64{v[0] * iccXYZMax, v[1] * iccXYZMax, v[2] * iccXYZMax}
}

func xyzD50ToPCS(pcs string, xyz [3]float64, isV4 bool) [3]float64 {
	if pcs == "Lab " {
		L, a, b := xyzD50ToLab(xyz)
		if isV4 {
			return [3]float64{clamp01F(L / 100.0), clamp01F((a + 128.0) / 255.0), clamp01F((b + 128.0) / 255.0)}
		}
		return [3]float64{
			clamp01F(L / (100.0 * 65535.0 / 65280.0)),
			clamp01F((a + 128.0) / (255.0 * 65535.0 / 65280.0)),
			clamp01F((b + 128.0) / (255.0 * 65535.0 / 65280.0)),
		}
	}
	return [3]float64{
		clamp01F(xyz[0] / iccXYZMax),
		clamp01F(xyz[1] / iccXYZMax),
		clamp01F(xyz[2] / iccXYZMax),
	}
}

func labToXYZD50(L, a, b float64) [3]float64 {
	const (
		xn = 0.96422
		yn = 1.00000
		zn = 0.82521
		ep = 216.0 / 24389.0
		ka = 24389.0 / 27.0
	)
	fy := (L + 16.0) / 116.0
	fx := fy + a/500.0
	fz := fy - b/200.0
	invF := func(t float64) float64 {
		t3 := t * t * t
		if t3 > ep {
			return t3
		}
		return (116.0*t - 16.0) / ka
	}
	return [3]float64{xn * invF(fx), yn * invF(fy), zn * invF(fz)}
}

func xyzD50ToLab(xyz [3]float64) (L, a, b float64) {
	const (
		xn = 0.96422
		yn = 1.00000
		zn = 0.82521
		ep = 216.0 / 24389.0
		ka = 24389.0 / 27.0
	)
	fwdF := func(t float64) float64 {
		if t > ep {
			return math.Cbrt(t)
		}
		return (ka*t + 16.0) / 116.0
	}
	fx := fwdF(max(0, xyz[0]/xn))
	fy := fwdF(max(0, xyz[1]/yn))
	fz := fwdF(max(0, xyz[2]/zn))
	return 116.0*fy - 16.0, 500.0 * (fx - fy), 200.0 * (fy - fz)
}

// rgbToXYZD50 maps normalized [0..1] RGB through Matrix+TRC or A2B0 LUT into CIE XYZ D50.
func (p *ICCProfile) rgbToXYZD50(r, g, b float64) [3]float64 {
	if p == nil || p.IsSRGB() {
		return srgbToXYZD50.mul([3]float64{Linear(r), Linear(g), Linear(b)})
	}
	if p.HasMatrix {
		lr := evalLUT256(&p.InLUT[0], r)
		lg := evalLUT256(&p.InLUT[1], g)
		lb := evalLUT256(&p.InLUT[2], b)
		return p.ToXYZD50.mul([3]float64{lr, lg, lb})
	}
	if p.A2B0 != nil && p.A2B0.InCh == 3 {
		pcs := p.A2B0.Eval([4]float64{r, g, b, 0})
		return pcsToXYZD50(p.PCS, pcs, p.A2B0.IsV4)
	}
	return srgbToXYZD50.mul([3]float64{Linear(r), Linear(g), Linear(b)})
}

// xyzD50ToRGB maps CIE XYZ D50 into normalized [0..1] display RGB through Matrix+TRC or B2A0 LUT.
func (p *ICCProfile) xyzD50ToRGB(xyz [3]float64) [3]float64 {
	if p == nil || p.IsSRGB() {
		lin := xyzD50ToSRGB.mul(xyz)
		return [3]float64{SRGB(clamp01F(lin[0])), SRGB(clamp01F(lin[1])), SRGB(clamp01F(lin[2]))}
	}
	if p.HasMatrix {
		lin := p.FromXYZD50.mul(xyz)
		return [3]float64{
			float64(p.OutLUT[0][int(clamp01F(lin[0])*4096.0+0.5)]) / 255.0,
			float64(p.OutLUT[1][int(clamp01F(lin[1])*4096.0+0.5)]) / 255.0,
			float64(p.OutLUT[2][int(clamp01F(lin[2])*4096.0+0.5)]) / 255.0,
		}
	}
	if p.B2A0 != nil && p.B2A0.InCh == 3 {
		pcs := xyzD50ToPCS(p.PCS, xyz, p.B2A0.IsV4)
		return p.B2A0.Eval([4]float64{pcs[0], pcs[1], pcs[2], 0})
	}
	lin := xyzD50ToSRGB.mul(xyz)
	return [3]float64{SRGB(clamp01F(lin[0])), SRGB(clamp01F(lin[1])), SRGB(clamp01F(lin[2]))}
}

func evalLUT256(lut *[256]float64, x float64) float64 {
	pos := clamp01F(x) * 255.0
	lo := int(pos)
	if lo >= 255 {
		return lut[255]
	}
	frac := pos - float64(lo)
	return lut[lo]*(1-frac) + lut[lo+1]*frac
}

const lut3DGrid = 17

// buildLUT3DTransform precomputes a cache-friendly 17x17x17 3D RGB LUT for any source/destination
// ICC pair where at least one side uses an A2B0/B2A0 multi-dimensional LUT profile.
func buildLUT3DTransform(srcICC, dstICC *ICCProfile) *ICCTransform {
	tbl := new([lut3DGrid * lut3DGrid * lut3DGrid][3]uint8)
	const inv = 1.0 / float64(lut3DGrid-1)
	for ri := 0; ri < lut3DGrid; ri++ {
		r := float64(ri) * inv
		for gi := 0; gi < lut3DGrid; gi++ {
			g := float64(gi) * inv
			for bi := 0; bi < lut3DGrid; bi++ {
				b := float64(bi) * inv
				xyz := srcICC.rgbToXYZD50(r, g, b)
				out := dstICC.xyzD50ToRGB(xyz)
				idx := (ri*lut3DGrid+gi)*lut3DGrid + bi
				tbl[idx][0] = uint8(clamp01F(out[0])*255.0 + 0.5)
				tbl[idx][1] = uint8(clamp01F(out[1])*255.0 + 0.5)
				tbl[idx][2] = uint8(clamp01F(out[2])*255.0 + 0.5)
			}
		}
	}
	return &ICCTransform{lut3D: tbl}
}

func (t *ICCTransform) evalLUT3D(r8, g8, b8 uint8) (uint8, uint8, uint8) {
	const scale = float64(lut3DGrid-1) / 255.0
	pr, pg, pb := float64(r8)*scale, float64(g8)*scale, float64(b8)*scale
	ir, ig, ib := min(int(pr), lut3DGrid-2), min(int(pg), lut3DGrid-2), min(int(pb), lut3DGrid-2)
	fr, fg, fb := pr-float64(ir), pg-float64(ig), pb-float64(ib)
	const s1 = lut3DGrid
	const s0 = lut3DGrid * lut3DGrid
	base := ir*s0 + ig*s1 + ib
	tbl := t.lut3D
	var res [3]uint8
	for c := 0; c < 3; c++ {
		c000 := float64(tbl[base][c])
		c001 := float64(tbl[base+1][c])
		c010 := float64(tbl[base+s1][c])
		c011 := float64(tbl[base+s1+1][c])
		c100 := float64(tbl[base+s0][c])
		c101 := float64(tbl[base+s0+1][c])
		c110 := float64(tbl[base+s0+s1][c])
		c111 := float64(tbl[base+s0+s1+1][c])
		c00 := c000 + (c001-c000)*fb
		c01 := c010 + (c011-c010)*fb
		c10 := c100 + (c101-c100)*fb
		c11 := c110 + (c111-c110)*fb
		c0 := c00 + (c01-c00)*fg
		c1 := c10 + (c11-c10)*fg
		res[c] = uint8(min(max(c0+(c1-c0)*fr+0.5, 0), 255))
	}
	return res[0], res[1], res[2]
}

// ApplyCMYKICC converts a CMYK *image.CMYK buffer into premultiplied *image.RGBA using the
// image's embedded CMYK ICC profile (A2B0 4D CLUT -> active display space) when present.
// Returns (nil, "") when no usable CMYK ICC profile exists so callers fall back cleanly.
func ApplyCMYKICC(src *image.CMYK, rawData []byte) (*image.RGBA, string) {
	if src == nil || len(rawData) < 12 || !ColorManagementEnabled() {
		return nil, ""
	}
	iccBytes := ExtractICC(rawData)
	if len(iccBytes) < 132 {
		return nil, ""
	}
	p, ok := ParseICC(iccBytes)
	if !ok || p.ColorSpace != "CMYK" || p.A2B0 == nil || p.A2B0.InCh != 4 {
		return nil, ""
	}
	dstProf := EffectiveDisplayICCProfile()
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := src.Pix[y*src.Stride : y*src.Stride+w*4]
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			for i := 0; i < w*4; i += 4 {
				cmyk := [4]float64{
					float64(srow[i+0]) / 255.0,
					float64(srow[i+1]) / 255.0,
					float64(srow[i+2]) / 255.0,
					float64(srow[i+3]) / 255.0,
				}
				pcs := p.A2B0.Eval(cmyk)
				xyz := pcsToXYZD50(p.PCS, pcs, p.A2B0.IsV4)
				rgb := dstProf.xyzD50ToRGB(xyz)
				drow[i+0] = uint8(clamp01F(rgb[0])*255.0 + 0.5)
				drow[i+1] = uint8(clamp01F(rgb[1])*255.0 + 0.5)
				drow[i+2] = uint8(clamp01F(rgb[2])*255.0 + 0.5)
				drow[i+3] = 255
			}
		}
	})
	return out, p.Description
}

// ConvertImageToSRGB converts an SDR image tagged with iccBytes into standard sRGB when
// exporting to a format that cannot carry an ICC profile (e.g. AVIF / JXL / BMP) or when
// ICC preservation is disabled, preventing wide-gamut photos from washing out.
func ConvertImageToSRGB(src image.Image, iccBytes []byte) image.Image {
	if src == nil || len(iccBytes) < 132 {
		return src
	}
	if _, hdr := src.(*Image); hdr {
		return src
	}
	p, ok := ParseICC(iccBytes)
	if !ok || p.IsSRGB() {
		return src
	}
	if p.ColorSpace == "CMYK" {
		if cm, ok := src.(*image.CMYK); ok && p.A2B0 != nil && p.A2B0.InCh == 4 {
			b := cm.Bounds()
			w, h := b.Dx(), b.Dy()
			out := image.NewNRGBA(image.Rect(0, 0, w, h))
			runICCRows(h, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					srow := cm.Pix[y*cm.Stride : y*cm.Stride+w*4]
					drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
					for i := 0; i < w*4; i += 4 {
						pcs := p.A2B0.Eval([4]float64{
							float64(srow[i+0]) / 255.0,
							float64(srow[i+1]) / 255.0,
							float64(srow[i+2]) / 255.0,
							float64(srow[i+3]) / 255.0,
						})
						xyz := pcsToXYZD50(p.PCS, pcs, p.A2B0.IsV4)
						rgb := (*ICCProfile)(nil).xyzD50ToRGB(xyz)
						drow[i+0] = uint8(clamp01F(rgb[0])*255.0 + 0.5)
						drow[i+1] = uint8(clamp01F(rgb[1])*255.0 + 0.5)
						drow[i+2] = uint8(clamp01F(rgb[2])*255.0 + 0.5)
						drow[i+3] = 255
					}
				}
			})
			return out
		}
		return src
	}

	xf := BuildColorTransform(p, nil) // target = sRGB
	if xf.IsNoop() {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	read := StraightSampler(src)
	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			for x := 0; x < w; x++ {
				px := read(b.Min.X+x, b.Min.Y+y)
				r8, g8, b8, a8 := uint8(px.R>>8), uint8(px.G>>8), uint8(px.B>>8), uint8(px.A>>8)
				if a8 > 0 {
					r8, g8, b8 = xf.evalPixel(r8, g8, b8)
				}
				o := x * 4
				drow[o+0], drow[o+1], drow[o+2], drow[o+3] = r8, g8, b8, a8
			}
		}
	})
	return out
}

var (
	floatSwapMu     sync.RWMutex
	floatSwapActive bool
)

// SetFloatSwapChainActive records whether the window swap chain has upgraded to FP16 scRGB
// (DXGI_COLOR_SPACE_RGB_FULL_G10_NONE_P709). When true, DWM handles monitor gamut mapping and
// SDR ICC transforms must target sRGB/scRGB to avoid double color management.
func SetFloatSwapChainActive(active bool) bool {
	floatSwapMu.Lock()
	changed := floatSwapActive != active
	floatSwapActive = active
	floatSwapMu.Unlock()
	return changed
}

// EffectiveDisplayICCProfile returns the active display target ICC profile, or nil (sRGB/scRGB)
// whenever FP16 scRGB swap chain is active.
func EffectiveDisplayICCProfile() *ICCProfile {
	floatSwapMu.RLock()
	fp := floatSwapActive
	floatSwapMu.RUnlock()
	if fp {
		return nil
	}
	return DisplayICCProfile()
}
