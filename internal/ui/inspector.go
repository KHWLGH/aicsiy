package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"

	myui "github.com/egoist/mygo/ui"
)

func cmdKeySymbol() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// buildDrawer renders the right dual-state collapsible Liquid Glass drawer:
// - Inspect mode: Live RGB/Luma Histogram + 5-Swatch Oklab Palette + Optical Glass EXIF/Metadata cards
// - QuickEdit mode: Focused 3-Workspace Quick Edit Studio
func (a *AppUI) buildDrawer(c *myui.Context, drawerW float32) {
	st := a.State
	if st.Mode == app.ModeQuickEdit && a.buildQuickEditDrawer != nil {
		a.buildQuickEditDrawer(c, drawerW)
		return
	}
	a.buildInspectDrawer(c)
}

func (a *AppUI) buildInspectDrawer(c *myui.Context) {
	st := a.State
	tr := a.tr()
	_, asset, _ := st.CurrentAsset()
	curPath := st.Playlist.Current()

	var rec cache.MetaRecord
	if curPath != "" {
		if asset != nil && asset.Thumb != nil {
			rec = a.metaStore.Get(curPath, asset.Thumb)
		} else {
			rec = a.metaStore.Get(curPath, nil)
		}
	}

	hist := rec.Hist
	if asset != nil && asset.Thumb != nil && a.Recipe.HasColorEdits() {
		recCopy := a.Recipe
		hist = cache.ComputeTransformedHistogram(asset.Thumb, func(r, g, b float64) (float64, float64, float64) {
			return editor.EvalGradeSRGB(r, g, b, recCopy)
		})
	}

	myui.Scroll(c.Key("inspector-scroll")).Grow(1).FillWidth().Children(func() {
		myui.Column(c).FillWidth().Padding(2, 16, 18, 16).Gap(14).Children(func() {
			if asset == nil {
				myui.Text(c, tr.EmptyInspector).FontSize(12).TextColor(ColorTextMuted)
				return
			}

			// 1. Live RGB + Luminance Waveform Histogram
			buildHistogramCard(c, "insp-hist", tr.HistogramHeading, hist)

			// 2. 5-Swatch Perceptual Oklab Dominant Palette
			myui.Column(c).FillWidth().Gap(7).Children(func() {
				myui.Text(c, tr.PaletteHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
				a.buildPaletteSwatches(c, rec.Swatches)
			})

			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

			// 3. Optical Glass Metadata & EXIF Cards
			myui.Column(c).FillWidth().Gap(8).Children(func() {
				myui.Text(c, tr.MetadataHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

				// Resolution (shows live cropped resolution when cropped!)
				ew, eh := st.Viewport.EffectiveSize(float32(asset.Width), float32(asset.Height))
				outW := int(math.Round(float64(ew) * a.Recipe.Crop.Width()))
				outH := int(math.Round(float64(eh) * a.Recipe.Crop.Height()))
				resStr := fmt.Sprintf("%d × %d", outW, outH)
				aspect := cache.FormatAspectRatio(outW, outH)
				infoRow(c, "meta-res", resStr, aspect, tr.CopyResTip, func() {
					c.WriteClipboard(resStr)
					c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, resStr))
				})

				// Format & File Size
				fmtSize := fmt.Sprintf("%s · %s", asset.FormatLabel, FormatFileSize(asset.FileSize))
				badge := "IMG"
				if asset.PreviewOnly {
					badge = "RAW"
				} else if asset.AnimDecoder != nil {
					badge = "ANIM"
				}
				infoRow(c, "meta-fmt", fmtSize, badge, tr.CopyFilenameTip, func() {
					name := filepath.Base(curPath)
					c.WriteClipboard(name)
					c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, name))
				})

				// Exposure or ColorSpace
				expLine := rec.Meta.ExposureLine()
				if expLine == "" {
					if rec.Meta.ColorSpace != "" {
						expLine = rec.Meta.ColorSpace
					} else {
						expLine = "sRGB · 8-bit"
					}
				}
				rightMeta := rec.Meta.FocalLength
				if rightMeta == "" {
					rightMeta = fmt.Sprintf("%d/%d", st.Playlist.Index()+1, st.Playlist.Len())
				}
				infoRow(c, "meta-exif", expLine, rightMeta, tr.ExposureParamsTip, func() {
					c.WriteClipboard(expLine)
					c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, expLine))
				})

				if rec.Meta.Camera != "" {
					infoSubtleRow(c, tr.CameraLabel, rec.Meta.Camera)
				}
				if rec.Meta.Lens != "" {
					infoSubtleRow(c, tr.LensLabel, rec.Meta.Lens)
				}
				if rec.Meta.DateTaken != "" {
					infoSubtleRow(c, tr.CapturedLabel, rec.Meta.DateTaken)
				}

				// File name + Explorer reveal action row
				name := filepath.Base(curPath)
				myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
					nameRow := myui.Row(c.Key("meta-filename")).
						Grow(1).Height(36).Padding(0, 10).Gap(6).
						AlignItems(myui.Center).
						Cursor(myui.CursorPointer).
						Tooltip(tr.CopyPathTip + curPath)
					StyleGlassCard(nameRow, 10, false, nameRow.Hovered())
					nameRow.Children(func() {
						myui.Text(c, name).Grow(1).FontSize(11.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
						myui.Icon(c, IconCopy).Size(12.5, 12.5).TextColor(ColorTextMuted)
					})
					if nameRow.Clicked() {
						c.WriteClipboard(curPath)
						c.Toast(tr.ToastCopiedPath)
					}

					revealBtn := myui.Box(c.Key("meta-reveal")).
						Size(36, 36).Center().
						Cursor(myui.CursorPointer).
						Tooltip(tr.MenuShowInFolder).
						Label(tr.MenuShowInFolder)
					StyleGlassCard(revealBtn, 10, false, revealBtn.Hovered())
					revealBtn.Children(func() {
						myui.Icon(c, IconFolder).Size(14, 14).TextColor(ColorAccentCyan)
					})
					if revealBtn.Clicked() && st.Host != nil && curPath != "" {
						st.Host.ShowInFolder(curPath)
					}
				})

				if len(asset.SVGUnsupported) > 0 {
					myui.Box(c).FillWidth().Padding(8, 10).Radius(10).
						Background(myui.RGBA(251, 191, 36, 0.10)).
						Border(1, myui.RGBA(251, 191, 36, 0.25)).
						Children(func() {
							myui.Text(c, fmt.Sprintf(tr.SVGNoteFmt, len(asset.SVGUnsupported))).
								FontSize(11).TextColor(myui.Hex("#FCD34D"))
						})
				}
			})
		})
	})
}

