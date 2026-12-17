//go:build aicsiy_precompiled_shaders

package ui

import (
	"bytes"
	"compress/flate"
	"io"
	"math"
	"sync"

	myui "github.com/egoist/mygo/ui"
)

type uiShaderValues struct {
	words []uint32
}

func (v *uiShaderValues) setFloat(off int, x float32) {
	v.words[off] = math.Float32bits(x)
}

var (
	alphaGridOnce    sync.Once
	alphaGridPreShdr *myui.PrecompiledShader
	acrylicOnce      sync.Once
	acrylicPreShader *myui.PrecompiledShader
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
