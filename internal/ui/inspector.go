package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/cache"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

const inspectorGroupRadius = float32(11)

var (
	colorInspectorGroupFill      = myui.RGBA(255, 255, 255, 0.048)
	colorInspectorGroupFillSolid = myui.RGBA(255, 255, 255, 0.062)
	colorInspectorCellHover      = myui.RGBA(255, 255, 255, 0.068)
	colorInspectorDivider        = myui.RGBA(255, 255, 255, 0.065)
	colorInspectorSectionHeading = myui.RGBA(235, 235, 245, 0.68)
	colorInspectorBadgeFill      = myui.RGBA(255, 255, 255, 0.058)
	colorInspectorActionFill     = myui.RGBA(255, 255, 255, 0.075)
	colorInspectorActionHover    = myui.RGBA(255, 255, 255, 0.135)
)

func cmdKeySymbol() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// styleInspectorGroup applies a calm Apple HIG grouped content fill inside the floating sidebar:
// quiet flat neutral surface with zero heavy card borders (only adding a subtle rim in IncreaseContrast mode).
func (a *AppUI) styleInspectorGroup(elem myui.Element, radius float32) myui.Element {
	bg := colorInspectorGroupFill
	if a.State != nil && a.State.Settings.ReduceTransparency {
		bg = colorInspectorGroupFillSolid
	}
	elem.Radius(radius).Clip().Background(bg)
	if a.State != nil && a.State.Settings.IncreaseContrast {
		elem.Border(1, myui.RGBA(255, 255, 255, 0.22))
	}
	return elem
}

// styleInspectorActionBtn styles a quiet flat tonal action button inside a grouped inspector card.
func (a *AppUI) styleInspectorActionBtn(elem myui.Element, radius float32, hovered bool) myui.Element {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	if hovered {
		elem.Background(colorInspectorActionHover)
	} else {
		elem.Background(colorInspectorActionFill)
	}
	if a.State != nil && a.State.Settings.IncreaseContrast {
		elem.Border(1, myui.RGBA(255, 255, 255, 0.24))
	}
	return elem
}

func inspectorInsetDivider(c *myui.Context, insetX float32) {
	myui.Box(c).FillWidth().Padding(0, insetX).Shrink(0).Children(func() {
		myui.Box(c).FillWidth().Height(1).Background(colorInspectorDivider)
	})
}

func inspectorVertDivider(c *myui.Context) {
	myui.Box(c).Width(1).FillHeight().Padding(7, 0).Shrink(0).Children(func() {
		myui.Box(c).Fill().Background(colorInspectorDivider)
	})
}

func inspectorSectionHeading(c *myui.Context, title string) {
	myui.Text(c, title).
		FontSize(11).FontWeight(600).
		TextColor(colorInspectorSectionHeading).
		Padding(0, 0, 0, 2)
}

