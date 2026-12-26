package radiance

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"runtime"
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
	IsV2Lab16 bool // True ONLY for ICC v2 16-bit mft2 (lut16Type); false for 8-bit mft1 and v4 mAB/mBA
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
		fr, fg, fb := p0-float64(i0), p1-float64(i1), p2-float64(i2)
		s2 := l.OutCh
		s1 := g2 * s2
		s0 := g1 * s1
		base := i0*s0 + i1*s1 + i2*s2
		clut := l.CLUT
		var out [3]float64
		for c := 0; c < 3 && c < l.OutCh; c++ {
			b0 := base + c
			c000 := clut[b0]
			c111 := clut[b0+s0+s1+s2]
			if fr >= fg {
				if fg >= fb {
					out[c] = (1-fr)*c000 + (fr-fg)*clut[b0+s0] + (fg-fb)*clut[b0+s0+s1] + fb*c111
				} else if fr >= fb {
					out[c] = (1-fr)*c000 + (fr-fb)*clut[b0+s0] + (fb-fg)*clut[b0+s0+s2] + fg*c111
				} else {
					out[c] = (1-fb)*c000 + (fb-fr)*clut[b0+s2] + (fr-fg)*clut[b0+s0+s2] + fg*c111
				}
			} else {
				if fb >= fg {
					out[c] = (1-fb)*c000 + (fb-fg)*clut[b0+s2] + (fg-fr)*clut[b0+s1+s2] + fr*c111
				} else if fb >= fr {
					out[c] = (1-fg)*c000 + (fg-fb)*clut[b0+s1] + (fb-fr)*clut[b0+s1+s2] + fr*c111
				} else {
					out[c] = (1-fg)*c000 + (fg-fr)*clut[b0+s1] + (fr-fb)*clut[b0+s0+s1] + fb*c111
				}
			}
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
		clut := l.CLUT
		var out [3]float64
		for c := 0; c < 3 && c < l.OutCh; c++ {
			b0 := base + c
			c000 := clut[b0] + (clut[b0+s3]-clut[b0])*f3
			c001 := clut[b0+s2] + (clut[b0+s2+s3]-clut[b0+s2])*f3
			c010 := clut[b0+s1] + (clut[b0+s1+s3]-clut[b0+s1])*f3
			c011 := clut[b0+s1+s2] + (clut[b0+s1+s2+s3]-clut[b0+s1+s2])*f3
			b1 := b0 + s0
			c100 := clut[b1] + (clut[b1+s3]-clut[b1])*f3
			c101 := clut[b1+s2] + (clut[b1+s2+s3]-clut[b1+s2])*f3
			c110 := clut[b1+s1] + (clut[b1+s1+s3]-clut[b1+s1])*f3
			c111 := clut[b1+s1+s2] + (clut[b1+s1+s2+s3]-clut[b1+s1+s2])*f3
			c00 := c000 + (c001-c000)*f2
			c01 := c010 + (c011-c010)*f2
			c10 := c100 + (c101-c100)*f2
			c11 := c110 + (c111-c110)*f2
			c0 := c00 + (c01-c00)*f1
			c1 := c10 + (c11-c10)*f1
			out[c] = c0 + (c1-c0)*f0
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
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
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
	l := &ICCLUT{InCh: inCh, OutCh: outCh, IsV2Lab16: true}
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
			if cnt < 0 || cnt > (len(b)-pos-12)/2 {
				return nil, false
			}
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
		eval, _, ok := evalICCTRCFunc(b[pos : pos+sz])
		if !ok {
			return nil, false
		}
		tbl := make([]float64, 1024)
		for j := 0; j < 1024; j++ {
			tbl[j] = clamp01F(eval(float64(j) / 1023.0))
		}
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

func pcsToXYZD50(pcs string, v [3]float64, isV2Lab16 bool) [3]float64 {
	if pcs == "Lab " {
		var L, a, b float64
		if isV2Lab16 {
			// ICC v2 16-bit Lab (mft2) encoding: L = 0..100*(65535/65280), a/b = -128..+127.996
			L = v[0] * (100.0 * 65535.0 / 65280.0)
			a = v[1]*(255.0*65535.0/65280.0) - 128.0
			b = v[2]*(255.0*65535.0/65280.0) - 128.0
		} else {
			// ICC v2 8-bit Lab (mft1) and ICC v4 (mAB/mBA): L = 0..100, a/b = -128..+127
			L = v[0] * 100.0
			a = v[1]*255.0 - 128.0
			b = v[2]*255.0 - 128.0
		}
		return labToXYZD50(L, a, b)
	}
	return [3]float64{v[0] * iccXYZMax, v[1] * iccXYZMax, v[2] * iccXYZMax}
}

func xyzD50ToPCS(pcs string, xyz [3]float64, isV2Lab16 bool) [3]float64 {
	if pcs == "Lab " {
		L, a, b := xyzD50ToLab(xyz)
		if isV2Lab16 {
			return [3]float64{
				clamp01F(L / (100.0 * 65535.0 / 65280.0)),
				clamp01F((a + 128.0) / (255.0 * 65535.0 / 65280.0)),
				clamp01F((b + 128.0) / (255.0 * 65535.0 / 65280.0)),
			}
		}
		return [3]float64{clamp01F(L / 100.0), clamp01F((a + 128.0) / 255.0), clamp01F((b + 128.0) / 255.0)}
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

func applyBPCXYZ(xyz [3]float64, srcBP, dstBP float64) [3]float64 {
	if math.Abs(srcBP-dstBP) <= 0.0005 || srcBP >= 0.9 || dstBP >= 0.9 {
		return xyz
	}
	scale := (1.0 - dstBP) / (1.0 - srcBP)
	offset := (dstBP - srcBP) / (1.0 - srcBP)
	return [3]float64{
		max(0, xyz[0]*scale+0.96422*offset),
		max(0, xyz[1]*scale+offset),
		max(0, xyz[2]*scale+0.82521*offset),
	}
}

func evalInTRC(fine *[1025]float64, coarse *[4097]float64, x float64) float64 {
	x = clamp01F(x)
	const fineMax = 1.0 / 64.0
	if x <= fineMax {
		pos := x * 65536.0
		lo := min(int(pos), 1023)
		frac := pos - float64(lo)
		return fine[lo]*(1-frac) + fine[lo+1]*frac
	}
	pos := x * 4096.0
	lo := min(int(pos), 4095)
	frac := pos - float64(lo)
	return coarse[lo]*(1-frac) + coarse[lo+1]*frac
}

func evalOutTRC16(lut16 *[4097]float64, lut8 *[4097]uint8, lin float64) float64 {
	if !(lin > 0) {
		return 0
	}
	if lin >= 1 {
		if lut16[4096] > 0 {
			return lut16[4096]
		}
		return float64(lut8[4096]) / 255.0
	}
	pos := math.Sqrt(lin) * 4096.0
	lo := min(int(pos), 4095)
	frac := pos - float64(lo)
	if lut16[4096] > 0 {
		return lut16[lo]*(1-frac) + lut16[lo+1]*frac
	}
	return (float64(lut8[lo])*(1-frac) + float64(lut8[lo+1])*frac) / 255.0
}

func (p *ICCProfile) hasAnyTable() bool {
	if p == nil {
		return false
	}
	return p.A2B0 != nil || p.A2B1 != nil || p.B2A0 != nil || p.B2A1 != nil ||
		p.D2B0 != nil || p.D2B1 != nil || p.B2D0 != nil || p.B2D1 != nil
}

// selectForward3Ch selects the preferred 3-in, 3-out forward pipeline (Device -> PCS) for intent.
// Priority follows intent first (Perceptual: D2B0 -> A2B0 -> D2B1 -> A2B1;
// Relative+BPC: D2B1 -> A2B1 -> D2B0 -> A2B0), preferring floating-point MPE over fixed-point LUT
// within the same intent.
func (p *ICCProfile) selectForward3Ch(intent RenderIntent) (*ICCMPE, *ICCLUT) {
	if p == nil {
		return nil, nil
	}
	validMPE := func(m *ICCMPE) bool { return m != nil && m.InCh == 3 && m.OutCh == 3 }
	validLUT := func(l *ICCLUT) bool { return l != nil && l.InCh == 3 && l.OutCh == 3 }
	if intent == IntentPerceptual {
		if validMPE(p.D2B0) {
			return p.D2B0, nil
		}
		if validLUT(p.A2B0) {
			return nil, p.A2B0
		}
		if validMPE(p.D2B1) {
			return p.D2B1, nil
		}
		if validLUT(p.A2B1) {
			return nil, p.A2B1
		}
		return nil, nil
	}
	if validMPE(p.D2B1) {
		return p.D2B1, nil
	}
	if validLUT(p.A2B1) {
		return nil, p.A2B1
	}
	if validMPE(p.D2B0) {
		return p.D2B0, nil
	}
	if validLUT(p.A2B0) {
		return nil, p.A2B0
	}
	return nil, nil
}

// selectReverse3Ch selects the preferred 3-in, 3-out reverse pipeline (PCS -> Device) for intent.
func (p *ICCProfile) selectReverse3Ch(intent RenderIntent) (*ICCMPE, *ICCLUT) {
	if p == nil {
		return nil, nil
	}
	validMPE := func(m *ICCMPE) bool { return m != nil && m.InCh == 3 && m.OutCh == 3 }
	validLUT := func(l *ICCLUT) bool { return l != nil && l.InCh == 3 && l.OutCh == 3 }
	if intent == IntentPerceptual {
		if validMPE(p.B2D0) {
			return p.B2D0, nil
		}
		if validLUT(p.B2A0) {
			return nil, p.B2A0
		}
		if validMPE(p.B2D1) {
			return p.B2D1, nil
		}
		if validLUT(p.B2A1) {
			return nil, p.B2A1
		}
		return nil, nil
	}
	if validMPE(p.B2D1) {
		return p.B2D1, nil
	}
	if validLUT(p.B2A1) {
		return nil, p.B2A1
	}
	if validMPE(p.B2D0) {
		return p.B2D0, nil
	}
	if validLUT(p.B2A0) {
		return nil, p.B2A0
	}
	return nil, nil
}

// selectForward4Ch selects the preferred 4-in, 3-out CMYK forward pipeline (CMYK -> PCS) for intent.
func (p *ICCProfile) selectForward4Ch(intent RenderIntent) (*ICCMPE, *ICCLUT) {
	if p == nil {
		return nil, nil
	}
	validMPE := func(m *ICCMPE) bool { return m != nil && m.InCh == 4 && m.OutCh == 3 }
	validLUT := func(l *ICCLUT) bool { return l != nil && l.InCh == 4 && l.OutCh == 3 }
	if intent == IntentPerceptual {
		if validMPE(p.D2B0) {
			return p.D2B0, nil
		}
		if validLUT(p.A2B0) {
			return nil, p.A2B0
		}
		if validMPE(p.D2B1) {
			return p.D2B1, nil
		}
		if validLUT(p.A2B1) {
			return nil, p.A2B1
		}
		return nil, nil
	}
	if validMPE(p.D2B1) {
		return p.D2B1, nil
	}
	if validLUT(p.A2B1) {
		return nil, p.A2B1
	}
	if validMPE(p.D2B0) {
		return p.D2B0, nil
	}
	if validLUT(p.A2B0) {
		return nil, p.A2B0
	}
	return nil, nil
}

func (p *ICCProfile) hasForward3ChPipeline(intent RenderIntent) bool {
	mpe, lut := p.selectForward3Ch(intent)
	return mpe != nil || lut != nil
}

func (p *ICCProfile) hasReverse3ChPipeline(intent RenderIntent) bool {
	mpe, lut := p.selectReverse3Ch(intent)
	return mpe != nil || lut != nil
}

func (p *ICCProfile) hasAnyReverse3ChPipeline() bool {
	return p.hasReverse3ChPipeline(IntentRelativeBPC) || p.hasReverse3ChPipeline(IntentPerceptual)
}

func (p *ICCProfile) hasForward4ChPipeline(intent RenderIntent) bool {
	mpe, lut := p.selectForward4Ch(intent)
	return mpe != nil || lut != nil
}

// rgbToXYZD50 maps normalized [0..1] RGB/Lab/Gray through the active rendering intent pipeline into CIE XYZ D50.
func (p *ICCProfile) rgbToXYZD50(r, g, b float64) [3]float64 {
	return p.rgbToXYZD50WithIntent(r, g, b, ActiveRenderIntent())
}

// rgbToXYZD50WithIntent maps normalized [0..1] RGB/Lab/Gray through D2B*/A2B* (preferred per ICC spec),
// direct Lab PCS (for ColorSpace=="Lab "), or Matrix+TRC into CIE XYZ D50.
func (p *ICCProfile) rgbToXYZD50WithIntent(r, g, b float64, intent RenderIntent) [3]float64 {
	if p == nil || p.IsSRGB() {
		return srgbToXYZD50.mul([3]float64{Linear(r), Linear(g), Linear(b)})
	}
	if mpe, lut := p.selectForward3Ch(intent); mpe != nil || lut != nil {
		if mpe != nil {
			in := [3]float64{r, g, b}
			if p.ColorSpace == "Lab " {
				in = [3]float64{r * 100.0, g*255.0 - 128.0, b*255.0 - 128.0}
			}
			return mpePCSToXYZD50(p.PCS, mpe.eval3(in))
		}
		pcs := lut.Eval([4]float64{r, g, b, 0})
		return pcsToXYZD50(p.PCS, pcs, lut.IsV2Lab16)
	}
	if p.ColorSpace == "Lab " {
		return pcsToXYZD50("Lab ", [3]float64{r, g, b}, false)
	}
	if p.HasMatrix {
		var lr, lg, lb float64
		if p.InCoarse[0][4096] > 0 {
			lr = evalInTRC(&p.InFine[0], &p.InCoarse[0], r)
			lg = evalInTRC(&p.InFine[1], &p.InCoarse[1], g)
			lb = evalInTRC(&p.InFine[2], &p.InCoarse[2], b)
		} else {
			lr = evalLUT256(&p.InLUT[0], r)
			lg = evalLUT256(&p.InLUT[1], g)
			lb = evalLUT256(&p.InLUT[2], b)
		}
		return p.ToXYZD50.mul([3]float64{lr, lg, lb})
	}
	return srgbToXYZD50.mul([3]float64{Linear(r), Linear(g), Linear(b)})
}

// xyzD50ToRGB maps CIE XYZ D50 into normalized [0..1] display RGB using the active rendering intent.
func (p *ICCProfile) xyzD50ToRGB(xyz [3]float64) [3]float64 {
	return p.xyzD50ToRGBWithIntent(xyz, ActiveRenderIntent())
}

// xyzD50ToRGBWithIntent maps CIE XYZ D50 into normalized [0..1] display RGB through B2D*/B2A* (preferred)
// or full-precision Matrix+TRC.
func (p *ICCProfile) xyzD50ToRGBWithIntent(xyz [3]float64, intent RenderIntent) [3]float64 {
	if p == nil || p.IsSRGB() {
		lin := xyzD50ToSRGB.mul(xyz)
		return [3]float64{SRGB(clamp01F(lin[0])), SRGB(clamp01F(lin[1])), SRGB(clamp01F(lin[2]))}
	}
	if mpe, lut := p.selectReverse3Ch(intent); mpe != nil || lut != nil {
		if mpe != nil {
			pcs := xyzD50ToMPEPCS(p.PCS, xyz)
			out := mpe.eval3(pcs)
			return [3]float64{clamp01F(out[0]), clamp01F(out[1]), clamp01F(out[2])}
		}
		pcs := xyzD50ToPCS(p.PCS, xyz, lut.IsV2Lab16)
		return lut.Eval([4]float64{pcs[0], pcs[1], pcs[2], 0})
	}
	if p.HasMatrix {
		lin := p.FromXYZD50.mul(xyz)
		return [3]float64{
			evalOutTRC16(&p.OutLUT16[0], &p.OutLUT[0], lin[0]),
			evalOutTRC16(&p.OutLUT16[1], &p.OutLUT[1], lin[1]),
			evalOutTRC16(&p.OutLUT16[2], &p.OutLUT[2], lin[2]),
		}
	}
	lin := xyzD50ToSRGB.mul(xyz)
	return [3]float64{SRGB(clamp01F(lin[0])), SRGB(clamp01F(lin[1])), SRGB(clamp01F(lin[2]))}
}

func (p *ICCProfile) cmykToXYZD50WithIntent(c, m, y, k float64, intent RenderIntent) ([3]float64, bool) {
	if p == nil || p.ColorSpace != "CMYK" {
		return [3]float64{}, false
	}
	mpe, lut := p.selectForward4Ch(intent)
	if mpe != nil {
		return mpePCSToXYZD50(p.PCS, mpe.eval4To3([4]float64{c, m, y, k})), true
	}
	if lut != nil {
		pcs := lut.Eval([4]float64{c, m, y, k})
		return pcsToXYZD50(p.PCS, pcs, lut.IsV2Lab16), true
	}
	return [3]float64{}, false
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

const lut3DGrid = 33

type lut3DCacheEntry struct {
	srcRaw []byte
	dstRaw []byte
	srcPtr *ICCProfile
	dstPtr *ICCProfile
	intent RenderIntent
	xf     *ICCTransform
}

var (
	lut3DCacheMu sync.RWMutex
	lut3DCache   = make(map[[5]uint64]lut3DCacheEntry, 16)
)

func profileTransformKey(p *ICCProfile) ([2]uint64, []byte) {
	if p == nil || p.IsSRGB() {
		return [2]uint64{}, nil
	}
	if len(p.Raw) > 0 {
		return iccCacheKey(p.Raw), p.Raw
	}
	// Synthetic profiles (e.g. PNG gAMA/cHRM, CICP, AdobeRGB) share descriptions; hash actual math parameters.
	var buf [256]byte
	n := copy(buf[:32], "synth:")
	n += copy(buf[n:64], p.Description)
	n += copy(buf[n:72], p.ColorSpace)
	n += copy(buf[n:80], p.PCS)
	writeF64 := func(v float64) {
		if n+8 <= len(buf) {
			binary.LittleEndian.PutUint64(buf[n:n+8], math.Float64bits(v))
			n += 8
		}
	}
	writeF64(p.BlackPointY)
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			writeF64(p.ToXYZD50[r][c])
		}
	}
	for ch := 0; ch < 3; ch++ {
		writeF64(p.InLUT[ch][64])
		writeF64(p.InLUT[ch][128])
		writeF64(p.InLUT[ch][192])
	}
	return iccCacheKey(buf[:n]), nil
}

func sameCachedProfile(cur *ICCProfile, curRaw []byte, cached *ICCProfile, cachedRaw []byte) bool {
	if cur == cached {
		return true
	}
	if (cur == nil || cur.IsSRGB()) && (cached == nil || cached.IsSRGB()) {
		return true
	}
	if len(curRaw) > 0 && len(cachedRaw) > 0 {
		return bytes.Equal(curRaw, cachedRaw)
	}
	if cur != nil && cached != nil && len(curRaw) == 0 && len(cachedRaw) == 0 &&
		cur.ColorSpace == cached.ColorSpace && cur.PCS == cached.PCS &&
		cur.HasMatrix && cached.HasMatrix && !cur.hasAnyTable() && !cached.hasAnyTable() {
		return cur.ToXYZD50 == cached.ToXYZD50 && cur.BlackPointY == cached.BlackPointY &&
			cur.InLUT[0][128] == cached.InLUT[0][128] && cur.InLUT[1][128] == cached.InLUT[1][128] &&
			cur.InLUT[2][128] == cached.InLUT[2][128]
	}
	return false
}

// buildLUT3DTransform precomputes a 33x33x33 16-bit 3D LUT using ActiveRenderIntent().
func buildLUT3DTransform(srcICC, dstICC *ICCProfile) *ICCTransform {
	return buildLUT3DTransformWithIntent(srcICC, dstICC, ActiveRenderIntent())
}

// buildLUT3DTransformWithIntent precomputes a cache-friendly 33x33x33 16-bit 3D LUT in parallel
// for any source/destination ICC pair using LUT/MPE/Lab/BPC.
// Results are cached in a bounded read-only map keyed by (srcHash, dstHash, intent).
func buildLUT3DTransformWithIntent(srcICC, dstICC *ICCProfile, intent RenderIntent) *ICCTransform {
	sk, sRaw := profileTransformKey(srcICC)
	dk, dRaw := profileTransformKey(dstICC)
	key := [5]uint64{sk[0], sk[1], dk[0], dk[1], uint64(intent)}

	lut3DCacheMu.RLock()
	if ent, ok := lut3DCache[key]; ok &&
		ent.intent == intent &&
		sameCachedProfile(srcICC, sRaw, ent.srcPtr, ent.srcRaw) &&
		sameCachedProfile(dstICC, dRaw, ent.dstPtr, ent.dstRaw) {
		lut3DCacheMu.RUnlock()
		return ent.xf
	}
	lut3DCacheMu.RUnlock()

	tbl := new([lut3DGrid * lut3DGrid * lut3DGrid][3]uint16)
	useBPC := intent == IntentRelativeBPC
	var srcBP, dstBP float64
	if useBPC {
		if srcICC != nil {
			srcBP = srcICC.BlackPointY
		}
		if dstICC != nil {
			dstBP = dstICC.BlackPointY
		}
	}
	const inv = 1.0 / float64(lut3DGrid-1)
	fillSlice := func(rs, re int) {
		for ri := rs; ri < re; ri++ {
			r := float64(ri) * inv
			for gi := 0; gi < lut3DGrid; gi++ {
				g := float64(gi) * inv
				for bi := 0; bi < lut3DGrid; bi++ {
					b := float64(bi) * inv
					xyz := srcICC.rgbToXYZD50WithIntent(r, g, b, intent)
					if useBPC {
						xyz = applyBPCXYZ(xyz, srcBP, dstBP)
					}
					out := dstICC.xyzD50ToRGBWithIntent(xyz, intent)
					idx := (ri*lut3DGrid+gi)*lut3DGrid + bi
					tbl[idx][0] = uint16(clamp01F(out[0])*65535.0 + 0.5)
					tbl[idx][1] = uint16(clamp01F(out[1])*65535.0 + 0.5)
					tbl[idx][2] = uint16(clamp01F(out[2])*65535.0 + 0.5)
				}
			}
		}
	}
	workers := min(runtime.GOMAXPROCS(0), lut3DGrid)
	if workers <= 1 {
		fillSlice(0, lut3DGrid)
	} else {
		var wg sync.WaitGroup
		chunk := (lut3DGrid + workers - 1) / workers
		for w := 0; w < workers; w++ {
			rStart := w * chunk
			rEnd := min(rStart+chunk, lut3DGrid)
			if rStart >= rEnd {
				break
			}
			wg.Add(1)
			go func(rs, re int) {
				defer wg.Done()
				fillSlice(rs, re)
			}(rStart, rEnd)
		}
		wg.Wait()
	}
	xf := &ICCTransform{lut3D: tbl}
	lut3DCacheMu.Lock()
	if len(lut3DCache) >= 32 {
		clear(lut3DCache)
	}
	lut3DCache[key] = lut3DCacheEntry{
		srcRaw: sRaw,
		dstRaw: dRaw,
		srcPtr: srcICC,
		dstPtr: dstICC,
		intent: intent,
		xf:     xf,
	}
	lut3DCacheMu.Unlock()
	return xf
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
		c111 := float64(tbl[base+s0+s1+1][c])
		var v float64
		if fr >= fg {
			if fg >= fb {
				v = (1-fr)*c000 + (fr-fg)*float64(tbl[base+s0][c]) + (fg-fb)*float64(tbl[base+s0+s1][c]) + fb*c111
			} else if fr >= fb {
				v = (1-fr)*c000 + (fr-fb)*float64(tbl[base+s0][c]) + (fb-fg)*float64(tbl[base+s0+1][c]) + fg*c111
			} else {
				v = (1-fb)*c000 + (fb-fr)*float64(tbl[base+1][c]) + (fr-fg)*float64(tbl[base+s0+1][c]) + fg*c111
			}
		} else {
			if fb >= fg {
				v = (1-fb)*c000 + (fb-fg)*float64(tbl[base+1][c]) + (fg-fr)*float64(tbl[base+s1+1][c]) + fr*c111
			} else if fb >= fr {
				v = (1-fg)*c000 + (fg-fb)*float64(tbl[base+s1][c]) + (fb-fr)*float64(tbl[base+s1+1][c]) + fr*c111
			} else {
				v = (1-fg)*c000 + (fg-fr)*float64(tbl[base+s1][c]) + (fr-fb)*float64(tbl[base+s0+s1][c]) + fb*c111
			}
		}
		res[c] = uint8(min(max((v*255.0/65535.0)+0.5, 0), 255))
	}
	return res[0], res[1], res[2]
}

const (
	cmykLUTGrid     = 17
	cmykLUTLen      = cmykLUTGrid * cmykLUTGrid * cmykLUTGrid * cmykLUTGrid // 83,521 nodes (~501 KB as [3]uint16)
	cmykS3          = 1
	cmykS2          = cmykLUTGrid
	cmykS1          = cmykLUTGrid * cmykLUTGrid
	cmykS0          = cmykLUTGrid * cmykLUTGrid * cmykLUTGrid
	cmykSDiag       = cmykS0 + cmykS1 + cmykS2 + cmykS3
	maxCMYKLUTCache = 8
)

var (
	cmykOffC  [256]int
	cmykOffM  [256]int
	cmykOffY  [256]int
	cmykOffK  [256]int
	cmykFrac8 [256]float32
)

func init() {
	const scale = float64(cmykLUTGrid-1) / 255.0
	for i := 0; i < 256; i++ {
		p := float64(i) * scale
		idx := int(p)
		if idx > cmykLUTGrid-2 {
			idx = cmykLUTGrid - 2
		}
		cmykOffC[i] = idx * cmykS0
		cmykOffM[i] = idx * cmykS1
		cmykOffY[i] = idx * cmykS2
		cmykOffK[i] = idx * cmykS3
		cmykFrac8[i] = float32(p - float64(idx))
	}
}

type cmykLUT17 struct {
	table [cmykLUTLen][3]uint16
}

type cmykLUTCacheEntry struct {
	srcRaw []byte
	dstRaw []byte
	srcPtr *ICCProfile
	dstPtr *ICCProfile
	intent RenderIntent
	lut    *cmykLUT17
}

var (
	cmykLUTCacheMu sync.RWMutex
	cmykLUTCache   = make(map[[5]uint64]cmykLUTCacheEntry, maxCMYKLUTCache)
)

// evalCMYKPixelRef evaluates a single normalized CMYK sample through the exact reference
// pipeline (D2B*/A2B* -> PCS -> XYZ D50 -> optional BPC -> dstICC RGB in [0..1]).
func evalCMYKPixelRef(srcICC, dstICC *ICCProfile, intent RenderIntent, c, m, y, k float64) [3]float64 {
	xyz, ok := srcICC.cmykToXYZD50WithIntent(c, m, y, k, intent)
	if !ok {
		return [3]float64{}
	}
	if intent == IntentRelativeBPC {
		var dstBP float64
		if dstICC != nil {
			dstBP = dstICC.BlackPointY
		}
		xyz = applyBPCXYZ(xyz, srcICC.BlackPointY, dstBP)
	}
	return dstICC.xyzD50ToRGBWithIntent(xyz, intent)
}

// getOrBuildCMYKLUT17 returns a cached 17^4 CMYK->Display 16-bit LUT for (srcICC, dstICC, intent),
// building it in parallel across CPU cores on cache miss.
func getOrBuildCMYKLUT17(srcICC, dstICC *ICCProfile, intent RenderIntent) *cmykLUT17 {
	sk, sRaw := profileTransformKey(srcICC)
	dk, dRaw := profileTransformKey(dstICC)
	key := [5]uint64{sk[0], sk[1], dk[0], dk[1], uint64(intent)}

	cmykLUTCacheMu.RLock()
	if ent, ok := cmykLUTCache[key]; ok &&
		ent.intent == intent &&
		sameCachedProfile(srcICC, sRaw, ent.srcPtr, ent.srcRaw) &&
		sameCachedProfile(dstICC, dRaw, ent.dstPtr, ent.dstRaw) {
		cmykLUTCacheMu.RUnlock()
		return ent.lut
	}
	cmykLUTCacheMu.RUnlock()

	lut := new(cmykLUT17)
	useBPC := intent == IntentRelativeBPC
	srcBP := srcICC.BlackPointY
	var dstBP float64
	if dstICC != nil {
		dstBP = dstICC.BlackPointY
	}
	dstIsSRGB := dstICC == nil || dstICC.IsSRGB()
	dstHasRev := !dstIsSRGB && dstICC.hasReverse3ChPipeline(intent)
	dstIsMat := !dstIsSRGB && !dstHasRev && dstICC.HasMatrix
	mpe4, a2b4 := srcICC.selectForward4Ch(intent)

	const inv = 1.0 / float64(cmykLUTGrid-1)
	fillRange := func(cStart, cEnd int) {
		tbl := &lut.table
		for c0 := cStart; c0 < cEnd; c0++ {
			cf := float64(c0) * inv
			base0 := c0 * cmykS0
			for c1 := 0; c1 < cmykLUTGrid; c1++ {
				mf := float64(c1) * inv
				base1 := base0 + c1*cmykS1
				for c2 := 0; c2 < cmykLUTGrid; c2++ {
					yf := float64(c2) * inv
					base2 := base1 + c2*cmykS2
					for c3 := 0; c3 < cmykLUTGrid; c3++ {
						kf := float64(c3) * inv
						var xyz [3]float64
						if mpe4 != nil {
							xyz = mpePCSToXYZD50(srcICC.PCS, mpe4.eval4To3([4]float64{cf, mf, yf, kf}))
						} else if a2b4 != nil {
							pcs := a2b4.Eval([4]float64{cf, mf, yf, kf})
							xyz = pcsToXYZD50(srcICC.PCS, pcs, a2b4.IsV2Lab16)
						}
						if useBPC {
							xyz = applyBPCXYZ(xyz, srcBP, dstBP)
						}
						var rgb [3]float64
						switch {
						case dstIsSRGB:
							lin := xyzD50ToSRGB.mul(xyz)
							rgb = [3]float64{
								evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, lin[0]),
								evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, lin[1]),
								evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, lin[2]),
							}
						case dstIsMat:
							lin := dstICC.FromXYZD50.mul(xyz)
							rgb = [3]float64{
								evalOutTRC16(&dstICC.OutLUT16[0], &dstICC.OutLUT[0], lin[0]),
								evalOutTRC16(&dstICC.OutLUT16[1], &dstICC.OutLUT[1], lin[1]),
								evalOutTRC16(&dstICC.OutLUT16[2], &dstICC.OutLUT[2], lin[2]),
							}
						default:
							rgb = dstICC.xyzD50ToRGBWithIntent(xyz, intent)
						}
						idx := base2 + c3
						tbl[idx][0] = uint16(clamp01F(rgb[0])*65535.0 + 0.5)
						tbl[idx][1] = uint16(clamp01F(rgb[1])*65535.0 + 0.5)
						tbl[idx][2] = uint16(clamp01F(rgb[2])*65535.0 + 0.5)
					}
				}
			}
		}
	}

	workers := min(runtime.GOMAXPROCS(0), cmykLUTGrid)
	if workers <= 1 {
		fillRange(0, cmykLUTGrid)
	} else {
		var wg sync.WaitGroup
		chunk := (cmykLUTGrid + workers - 1) / workers
		for w := 0; w < workers; w++ {
			cStart := w * chunk
			cEnd := min(cStart+chunk, cmykLUTGrid)
			if cStart >= cEnd {
				break
			}
			wg.Add(1)
			go func(lo, hi int) {
				defer wg.Done()
				fillRange(lo, hi)
			}(cStart, cEnd)
		}
		wg.Wait()
	}

	cmykLUTCacheMu.Lock()
	if len(cmykLUTCache) >= maxCMYKLUTCache {
		clear(cmykLUTCache)
	}
	cmykLUTCache[key] = cmykLUTCacheEntry{
		srcRaw: sRaw,
		dstRaw: dRaw,
		srcPtr: srcICC,
		dstPtr: dstICC,
		intent: intent,
		lut:    lut,
	}
	cmykLUTCacheMu.Unlock()
	return lut
}

