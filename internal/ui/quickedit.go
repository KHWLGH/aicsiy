package ui

import (
	"fmt"
	"math"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

// CropDragState tracks active dragging of a crop handle or the split-compare curtain.
type CropDragState struct {
	handle     string // "", "tl", "tr", "bl", "br", "l", "r", "t", "b", "move", "split"
	hoverPart  string
	startX     float32
	startY     float32
	startCrop  editor.CropRect
	startSplit float64
}

// buildQuickEditDockView renders the bottom Semicircular Refractive Liquid Glass Straighten Dial
// strictly when inside the Crop & Geometry workspace (leaving Light & Color and Annotate 100% unobstructed).
func (a *AppUI) buildQuickEditDockView(c *myui.Context, stageW, stageH, imgW, imgH float32, insets app.SafeInsets) {
	if a.State.EditTab != app.EditTabCrop {
		return
	}
	wrap := myui.Row(c.Key("quickedit-dock-wrap")).
		Absolute().Bottom(12).Left(0).Right(0).
		Justify(myui.Center).AlignItems(myui.End).
		PassThrough()
	wrap.Children(func() {
		a.buildStraightenDial(c)
	})
}

// buildQuickEditDrawerView renders the focused 3-Workspace Quick Edit Studio inside the right drawer:
// - Tab 1 (Crop & Geo): Output size + Preview Crop CTA, Rotate/Flip 2x2 grid, 7 Aspect pills, Straighten slider
// - Tab 2 (Light & Color): Live Graded RGB/Luma Histogram, 6 Film Presets, 6 Zero-Centered Sliders
// - Tab 3 (Annotate): 5 Tools (incl. Ellipse & Real Live Mosaic), Ink Swatches, Stroke Sizes, Select/Delete/Undo
// Plus a unified persistent footer ([Reset] [Copy] [Overwrite] + [Save Copy Ctrl+S]).
func (a *AppUI) buildQuickEditDrawerView(c *myui.Context, stageW float32) {
	st := a.State
	tr := a.tr()
	_, asset, _ := st.CurrentAsset()

	var fullOrientedW, fullOrientedH float64 = 1600, 1000
	if asset != nil {
		ew, eh := st.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
		fullOrientedW, fullOrientedH = float64(ew), float64(eh)
	}

	myui.Column(c.Key("qe-drawer-root")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
		// Fallback compact workspace switcher inside drawer when window is narrow (<620 DIP stage)
		if st.StageW < 620 {
			myui.Row(c.Key("qe-narrow-tabs")).FillWidth().Padding(0, 14, 8, 14).Gap(4).Children(func() {
				for _, item := range []struct {
					tab   app.EditTab
					label string
				}{
					{app.EditTabCrop, tr.TabCrop},
					{app.EditTabAdjust, tr.TabAdjust},
					{app.EditTabAnnotate, tr.TabAnnotate},
				} {
					item := item
					act := st.EditTab == item.tab
					b := myui.Box(c.Key(fmt.Sprintf("ntab-%d", item.tab))).Grow(1).Height(28).Center().Cursor(myui.CursorPointer).Label(item.label)
					StyleGlassCard(b, 14, act, b.Hovered())
					b.Children(func() {
						myui.Text(c, item.label).FontSize(11).TextColor(ColorTextPrimary).SingleLine()
					})
					if b.Clicked() {
						st.EditTab = item.tab
						st.Viewport.Fit()
					}
				}
			})
		}

		// Scrollable workspace body (guarantees zero clipping at any window height!)
		myui.Scroll(c.Key("qe-scroll")).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
			myui.Column(c).FillWidth().Padding(4, 16, 16, 16).Gap(15).Children(func() {
				switch st.EditTab {
				case app.EditTabCrop:
					a.buildCropWorkspacePanel(c, fullOrientedW, fullOrientedH)
				case app.EditTabAnnotate:
					if a.buildAnnotatePanel != nil {
						a.buildAnnotatePanel(c)
					}
				default:
					a.buildAdjustWorkspacePanel(c, asset)
				}
			})
		})

		myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

		// Persistent Unified Export & Reset Footer
		modified := a.Recipe.IsModified() || st.Viewport.Rotation90 != 0 || a.hasAnnotations()
		myui.Column(c.Key("qe-footer")).FillWidth().Padding(10, 16, 14, 16).Gap(8).Shrink(0).Children(func() {
			myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
				resetBtn := myui.Row(c.Key("qe-reset")).
					Grow(0.82).Height(30).Padding(0, 6).Gap(4).Center().
					Cursor(myui.CursorPointer).
					Label(tr.Reset)
				StyleGlassCard(resetBtn, 15, false, modified && resetBtn.Hovered())
				resetCol := ColorTextMuted
				if modified {
					resetCol = ColorTextPrimary
				}
				resetBtn.Children(func() {
					myui.Icon(c, IconReset).Size(11.5, 11.5).TextColor(resetCol).Shrink(0)
					myui.Text(c, tr.Reset).FontSize(11.5).TextColor(resetCol).SingleLine()
				})
				if resetBtn.Clicked() && modified {
					a.Recipe.Reset()
					st.Viewport.Rotation90 = 0
					a.Annotations.Clear()
					a.annotateUI.SelectedIdx = -1
					st.Viewport.Fit()
					c.Toast(tr.ToastResetEdits)
				}

				copyBtn := myui.Row(c.Key("qe-copy")).
					Grow(1.18).Height(30).Padding(0, 6).Gap(4).Center().
					Cursor(myui.CursorPointer).
					Tooltip(cmdKeySymbol() + "C").
					Label(tr.MenuCopyImage)
				StyleGlassCard(copyBtn, 15, false, copyBtn.Hovered())
				copyBtn.Children(func() {
					myui.Icon(c, IconCopy).Size(11.5, 11.5).TextColor(ColorTextSecondary).Shrink(0)
					myui.Text(c, tr.MenuCopyImage).FontSize(11.5).TextColor(ColorTextPrimary).SingleLine()
				})
				if copyBtn.Clicked() && a.onCopyShortcut != nil {
					a.onCopyShortcut(c)
				}

				overBtn := myui.Row(c.Key("qe-overwrite")).
					Grow(1.0).Height(30).Padding(0, 6).Center().
					Cursor(myui.CursorPointer).
					Tooltip(tr.SaveOverwriteTip).
					Label(tr.SaveOverwrite)
				StyleGlassCard(overBtn, 15, false, overBtn.Hovered())
				overBtn.Children(func() {
					myui.Text(c, tr.SaveOverwrite).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine()
				})
				if overBtn.Clicked() {
					a.saveOverwriteCurrent(c)
				}
			})

			saveBtn := myui.Row(c.Key("qe-save-copy")).
				FillWidth().Height(38).Padding(0, 16).Gap(7).
				Center().Radius(19).
				Material(AccentGlass()).
				Shadow(0, 8, 22, 0, myui.RGBA(14, 165, 233, 0.28)).
				Cursor(myui.CursorPointer).
				Label(tr.SaveCopy)
			saveBtn.Children(func() {
				myui.Icon(c, IconSave).Size(14, 14).TextColor(ColorAccentBright)
				myui.Text(c, tr.SaveCopy).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
				myui.Text(c, cmdKeySymbol()+"S").FontSize(11).Font("monospace").TextColor(ColorAccentBright).SingleLine()
			})
			if saveBtn.Clicked() && a.onSaveShortcut != nil {
				a.onSaveShortcut(c)
			}
		})
	})
}

