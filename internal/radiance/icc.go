package radiance

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/fnv"
	"image"
	"io"
	"math"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
)

// RenderIntent controls ICC profile LUT selection and ISO 18619 Black Point Compensation.
type RenderIntent int

const (
	// IntentRelativeBPC uses Relative Colorimetric (preferring A2B1/B2A1 or D2B1/B2D1,
	// falling back to A2B0/B2A0 or D2B0/B2D0) with ISO 18619 Black Point Compensation.
	IntentRelativeBPC RenderIntent = iota
	// IntentPerceptual uses Perceptual intent (preferring A2B0/B2A0 or D2B0/B2D0,
	// falling back to A2B1/B2A1 or D2B1/B2D1).
	IntentPerceptual
)

// ICCProfile represents a parsed ICC v2/v4 Matrix+TRC, 3D/4D LUT, MPE, or CICP color profile.
type ICCProfile struct {
	Raw           []byte
	Description   string
	ColorSpace    string // "RGB ", "GRAY", "CMYK", "Lab "
	PCS           string // "XYZ ", "Lab "
	HasMatrix     bool
	ToXYZD50      matrix           // RGB linear -> PCS XYZ (D50)
	FromXYZD50    matrix           // PCS XYZ (D50) -> RGB linear
	InLUT         [3][256]float64  // Encoded [0..255] -> linear [0..1]
	InFine        [3][1025]float64 // Encoded [0..1/64] step 1/65536 for 16-bit Matrix precision
	InCoarse      [3][4097]float64 // Encoded [0..1] step 1/4096 for 16-bit Matrix precision
	OutLUT        [3][4097]uint8   // Linear [0..1] -> encoded [0..255]
	OutLUT16      [3][4097]float64 // Linear [0..1] (sqrt-indexed) -> exact float64 [0..1] for 16-bit/33^3 LUT precision
	BlackPointY   float64          // Neutral black point Y in XYZ D50 (ISO 18619 BPC), 0 = ideal black
	A2B0          *ICCLUT          // Optional Perceptual Device -> PCS LUT (RGB/Lab 3D or CMYK 4D)
	B2A0          *ICCLUT          // Optional Perceptual PCS -> Device LUT (Display 3D)
	A2B1          *ICCLUT          // Optional Relative Colorimetric Device -> PCS LUT
	B2A1          *ICCLUT          // Optional Relative Colorimetric PCS -> Device LUT
	D2B0          *ICCMPE          // Optional Perceptual floating-point MPE Device -> PCS pipeline
	D2B1          *ICCMPE          // Optional Relative Colorimetric floating-point MPE Device -> PCS pipeline
	B2D0          *ICCMPE          // Optional Perceptual floating-point MPE PCS -> Device pipeline
	B2D1          *ICCMPE          // Optional Relative Colorimetric floating-point MPE PCS -> Device pipeline
	HasCICP       bool             // True when an ICC v4.4 'cicp' tag is present
	CICPPrimaries uint8            // ISO/IEC 23091-2 colour primaries code
	CICPTransfer  uint8            // ISO/IEC 23091-2 transfer characteristics code
	CICPMatrix    uint8            // ISO/IEC 23091-2 matrix coefficients code
	CICPFullRange bool             // ISO/IEC 23091-2 video full range flag
	isSRGB        bool
}

// IsSRGB reports whether this profile is effectively standard sRGB (so sRGB->sRGB is a 0ms no-op).
func (p *ICCProfile) IsSRGB() bool {
	if p == nil {
		return true
	}
	return p.isSRGB
}

// ICCTransform maps 8-bit RGB pixels from a source ICC color space into a destination display space.
type ICCTransform struct {
	inLUT        [3][256]float64
	inLUT32      [3][256]float32
	mat          matrix
	mat32        [3][3]float32
	outLUT       [3][4097]uint8
	outFine      [3][1025]uint8 // Linear [0..1/64] indexed by v*65536 (step 1/65536)
	outCoarse    [3][4097]uint8 // Linear [0..1] indexed by v*4096 (step 1/4096)
	lut3D        *[lut3DGrid * lut3DGrid * lut3DGrid][3]uint16
	noop         bool
}

// IsNoop reports whether the transform is an identity mapping.
func (t *ICCTransform) IsNoop() bool {
	return t == nil || t.noop
}

// D50 PCS white point -> D65 sRGB white point via Bradford chromatic adaptation.
var (
	bradfordD50ToD65 = func() matrix {
		d50 := [3]float64{0.96422, 1.0, 0.82521}
		d65 := [3]float64{0.95047, 1.0, 1.08883}
		sW := bradford.mul(d50)
		dW := bradford.mul(d65)
		invB, _ := bradford.inverse()
		var diag matrix
		diag[0][0] = dW[0] / sW[0]
		diag[1][1] = dW[1] / sW[1]
		diag[2][2] = dW[2] / sW[2]
		return matMul(invB, matMul(diag, bradford))
	}()

	xyzD50ToSRGB = matMul(xyzToSRGB, bradfordD50ToD65)

	srgbToXYZD50 = func() matrix {
		inv, _ := xyzD50ToSRGB.inverse()
		return inv
	}()

	srgbEncodeLUT = func() [4097]uint8 {
		var lut [4097]uint8
		for i := 0; i <= 4096; i++ {
			t := float64(i) / 4096.0
			v := SRGB(t * t)
			lut[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
		}
		return lut
	}()

	srgbEncode16LUT = func() [4097]float64 {
		var lut [4097]float64
		for i := 0; i <= 4096; i++ {
			t := float64(i) / 4096.0
			lut[i] = SRGB(t * t)
		}
		return lut
	}()

	srgbDecodeLUT = func() [256]float64 {
		var lut [256]float64
		for i := 0; i < 256; i++ {
			lut[i] = Linear(float64(i) / 255.0)
		}
		return lut
	}()

	srgbInFine = func() [1025]float64 {
		var lut [1025]float64
		for i := 0; i <= 1024; i++ {
			lut[i] = Linear(float64(i) / 65536.0)
		}
		return lut
	}()

	srgbInCoarse = func() [4097]float64 {
		var lut [4097]float64
		for i := 0; i <= 4096; i++ {
			lut[i] = Linear(float64(i) / 4096.0)
		}
		return lut
	}()
)

// outLUTIndex maps linear light in [0..1] to the sqrt-spaced [0..4096] OutLUT index,
// providing 64x finer shadow quantization near black so pure-gamma profiles never band.
func outLUTIndex(v float64) int {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 4096
	}
	return int(math.Sqrt(v)*4096.0 + 0.5)
}

func srgbEncode16(v float64) uint16 {
	if !(v > 0) {
		return 0
	}
	if v >= 1 {
		return 65535
	}
	pos := math.Sqrt(v) * 4096.0
	lo := int(pos)
	if lo >= 4096 {
		return 65535
	}
	frac := pos - float64(lo)
	s := srgbEncode16LUT[lo]*(1-frac) + srgbEncode16LUT[lo+1]*frac
	return uint16(min(max(math.Round(s*65535.0), 0), 65535))
}

func matMul(a, b matrix) (out matrix) {
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			out[i][j] = a[i][0]*b[0][j] + a[i][1]*b[1][j] + a[i][2]*b[2][j]
		}
	}
	return out
}

var (
	iccCacheMu sync.RWMutex
	iccCache   = make(map[[2]uint64]*ICCProfile, 16)
)

func iccCacheKey(data []byte) [2]uint64 {
	h := fnv.New64a()
	_, _ = h.Write(data)
	return [2]uint64{uint64(len(data)), h.Sum64()}
}