// buildDrawer renders the right dual-state collapsible sidebar:
// - Inspect mode: Histogram + 5-Swatch Oklab Palette + Apple HIG grouped Specs, Camera EXIF & File Location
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
	cellPad := float32(10)
	dividerInset := float32(10)
	if drawerW < 268 {
		cellPad = 8
		dividerInset = 7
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
			myui.Column(c).FillWidth().Padding(12, sidePad, 16, sidePad).Gap(16).Children(func() {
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
					inspectorSectionHeading(c, tr.PaletteHeading)
					a.buildPaletteSwatches(c, rec.Swatches, drawerW)
				})

				// 3. Structured 3×2 Image Specs Grouped Surface + Technical Details Card (ZERO "·" concatenation)
				myui.Column(c.Key("insp-specs-sec")).FillWidth().Gap(7).Children(func() {
					inspectorSectionHeading(c, tr.MetadataHeading)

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
					sizeStr := FormatFileSize(asset.FileSize)

					fmtTip := tr.CopyFilenameTip
					if len(asset.Warnings) > 0 {
						fmtTip = strings.Join(asset.Warnings, " · ") + "\n" + tr.CopyFilenameTip
					}

					// Unified 3×2 grouped specs surface with subtle internal hairlines (zero double-bordered box noise)
					specsCard := myui.Column(c.Key("insp-specs-grid")).FillWidth()
					a.styleInspectorGroup(specsCard, inspectorGroupRadius)
					specsCard.Children(func() {
						// Row 1: Resolution + Megapixels
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-res", tr.SpecResolution, resStr, aspect, tr.CopyResTip, func() {
								c.WriteClipboard(resStr)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, resStr))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-mp", tr.SpecMegapixels, mpStr, orientBadge, tr.CopyPixelsTip, func() {
								pxTxt := fmt.Sprintf("%d px", totalPx)
								c.WriteClipboard(pxTxt)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, pxTxt))
							})
						})

						inspectorInsetDivider(c, dividerInset)

						// Row 2: Format + Color Space
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-fmt", tr.SpecFormat, asset.FormatLabel, badge, fmtTip, func() {
								name := filepath.Base(curPath)
								c.WriteClipboard(name)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, name))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-color", tr.SpecColor, colorSpace, bitBadge, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(colorSpace)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, colorSpace))
							})
						})

						inspectorInsetDivider(c, dividerInset)

						// Row 3: File Size (with bpp) + Uncompressed VRAM Footprint
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-size", tr.SpecSize, sizeStr, bppBadge, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(sizeStr)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, sizeStr))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-vram", tr.SpecMemory, vramStr, vramFmt, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(vramStr)
								c.Toast(fmt.Sprintf(tr.ToastCopiedFmt, vramStr))
							})
						})
					})

					// Technical & File Details Grouped List (present for EVERY image, even without Camera EXIF)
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

					techCard := myui.Column(c.Key("insp-tech-card")).FillWidth().Padding(4, 0)
					a.styleInspectorGroup(techCard, inspectorGroupRadius)
					techCard.Children(func() {
						for i, pr := range techRows {
							if i > 0 {
								inspectorInsetDivider(c, 11)
							}
							infoCopyableRow(c, fmt.Sprintf("tech-row-%d", i), pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
						}
					})
				})

				// 4. Camera EXIF Section (unified grouped exposure grid + detailed camera/lens/shooting list)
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
					myui.Column(c.Key("insp-exif-sec")).FillWidth().Gap(7).Children(func() {
						inspectorSectionHeading(c, tr.ExifHeading)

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
								myui.Row(c.Key(rowKey)).FillWidth().AlignItems(myui.Stretch).Children(func() {
									for idx, t := range rowItems {
										t := t
										if idx > 0 {
											inspectorVertDivider(c)
										}
										tile := myui.Column(c.Key("exif-" + t.key)).
											Grow(1).Basis(0).MinWidth(0).Padding(8, cellPad).Gap(3).
											Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
											Cursor(myui.CursorPointer).
											Tooltip(fmt.Sprintf("%s: %s\n%s", t.label, t.val, tr.ExposureParamsTip))
										if tile.Hovered() {
											tile.Background(colorInspectorCellHover)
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
							expCard := myui.Column(c.Key("insp-exif-grid")).FillWidth()
							a.styleInspectorGroup(expCard, inspectorGroupRadius)
							expCard.Children(func() {
								// 2-column grouped grid prevents `ISO 100` / `1/4000s` from ever truncating
								if len(tiles) > 2 {
									renderExpRow("exif-exp-r1", tiles[:2])
									inspectorInsetDivider(c, dividerInset)
									renderExpRow("exif-exp-r2", tiles[2:])
								} else {
									renderExpRow("exif-exp-r1", tiles)
								}
							})
						}

						if len(gearRows) > 0 {
							gearCard := myui.Column(c.Key("insp-gear-card")).FillWidth().Padding(4, 0)
							a.styleInspectorGroup(gearCard, inspectorGroupRadius)
							gearCard.Children(func() {
								for i, pr := range gearRows {
									if i > 0 {
										inspectorInsetDivider(c, 11)
									}
									infoCopyableRow(c, fmt.Sprintf("exif-row-%d", i), pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
								}
							})
						}
					})
				}

				// 5. Structured File Location Grouped Card (Filename + Directory + Quiet Tonal Action Buttons)
				myui.Column(c.Key("insp-file-sec")).FillWidth().Gap(7).Children(func() {
					inspectorSectionHeading(c, tr.FileHeading)

					name := filepath.Base(curPath)
					dir := filepath.Dir(curPath)
					fileCard := myui.Column(c.Key("insp-file-card")).FillWidth().Padding(10, 11).Gap(9)
					a.styleInspectorGroup(fileCard, inspectorGroupRadius)
					fileCard.Children(func() {
						myui.Column(c).FillWidth().Gap(3).Children(func() {
							myui.Text(c, name).FontSize(12).FontWeight(600).LineHeight(1.35).TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
							myui.Text(c, dir).FontSize(10.5).Font(FontMono).LineHeight(1.35).TextColor(ColorTextMuted).FillWidth().MinWidth(0)
						})

						myui.Row(c).FillWidth().Gap(6).AlignItems(myui.Center).Children(func() {
							copyPathBtn := myui.Row(c.Key("meta-filename")).
								Grow(1).Height(29).Padding(0, 10).Gap(6).
								AlignItems(myui.Center).Justify(myui.Center).
								Cursor(myui.CursorPointer).
								Tooltip(tr.CopyPathTip + curPath).
								Label(tr.MenuCopyPath)
							a.styleInspectorActionBtn(copyPathBtn, 7, copyPathBtn.Hovered())
							copyPathBtn.Children(func() {
								myui.Icon(c, IconCopy).Size(12, 12).TextColor(ColorTextPrimary).Shrink(0)
								myui.Text(c, tr.MenuCopyPath).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
							})
							if copyPathBtn.Clicked() {
								c.WriteClipboard(curPath)
								c.Toast(tr.ToastCopiedPath)
							}

							revealBtn := myui.Box(c.Key("meta-reveal")).
								Size(33, 29).Center().
								Cursor(myui.CursorPointer).
								Tooltip(tr.MenuShowInFolder).
								Label(tr.MenuShowInFolder)
							a.styleInspectorActionBtn(revealBtn, 7, revealBtn.Hovered())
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
							Border(1, myui.RGBA(251, 191, 36, 0.24)).
							Children(func() {
								myui.Text(c, fmt.Sprintf(tr.SVGNoteFmt, len(asset.SVGUnsupported))).
									FontSize(11).TextColor(myui.Hex("#FCD34D"))
							})
					}
				})
			})
		})
}

func groupedSpecCell(c *myui.Context, padX float32, key, label, value, badge, tip string, onClick func()) {
	cell := myui.Column(c.Key(key)).
		Grow(1).Basis(0).MinWidth(0).Padding(9, padX).Gap(4).
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	narrow := padX < 10
	headerGap := float32(4)
	labelSize, badgeSize, valueSize := float32(10.5), float32(9.5), float32(12.5)
	if narrow {
		cell.Padding(8, 7)
		headerGap = 2
		labelSize, badgeSize, valueSize = 9.5, 8.5, 11.5
	}
	if onClick != nil {
		cell.Cursor(myui.CursorPointer)
		fullTip := fmt.Sprintf("%s: %s", label, value)
		if tip != "" {
			fullTip += "\n" + tip
		}
		cell.Tooltip(fullTip)
		if cell.Hovered() {
			cell.Background(colorInspectorCellHover)
		}
	}
	cell.Children(func() {
		myui.Row(c).FillWidth().AlignItems(myui.Center).Justify(myui.SpaceBetween).Gap(headerGap).Children(func() {
			labelText := myui.Text(c, label).FontSize(labelSize).FontWeight(500).TextColor(ColorTextMuted)
			if narrow {
				labelText.NoWrap().Shrink(0)
			} else {
				labelText.MinWidth(0).Shrink(1)
			}
			if badge != "" {
				badgeBox := myui.Box(c).Radius(4).Background(colorInspectorBadgeFill)
				if narrow {
					badgeBox.Padding(1, 4).MinWidth(0).Shrink(1)
				} else {
					badgeBox.Padding(1, 5).MaxWidthPercent(55).Shrink(0)
				}
				badgeBox.Children(func() {
					myui.Text(c, badge).FontSize(badgeSize).FontWeight(500).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine().TruncateMiddle().MinWidth(0)
				})
			}
		})
		myui.Text(c, value).FontSize(valueSize).FontWeight(600).Font(FontMono).FontFeatures("tnum").LineHeight(1.25).TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
	})
	if onClick != nil && cell.Clicked() {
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
					Background(colorInspectorGroupFill)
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
					swatchBox.Border(1, myui.RGBA(255, 255, 255, 0.11))
				}
				hexCol := ColorTextMuted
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
		FillWidth().Padding(6, 11).Gap(10).
		AlignItems(myui.Start).
		Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Tooltip(fullTip)
	if row.Hovered() {
		row.Background(colorInspectorCellHover)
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
