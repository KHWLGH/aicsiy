package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	"aicsiy/internal/cache"

	myui "github.com/egoist/mygo/ui"
)

func cmdKeySymbol() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// buildDrawer renders the right dual-state collapsible sidebar:
// - Inspect mode: Histogram + 5-Swatch Oklab Palette + high-contrast 2x2 Bento Specs, Camera EXIF & File Location
// - QuickEdit mode: Focused Aspect + Adjustments Studio (Blueprint Fig. 2)
// - Annotate mode: Dedicated Zoomable Annotation Workspace sidebar
func (a *AppUI) buildDrawer(c *myui.Context, drawerW float32) {
	st := a.State
	if st.Mode == app.ModeAnnotate {
		a.buildAnnotateDrawerView(c, drawerW)
		return
	}
	if st.Mode == app.ModeQuickEdit && a.buildQuickEditDrawer != nil {
		a.buildQuickEditDrawer(c, drawerW)
		return
	}
	a.buildInspectDrawer(c, drawerW)
}

func (a *AppUI) buildInspectDrawer(c *myui.Context, drawerW float32) {
	sidePad := drawerSidePadding(drawerW)
	cardPad := float32(10)
	if drawerW < 268 {
		cardPad = 8
	}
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

	myui.Scroll(c.Key("inspector-scroll")).
		Grow(1).Shrink(1).MinHeight(0).FillWidth().
		Children(func() {
		myui.Column(c).FillWidth().Padding(2, sidePad, 18, sidePad).Gap(14).Children(func() {
			if asset == nil {
				myui.Text(c, tr.EmptyInspector).FontSize(12).TextColor(ColorTextMuted)
				return
			}

			if drawerW < 268 {
				a.buildHistogramCardForLayout(c, asset, histogramNarrowInspector)
			} else {
				a.buildHistogramCard(c, asset, false)
			}

			// 2. 5-Swatch Perceptual Oklab Dominant Palette
			myui.Column(c).FillWidth().Gap(7).Children(func() {
				myui.Text(c, tr.PaletteHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)
				a.buildPaletteSwatches(c, rec.Swatches, drawerW)
			})

			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

			// 3. Structured 3×2 Image Specs Bento Grid + Technical Details Card (ZERO "·" concatenation)
			myui.Column(c.Key("insp-specs-sec")).FillWidth().Gap(7).Children(func() {
				myui.Text(c, tr.MetadataHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

				srcW, srcH := asset.SourceDimensions()
				ew, eh := float32(srcW), float32(srcH)
				if a.editRotation90 == 90 || a.editRotation90 == 270 {
					ew, eh = eh, ew
				}
				cropW := max(int(math.Round(float64(ew)*a.Recipe.Crop.Width())), 1)
				cropH := max(int(math.Round(float64(eh)*a.Recipe.Crop.Height())), 1)
				outW, outH := a.Recipe.EffectiveOutputSize(cropW, cropH)
				resStr := fmt.Sprintf("%d × %d", outW, outH)
				aspect := cache.FormatAspectRatio(outW, outH)
				totalPx := int64(outW) * int64(outH)
				mpStr := fmt.Sprintf("%.2f MP", float64(totalPx)/1e6)
				if totalPx < 100000 {
					mpStr = fmt.Sprintf("%.3f MP", float64(totalPx)/1e6)
				}
				orientBadge := tr.OrientLandscape
				if outH > outW {
					orientBadge = tr.OrientPortrait
				} else if outW == outH {
					orientBadge = tr.OrientSquare
				}

				badge := "IMG"
				if asset.PreviewOnly {
					badge = "JPEG preview"
					if st.Lang == i18n.LangZH {
						badge = "JPEG 预览"
					}
				} else if asset.HasPages() {
					badge = fmt.Sprintf("P%d/%d", asset.PageIndex+1, asset.PageCount)
				} else if asset.AnimDecoder != nil {
					if ins := asset.AnimInfo(); ins != nil && ins.FrameCount() > 1 {
						badge = fmt.Sprintf("%dF", ins.FrameCount())
					} else {
						badge = "ANIM"
					}
				} else if asset.SVG != nil {
					badge = "VEC"
				}

				colorSpace := asset.ColorProfile
				if colorSpace == "" {
					colorSpace = rec.Meta.ColorSpace
				}
				if colorSpace == "" {
					colorSpace = "sRGB"
				}
				bitBadge := fmt.Sprintf("%d-bit", asset.BitDepth)
				if asset.IsHDR() {
					if !strings.Contains(strings.ToUpper(colorSpace), "HDR") {
						colorSpace = colorSpace + " · HDR"
					}
					if asset.BitDepth <= 8 {
						bitBadge = "HDR FP16"
					} else {
						bitBadge = fmt.Sprintf("%d-bit HDR", asset.BitDepth)
					}
				}

				bppBadge := ""
				if asset.FileSize > 0 && totalPx > 0 {
					bpp := float64(asset.FileSize*8) / float64(totalPx)
					bppBadge = fmt.Sprintf("%.1f bpp", bpp)
				}
				vramBytesPerPx := int64(4)
				vramFmt := "RGBA8"
				if asset.IsHDR() {
					vramBytesPerPx = 8
					vramFmt = "RGBA16F"
				} else if asset.BitDepth > 8 {
					vramBytesPerPx = 8
					vramFmt = "RGBA16U"
				}
				vramStr := FormatFileSize(totalPx * vramBytesPerPx)

				// Row 1: Resolution + Megapixels
				myui.Row(c).FillWidth().Gap(7).Children(func() {
					bentoSpecCard(c, cardPad, "meta-res", tr.SpecResolution, resStr, aspect, tr.CopyResTip, func() {
						c.WriteClipboard(resStr)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, resStr))
					})
					bentoSpecCard(c, cardPad, "meta-mp", tr.SpecMegapixels, mpStr, orientBadge, tr.CopyPixelsTip, func() {
						pxTxt := fmt.Sprintf("%d px", totalPx)
						c.WriteClipboard(pxTxt)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, pxTxt))
					})
				})

				// Row 2: Format + Color Space
				myui.Row(c).FillWidth().Gap(7).Children(func() {
					fmtTip := tr.CopyFilenameTip
					if len(asset.Warnings) > 0 {
						fmtTip = strings.Join(asset.Warnings, " · ") + "\n" + tr.CopyFilenameTip
					}
					bentoSpecCard(c, cardPad, "meta-fmt", tr.SpecFormat, asset.FormatLabel, badge, fmtTip, func() {
						name := filepath.Base(curPath)
						c.WriteClipboard(name)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, name))
					})
					bentoSpecCard(c, cardPad, "meta-color", tr.SpecColor, colorSpace, bitBadge, tr.ClickCopyValueTip, func() {
						c.WriteClipboard(colorSpace)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, colorSpace))
					})
				})

				// Row 3: File Size (with bpp) + Uncompressed VRAM Footprint
				myui.Row(c).FillWidth().Gap(7).Children(func() {
					sizeStr := FormatFileSize(asset.FileSize)
					bentoSpecCard(c, cardPad, "meta-size", tr.SpecSize, sizeStr, bppBadge, tr.ClickCopyValueTip, func() {
						c.WriteClipboard(sizeStr)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, sizeStr))
					})
					bentoSpecCard(c, cardPad, "meta-vram", tr.SpecMemory, vramStr, vramFmt, tr.ClickCopyValueTip, func() {
						c.WriteClipboard(vramStr)
						c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, vramStr))
					})
				})

				// Technical & File Details Card (present for EVERY image, even without Camera EXIF)
				type infoRowSpec struct {
					label string
					val   string
					mono  bool
				}
				alphaVal := tr.AlphaNo
				if asset.HasAlpha {
					alphaVal = tr.AlphaYes
				}
				exactAspect := fmt.Sprintf("%s (%.3f:1)", aspect, float64(outW)/float64(outH))
				techRows := []infoRowSpec{
					{tr.SpecAspectExact, exactAspect, true},
					{tr.SpecAlpha, alphaVal, false},
				}
				if rec.Meta.DPI != "" {
					techRows = append(techRows, infoRowSpec{tr.SpecDPI, rec.Meta.DPI, true})
				}
				if rec.Meta.Software != "" {
					techRows = append(techRows, infoRowSpec{tr.SpecSoftware, rec.Meta.Software, false})
				}
				if rec.Meta.Artist != "" {
					techRows = append(techRows, infoRowSpec{tr.SpecArtist, rec.Meta.Artist, false})
				}
				if rec.Meta.ModTime != "" {
					techRows = append(techRows, infoRowSpec{tr.SpecModified, rec.Meta.ModTime, true})
				}

				techCard := myui.Column(c.Key("insp-tech-card")).FillWidth().Padding(8, 11).Gap(6)
				StyleMatteCard(techCard, 9)
				techCard.Children(func() {
					for i, pr := range techRows {
						if i > 0 {
							myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
						}
						infoCopyableRow(c, fmt.Sprintf("tech-row-%d", i), pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
					}
				})
			})

			// 4. Camera EXIF Section (structured exposure tiles + detailed camera/lens/shooting card)
			hasExposure := rec.Meta.Aperture != "" || rec.Meta.Shutter != "" || rec.Meta.ISO != "" || rec.Meta.FocalLength != ""
			wbLabel := ""
			switch rec.Meta.WhiteBalance {
			case "auto":
				wbLabel = tr.WBAuto
			case "manual":
				wbLabel = tr.WBManual
			}
			type gearRowSpec struct {
				label string
				val   string
				mono  bool
			}
			gearRows := make([]gearRowSpec, 0, 8)
			if rec.Meta.Camera != "" {
				gearRows = append(gearRows, gearRowSpec{tr.CameraLabel, rec.Meta.Camera, false})
			}
			if rec.Meta.Lens != "" {
				gearRows = append(gearRows, gearRowSpec{tr.LensLabel, rec.Meta.Lens, false})
			}
			if rec.Meta.FocalLength35mm != "" {
				gearRows = append(gearRows, gearRowSpec{tr.SpecFocal35, rec.Meta.FocalLength35mm, true})
			}
			if rec.Meta.ExposureBias != "" {
				gearRows = append(gearRows, gearRowSpec{tr.SpecExpBias, rec.Meta.ExposureBias, true})
			}
			if wbLabel != "" {
				gearRows = append(gearRows, gearRowSpec{tr.SpecWB, wbLabel, false})
			}
			if rec.Meta.MeteringMode != "" {
				gearRows = append(gearRows, gearRowSpec{tr.SpecMetering, rec.Meta.MeteringMode, false})
			}
			if rec.Meta.DateTaken != "" {
				gearRows = append(gearRows, gearRowSpec{tr.CapturedLabel, rec.Meta.DateTaken, true})
			}
			if rec.Meta.GPS != "" {
				gearRows = append(gearRows, gearRowSpec{tr.SpecGPS, rec.Meta.GPS, true})
			}
			if rec.Meta.HasEXIF || hasExposure || len(gearRows) > 0 {
				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				myui.Column(c.Key("insp-exif-sec")).FillWidth().Gap(7).Children(func() {
					myui.Text(c, tr.ExifHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

					if hasExposure {
						type expTile struct {
							key   string
							label string
							val   string
						}
						tiles := make([]expTile, 0, 4)
						if rec.Meta.Aperture != "" {
							tiles = append(tiles, expTile{"ap", tr.SpecAperture, rec.Meta.Aperture})
						}
						if rec.Meta.Shutter != "" {
							tiles = append(tiles, expTile{"sh", tr.SpecShutter, rec.Meta.Shutter})
						}
						if rec.Meta.ISO != "" {
							tiles = append(tiles, expTile{"iso", tr.SpecISO, rec.Meta.ISO})
						}
						if rec.Meta.FocalLength != "" {
							tiles = append(tiles, expTile{"fl", tr.SpecFocal, rec.Meta.FocalLength})
						}
						renderExpRow := func(rowKey string, rowItems []expTile) {
							myui.Row(c.Key(rowKey)).FillWidth().Gap(7).Children(func() {
								for _, t := range rowItems {
									t := t
									tile := myui.Column(c.Key("exif-" + t.key)).
										Grow(1).Basis(0).MinWidth(0).Padding(8, 10).Gap(3).
										Cursor(myui.CursorPointer).
										Tooltip(fmt.Sprintf("%s: %s\n%s", t.label, t.val, tr.ExposureParamsTip))
									if tile.Hovered() {
										StyleSubtleBtn(tile, 9, false, true)
									} else {
										StyleMatteCard(tile, 9)
									}
									tile.Children(func() {
										myui.Text(c, t.label).FontSize(10.5).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
										myui.Text(c, t.val).FontSize(12).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
									})
									if tile.Clicked() {
										c.WriteClipboard(t.val)
										c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, t.val))
									}
								}
							})
						}
						// 2-column Bento layout prevents `ISO 100` / `1/4000s` from ever truncating in narrow 4-up tiles
						if len(tiles) > 2 {
							renderExpRow("exif-exp-r1", tiles[:2])
							renderExpRow("exif-exp-r2", tiles[2:])
						} else {
							renderExpRow("exif-exp-r1", tiles)
						}
					}

					if len(gearRows) > 0 {
						gearCard := myui.Column(c.Key("insp-gear-card")).FillWidth().Padding(8, 11).Gap(6)
						StyleMatteCard(gearCard, 9)
						gearCard.Children(func() {
							for i, pr := range gearRows {
								if i > 0 {
									myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
								}
								infoCopyableRow(c, fmt.Sprintf("exif-row-%d", i), pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
							}
						})
					}
				})
			}

			myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

			// 5. Structured File Location Card (2-tier Filename + Directory + Crisp Frosted Action Buttons)
			myui.Column(c.Key("insp-file-sec")).FillWidth().Gap(7).Children(func() {
				myui.Text(c, tr.FileHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary)

				name := filepath.Base(curPath)
				dir := filepath.Dir(curPath)
				fileCard := myui.Column(c.Key("insp-file-card")).FillWidth().Padding(10, 12).Gap(8)
				StyleMatteCard(fileCard, 10)
				fileCard.Children(func() {
					myui.Column(c).FillWidth().Gap(3).Children(func() {
						myui.Text(c, name).FontSize(12).FontWeight(600).LineHeight(1.35).TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
						myui.Text(c, dir).FontSize(10.5).Font(FontMono).LineHeight(1.35).TextColor(ColorTextMuted).FillWidth().MinWidth(0)
					})

					myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
						copyPathBtn := myui.Row(c.Key("meta-filename")).
							Grow(1).Height(30).Padding(0, 10).Gap(6).
							AlignItems(myui.Center).Justify(myui.Center).
							Cursor(myui.CursorPointer).
							Tooltip(tr.CopyPathTip + curPath).
							Label(tr.MenuCopyPath)
						StyleSubtleBtn(copyPathBtn, 7, false, copyPathBtn.Hovered())
						copyPathBtn.Children(func() {
							myui.Icon(c, IconCopy).Size(12, 12).TextColor(ColorTextPrimary).Shrink(0)
							myui.Text(c, tr.MenuCopyPath).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
						})
						if copyPathBtn.Clicked() {
							c.WriteClipboard(curPath)
							c.Toast(tr.ToastCopiedPath)
						}

						revealBtn := myui.Box(c.Key("meta-reveal")).
							Size(34, 30).Center().
							Cursor(myui.CursorPointer).
							Tooltip(tr.MenuShowInFolder).
							Label(tr.MenuShowInFolder)
						StyleSubtleBtn(revealBtn, 7, false, revealBtn.Hovered())
						revealBtn.Children(func() {
							myui.Icon(c, IconFolder).Size(13.5, 13.5).TextColor(ColorTextPrimary)
						})
						if revealBtn.Clicked() && st.Host != nil && curPath != "" {
							st.Host.ShowInFolder(curPath)
						}
					})
				})

				if len(asset.SVGUnsupported) > 0 {
					myui.Box(c).FillWidth().Padding(8, 10).Radius(8).
						Background(myui.RGBA(251, 191, 36, 0.10)).
						Border(1, myui.RGBA(251, 191, 36, 0.28)).
						Children(func() {
							myui.Text(c, fmt.Sprintf(tr.SVGNoteFmt, len(asset.SVGUnsupported))).
								FontSize(11).TextColor(myui.Hex("#FCD34D"))
						})
				}
			})
		})
	})
}