// ParseICC parses an ICC v2/v4 profile buffer, extracting its description and Matrix+TRC math.
// Repeated identical ICC profiles (such as camera sRGB / Display P3 profiles shared across a folder)
// are served from a bounded read-only cache so LUT construction runs once instead of per photo/thumbnail.
func ParseICC(data []byte) (*ICCProfile, bool) {
	if len(data) < 132 || string(data[36:40]) != "acsp" {
		return nil, false
	}
	key := iccCacheKey(data)
	iccCacheMu.RLock()
	if cached, ok := iccCache[key]; ok && bytes.Equal(cached.Raw, data) {
		iccCacheMu.RUnlock()
		return cached, true
	}
	iccCacheMu.RUnlock()

	p := &ICCProfile{
		Raw:        bytes.Clone(data),
		ColorSpace: string(data[16:20]),
		PCS:        string(data[20:24]),
	}

	tagCount := int(binary.BigEndian.Uint32(data[128:132]))
	if tagCount < 0 || tagCount > 4096 || 132+tagCount*12 > len(data) {
		return nil, false
	}

	tags := make(map[string][]byte, tagCount)
	for i := 0; i < tagCount; i++ {
		base := 132 + i*12
		sig := string(data[base : base+4])
		off := int(binary.BigEndian.Uint32(data[base+4 : base+8]))
		sz := int(binary.BigEndian.Uint32(data[base+8 : base+12]))
		if off >= 128 && sz > 0 && off <= len(data) && sz <= len(data)-off {
			tags[sig] = data[off : off+sz]
		}
	}

	if desc, ok := tags["desc"]; ok {
		p.Description = parseICCDesc(desc)
	}

	if p.ColorSpace == "RGB " && p.PCS == "XYZ " {
		rXYZ, okR := parseICCXYZ(tags["rXYZ"])
		gXYZ, okG := parseICCXYZ(tags["gXYZ"])
		bXYZ, okB := parseICCXYZ(tags["bXYZ"])
		rTRC, okRT := parseICCTRC(tags["rTRC"])
		if !okRT {
			// skip matrix setup
		} else {
			gRaw, bRaw := tags["gTRC"], tags["bTRC"]
			var gTRC, bTRC iccTRC
			var okGT, okBT bool
			if bytes.Equal(gRaw, tags["rTRC"]) {
				gTRC, okGT = rTRC, true
			} else {
				gTRC, okGT = parseICCTRC(gRaw)
			}
			if bytes.Equal(bRaw, tags["rTRC"]) {
				bTRC, okBT = rTRC, true
			} else if bytes.Equal(bRaw, gRaw) {
				bTRC, okBT = gTRC, okGT
			} else {
				bTRC, okBT = parseICCTRC(bRaw)
			}
			if okR && okG && okB && okGT && okBT {
				p.ToXYZD50 = matrix{
					{rXYZ[0], gXYZ[0], bXYZ[0]},
					{rXYZ[1], gXYZ[1], bXYZ[1]},
					{rXYZ[2], gXYZ[2], bXYZ[2]},
				}
				if inv, ok := p.ToXYZD50.inverse(); ok {
					p.FromXYZD50 = inv
					p.HasMatrix = true
					p.InLUT = [3][256]float64{rTRC.inLUT, gTRC.inLUT, bTRC.inLUT}
					p.InFine = [3][1025]float64{rTRC.inFine, gTRC.inFine, bTRC.inFine}
					p.InCoarse = [3][4097]float64{rTRC.inCoarse, gTRC.inCoarse, bTRC.inCoarse}
					p.OutLUT = [3][4097]uint8{rTRC.outLUT, gTRC.outLUT, bTRC.outLUT}
					p.OutLUT16 = [3][4097]float64{rTRC.outLUT16, gTRC.outLUT16, bTRC.outLUT16}
				}
			}
		}
	} else if p.ColorSpace == "GRAY" && p.PCS == "XYZ " {
		// Grayscale ICC profile: kTRC maps gray level -> linear luminance along D50 neutral axis.
		// Since srgbToXYZD50 * (Y, Y, Y)^T == D50 * Y, reusing srgbToXYZD50 with kTRC in all 3 channels
		// accurately transforms decoded grayscale images (R==G==B) to any target display ICC or sRGB.
		if kTRC, ok := parseICCTRC(tags["kTRC"]); ok {
			p.ToXYZD50 = srgbToXYZD50
			p.FromXYZD50 = xyzD50ToSRGB
			p.HasMatrix = true
			p.InLUT = [3][256]float64{kTRC.inLUT, kTRC.inLUT, kTRC.inLUT}
			p.InFine = [3][1025]float64{kTRC.inFine, kTRC.inFine, kTRC.inFine}
			p.InCoarse = [3][4097]float64{kTRC.inCoarse, kTRC.inCoarse, kTRC.inCoarse}
			p.OutLUT = [3][4097]uint8{kTRC.outLUT, kTRC.outLUT, kTRC.outLUT}
			p.OutLUT16 = [3][4097]float64{kTRC.outLUT16, kTRC.outLUT16, kTRC.outLUT16}
		}
	}

	if cicp, ok := tags["cicp"]; ok {
		if prim, tr, mat, full, valid := parseICCCICP(cicp); valid {
			p.HasCICP = true
			p.CICPPrimaries = prim
			p.CICPTransfer = tr
			p.CICPMatrix = mat
			p.CICPFullRange = full
		}
	}

	if a2b0, ok := tags["A2B0"]; ok {
		if lut, ok := parseICCLUT(a2b0); ok {
			p.A2B0 = lut
		}
	}
	if a2b1, ok := tags["A2B1"]; ok {
		if lut, ok := parseICCLUT(a2b1); ok {
			p.A2B1 = lut
		}
	}
	if b2a0, ok := tags["B2A0"]; ok {
		if lut, ok := parseICCLUT(b2a0); ok {
			p.B2A0 = lut
		}
	}
	if b2a1, ok := tags["B2A1"]; ok {
		if lut, ok := parseICCLUT(b2a1); ok {
			p.B2A1 = lut
		}
	}
	if d2b0, ok := tags["D2B0"]; ok {
		if mpe, ok := parseMPE(d2b0); ok {
			p.D2B0 = mpe
		}
	}
	if d2b1, ok := tags["D2B1"]; ok {
		if mpe, ok := parseMPE(d2b1); ok {
			p.D2B1 = mpe
		}
	}
	if b2d0, ok := tags["B2D0"]; ok {
		if mpe, ok := parseMPE(b2d0); ok {
			p.B2D0 = mpe
		}
	}
	if b2d1, ok := tags["B2D1"]; ok {
		if mpe, ok := parseMPE(b2d1); ok {
			p.B2D1 = mpe
		}
	}

	// ICC v4.4 CICP-only SDR RGB profile: synthesize Matrix+TRC when neither Matrix+TRC nor LUT/MPE tags exist.
	if !p.HasMatrix && !p.hasAnyTable() && p.ColorSpace == "RGB " && p.HasCICP {
		applyCICPToProfile(p)
	}

	if bkpt, ok := parseICCXYZ(tags["bkpt"]); ok && bkpt[1] > 0.0005 && bkpt[1] < 0.08 {
		_, a, b := xyzD50ToLab(bkpt)
		if math.Hypot(a, b) < 10.0 {
			p.BlackPointY = bkpt[1]
		}
	}
	if p.BlackPointY == 0 {
		switch {
		case p.ColorSpace == "RGB " && p.hasForward3ChPipeline(IntentRelativeBPC):
			xyz := p.rgbToXYZD50WithIntent(0, 0, 0, IntentRelativeBPC)
			if xyz[1] > 0.0005 && xyz[1] < 0.08 {
				_, a, b := xyzD50ToLab(xyz)
				if math.Hypot(a, b) < 10.0 {
					p.BlackPointY = xyz[1]
				}
			}
		case p.ColorSpace == "Lab " && p.hasForward3ChPipeline(IntentRelativeBPC):
			xyz := p.rgbToXYZD50WithIntent(0, 128.0/255.0, 128.0/255.0, IntentRelativeBPC)
			if xyz[1] > 0.0005 && xyz[1] < 0.08 {
				_, a, b := xyzD50ToLab(xyz)
				if math.Hypot(a, b) < 10.0 {
					p.BlackPointY = xyz[1]
				}
			}
		case p.ColorSpace == "CMYK" && p.hasForward4ChPipeline(IntentRelativeBPC):
			xyz1, ok1 := p.cmykToXYZD50WithIntent(1, 1, 1, 1, IntentRelativeBPC)
			xyz2, ok2 := p.cmykToXYZD50WithIntent(0.75, 0.65, 0.65, 1.0, IntentRelativeBPC)
			best := xyz1
			if !ok1 || (ok2 && xyz2[1] < best[1]) {
				best = xyz2
			}
			if (ok1 || ok2) && best[1] > 0.0005 && best[1] < 0.08 {
				_, a, b := xyzD50ToLab(best)
				if math.Hypot(a, b) < 10.0 {
					p.BlackPointY = best[1]
				}
			}
		}
	}

	if p.hasAnyTable() || p.ColorSpace == "Lab " {
		p.isSRGB = false
	} else if p.HasMatrix {
		p.isSRGB = checkIsSRGBProfile(p)
	}

	if p.Description == "" {
		if p.isSRGB {
			p.Description = "sRGB"
		} else if p.HasCICP {
			if name := cicpPrimariesName(p.CICPPrimaries); name != "" {
				p.Description = name + " (CICP)"
			} else {
				p.Description = strings.TrimSpace(p.ColorSpace) + " ICC"
			}
		} else {
			p.Description = strings.TrimSpace(p.ColorSpace) + " ICC"
		}
	}
	if len(data) <= 2<<20 {
		iccCacheMu.Lock()
		if len(iccCache) >= 32 {
			clear(iccCache)
		}
		iccCache[key] = p
		iccCacheMu.Unlock()
	}
	return p, true
}

func checkIsSRGBProfile(p *ICCProfile) bool {
	if !p.HasMatrix || p.BlackPointY > 0.0005 || p.hasAnyTable() || (p.ColorSpace != "RGB " && p.ColorSpace != "GRAY") {
		return false
	}
	// Check if ToXYZD50 * xyzD50ToSRGB is within 0.2% of the 3x3 identity matrix AND TRC matches sRGB within 0.3%.
	m := matMul(xyzD50ToSRGB, p.ToXYZD50)
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1.0
			}
			if math.Abs(m[i][j]-want) > 0.002 {
				return false
			}
		}
	}
	for ch := 0; ch < 3; ch++ {
		for _, idx := range []int{8, 16, 64, 128, 192, 240, 248} {
			if math.Abs(p.InLUT[ch][idx]-srgbDecodeLUT[idx]) > 0.003 {
				return false
			}
		}
	}
	return true
}

// BuildColorTransform creates a color transform from srcICC to dstICC (nil dstICC = sRGB; nil srcICC = sRGB)
// using the active global rendering intent (ActiveRenderIntent()).
// Supports Matrix+TRC fast paths, 33^3 16-bit tetrahedral LUT (A2B0/A2B1/B2A0/B2A1),
// ICC v4.3+ MPE (D2B0/D2B1/B2D0/B2D1), Lab input profiles, and ISO 18619 BPC seamlessly.
func BuildColorTransform(srcICC, dstICC *ICCProfile) *ICCTransform {
	return BuildColorTransformWithIntent(srcICC, dstICC, ActiveRenderIntent())
}

