package platform

import (
	"errors"
	"fmt"
	"image"
	"math"
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// ErrQRNotFound is returned when no valid QR code (Version 1–10) can be located or decoded in the image.
var ErrQRNotFound = errors.New("no QR code detected")

// QRResult contains the decoded QR code payload along with structural metadata.
type QRResult struct {
	Text    string
	Version int
	ECLevel string // "L", "M", "Q", "H"
}

// DecodeQRCode locates and decodes a standard QR code (Versions 1–10) from img using pure Go.
// Supports dark-on-light and inverted light-on-dark codes, arbitrary orientation, perspective distortion,
// Reed-Solomon error correction, and Numeric / Alphanumeric / Byte (UTF-8) / Kanji modes.
func DecodeQRCode(img image.Image) (string, error) {
	res, err := DecodeQRCodeInfo(img)
	if err != nil {
		return "", err
	}
	return res.Text, nil
}

// DecodeQRCodeInfo locates and decodes a QR code (Versions 1–10) and returns payload + version/EC metadata.
func DecodeQRCodeInfo(img image.Image) (QRResult, error) {
	if img == nil {
		return QRResult{}, ErrQRNotFound
	}
	gray, w, h := imageToGrayDownscaled(img, 1600)
	if w < 21 || h < 21 {
		return QRResult{}, ErrQRNotFound
	}

	// Pass 1: Hybrid local adaptive binarization (handles uneven lighting, shadows, and clean screenshots).
	// Pass 2: Global Otsu thresholding (sharp on clean digital renders and large solid regions).
	// Pass 3: Inverted hybrid/Otsu (white QR code on dark background).
	binarizers := []func([]uint8, int, int) []bool{
		binarizeHybrid,
		binarizeOtsu,
		func(g []uint8, gw, gh int) []bool { return invertBits(binarizeHybrid(g, gw, gh)) },
		func(g []uint8, gw, gh int) []bool { return invertBits(binarizeOtsu(g, gw, gh)) },
	}
	for _, fn := range binarizers {
		bitsGrid := fn(gray, w, h)
		if res, ok := decodeQRFromBinary(bitsGrid, w, h); ok {
			return res, nil
		}
	}
	return QRResult{}, ErrQRNotFound
}

// imageToGrayDownscaled converts img into an 8-bit grayscale buffer (alpha composited onto white),
// downscaling proportionally when the longest side exceeds maxSide.
func imageToGrayDownscaled(img image.Image, maxSide int) ([]uint8, int, int) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0
	}
	dstW, dstH := srcW, srcH
	if maxSide > 0 && (srcW > maxSide || srcH > maxSide) {
		if srcW >= srcH {
			dstW = maxSide
			dstH = max(int(math.Round(float64(srcH)*float64(maxSide)/float64(srcW))), 1)
		} else {
			dstH = maxSide
			dstW = max(int(math.Round(float64(srcW)*float64(maxSide)/float64(srcH))), 1)
		}
	}
	out := make([]uint8, dstW*dstH)
	if dstW == srcW && dstH == srcH {
		switch s := img.(type) {
		case *image.Gray:
			for y := 0; y < srcH; y++ {
				rowOff := (y) * s.Stride
				copy(out[y*dstW:(y+1)*dstW], s.Pix[rowOff:rowOff+srcW])
			}
			return out, dstW, dstH
		case *image.NRGBA:
			for y := 0; y < srcH; y++ {
				rowOff := y * s.Stride
				dstOff := y * dstW
				for x := 0; x < srcW; x++ {
					o := rowOff + x*4
					r, g, bl, a := int(s.Pix[o]), int(s.Pix[o+1]), int(s.Pix[o+2]), int(s.Pix[o+3])
					if a < 255 {
						inv := 255 - a
						r = (r*a + 255*inv) / 255
						g = (g*a + 255*inv) / 255
						bl = (bl*a + 255*inv) / 255
					}
					out[dstOff+x] = uint8((77*r + 150*g + 29*bl + 128) >> 8)
				}
			}
			return out, dstW, dstH
		case *image.RGBA:
			for y := 0; y < srcH; y++ {
				rowOff := y * s.Stride
				dstOff := y * dstW
				for x := 0; x < srcW; x++ {
					o := rowOff + x*4
					r, g, bl, a := int(s.Pix[o]), int(s.Pix[o+1]), int(s.Pix[o+2]), int(s.Pix[o+3])
					if a < 255 {
						inv := 255 - a
						r += inv
						g += inv
						bl += inv
						if r > 255 {
							r = 255
						}
						if g > 255 {
							g = 255
						}
						if bl > 255 {
							bl = 255
						}
					}
					out[dstOff+x] = uint8((77*r + 150*g + 29*bl + 128) >> 8)
				}
			}
			return out, dstW, dstH
		}
	}

	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + min(int((float64(y)+0.5)*scaleY), srcH-1)
		dstOff := y * dstW
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + min(int((float64(x)+0.5)*scaleX), srcW-1)
			r16, g16, b16, a16 := img.At(sx, sy).RGBA()
			r := int(r16 >> 8)
			g := int(g16 >> 8)
			bl := int(b16 >> 8)
			a := int(a16 >> 8)
			if a < 255 {
				inv := 255 - a
				r += inv
				g += inv
				bl += inv
				if r > 255 {
					r = 255
				}
				if g > 255 {
					g = 255
				}
				if bl > 255 {
					bl = 255
				}
			}
			out[dstOff+x] = uint8((77*r + 150*g + 29*bl + 128) >> 8)
		}
	}
	return out, dstW, dstH
}

