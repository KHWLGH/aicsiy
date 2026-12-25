package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

func (a *AppUI) currentEditSnapshot() editSnapshot {
	return editSnapshot{
		recipe:      a.Recipe.Clone(),
		rotation90:  a.editRotation90,
		annotations: a.Annotations.Clone(),
	}
}

func (a *AppUI) snapshotsEqual(x, y editSnapshot) bool {
	return x.recipe.ColorEqualApprox(y.recipe) &&
		math.Abs(x.recipe.StraightenDeg-y.recipe.StraightenDeg) <= 1e-6 &&
		math.Abs(x.recipe.PerspectiveV-y.recipe.PerspectiveV) <= 1e-6 &&
		math.Abs(x.recipe.PerspectiveH-y.recipe.PerspectiveH) <= 1e-6 &&
		x.recipe.FlipH == y.recipe.FlipH &&
		x.recipe.FlipV == y.recipe.FlipV &&
		x.recipe.Crop.EqualApprox(y.recipe.Crop) &&
		x.recipe.EffectiveCropBase().EqualApprox(y.recipe.EffectiveCropBase()) &&
		x.recipe.ResizeW == y.recipe.ResizeW &&
		x.recipe.ResizeH == y.recipe.ResizeH &&
		x.recipe.ResizeNearest == y.recipe.ResizeNearest &&
		x.rotation90 == y.rotation90 &&
		editor.AnnotationsEqual(x.annotations.Items, y.annotations.Items)
}

// pruneNoopTopSnapshot drops a speculative snapshot pushed on pointer-down when pointer-up leaves state unchanged.
func (a *AppUI) pruneNoopTopSnapshot() {
	n := len(a.editUndo)
	if n == 0 {
		return
	}
	if a.snapshotsEqual(a.editUndo[n-1], a.currentEditSnapshot()) {
		a.editUndo = a.editUndo[:n-1]
	}
}

func (a *AppUI) applyEditSnapshot(snap editSnapshot) {
	prevRot := a.State.Viewport.Rotation90
	prevCrop := a.Recipe.Crop
	prevBase := a.Recipe.EffectiveCropBase()

	rec := snap.recipe.Clone()
	rec.CropActive = a.State.CropActive
	if a.State.Mode == app.ModeAnnotate || a.State.CropActive {
		rec.SplitCompare = false
	}
	a.Recipe = rec
	a.adjustUI.autoActive = false
	a.adjustUI.resetTransient()
	a.cropUI.rulerActive = false
	a.cropUI.rulerDragging = false
	a.editRotation90 = snap.rotation90
	a.State.Viewport.Rotation90 = snap.rotation90
	a.State.Viewport.FlipH = a.Recipe.FlipH
	a.State.Viewport.FlipV = a.Recipe.FlipV
	a.Annotations.Items = snap.annotations.Clone().Items
	a.annotateUI.SelectedIdx = -1
	a.annotateUI.resetActiveGestures()
	a.annotateUI.clearMosaicCache()
	a.histCache.valid = false
	a.syncCropDraftFromRecipe()
	a.resizeWDraft = ""
	a.resizeHDraft = ""
	a.resizeLastW = 0
	a.resizeLastH = 0

	if prevRot != snap.rotation90 || !prevCrop.EqualApprox(snap.recipe.Crop) ||
		!prevBase.EqualApprox(snap.recipe.EffectiveCropBase()) {
		a.State.Viewport.Fit()
	}
}

func (a *AppUI) buildHistoryTimeline() (timeline []editSnapshot, activeIdx int) {
	cur := a.currentEditSnapshot()
	timeline = make([]editSnapshot, 0, len(a.editUndo)+1+len(a.editRedo))
	for _, u := range a.editUndo {
		timeline = append(timeline, u)
	}
	if len(timeline) > 0 && a.snapshotsEqual(timeline[len(timeline)-1], cur) {
		activeIdx = len(timeline) - 1
	} else {
		activeIdx = len(timeline)
		timeline = append(timeline, cur)
	}
	for i := len(a.editRedo) - 1; i >= 0; i-- {
		r := a.editRedo[i]
		if a.snapshotsEqual(timeline[len(timeline)-1], r) {
			continue
		}
		timeline = append(timeline, r)
	}
	return timeline, activeIdx
}