// BuildColorTransformWithIntent creates a color transform from srcICC to dstICC (nil = sRGB)
// using an explicit RenderIntent. Per ICC specification, multi-dimensional LUT/MPE tags
// take precedence over Matrix+TRC when both exist.
func BuildColorTransformWithIntent(srcICC, dstICC *ICCProfile, intent RenderIntent) *ICCTransform {
	if intent != IntentRelativeBPC && intent != IntentPerceptual {
		intent = IntentRelativeBPC
	}

	// Same profile check (fast no-op when photo already matches monitor profile!)
	if srcICC != nil && dstICC != nil && len(srcICC.Raw) > 0 && bytes.Equal(srcICC.Raw, dstICC.Raw) {
		return &ICCTransform{noop: true}
	}

	srcIsLab := srcICC != nil && srcICC.ColorSpace == "Lab "
	srcHasLUT := srcICC != nil && (srcICC.ColorSpace == "RGB " || srcICC.ColorSpace == "Lab " || srcICC.ColorSpace == "GRAY") && srcICC.hasForward3ChPipeline(intent)
	dstHasLUT := dstICC != nil && dstICC.ColorSpace == "RGB " && dstICC.hasReverse3ChPipeline(intent)

	var srcBP, dstBP float64
	if srcICC != nil {
		srcBP = srcICC.BlackPointY
	}
	if dstICC != nil {
		dstBP = dstICC.BlackPointY
	}
	needBPC := intent == IntentRelativeBPC && math.Abs(srcBP-dstBP) > 0.0005
	if srcIsLab || srcHasLUT || dstHasLUT || needBPC {
		return buildLUT3DTransformWithIntent(srcICC, dstICC, intent)
	}

	srcIsSRGB := srcICC == nil || !srcICC.HasMatrix || srcICC.IsSRGB()
	dstIsSRGB := dstICC == nil || !dstICC.HasMatrix || dstICC.IsSRGB()
	if srcIsSRGB && dstIsSRGB {
		return &ICCTransform{noop: true}
	}

	t := &ICCTransform{}
	var srcMat matrix
	if srcIsSRGB {
		srcMat = srgbToXYZD50
		t.inLUT = [3][256]float64{srgbDecodeLUT, srgbDecodeLUT, srgbDecodeLUT}
	} else {
		srcMat = srcICC.ToXYZD50
		t.inLUT = srcICC.InLUT
	}

	if dstIsSRGB {
		t.mat = matMul(xyzD50ToSRGB, srcMat)
		t.outLUT = [3][4097]uint8{srgbEncodeLUT, srgbEncodeLUT, srgbEncodeLUT}
	} else {
		t.mat = matMul(dstICC.FromXYZD50, srcMat)
		t.outLUT = dstICC.OutLUT
	}

	// Check if combined transform happens to be identity (e.g. Display P3 photo on Display P3 monitor).
	isIdent := true
	for i := 0; i < 3 && isIdent; i++ {
		for j := 0; j < 3; j++ {
			want := 0.0
			if i == j {
				want = 1.0
			}
			if math.Abs(t.mat[i][j]-want) > 0.002 {
				isIdent = false
				break
			}
		}
	}
	if isIdent {
		for ch := 0; ch < 3 && isIdent; ch++ {
			for _, v := range []int{8, 32, 64, 128, 192, 224, 248} {
				lin := t.inLUT[ch][v]
				idx := outLUTIndex(lin)
				if absInt(int(t.outLUT[ch][idx])-v) > 0 {
					isIdent = false
					break
				}
			}
		}
	}
	t.noop = isIdent
	if !t.noop {
		for ch := 0; ch < 3; ch++ {
			for i := 0; i < 256; i++ {
				t.inLUT32[ch][i] = float32(t.inLUT[ch][i])
			}
			for r := 0; r < 3; r++ {
				t.mat32[ch][r] = float32(t.mat[ch][r])
			}
			for i := 0; i <= 1024; i++ {
				t.outFine[ch][i] = t.outLUT[ch][outLUTIndex(float64(i)/65536.0)]
			}
			for i := 0; i <= 4096; i++ {
				t.outCoarse[ch][i] = t.outLUT[ch][outLUTIndex(float64(i)/4096.0)]
			}
		}
	}
	return t
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (t *ICCTransform) evalPixel(r8, g8, b8 uint8) (uint8, uint8, uint8) {
	if t == nil || t.noop {
		return r8, g8, b8
	}
	if t.lut3D != nil {
		return t.evalLUT3D(r8, g8, b8)
	}
	lr, lg, lb := t.inLUT[0][r8], t.inLUT[1][g8], t.inLUT[2][b8]
	dr := clamp01F(t.mat[0][0]*lr + t.mat[0][1]*lg + t.mat[0][2]*lb)
	dg := clamp01F(t.mat[1][0]*lr + t.mat[1][1]*lg + t.mat[1][2]*lb)
	db := clamp01F(t.mat[2][0]*lr + t.mat[2][1]*lg + t.mat[2][2]*lb)
	return t.outLUT[0][outLUTIndex(dr)], t.outLUT[1][outLUTIndex(dg)], t.outLUT[2][outLUTIndex(db)]
}

// TransformRGBA applies the ICC color transform in-place to a premultiplied *image.RGBA across all CPU cores.
func (t *ICCTransform) TransformRGBA(img *image.RGBA) {
	if t == nil || t.noop || img == nil {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if t.lut3D != nil {
		runICCRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := img.Pix[y*img.Stride : y*img.Stride+w*4]
				for i := 0; i < len(row); i += 4 {
					a := row[i+3]
					if a == 0 {
						continue
					}
					r8, g8, b8 := row[i+0], row[i+1], row[i+2]
					if a < 255 {
						a32 := uint32(a)
						r8 = uint8(min((uint32(r8)*255+a32/2)/a32, 255))
						g8 = uint8(min((uint32(g8)*255+a32/2)/a32, 255))
						b8 = uint8(min((uint32(b8)*255+a32/2)/a32, 255))
					}
					nr, ng, nb := t.evalLUT3D(r8, g8, b8)
					if a < 255 {
						a32 := uint32(a)
						nr = uint8((uint32(nr)*a32 + 127) / 255)
						ng = uint8((uint32(ng)*a32 + 127) / 255)
						nb = uint8((uint32(nb)*a32 + 127) / 255)
					}
					row[i+0], row[i+1], row[i+2] = nr, ng, nb
				}
			}
		})
		return
	}
	m := t.mat32
	m00, m01, m02 := m[0][0], m[0][1], m[0][2]
	m10, m11, m12 := m[1][0], m[1][1], m[1][2]
	m20, m21, m22 := m[2][0], m[2][1], m[2][2]
	inR, inG, inB := &t.inLUT32[0], &t.inLUT32[1], &t.inLUT32[2]
	fineR, fineG, fineB := &t.outFine[0], &t.outFine[1], &t.outFine[2]
	coarseR, coarseG, coarseB := &t.outCoarse[0], &t.outCoarse[1], &t.outCoarse[2]

	const fineMax = float32(1.0 / 64.0)
	mapCh := func(v float32, fine *[1025]uint8, coarse *[4097]uint8) uint8 {
		if !(v > 0) {
			return 0
		}
		if v <= fineMax {
			return fine[int(v*65536.0+0.5)]
		}
		if v >= 1 {
			return coarse[4096]
		}
		return coarse[int(v*4096.0+0.5)]
	}

	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			if len(row) < 4 {
				continue
			}
			_ = row[len(row)-1]
			for i := 0; i < len(row); i += 4 {
				a := row[i+3]
				if a == 255 {
					lr, lg, lb := inR[row[i+0]], inG[row[i+1]], inB[row[i+2]]
					dr := m00*lr + m01*lg + m02*lb
					dg := m10*lr + m11*lg + m12*lb
					db := m20*lr + m21*lg + m22*lb
					row[i+0] = mapCh(dr, fineR, coarseR)
					row[i+1] = mapCh(dg, fineG, coarseG)
					row[i+2] = mapCh(db, fineB, coarseB)
					continue
				}
				if a == 0 {
					continue
				}
				a32 := uint32(a)
				r8 := uint8(min((uint32(row[i+0])*255+a32/2)/a32, 255))
				g8 := uint8(min((uint32(row[i+1])*255+a32/2)/a32, 255))
				b8 := uint8(min((uint32(row[i+2])*255+a32/2)/a32, 255))
				lr, lg, lb := inR[r8], inG[g8], inB[b8]
				nr := mapCh(m00*lr+m01*lg+m02*lb, fineR, coarseR)
				ng := mapCh(m10*lr+m11*lg+m12*lb, fineG, coarseG)
				nb := mapCh(m20*lr+m21*lg+m22*lb, fineB, coarseB)
				row[i+0] = uint8((uint32(nr)*a32 + 127) / 255)
				row[i+1] = uint8((uint32(ng)*a32 + 127) / 255)
				row[i+2] = uint8((uint32(nb)*a32 + 127) / 255)
			}
		}
	})
}

func runICCRows(h int, fn func(y0, y1 int)) {
	workers := min(runtime.GOMAXPROCS(0), max(1, h/64))
	if workers <= 1 {
		fn(0, h)
		return
	}
	rows := (h + workers - 1) / workers
	var wg sync.WaitGroup
	for y := 0; y < h; y += rows {
		y0, y1 := y, min(y+rows, h)
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(y0, y1)
	}
	wg.Wait()
}

type iccTRC struct {
	inLUT    [256]float64
	inFine   [1025]float64
	inCoarse [4097]float64
	outLUT   [4097]uint8
	outLUT16 [4097]float64
}

func parseICCXYZ(b []byte) ([3]float64, bool) {
	if len(b) < 20 || string(b[0:4]) != "XYZ " {
		return [3]float64{}, false
	}
	return [3]float64{
		s15Fixed16(b[8:12]),
		s15Fixed16(b[12:16]),
		s15Fixed16(b[16:20]),
	}, true
}

func s15Fixed16(b []byte) float64 {
	return float64(int32(binary.BigEndian.Uint32(b))) / 65536.0
}

func parseICCTRC(b []byte) (iccTRC, bool) {
	return parseICCTRCWithMode(b, true)
}