func bentoSpecCard(c *myui.Context, padX float32, key, label, value, badge, tip string, onClick func()) {
	card := myui.Column(c.Key(key)).
		Grow(1).Basis(0).MinWidth(0).Padding(9, padX).Gap(4)
	narrow := padX < 10
	headerGap := float32(4)
	labelSize, badgeSize, valueSize := float32(10.5), float32(9.5), float32(12.5)
	if narrow {
		card.Padding(8, 7)
		headerGap = 2
		labelSize, badgeSize, valueSize = 9.5, 8.5, 11.5
	}
	if onClick != nil {
		card.Cursor(myui.CursorPointer)
		fullTip := fmt.Sprintf("%s: %s", label, value)
		if tip != "" {
			fullTip += "\n" + tip
		}
		card.Tooltip(fullTip)
		if card.Hovered() {
			StyleSubtleBtn(card, 9, false, true)
		} else {
			StyleMatteCard(card, 9)
		}
	} else {
		StyleMatteCard(card, 9)
	}
	card.Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Justify(myui.SpaceBetween).Gap(headerGap).Children(func() {
			labelText := myui.Text(c, label).FontSize(labelSize).FontWeight(500).TextColor(ColorTextMuted)
			if narrow {
				labelText.NoWrap().Shrink(0)
			} else {
				labelText.MinWidth(0).Shrink(1)
			}
			if badge != "" {
				badgeBox := myui.Box(c).Radius(4).Background(myui.RGBA(255, 255, 255, 0.075))
				if narrow {
					badgeBox.Padding(1, 4).MinWidth(0).Shrink(1)
				} else {
					badgeBox.Padding(1, 5).MaxWidthPercent(55).Shrink(0)
				}
				badgeBox.Children(func() {
					myui.Text(c, badge).FontSize(badgeSize).FontWeight(500).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).SingleLine().TruncateMiddle().MinWidth(0)
				})
			}
		})
		myui.Text(c, value).FontSize(valueSize).FontWeight(600).Font(FontMono).FontFeatures("tnum").LineHeight(1.25).TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
	})
	if onClick != nil && card.Clicked() {
		onClick()
	}
}