func (a *AppUI) jumpToHistoryIndex(c *myui.Context, targetIdx int) bool {
	a.commitPendingText()
	timeline, activeIdx := a.buildHistoryTimeline()
	if targetIdx < 0 || targetIdx >= len(timeline) || targetIdx == activeIdx {
		return false
	}
	newUndo := make([]editSnapshot, targetIdx)
	copy(newUndo, timeline[:targetIdx])

	target := timeline[targetIdx]

	rem := len(timeline) - 1 - targetIdx
	newRedo := make([]editSnapshot, 0, rem)
	for i := len(timeline) - 1; i > targetIdx; i-- {
		newRedo = append(newRedo, timeline[i])
	}

	a.editUndo = newUndo
	a.editRedo = newRedo
	a.applyEditSnapshot(target)
	if c != nil {
		if targetIdx < activeIdx {
			c.Toast(a.tr().Undo)
		} else {
			c.Toast(a.tr().Redo)
		}
	}
	return true
}

func fmtSignedFloat(v float64, decimals int) string {
	switch decimals {
	case 2:
		if math.Abs(v) < 0.005 {
			return "0.00"
		}
		if v > 0 {
			return fmt.Sprintf("+%.2f", v)
		}
		return fmt.Sprintf("%.2f", v)
	default:
		iv := int(math.Round(v))
		if iv > 0 {
			return fmt.Sprintf("+%d", iv)
		}
		return fmt.Sprintf("%d", iv)
	}
}

func annotationKindTitle(tr *i18n.Strings, k editor.AnnotateKind) string {
	switch k {
	case editor.AnnotateArrow:
		return tr.ToolArrow
	case editor.AnnotateLine:
		return tr.ToolLine
	case editor.AnnotateRect:
		return tr.ToolBox
	case editor.AnnotateEllipse:
		return tr.ToolEllipse
	case editor.AnnotatePen:
		return tr.ToolPen
	case editor.AnnotateHighlighter:
		return tr.ToolMarker
	case editor.AnnotateStep:
		return tr.ToolStep
	case editor.AnnotateText:
		return tr.ToolText
	case editor.AnnotateMosaic:
		return tr.ToolMosaic
	case editor.AnnotateSpotlight:
		return tr.ToolSpotlight
	default:
		return tr.AnnLayersHeading
	}
}