// evalICCTRCFunc parses a 'curv' or 'para' tag into its forward evaluation function and optional pure gamma
// without performing any inverse LUT construction (used by both parseICCTRCWithMode and mAB/mBA curve sequences).
func evalICCTRCFunc(b []byte) (eval func(x float64) float64, pureGamma float64, ok bool) {
	if len(b) < 12 {
		return nil, 0, false
	}
	switch string(b[0:4]) {
	case "curv":
		count := int(binary.BigEndian.Uint32(b[8:12]))
		switch {
		case count == 0:
			return func(x float64) float64 { return max(0, min(1, x)) }, 1.0, true
		case count == 1 && len(b) >= 14:
			gamma := float64(binary.BigEndian.Uint16(b[12:14])) / 256.0
			if gamma <= 0.01 || gamma > 20 {
				return nil, 0, false
			}
			return func(x float64) float64 { return math.Pow(max(0, min(1, x)), gamma) }, gamma, true
		case count > 1 && count <= (len(b)-12)/2:
			table := make([]float64, count)
			for i := 0; i < count; i++ {
				table[i] = float64(binary.BigEndian.Uint16(b[12+i*2:14+i*2])) / 65535.0
			}
			return func(x float64) float64 {
				x = max(0, min(1, x))
				pos := x * float64(count-1)
				lo := int(pos)
				if lo >= count-1 {
					return table[count-1]
				}
				frac := pos - float64(lo)
				return table[lo]*(1-frac) + table[lo+1]*frac
			}, 0, true
		default:
			return nil, 0, false
		}
	case "para":
		if len(b) < 16 {
			return nil, 0, false
		}
		fnType := binary.BigEndian.Uint16(b[8:10])
		need := []int{1, 3, 4, 5, 7}
		if int(fnType) >= len(need) || len(b) < 12+need[fnType]*4 {
			return nil, 0, false
		}
		var p [7]float64
		for i := 0; i < need[fnType]; i++ {
			p[i] = s15Fixed16(b[12+i*4 : 16+i*4])
		}
		g, a, bp, cp, dp, ep, fp := p[0], p[1], p[2], p[3], p[4], p[5], p[6]
		if fnType == 0 && g > 0.01 && g <= 20 {
			pureGamma = g
		}
		return func(x float64) float64 {
			x = max(0, min(1, x))
			switch fnType {
			case 0:
				if g <= 0.01 || g > 20 {
					return x
				}
				return math.Pow(x, g)
			case 1:
				if a != 0 && x >= -bp/a {
					return math.Pow(max(0, a*x+bp), g)
				}
				return 0
			case 2:
				if a != 0 && x >= -bp/a {
					return math.Pow(max(0, a*x+bp), g) + cp
				}
				return cp
			case 3:
				if x >= dp {
					return math.Pow(max(0, a*x+bp), g)
				}
				return cp * x
			case 4:
				if x >= dp {
					return math.Pow(max(0, a*x+bp), g) + ep
				}
				return cp*x + fp
			default:
				return x
			}
		}, pureGamma, true
	default:
		return nil, 0, false
	}
}

func parseICCTRCWithMode(b []byte, needOutLUT bool) (iccTRC, bool) {
	var t iccTRC
	eval, pureGamma, ok := evalICCTRCFunc(b)
	if !ok {
		return t, false
	}
	for i := 0; i < 256; i++ {
		t.inLUT[i] = max(0, min(1, eval(float64(i)/255.0)))
	}
	if !needOutLUT {
		return t, true
	}
	for i := 0; i <= 1024; i++ {
		t.inFine[i] = max(0, min(1, eval(float64(i)/65536.0)))
	}
	for i := 0; i <= 4096; i++ {
		t.inCoarse[i] = max(0, min(1, eval(float64(i)/4096.0)))
	}
	if pureGamma > 0 {
		invG := 1.0 / pureGamma
		for i := 0; i <= 4096; i++ {
			u := float64(i) / 4096.0
			v := math.Pow(u*u, invG)
			t.outLUT16[i] = clamp01F(v)
			t.outLUT[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
		}
		return t, true
	}
	// Invert monotonic TRC by binary search on eval() to construct a sqrt-indexed 4097-entry encoding LUT.
	// Sqrt spacing gives 64x finer resolution near black so pure-gamma profiles smoothly represent codes 0,1,2,3...
	for i := 0; i <= 4096; i++ {
		u := float64(i) / 4096.0
		target := u * u
		lo, hi := 0.0, 1.0
		for it := 0; it < 24; it++ {
			mid := (lo + hi) * 0.5
			if eval(mid) < target {
				lo = mid
			} else {
				hi = mid
			}
		}
		v := (lo + hi) * 0.5
		t.outLUT16[i] = clamp01F(v)
		t.outLUT[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
	}
	return t, true
}

func parseICCDesc(b []byte) string {
	if len(b) < 12 {
		return ""
	}
	switch string(b[0:4]) {
	case "desc":
		n := int(binary.BigEndian.Uint32(b[8:12]))
		if n > 0 && n <= len(b)-12 {
			s := string(bytes.TrimRight(b[12:12+n], "\x00"))
			return strings.TrimSpace(s)
		}
	case "mluc":
		if len(b) < 16 {
			return ""
		}
		count := int(binary.BigEndian.Uint32(b[8:12]))
		recSize := int(binary.BigEndian.Uint32(b[12:16]))
		if count <= 0 || recSize < 12 || count > (len(b)-16)/recSize {
			return ""
		}
		// Pick first valid UTF-16BE localized string (preferring en-US when present).
		var best string
		for i := 0; i < count; i++ {
			rec := b[16+i*recSize : 16+(i+1)*recSize]
			lang := string(rec[0:2])
			strLen := int(binary.BigEndian.Uint32(rec[4:8]))
			strOff := int(binary.BigEndian.Uint32(rec[8:12]))
			if strOff >= 0 && strLen >= 2 && strOff <= len(b) && strLen <= len(b)-strOff {
				u16 := make([]uint16, strLen/2)
				for j := range u16 {
					u16[j] = binary.BigEndian.Uint16(b[strOff+j*2 : strOff+j*2+2])
				}
				s := strings.TrimSpace(strings.TrimRight(string(utf16.Decode(u16)), "\x00"))
				if s != "" {
					if best == "" || lang == "en" {
						best = s
						if lang == "en" {
							break
						}
					}
				}
			}
		}
		return best
	}
	return ""
}

// ExtractICC extracts an embedded ICC color profile from JPEG, PNG, WebP, TIFF, HEIC/AVIF, or PSD bytes.
func ExtractICC(data []byte) []byte {
	if len(data) < 12 {
		return nil
	}
	switch {
	case data[0] == 0xFF && data[1] == 0xD8:
		return extractJPEGICC(data)
	case bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return extractPNGICC(data)
	case bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return extractWebPICC(data)
	case (data[0] == 'I' && data[1] == 'I' && data[2] == 0x2A && data[3] == 0x00) ||
		(data[0] == 'M' && data[1] == 'M' && data[2] == 0x00 && data[3] == 0x2A):
		return extractTIFFICC(data)
	case len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")):
		return extractISOBMFFICC(data)
	case len(data) >= 12 && bytes.Equal(data[:12], []byte{0x00, 0x00, 0x00, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A}):
		return extractISOBMFFICC(data)
	case bytes.Equal(data[:4], []byte("8BPS")):
		return extractPSDICC(data)
	}
	return nil
}

func extractJPEGICC(data []byte) []byte {
	var parts map[int][]byte
	var total int
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		m := data[pos]
		pos++
		if m == 0xD9 || m == 0xDA {
			break
		}
		if m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			break
		}
		payload := data[pos+2 : pos+segLen]
		pos += segLen
		if m == 0xE2 && len(payload) > 14 && bytes.Equal(payload[:12], []byte("ICC_PROFILE\x00")) {
			seq := int(payload[12])
			cnt := int(payload[13])
			if seq >= 1 && cnt >= seq && cnt <= 255 {
				if parts == nil {
					parts = make(map[int][]byte, cnt)
					total = cnt
				}
				if cnt == total {
					parts[seq] = payload[14:]
				}
			}
		}
	}
	if total <= 0 || len(parts) != total {
		return nil
	}
	var out bytes.Buffer
	for i := 1; i <= total; i++ {
		out.Write(parts[i])
	}
	return out.Bytes()
}

func extractPNGICC(data []byte) []byte {
	pos := 8
	for pos+12 <= len(data) {
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		next := pos + 12 + sz
		if sz < 0 || next > len(data) || next <= pos {
			break
		}
		if typ == "iCCP" {
			payload := data[pos+8 : pos+8+sz]
			nul := bytes.IndexByte(payload, 0)
			if nul > 0 && nul+2 < len(payload) && payload[nul+1] == 0 {
				if zr, err := zlib.NewReader(bytes.NewReader(payload[nul+2:])); err == nil {
					icc, err := io.ReadAll(io.LimitReader(zr, 16<<20))
					_ = zr.Close()
					if err == nil && len(icc) >= 128 {
						return icc
					}
				}
			}
			return nil
		}
		if typ == "IDAT" || typ == "IEND" {
			break
		}
		pos = next
	}
	return nil
}