// eval4SimplexF32 interpolates the 17^4 uint16 LUT using 4D 5-simplex (Kuhn triangulation)
// and returns interpolated 16-bit values in [0..65535].
func (l *cmykLUT17) eval4SimplexF32(base int, a0, a1, a2, a3 float32) (float32, float32, float32) {
	d0, d1, d2, d3 := cmykS0, cmykS1, cmykS2, cmykS3
	if a0 < a1 {
		a0, a1 = a1, a0
		d0, d1 = d1, d0
	}
	if a2 < a3 {
		a2, a3 = a3, a2
		d2, d3 = d3, d2
	}
	if a0 < a2 {
		a0, a2 = a2, a0
		d0, d2 = d2, d0
	}
	if a1 < a3 {
		a1, a3 = a3, a1
		d1, d3 = d3, d1
	}
	if a1 < a2 {
		a1, a2 = a2, a1
		d1, d2 = d2, d1
	}

	tbl := &l.table
	v0 := tbl[base]
	i1 := base + d0
	v1 := tbl[i1]
	i2 := i1 + d1
	v2 := tbl[i2]
	i3 := i2 + d2
	v3 := tbl[i3]
	v4 := tbl[base+cmykSDiag]

	w0 := 1 - a0
	w1 := a0 - a1
	w2 := a1 - a2
	w3 := a2 - a3
	w4 := a3
	r := w0*float32(v0[0]) + w1*float32(v1[0]) + w2*float32(v2[0]) + w3*float32(v3[0]) + w4*float32(v4[0])
	g := w0*float32(v0[1]) + w1*float32(v1[1]) + w2*float32(v2[1]) + w3*float32(v3[1]) + w4*float32(v4[1])
	b := w0*float32(v0[2]) + w1*float32(v1[2]) + w2*float32(v2[2]) + w3*float32(v3[2]) + w4*float32(v4[2])
	return r, g, b
}