func describeHistoryStep(tr *i18n.Strings, prev, cur editSnapshot, rawW, rawH int) (label, detail string) {
	if !cur.recipe.IsModified() && cur.rotation90 == 0 && len(cur.annotations.Items) == 0 &&
		(prev.recipe.IsModified() || prev.rotation90 != 0 || len(prev.annotations.Items) > 0) {
		return tr.HistoryResetEdits, ""
	}

	// Preset / Multi-channel grading detection (with unchanged geometry/annotations)
	if prev.rotation90 == cur.rotation90 &&
		prev.recipe.Crop.EqualApprox(cur.recipe.Crop) &&
		prev.recipe.FlipH == cur.recipe.FlipH &&
		prev.recipe.FlipV == cur.recipe.FlipV &&
		math.Abs(prev.recipe.StraightenDeg-cur.recipe.StraightenDeg) <= 0.01 &&
		math.Abs(prev.recipe.PerspectiveV-cur.recipe.PerspectiveV) <= 0.01 &&
		math.Abs(prev.recipe.PerspectiveH-cur.recipe.PerspectiveH) <= 0.01 &&
		editor.AnnotationsEqual(prev.annotations.Items, cur.annotations.Items) {
		presets := []struct {
			p   editor.FilmPreset
			lbl string
		}{
			{editor.FilmOriginal, tr.PresetOrig},
			{editor.FilmVivid, tr.PresetVivid},
			{editor.FilmGolden, tr.PresetWarm},
			{editor.FilmNordic, tr.PresetCool},
			{editor.FilmSilverBW, tr.PresetMono},
			{editor.FilmPunchy, tr.PresetPunch},
			{editor.FilmFuji, tr.PresetFuji},
			{editor.FilmCinemaTeal, tr.PresetCinema},
		}
		if cur.recipe.ActivePreset != editor.FilmOriginal &&
			(cur.recipe.ActivePreset != prev.recipe.ActivePreset || math.Abs(cur.recipe.PresetAmount-prev.recipe.PresetAmount) > 0.5) {
			for _, fp := range presets {
				if fp.p == cur.recipe.ActivePreset {
					det := ""
					if math.Abs(cur.recipe.PresetAmount-100) > 0.5 {
						det = fmt.Sprintf("%.0f%%", cur.recipe.PresetAmount)
					}
					return fmt.Sprintf(tr.HistoryPresetFmt, fp.lbl), det
				}
			}
		}

		changedSliderCount := 0
		for _, pair := range [][2]float64{
			{prev.recipe.Exposure, cur.recipe.Exposure},
			{prev.recipe.Contrast, cur.recipe.Contrast},
			{prev.recipe.Highlights, cur.recipe.Highlights},
			{prev.recipe.Shadows, cur.recipe.Shadows},
			{prev.recipe.Whites, cur.recipe.Whites},
			{prev.recipe.Blacks, cur.recipe.Blacks},
			{prev.recipe.Warmth, cur.recipe.Warmth},
			{prev.recipe.Tint, cur.recipe.Tint},
			{prev.recipe.Vibrance, cur.recipe.Vibrance},
			{prev.recipe.Saturation, cur.recipe.Saturation},
			{prev.recipe.Clarity, cur.recipe.Clarity},
			{prev.recipe.Dehaze, cur.recipe.Dehaze},
			{prev.recipe.Sharpness, cur.recipe.Sharpness},
			{prev.recipe.Vignette, cur.recipe.Vignette},
		} {
			if math.Abs(pair[0]-pair[1]) > 0.01 {
				changedSliderCount++
			}
		}
		if changedSliderCount == 2 &&
			math.Abs(prev.recipe.Warmth-cur.recipe.Warmth) > 0.05 &&
			math.Abs(prev.recipe.Tint-cur.recipe.Tint) > 0.05 {
			return tr.HistoryWBPick, fmt.Sprintf("%+d/%+d", int(math.Round(cur.recipe.Warmth)), int(math.Round(cur.recipe.Tint)))
		}
		if changedSliderCount >= 3 {
			return tr.HistoryAutoEnhance, ""
		}
	}

	if !cur.recipe.HasGeometryEdits() && cur.rotation90 == 0 &&
		(prev.recipe.HasGeometryEdits() || prev.rotation90 != 0) {
		return tr.ResetCropBtn, ""
	}

	if prev.rotation90 != cur.rotation90 {
		delta := ((cur.rotation90-prev.rotation90)%360 + 360) % 360
		switch delta {
		case 90:
			return tr.RotateCW, "+90°"
		case 270:
			return tr.RotateCCW, "-90°"
		default:
			return tr.Rotate90Tool, "180°"
		}
	}

	if prev.recipe.FlipH != cur.recipe.FlipH {
		return tr.FlipH, ""
	}
	if prev.recipe.FlipV != cur.recipe.FlipV {
		return tr.FlipV, ""
	}

	if math.Abs(prev.recipe.StraightenDeg-cur.recipe.StraightenDeg) > 0.01 {
		v := cur.recipe.StraightenDeg
		d := "0.0°"
		if v > 0.05 {
			d = fmt.Sprintf("+%.1f°", v)
		} else if v < -0.05 {
			d = fmt.Sprintf("%.1f°", v)
		}
		return tr.StraightenHeading, d
	}
	if math.Abs(prev.recipe.PerspectiveV-cur.recipe.PerspectiveV) > 0.01 {
		return tr.PerspectiveVTitle, fmtSignedFloat(cur.recipe.PerspectiveV, 0)
	}
	if math.Abs(prev.recipe.PerspectiveH-cur.recipe.PerspectiveH) > 0.01 {
		return tr.PerspectiveHTitle, fmtSignedFloat(cur.recipe.PerspectiveH, 0)
	}

	if !prev.recipe.EffectiveCropBase().EqualApprox(cur.recipe.EffectiveCropBase()) &&
		cur.recipe.EffectiveCropBase().IsFull() &&
		prev.recipe.Crop.EqualApprox(cur.recipe.Crop) {
		return tr.HistoryExpandCrop, ""
	}

	if !prev.recipe.Crop.EqualApprox(cur.recipe.Crop) {
		if rawW > 0 && rawH > 0 {
			ow, oh := float64(rawW), float64(rawH)
			rot := ((cur.rotation90 % 360) + 360) % 360
			if rot == 90 || rot == 270 {
				ow, oh = oh, ow
			}
			cw := max(int(math.Round(ow*cur.recipe.Crop.Width())), 1)
			ch := max(int(math.Round(oh*cur.recipe.Crop.Height())), 1)
			return tr.HistoryCropFmt, fmt.Sprintf("%d×%d", cw, ch)
		}
		return tr.HistoryCropFmt, ""
	}

	if !editor.SpotHealsEqual(prev.recipe.SpotHeals, cur.recipe.SpotHeals) {
		if len(cur.recipe.SpotHeals) == 0 {
			return tr.SpotHealClear, ""
		}
		return tr.HistorySpotHeal, fmt.Sprintf("%d", len(cur.recipe.SpotHeals))
	}

	if prev.recipe.LUTPath != cur.recipe.LUTPath || math.Abs(prev.recipe.LUTIntensity-cur.recipe.LUTIntensity) > 0.5 {
		if cur.recipe.LUTPath == "" {
			return tr.LUTHeading, tr.LUTNone
		}
		return tr.LUTHeading, fmt.Sprintf("%d%%", int(math.Round(cur.recipe.LUTIntensity)))
	}

	if prev.recipe.ResizeW != cur.recipe.ResizeW || prev.recipe.ResizeH != cur.recipe.ResizeH || prev.recipe.ResizeNearest != cur.recipe.ResizeNearest {
		if cur.recipe.ResizeW > 0 && cur.recipe.ResizeH > 0 {
			return tr.ResizeHeading, fmt.Sprintf("%d×%d", cur.recipe.ResizeW, cur.recipe.ResizeH)
		}
		if prev.recipe.ResizeNearest != cur.recipe.ResizeNearest {
			return tr.ResizeNearestLabel, ""
		}
		return tr.ResizeHeading, tr.ResizeResetBtn
	}

	if !editor.AnnotationsEqual(prev.annotations.Items, cur.annotations.Items) {
		pn, cn := len(prev.annotations.Items), len(cur.annotations.Items)
		switch {
		case cn == 0 && pn > 0:
			return tr.HistoryClearAnn, ""
		case cn == pn+1:
			return fmt.Sprintf(tr.HistoryAddAnnFmt, annotationKindTitle(tr, cur.annotations.Items[cn-1].Kind)), ""
		case cn < pn:
			return tr.HistoryDeleteAnn, ""
		default:
			return tr.HistoryModifyAnn, ""
		}
	}

	if !prev.recipe.CurveMaster.EqualApprox(cur.recipe.CurveMaster) ||
		!prev.recipe.CurveR.EqualApprox(cur.recipe.CurveR) ||
		!prev.recipe.CurveG.EqualApprox(cur.recipe.CurveG) ||
		!prev.recipe.CurveB.EqualApprox(cur.recipe.CurveB) {
		return tr.HistoryCurveEdit, ""
	}
	for i := 0; i < editor.HSLBandCount; i++ {
		if !prev.recipe.HSL[i].EqualApprox(cur.recipe.HSL[i]) {
			return tr.HistoryHSLEdit, ""
		}
	}

	type sliderInfo struct {
		name string
		oldV float64
		newV float64
		dec  int
	}
	sliders := []sliderInfo{
		{tr.Exposure, prev.recipe.Exposure, cur.recipe.Exposure, 2},
		{tr.Contrast, prev.recipe.Contrast, cur.recipe.Contrast, 0},
		{tr.Highlights, prev.recipe.Highlights, cur.recipe.Highlights, 0},
		{tr.Shadows, prev.recipe.Shadows, cur.recipe.Shadows, 0},
		{tr.Whites, prev.recipe.Whites, cur.recipe.Whites, 0},
		{tr.Blacks, prev.recipe.Blacks, cur.recipe.Blacks, 0},
		{tr.Warmth, prev.recipe.Warmth, cur.recipe.Warmth, 0},
		{tr.Tint, prev.recipe.Tint, cur.recipe.Tint, 0},
		{tr.Vibrance, prev.recipe.Vibrance, cur.recipe.Vibrance, 0},
		{tr.Saturation, prev.recipe.Saturation, cur.recipe.Saturation, 0},
		{tr.Clarity, prev.recipe.Clarity, cur.recipe.Clarity, 0},
		{tr.Dehaze, prev.recipe.Dehaze, cur.recipe.Dehaze, 0},
		{tr.Sharpness, prev.recipe.Sharpness, cur.recipe.Sharpness, 0},
		{tr.Vignette, prev.recipe.Vignette, cur.recipe.Vignette, 0},
		{tr.Denoise, prev.recipe.Denoise, cur.recipe.Denoise, 0},
		{tr.Grain, prev.recipe.Grain, cur.recipe.Grain, 0},
	}
	for _, sl := range sliders {
		if math.Abs(sl.oldV-sl.newV) > 0.005 {
			return sl.name, fmtSignedFloat(sl.newV, sl.dec)
		}
	}

	return tr.EditTabAdjust, ""
}

