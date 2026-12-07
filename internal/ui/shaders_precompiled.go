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
	dialShaderOnce   sync.Once
	dialPreShader    *myui.PrecompiledShader
	pillShaderOnce   sync.Once
	pillPreShader    *myui.PrecompiledShader
	alphaGridOnce    sync.Once
	alphaGridPreShdr *myui.PrecompiledShader
)

func inflateUIShaderHLSL(data []byte) string {
	r := flate.NewReader(bytes.NewReader(data))
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		panic("ui: corrupt precompiled shader HLSL: " + err.Error())
	}
	return string(out)
}

func newPrecompiledUIShader(b precompiledUIShaderBlob) *myui.PrecompiledShader {
	return myui.NewPrecompiledShader(myui.PrecompiledShaderSpec{
		Name:     b.name,
		HLSL:     inflateUIShaderHLSL(b.hlslFlate),
		Lanes:    b.lanes,
		CBSize:   b.cbSize,
		Words:    b.words,
		Backdrop: b.backdrop,
	})
}

func ensureDialShader() {
	dialShaderOnce.Do(func() {
		dialPreShader = newPrecompiledUIShader(preDialSpec)
	})
}

func ensureStagePillShader() {
	pillShaderOnce.Do(func() {
		pillPreShader = newPrecompiledUIShader(preStagePillSpec)
	})
}

func ensureAlphaGridShader() {
	alphaGridOnce.Do(func() {
		alphaGridPreShdr = newPrecompiledUIShader(preAlphaGridSpec)
	})
}

func (d *DialState) drawGlass(p *myui.Painter, r myui.Rect, blur, wheelRad, active, outerR, centerY, mode, tint, frost, winAct, contrastF, rootVeil, hasAcrF float32) {
	ensureDialShader()
	if d.vals == nil {
		d.vals = &uiShaderValues{words: make([]uint32, preDialSpec.words)}
	}
	d.vals.setFloat(preDial_WheelRad, wheelRad)
	d.vals.setFloat(preDial_Active, active)
	d.vals.setFloat(preDial_OuterR, outerR)
	d.vals.setFloat(preDial_CenterY, centerY)
	d.vals.setFloat(preDial_Mode, mode)
	d.vals.setFloat(preDial_Tint, tint)
	d.vals.setFloat(preDial_Frost, frost)
	d.vals.setFloat(preDial_WinActive, winAct)
	d.vals.setFloat(preDial_Contrast, contrastF)
	d.vals.setFloat(preDial_RootVeil, rootVeil)
	d.vals.setFloat(preDial_HasAcrylic, hasAcrF)
	dialPreShader.Draw(p, r, 0, blur, d.vals.words, [4]*myui.Bitmap{})
}

func (a *AppUI) drawStagePillGlass(p *myui.Painter, r myui.Rect, blur, radius, mode, tint, frost, hoverF, winActF, accentF, contrastF, rootVeil, railW, hasAcrF float32) {
	ensureStagePillShader()
	if a.pillVals == nil {
		a.pillVals = &uiShaderValues{words: make([]uint32, preStagePillSpec.words)}
	}
	a.pillVals.setFloat(preStagePill_Radius, radius)
	a.pillVals.setFloat(preStagePill_Mode, mode)
	a.pillVals.setFloat(preStagePill_Tint, tint)
	a.pillVals.setFloat(preStagePill_Frost, frost)
	a.pillVals.setFloat(preStagePill_Hover, hoverF)
	a.pillVals.setFloat(preStagePill_WinActive, winActF)
	a.pillVals.setFloat(preStagePill_Accent, accentF)
	a.pillVals.setFloat(preStagePill_Contrast, contrastF)
	a.pillVals.setFloat(preStagePill_RootVeil, rootVeil)
	a.pillVals.setFloat(preStagePill_RailW, railW)
	a.pillVals.setFloat(preStagePill_HasAcrylic, hasAcrF)
	pillPreShader.Draw(p, r, 0, blur, a.pillVals.words, [4]*myui.Bitmap{})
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