// binarizeHybrid implements ZXing-style 8x8 block adaptive thresholding with 5x5 block neighborhood smoothing.
func binarizeHybrid(gray []uint8, w, h int) []bool {
	const blockShift = 3
	const blockSize = 1 << blockShift
	const minDynamicRange = 24

	if w < 40 || h < 40 {
		return binarizeOtsu(gray, w, h)
	}
	subW := (w + blockSize - 1) >> blockShift
	subH := (h + blockSize - 1) >> blockShift
	blackPoints := make([]int, subW*subH)

	for by := 0; by < subH; by++ {
		yOff := by << blockShift
		if yOff+blockSize > h {
			yOff = h - blockSize
		}
		for bx := 0; bx < subW; bx++ {
			xOff := bx << blockShift
			if xOff+blockSize > w {
				xOff = w - blockSize
			}
			sum := 0
			minV, maxV := 255, 0
			for yy := 0; yy < blockSize; yy++ {
				row := (yOff + yy) * w
				for xx := 0; xx < blockSize; xx++ {
					v := int(gray[row+xOff+xx])
					sum += v
					if v < minV {
						minV = v
					}
					if v > maxV {
						maxV = v
					}
				}
			}
			avg := sum >> 6
			if maxV-minV <= minDynamicRange {
				avg = minV / 2
				if by > 0 && bx > 0 {
					neighborAvg := (blackPoints[(by-1)*subW+bx] + 2*blackPoints[by*subW+bx-1] + blackPoints[(by-1)*subW+bx-1]) / 4
					if minV < neighborAvg {
						avg = neighborAvg
					}
				}
			}
			blackPoints[by*subW+bx] = avg
		}
	}

	out := make([]bool, w*h)
	for by := 0; by < subH; by++ {
		yOff := by << blockShift
		if yOff+blockSize > h {
			yOff = h - blockSize
		}
		top := clampInt(by, 2, max(subH-3, 0))
		for bx := 0; bx < subW; bx++ {
			xOff := bx << blockShift
			if xOff+blockSize > w {
				xOff = w - blockSize
			}
			left := clampInt(bx, 2, max(subW-3, 0))
			sum := 0
			cnt := 0
			for dy := -2; dy <= 2; dy++ {
				ny := top + dy
				if ny < 0 || ny >= subH {
					continue
				}
				row := ny * subW
				for dx := -2; dx <= 2; dx++ {
					nx := left + dx
					if nx < 0 || nx >= subW {
						continue
					}
					sum += blackPoints[row+nx]
					cnt++
				}
			}
			thresh := sum / max(cnt, 1)
			for yy := 0; yy < blockSize; yy++ {
				row := (yOff + yy) * w
				for xx := 0; xx < blockSize; xx++ {
					out[row+xOff+xx] = int(gray[row+xOff+xx]) <= thresh
				}
			}
		}
	}
	return out
}

// binarizeOtsu computes the optimal global Otsu threshold.
func binarizeOtsu(gray []uint8, w, h int) []bool {
	var hist [256]int
	for _, v := range gray {
		hist[v]++
	}
	total := len(gray)
	sumAll := 0.0
	for i, c := range hist {
		sumAll += float64(i * c)
	}
	sumB := 0.0
	wB := 0
	bestVar := -1.0
	thresh := 127
	for t := 0; t < 256; t++ {
		wB += hist[t]
		if wB == 0 {
			continue
		}
		wF := total - wB
		if wF == 0 {
			break
		}
		sumB += float64(t * hist[t])
		mB := sumB / float64(wB)
		mF := (sumAll - sumB) / float64(wF)
		diff := mB - mF
		between := float64(wB) * float64(wF) * diff * diff
		if between > bestVar {
			bestVar = between
			thresh = t
		}
	}
	out := make([]bool, w*h)
	for i, v := range gray {
		out[i] = int(v) <= thresh
	}
	return out
}

func invertBits(src []bool) []bool {
	out := make([]bool, len(src))
	for i, v := range src {
		out[i] = !v
	}
	return out
}

type qrFinderPattern struct {
	x, y    float64
	modSize float64
	count   int
}

func decodeQRFromBinary(grid []bool, w, h int) (QRResult, bool) {
	patterns := findFinderPatterns(grid, w, h)
	if len(patterns) < 3 {
		return QRResult{}, false
	}

	// Try top finder-pattern triples ranked by consistency of estimated module size and count.
	maxCand := min(len(patterns), 8)
	type triple struct {
		a, b, c int
		score   float64
	}
	var triples []triple
	for i := 0; i < maxCand; i++ {
		for j := i + 1; j < maxCand; j++ {
			for k := j + 1; k < maxCand; k++ {
				p0, p1, p2 := patterns[i], patterns[j], patterns[k]
				avgMod := (p0.modSize + p1.modSize + p2.modSize) / 3.0
				if avgMod < 0.8 {
					continue
				}
				// Reject triples with wildly different module sizes.
				if math.Abs(p0.modSize-avgMod) > avgMod*0.45 ||
					math.Abs(p1.modSize-avgMod) > avgMod*0.45 ||
					math.Abs(p2.modSize-avgMod) > avgMod*0.45 {
					continue
				}
				// Reject degenerate / collinear triples.
				d01 := hypot2(p0.x-p1.x, p0.y-p1.y)
				d12 := hypot2(p1.x-p2.x, p1.y-p2.y)
				d20 := hypot2(p2.x-p0.x, p2.y-p0.y)
				if d01 < avgMod*8 || d12 < avgMod*8 || d20 < avgMod*8 {
					continue
				}
				sides := []float64{d01, d12, d20}
				sort.Float64s(sides)
				// Approximate right isosceles triangle: leg ratio close to 1, hyp close to sqrt(2)*leg.
				legRatio := sides[1] / max(sides[0], 1e-6)
				if legRatio > 1.55 {
					continue
				}
				hypRatio := sides[2] / max((sides[0]+sides[1])*0.5, 1e-6)
				if hypRatio < 1.10 || hypRatio > 1.75 {
					continue
				}
				modDev := (math.Abs(p0.modSize-avgMod) + math.Abs(p1.modSize-avgMod) + math.Abs(p2.modSize-avgMod)) / avgMod
				triErr := math.Abs(legRatio-1.0) + math.Abs(hypRatio-math.Sqrt2)
				countBonus := float64(p0.count+p1.count+p2.count) * 0.02
				score := modDev + triErr - min(countBonus, 0.4)
				triples = append(triples, triple{i, j, k, score})
			}
		}
	}
	sort.Slice(triples, func(i, j int) bool { return triples[i].score < triples[j].score })

	for idx := 0; idx < min(len(triples), 12); idx++ {
		tr := triples[idx]
		tl, trP, bl := orderFinderPatterns(patterns[tr.a], patterns[tr.b], patterns[tr.c])
		if res, ok := tryDecodeOrderedFinders(grid, w, h, tl, trP, bl); ok {
			return res, true
		}
	}
	return QRResult{}, false
}

func findFinderPatterns(grid []bool, w, h int) []qrFinderPattern {
	var patterns []qrFinderPattern
	// Try fast strided scan first, falling back to dense every-row scan if < 3 patterns found.
	steps := []int{max(min(h, w)/120, 1)}
	if steps[0] > 1 {
		steps = append(steps, 1)
	}
	for _, rowStep := range steps {
		patterns = patterns[:0]
		for y := rowStep - 1; y < h; y += rowStep {
			var state [5]int
			cur := 0
			rowOff := y * w
			for x := 0; x < w; x++ {
				if grid[rowOff+x] {
					if cur&1 == 1 {
						cur++
					}
					state[cur]++
				} else {
					if cur&1 == 0 {
						if cur == 4 {
							if foundFinderRatio(state) {
								if fp, ok := confirmFinderPattern(grid, w, h, state, y, x); ok {
									patterns = mergeFinderPattern(patterns, fp)
									state = [5]int{}
									cur = 0
									continue
								}
							}
							state[0] = state[2]
							state[1] = state[3]
							state[2] = state[4]
							state[3] = 1
							state[4] = 0
							cur = 3
						} else {
							cur++
							state[cur]++
						}
					} else {
						state[cur]++
					}
				}
			}
			if cur == 4 && foundFinderRatio(state) {
				if fp, ok := confirmFinderPattern(grid, w, h, state, y, w); ok {
					patterns = mergeFinderPattern(patterns, fp)
				}
			}
		}
		if len(patterns) >= 3 {
			break
		}
	}
	sort.Slice(patterns, func(i, j int) bool {
		if patterns[i].count != patterns[j].count {
			return patterns[i].count > patterns[j].count
		}
		return patterns[i].modSize > patterns[j].modSize
	})
	return patterns
}