func (l *cmykLUT17) evalU8(c, m, y, k uint8) (uint8, uint8, uint8) {
	base := cmykOffC[c] + cmykOffM[m] + cmykOffY[y] + cmykOffK[k]
	r, g, b := l.eval4SimplexF32(base, cmykFrac8[c], cmykFrac8[m], cmykFrac8[y], cmykFrac8[k])
	const toU8 = float32(255.0 / 65535.0)
	r8 := int(r*toU8 + 0.5)
	g8 := int(g*toU8 + 0.5)
	b8 := int(b*toU8 + 0.5)
	return uint8(min(max(r8, 0), 255)), uint8(min(max(g8, 0), 255)), uint8(min(max(b8, 0), 255))
}

func (l *cmykLUT17) evalU16(c, m, y, k uint16) (float32, float32, float32) {
	const scale16 = float32(cmykLUTGrid-1) / 65535.0
	p0, p1, p2, p3 := float32(c)*scale16, float32(m)*scale16, float32(y)*scale16, float32(k)*scale16
	i0, i1, i2, i3 := min(int(p0), cmykLUTGrid-2), min(int(p1), cmykLUTGrid-2), min(int(p2), cmykLUTGrid-2), min(int(p3), cmykLUTGrid-2)
	base := i0*cmykS0 + i1*cmykS1 + i2*cmykS2 + i3*cmykS3
	return l.eval4SimplexF32(base, p0-float32(i0), p1-float32(i1), p2-float32(i2), p3-float32(i3))
}