func (a *AppUI) buildCropWorkspacePanel(c *myui.Context, imgW, imgH float64) {
	st := a.State
	tr := a.tr()

	outW := max(int(math.Round(imgW*a.Recipe.Crop.Width())), 1)
	outH := max(int(math.Round(imgH*a.Recipe.Crop.Height())), 1)

	// 1. Live Output Dimensions Card + 1-Click "Preview Crop" CTA
	summary := myui.Column(c.Key("crop-summary-card")).FillWidth().Padding(10, 12).Gap(8)
	StyleGlassCard(summary, 12, false, false)
	summary.Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Children(func() {
			myui.Text(c, fmt.Sprintf(tr.CroppedSizeFmt, outW, outH)).
				FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine()
			myui.Spacer(c)
			myui.Text(c, cache.FormatAspectRatio(outW, outH)).
				FontSize(10.5).Font("monospace").TextColor(ColorAccentCyan).SingleLine()
		})

		applyBtn := myui.Row(c.Key("btn-apply-crop-preview")).
			FillWidth().Height(30).Gap(6).Center().
			Cursor(myui.CursorPointer).
			Label(tr.ApplyCrop)
		StyleGlassCard(applyBtn, 15, true, applyBtn.Hovered())
		applyBtn.Children(func() {
			myui.Icon(c, IconCheck).Size(13, 13).TextColor(ColorAccentBright)
			myui.Text(c, tr.ApplyCrop).FontSize(12).FontWeight(600).TextColor(ColorTextPrimary).SingleLine()
		})
		if applyBtn.Clicked() {
			st.EditTab = app.EditTabAdjust
			st.Viewport.Fit()
		}
	})

	// 2. Rotate & Mirror 2x2 Grid
	myui.Column(c).FillWidth().Gap(8).Children(func() {
		myui.Text(c, tr.TransformHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			if geoActionTile(c, "geo-rot-l", IconRotateCCW, tr.RotLeft, false).Clicked() {
				st.Viewport.RotateCCW()
				a.Recipe.Crop = a.Recipe.Crop.RotateCCW()
			}
			if geoActionTile(c, "geo-rot-r", IconRotate, tr.RotRight, false).Clicked() {
				st.Viewport.RotateCW()
				a.Recipe.Crop = a.Recipe.Crop.RotateCW()
			}
		})
		myui.Row(c).FillWidth().Gap(6).Children(func() {
			if geoActionTile(c, "geo-flip-h", IconFlipH, tr.FlipH, a.Recipe.FlipH).Clicked() {
				a.Recipe.FlipH = !a.Recipe.FlipH
				a.Recipe.Crop = a.Recipe.Crop.FlipHoriz()
			}
			if geoActionTile(c, "geo-flip-v", IconFlipV, tr.FlipV, a.Recipe.FlipV).Clicked() {
				a.Recipe.FlipV = !a.Recipe.FlipV
				a.Recipe.Crop = a.Recipe.Crop.FlipVert()
			}
		})
	})

	// 3. Aspect Ratio Presets (7 options across 2 clean rows)
	myui.Column(c).FillWidth().Gap(8).Children(func() {
		myui.Text(c, tr.AspectHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		row1 := []struct {
			preset editor.AspectPreset
			key    string
			label  string
		}{
			{editor.AspectFree, "free", tr.AspectFree},
			{editor.AspectOriginal, "orig", tr.AspectOrig},
			{editor.Aspect16x9, "16x9", "16:9"},
		}
		row2 := []struct {
			preset editor.AspectPreset
			key    string
			label  string
		}{
			{editor.Aspect4x3, "4x3", "4:3"},
			{editor.Aspect3x2, "3x2", "3:2"},
			{editor.Aspect1x1, "1x1", "1:1"},
			{editor.Aspect9x16, "9x16", "9:16"},
		}

		renderAspectRow := func(items []struct {
			preset editor.AspectPreset
			key    string
			label  string
		}) {
			myui.Row(c).FillWidth().Gap(5).Children(func() {
				for _, item := range items {
					item := item
					active := a.Recipe.Aspect == item.preset
					seg := myui.Box(c.Key("asp-"+item.key)).
						Grow(1).Height(30).Center().
						Cursor(myui.CursorPointer).
						Label(item.label)
					StyleGlassCard(seg, 15, active, seg.Hovered())
					fg := ColorTextSecondary
					if active {
						fg = ColorTextPrimary
					}
					seg.Children(func() {
						t := myui.Text(c, item.label).FontSize(11.5).TextColor(fg).SingleLine()
						if active {
							t.FontWeight(600)
						}
					})
					if seg.Clicked() {
						a.Recipe.Aspect = item.preset
						ratio := item.preset.RatioFor(imgW, imgH)
						if item.preset == editor.AspectFree {
							// Keep current crop bounds unlocked
						} else {
							a.Recipe.Crop = editor.FitCropToAspect(imgW, imgH, ratio)
						}
					}
				}
			})
		}
		renderAspectRow(row1)
		renderAspectRow(row2)
	})

	// 4. Straighten Angle Fine Slider (synced live with bottom Liquid Glass Dial!)
	darkroomSlider(c, "sl-straighten", tr.StraightenHeading, tr.SliderResetTip, &a.Recipe.StraightenDeg, -15.0, 15.0, func(v float64) string {
		if math.Abs(v) < 0.05 {
			return "0.0°"
		}
		if v > 0 {
			return fmt.Sprintf("+%.1f°", v)
		}
		return fmt.Sprintf("%.1f°", v)
	})

	if a.Recipe.HasGeometryEdits() || st.Viewport.Rotation90 != 0 {
		rstGeo := myui.Row(c.Key("btn-reset-geo")).
			FillWidth().Height(30).Gap(5).Center().
			Cursor(myui.CursorPointer).
			Label(tr.ResetGeo)
		StyleGlassCard(rstGeo, 15, false, rstGeo.Hovered())
		rstGeo.Children(func() {
			myui.Icon(c, IconReset).Size(12, 12).TextColor(ColorTextSecondary)
			myui.Text(c, tr.ResetGeo).FontSize(11.5).TextColor(ColorTextSecondary).SingleLine()
		})
		if rstGeo.Clicked() {
			a.Recipe.ResetGeometry()
			st.Viewport.Rotation90 = 0
		}
	}
}

