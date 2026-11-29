package ui

import (
	"fmt"
	"path/filepath"
	"runtime"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"

	myui "github.com/egoist/mygo/ui"
)

func cmdKeySymbol() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// buildDrawer renders the right dual-state collapsible glass drawer:
// - Inspect mode: 5-swatch click-to-copy dominant Oklab palette + monospace EXIF & file specs + shortcut rows (Fig. 1)
// - QuickEdit mode: delegates to buildQuickEditDrawerHook (Fig. 2)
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

	myui.Scroll(c.Key("inspector-scroll")).Grow(1).FillWidth().Children(func() {
		myui.Column(c).FillWidth().Padding(4, 16, 18, 16).Gap(14).Children(func() {
			// 1. 5-Swatch Dominant Color Palette (matches Blueprint Fig. 1)
			a.buildPaletteSwatches(c, rec.Swatches)

			if asset == nil {
				myui.Text(c, tr.EmptyInspector).FontSize(12).TextColor(ColorTextMuted)
				return
			}

			// Hairline separator
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

			// 2. Monospace Metadata & EXIF rows (aligned with Fig. 1 card aesthetics)
			myui.Column(c).FillWidth().Gap(8).Children(func() {
				// Row 1: Resolution + Aspect badge
				resStr := fmt.Sprintf("%d × %d", asset.Width, asset.Height)
				aspect := cache.FormatAspectRatio(asset.Width, asset.Height)
				infoRow(c, "meta-res", resStr, aspect, tr.CopyResTip, func() {
					c.WriteClipboard(resStr)
					c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, resStr))
				})

				// Row 2: Format & File Size
				fmtSize := fmt.Sprintf("%s · %s", asset.FormatLabel, FormatFileSize(asset.FileSize))
				badge := "I"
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

				// Row 3: Camera Exposure (ISO · Aperture · Shutter) or Color Space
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

				// Optional Camera Body / Lens / Date details when EXIF exists
				if rec.Meta.Camera != "" {
					infoSubtleRow(c, tr.CameraLabel, rec.Meta.Camera)
				}
				if rec.Meta.Lens != "" {
					infoSubtleRow(c, tr.LensLabel, rec.Meta.Lens)
				}
				if rec.Meta.DateTaken != "" {
					infoSubtleRow(c, tr.CapturedLabel, rec.Meta.DateTaken)
				}

				// File name row (clickable to copy full absolute path)
				name := filepath.Base(curPath)
				nameRow := myui.Row(c.Key("meta-filename")).
					FillWidth().Padding(8, 10).Radius(10).Gap(8).
					AlignItems(myui.Center).
					Background(ColorCardBg).
					Border(1, ColorCardBorder).
					Cursor(myui.CursorPointer).
					Tooltip(tr.CopyPathTip + curPath)
				if nameRow.Hovered() {
					nameRow.Background(ColorPillHover)
				}
				nameRow.Children(func() {
					myui.Text(c, name).Grow(1).FontSize(11.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
					myui.Icon(c, IconCopy).Size(13, 13).TextColor(ColorTextMuted)
				})
				if nameRow.Clicked() {
					c.WriteClipboard(curPath)
					c.Toast(tr.ToastCopiedPath)
				}

				// SVG unsupported feature notice if applicable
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

			// Hairline separator
			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

			// 3. Keyboard Shortcuts quick action section (matching Fig. 1 bottom drawer)
			myui.Column(c).FillWidth().Gap(6).Children(func() {
				myui.Text(c, tr.ShortcutsHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextMuted)

				shortcutActionRow(c, "sc-pure", tr.PureCanvasLabel, "Tab", func() { st.TogglePureCanvas() })
				shortcutActionRow(c, "sc-edit", tr.QuickEditLabel, "E", func() { st.ToggleQuickEdit() })
				shortcutActionRow(c, "sc-pixel", tr.PixelZoomLabel, "Z", func() {
					st.Viewport.Pixelated = !st.Viewport.Pixelated
					if st.Viewport.Pixelated {
						c.Toast(tr.ToastPixelOn)
					} else {
						c.Toast(tr.ToastPixelOff)
					}
				})
				shortcutActionRow(c, "sc-bg", tr.BackdropLabel, "B", func() {
					st.CycleBgStyle()
					c.Toast(fmt.Sprintf(tr.ToastBackdropFmt, a.bgLabel(st.BgStyle)))
				})
				shortcutActionRow(c, "sc-cmd", tr.CommandsLabel, cmdKeySymbol()+"K", func() {
					st.PaletteOpen = true
				})
				shortcutActionRow(c, "sc-copy", tr.CopyImageLabel, cmdKeySymbol()+"C", func() {
					if a.onCopyShortcut != nil {
						a.onCopyShortcut(c)
					}
				})
				shortcutActionRow(c, "sc-lang", tr.LanguageLabel, st.Lang.DisplayName(), func() {
					st.ToggleLang()
					c.Toast(a.tr().ToastLangSwitched)
				})
			})
		})
	})
}

func (a *AppUI) buildPaletteSwatches(c *myui.Context, swatches []cache.Swatch) {
	if len(swatches) == 0 {
		// Placeholder skeleton while Oklab K-Means++ finishes (<2ms)
		myui.Row(c.Key("swatch-row-empty")).FillWidth().Gap(6).Children(func() {
			for i := 0; i < 5; i++ {
				myui.Box(c.Key(i)).Grow(1).Height(38).Radius(7).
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
				Grow(1).Gap(5).AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(tr.CopySwatchTip + sw.Hex).
				Label(sw.Hex)
			hovered := col.Hovered()

			col.Children(func() {
				swatchBox := myui.Box(c).FillWidth().Height(38).Radius(8).
					Background(myui.RGB(sw.R, sw.G, sw.B)).
					Border(1, ColorPillBorder)
				if hovered {
					swatchBox.Border(1.5, ColorAccentCyan)
				}
				myui.Text(c, sw.Hex).FontSize(9.2).Font("monospace").FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine()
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
		FillWidth().Height(36).Padding(0, 10).Gap(8).
		AlignItems(myui.Center).Radius(8).
		Background(myui.RGBA(255, 255, 255, 0.04)).
		Border(1, ColorHairline).
		Cursor(myui.CursorPointer).
		Tooltip(tip)
	if row.Hovered() {
		row.Background(ColorPillHover)
	}
	row.Children(func() {
		myui.Text(c, left).Grow(1).FontSize(12.5).Font("monospace").FontFeatures("tnum").TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
		if badge != "" {
			myui.Box(c).Padding(2, 7).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
				myui.Text(c, badge).FontSize(10.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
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

func shortcutActionRow(c *myui.Context, key, label, capText string, onClick func()) {
	row := myui.Row(c.Key(key)).
		FillWidth().Height(30).Padding(0, 8).Radius(7).
		AlignItems(myui.Center).
		Cursor(myui.CursorPointer)
	if row.Hovered() {
		row.Background(ColorPillHover)
	}
	row.Children(func() {
		myui.Text(c, label).Grow(1).FontSize(12).TextColor(ColorTextSecondary).SingleLine()
		myui.Box(c).Padding(2, 7).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
			myui.Text(c, capText).FontSize(10.5).Font("monospace").TextColor(ColorTextPrimary).SingleLine()
		})
	})
	if row.Clicked() && onClick != nil {
		onClick()
	}
}