// ApplyCMYKICC converts a CMYK *image.CMYK buffer into premultiplied *image.RGBA using the
// image's embedded CMYK ICC profile (17^4 cached 5-simplex CMYK -> display LUT) when present.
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
	intent := ActiveRenderIntent()
	if !ok || p.ColorSpace != "CMYK" || !p.hasForward4ChPipeline(intent) {
		return nil, ""
	}
	dstProf := EffectiveDisplayICCProfile()
	lut := getOrBuildCMYKLUT17(p, dstProf, intent)
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	baseX, baseY := b.Min.X-src.Rect.Min.X, b.Min.Y-src.Rect.Min.Y
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	runICCRows(h, func(y0, y1 int) {
		tbl := &lut.table
		_ = tbl[cmykLUTLen-1]
		const toU8 = float32(255.0 / 65535.0)
		for y := y0; y < y1; y++ {
			srow := src.Pix[(baseY+y)*src.Stride+baseX*4:]
			srow = srow[:w*4]
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			if len(srow) < 4 {
				continue
			}
			_ = srow[len(srow)-1]
			_ = drow[len(drow)-1]
			for i := 0; i < len(srow); i += 4 {
				c, m, yv, k := srow[i+0], srow[i+1], srow[i+2], srow[i+3]
				base := cmykOffC[c] + cmykOffM[m] + cmykOffY[yv] + cmykOffK[k]
				a0, d0 := cmykFrac8[c], cmykS0
				a1, d1 := cmykFrac8[m], cmykS1
				a2, d2 := cmykFrac8[yv], cmykS2
				a3, d3 := cmykFrac8[k], cmykS3
				if a0 < a1 {
					a0, a1 = a1, a0
					d0, d1 = d1, d0
				}
				if a2 < a3 {
					a2, a3 = a3, a2
					d2, d3 = d3, d2
				}
				if a0 < a2 {
					a0, a2 = a2, a0
					d0, d2 = d2, d0
				}
				if a1 < a3 {
					a1, a3 = a3, a1
					d1, d3 = d3, d1
				}
				if a1 < a2 {
					a1, a2 = a2, a1
					d1, d2 = d2, d1
				}
				v0 := tbl[base]
				i1 := base + d0
				v1 := tbl[i1]
				i2 := i1 + d1
				v2 := tbl[i2]
				i3 := i2 + d2
				v3 := tbl[i3]
				v4 := tbl[base+cmykSDiag]

				w0 := 1 - a0
				w1 := a0 - a1
				w2 := a1 - a2
				w3 := a2 - a3
				w4 := a3
				r := (w0*float32(v0[0]) + w1*float32(v1[0]) + w2*float32(v2[0]) + w3*float32(v3[0]) + w4*float32(v4[0])) * toU8
				g := (w0*float32(v0[1]) + w1*float32(v1[1]) + w2*float32(v2[1]) + w3*float32(v3[1]) + w4*float32(v4[1])) * toU8
				b := (w0*float32(v0[2]) + w1*float32(v1[2]) + w2*float32(v2[2]) + w3*float32(v3[2]) + w4*float32(v4[2])) * toU8
				drow[i+0] = uint8(min(max(int(r+0.5), 0), 255))
				drow[i+1] = uint8(min(max(int(g+0.5), 0), 255))
				drow[i+2] = uint8(min(max(int(b+0.5), 0), 255))
				drow[i+3] = 255
			}
		}
	})
	return out, p.Description
}