func extractWebPICC(data []byte) []byte {
	pos := 12
	for pos+8 <= len(data) {
		tag := string(data[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if sz < 0 || pos+sz > len(data) {
			break
		}
		if tag == "ICCP" && sz >= 128 {
			return bytes.Clone(data[pos : pos+sz])
		}
		pos += sz
		if sz&1 == 1 && pos < len(data) {
			pos++
		}
	}
	return nil
}

func extractTIFFICC(data []byte) []byte {
	if len(data) < 8 {
		return nil
	}
	var bo binary.ByteOrder = binary.LittleEndian
	if data[0] == 'M' {
		bo = binary.BigEndian
	}
	ifdOff := int(bo.Uint32(data[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(data) {
		return nil
	}
	count := int(bo.Uint16(data[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < count && off+12 <= len(data); i++ {
		if bo.Uint16(data[off:off+2]) == 34675 {
			cnt := int(bo.Uint32(data[off+4 : off+8]))
			valOff := int(bo.Uint32(data[off+8 : off+12]))
			if cnt >= 128 && valOff >= 8 && valOff+cnt <= len(data) {
				return bytes.Clone(data[valOff : valOff+cnt])
			}
			return nil
		}
		off += 12
	}
	return nil
}

// extractISOBMFFICC locates colr boxes carrying embedded 'prof' or 'rICC' ICC profiles in HEIC/AVIF.
func extractISOBMFFICC(data []byte) []byte {
	// Search bounded header region (meta box normally lives in first 2MB).
	limit := min(len(data), 2<<20)
	off := 0
	for off+16 <= limit {
		idx := bytes.Index(data[off:limit], []byte("colr"))
		if idx < 0 {
			return nil
		}
		pos := off + idx
		if pos >= 4 {
			boxSize := int(binary.BigEndian.Uint32(data[pos-4 : pos]))
			if boxSize > 140 && pos-4+boxSize <= len(data) && pos+8 <= len(data) {
				colrType := string(data[pos+4 : pos+8])
				if colrType == "prof" || colrType == "rICC" {
					icc := data[pos+8 : pos-4+boxSize]
					if len(icc) >= 132 && string(icc[36:40]) == "acsp" {
						return bytes.Clone(icc)
					}
				}
			}
		}
		off = pos + 4
	}
	return nil
}

func extractPSDICC(data []byte) []byte {
	if len(data) < 34 {
		return nil
	}
	pos := 26
	colorLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4 + colorLen
	if pos+4 > len(data) {
		return nil
	}
	resLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
	pos += 4
	end := min(pos+resLen, len(data))
	for pos+12 <= end {
		if !bytes.Equal(data[pos:pos+4], []byte("8BIM")) {
			break
		}
		resID := binary.BigEndian.Uint16(data[pos+4 : pos+6])
		nameLen := int(data[pos+6])
		nameTot := 1 + nameLen
		if nameTot&1 == 1 {
			nameTot++
		}
		pos += 6 + nameTot
		if pos+4 > end {
			break
		}
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if sz < 0 || pos+sz > end {
			break
		}
		if resID == 1039 && sz >= 128 {
			return bytes.Clone(data[pos : pos+sz])
		}
		pos += sz
		if sz&1 == 1 {
			pos++
		}
	}
	return nil
}

// Active display ICC profile, SDR white level, rendering intent, and color-management toggle (shared across decoder workers).
var (
	colorMgmtMu        sync.RWMutex
	colorMgmtEnabled   = true
	displayProfile     *ICCProfile
	displaySDRWhite    = float32(203.0)
	activeRenderIntent = IntentRelativeBPC
)

// SetRenderIntent sets the active global ICC rendering intent and reports whether it changed.
func SetRenderIntent(intent RenderIntent) bool {
	if intent != IntentRelativeBPC && intent != IntentPerceptual {
		intent = IntentRelativeBPC
	}
	colorMgmtMu.Lock()
	changed := activeRenderIntent != intent
	if changed {
		activeRenderIntent = intent
	}
	colorMgmtMu.Unlock()
	return changed
}

// ActiveRenderIntent returns the active global ICC rendering intent (default IntentRelativeBPC).
func ActiveRenderIntent() RenderIntent {
	colorMgmtMu.RLock()
	v := activeRenderIntent
	colorMgmtMu.RUnlock()
	return v
}

// SetDisplaySDRWhiteNits records the active HDR monitor's Windows SDR content brightness in nits
// (falling back to ITU-R BT.2408 203.0 nits for out-of-range inputs).
func SetDisplaySDRWhiteNits(nits float32) {
	if !(nits >= 80.0 && nits <= 600.0) {
		nits = 203.0
	}
	colorMgmtMu.Lock()
	displaySDRWhite = nits
	colorMgmtMu.Unlock()
}

// DisplaySDRWhiteNits returns the active SDR white reference level in nits (default 203.0).
func DisplaySDRWhiteNits() float32 {
	colorMgmtMu.RLock()
	v := displaySDRWhite
	colorMgmtMu.RUnlock()
	return v
}

// HasActiveDisplayICC reports whether a non-sRGB monitor ICC profile is currently active
// (i.e. even untagged sRGB photos need an sRGB -> display ICC transform).
func HasActiveDisplayICC() bool {
	if !ColorManagementEnabled() {
		return false
	}
	p := EffectiveDisplayICCProfile()
	return p != nil && !p.IsSRGB()
}

// SetColorManagementEnabled toggles ICC color management for SDR display decoding.
func SetColorManagementEnabled(enabled bool) {
	colorMgmtMu.Lock()
	colorMgmtEnabled = enabled
	colorMgmtMu.Unlock()
}

// ColorManagementEnabled reports whether SDR ICC color management is active.
func ColorManagementEnabled() bool {
	colorMgmtMu.RLock()
	v := colorMgmtEnabled
	colorMgmtMu.RUnlock()
	return v
}

// SetDisplayICCProfile configures the active monitor's ICC profile (nil resets to sRGB target)
// and reports whether the active display color profile actually changed.
func SetDisplayICCProfile(raw []byte) bool {
	var parsed *ICCProfile
	if len(raw) >= 132 {
		if p, ok := ParseICC(raw); ok && (p.HasMatrix || (p.ColorSpace == "RGB " && p.hasAnyReverse3ChPipeline())) {
			parsed = p
		}
	}
	colorMgmtMu.Lock()
	var prevRaw []byte
	if displayProfile != nil {
		prevRaw = displayProfile.Raw
	}
	var newRaw []byte
	if parsed != nil {
		newRaw = parsed.Raw
	}
	changed := !bytes.Equal(prevRaw, newRaw)
	if changed {
		displayProfile = parsed
	}
	colorMgmtMu.Unlock()
	return changed
}

// DisplayICCProfile returns the currently configured monitor ICC profile (or nil for sRGB).
func DisplayICCProfile() *ICCProfile {
	colorMgmtMu.RLock()
	p := displayProfile
	colorMgmtMu.RUnlock()
	return p
}

// ApplyImageICC parses any embedded ICC profile (or PNG gAMA/cHRM / JPEG EXIF Adobe RGB fallback)
// in rawData, transforms img into the active display color space (when ColorManagementEnabled() is true),
// and returns the detected profile name.
func ApplyImageICC(img *image.RGBA, rawData []byte) string {
	icc := ExtractICC(rawData)
	if len(icc) > 0 {
		return ApplyICCBytes(img, icc)
	}
	if fb := FallbackProfileFromRawData(rawData); fb != nil {
		if ColorManagementEnabled() && img != nil {
			xf := BuildColorTransform(fb, EffectiveDisplayICCProfile())
			if !xf.IsNoop() {
				xf.TransformRGBA(img)
			}
		}
		return fb.Description
	}
	return ApplyICCBytes(img, nil)
}

// ApplyICCBytes transforms img from explicit iccBytes (or sRGB when iccBytes is empty) into the
// active display color space when ColorManagementEnabled() is true, returning the profile name.
func ApplyICCBytes(img *image.RGBA, iccBytes []byte) string {
	name, _ := ApplyICCBytesChecked(img, iccBytes)
	return name
}

// ApplyICCBytesChecked applies embedded/display ICC color management to img and reports both
// the profile description and whether any pixel values were actually modified (false on sRGB no-op).
func ApplyICCBytesChecked(img *image.RGBA, iccBytes []byte) (string, bool) {
	var srcProf *ICCProfile
	var name string
	if len(iccBytes) > 0 {
		if p, ok := ParseICC(iccBytes); ok {
			srcProf = p
			name = p.Description
		}
	}
	if !ColorManagementEnabled() || img == nil {
		return name, false
	}
	dstProf := EffectiveDisplayICCProfile()
	xf := BuildColorTransform(srcProf, dstProf)
	if !xf.IsNoop() {
		xf.TransformRGBA(img)
		return name, true
	}
	return name, false
}

// TransformNRGBA applies the ICC color transform in-place to a straight-alpha *image.NRGBA
// across all CPU cores while preserving straight alpha cleanly (zero premul/unpremul rounding).
func (t *ICCTransform) TransformNRGBA(img *image.NRGBA) {
	if t == nil || t.noop || img == nil {
		return
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if t.lut3D != nil {
		runICCRows(h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := img.Pix[y*img.Stride : y*img.Stride+w*4]
				for i := 0; i < len(row); i += 4 {
					if row[i+3] == 0 {
						continue
					}
					row[i+0], row[i+1], row[i+2] = t.evalLUT3D(row[i+0], row[i+1], row[i+2])
				}
			}
		})
		return
	}
	m := t.mat32
	m00, m01, m02 := m[0][0], m[0][1], m[0][2]
	m10, m11, m12 := m[1][0], m[1][1], m[1][2]
	m20, m21, m22 := m[2][0], m[2][1], m[2][2]
	inR, inG, inB := &t.inLUT32[0], &t.inLUT32[1], &t.inLUT32[2]
	fineR, fineG, fineB := &t.outFine[0], &t.outFine[1], &t.outFine[2]
	coarseR, coarseG, coarseB := &t.outCoarse[0], &t.outCoarse[1], &t.outCoarse[2]
	const fineMax = float32(1.0 / 64.0)
	mapCh := func(v float32, fine *[1025]uint8, coarse *[4097]uint8) uint8 {
		if !(v > 0) {
			return 0
		}
		if v <= fineMax {
			return fine[int(v*65536.0+0.5)]
		}
		if v >= 1 {
			return coarse[4096]
		}
		return coarse[int(v*4096.0+0.5)]
	}
	runICCRows(h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			if len(row) < 4 {
				continue
			}
			_ = row[len(row)-1]
			for i := 0; i < len(row); i += 4 {
				if row[i+3] == 0 {
					continue
				}
				lr, lg, lb := inR[row[i+0]], inG[row[i+1]], inB[row[i+2]]
				row[i+0] = mapCh(m00*lr+m01*lg+m02*lb, fineR, coarseR)
				row[i+1] = mapCh(m10*lr+m11*lg+m12*lb, fineG, coarseG)
				row[i+2] = mapCh(m20*lr+m21*lg+m22*lb, fineB, coarseB)
			}
		}
	})
}

// ApplyNRGBAICC applies embedded or active-monitor ICC color management (with PNG gAMA/cHRM and
// JPEG EXIF Adobe RGB fallbacks) to a straight-alpha *image.NRGBA.
func ApplyNRGBAICC(img *image.NRGBA, rawData []byte) {
	if !ColorManagementEnabled() || img == nil {
		return
	}
	var iccBytes []byte
	if len(rawData) >= 12 {
		iccBytes = ExtractICC(rawData)
	}
	if len(iccBytes) > 0 {
		ApplyNRGBAICCBytes(img, iccBytes)
		return
	}
	var srcProf *ICCProfile
	if len(rawData) >= 12 {
		srcProf = FallbackProfileFromRawData(rawData)
	}
	xf := BuildColorTransform(srcProf, EffectiveDisplayICCProfile())
	xf.TransformNRGBA(img)
}

// ApplyNRGBAICCBytes transforms a straight-alpha *image.NRGBA from pre-extracted iccBytes
// (or sRGB when empty) into the active display color space without re-scanning containers.
func ApplyNRGBAICCBytes(img *image.NRGBA, iccBytes []byte) {
	if !ColorManagementEnabled() || img == nil {
		return
	}
	var srcProf *ICCProfile
	if len(iccBytes) >= 132 {
		if p, ok := ParseICC(iccBytes); ok && p.ColorSpace != "CMYK" {
			srcProf = p
		}
	}
	dstProf := EffectiveDisplayICCProfile()
	xf := BuildColorTransform(srcProf, dstProf)
	xf.TransformNRGBA(img)
}

var (
	// Exact D65 Display P3 -> sRGB/BT.709 linear matrix (row sums == 1.00000000).
	p3ToSRGB = matrix{
		{1.22494018, -0.22494018, 0.0},
		{-0.04205695, 1.04205695, 0.0},
		{-0.01963755, -0.07863605, 1.09827360},
	}
	bt2020ToSRGB = matrix{
		{1.660491, -0.587641, -0.072850},
		{-0.124550, 1.132900, -0.008349},
		{-0.018151, -0.100579, 1.118730},
	}
)

// ExtractISOBMFFPrimaries locates a colr 'nclx' box in HEIC/AVIF/JXL data and returns its CICP
// colour_primaries code (e.g. 1=BT.709/sRGB, 12=Display P3, 9=BT.2020), or 0 if absent.
func ExtractISOBMFFPrimaries(data []byte) uint16 {
	limit := min(len(data), 2<<20)
	off := 0
	for off+16 <= limit {
		idx := bytes.Index(data[off:limit], []byte("colr"))
		if idx < 0 {
			return 0
		}
		pos := off + idx
		if pos >= 4 && pos+15 <= len(data) {
			boxSize := int(binary.BigEndian.Uint32(data[pos-4 : pos]))
			if boxSize >= 18 && pos-4+boxSize <= len(data) && string(data[pos+4:pos+8]) == "nclx" {
				prim := binary.BigEndian.Uint16(data[pos+8 : pos+10])
				if prim != 0 && prim != 2 {
					return prim
				}
			}
		}
		off = pos + 4
	}
	return 0
}

// syntheticCICPProfile builds a Matrix+TRC ICCProfile for wide-gamut SDR CICP primaries (Display P3 / BT.2020).
func syntheticCICPProfile(primaries uint16) (*ICCProfile, string) {
	var primToSRGB matrix
	var name string
	switch primaries {
	case 12: // Display P3 (D65)
		primToSRGB = p3ToSRGB
		name = "Display P3"
	case 9: // BT.2020 (D65)
		primToSRGB = bt2020ToSRGB
		name = "BT.2020"
	default:
		return nil, ""
	}
	toXYZD50 := matMul(srgbToXYZD50, primToSRGB)
	fromXYZD50, ok := toXYZD50.inverse()
	if !ok {
		return nil, ""
	}
	p := &ICCProfile{
		Description: name,
		ColorSpace:  "RGB ",
		PCS:         "XYZ ",
		HasMatrix:   true,
		ToXYZD50:    toXYZD50,
		FromXYZD50:  fromXYZD50,
		InLUT:       [3][256]float64{srgbDecodeLUT, srgbDecodeLUT, srgbDecodeLUT},
		InFine:      [3][1025]float64{srgbInFine, srgbInFine, srgbInFine},
		InCoarse:    [3][4097]float64{srgbInCoarse, srgbInCoarse, srgbInCoarse},
		OutLUT:      [3][4097]uint8{srgbEncodeLUT, srgbEncodeLUT, srgbEncodeLUT},
		OutLUT16:    [3][4097]float64{srgbEncode16LUT, srgbEncode16LUT, srgbEncode16LUT},
	}
	return p, name
}

// SyntheticCICPProfile returns a synthetic Matrix+TRC ICCProfile for wide-gamut SDR CICP primaries
// (12 = Display P3, 9 = BT.2020), or nil if primaries is standard sRGB / unsupported.
func SyntheticCICPProfile(primaries uint16) (*ICCProfile, string) {
	return syntheticCICPProfile(primaries)
}

// parseICCCICP parses an ICC v4.4 'cicp' tag (12 bytes: 'cicp' + 4B reserved + primaries + transfer + matrix + fullRange).
func parseICCCICP(b []byte) (primaries, transfer, mat uint8, fullRange bool, ok bool) {
	if len(b) < 12 || string(b[0:4]) != "cicp" {
		return 0, 0, 0, false, false
	}
	return b[8], b[9], b[10], b[11] != 0, true
}

func cicpPrimariesName(primaries uint8) string {
	switch primaries {
	case 1:
		return "sRGB"
	case 5:
		return "BT.470BG"
	case 6:
		return "SMPTE 170M"
	case 9:
		return "BT.2020"
	case 11:
		return "DCI-P3"
	case 12:
		return "Display P3"
	default:
		return ""
	}
}

func chromaticitiesToXYZD50(rx, ry, gx, gy, bx, by, wx, wy float64) (matrix, bool) {
	if wy <= 0.01 || ry <= 0.01 || gy <= 0.01 || by <= 0.01 {
		return matrix{}, false
	}
	basis := matrix{
		{rx, gx, bx},
		{ry, gy, by},
		{1 - rx - ry, 1 - gx - gy, 1 - bx - by},
	}
	invBasis, ok := basis.inverse()
	if !ok {
		return matrix{}, false
	}
	white := [3]float64{wx / wy, 1.0, (1 - wx - wy) / wy}
	scales := invBasis.mul(white)
	sW := bradford.mul(white)
	dW := bradford.mul([3]float64{0.96422, 1.0, 0.82521})
	if math.Abs(sW[0]) < 1e-12 || math.Abs(sW[1]) < 1e-12 || math.Abs(sW[2]) < 1e-12 {
		return matrix{}, false
	}
	invB, ok := bradford.inverse()
	if !ok {
		return matrix{}, false
	}
	diag := matrix{{dW[0] / sW[0], 0, 0}, {0, dW[1] / sW[1], 0}, {0, 0, dW[2] / sW[2]}}
	adapt := matMul(invB, matMul(diag, bradford))
	primMat := matrix{
		{basis[0][0] * scales[0], basis[0][1] * scales[1], basis[0][2] * scales[2]},
		{basis[1][0] * scales[0], basis[1][1] * scales[1], basis[1][2] * scales[2]},
		{basis[2][0] * scales[0], basis[2][1] * scales[1], basis[2][2] * scales[2]},
	}
	return matMul(adapt, primMat), true
}

func cicpPrimariesToXYZD50(primaries uint8) (matrix, bool) {
	switch primaries {
	case 1: // BT.709 / sRGB (D65)
		return srgbToXYZD50, true
	case 12: // Display P3 (D65)
		return matMul(srgbToXYZD50, p3ToSRGB), true
	case 9: // BT.2020 (D65)
		return matMul(srgbToXYZD50, bt2020ToSRGB), true
	case 11: // DCI-P3 (SMPTE RP 431-2, DCI white)
		return chromaticitiesToXYZD50(0.680, 0.320, 0.265, 0.690, 0.150, 0.060, 0.314, 0.351)
	case 5: // BT.470BG / EBU (D65)
		return chromaticitiesToXYZD50(0.640, 0.330, 0.290, 0.600, 0.150, 0.060, 0.3127, 0.3290)
	case 6: // SMPTE 170M / BT.601 (D65)
		return chromaticitiesToXYZD50(0.630, 0.340, 0.310, 0.595, 0.155, 0.070, 0.3127, 0.3290)
	default:
		return matrix{}, false
	}
}

func cicpSDRTransferLUTs(transfer uint8) (inLUT [256]float64, inFine [1025]float64, inCoarse [4097]float64, outLUT [4097]uint8, outLUT16 [4097]float64, ok bool) {
	if transfer == 16 || transfer == 18 {
		// PQ / HLG are HDR transfers; do not synthesize an SDR Matrix+TRC.
		return inLUT, inFine, inCoarse, outLUT, outLUT16, false
	}
	if transfer == 13 {
		// IEC 61966-2-1 sRGB
		return srgbDecodeLUT, srgbInFine, srgbInCoarse, srgbEncodeLUT, srgbEncode16LUT, true
	}
	var decode, encode func(float64) float64
	switch transfer {
	case 1, 6, 14, 15:
		// ITU-R BT.709 / BT.601 / BT.2020 SDR transfer (continuous H.273 constants)
		const (
			alpha = 1.09929682680944
			beta  = 0.018053968510807
			knee  = 4.5 * beta
		)
		decode = func(v float64) float64 {
			v = clamp01F(v)
			if v < knee {
				return v / 4.5
			}
			return math.Pow((v+alpha-1.0)/alpha, 1.0/0.45)
		}
		encode = func(l float64) float64 {
			l = clamp01F(l)
			if l < beta {
				return 4.5 * l
			}
			return alpha*math.Pow(l, 0.45) - (alpha - 1.0)
		}
	case 4: // Gamma 2.2 (BT.470M)
		decode = func(v float64) float64 { return math.Pow(clamp01F(v), 2.2) }
		encode = func(l float64) float64 { return math.Pow(clamp01F(l), 1.0/2.2) }
	case 5: // Gamma 2.8 (BT.470BG)
		decode = func(v float64) float64 { return math.Pow(clamp01F(v), 2.8) }
		encode = func(l float64) float64 { return math.Pow(clamp01F(l), 1.0/2.8) }
	case 8: // Linear
		decode = clamp01F
		encode = clamp01F
	default:
		return inLUT, inFine, inCoarse, outLUT, outLUT16, false
	}

	for i := 0; i < 256; i++ {
		inLUT[i] = clamp01F(decode(float64(i) / 255.0))
	}
	for i := 0; i <= 1024; i++ {
		inFine[i] = clamp01F(decode(float64(i) / 65536.0))
	}
	for i := 0; i <= 4096; i++ {
		u := float64(i) / 4096.0
		inCoarse[i] = clamp01F(decode(u))
		v := clamp01F(encode(u * u))
		outLUT16[i] = v
		outLUT[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
	}
	return inLUT, inFine, inCoarse, outLUT, outLUT16, true
}

// applyCICPToProfile populates Matrix+TRC fields on an ICC v4.4 profile that carries a valid
// SDR 'cicp' tag (matrix == 0, known SDR primaries + transfer) without Matrix+TRC or LUT tags.
func applyCICPToProfile(p *ICCProfile) bool {
	if p == nil || !p.HasCICP || p.CICPMatrix != 0 {
		return false
	}
	toXYZ, ok := cicpPrimariesToXYZD50(p.CICPPrimaries)
	if !ok {
		return false
	}
	fromXYZ, ok := toXYZ.inverse()
	if !ok {
		return false
	}
	inLUT, inFine, inCoarse, outLUT, outLUT16, ok := cicpSDRTransferLUTs(p.CICPTransfer)
	if !ok {
		return false
	}
	p.ToXYZD50 = toXYZ
	p.FromXYZD50 = fromXYZ
	p.InLUT = [3][256]float64{inLUT, inLUT, inLUT}
	p.InFine = [3][1025]float64{inFine, inFine, inFine}
	p.InCoarse = [3][4097]float64{inCoarse, inCoarse, inCoarse}
	p.OutLUT = [3][4097]uint8{outLUT, outLUT, outLUT}
	p.OutLUT16 = [3][4097]float64{outLUT16, outLUT16, outLUT16}
	p.HasMatrix = true
	return true
}

var (
	adobeRGBOnce sync.Once
	adobeRGBProf *ICCProfile
)

// AdobeRGBProfile returns the canonical Adobe RGB (1998) D50-adapted Matrix+TRC profile.
func AdobeRGBProfile() *ICCProfile {
	adobeRGBOnce.Do(func() {
		const gamma = 2.19921875
		toXYZ := matrix{
			{0.60974, 0.20528, 0.14919},
			{0.31111, 0.62567, 0.06322},
			{0.01947, 0.06087, 0.74457},
		}
		fromXYZ, _ := toXYZ.inverse()
		var inLUT [256]float64
		var inFine [1025]float64
		var inCoarse [4097]float64
		var outLUT [4097]uint8
		var outLUT16 [4097]float64
		for i := 0; i < 256; i++ {
			inLUT[i] = math.Pow(float64(i)/255.0, gamma)
		}
		for i := 0; i <= 1024; i++ {
			inFine[i] = math.Pow(float64(i)/65536.0, gamma)
		}
		for i := 0; i <= 4096; i++ {
			x := float64(i) / 4096.0
			inCoarse[i] = math.Pow(x, gamma)
			v := math.Pow(x*x, 1.0/gamma)
			outLUT16[i] = clamp01F(v)
			outLUT[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
		}
		adobeRGBProf = &ICCProfile{
			Description: "Adobe RGB (EXIF)",
			ColorSpace:  "RGB ",
			PCS:         "XYZ ",
			HasMatrix:   true,
			ToXYZD50:    toXYZ,
			FromXYZD50:  fromXYZ,
			InLUT:       [3][256]float64{inLUT, inLUT, inLUT},
			InFine:      [3][1025]float64{inFine, inFine, inFine},
			InCoarse:    [3][4097]float64{inCoarse, inCoarse, inCoarse},
			OutLUT:      [3][4097]uint8{outLUT, outLUT, outLUT},
			OutLUT16:    [3][4097]float64{outLUT16, outLUT16, outLUT16},
		}
	})
	return adobeRGBProf
}

// ParsePNGChromaticityProfile constructs a Matrix+TRC profile from PNG gAMA/cHRM chunks when
// no cICP, iCCP, or sRGB chunk is present. Returns nil when absent or effectively sRGB.
func ParsePNGChromaticityProfile(data []byte) *ICCProfile {
	if len(data) < 20 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return nil
	}
	var hasGamma, hasCHRM bool
	var gamma float64
	var chrm [8]float64 // rx, ry, gx, gy, bx, by, wx, wy
	pos := 8
	for pos+12 <= len(data) {
		sz := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		next := pos + 12 + sz
		if sz < 0 || next > len(data) || next <= pos {
			break
		}
		switch typ {
		case "cICP", "iCCP", "sRGB":
			return nil
		case "gAMA":
			if sz == 4 {
				gRaw := binary.BigEndian.Uint32(data[pos+8 : pos+12])
				if gRaw > 0 {
					inv := 100000.0 / float64(gRaw)
					if inv >= 0.5 && inv <= 5.0 {
						gamma = inv
						hasGamma = true
					}
				}
			}
		case "cHRM":
			if sz == 32 {
				wx := float64(binary.BigEndian.Uint32(data[pos+8:pos+12])) / 100000.0
				wy := float64(binary.BigEndian.Uint32(data[pos+12:pos+16])) / 100000.0
				rx := float64(binary.BigEndian.Uint32(data[pos+16:pos+20])) / 100000.0
				ry := float64(binary.BigEndian.Uint32(data[pos+20:pos+24])) / 100000.0
				gx := float64(binary.BigEndian.Uint32(data[pos+24:pos+28])) / 100000.0
				gy := float64(binary.BigEndian.Uint32(data[pos+28:pos+32])) / 100000.0
				bx := float64(binary.BigEndian.Uint32(data[pos+32:pos+36])) / 100000.0
				by := float64(binary.BigEndian.Uint32(data[pos+36:pos+40])) / 100000.0
				if wy > 0.01 && ry > 0.01 && gy > 0.01 && by > 0.01 {
					chrm = [8]float64{rx, ry, gx, gy, bx, by, wx, wy}
					hasCHRM = true
				}
			}
		case "IDAT", "IEND":
			pos = len(data)
			continue
		}
		pos = next
	}
	if !hasGamma && !hasCHRM {
		return nil
	}
	toXYZD50 := srgbToXYZD50
	if hasCHRM {
		var basis matrix
		for i := 0; i < 3; i++ {
			x, y := chrm[2*i], chrm[2*i+1]
			basis[0][i], basis[1][i], basis[2][i] = x, y, 1-x-y
		}
		invBasis, ok := basis.inverse()
		if !ok {
			return nil
		}
		wx, wy := chrm[6], chrm[7]
		white := [3]float64{wx / wy, 1.0, (1 - wx - wy) / wy}
		scales := invBasis.mul(white)
		sW := bradford.mul(white)
		dW := bradford.mul([3]float64{0.96422, 1.0, 0.82521})
		if math.Abs(sW[0]) < 1e-12 || math.Abs(sW[1]) < 1e-12 || math.Abs(sW[2]) < 1e-12 {
			return nil
		}
		invB, _ := bradford.inverse()
		diag := matrix{{dW[0] / sW[0], 0, 0}, {0, dW[1] / sW[1], 0}, {0, 0, dW[2] / sW[2]}}
		adapt := matMul(invB, matMul(diag, bradford))
		primMat := matrix{
			{basis[0][0] * scales[0], basis[0][1] * scales[1], basis[0][2] * scales[2]},
			{basis[1][0] * scales[0], basis[1][1] * scales[1], basis[1][2] * scales[2]},
			{basis[2][0] * scales[0], basis[2][1] * scales[1], basis[2][2] * scales[2]},
		}
		toXYZD50 = matMul(adapt, primMat)
	}
	fromXYZD50, ok := toXYZD50.inverse()
	if !ok {
		return nil
	}
	inLUT, inFine, inCoarse, outLUT, outLUT16 := srgbDecodeLUT, srgbInFine, srgbInCoarse, srgbEncodeLUT, srgbEncode16LUT
	if hasGamma {
		for i := 0; i < 256; i++ {
			inLUT[i] = math.Pow(float64(i)/255.0, gamma)
		}
		for i := 0; i <= 1024; i++ {
			inFine[i] = math.Pow(float64(i)/65536.0, gamma)
		}
		for i := 0; i <= 4096; i++ {
			x := float64(i) / 4096.0
			inCoarse[i] = math.Pow(x, gamma)
			v := math.Pow(x*x, 1.0/gamma)
			outLUT16[i] = clamp01F(v)
			outLUT[i] = uint8(min(max(math.Round(v*255.0), 0), 255))
		}
	}
	p := &ICCProfile{
		Description: "PNG gAMA/cHRM",
		ColorSpace:  "RGB ",
		PCS:         "XYZ ",
		HasMatrix:   true,
		ToXYZD50:    toXYZD50,
		FromXYZD50:  fromXYZD50,
		InLUT:       [3][256]float64{inLUT, inLUT, inLUT},
		InFine:      [3][1025]float64{inFine, inFine, inFine},
		InCoarse:    [3][4097]float64{inCoarse, inCoarse, inCoarse},
		OutLUT:      [3][4097]uint8{outLUT, outLUT, outLUT},
		OutLUT16:    [3][4097]float64{outLUT16, outLUT16, outLUT16},
	}
	if checkIsSRGBProfile(p) {
		return nil
	}
	return p
}

// IsJPEGExifAdobeRGB reports whether a JPEG without ICC carries EXIF ColorSpace=0xFFFF (uncalibrated)
// paired with InteropIFD InteropIndex="R03" (Adobe RGB 1998 per DCF 2.0).
func IsJPEGExifAdobeRGB(data []byte) bool {
	if len(data) < 24 || data[0] != 0xFF || data[1] != 0xD8 {
		return false
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		for pos < len(data) && data[pos] == 0xFF {
			pos++
		}
		if pos >= len(data) {
			break
		}
		m := data[pos]
		pos++
		if m == 0xD9 || m == 0xDA {
			break
		}
		if m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
			continue
		}
		if pos+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
		if segLen < 2 || pos+segLen > len(data) {
			break
		}
		payload := data[pos+2 : pos+segLen]
		pos += segLen
		if m == 0xE1 && len(payload) > 14 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
			tiff := payload[6:]
			var bo binary.ByteOrder = binary.LittleEndian
			if bytes.Equal(tiff[:2], []byte("MM")) {
				bo = binary.BigEndian
			} else if !bytes.Equal(tiff[:2], []byte("II")) {
				return false
			}
			if bo.Uint16(tiff[2:4]) != 0x2A {
				return false
			}
			ifd0 := int(bo.Uint32(tiff[4:8]))
			exifOff := findTIFFTagUint32(tiff, ifd0, bo, 0x8769)
			if exifOff <= 0 || exifOff+2 > len(tiff) {
				return false
			}
			cs, hasCS := findTIFFTagUint16(tiff, exifOff, bo, 0xA001)
			if !hasCS || cs != 0xFFFF {
				return false
			}
			iopOff := findTIFFTagUint32(tiff, exifOff, bo, 0xA005)
			if iopOff <= 0 || iopOff+2 > len(tiff) {
				return false
			}
			idxStr := findTIFFTagASCII(tiff, iopOff, bo, 0x0001)
			return strings.HasPrefix(idxStr, "R03")
		}
	}
	return false
}

func findTIFFTagUint32(tiff []byte, ifdOff int, bo binary.ByteOrder, want uint16) int {
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return -1
	}
	cnt := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < cnt && off+12 <= len(tiff); i++ {
		if bo.Uint16(tiff[off:off+2]) == want {
			return int(bo.Uint32(tiff[off+8 : off+12]))
		}
		off += 12
	}
	return -1
}

func findTIFFTagUint16(tiff []byte, ifdOff int, bo binary.ByteOrder, want uint16) (uint16, bool) {
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 0, false
	}
	cnt := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < cnt && off+12 <= len(tiff); i++ {
		if bo.Uint16(tiff[off:off+2]) == want {
			typ := bo.Uint16(tiff[off+2 : off+4])
			if typ == 3 {
				return bo.Uint16(tiff[off+8 : off+10]), true
			}
			if typ == 4 {
				return uint16(bo.Uint32(tiff[off+8 : off+12])), true
			}
			return 0, false
		}
		off += 12
	}
	return 0, false
}

func findTIFFTagASCII(tiff []byte, ifdOff int, bo binary.ByteOrder, want uint16) string {
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return ""
	}
	cnt := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	off := ifdOff + 2
	for i := 0; i < cnt && off+12 <= len(tiff); i++ {
		if bo.Uint16(tiff[off:off+2]) == want {
			n := int(bo.Uint32(tiff[off+4 : off+8]))
			if n <= 0 || n > 64 {
				return ""
			}
			var raw []byte
			if n <= 4 {
				raw = tiff[off+8 : off+8+n]
			} else {
				valOff := int(bo.Uint32(tiff[off+8 : off+12]))
				if valOff < 8 || valOff+n > len(tiff) {
					return ""
				}
				raw = tiff[valOff : valOff+n]
			}
			return strings.TrimRight(string(raw), "\x00 ")
		}
		off += 12
	}
	return ""
}

// FallbackProfileFromRawData returns a synthetic color profile for images without an embedded ICC
// profile (PNG gAMA/cHRM chunks or JPEG EXIF Adobe RGB DCF 2.0 R03 tag).
func FallbackProfileFromRawData(data []byte) *ICCProfile {
	if len(data) < 20 {
		return nil
	}
	if data[0] == 0xFF && data[1] == 0xD8 && IsJPEGExifAdobeRGB(data) {
		return AdobeRGBProfile()
	}
	if bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return ParsePNGChromaticityProfile(data)
	}
	return nil
}