func foundFinderRatio(s [5]int) bool {
	total := s[0] + s[1] + s[2] + s[3] + s[4]
	if total < 7 {
		return false
	}
	mod := float64(total) / 7.0
	maxVar := mod * 0.55
	return math.Abs(mod-float64(s[0])) < maxVar &&
		math.Abs(mod-float64(s[1])) < maxVar &&
		math.Abs(3*mod-float64(s[2])) < 3*maxVar &&
		math.Abs(mod-float64(s[3])) < maxVar &&
		math.Abs(mod-float64(s[4])) < maxVar
}

func centerFromEnd(s [5]int, end int) float64 {
	return float64(end-s[4]-s[3]) - float64(s[2])/2.0
}

func confirmFinderPattern(grid []bool, w, h int, state [5]int, y, endX int) (qrFinderPattern, bool) {
	total := state[0] + state[1] + state[2] + state[3] + state[4]
	cx := centerFromEnd(state, endX)
	cxi := int(cx)
	if cxi < 0 || cxi >= w {
		return qrFinderPattern{}, false
	}
	cy, ok := crossCheckVertical(grid, w, h, y, cxi, state[2], total)
	if !ok {
		return qrFinderPattern{}, false
	}
	cyi := int(cy)
	if cyi < 0 || cyi >= h {
		return qrFinderPattern{}, false
	}
	cx2, ok := crossCheckHorizontal(grid, w, h, cxi, cyi, state[2], total)
	if !ok {
		return qrFinderPattern{}, false
	}
	if !crossCheckDiagonal(grid, w, h, int(cy), int(cx2)) {
		return qrFinderPattern{}, false
	}
	return qrFinderPattern{
		x:       cx2,
		y:       cy,
		modSize: float64(total) / 7.0,
		count:   1,
	}, true
}

func crossCheckVertical(grid []bool, w, h, startY, cx, maxCount, origTotal int) (float64, bool) {
	var s [5]int
	y := startY
	for y >= 0 && grid[y*w+cx] {
		s[2]++
		y--
	}
	if y < 0 {
		return 0, false
	}
	for y >= 0 && !grid[y*w+cx] && s[1] <= maxCount {
		s[1]++
		y--
	}
	if y < 0 || s[1] > maxCount {
		return 0, false
	}
	for y >= 0 && grid[y*w+cx] && s[0] <= maxCount {
		s[0]++
		y--
	}
	if s[0] > maxCount {
		return 0, false
	}
	y = startY + 1
	for y < h && grid[y*w+cx] {
		s[2]++
		y++
	}
	if y == h {
		return 0, false
	}
	for y < h && !grid[y*w+cx] && s[3] < maxCount {
		s[3]++
		y++
	}
	if y == h || s[3] >= maxCount {
		return 0, false
	}
	for y < h && grid[y*w+cx] && s[4] < maxCount {
		s[4]++
		y++
	}
	if s[4] >= maxCount {
		return 0, false
	}
	tot := s[0] + s[1] + s[2] + s[3] + s[4]
	if 5*absInt(tot-origTotal) >= 2*origTotal {
		return 0, false
	}
	if !foundFinderRatio(s) {
		return 0, false
	}
	return centerFromEnd(s, y), true
}

func crossCheckHorizontal(grid []bool, w, h, startX, cy, maxCount, origTotal int) (float64, bool) {
	var s [5]int
	row := cy * w
	x := startX
	for x >= 0 && grid[row+x] {
		s[2]++
		x--
	}
	if x < 0 {
		return 0, false
	}
	for x >= 0 && !grid[row+x] && s[1] <= maxCount {
		s[1]++
		x--
	}
	if x < 0 || s[1] > maxCount {
		return 0, false
	}
	for x >= 0 && grid[row+x] && s[0] <= maxCount {
		s[0]++
		x--
	}
	if s[0] > maxCount {
		return 0, false
	}
	x = startX + 1
	for x < w && grid[row+x] {
		s[2]++
		x++
	}
	if x == w {
		return 0, false
	}
	for x < w && !grid[row+x] && s[3] < maxCount {
		s[3]++
		x++
	}
	if x == w || s[3] >= maxCount {
		return 0, false
	}
	for x < w && grid[row+x] && s[4] < maxCount {
		s[4]++
		x++
	}
	if s[4] >= maxCount {
		return 0, false
	}
	tot := s[0] + s[1] + s[2] + s[3] + s[4]
	if 5*absInt(tot-origTotal) >= origTotal*2 {
		return 0, false
	}
	if !foundFinderRatio(s) {
		return 0, false
	}
	return centerFromEnd(s, x), true
}

func crossCheckDiagonal(grid []bool, w, h, cy, cx int) bool {
	var s [5]int
	i := 0
	for cy >= i && cx >= i && grid[(cy-i)*w+(cx-i)] {
		s[2]++
		i++
	}
	if s[2] == 0 {
		return false
	}
	for cy >= i && cx >= i && !grid[(cy-i)*w+(cx-i)] {
		s[1]++
		i++
	}
	if s[1] == 0 {
		return false
	}
	for cy >= i && cx >= i && grid[(cy-i)*w+(cx-i)] {
		s[0]++
		i++
	}
	if s[0] == 0 {
		return false
	}
	i = 1
	for cy+i < h && cx+i < w && grid[(cy+i)*w+(cx+i)] {
		s[2]++
		i++
	}
	for cy+i < h && cx+i < w && !grid[(cy+i)*w+(cx+i)] {
		s[3]++
		i++
	}
	if s[3] == 0 {
		return false
	}
	for cy+i < h && cx+i < w && grid[(cy+i)*w+(cx+i)] {
		s[4]++
		i++
	}
	if s[4] == 0 {
		return false
	}
	total := s[0] + s[1] + s[2] + s[3] + s[4]
	if total < 7 {
		return false
	}
	mod := float64(total) / 7.0
	maxVar := mod * 0.75
	return math.Abs(mod-float64(s[0])) < maxVar &&
		math.Abs(mod-float64(s[1])) < maxVar &&
		math.Abs(3*mod-float64(s[2])) < 3*maxVar &&
		math.Abs(mod-float64(s[3])) < maxVar &&
		math.Abs(mod-float64(s[4])) < maxVar
}