func (a *AppUI) buildPaletteSwatches(c *myui.Context, swatches []cache.Swatch) {
	if len(swatches) == 0 {
		myui.Row(c.Key("swatch-row-empty")).FillWidth().Gap(6).Children(func() {
			for i := 0; i < 5; i++ {
				myui.Box(c.Key(i)).Grow(1).Height(36).Radius(8).
					Background(myui.RGBA(255, 255, 255, 0.05)).
					Border(1, ColorHairline)
			}
		})
		return
	}

	myui.Row(c.Key("swatch-row")).FillWidth().Gap(6).Children(func() {
		tr := a.tr()
		for i, sw := range swatches {
			sw := sw
			col := myui.Column(c.Key(fmt.Sprintf("sw-%d", i))).
				Grow(1).Gap(4).AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(tr.CopySwatchTip + sw.Hex).
				Label(sw.Hex)
			hovered := col.Hovered()

			col.Children(func() {
				swatchBox := myui.Box(c).FillWidth().Height(36).Radius(8).
					Background(myui.RGB(sw.R, sw.G, sw.B)).
					Shadow(0, 4, 10, 0, myui.RGBA(0, 0, 0, 0.28))
				if hovered {
					swatchBox.Border(1.6, ColorAccentCyan)
				} else {
					swatchBox.Border(1, myui.RGBA(255, 255, 255, 0.18))
				}
				myui.Text(c, sw.Hex).FontSize(9.2).Font("monospace").FontFeatures("tnum").TextColor(ColorTextSecondary).SingleLine()
			})

			if col.Clicked() {
				c.WriteClipboard(sw.Hex)
				c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, sw.Hex))
			}
		}
	})
}

func infoRow(c *myui.Context, key, left, badge, tip string, onClick func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(36).Padding(0, 12).Gap(8).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer).
		Tooltip(tip)
	StyleGlassCard(row, 10, false, row.Hovered())
	row.Children(func() {
		myui.Text(c, left).Grow(1).FontSize(12).Font("monospace").FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
		if badge != "" {
			myui.Box(c).Padding(2, 7).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
				myui.Text(c, badge).FontSize(10).Font("monospace").TextColor(ColorAccentBright).SingleLine()
			})
		}
	})
	if row.Clicked() && onClick != nil {
		onClick()
	}
}

func infoSubtleRow(c *myui.Context, label, value string) {
	myui.Row(c).FillWidth().Padding(2, 4).Gap(8).AlignItems(myui.Center).Children(func() {
		myui.Text(c, label).FontSize(11.5).TextColor(ColorTextMuted).SingleLine()
		myui.Spacer(c)
		myui.Text(c, value).FontSize(11.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
	})
}
