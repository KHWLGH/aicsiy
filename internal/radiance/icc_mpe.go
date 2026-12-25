package radiance

import (
	"encoding/binary"
	"math"
)

const (
	mpeMaxChannels = 16
	mpeMaxElements = 64
	mpeMaxSegments = 64
	mpeMaxSamples  = 65536
	mpeMaxCLUTVals = 4_000_000
)

// ICCMPE represents a parsed ICC v4.3/v4.4 multiProcessElementsType ('mpet')
// floating-point processing pipeline (D2B0/D2B1/B2D0/B2D1).
type ICCMPE struct {
	InCh     int
	OutCh    int
	elements []mpeElement
}

type mpeElement interface {
	inCh() int
	outCh() int
	eval(in, out []float64)
}

func sanitizeMPEFloat(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if math.IsInf(v, 1) {
		return 1e9
	}
	if math.IsInf(v, -1) {
		return -1e9
	}
	return v
}

func readBigEndianF32(b []byte) (float64, bool) {
	v := float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// Eval evaluates the MPE pipeline on normalized/unscaled floating-point inputs,
// returning OutCh outputs.
func (m *ICCMPE) Eval(in []float64) []float64 {
	if m == nil || m.InCh <= 0 || m.OutCh <= 0 || m.InCh > mpeMaxChannels || m.OutCh > mpeMaxChannels {
		return nil
	}
	var bufA, bufB [mpeMaxChannels]float64
	n := min(len(in), m.InCh)
	for i := 0; i < n; i++ {
		bufA[i] = sanitizeMPEFloat(in[i])
	}
	cur := bufA[:m.InCh]
	next := bufB[:]
	for _, el := range m.elements {
		dst := next[:el.outCh()]
		el.eval(cur, dst)
		cur, next = dst, cur[:cap(cur)]
	}
	out := make([]float64, m.OutCh)
	copy(out, cur[:m.OutCh])
	return out
}

// eval3 evaluates a 3-in, 3-out MPE pipeline without heap allocations.
func (m *ICCMPE) eval3(in [3]float64) [3]float64 {
	if m == nil || m.InCh != 3 || m.OutCh != 3 {
		return in
	}
	var bufA, bufB [mpeMaxChannels]float64
	bufA[0] = sanitizeMPEFloat(in[0])
	bufA[1] = sanitizeMPEFloat(in[1])
	bufA[2] = sanitizeMPEFloat(in[2])
	cur := bufA[:3]
	next := bufB[:]
	for _, el := range m.elements {
		dst := next[:el.outCh()]
		el.eval(cur, dst)
		cur, next = dst, cur[:cap(cur)]
	}
	return [3]float64{
		sanitizeMPEFloat(cur[0]),
		sanitizeMPEFloat(cur[1]),
		sanitizeMPEFloat(cur[2]),
	}
}

// eval4To3 evaluates a 4-in, 3-out MPE pipeline (e.g. CMYK D2B0/D2B1) without heap allocations.
func (m *ICCMPE) eval4To3(in [4]float64) [3]float64 {
	if m == nil || m.InCh != 4 || m.OutCh != 3 {
		return [3]float64{}
	}
	var bufA, bufB [mpeMaxChannels]float64
	bufA[0] = sanitizeMPEFloat(in[0])
	bufA[1] = sanitizeMPEFloat(in[1])
	bufA[2] = sanitizeMPEFloat(in[2])
	bufA[3] = sanitizeMPEFloat(in[3])
	cur := bufA[:4]
	next := bufB[:]
	for _, el := range m.elements {
		dst := next[:el.outCh()]
		el.eval(cur, dst)
		cur, next = dst, cur[:cap(cur)]
	}
	return [3]float64{
		sanitizeMPEFloat(cur[0]),
		sanitizeMPEFloat(cur[1]),
		sanitizeMPEFloat(cur[2]),
	}
}

// parseMPE parses an ICC v4.3/v4.4 multiProcessElementsType ('mpet') tag.
func parseMPE(b []byte) (*ICCMPE, bool) {
	if len(b) < 16 || string(b[0:4]) != "mpet" {
		return nil, false
	}
	inCh := int(binary.BigEndian.Uint16(b[8:10]))
	outCh := int(binary.BigEndian.Uint16(b[10:12]))
	numElemU32 := binary.BigEndian.Uint32(b[12:16])
	if inCh < 1 || inCh > mpeMaxChannels || outCh < 1 || outCh > mpeMaxChannels {
		return nil, false
	}
	if numElemU32 == 0 || numElemU32 > mpeMaxElements {
		return nil, false
	}
	numElem := int(numElemU32)
	if 16+numElem*8 > len(b) {
		return nil, false
	}

	elems := make([]mpeElement, 0, numElem)
	curCh := inCh
	headerEnd := uint32(16 + numElem*8)
	for i := 0; i < numElem; i++ {
		pos := 16 + i*8
		offU32 := binary.BigEndian.Uint32(b[pos : pos+4])
		szU32 := binary.BigEndian.Uint32(b[pos+4 : pos+8])
		if offU32 < headerEnd || szU32 < 12 || uint64(offU32) > uint64(len(b)) || uint64(szU32) > uint64(len(b))-uint64(offU32) {
			return nil, false
		}
		eb := b[int(offU32) : int(offU32)+int(szU32)]
		el, ok := parseMPEElement(eb)
		if !ok {
			return nil, false
		}
		if el.inCh() != curCh {
			return nil, false
		}
		curCh = el.outCh()
		elems = append(elems, el)
	}
	if curCh != outCh {
		return nil, false
	}
	return &ICCMPE{
		InCh:     inCh,
		OutCh:    outCh,
		elements: elems,
	}, true
}

func parseMPEElement(eb []byte) (mpeElement, bool) {
	if len(eb) < 12 {
		return nil, false
	}
	switch string(eb[0:4]) {
	case "cvst":
		return parseMPECurveSet(eb)
	case "matf":
		return parseMPEMatrix(eb)
	case "clut":
		return parseMPECLUT(eb)
	case "bACS", "eACS":
		inCh := int(binary.BigEndian.Uint16(eb[8:10]))
		outCh := int(binary.BigEndian.Uint16(eb[10:12]))
		if inCh < 1 || inCh > mpeMaxChannels || outCh != inCh {
			return nil, false
		}
		return &mpeIdentity{ch: inCh}, true
	default:
		return nil, false
	}
}

// mpeIdentity handles bACS / eACS marker elements (no-op pass-through).
type mpeIdentity struct {
	ch int
}

func (e *mpeIdentity) inCh() int  { return e.ch }
func (e *mpeIdentity) outCh() int { return e.ch }
func (e *mpeIdentity) eval(in, out []float64) {
	copy(out[:e.ch], in[:e.ch])
}

// mpeMatrix handles 'matf' (Q rows x P cols + Q offsets).
type mpeMatrix struct {
	p      int // inCh
	q      int // outCh
	mat    []float64
	offset []float64
}

func (e *mpeMatrix) inCh() int  { return e.p }
func (e *mpeMatrix) outCh() int { return e.q }
func (e *mpeMatrix) eval(in, out []float64) {
	p, q := e.p, e.q
	mat, off := e.mat, e.offset
	for r := 0; r < q; r++ {
		sum := off[r]
		row := mat[r*p : r*p+p]
		for c := 0; c < p; c++ {
			sum += row[c] * in[c]
		}
		out[r] = sanitizeMPEFloat(sum)
	}
}

func parseMPEMatrix(eb []byte) (*mpeMatrix, bool) {
	if len(eb) < 12 {
		return nil, false
	}
	p := int(binary.BigEndian.Uint16(eb[8:10]))
	q := int(binary.BigEndian.Uint16(eb[10:12]))
	if p < 1 || p > mpeMaxChannels || q < 1 || q > mpeMaxChannels {
		return nil, false
	}
	needFloats := p*q + q
	if 12+needFloats*4 > len(eb) {
		return nil, false
	}
	mat := make([]float64, p*q)
	pos := 12
	for i := range mat {
		v, ok := readBigEndianF32(eb[pos : pos+4])
		if !ok {
			return nil, false
		}
		mat[i] = v
		pos += 4
	}
	off := make([]float64, q)
	for i := range off {
		v, ok := readBigEndianF32(eb[pos : pos+4])
		if !ok {
			return nil, false
		}
		off[i] = v
		pos += 4
	}
	return &mpeMatrix{p: p, q: q, mat: mat, offset: off}, true
}

// mpeCLUT handles 'clut' (N-dimensional floating-point CLUT, 1D/2D/3D/4D).
type mpeCLUT struct {
	p       int
	q       int
	gridPts [4]int
	data    []float64
}

func (e *mpeCLUT) inCh() int  { return e.p }
func (e *mpeCLUT) outCh() int { return e.q }

func (e *mpeCLUT) eval(in, out []float64) {
	q := e.q
	data := e.data
	switch e.p {
	case 1:
		g0 := e.gridPts[0]
		p0 := clamp01F(in[0]) * float64(g0-1)
		i0 := min(int(p0), g0-2)
		f0 := p0 - float64(i0)
		b0 := i0 * q
		b1 := b0 + q
		for c := 0; c < q; c++ {
			out[c] = sanitizeMPEFloat(data[b0+c]*(1-f0) + data[b1+c]*f0)
		}
	case 2:
		g0, g1 := e.gridPts[0], e.gridPts[1]
		p0 := clamp01F(in[0]) * float64(g0-1)
		p1 := clamp01F(in[1]) * float64(g1-1)
		i0, i1 := min(int(p0), g0-2), min(int(p1), g1-2)
		f0, f1 := p0-float64(i0), p1-float64(i1)
		s1 := q
		s0 := g1 * s1
		base := i0*s0 + i1*s1
		w00 := (1 - f0) * (1 - f1)
		w10 := f0 * (1 - f1)
		w01 := (1 - f0) * f1
		w11 := f0 * f1
		for c := 0; c < q; c++ {
			b := base + c
			out[c] = sanitizeMPEFloat(w00*data[b] + w10*data[b+s0] + w01*data[b+s1] + w11*data[b+s0+s1])
		}
	case 3:
		// 3D tetrahedral interpolation
		g0, g1, g2 := e.gridPts[0], e.gridPts[1], e.gridPts[2]
		p0 := clamp01F(in[0]) * float64(g0-1)
		p1 := clamp01F(in[1]) * float64(g1-1)
		p2 := clamp01F(in[2]) * float64(g2-1)
		i0, i1, i2 := min(int(p0), g0-2), min(int(p1), g1-2), min(int(p2), g2-2)
		fr, fg, fb := p0-float64(i0), p1-float64(i1), p2-float64(i2)
		s2 := q
		s1 := g2 * s2
		s0 := g1 * s1
		base := i0*s0 + i1*s1 + i2*s2
		var offA, offB int
		var w0, wA, wB, w1 float64
		if fr >= fg {
			if fg >= fb {
				offA, offB = s0, s0+s1
				w0, wA, wB, w1 = 1-fr, fr-fg, fg-fb, fb
			} else if fr >= fb {
				offA, offB = s0, s0+s2
				w0, wA, wB, w1 = 1-fr, fr-fb, fb-fg, fg
			} else {
				offA, offB = s2, s0+s2
				w0, wA, wB, w1 = 1-fb, fb-fr, fr-fg, fg
			}
		} else {
			if fb >= fg {
				offA, offB = s2, s1+s2
				w0, wA, wB, w1 = 1-fb, fb-fg, fg-fr, fr
			} else if fb >= fr {
				offA, offB = s1, s1+s2
				w0, wA, wB, w1 = 1-fg, fg-fb, fb-fr, fr
			} else {
				offA, offB = s1, s0+s1
				w0, wA, wB, w1 = 1-fg, fg-fr, fr-fb, fb
			}
		}
		diag := s0 + s1 + s2
		for c := 0; c < q; c++ {
			b := base + c
			out[c] = sanitizeMPEFloat(w0*data[b] + wA*data[b+offA] + wB*data[b+offB] + w1*data[b+diag])
		}
	case 4:
		// 4D 5-simplex (Kuhn triangulation) interpolation
		g0, g1, g2, g3 := e.gridPts[0], e.gridPts[1], e.gridPts[2], e.gridPts[3]
		p0 := clamp01F(in[0]) * float64(g0-1)
		p1 := clamp01F(in[1]) * float64(g1-1)
		p2 := clamp01F(in[2]) * float64(g2-1)
		p3 := clamp01F(in[3]) * float64(g3-1)
		i0, i1, i2, i3 := min(int(p0), g0-2), min(int(p1), g1-2), min(int(p2), g2-2), min(int(p3), g3-2)
		a0, a1, a2, a3 := p0-float64(i0), p1-float64(i1), p2-float64(i2), p3-float64(i3)
		s3 := q
		s2 := g3 * s3
		s1 := g2 * s2
		s0 := g1 * s1
		base := i0*s0 + i1*s1 + i2*s2 + i3*s3
		d0, d1, d2, d3 := s0, s1, s2, s3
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
		v0 := base
		v1 := v0 + d0
		v2 := v1 + d1
		v3 := v2 + d2
		v4 := base + s0 + s1 + s2 + s3
		w0 := 1 - a0
		w1 := a0 - a1
		w2 := a1 - a2
		w3 := a2 - a3
		w4 := a3
		for c := 0; c < q; c++ {
			out[c] = sanitizeMPEFloat(w0*data[v0+c] + w1*data[v1+c] + w2*data[v2+c] + w3*data[v3+c] + w4*data[v4+c])
		}
	}
}

func parseMPECLUT(eb []byte) (*mpeCLUT, bool) {
	if len(eb) < 28 {
		return nil, false
	}
	p := int(binary.BigEndian.Uint16(eb[8:10]))
	q := int(binary.BigEndian.Uint16(eb[10:12]))
	if p < 1 || p > 4 || q < 1 || q > mpeMaxChannels {
		return nil, false
	}
	var gridPts [4]int
	nodes := 1
	for i := 0; i < p; i++ {
		gp := int(eb[12+i])
		if gp < 2 || gp > 65 {
			return nil, false
		}
		gridPts[i] = gp
		if nodes > mpeMaxCLUTVals/gp {
			return nil, false
		}
		nodes *= gp
	}
	if nodes > mpeMaxCLUTVals/q {
		return nil, false
	}
	total := nodes * q
	if total > mpeMaxCLUTVals || 28+total*4 > len(eb) {
		return nil, false
	}
	data := make([]float64, total)
	pos := 28
	for i := 0; i < total; i++ {
		v, ok := readBigEndianF32(eb[pos : pos+4])
		if !ok {
			return nil, false
		}
		data[i] = v
		pos += 4
	}
	return &mpeCLUT{p: p, q: q, gridPts: gridPts, data: data}, true
}

// mpeCurveSet handles 'cvst' (1D curve per channel, supporting 'curf', 'curv', 'para').
type mpeCurveSet struct {
	ch     int
	curves []func(float64) float64
}

func (e *mpeCurveSet) inCh() int  { return e.ch }
func (e *mpeCurveSet) outCh() int { return e.ch }
func (e *mpeCurveSet) eval(in, out []float64) {
	for c := 0; c < e.ch; c++ {
		out[c] = sanitizeMPEFloat(e.curves[c](in[c]))
	}
}

func parseMPECurveSet(eb []byte) (*mpeCurveSet, bool) {
	if len(eb) < 12 {
		return nil, false
	}
	inCh := int(binary.BigEndian.Uint16(eb[8:10]))
	outCh := int(binary.BigEndian.Uint16(eb[10:12]))
	if inCh < 1 || inCh > mpeMaxChannels || outCh != inCh {
		return nil, false
	}
	if 12+inCh*8 > len(eb) {
		return nil, false
	}
	headerEnd := uint32(12 + inCh*8)
	curves := make([]func(float64) float64, inCh)
	for i := 0; i < inCh; i++ {
		pos := 12 + i*8
		offU32 := binary.BigEndian.Uint32(eb[pos : pos+4])
		szU32 := binary.BigEndian.Uint32(eb[pos+4 : pos+8])
		if offU32 < headerEnd || szU32 < 12 || uint64(offU32) > uint64(len(eb)) || uint64(szU32) > uint64(len(eb))-uint64(offU32) {
			return nil, false
		}
		cb := eb[int(offU32) : int(offU32)+int(szU32)]
		fn, ok := parseMPECurve(cb)
		if !ok {
			return nil, false
		}
		curves[i] = fn
	}
	return &mpeCurveSet{ch: inCh, curves: curves}, true
}

func parseMPECurve(cb []byte) (func(float64) float64, bool) {
	if len(cb) < 12 {
		return nil, false
	}
	switch string(cb[0:4]) {
	case "curf":
		return parseMPECurf(cb)
	case "curv", "para":
		fn, _, ok := evalICCTRCFunc(cb)
		return fn, ok
	default:
		return nil, false
	}
}

type mpeSegKind uint8

const (
	mpeSegFormula mpeSegKind = iota
	mpeSegSampled
)

type mpeCurveSegment struct {
	kind     mpeSegKind
	funcType uint16
	params   [5]float64
	lo       float64
	hi       float64
	samples  []float64
}

func (s *mpeCurveSegment) eval(x float64) float64 {
	if s.kind == mpeSegSampled {
		n := len(s.samples)
		if n == 0 {
			return x
		}
		if n == 1 || !(s.hi > s.lo) {
			return s.samples[n-1]
		}
		t := clamp01F((x - s.lo) / (s.hi - s.lo))
		pos := t * float64(n-1)
		lo := int(pos)
		if lo >= n-1 {
			return s.samples[n-1]
		}
		frac := pos - float64(lo)
		return s.samples[lo]*(1-frac) + s.samples[lo+1]*frac
	}
	// Formula segment ('parf')
	switch s.funcType {
	case 0:
		// Y = (a*X + b)^gamma + c
		g, a, b, c := s.params[0], s.params[1], s.params[2], s.params[3]
		base := a*x + b
		var pw float64
		if base < 0 {
			if math.Trunc(g) == g {
				pw = math.Pow(base, g)
			} else {
				pw = 0
			}
		} else if base == 0 {
			if g == 0 {
				pw = 1
			} else if g < 0 {
				pw = 0
			} else {
				pw = 0
			}
		} else {
			pw = math.Pow(base, g)
		}
		return sanitizeMPEFloat(pw + c)
	case 1:
		// Y = a * log10(b * X^gamma + c) + d
		g, a, b, c, d := s.params[0], s.params[1], s.params[2], s.params[3], s.params[4]
		var px float64
		if x < 0 {
			if math.Trunc(g) == g {
				px = math.Pow(x, g)
			} else {
				px = 0
			}
		} else if x == 0 && g <= 0 {
			px = 0
		} else {
			px = math.Pow(x, g)
		}
		arg := b*px + c
		if !(arg > 0) {
			return sanitizeMPEFloat(d)
		}
		return sanitizeMPEFloat(a*math.Log10(arg) + d)
	case 2:
		// Y = a * b^(c*X + d) + e
		a, b, c, d, e := s.params[0], s.params[1], s.params[2], s.params[3], s.params[4]
		if !(b > 0) {
			return sanitizeMPEFloat(e)
		}
		exp := c*x + d
		if exp > 100 {
			exp = 100
		} else if exp < -100 {
			exp = -100
		}
		return sanitizeMPEFloat(a*math.Pow(b, exp) + e)
	default:
		return x
	}
}

func parseMPECurf(cb []byte) (func(float64) float64, bool) {
	if len(cb) < 12 || string(cb[0:4]) != "curf" {
		return nil, false
	}
	numSegs := int(binary.BigEndian.Uint16(cb[8:10]))
	if numSegs < 1 || numSegs > mpeMaxSegments {
		return nil, false
	}
	numBreaks := numSegs - 1
	pos := 12
	if pos+numBreaks*4 > len(cb) {
		return nil, false
	}
	breaks := make([]float64, numBreaks)
	for i := 0; i < numBreaks; i++ {
		v, ok := readBigEndianF32(cb[pos : pos+4])
		if !ok {
			return nil, false
		}
		if i > 0 && v < breaks[i-1] {
			return nil, false
		}
		breaks[i] = v
		pos += 4
	}

	segs := make([]mpeCurveSegment, numSegs)
	for i := 0; i < numSegs; i++ {
		if pos+12 > len(cb) {
			return nil, false
		}
		sig := string(cb[pos : pos+4])
		switch sig {
		case "parf":
			ft := binary.BigEndian.Uint16(cb[pos+8 : pos+10])
			var need int
			switch ft {
			case 0:
				need = 4
			case 1, 2:
				need = 5
			default:
				return nil, false
			}
			if pos+12+need*4 > len(cb) {
				return nil, false
			}
			var params [5]float64
			for k := 0; k < need; k++ {
				v, ok := readBigEndianF32(cb[pos+12+k*4 : pos+16+k*4])
				if !ok {
					return nil, false
				}
				params[k] = v
			}
			segs[i] = mpeCurveSegment{
				kind:     mpeSegFormula,
				funcType: ft,
				params:   params,
			}
			pos += 12 + need*4
		case "samf":
			cntU32 := binary.BigEndian.Uint32(cb[pos+8 : pos+12])
			if cntU32 == 0 || cntU32 > mpeMaxSamples {
				return nil, false
			}
			cnt := int(cntU32)
			if pos+12+cnt*4 > len(cb) {
				return nil, false
			}
			rawSamples := make([]float64, cnt)
			for k := 0; k < cnt; k++ {
				v, ok := readBigEndianF32(cb[pos+12+k*4 : pos+16+k*4])
				if !ok {
					return nil, false
				}
				rawSamples[k] = v
			}
			pos += 12 + cnt*4

			var seg mpeCurveSegment
			seg.kind = mpeSegSampled
			switch {
			case numSegs == 1:
				// Standalone single-segment sampled curve spanning [0, 1].
				seg.lo = 0.0
				seg.hi = 1.0
				seg.samples = rawSamples
			case i > 0 && i < numSegs-1:
				// ICC.1 Section 10.14.2.1.3: first point comes from previous segment at lower breakpoint.
				seg.lo = breaks[i-1]
				seg.hi = breaks[i]
				y0 := segs[i-1].eval(seg.lo)
				tbl := make([]float64, cnt+1)
				tbl[0] = y0
				copy(tbl[1:], rawSamples)
				seg.samples = tbl
			case i == 0:
				seg.lo = 0.0
				seg.hi = breaks[0]
				seg.samples = rawSamples
			default:
				seg.lo = breaks[i-1]
				seg.hi = 1.0
				y0 := segs[i-1].eval(seg.lo)
				tbl := make([]float64, cnt+1)
				tbl[0] = y0
				copy(tbl[1:], rawSamples)
				seg.samples = tbl
			}
			segs[i] = seg
		default:
			return nil, false
		}
	}

	if numSegs == 1 {
		s0 := segs[0]
		return func(x float64) float64 {
			return s0.eval(x)
		}, true
	}
	return func(x float64) float64 {
		for i, bp := range breaks {
			if x <= bp {
				return segs[i].eval(x)
			}
		}
		return segs[numSegs-1].eval(x)
	}, true
}

func mpePCSToXYZD50(pcs string, v [3]float64) [3]float64 {
	if pcs == "Lab " {
		return labToXYZD50(v[0], v[1], v[2])
	}
	return v
}

func xyzD50ToMPEPCS(pcs string, xyz [3]float64) [3]float64 {
	if pcs == "Lab " {
		L, a, b := xyzD50ToLab(xyz)
		return [3]float64{L, a, b}
	}
	return xyz
}