func mergeFinderPattern(list []qrFinderPattern, fp qrFinderPattern) []qrFinderPattern {
	for i := range list {
		p := &list[i]
		if math.Abs(fp.y-p.y) <= fp.modSize*1.5 && math.Abs(fp.x-p.x) <= fp.modSize*1.5 {
			modDiff := math.Abs(fp.modSize - p.modSize)
			if modDiff <= 1.5 || modDiff <= p.modSize*0.5 {
				n := float64(p.count + 1)
				p.x = (p.x*float64(p.count) + fp.x) / n
				p.y = (p.y*float64(p.count) + fp.y) / n
				p.modSize = (p.modSize*float64(p.count) + fp.modSize) / n
				p.count++
				return list
			}
		}
	}
	return append(list, fp)
}

func orderFinderPatterns(p0, p1, p2 qrFinderPattern) (tl, tr, bl qrFinderPattern) {
	d01 := hypot2(p0.x-p1.x, p0.y-p1.y)
	d12 := hypot2(p1.x-p2.x, p1.y-p2.y)
	d20 := hypot2(p2.x-p0.x, p2.y-p0.y)

	var a, b qrFinderPattern
	if d12 >= d01 && d12 >= d20 {
		tl, a, b = p0, p1, p2
	} else if d20 >= d01 && d20 >= d12 {
		tl, a, b = p1, p0, p2
	} else {
		tl, a, b = p2, p0, p1
	}
	// Cross product (a - tl) x (b - tl) in Y-down image coords: positive means a=TR, b=BL.
	cross := (a.x-tl.x)*(b.y-tl.y) - (a.y-tl.y)*(b.x-tl.x)
	if cross < 0 {
		return tl, b, a
	}
	return tl, a, b
}

func tryDecodeOrderedFinders(grid []bool, w, h int, tl, tr, bl qrFinderPattern) (QRResult, bool) {
	modSize := (tl.modSize + tr.modSize + bl.modSize) / 3.0
	if modSize < 0.8 {
		return QRResult{}, false
	}
	topDist := hypot2(tr.x-tl.x, tr.y-tl.y)
	leftDist := hypot2(bl.x-tl.x, bl.y-tl.y)
	rawDim := int(math.Round(((topDist + leftDist) / (2.0 * modSize)))) + 7
	// Snap to valid QR dimension 4*V + 17 (V in 1..10).
	baseVer := clampInt((rawDim-17+2)/4, 1, 10)

	// Try best version estimate first, then +/- 1 in case of severe perspective foreshortening.
	vers := []int{baseVer}
	if baseVer > 1 {
		vers = append(vers, baseVer-1)
	}
	if baseVer < 10 {
		vers = append(vers, baseVer+1)
	}

	for _, ver := range vers {
		dim := 4*ver + 17
		var transforms []qrHomography
		if ver >= 2 {
			// Estimate bottom-right alignment pattern center at module (dim-6.5, dim-6.5).
			ratio := float64(dim-10) / float64(dim-7)
			estX := tl.x + (tr.x-tl.x)*ratio + (bl.x-tl.x)*ratio
			estY := tl.y + (tr.y-tl.y)*ratio + (bl.y-tl.y)*ratio
			if ax, ay, ok := findAlignmentPattern(grid, w, h, estX, estY, modSize); ok {
				hAlign := buildHomography(
					3.5, 3.5, float64(dim)-3.5, 3.5, float64(dim)-6.5, float64(dim)-6.5, 3.5, float64(dim)-3.5,
					tl.x, tl.y, tr.x, tr.y, ax, ay, bl.x, bl.y,
				)
				transforms = append(transforms, hAlign)
			}
		}
		// Always also include affine 4th corner (TR + BL - TL) fallback.
		brX := tr.x + bl.x - tl.x
		brY := tr.y + bl.y - tl.y
		hAffine := buildHomography(
			3.5, 3.5, float64(dim)-3.5, 3.5, float64(dim)-3.5, float64(dim)-3.5, 3.5, float64(dim)-3.5,
			tl.x, tl.y, tr.x, tr.y, brX, brY, bl.x, bl.y,
		)
		transforms = append(transforms, hAffine)

		for _, hom := range transforms {
			modules := sampleQRMatrix(grid, w, h, dim, hom)
			if res, ok := decodeQRMatrix(modules, dim); ok {
				return res, true
			}
		}
	}
	return QRResult{}, false
}

// findAlignmentPattern searches near (estX, estY) for a 5x5 alignment pattern (1:1:1 black-white-black-white-black core).
func findAlignmentPattern(grid []bool, w, h int, estX, estY, modSize float64) (float64, float64, bool) {
	allowance := max(int(math.Ceil(modSize*4.5)), 8)
	minX := clampInt(int(estX)-allowance, 0, w-1)
	maxX := clampInt(int(estX)+allowance, 0, w-1)
	minY := clampInt(int(estY)-allowance, 0, h-1)
	maxY := clampInt(int(estY)+allowance, 0, h-1)

	for y := minY; y <= maxY; y++ {
		var s [3]int
		cur := 0
		rowOff := y * w
		x := minX
		for x <= maxX && !grid[rowOff+x] {
			x++
		}
		for ; x <= maxX; x++ {
			if grid[rowOff+x] {
				if cur == 1 {
					s[1]++
				} else if cur == 2 {
					if foundAlignRatio(s, modSize) {
						cx := float64(x-s[2]) - float64(s[1])/2.0
						if cy, ok := alignCrossCheckVertical(grid, w, h, y, int(cx), s[1]*2, s[0]+s[1]+s[2], modSize); ok {
							return cx, cy, true
						}
					}
					s[0] = s[2]
					s[1] = 1
					s[2] = 0
					cur = 1
				} else {
					cur++
					s[cur]++
				}
			} else {
				if cur == 1 {
					cur++
				}
				s[cur]++
			}
		}
	}
	return 0, 0, false
}

func foundAlignRatio(s [3]int, modSize float64) bool {
	maxVar := modSize * 0.65
	for i := 0; i < 3; i++ {
		if math.Abs(modSize-float64(s[i])) >= maxVar {
			return false
		}
	}
	return true
}