// ApplySDRCICP transforms an SDR *image.RGBA tagged with wide-gamut CICP primaries (Display P3 or BT.2020)
// into the active display color space, returning the human-readable gamut label (e.g. "Display P3").
func ApplySDRCICP(img *image.RGBA, primaries, transfer uint16) (string, bool) {
	if transfer == 16 || transfer == 18 {
		return "", false
	}
	srcProf, name := syntheticCICPProfile(primaries)
	if srcProf == nil {
		return "", false
	}
	if !ColorManagementEnabled() || img == nil {
		return name, false
	}
	xf := BuildColorTransform(srcProf, EffectiveDisplayICCProfile())
	if !xf.IsNoop() {
		xf.TransformRGBA(img)
		return name, true
	}
	return name, false
}

// ApplyNRGBASDRCICP transforms a straight-alpha *image.NRGBA tagged with wide-gamut SDR CICP
// primaries (Display P3 / BT.2020) into the active display color space.
func ApplyNRGBASDRCICP(img *image.NRGBA, primaries, transfer uint16) (string, bool) {
	if transfer == 16 || transfer == 18 {
		return "", false
	}
	srcProf, name := syntheticCICPProfile(primaries)
	if srcProf == nil {
		return "", false
	}
	if !ColorManagementEnabled() || img == nil {
		return name, false
	}
	xf := BuildColorTransform(srcProf, EffectiveDisplayICCProfile())
	if !xf.IsNoop() {
		xf.TransformNRGBA(img)
		return name, true
	}
	return name, false
}

