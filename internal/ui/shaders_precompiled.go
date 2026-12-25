//go:build aicsiy_precompiled_shaders

package ui

import (
	"bytes"
	"compress/flate"
	"io"
	"math"
	"sync"

	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// CompareDiffOptions configures the GPU comparison difference heatmap shader (|A - B| * Gain).
type CompareDiffOptions struct {
	Gain   float32         // Amplification factor (<= 0 defaults to 4.0)
	RawRGB bool            // When true, outputs direct RGB |A - B| * Gain instead of thermal heatmap
	RotA   int             // Slot A clockwise 90-degree rotation
	FlipHA bool            // Slot A horizontal mirror
	FlipVA bool            // Slot A vertical mirror
	CropA  editor.CropRect // Slot A normalized visible sub-rect (zero defaults to FullCrop)
	RotB   int             // Slot B clockwise 90-degree rotation
	FlipHB bool            // Slot B horizontal mirror
	FlipVB bool            // Slot B vertical mirror
	CropB  editor.CropRect // Slot B normalized visible sub-rect (zero defaults to FullCrop)
}

type uiShaderValues struct {
	words []uint32
}

func (v *uiShaderValues) setFloat(off int, x float32) {
	v.words[off] = math.Float32bits(x)
}

func (v *uiShaderValues) setVec2(off int, x, y float32) {
	v.words[off] = math.Float32bits(x)
	v.words[off+1] = math.Float32bits(y)
}

var (
	alphaGridOnce      sync.Once
	alphaGridPreShdr   *myui.PrecompiledShader
	acrylicOnce        sync.Once
	acrylicPreShader   *myui.PrecompiledShader
	compareDiffOnce    sync.Once
	compareDiffPreShdr *myui.PrecompiledShader
	compareDiffValPool sync.Pool
)

func inflateUIShaderBytes(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	r := flate.NewReader(bytes.NewReader(data))
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		panic("ui: corrupt precompiled shader payload: " + err.Error())
	}
	return out
}

func newPrecompiledUIShader(b precompiledUIShaderBlob) *myui.PrecompiledShader {
	return myui.NewPrecompiledShader(myui.PrecompiledShaderSpec{
		Name:     b.name,
		HLSL:     string(inflateUIShaderBytes(b.hlslFlate)),
		DXBC:     inflateUIShaderBytes(b.dxbcFlate),
		DXBCSum:  b.dxbcSum,
		Lanes:    b.lanes,
		CBSize:   b.cbSize,
		Words:    b.words,
		Backdrop: b.backdrop,
	})
}

func ensureAlphaGridShader() {
	alphaGridOnce.Do(func() {
		alphaGridPreShdr = newPrecompiledUIShader(preAlphaGridSpec)
	})
}

func ensureAcrylicShader() {
	acrylicOnce.Do(func() {
		acrylicPreShader = newPrecompiledUIShader(preAcrylicSpec)
	})
}

func ensureCompareDiffShader() {
	compareDiffOnce.Do(func() {
		compareDiffPreShdr = newPrecompiledUIShader(preCompareDiffSpec)
	})
}

// PrecompileCompareDiffShader initializes the precompiled compareDiff shader.
func PrecompileCompareDiffShader() {
	ensureCompareDiffShader()
}

// CompareDiffShaderReady reports whether the precompiled compareDiff DXBC shader is ready on painter p.
func CompareDiffShaderReady(p *myui.Painter) bool {
	ensureCompareDiffShader()
	return p != nil && p.Accelerated() && compareDiffPreShdr != nil && compareDiffPreShdr.Compiled()
}