func alignCrossCheckVertical(grid []bool, w, h, startY, cx, maxCount, origTotal int, modSize float64) (float64, bool) {
	if cx < 0 || cx >= w {
		return 0, false
	}
	var s [3]int
	y := startY
	for y >= 0 && grid[y*w+cx] && s[1] <= maxCount {
		s[1]++
		y--
	}
	if y < 0 || s[1] > maxCount {
		return 0, false
	}
	for y >= 0 && !grid[y*w+cx] && s[0] <= maxCount {
		s[0]++
		y--
	}
	if s[0] > maxCount {
		return 0, false
	}
	y = startY + 1
	for y < h && grid[y*w+cx] && s[1] <= maxCount {
		s[1]++
		y++
	}
	if y == h || s[1] > maxCount {
		return 0, false
	}
	for y < h && !grid[y*w+cx] && s[2] <= maxCount {
		s[2]++
		y++
	}
	if s[2] > maxCount {
		return 0, false
	}
	tot := s[0] + s[1] + s[2]
	if 5*absInt(tot-origTotal) >= 2*origTotal {
		return 0, false
	}
	if !foundAlignRatio(s, modSize) {
		return 0, false
	}
	return float64(y-s[2]) - float64(s[1])/2.0, true
}

// qrHomography represents a 3x3 projective transform mapping QR module coords (u,v) -> image coords (x,y).
type qrHomography struct {
	a11, a12, a13 float64
	a21, a22, a23 float64
	a31, a32, a33 float64
}

func squareToQuad(x0, y0, x1, y1, x2, y2, x3, y3 float64) qrHomography {
	dx3 := x0 - x1 + x2 - x3
	dy3 := y0 - y1 + y2 - y3
	if math.Abs(dx3) < 1e-9 && math.Abs(dy3) < 1e-9 {
		return qrHomography{
			a11: x1 - x0, a21: x2 - x1, a31: x0,
			a12: y1 - y0, a22: y2 - y1, a32: y0,
			a13: 0, a23: 0, a33: 1,
		}
	}
	dx1 := x1 - x2
	dx2 := x3 - x2
	dy1 := y1 - y2
	dy2 := y3 - y2
	den := dx1*dy2 - dx2*dy1
	if math.Abs(den) < 1e-12 {
		den = 1e-12
	}
	a13 := (dx3*dy2 - dx2*dy3) / den
	a23 := (dx1*dy3 - dx3*dy1) / den
	return qrHomography{
		a11: x1 - x0 + a13*x1, a21: x3 - x0 + a23*x3, a31: x0,
		a12: y1 - y0 + a13*y1, a22: y3 - y0 + a23*y3, a32: y0,
		a13: a13, a23: a23, a33: 1,
	}
}

func (h qrHomography) adjoint() qrHomography {
	return qrHomography{
		a11: h.a22*h.a33 - h.a23*h.a32,
		a21: h.a23*h.a31 - h.a21*h.a33,
		a31: h.a21*h.a32 - h.a22*h.a31,
		a12: h.a13*h.a32 - h.a12*h.a33,
		a22: h.a11*h.a33 - h.a13*h.a31,
		a32: h.a12*h.a31 - h.a11*h.a32,
		a13: h.a12*h.a23 - h.a13*h.a22,
		a23: h.a13*h.a21 - h.a11*h.a23,
		a33: h.a11*h.a22 - h.a12*h.a21,
	}
}

func (h qrHomography) times(o qrHomography) qrHomography {
	return qrHomography{
		a11: h.a11*o.a11 + h.a21*o.a12 + h.a31*o.a13,
		a21: h.a11*o.a21 + h.a21*o.a22 + h.a31*o.a23,
		a31: h.a11*o.a31 + h.a21*o.a32 + h.a31*o.a33,
		a12: h.a12*o.a11 + h.a22*o.a12 + h.a32*o.a13,
		a22: h.a12*o.a21 + h.a22*o.a22 + h.a32*o.a23,
		a32: h.a12*o.a31 + h.a22*o.a32 + h.a32*o.a33,
		a13: h.a13*o.a11 + h.a23*o.a12 + h.a33*o.a13,
		a23: h.a13*o.a21 + h.a23*o.a22 + h.a33*o.a23,
		a33: h.a13*o.a31 + h.a23*o.a32 + h.a33*o.a33,
	}
}

func buildHomography(u0, v0, u1, v1, u2, v2, u3, v3, x0, y0, x1, y1, x2, y2, x3, y3 float64) qrHomography {
	uToS := squareToQuad(u0, v0, u1, v1, u2, v2, u3, v3).adjoint()
	sToX := squareToQuad(x0, y0, x1, y1, x2, y2, x3, y3)
	return sToX.times(uToS)
}

func (h qrHomography) mapPoint(u, v float64) (float64, float64) {
	den := h.a13*u + h.a23*v + h.a33
	if math.Abs(den) < 1e-12 {
		return -1, -1
	}
	return (h.a11*u + h.a21*v + h.a31) / den, (h.a12*u + h.a22*v + h.a32) / den
}

func sampleQRMatrix(grid []bool, w, h, dim int, hom qrHomography) []bool {
	mat := make([]bool, dim*dim)
	for row := 0; row < dim; row++ {
		v := float64(row) + 0.5
		off := row * dim
		for col := 0; col < dim; col++ {
			u := float64(col) + 0.5
			px, py := hom.mapPoint(u, v)
			ix := int(math.Floor(px))
			iy := int(math.Floor(py))
			if ix >= 0 && ix < w && iy >= 0 && iy < h {
				mat[off+col] = grid[iy*w+ix]
			}
		}
	}
	return mat
}

// --- ISO/IEC 18004 Format Information, Version Tables, Unmasking & Reed-Solomon ---

var qrFormatDecodeTable = [32][2]uint16{
	{0x5412, 0x00}, {0x5125, 0x01}, {0x5E7C, 0x02}, {0x5B4B, 0x03},
	{0x45F9, 0x04}, {0x40CE, 0x05}, {0x4F97, 0x06}, {0x4AA0, 0x07},
	{0x77C4, 0x08}, {0x72F3, 0x09}, {0x7DAA, 0x0A}, {0x789D, 0x0B},
	{0x662F, 0x0C}, {0x6318, 0x0D}, {0x6C41, 0x0E}, {0x6976, 0x0F},
	{0x1689, 0x10}, {0x13BE, 0x11}, {0x1CE7, 0x12}, {0x19D0, 0x13},
	{0x0762, 0x14}, {0x0255, 0x15}, {0x0D0C, 0x16}, {0x083B, 0x17},
	{0x355F, 0x18}, {0x3068, 0x19}, {0x3F31, 0x1A}, {0x3A06, 0x1B},
	{0x24B4, 0x1C}, {0x2183, 0x1D}, {0x2EDA, 0x1E}, {0x2BED, 0x1F},
}