func (a *AppUI) buildHistoryPopoverButton(c *myui.Context) {
	tr := a.tr()
	rawW, rawH := 0, 0
	if _, asset, _ := a.State.CurrentAsset(); asset != nil {
		rawW, rawH = asset.SourceDimensions()
	}
	timeline, activeIdx := a.buildHistoryTimeline()
	editsCount := max(len(timeline)-1, 0)

	histBtn := myui.Row(c.Key("quickedit-top-history")).
		Height(28).MinWidth(28).Padding(0, 7).Gap(4).
		AlignItems(myui.Center).Justify(myui.Center).
		Cursor(myui.CursorPointer).
		Tooltip(tr.HistoryTip).
		Label(tr.HistoryHeading)
	hov := histBtn.Hovered()
	StyleMattePill(histBtn, RadiusControl, a.historyPopoverOpen, hov)
	icoCol := ColorTextSecondary
	if a.historyPopoverOpen || editsCount > 0 {
		icoCol = ColorAccentBright
	} else if hov {
		icoCol = ColorTextPrimary
	}
	histBtn.Children(func() {
		myui.Icon(c, IconHistory).Size(13.5, 13.5).TextColor(icoCol).Shrink(0)
		if editsCount > 0 {
			myui.Text(c, fmt.Sprintf("%d", editsCount)).
				FontSize(10.5).Font(FontMono).FontWeight(600).FontFeatures("tnum").
				TextColor(icoCol).NoWrap().Shrink(0)
		}
	})
	if histBtn.Clicked() {
		want := !a.historyPopoverOpen
		if want {
			a.zoom.closeAll()
		}
		a.historyPopoverOpen = want
	}

	myui.PopoverBase(c, histBtn, &a.historyPopoverOpen, func(panel myui.Element) {
		panel.AttachTo(histBtn, myui.AnchorBottom, myui.AnchorTop).Margin(10, 0, 0, 0)
		panel.Width(272).Padding(10, 10, 10, 10).Gap(8).
			Label(tr.HistoryHeading)
		a.styleAcrylicPopover(panel, RadiusModal)

		myui.Row(c).FillWidth().Padding(0, 4).AlignItems(myui.Center).Gap(6).Children(func() {
			myui.Icon(c, IconHistory).Size(13, 13).TextColor(ColorAccentBright).Shrink(0)
			myui.Text(c, tr.HistoryHeading).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
			myui.Spacer(c)
			if editsCount > 0 {
				myui.Box(c).Padding(1, 7).Radius(RadiusSubControl).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
					myui.Text(c, fmt.Sprintf("%d", editsCount)).
						FontSize(10).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
				})
			}
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		clickedIdx := -1
		myui.Scroll(c.Key("qe-history-scroll")).MaxHeight(280).FillWidth().Children(func() {
			myui.Column(c.Key("qe-history-list")).FillWidth().Gap(2).Children(func() {
				for i := 0; i < len(timeline); i++ {
					idx := i
					isCurrent := idx == activeIdx
					isFuture := idx > activeIdx

					label := tr.HistoryOriginal
					detail := ""
					if idx > 0 {
						label, detail = describeHistoryStep(tr, timeline[idx-1], timeline[idx], rawW, rawH)
					}

					row := myui.Row(c.Key(fmt.Sprintf("hist-row-%d", idx))).
						FillWidth().Height(28).Padding(0, 8).Gap(7).
						AlignItems(myui.Center).
						Cursor(myui.CursorPointer)
					StyleSubtleBtn(row, RadiusControl, isCurrent, row.Hovered())

					row.Children(func() {
						dot := myui.Box(c).Size(6, 6).Radius(3).Shrink(0)
						switch {
						case isCurrent:
							dot.Background(ColorAccentBright)
						case isFuture:
							dot.Border(1, ColorTextMuted)
						default:
							dot.Background(myui.RGBA(148, 163, 184, 0.55))
						}

						lblCol := ColorTextPrimary
						detCol := ColorTextSecondary
						if isCurrent {
							detCol = ColorAccentBright
						} else if isFuture {
							lblCol = ColorTextMuted
							detCol = ColorTextMuted
						}
						myui.Text(c, label).
							FontSize(11.5).FontWeight(500).TextColor(lblCol).
							SingleLine().TruncateMiddle().Grow(1).MinWidth(0)
						if detail != "" {
							myui.Text(c, detail).
								FontSize(10).Font(FontMono).FontFeatures("tnum").TextColor(detCol).
								NoWrap().Shrink(0)
						}
					})
					if row.Clicked() {
						clickedIdx = idx
					}
				}
			})
		})
		if clickedIdx >= 0 {
			a.jumpToHistoryIndex(c, clickedIdx)
		}
	})
}