// ApplyCMYK16ICC converts 16-bit interleaved CMYK ink samples (0..65535 per channel, 4*w*h length)
// into premultiplied 8-bit display *image.RGBA using the cached 17^4 16-bit CMYK->display LUT
// with 4x4 Bayer dithering. Returns (nil, "") when no CMYK ICC profile exists.
func ApplyCMYK16ICC(cmyk16 []uint16, w, h int, rawData []byte) (*image.RGBA, string) {
	if w <= 0 || h <= 0 || len(cmyk16) < w*h*4 || len(rawData) < 12 || !ColorManagementEnabled() {
		return nil, ""
	}
	iccBytes := ExtractICC(rawData)
	if len(iccBytes) < 132 {
		return nil, ""
	}
	p, ok := ParseICC(iccBytes)
	intent := ActiveRenderIntent()
	if !ok || p.ColorSpace != "CMYK" || !p.hasForward4ChPipeline(intent) {
		return nil, ""
	}
	dstProf := EffectiveDisplayICCProfile()
	lut := getOrBuildCMYKLUT17(p, dstProf, intent)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	const toF255 = 255.0 / 65535.0
	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := cmyk16[y*w*4 : (y+1)*w*4]
			drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
			bayerRow := bayer4x4ICC[y&3]
			for x := 0; x < w; x++ {
				i := x * 4
				rf, gf, bf := lut.evalU16(srow[i+0], srow[i+1], srow[i+2], srow[i+3])
				dith := bayerRow[x&3]
				drow[i+0] = uint8(min(max(math.Floor(float64(rf)*toF255+0.5+dith), 0), 255))
				drow[i+1] = uint8(min(max(math.Floor(float64(gf)*toF255+0.5+dith), 0), 255))
				drow[i+2] = uint8(min(max(math.Floor(float64(bf)*toF255+0.5+dith), 0), 255))
				drow[i+3] = 255
			}
		}
	})
	return out, p.Description
}