// DrawCompareDiff renders the real-time |A - B| * Gain difference heatmap directly from bmpA and bmpB
// into dst with zero extra GPU texture allocation. Returns true if drawn.
func DrawCompareDiff(p *myui.Painter, dst myui.Rect, bmpA, bmpB *myui.Bitmap, opts CompareDiffOptions) bool {
	if p == nil || bmpA == nil || bmpB == nil || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	ensureCompareDiffShader()
	var vals *uiShaderValues
	if v := compareDiffValPool.Get(); v != nil {
		vals = v.(*uiShaderValues)
	} else {
		vals = &uiShaderValues{words: make([]uint32, preCompareDiffSpec.words)}
	}
	defer compareDiffValPool.Put(vals)

	gain := opts.Gain
	if gain <= 0.01 {
		gain = 4.0
	}
	rawF := float32(0)
	if opts.RawRGB {
		rawF = 1
	}
	rotA := float32((((opts.RotA % 360) + 360) % 360) / 90)
	rotB := float32((((opts.RotB % 360) + 360) % 360) / 90)
	var fHA, fVA, fHB, fVB float32
	if opts.FlipHA {
		fHA = 1
	}
	if opts.FlipVA {
		fVA = 1
	}
	if opts.FlipHB {
		fHB = 1
	}
	if opts.FlipVB {
		fVB = 1
	}
	cropA := opts.CropA
	if !cropA.IsValid() {
		cropA = editor.FullCrop()
	}
	cropB := opts.CropB
	if !cropB.IsValid() {
		cropB = editor.FullCrop()
	}

	vals.setFloat(preCompareDiff_Gain, gain)
	vals.setFloat(preCompareDiff_RawRGB, rawF)
	vals.setFloat(preCompareDiff_RotA, rotA)
	vals.setFloat(preCompareDiff_FlipHA, fHA)
	vals.setFloat(preCompareDiff_FlipVA, fVA)
	vals.setVec2(preCompareDiff_CropOriginA, float32(cropA.Left), float32(cropA.Top))
	vals.setVec2(preCompareDiff_CropSizeA, float32(cropA.Width()), float32(cropA.Height()))
	vals.setFloat(preCompareDiff_RotB, rotB)
	vals.setFloat(preCompareDiff_FlipHB, fHB)
	vals.setFloat(preCompareDiff_FlipVB, fVB)
	vals.setVec2(preCompareDiff_CropOriginB, float32(cropB.Left), float32(cropB.Top))
	vals.setVec2(preCompareDiff_CropSizeB, float32(cropB.Width()), float32(cropB.Height()))
	compareDiffPreShdr.Draw(p, dst, 0, 0, vals.words, [4]*myui.Bitmap{bmpA, bmpB})
	return true
}

const precompiledAcrylicBuild = true

func acrylicShaderCompiled() bool {
	ensureAcrylicShader()
	return acrylicPreShader != nil && acrylicPreShader.Compiled()
}

func acrylicShaderReady(p *myui.Painter) bool {
	return p != nil && p.Accelerated() && acrylicShaderCompiled()
}

func (s *StageState) drawAlphaGrid(p *myui.Painter, dst myui.Rect, cellSize, lightVal float32) {
	ensureAlphaGridShader()
	if s.gridVals == nil {
		s.gridVals = &uiShaderValues{words: make([]uint32, preAlphaGridSpec.words)}
	}
	s.gridVals.setFloat(preAlphaGrid_CellSize, cellSize)
	s.gridVals.setFloat(preAlphaGrid_Light, lightVal)
	alphaGridPreShdr.Draw(p, dst, 0, 0, s.gridVals.words, [4]*myui.Bitmap{})
}

func (a *AppUI) drawFluentAcrylic(p *myui.Painter, r myui.Rect, radius float32, m acrylicMaterial) {
	ensureAcrylicShader()
	if a.acrylicVals == nil {
		a.acrylicVals = &uiShaderValues{words: make([]uint32, preAcrylicSpec.words)}
	}
	a.acrylicVals.setFloat(preAcrylic_Radius, radius)
	a.acrylicVals.setFloat(preAcrylic_TintR, float32(m.Tint.R)/255.0)
	a.acrylicVals.setFloat(preAcrylic_TintG, float32(m.Tint.G)/255.0)
	a.acrylicVals.setFloat(preAcrylic_TintB, float32(m.Tint.B)/255.0)
	a.acrylicVals.setFloat(preAcrylic_LumTarget, m.LumTarget)
	a.acrylicVals.setFloat(preAcrylic_LumOpacity, m.LumOpacity)
	a.acrylicVals.setFloat(preAcrylic_TintOpacity, m.TintOpacity)
	a.acrylicVals.setFloat(preAcrylic_SatBoost, m.SatBoost)
	a.acrylicVals.setFloat(preAcrylic_Exclusion, m.Exclusion)
	a.acrylicVals.setFloat(preAcrylic_NoiseAmt, m.NoiseAmt)
	a.acrylicVals.setFloat(preAcrylic_SheenAmt, m.SheenAmt)
	a.acrylicVals.setFloat(preAcrylic_RimMode, m.RimMode)
	a.acrylicVals.setFloat(preAcrylic_HasOSMat, m.HasOSMat)
	a.acrylicVals.setFloat(preAcrylic_RootVeil, m.RootVeil)
	a.acrylicVals.setFloat(preAcrylic_MicaAlpha, m.MicaAlpha)
	a.acrylicVals.setFloat(preAcrylic_AccentR, float32(m.Accent.R)/255.0)
	a.acrylicVals.setFloat(preAcrylic_AccentG, float32(m.Accent.G)/255.0)
	a.acrylicVals.setFloat(preAcrylic_AccentB, float32(m.Accent.B)/255.0)
	acrylicPreShader.Draw(p, r, radius, m.Blur, a.acrylicVals.words, [4]*myui.Bitmap{})
}