// qrAlignCoords lists alignment pattern center coordinates for Versions 1–10.
var qrAlignCoords = [11][]int{
	nil,
	nil,          // V1
	{6, 18},      // V2
	{6, 22},      // V3
	{6, 26},      // V4
	{6, 30},      // V5
	{6, 34},      // V6
	{6, 22, 38},  // V7
	{6, 24, 42},  // V8
	{6, 26, 46},  // V9
	{6, 28, 50},  // V10
}

type qrECSpec struct {
	ecPerBlock int
	g1Blocks   int
	g1DataCW   int
	g2Blocks   int
	g2DataCW   int
}

// Indexed by [version][ecIdx] where ecIdx: 0=L, 1=M, 2=Q, 3=H.
var qrECTable = [11][4]qrECSpec{
	{},
	// V1 (26 CW)
	{{7, 1, 19, 0, 0}, {10, 1, 16, 0, 0}, {13, 1, 13, 0, 0}, {17, 1, 9, 0, 0}},
	// V2 (44 CW)
	{{10, 1, 34, 0, 0}, {16, 1, 28, 0, 0}, {22, 1, 22, 0, 0}, {28, 1, 16, 0, 0}},
	// V3 (70 CW)
	{{15, 1, 55, 0, 0}, {26, 1, 44, 0, 0}, {18, 2, 17, 0, 0}, {22, 2, 13, 0, 0}},
	// V4 (100 CW)
	{{20, 1, 80, 0, 0}, {18, 2, 32, 0, 0}, {26, 2, 24, 0, 0}, {16, 4, 9, 0, 0}},
	// V5 (134 CW)
	{{26, 1, 108, 0, 0}, {24, 2, 43, 0, 0}, {18, 2, 15, 2, 16}, {22, 2, 11, 2, 12}},
	// V6 (172 CW)
	{{18, 2, 68, 0, 0}, {16, 4, 27, 0, 0}, {24, 4, 19, 0, 0}, {28, 4, 15, 0, 0}},
	// V7 (196 CW)
	{{20, 2, 78, 0, 0}, {18, 4, 31, 0, 0}, {18, 2, 14, 4, 15}, {26, 4, 13, 1, 14}},
	// V8 (242 CW)
	{{24, 2, 97, 0, 0}, {22, 2, 38, 2, 39}, {22, 4, 18, 2, 19}, {26, 4, 14, 2, 15}},
	// V9 (292 CW)
	{{30, 2, 116, 0, 0}, {22, 3, 36, 2, 37}, {20, 4, 16, 4, 17}, {24, 4, 12, 4, 13}},
	// V10 (346 CW)
	{{18, 2, 68, 2, 69}, {26, 4, 43, 1, 44}, {24, 6, 19, 2, 20}, {28, 6, 15, 2, 16}},
}

func decodeQRMatrix(mat []bool, dim int) (QRResult, bool) {
	if dim < 21 || dim > 57 || (dim-17)%4 != 0 {
		return QRResult{}, false
	}
	ver := (dim - 17) / 4

	ecIdx, ecName, mask, ok := readFormatInfo(mat, dim)
	if !ok {
		return QRResult{}, false
	}

	funcMask := buildFunctionMask(ver, dim)
	codewords := readQRCodewords(mat, funcMask, dim, mask)
	spec := qrECTable[ver][ecIdx]
	totalCW := (spec.g1Blocks*(spec.g1DataCW+spec.ecPerBlock) + spec.g2Blocks*(spec.g2DataCW+spec.ecPerBlock))
	if len(codewords) < totalCW {
		return QRResult{}, false
	}
	codewords = codewords[:totalCW]

	dataBytes, ok := deinterleaveAndCorrect(codewords, spec)
	if !ok {
		return QRResult{}, false
	}
	text, ok := decodeQRDataBits(dataBytes, ver)
	if !ok {
		return QRResult{}, false
	}
	return QRResult{
		Text:    text,
		Version: ver,
		ECLevel: ecName,
	}, true
}

func readFormatInfo(mat []bool, dim int) (ecIdx int, ecName string, mask int, ok bool) {
	bitAt := func(r, c int) uint16 {
		if mat[r*dim+c] {
			return 1
		}
		return 0
	}
	// Copy 1 (around top-left finder): bits 14 down to 0
	var f1 uint16
	for r := 0; r <= 5; r++ {
		f1 = (f1 << 1) | bitAt(r, 8)
	}
	f1 = (f1 << 1) | bitAt(7, 8)
	f1 = (f1 << 1) | bitAt(8, 8)
	f1 = (f1 << 1) | bitAt(8, 7)
	for c := 5; c >= 0; c-- {
		f1 = (f1 << 1) | bitAt(8, c)
	}
	// Standard bit order for copy 1 puts bit 14 at (8,0) .. bit 0 at (0,8), so reverse 15 bits:
	f1 = reverseBits15(f1)

	// Copy 2 (top-right + bottom-left): bit 14 at (dim-1,8)..(dim-7,8), bit 7..0 at (8,dim-8)..(8,dim-1)
	var f2 uint16
	for r := dim - 1; r >= dim-7; r-- {
		f2 = (f2 << 1) | bitAt(r, 8)
	}
	for c := dim - 8; c <= dim-1; c++ {
		f2 = (f2 << 1) | bitAt(8, c)
	}

	bestDist := 4
	var bestVal uint16
	for _, entry := range qrFormatDecodeTable {
		code, val := entry[0], entry[1]
		if d := bits.OnesCount16(f1 ^ code); d < bestDist {
			bestDist = d
			bestVal = val
		}
		if d := bits.OnesCount16(f2 ^ code); d < bestDist {
			bestDist = d
			bestVal = val
		}
	}
	if bestDist > 3 {
		return 0, "", 0, false
	}

	ecBits := (bestVal >> 3) & 0x03
	mask = int(bestVal & 0x07)
	switch ecBits {
	case 0b01:
		return 0, "L", mask, true
	case 0b00:
		return 1, "M", mask, true
	case 0b11:
		return 2, "Q", mask, true
	case 0b10:
		return 3, "H", mask, true
	default:
		return 0, "", 0, false
	}
}

func reverseBits15(v uint16) uint16 {
	var r uint16
	for i := 0; i < 15; i++ {
		r = (r << 1) | (v & 1)
		v >>= 1
	}
	return r
}