// ConvertCMYK16ToSRGB16 converts 16-bit interleaved CMYK ink samples (0..65535) into a 16-bit
// standard sRGB *image.NRGBA64 using the embedded CMYK ICC profile when present (returns nil if absent).
func ConvertCMYK16ToSRGB16(cmyk16 []uint16, w, h int, iccBytes []byte) *image.NRGBA64 {
	if w <= 0 || h <= 0 || len(cmyk16) < w*h*4 || len(iccBytes) < 132 {
		return nil
	}
	p, ok := ParseICC(iccBytes)
	intent := ActiveRenderIntent()
	if !ok || p.ColorSpace != "CMYK" || !p.hasForward4ChPipeline(intent) {
		return nil
	}
	lut := getOrBuildCMYKLUT17(p, nil, intent)
	out := image.NewNRGBA64(image.Rect(0, 0, w, h))
	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			srow := cmyk16[y*w*4 : (y+1)*w*4]
			drow := out.Pix[y*out.Stride : y*out.Stride+w*8]
			for x := 0; x < w; x++ {
				si := x * 4
				rf, gf, bf := lut.evalU16(srow[si+0], srow[si+1], srow[si+2], srow[si+3])
				r16 := uint16(min(max(int(rf+0.5), 0), 65535))
				g16 := uint16(min(max(int(gf+0.5), 0), 65535))
				b16 := uint16(min(max(int(bf+0.5), 0), 65535))
				o := x * 8
				drow[o+0], drow[o+1] = uint8(r16>>8), uint8(r16)
				drow[o+2], drow[o+3] = uint8(g16>>8), uint8(g16)
				drow[o+4], drow[o+5] = uint8(b16>>8), uint8(b16)
				drow[o+6], drow[o+7] = 0xFF, 0xFF
			}
		}
	})
	return out
}