func (a *AppUI) buildPaletteSwatches(c *myui.Context, swatches []cache.Swatch, drawerW float32) {
	hexSize := float32(9.5)
	if drawerW < 268 {
		hexSize = 8.5
	}
	if len(swatches) == 0 {
		myui.Row(c.Key("swatch-row-empty")).FillWidth().Gap(6).Children(func() {
			for i := 0; i < 5; i++ {
				myui.Box(c.Key(i)).Grow(1).Height(34).Radius(7).
					Background(ColorMatteCardBg).
					Border(1, ColorMatteBorder)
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
				swatchBox := myui.Box(c).FillWidth().Height(34).Radius(7).
					Background(myui.RGB(sw.R, sw.G, sw.B))
				if hovered {
					swatchBox.Border(1.5, ColorTextPrimary)
				} else {
					swatchBox.Border(1, myui.RGBA(255, 255, 255, 0.18))
				}
				hexCol := ColorTextSecondary
				if hovered {
					hexCol = ColorTextPrimary
				}
				myui.Text(c, sw.Hex).FontSize(hexSize).Font(FontMono).FontFeatures("tnum").TextColor(hexCol).NoWrap().Shrink(0)
			})

			if col.Clicked() {
				c.WriteClipboard(sw.Hex)
				c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, sw.Hex))
			}
		}
	})
}

func infoCopyableRow(c *myui.Context, key, label, value string, mono bool, tip, copiedFmt string) {
	fullTip := fmt.Sprintf("%s: %s", label, value)
	if tip != "" {
		fullTip += "\n" + tip
	}
	row := myui.Row(c.Key(key)).
		FillWidth().Padding(3, 4).Gap(10).Radius(5).
		AlignItems(myui.Start).
		Cursor(myui.CursorPointer).
		Tooltip(fullTip)
	if row.Hovered() {
		row.Background(ColorPillHover)
	}
	row.Children(func() {
		myui.Text(c, label).FontSize(11.5).FontWeight(500).LineHeight(1.35).TextColor(ColorTextMuted).NoWrap().Shrink(0)
		valTxt := myui.Text(c, value).
			Grow(1).Shrink(1).Basis(0).MinWidth(0).
			FontSize(11.5).FontFeatures("tnum").LineHeight(1.35).
			TextAlign(myui.End).
			TextColor(ColorTextPrimary)
		if mono {
			valTxt.Font(FontMono)
		}
	})
	if row.Clicked() {
		c.WriteClipboard(value)
		c.Toast(fmt.Sprintf(copiedFmt, value))
	}
}