func buildFunctionMask(ver, dim int) []bool {
	fm := make([]bool, dim*dim)
	markRect := func(r0, c0, r1, c1 int) {
		for r := max(r0, 0); r < min(r1, dim); r++ {
			for c := max(c0, 0); c < min(c1, dim); c++ {
				fm[r*dim+c] = true
			}
		}
	}
	// Three finder patterns + separators + format info areas.
	markRect(0, 0, 9, 9)
	markRect(0, dim-8, 9, dim)
	markRect(dim-8, 0, dim, 9)
	// Timing patterns.
	for i := 0; i < dim; i++ {
		fm[6*dim+i] = true
		fm[i*dim+6] = true
	}
	// Alignment patterns (V2..V10).
	coords := qrAlignCoords[ver]
	for _, r := range coords {
		for _, c := range coords {
			if (r == 6 && c == 6) || (r == 6 && c == dim-7) || (r == dim-7 && c == 6) {
				continue
			}
			markRect(r-2, c-2, r+3, c+3)
		}
	}
	// Version info blocks (V7..V10).
	if ver >= 7 {
		markRect(0, dim-11, 6, dim-8)
		markRect(dim-11, 0, dim-8, 6)
	}
	return fm
}

func qrMaskBit(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return ((r/2)+(c/3))%2 == 0
	case 5:
		return ((r*c)%2)+((r*c)%3) == 0
	case 6:
		return (((r*c)%2)+((r*c)%3))%2 == 0
	case 7:
		return (((r+c)%2)+((r*c)%3))%2 == 0
	default:
		return false
	}
}

func readQRCodewords(mat, funcMask []bool, dim, mask int) []byte {
	var out []byte
	var cur byte
	bitCount := 0
	up := true
	for col := dim - 1; col > 0; col -= 2 {
		if col == 6 {
			col-- // Skip vertical timing column.
		}
		for i := 0; i < dim; i++ {
			r := i
			if up {
				r = dim - 1 - i
			}
			for dx := 0; dx < 2; dx++ {
				c := col - dx
				if funcMask[r*dim+c] {
					continue
				}
				bit := mat[r*dim+c]
				if qrMaskBit(mask, r, c) {
					bit = !bit
				}
				cur <<= 1
				if bit {
					cur |= 1
				}
				bitCount++
				if bitCount == 8 {
					out = append(out, cur)
					cur = 0
					bitCount = 0
				}
			}
		}
		up = !up
	}
	return out
}

func deinterleaveAndCorrect(codewords []byte, spec qrECSpec) ([]byte, bool) {
	numBlocks := spec.g1Blocks + spec.g2Blocks
	blocks := make([][]byte, numBlocks)
	dataLens := make([]int, numBlocks)
	for i := 0; i < spec.g1Blocks; i++ {
		dataLens[i] = spec.g1DataCW
		blocks[i] = make([]byte, spec.g1DataCW+spec.ecPerBlock)
	}
	for i := 0; i < spec.g2Blocks; i++ {
		idx := spec.g1Blocks + i
		dataLens[idx] = spec.g2DataCW
		blocks[idx] = make([]byte, spec.g2DataCW+spec.ecPerBlock)
	}

	maxDataLen := spec.g1DataCW
	if spec.g2Blocks > 0 && spec.g2DataCW > maxDataLen {
		maxDataLen = spec.g2DataCW
	}
	pos := 0
	for col := 0; col < maxDataLen; col++ {
		for b := 0; b < numBlocks; b++ {
			if col < dataLens[b] {
				blocks[b][col] = codewords[pos]
				pos++
			}
		}
	}
	for col := 0; col < spec.ecPerBlock; col++ {
		for b := 0; b < numBlocks; b++ {
			blocks[b][dataLens[b]+col] = codewords[pos]
			pos++
		}
	}

	var data []byte
	for b := 0; b < numBlocks; b++ {
		if !rsCorrect(blocks[b], spec.ecPerBlock) {
			return nil, false
		}
		data = append(data, blocks[b][:dataLens[b]]...)
	}
	return data, true
}

// --- GF(256) Reed-Solomon Decoder (QR primitive polynomial 0x11D) ---

var (
	gfExp [512]byte
	gfLog [256]byte
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
}

func gfMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[int(gfLog[a])+int(gfLog[b])]
}

func gfInv(a byte) byte {
	return gfExp[255-int(gfLog[a])]
}

func gfPolyEval(poly []byte, x byte) byte {
	if x == 0 {
		return poly[len(poly)-1]
	}
	res := poly[0]
	for i := 1; i < len(poly); i++ {
		res = gfMul(res, x) ^ poly[i]
	}
	return res
}

// rsCorrect corrects up to ecCount/2 byte errors in codeword in-place over GF(256).
func rsCorrect(cw []byte, ecCount int) bool {
	if ecCount <= 0 || len(cw) <= ecCount {
		return false
	}
	synd := make([]byte, ecCount)
	hasErr := false
	for i := 0; i < ecCount; i++ {
		s := gfPolyEval(cw, gfExp[i])
		synd[i] = s
		if s != 0 {
			hasErr = true
		}
	}
	if !hasErr {
		return true
	}

	// Berlekamp-Massey algorithm to find error locator polynomial C(x) = 1 + C1*x + ... + CL*x^L.
	cPoly := make([]byte, ecCount+1)
	bPoly := make([]byte, ecCount+1)
	cPoly[0] = 1
	bPoly[0] = 1
	L := 0
	m := 1
	bVal := byte(1)

	for n := 0; n < ecCount; n++ {
		d := synd[n]
		for i := 1; i <= L; i++ {
			d ^= gfMul(cPoly[i], synd[n-i])
		}
		if d == 0 {
			m++
			continue
		}
		t := make([]byte, len(cPoly))
		copy(t, cPoly)
		coef := gfMul(d, gfInv(bVal))
		for i := 0; i+m < len(cPoly); i++ {
			cPoly[i+m] ^= gfMul(coef, bPoly[i])
		}
		if 2*L <= n {
			L = n + 1 - L
			bPoly = t
			bVal = d
			m = 1
		} else {
			m++
		}
	}
	if L == 0 || L > ecCount/2 {
		return false
	}

	// Compute error evaluator Omega(x) = (S(x) * C(x)) mod x^ecCount.
	omega := make([]byte, ecCount)
	for i := 0; i < ecCount; i++ {
		var sum byte
		for j := 0; j <= i && j <= L; j++ {
			sum ^= gfMul(cPoly[j], synd[i-j])
		}
		omega[i] = sum
	}

	// Chien search: find roots x_k = alpha^(-pos) of C(x) for pos in [0..len(cw)-1].
	var errPos []int
	var errXInv []byte
	for pos := 0; pos < len(cw); pos++ {
		xInv := gfExp[(255-pos)%255] // alpha^(-pos)
		val := cPoly[0]
		xp := byte(1)
		for i := 1; i <= L; i++ {
			xp = gfMul(xp, xInv)
			val ^= gfMul(cPoly[i], xp)
		}
		if val == 0 {
			errPos = append(errPos, pos)
			errXInv = append(errXInv, xInv)
		}
	}
	if len(errPos) != L {
		return false
	}

	// Forney algorithm: compute error magnitude at each position (with fcr=0, e_k = Omega(x_k^-1) / C'(x_k^-1)).
	for idx, pos := range errPos {
		xInv := errXInv[idx]
		// Evaluate Omega(xInv) (ascending powers).
		num := byte(0)
		xp := byte(1)
		for i := 0; i < L; i++ {
			num ^= gfMul(omega[i], xp)
			xp = gfMul(xp, xInv)
		}
		// Formal derivative C'(xInv) in GF(2^m): odd-indexed terms only.
		den := byte(0)
		xp = byte(1)
		for i := 1; i <= L; i += 2 {
			den ^= gfMul(cPoly[i], xp)
			xp = gfMul(xp, gfMul(xInv, xInv))
		}
		if den == 0 {
			return false
		}
		// Forney algorithm for fcr=0 (generator roots alpha^0..alpha^(ecCount-1)):
		// Y_k = X_k * Omega(X_k^-1) / C'(X_k^-1), where X_k = alpha^pos = gfExp[pos].
		mag := gfMul(gfMul(gfExp[pos%255], num), gfInv(den))
		cwIdx := len(cw) - 1 - pos
		if cwIdx < 0 || cwIdx >= len(cw) {
			return false
		}
		cw[cwIdx] ^= mag
	}

	// Re-verify all syndromes are zero after correction.
	for i := 0; i < ecCount; i++ {
		if gfPolyEval(cw, gfExp[i]) != 0 {
			return false
		}
	}
	return true
}