// ConvertImageToSRGB converts an SDR image tagged with iccBytes into standard sRGB when
// exporting to a format that cannot carry an ICC profile (e.g. AVIF / JXL / BMP) or when
// ICC preservation is disabled, preventing wide-gamut photos from washing out.
// 16-bit inputs (*image.NRGBA64, *image.RGBA64, *image.Gray16) return *image.NRGBA64
// preserving full 16-bit precision.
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
	intent := ActiveRenderIntent()
	if p.ColorSpace == "CMYK" {
		if cm, ok := src.(*image.CMYK); ok && p.hasForward4ChPipeline(intent) {
			lut := getOrBuildCMYKLUT17(p, nil, intent)
			b := cm.Bounds()
			w, h := b.Dx(), b.Dy()
			baseX, baseY := b.Min.X-cm.Rect.Min.X, b.Min.Y-cm.Rect.Min.Y
			out := image.NewNRGBA(image.Rect(0, 0, w, h))
			runICCRows(h, func(y0, y1 int) {
				for y := y0; y < y1; y++ {
					srow := cm.Pix[(baseY+y)*cm.Stride+baseX*4:]
					srow = srow[:w*4]
					drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
					for i := 0; i < w*4; i += 4 {
						r8, g8, b8 := lut.evalU8(srow[i+0], srow[i+1], srow[i+2], srow[i+3])
						drow[i+0], drow[i+1], drow[i+2], drow[i+3] = r8, g8, b8, 255
					}
				}
			})
			return out
		}
		return src
	}

	xf := BuildColorTransformWithIntent(p, nil, intent) // target = sRGB
	if xf.IsNoop() {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()

	// Preserve full 16-bit precision for high-depth inputs.
	is16Bit := false
	switch src.(type) {
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		is16Bit = true
	default:
		switch src.ColorModel() {
		case color.NRGBA64Model, color.RGBA64Model, color.Gray16Model:
			is16Bit = true
		}
	}
	if is16Bit {
		out := image.NewNRGBA64(image.Rect(0, 0, w, h))
		read := StraightSampler(src)
		useLUT3D := xf.lut3D != nil
		useBPC := intent == IntentRelativeBPC
		useInHi := p.HasMatrix && p.InCoarse[0][4096] > 0
		m := xf.mat
		m00, m01, m02 := m[0][0], m[0][1], m[0][2]
		m10, m11, m12 := m[1][0], m[1][1], m[1][2]
		m20, m21, m22 := m[2][0], m[2][1], m[2][2]
		inR, inG, inB := &xf.inLUT[0], &xf.inLUT[1], &xf.inLUT[2]
		const inv65535 = 1.0 / 65535.0
		runICCRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				drow := out.Pix[y*out.Stride : y*out.Stride+w*8]
				sy := b.Min.Y + y
				for x := 0; x < w; x++ {
					px := read(b.Min.X+x, sy)
					r16, g16, b16, a16 := px.R, px.G, px.B, px.A
					if a16 > 0 {
						rf, gf, bf := float64(r16)*inv65535, float64(g16)*inv65535, float64(b16)*inv65535
						var dr, dg, db float64
						if useLUT3D {
							xyz := p.rgbToXYZD50WithIntent(rf, gf, bf, intent)
							if useBPC {
								xyz = applyBPCXYZ(xyz, p.BlackPointY, 0)
							}
							lin := xyzD50ToSRGB.mul(xyz)
							dr, dg, db = lin[0], lin[1], lin[2]
						} else if useInHi {
							lr := evalInTRC(&p.InFine[0], &p.InCoarse[0], rf)
							lg := evalInTRC(&p.InFine[1], &p.InCoarse[1], gf)
							lb := evalInTRC(&p.InFine[2], &p.InCoarse[2], bf)
							dr = m00*lr + m01*lg + m02*lb
							dg = m10*lr + m11*lg + m12*lb
							db = m20*lr + m21*lg + m22*lb
						} else {
							lr := evalLUT256(inR, rf)
							lg := evalLUT256(inG, gf)
							lb := evalLUT256(inB, bf)
							dr = m00*lr + m01*lg + m02*lb
							dg = m10*lr + m11*lg + m12*lb
							db = m20*lr + m21*lg + m22*lb
						}
						r16 = srgbEncode16(dr)
						g16 = srgbEncode16(dg)
						b16 = srgbEncode16(db)
					}
					o := x * 8
					drow[o+0], drow[o+1] = uint8(r16>>8), uint8(r16)
					drow[o+2], drow[o+3] = uint8(g16>>8), uint8(g16)
					drow[o+4], drow[o+5] = uint8(b16>>8), uint8(b16)
					drow[o+6], drow[o+7] = uint8(a16>>8), uint8(a16)
				}
			}
		})
		return out
	}

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	if nrgba, ok := src.(*image.NRGBA); ok {
		baseX, baseY := b.Min.X-nrgba.Rect.Min.X, b.Min.Y-nrgba.Rect.Min.Y
		runICCRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				srow := nrgba.Pix[(baseY+y)*nrgba.Stride+baseX*4:]
				drow := out.Pix[y*out.Stride : y*out.Stride+w*4]
				for o := 0; o < w*4; o += 4 {
					r8, g8, b8, a8 := srow[o+0], srow[o+1], srow[o+2], srow[o+3]
					if a8 > 0 {
						r8, g8, b8 = xf.evalPixel(r8, g8, b8)
					}
					drow[o+0], drow[o+1], drow[o+2], drow[o+3] = r8, g8, b8, a8
				}
			}
		})
		return out
	}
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

type displaySlice33CacheEntry struct {
	dstRaw []byte
	dstPtr *ICCProfile
	intent RenderIntent
	rgba   []byte
}

var (
	displaySlice33Mu    sync.RWMutex
	displaySlice33Cache = make(map[[3]uint64]displaySlice33CacheEntry, 8)
)

// BuildDisplayICCLUT33Slice builds (or serves from cache) a 33^3 2D-slice RGBA lookup table
// mapping sRGB -> EffectiveDisplayICCProfile() under ActiveRenderIntent() for real-time GPU
// sampling. Layout matches grade.kage / CubeLUT3D.BuildSliceImage():
//
//   - gridSize = 33, w = 33*33 (1089), h = 33, len(rgba) = 143,748 bytes (A = 255)
//   - pixel (x = b*33 + r, y = g), byte offset (y*w + x)*4 stores the 8-bit display RGB
//     corresponding to sRGB input (r/32, g/32, b/32).
//
// Returns (nil, 0, 0, 0, false) when color management is disabled or the active display target
// is nil / standard sRGB (including when FP16 scRGB swap chain is active).
func BuildDisplayICCLUT33Slice() (rgba []byte, w, h, gridSize int, ok bool) {
	if !ColorManagementEnabled() {
		return nil, 0, 0, 0, false
	}
	dstProf := EffectiveDisplayICCProfile()
	if dstProf == nil || dstProf.IsSRGB() {
		return nil, 0, 0, 0, false
	}
	intent := ActiveRenderIntent()
	const n = lut3DGrid // 33
	const width = n * n // 1089
	const height = n    // 33

	dk, dRaw := profileTransformKey(dstProf)
	key := [3]uint64{dk[0], dk[1], uint64(intent)}

	displaySlice33Mu.RLock()
	if ent, found := displaySlice33Cache[key]; found &&
		ent.intent == intent &&
		sameCachedProfile(dstProf, dRaw, ent.dstPtr, ent.dstRaw) {
		cloned := bytes.Clone(ent.rgba)
		displaySlice33Mu.RUnlock()
		return cloned, width, height, n, true
	}
	displaySlice33Mu.RUnlock()

	buf := make([]byte, width*height*4)
	useBPC := intent == IntentRelativeBPC
	dstBP := dstProf.BlackPointY
	const inv = 1.0 / float64(n-1)

	// Precompute linear sRGB samples for 0..32 to avoid redundant pow() calls.
	var linStep [n]float64
	for i := 0; i < n; i++ {
		linStep[i] = Linear(float64(i) * inv)
	}

	fillBlueSlices := func(bStart, bEnd int) {
		for bi := bStart; bi < bEnd; bi++ {
			lb := linStep[bi]
			xBase := bi * n
			for gi := 0; gi < n; gi++ {
				lg := linStep[gi]
				rowOff := gi * width * 4
				for ri := 0; ri < n; ri++ {
					lr := linStep[ri]
					xyz := srgbToXYZD50.mul([3]float64{lr, lg, lb})
					if useBPC {
						xyz = applyBPCXYZ(xyz, 0, dstBP)
					}
					out := dstProf.xyzD50ToRGBWithIntent(xyz, intent)
					off := rowOff + (xBase+ri)*4
					buf[off+0] = uint8(min(max(math.Round(clamp01F(out[0])*255.0), 0), 255))
					buf[off+1] = uint8(min(max(math.Round(clamp01F(out[1])*255.0), 0), 255))
					buf[off+2] = uint8(min(max(math.Round(clamp01F(out[2])*255.0), 0), 255))
					buf[off+3] = 255
				}
			}
		}
	}

	workers := min(runtime.GOMAXPROCS(0), n)
	if workers <= 1 {
		fillBlueSlices(0, n)
	} else {
		var wg sync.WaitGroup
		chunk := (n + workers - 1) / workers
		for wIdx := 0; wIdx < workers; wIdx++ {
			bStart := wIdx * chunk
			bEnd := min(bStart+chunk, n)
			if bStart >= bEnd {
				break
			}
			wg.Add(1)
			go func(lo, hi int) {
				defer wg.Done()
				fillBlueSlices(lo, hi)
			}(bStart, bEnd)
		}
		wg.Wait()
	}

	displaySlice33Mu.Lock()
	if len(displaySlice33Cache) >= 8 {
		clear(displaySlice33Cache)
	}
	displaySlice33Cache[key] = displaySlice33CacheEntry{
		dstRaw: dRaw,
		dstPtr: dstProf,
		intent: intent,
		rgba:   buf,
	}
	displaySlice33Mu.Unlock()

	return bytes.Clone(buf), width, height, n, true
}