func geoActionTile(c *myui.Context, key string, ico *myui.SVG, label string, active bool) myui.Element {
	tile := myui.Row(c.Key(key)).
		Grow(1).Height(34).Padding(0, 10).Gap(6).
		AlignItems(myui.Center).Justify(myui.Center).
		Cursor(myui.CursorPointer).
		Label(label)
	StyleGlassCard(tile, 10, active, tile.Hovered())
	fg := ColorTextPrimary
	icoCol := ColorTextSecondary
	if active {
		icoCol = ColorAccentBright
	}
	tile.Children(func() {
		myui.Icon(c, ico).Size(14, 14).TextColor(icoCol)
		myui.Text(c, label).FontSize(11.5).TextColor(fg).SingleLine()
	})
	return tile
}

func (a *AppUI) buildAdjustWorkspacePanel(c *myui.Context, asset *decoder.Asset) {
	tr := a.tr()

	// 1. Live Real-Time Graded RGB/Luma Waveform Histogram
	var hist cache.Histogram
	if asset != nil && asset.Thumb != nil {
		rec := a.Recipe
		if rec.HasColorEdits() {
			hist = cache.ComputeTransformedHistogram(asset.Thumb, func(r, g, b float64) (float64, float64, float64) {
				return editor.EvalGradeSRGB(r, g, b, rec)
			})
		} else {
			hist = a.metaStore.Get(asset.Path, asset.Thumb).Hist
			if !hist.Valid {
				hist = cache.ComputeHistogram(asset.Thumb)
			}
		}
	}
	buildHistogramCard(c, "qe-hist", tr.HistogramHeading, hist)

	// 2. Curated Darkroom Film Presets (3x2 grid)
	myui.Column(c).FillWidth().Gap(7).Children(func() {
		myui.Text(c, tr.PresetsHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
		presets := []struct {
			p     editor.FilmPreset
			key   string
			label string
		}{
			{editor.FilmOriginal, "orig", tr.PresetOrig},
			{editor.FilmVivid, "vivid", tr.PresetVivid},
			{editor.FilmGolden, "warm", tr.PresetWarm},
			{editor.FilmNordic, "cool", tr.PresetCool},
			{editor.FilmSilverBW, "mono", tr.PresetMono},
			{editor.FilmPunchy, "punch", tr.PresetPunch},
		}
		for rIdx := 0; rIdx < 2; rIdx++ {
			slice := presets[rIdx*3 : rIdx*3+3]
			myui.Row(c).FillWidth().Gap(5).Children(func() {
				for _, item := range slice {
					item := item
					isOrigActive := item.p == editor.FilmOriginal && !a.Recipe.HasColorEdits()
					isMonoActive := item.p == editor.FilmSilverBW && a.Recipe.Saturation <= -49.5
					act := isOrigActive || isMonoActive
					btn := myui.Box(c.Key("preset-"+item.key)).
						Grow(1).Height(28).Center().
						Cursor(myui.CursorPointer).
						Label(item.label)
					StyleGlassCard(btn, 14, act, btn.Hovered())
					btn.Children(func() {
						myui.Text(c, item.label).FontSize(11).TextColor(ColorTextPrimary).SingleLine()
					})
					if btn.Clicked() {
						a.Recipe.ApplyPreset(item.p)
					}
				}
			})
		}
	})

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

	// 3. 6-Channel Precision Zero-Centered GPU Sliders
	myui.Column(c).FillWidth().Gap(12).Children(func() {
		myui.Text(c, tr.AdjustHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

		fmtEV := func(v float64) string {
			if math.Abs(v) < 0.03 {
				return "0.0"
			}
			if v > 0 {
				return fmt.Sprintf("+%.2f", v)
			}
			return fmt.Sprintf("%.2f", v)
		}
		fmtInt := func(v float64) string {
			iv := int(math.Round(v))
			if iv > 0 {
				return fmt.Sprintf("+%d", iv)
			}
			return fmt.Sprintf("%d", iv)
		}

		darkroomSlider(c, "sl-exposure", tr.Exposure, tr.SliderResetTip, &a.Recipe.Exposure, -2.0, 2.0, fmtEV)
		darkroomSlider(c, "sl-contrast", tr.Contrast, tr.SliderResetTip, &a.Recipe.Contrast, -50, 50, fmtInt)
		darkroomSlider(c, "sl-highlights", tr.Highlights, tr.SliderResetTip, &a.Recipe.Highlights, -50, 50, fmtInt)
		darkroomSlider(c, "sl-shadows", tr.Shadows, tr.SliderResetTip, &a.Recipe.Shadows, -50, 50, fmtInt)
		darkroomSlider(c, "sl-warmth", tr.Warmth, tr.SliderResetTip, &a.Recipe.Warmth, -50, 50, fmtInt)
		darkroomSlider(c, "sl-saturation", tr.Saturation, tr.SliderResetTip, &a.Recipe.Saturation, -50, 50, fmtInt)
	})
}

func darkroomSlider(c *myui.Context, key, label, resetTip string, value *float64, lo, hi float64, format func(float64) string) {
	col := myui.Column(c.Key(key)).FillWidth().Gap(4)
	nonZero := math.Abs(*value) > (hi-lo)*0.005

	col.Children(func() {
		hdr := myui.Row(c.Key(key + "-hdr")).FillWidth().AlignItems(myui.Center).Gap(6)
		hdr.Children(func() {
			myui.Text(c, label).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
			myui.Spacer(c)
			valColor := ColorTextMuted
			if nonZero {
				valColor = ColorAccentCyan
			}
			myui.Text(c, format(*value)).FontSize(11.5).Font("monospace").FontFeatures("tnum").TextColor(valColor).SingleLine()

			if nonZero {
				rst := myui.Box(c.Key(key + "-rst")).
					Size(18, 18).Radius(9).Center().
					Cursor(myui.CursorPointer).
					Tooltip(resetTip)
				if rst.Hovered() {
					rst.Background(ColorPillHover)
				}
				rst.Children(func() {
					myui.Icon(c, IconReset).Size(10.5, 10.5).TextColor(ColorAccentCyan)
				})
				if rst.Clicked() {
					*value = 0
				}
			}
		})
		if hdr.DoubleClicked() {
			*value = 0
		}

		sl := myui.SliderBase(c.Key(key+"-base"), value, lo, hi).
			FillWidth().Height(22).Padding(0, 7).
			Cursor(myui.CursorPointer).
			Label(label)
		if sl.DoubleClicked() {
			*value = 0
		}
		// Mouse wheel over slider nudges finely by 2% of range!
		sl.HandleInput(func(ev myui.InputEvent) bool {
			if ev.Kind == myui.InputScroll {
				step := (hi - lo) * 0.02
				if ev.DY > 0 || ev.DX < 0 {
					*value = clampF64(*value-step, lo, hi)
				} else if ev.DY < 0 || ev.DX > 0 {
					*value = clampF64(*value+step, lo, hi)
				}
				return true
			}
			return false
		})

		hovered := sl.Hovered() || sl.Pressed()
		sl.Draw(func(p *myui.Painter, r myui.Rect) {
			midY := r.Y + r.H/2
			trackH := float32(3.5)
			pad := float32(7)
			trackW := max(r.W-2*pad, 1)
			trackX := r.X + pad

			p.Fill(myui.Rect{X: trackX, Y: midY - trackH/2, W: trackW, H: trackH}, myui.RGBA(255, 255, 255, 0.14), trackH/2)

			zeroT := float32((0 - lo) / (hi - lo))
			zeroX := trackX + zeroT*trackW
			p.Fill(myui.Rect{X: zeroX - 0.75, Y: midY - 4.5, W: 1.5, H: 9}, myui.RGBA(255, 255, 255, 0.30), 0.75)

			valT := float32((*value - lo) / (hi - lo))
			thumbX := trackX + valT*trackW
			fillLeft := min(zeroX, thumbX)
			fillRight := max(zeroX, thumbX)
			if fillRight-fillLeft > 0.5 {
				p.Fill(myui.Rect{X: fillLeft, Y: midY - trackH/2, W: fillRight - fillLeft, H: trackH}, ColorAccentCyan, trackH/2)
			}

			knobR := float32(6.5)
			if hovered {
				knobR = 7.5
				p.Fill(myui.Rect{X: thumbX - knobR - 3, Y: midY - knobR - 3, W: (knobR + 3) * 2, H: (knobR + 3) * 2}, ColorAccentSoft, knobR+3)
			}
			p.Fill(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, ColorTextPrimary, knobR)
			p.Stroke(myui.Rect{X: thumbX - knobR, Y: midY - knobR, W: knobR * 2, H: knobR * 2}, myui.RGBA(0, 0, 0, 0.38), knobR, 1)
		})
	})
}

// buildQuickEditStageOverlay mounts the clean non-overlapping stage layers for the active workspace:
// - Inspect mode: read-only annotations (including live mosaic!)
// - EditTabCrop: 8-handle interactive crop frame + read-only annotations + optional SplitCompare curtain
// - EditTabAdjust: read-only annotations + optional SplitCompare curtain
// - EditTabAnnotate: interactive vector/mosaic annotation canvas + optional SplitCompare curtain on top
func (a *AppUI) buildQuickEditStageOverlay(c *myui.Context, stageW, stageH float32, dst myui.Rect, asset *decoder.Asset) {
	if asset == nil || dst.W <= 2 || dst.H <= 2 {
		return
	}
	if a.State.Mode != app.ModeQuickEdit {
		if a.buildAnnotateStage != nil && len(a.Annotations.Items) > 0 {
			a.buildAnnotateStage(c, dst, asset)
		}
		return
	}

	// 1. Crop & Geometry interactive 8-handle overlay (strictly in EditTabCrop)
	if a.State.EditTab == app.EditTabCrop && !a.CompareHoldActive {
		a.buildCropInteractiveOverlay(c, dst, asset)
	}

	// 2. Vector & Live Mosaic Annotation layer (interactive in EditTabAnnotate, read-only otherwise)
	if a.buildAnnotateStage != nil {
		a.buildAnnotateStage(c, dst, asset)
	}

	// 3. Split Compare draggable curtain ALWAYS mounted on top so the <> handle is never blocked!
	if a.Recipe.SplitCompare && !a.CompareHoldActive {
		a.buildSplitCompareOverlay(c, dst)
	}
}

func (a *AppUI) buildCropInteractiveOverlay(c *myui.Context, dst myui.Rect, asset *decoder.Asset) {
	cr := a.Recipe.Crop
	cx0 := dst.X + float32(cr.Left)*dst.W
	cy0 := dst.Y + float32(cr.Top)*dst.H
	cx1 := dst.X + float32(cr.Right)*dst.W
	cy1 := dst.Y + float32(cr.Bottom)*dst.H

	classifyHandle := func(lx, ly float32) string {
		const hitR = float32(20)
		const edgePad = float32(12)
		switch {
		case dist2D(lx, ly, cx0, cy0) <= hitR:
			return "tl"
		case dist2D(lx, ly, cx1, cy0) <= hitR:
			return "tr"
		case dist2D(lx, ly, cx0, cy1) <= hitR:
			return "bl"
		case dist2D(lx, ly, cx1, cy1) <= hitR:
			return "br"
		case math.Abs(float64(lx-cx0)) <= float64(edgePad) && ly >= cy0 && ly <= cy1:
			return "l"
		case math.Abs(float64(lx-cx1)) <= float64(edgePad) && ly >= cy0 && ly <= cy1:
			return "r"
		case math.Abs(float64(ly-cy0)) <= float64(edgePad) && lx >= cx0 && lx <= cx1:
			return "t"
		case math.Abs(float64(ly-cy1)) <= float64(edgePad) && lx >= cx0 && lx <= cx1:
			return "b"
		case !cr.IsFull() && lx >= cx0 && lx <= cx1 && ly >= cy0 && ly <= cy1:
			return "move"
		default:
			return ""
		}
	}

	cropLayer := myui.Box(c.Key("crop-overlay")).Absolute().Fill()
	activePart := a.cropDrag.handle
	if activePart == "" {
		activePart = a.cropDrag.hoverPart
	}
	switch activePart {
	case "tl", "br":
		cropLayer.Cursor(myui.CursorResizeNWSE)
	case "tr", "bl":
		cropLayer.Cursor(myui.CursorResizeNESW)
	case "l", "r":
		cropLayer.Cursor(myui.CursorResizeEW)
	case "t", "b":
		cropLayer.Cursor(myui.CursorResizeNS)
	case "move":
		cropLayer.Cursor(myui.CursorMove)
	}

	cropLayer.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropDrag.handle != "" && a.cropDrag.handle != "split" {
			return true
		}
		return classifyHandle(x-r.X, y-r.Y) != ""
	})

	ew, eh := a.State.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
	targetRatio := a.Recipe.Aspect.RatioFor(float64(ew), float64(eh))

	cropLayer.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerMove:
			if a.cropDrag.handle == "" || a.cropDrag.handle == "split" {
				a.cropDrag.hoverPart = classifyHandle(ev.X, ev.Y)
				return false
			}
			dx := float64(ev.X-a.cropDrag.startX) / float64(dst.W)
			dy := float64(ev.Y-a.cropDrag.startY) / float64(dst.H)
			next := a.cropDrag.startCrop
			switch a.cropDrag.handle {
			case "tl":
				next.Left += dx
				next.Top += dy
			case "tr":
				next.Right += dx
				next.Top += dy
			case "bl":
				next.Left += dx
				next.Bottom += dy
			case "br":
				next.Right += dx
				next.Bottom += dy
			case "l":
				next.Left += dx
			case "r":
				next.Right += dx
			case "t":
				next.Top += dy
			case "b":
				next.Bottom += dy
			case "move":
				w, h := next.Width(), next.Height()
				nl := clampF64(next.Left+dx, 0, 1-w)
				nt := clampF64(next.Top+dy, 0, 1-h)
				a.Recipe.Crop = editor.CropRect{Left: nl, Top: nt, Right: nl + w, Bottom: nt + h}
				return true
			}
			a.Recipe.Crop = editor.ConstrainCropResize(next, a.cropDrag.handle, float64(dst.W), float64(dst.H), targetRatio)
			return true

		case myui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			part := classifyHandle(ev.X, ev.Y)
			if part == "" {
				return false
			}
			a.cropDrag.handle = part
			a.cropDrag.startX = ev.X
			a.cropDrag.startY = ev.Y
			a.cropDrag.startCrop = a.Recipe.Crop
			return true

		case myui.InputPointerUp:
			if a.cropDrag.handle != "" && a.cropDrag.handle != "split" {
				a.cropDrag.handle = ""
				return true
			}
		}
		return false
	})

	cropLayer.Draw(func(p *myui.Painter, r myui.Rect) {
		x0, y0 := r.X+cx0, r.Y+cy0
		x1, y1 := r.X+cx1, r.Y+cy1
		dx0, dy0 := r.X+dst.X, r.Y+dst.Y
		dx1, dy1 := dx0+dst.W, dy0+dst.H

		// Dimmed outer crop mask
		if y0 > dy0 {
			p.Fill(myui.Rect{X: dx0, Y: dy0, W: dst.W, H: y0 - dy0}, ColorCropMask, 0)
		}
		if dy1 > y1 {
			p.Fill(myui.Rect{X: dx0, Y: y1, W: dst.W, H: dy1 - y1}, ColorCropMask, 0)
		}
		if x0 > dx0 {
			p.Fill(myui.Rect{X: dx0, Y: y0, W: x0 - dx0, H: y1 - y0}, ColorCropMask, 0)
		}
		if dx1 > x1 {
			p.Fill(myui.Rect{X: x1, Y: y0, W: dx1 - x1, H: y1 - y0}, ColorCropMask, 0)
		}

		// Crisp perimeter + persistent subtle rule-of-thirds grid (brightens while dragging!)
		p.Stroke(myui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, myui.RGBA(255, 255, 255, 0.50), 0, 1)
		cw, ch := x1-x0, y1-y0
		gridAlpha := float32(0.14)
		if (a.cropDrag.handle != "" && a.cropDrag.handle != "split") || a.dial.dragging {
			gridAlpha = 0.30
		}
		gridCol := myui.RGBA(255, 255, 255, gridAlpha)
		p.Line(x0+cw/3, y0, x0+cw/3, y1, 1, gridCol)
		p.Line(x0+2*cw/3, y0, x0+2*cw/3, y1, 1, gridCol)
		p.Line(x0, y0+ch/3, x1, y0+ch/3, 1, gridCol)
		p.Line(x0, y0+2*ch/3, x1, y0+2*ch/3, 1, gridCol)

		// 4 Corner L-brackets + 4 Edge Midpoint Pill Handles (all 8 handles visually unmistakable!)
		arm := min(float32(20), min(cw/3, ch/3))
		bw := float32(3.0)
		tl := (&myui.Path{}).MoveTo(x0, y0+arm).LineTo(x0, y0).LineTo(x0+arm, y0).Cap(myui.SquareCap).Join(myui.MiterJoin)
		trp := (&myui.Path{}).MoveTo(x1-arm, y0).LineTo(x1, y0).LineTo(x1, y0+arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
		bl := (&myui.Path{}).MoveTo(x0, y1-arm).LineTo(x0, y1).LineTo(x0+arm, y1).Cap(myui.SquareCap).Join(myui.MiterJoin)
		br := (&myui.Path{}).MoveTo(x1-arm, y1).LineTo(x1, y1).LineTo(x1, y1-arm).Cap(myui.SquareCap).Join(myui.MiterJoin)
		p.StrokePath(tl, bw, ColorCropBorder)
		p.StrokePath(trp, bw, ColorCropBorder)
		p.StrokePath(bl, bw, ColorCropBorder)
		p.StrokePath(br, bw, ColorCropBorder)

		if cw > 72 {
			mx := (x0 + x1) * 0.5
			p.Fill(myui.Rect{X: mx - 12, Y: y0 - 2, W: 24, H: 4}, ColorCropBorder, 2)
			p.Fill(myui.Rect{X: mx - 12, Y: y1 - 2, W: 24, H: 4}, ColorCropBorder, 2)
		}
		if ch > 72 {
			my := (y0 + y1) * 0.5
			p.Fill(myui.Rect{X: x0 - 2, Y: my - 12, W: 4, H: 24}, ColorCropBorder, 2)
			p.Fill(myui.Rect{X: x1 - 2, Y: my - 12, W: 4, H: 24}, ColorCropBorder, 2)
		}

		// Live resolution pill badge inside top-left of crop box when actively cropped
		if !cr.IsFull() && cw > 110 && ch > 44 {
			outW := max(int(math.Round(float64(ew)*cr.Width())), 1)
			outH := max(int(math.Round(float64(eh)*cr.Height())), 1)
			txt := fmt.Sprintf("%d × %d", outW, outH)
			sp := myui.Span{Text: txt, Size: 10.5, Weight: 600, Color: ColorAccentBright, Font: "monospace"}
			tw, th := p.MeasureText(0, sp)
			br := myui.Rect{X: x0 + 8, Y: y0 + 8, W: tw + 14, H: th + 8}
			p.Fill(br, myui.RGBA(14, 17, 24, 0.82), br.H/2)
			p.Stroke(br, myui.RGBA(56, 189, 248, 0.45), br.H/2, 1)
			p.RichText(br.X+7, br.Y+4, 0, sp)
		}
	})
}