// --- QR Data Mode Bitstream Decoder ---

type qrBitReader struct {
	data   []byte
	bitPos int
}

func (br *qrBitReader) remaining() int {
	return len(br.data)*8 - br.bitPos
}

func (br *qrBitReader) read(n int) (int, bool) {
	if n < 0 || br.remaining() < n {
		return 0, false
	}
	val := 0
	for i := 0; i < n; i++ {
		byteIdx := br.bitPos >> 3
		bitIdx := 7 - (br.bitPos & 7)
		val = (val << 1) | int((br.data[byteIdx]>>uint(bitIdx))&1)
		br.bitPos++
	}
	return val, true
}

const qrAlphaTable = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

func decodeQRDataBits(data []byte, ver int) (string, bool) {
	br := &qrBitReader{data: data}
	var out strings.Builder
	eciVal := 0 // default ISO-8859-1 / UTF-8 auto

	numBits, alphaBits, byteBits, kanjiBits := 10, 9, 8, 8
	if ver >= 10 {
		numBits, alphaBits, byteBits, kanjiBits = 12, 11, 16, 10
	}

	decodedAny := false
	for br.remaining() >= 4 {
		mode, ok := br.read(4)
		if !ok {
			return "", false
		}
		switch mode {
		case 0b0000: // Terminator
			return out.String(), decodedAny
		case 0b0001: // Numeric
			cnt, ok := br.read(numBits)
			if !ok {
				return "", false
			}
			for cnt >= 3 {
				v, ok := br.read(10)
				if !ok || v >= 1000 {
					return "", false
				}
				fmt.Fprintf(&out, "%03d", v)
				cnt -= 3
			}
			if cnt == 2 {
				v, ok := br.read(7)
				if !ok || v >= 100 {
					return "", false
				}
				fmt.Fprintf(&out, "%02d", v)
			} else if cnt == 1 {
				v, ok := br.read(4)
				if !ok || v >= 10 {
					return "", false
				}
				fmt.Fprintf(&out, "%d", v)
			}
			decodedAny = true
		case 0b0010: // Alphanumeric
			cnt, ok := br.read(alphaBits)
			if !ok {
				return "", false
			}
			for cnt >= 2 {
				v, ok := br.read(11)
				if !ok || v >= 45*45 {
					return "", false
				}
				out.WriteByte(qrAlphaTable[v/45])
				out.WriteByte(qrAlphaTable[v%45])
				cnt -= 2
			}
			if cnt == 1 {
				v, ok := br.read(6)
				if !ok || v >= 45 {
					return "", false
				}
				out.WriteByte(qrAlphaTable[v])
			}
			decodedAny = true
		case 0b0100: // Byte
			cnt, ok := br.read(byteBits)
			if !ok {
				return "", false
			}
			buf := make([]byte, cnt)
			for i := 0; i < cnt; i++ {
				b, ok := br.read(8)
				if !ok {
					return "", false
				}
				buf[i] = byte(b)
			}
			if eciVal == 20 { // Shift-JIS
				if dec, err := japanese.ShiftJIS.NewDecoder().Bytes(buf); err == nil {
					out.Write(dec)
				} else {
					out.Write(buf)
				}
			} else if utf8.Valid(buf) {
				out.Write(buf)
			} else {
				// Interpret legacy non-UTF-8 bytes as ISO-8859-1.
				for _, b := range buf {
					out.WriteRune(rune(b))
				}
			}
			decodedAny = true
		case 0b1000: // Kanji (Shift-JIS double-byte)
			cnt, ok := br.read(kanjiBits)
			if !ok {
				return "", false
			}
			sjis := make([]byte, 0, cnt*2)
			for i := 0; i < cnt; i++ {
				v, ok := br.read(13)
				if !ok {
					return "", false
				}
				assembled := ((v / 0xC0) << 8) | (v % 0xC0)
				if assembled < 0x1F00 {
					assembled += 0x8140
				} else {
					assembled += 0xC140
				}
				sjis = append(sjis, byte(assembled>>8), byte(assembled&0xFF))
			}
			if dec, err := japanese.ShiftJIS.NewDecoder().Bytes(sjis); err == nil {
				out.Write(dec)
			} else {
				return "", false
			}
			decodedAny = true
		case 0b0111: // ECI
			first, ok := br.read(8)
			if !ok {
				return "", false
			}
			if first&0x80 == 0 {
				eciVal = first & 0x7F
			} else if first&0xC0 == 0x80 {
				second, ok := br.read(8)
				if !ok {
					return "", false
				}
				eciVal = ((first & 0x3F) << 8) | second
			} else if first&0xE0 == 0xC0 {
				rest, ok := br.read(16)
				if !ok {
					return "", false
				}
				eciVal = ((first & 0x1F) << 16) | rest
			} else {
				return "", false
			}
		case 0b0011: // Structured Append (skip 16-bit header)
			if _, ok := br.read(16); !ok {
				return "", false
			}
		case 0b0101, 0b1001: // FNC1 first/second position
			// No payload consumed; continue to next segment.
		default:
			return "", false
		}
	}
	return out.String(), decodedAny
}

func hypot2(dx, dy float64) float64 {
	return math.Sqrt(dx*dx + dy*dy)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