// ConvertSDRCICPToSRGB converts a straight-alpha *image.NRGBA tagged with wide-gamut SDR CICP
// primaries (Display P3 / BT.2020) strictly into standard sRGB (never baking monitor ICC).
func ConvertSDRCICPToSRGB(img *image.NRGBA, primaries, transfer uint16) (string, bool) {
	if transfer == 16 || transfer == 18 {
		return "", false
	}
	srcProf, name := syntheticCICPProfile(primaries)
	if srcProf == nil || img == nil {
		return name, false
	}
	xf := BuildColorTransform(srcProf, nil)
	if !xf.IsNoop() {
		xf.TransformNRGBA(img)
		return name, true
	}
	return name, false
}

var displayP3ICCOnce = sync.OnceValue(func() []byte {
	p, _ := syntheticCICPProfile(12)
	return buildSyntheticMatrixICC("Display P3", p.ToXYZD50)
})

// DisplayP3ICCBytes returns a spec-compliant ICC v2.4 Display P3 profile (Bradford D50 matrix +
// IEC 61966-2-1 sRGB TRC) suitable for embedding into PNG/JPEG/WebP/TIFF/AVIF/HEIC/JXL exports
// when the source carried pure CICP Display P3 primaries without an embedded ICC profile.
func DisplayP3ICCBytes() []byte {
	return bytes.Clone(displayP3ICCOnce())
}