func (a *AppUI) buildSplitCompareOverlay(c *myui.Context, dst myui.Rect) {
	splitX := dst.X + dst.W*float32(a.Recipe.SplitPos)
	overlay := myui.Box(c.Key("split-overlay")).Absolute().Fill().Cursor(myui.CursorResizeEW)
	overlay.HitTest(func(x, y float32, r myui.Rect) bool {
		if a.cropDrag.handle == "split" {
			return true
		}
		return math.Abs(float64(x-(r.X+splitX))) <= 22 && y >= r.Y+dst.Y && y <= r.Y+dst.Y+dst.H
	})
	overlay.HandleInput(func(ev myui.InputEvent) bool {
		switch ev.Kind {
		case myui.InputPointerDown:
			if ev.Button == 0 {
				a.cropDrag.handle = "split"
				return true
			}
		case myui.InputPointerMove:
			if a.cropDrag.handle == "split" {
				ratio := float64((ev.X - dst.X) / dst.W)
				a.Recipe.SplitPos = clampF64(ratio, 0.05, 0.95)
				return true
			}
		case myui.InputPointerUp:
			if a.cropDrag.handle == "split" {
				a.cropDrag.handle = ""
				return true
			}
		}
		return false
	})
	overlay.Draw(func(p *myui.Painter, r myui.Rect) {
		x := r.X + splitX
		p.Line(x, r.Y+dst.Y, x, r.Y+dst.Y+dst.H, 1.5, myui.RGBA(255, 255, 255, 0.88))
		hy := r.Y + dst.Y + dst.H/2
		p.Shadow(myui.Rect{X: x - 16, Y: hy - 16, W: 32, H: 32}, 16, 0, 6, 18, 0, ColorPillShadow)
		p.Fill(myui.Rect{X: x - 16, Y: hy - 16, W: 32, H: 32}, myui.RGBA(20, 23, 30, 0.90), 16)
		p.Stroke(myui.Rect{X: x - 16, Y: hy - 16, W: 32, H: 32}, ColorAccentCyan, 16, 1.4)
		leftChev := (&myui.Path{}).MoveTo(x-3, hy-4).LineTo(x-7.5, hy).LineTo(x-3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
		rightChev := (&myui.Path{}).MoveTo(x+3, hy-4).LineTo(x+7.5, hy).LineTo(x+3, hy+4).Cap(myui.RoundCap).Join(myui.RoundJoin)
		p.StrokePath(leftChev, 1.6, ColorTextPrimary)
		p.StrokePath(rightChev, 1.6, ColorTextPrimary)

		drawBadge := func(bx, by float32, text string, accent bool) {
			fg := ColorTextPrimary
			if accent {
				fg = ColorAccentBright
			}
			sp := myui.Span{Text: text, Size: 10.5, Weight: 600, Color: fg}
			tw, th := p.MeasureText(0, sp)
			rect := myui.Rect{X: bx, Y: by, W: tw + 14, H: th + 8}
			p.Fill(rect, myui.RGBA(16, 18, 24, 0.82), rect.H/2)
			p.Stroke(rect, ColorPillBorder, rect.H/2, 1)
			p.RichText(bx+7, by+4, 0, sp)
		}
		tr := a.tr()
		if splitX-dst.X > 76 {
			drawBadge(r.X+dst.X+10, r.Y+dst.Y+10, tr.OriginalBadge, false)
		}
		if (dst.X+dst.W)-splitX > 76 {
			sp := myui.Span{Text: tr.EditedBadgeShort, Size: 10.5, Weight: 600, Color: ColorAccentBright}
			tw, _ := p.MeasureText(0, sp)
			drawBadge(r.X+dst.X+dst.W-tw-24, r.Y+dst.Y+10, tr.EditedBadgeShort, true)
		}
	})
}

func dist2D(x0, y0, x1, y1 float32) float32 {
	return float32(math.Hypot(float64(x0-x1), float64(y0-y1)))
}