var bayer4x4ICC = [4][4]float64{
	{0.0/16.0 - 0.5, 8.0/16.0 - 0.5, 2.0/16.0 - 0.5, 10.0/16.0 - 0.5},
	{12.0/16.0 - 0.5, 4.0/16.0 - 0.5, 14.0/16.0 - 0.5, 6.0/16.0 - 0.5},
	{3.0/16.0 - 0.5, 11.0/16.0 - 0.5, 1.0/16.0 - 0.5, 9.0/16.0 - 0.5},
	{15.0/16.0 - 0.5, 7.0/16.0 - 0.5, 13.0/16.0 - 0.5, 5.0/16.0 - 0.5},
}

// evalLUT3DFloat evaluates the 33^3 16-bit tetrahedral LUT on normalized float64 [0..1] inputs
// and returns normalized float64 [0..1] RGB without 8-bit input or output truncation.
func (t *ICCTransform) evalLUT3DFloat(r, g, b float64) (float64, float64, float64) {
	const scale = float64(lut3DGrid - 1)
	pr, pg, pb := clamp01F(r)*scale, clamp01F(g)*scale, clamp01F(b)*scale
	ir, ig, ib := min(int(pr), lut3DGrid-2), min(int(pg), lut3DGrid-2), min(int(pb), lut3DGrid-2)
	fr, fg, fb := pr-float64(ir), pg-float64(ig), pb-float64(ib)
	const s1 = lut3DGrid
	const s2 = lut3DGrid * lut3DGrid
	base := ir*s2 + ig*s1 + ib
	lut := t.lut3D
	c000 := lut[base]
	c111 := lut[base+s2+s1+1]

	var cA, cB [3]uint16
	var w0, wA, wB, w1 float64
	if fr >= fg {
		if fg >= fb {
			cA, cB = lut[base+s2], lut[base+s2+s1]
			w0, wA, wB, w1 = 1-fr, fr-fg, fg-fb, fb
		} else if fr >= fb {
			cA, cB = lut[base+s2], lut[base+s2+1]
			w0, wA, wB, w1 = 1-fr, fr-fb, fb-fg, fg
		} else {
			cA, cB = lut[base+1], lut[base+s2+1]
			w0, wA, wB, w1 = 1-fb, fb-fr, fr-fg, fg
		}
	} else {
		if fb >= fg {
			cA, cB = lut[base+1], lut[base+s1+1]
			w0, wA, wB, w1 = 1-fb, fb-fg, fg-fr, fr
		} else if fb >= fr {
			cA, cB = lut[base+s1], lut[base+s1+1]
			w0, wA, wB, w1 = 1-fg, fg-fb, fb-fr, fr
		} else {
			cA, cB = lut[base+s1], lut[base+s2+s1]
			w0, wA, wB, w1 = 1-fg, fg-fr, fr-fb, fb
		}
	}
	const inv65535 = 1.0 / 65535.0
	or := (w0*float64(c000[0]) + wA*float64(cA[0]) + wB*float64(cB[0]) + w1*float64(c111[0])) * inv65535
	og := (w0*float64(c000[1]) + wA*float64(cA[1]) + wB*float64(cB[1]) + w1*float64(c111[1])) * inv65535
	ob := (w0*float64(c000[2]) + wA*float64(cA[2]) + wB*float64(cB[2]) + w1*float64(c111[2])) * inv65535
	return clamp01F(or), clamp01F(og), clamp01F(ob)
}

// Convert16BitToDisplayRGBA performs full 16-bit/float ICC color management from srcProf to dstProf
// (nil = sRGB) BEFORE quantizing to premultiplied 8-bit display *image.RGBA with 4x4 Bayer dithering,
// preventing shadow/gradient banding on 16-bit ProPhoto, Adobe RGB, and Display P3 images.
func Convert16BitToDisplayRGBA(src image.Image, srcProf, dstProf *ICCProfile) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return dst
	}
	var xf *ICCTransform
	if ColorManagementEnabled() {
		xf = BuildColorTransform(srcProf, dstProf)
	}
	noop := xf == nil || xf.IsNoop()
	useLUT3D := !noop && xf.lut3D != nil
	srcIsSRGB := srcProf == nil || !srcProf.HasMatrix || srcProf.IsSRGB()
	dstIsSRGB := dstProf == nil || !dstProf.HasMatrix || dstProf.IsSRGB()
	var m matrix
	if !noop && !useLUT3D {
		m = xf.mat
	}
	read := StraightSampler(src)
	const inv65535 = 1.0 / 65535.0

	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			drow := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
			bayerRow := bayer4x4ICC[y&3]
			sy := b.Min.Y + y
			for x := 0; x < w; x++ {
				px := read(b.Min.X+x, sy)
				if px.A == 0 {
					continue
				}
				rf := float64(px.R) * inv65535
				gf := float64(px.G) * inv65535
				bf := float64(px.B) * inv65535
				var or, og, ob float64
				switch {
				case noop:
					or, og, ob = rf, gf, bf
				case useLUT3D:
					or, og, ob = xf.evalLUT3DFloat(rf, gf, bf)
				default:
					var lr, lg, lb float64
					if srcIsSRGB {
						lr = evalInTRC(&srgbInFine, &srgbInCoarse, rf)
						lg = evalInTRC(&srgbInFine, &srgbInCoarse, gf)
						lb = evalInTRC(&srgbInFine, &srgbInCoarse, bf)
					} else if srcProf.InCoarse[0][4096] > 0 {
						lr = evalInTRC(&srcProf.InFine[0], &srcProf.InCoarse[0], rf)
						lg = evalInTRC(&srcProf.InFine[1], &srcProf.InCoarse[1], gf)
						lb = evalInTRC(&srcProf.InFine[2], &srcProf.InCoarse[2], bf)
					} else {
						lr = evalLUT256(&srcProf.InLUT[0], rf)
						lg = evalLUT256(&srcProf.InLUT[1], gf)
						lb = evalLUT256(&srcProf.InLUT[2], bf)
					}
					dr := m[0][0]*lr + m[0][1]*lg + m[0][2]*lb
					dg := m[1][0]*lr + m[1][1]*lg + m[1][2]*lb
					db := m[2][0]*lr + m[2][1]*lg + m[2][2]*lb
					if dstIsSRGB {
						or = evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, dr)
						og = evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, dg)
						ob = evalOutTRC16(&srgbEncode16LUT, &srgbEncodeLUT, db)
					} else {
						or = evalOutTRC16(&dstProf.OutLUT16[0], &dstProf.OutLUT[0], dr)
						og = evalOutTRC16(&dstProf.OutLUT16[1], &dstProf.OutLUT[1], dg)
						ob = evalOutTRC16(&dstProf.OutLUT16[2], &dstProf.OutLUT[2], db)
					}
				}
				dith := bayerRow[x&3]
				r8 := uint8(min(max(math.Floor(or*255.0+0.5+dith), 0), 255))
				g8 := uint8(min(max(math.Floor(og*255.0+0.5+dith), 0), 255))
				b8 := uint8(min(max(math.Floor(ob*255.0+0.5+dith), 0), 255))
				o := x * 4
				if px.A == 65535 {
					drow[o+0], drow[o+1], drow[o+2], drow[o+3] = r8, g8, b8, 255
				} else {
					a8 := uint8((uint32(px.A)*255 + 32767) / 65535)
					a32 := uint32(a8)
					drow[o+0] = uint8((uint32(r8)*a32 + 127) / 255)
					drow[o+1] = uint8((uint32(g8)*a32 + 127) / 255)
					drow[o+2] = uint8((uint32(b8)*a32 + 127) / 255)
					drow[o+3] = a8
				}
			}
		}
	})
	return dst
}