func buildSyntheticMatrixICC(desc string, toXYZD50 matrix) []byte {
	encodeS15Fixed16 := func(v float64) uint32 {
		return uint32(int32(math.Round(v * 65536.0)))
	}
	makeXYZTag := func(x, y, z float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], encodeS15Fixed16(x))
		binary.BigEndian.PutUint32(b[12:16], encodeS15Fixed16(y))
		binary.BigEndian.PutUint32(b[16:20], encodeS15Fixed16(z))
		return b
	}
	// ICC v2 'desc' tag
	descBytes := append([]byte(desc), 0)
	descTag := make([]byte, 12+len(descBytes)+78)
	copy(descTag[0:4], "desc")
	binary.BigEndian.PutUint32(descTag[8:12], uint32(len(descBytes)))
	copy(descTag[12:], descBytes)

	// ICC v2 'text' copyright tag
	cprtStr := "Public Domain\x00"
	cprtTag := make([]byte, 8+len(cprtStr))
	copy(cprtTag[0:4], "text")
	copy(cprtTag[8:], cprtStr)

	// Shared 1024-entry IEC 61966-2-1 sRGB 'curv' TRC
	const nCurv = 1024
	curvTag := make([]byte, 12+nCurv*2)
	copy(curvTag[0:4], "curv")
	binary.BigEndian.PutUint32(curvTag[8:12], nCurv)
	for i := 0; i < nCurv; i++ {
		lin := Linear(float64(i) / float64(nCurv-1))
		v16 := uint16(min(max(math.Round(lin*65535.0), 0), 65535))
		binary.BigEndian.PutUint16(curvTag[12+i*2:14+i*2], v16)
	}

	wtptTag := makeXYZTag(0.96420288, 1.0, 0.82490540)
	rXYZTag := makeXYZTag(toXYZD50[0][0], toXYZD50[1][0], toXYZD50[2][0])
	gXYZTag := makeXYZTag(toXYZD50[0][1], toXYZD50[1][1], toXYZD50[2][1])
	bXYZTag := makeXYZTag(toXYZD50[0][2], toXYZD50[1][2], toXYZD50[2][2])

	type tagEntry struct {
		sig  string
		data []byte
		off  uint32
		sz   uint32
	}
	entries := []tagEntry{
		{sig: "desc", data: descTag},
		{sig: "cprt", data: cprtTag},
		{sig: "wtpt", data: wtptTag},
		{sig: "rXYZ", data: rXYZTag},
		{sig: "gXYZ", data: gXYZTag},
		{sig: "bXYZ", data: bXYZTag},
		{sig: "rTRC", data: curvTag},
		{sig: "gTRC", data: nil}, // shares rTRC offset
		{sig: "bTRC", data: nil}, // shares rTRC offset
	}

	headerAndTable := 128 + 4 + len(entries)*12
	var body bytes.Buffer
	var trcOff, trcSz uint32
	for i := range entries {
		if entries[i].data == nil {
			entries[i].off = trcOff
			entries[i].sz = trcSz
			continue
		}
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		off := uint32(headerAndTable + body.Len())
		sz := uint32(len(entries[i].data))
		entries[i].off = off
		entries[i].sz = sz
		if entries[i].sig == "rTRC" {
			trcOff, trcSz = off, sz
		}
		body.Write(entries[i].data)
	}
	for body.Len()%4 != 0 {
		body.WriteByte(0)
	}

	totalSize := headerAndTable + body.Len()
	out := make([]byte, totalSize)
	binary.BigEndian.PutUint32(out[0:4], uint32(totalSize))
	binary.BigEndian.PutUint32(out[8:12], 0x02400000) // ICC v2.4
	copy(out[12:16], "mntr")
	copy(out[16:20], "RGB ")
	copy(out[20:24], "XYZ ")
	copy(out[36:40], "acsp")
	// D50 PCS illuminant
	binary.BigEndian.PutUint32(out[68:72], 0x0000F6D6)
	binary.BigEndian.PutUint32(out[72:76], 0x00010000)
	binary.BigEndian.PutUint32(out[76:80], 0x0000D32D)

	binary.BigEndian.PutUint32(out[128:132], uint32(len(entries)))
	for i, e := range entries {
		p := 132 + i*12
		copy(out[p:p+4], e.sig)
		binary.BigEndian.PutUint32(out[p+4:p+8], e.off)
		binary.BigEndian.PutUint32(out[p+8:p+12], e.sz)
	}
	copy(out[headerAndTable:], body.Bytes())
	return out
}
