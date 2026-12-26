package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/i18n"

	myui "github.com/egoist/mygo/ui"
)

type inspectorSpecCache struct {
	valid          bool
	asset          *decoder.Asset
	curPath        string
	outW, outH     int
	lang           i18n.Lang
	pageIndex      int
	pageCount      int
	previewOnly    bool
	animFrames     int
	fileSize       int64
	bitDepth       int
	isHDR          bool
	colorProfile   string
	metaColorSpace string

	resStr       string
	aspect       string
	exactAspect  string
	mpStr        string
	badge        string
	colorSpace   string
	bitBadge     string
	bppBadge     string
	vramStr      string
	vramFmt      string
	sizeStr      string
	name         string
	physicalPath string
	dir          string
	copyPathTip  string
}

var (
	techRowKeys = [...]string{
		"tech-row-0", "tech-row-1", "tech-row-2", "tech-row-3",
		"tech-row-4", "tech-row-5", "tech-row-6", "tech-row-7",
	}
	exifRowKeys = [...]string{
		"exif-row-0", "exif-row-1", "exif-row-2", "exif-row-3", "exif-row-4",
		"exif-row-5", "exif-row-6", "exif-row-7", "exif-row-8", "exif-row-9",
		"exif-row-10", "exif-row-11",
	}
	swatchKeys = [...]string{
		"sw-0", "sw-1", "sw-2", "sw-3", "sw-4", "sw-5", "sw-6", "sw-7",
	}
	iconPrivacyShield = strokeIcon(`<path d="M8 2.2l5 2v3.6c0 3-2.1 5.3-5 6-2.9-.7-5-3-5-6V4.2l5-2z"/><path d="M5.8 8l1.6 1.6 3-3"/>`)
)

var (
	colorInspectorGroupFill      = myui.RGBA(255, 255, 255, 0.032)
	colorInspectorCellHover      = myui.RGBA(255, 255, 255, 0.052)
	colorInspectorDivider        = myui.RGBA(255, 255, 255, 0.052)
	colorInspectorSectionHeading = myui.RGBA(235, 235, 245, 0.68)
	colorInspectorBadgeFill      = myui.RGBA(255, 255, 255, 0.045)
	colorInspectorActionFill     = myui.RGBA(255, 255, 255, 0.045)
	colorInspectorActionHover    = myui.RGBA(255, 255, 255, 0.095)
)

// styleInspectorGroup keeps sections cleanly borderless inside the floating #272727 Info card
// (matching Windows 11 Photos Info: zero nested box-inside-box borders!).
func (a *AppUI) styleInspectorGroup(elem myui.Element) {
	if a.effectiveIncreaseContrast() {
		elem.Radius(RadiusControl).Border(1, ColorHighContrastBorder)
	}
}

// styleInspectorActionBtn styles a calm Win11 tonal action button inside the floating Info card.
func (a *AppUI) styleInspectorActionBtn(elem myui.Element, radius float32, hovered bool) {
	elem.Radius(radius).Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true})
	borderCol := ColorControlBorder
	if a.effectiveIncreaseContrast() {
		borderCol = ColorHighContrastBorder
	}
	if hovered {
		elem.Background(colorInspectorActionHover).Border(1, ColorControlHoverBorder)
	} else {
		elem.Background(ColorControlFillBg).Border(1, borderCol)
	}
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
		FontSize(12).FontWeight(600).
		TextColor(ColorTextPrimary).
		Padding(0, 0, 0, 2)
}

// buildDrawer renders the right dual-state collapsible sidebar:
// - Inspect mode: Histogram + 5-Swatch Oklab Palette + Apple HIG grouped Specs, Camera EXIF & File Location
// - QuickEdit mode: Focused Aspect + Adjustments Studio (Blueprint Fig. 2)
// - Annotate mode: Dedicated Zoomable Annotation Workspace sidebar
func (a *AppUI) buildDrawer(c *myui.Context, drawerW float32) {
	st := a.State
	mode := st.Mode
	if !st.SidebarOpen {
		// While sliding shut after exiting Quick Edit / Annotate, keep rendering the departing mode
		// instead of flashing into the EXIF Inspector during the 180ms close transition.
		mode = a.lastOpenDrawerMode
	}
	if mode == app.ModeAnnotate {
		a.buildAnnotateDrawerView(c, drawerW)
		return
	}
	if mode == app.ModeQuickEdit {
		a.buildQuickEditDrawerView(c, drawerW)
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
	if st.Compare.Active {
		_, asset, _ = st.CompareAsset(st.Compare.Focus)
		curPath = st.CompareFocusedPath()
	}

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
				if st.Compare.Active {
					a.buildCompareInspectorHeader(c, drawerW, cellPad, dividerInset)
				}
				if asset == nil {
					myui.Text(c, tr.EmptyInspector).FontSize(12).TextColor(ColorTextMuted)
					return
				}

				if drawerW < 268 {
					a.buildHistogramCardForLayout(c, asset, histogramNarrowInspector)
				} else {
					a.buildHistogramCard(c, asset, false)
				}

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				// 2. 5-Swatch Perceptual Oklab Dominant Palette
				myui.Column(c).FillWidth().Gap(7).Children(func() {
					inspectorSectionHeading(c, tr.PaletteHeading)
					a.buildPaletteSwatches(c, rec.Swatches, drawerW)
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				// 3. Structured 3×2 Image Specs + Technical Details (flat hairline architecture)
				srcW, srcH := asset.SourceDimensions()
				ew, eh := float32(srcW), float32(srcH)
				if a.editRotation90 == 90 || a.editRotation90 == 270 {
					ew, eh = eh, ew
				}
				cropW := max(int(math.Round(float64(ew)*a.Recipe.Crop.Width())), 1)
				cropH := max(int(math.Round(float64(eh)*a.Recipe.Crop.Height())), 1)
				outW, outH := a.Recipe.EffectiveOutputSize(cropW, cropH)
				animFrames := 0
				if asset.AnimDecoder != nil {
					if ins := asset.AnimInfo(); ins != nil {
						animFrames = ins.FrameCount()
					}
				}
				sc := &a.inspSpecCache
				isHDR := asset.IsHDR()
				if !sc.valid ||
					sc.asset != asset ||
					sc.curPath != curPath ||
					sc.outW != outW ||
					sc.outH != outH ||
					sc.lang != st.Lang ||
					sc.pageIndex != asset.PageIndex ||
					sc.pageCount != asset.PageCount ||
					sc.previewOnly != asset.PreviewOnly ||
					sc.animFrames != animFrames ||
					sc.fileSize != asset.FileSize ||
					sc.bitDepth != asset.BitDepth ||
					sc.isHDR != isHDR ||
					sc.colorProfile != asset.ColorProfile ||
					sc.metaColorSpace != rec.Meta.ColorSpace {
					sc.asset = asset
					sc.curPath = curPath
					sc.outW = outW
					sc.outH = outH
					sc.lang = st.Lang
					sc.pageIndex = asset.PageIndex
					sc.pageCount = asset.PageCount
					sc.previewOnly = asset.PreviewOnly
					sc.animFrames = animFrames
					sc.fileSize = asset.FileSize
					sc.bitDepth = asset.BitDepth
					sc.isHDR = isHDR
					sc.colorProfile = asset.ColorProfile
					sc.metaColorSpace = rec.Meta.ColorSpace

					totalPx := int64(outW) * int64(outH)
					sc.resStr = fmt.Sprintf("%d × %d", outW, outH)
					sc.aspect = cache.FormatAspectRatio(outW, outH)
					sc.exactAspect = fmt.Sprintf("%s (%.3f:1)", sc.aspect, float64(outW)/float64(outH))
					if totalPx < 100000 {
						sc.mpStr = fmt.Sprintf("%.3f MP", float64(totalPx)/1e6)
					} else {
						sc.mpStr = fmt.Sprintf("%.2f MP", float64(totalPx)/1e6)
					}

					sc.badge = "IMG"
					if asset.PreviewOnly {
						sc.badge = "JPEG preview"
						if st.Lang == i18n.LangZH {
							sc.badge = "JPEG 预览"
						}
					} else if asset.HasPages() {
						sc.badge = fmt.Sprintf("P%d/%d", asset.PageIndex+1, asset.PageCount)
					} else if asset.AnimDecoder != nil {
						if animFrames > 1 {
							sc.badge = fmt.Sprintf("%dF", animFrames)
						} else {
							sc.badge = "ANIM"
						}
					} else if asset.SVG != nil {
						sc.badge = "VEC"
					}

					cs := asset.ColorProfile
					if cs == "" {
						cs = rec.Meta.ColorSpace
					}
					if cs == "" {
						cs = "sRGB"
					}
					bitBadge := fmt.Sprintf("%d-bit", asset.BitDepth)
					if isHDR {
						if !strings.Contains(strings.ToUpper(cs), "HDR") {
							cs += " · HDR"
						}
						if asset.BitDepth <= 8 {
							bitBadge = "HDR FP16"
						} else {
							bitBadge = fmt.Sprintf("%d-bit HDR", asset.BitDepth)
						}
					}
					sc.colorSpace = cs
					sc.bitBadge = bitBadge

					sc.bppBadge = ""
					if asset.FileSize > 0 && totalPx > 0 {
						sc.bppBadge = fmt.Sprintf("%.1f bpp", float64(asset.FileSize*8)/float64(totalPx))
					}
					vramBytesPerPx := int64(4)
					sc.vramFmt = "RGBA8"
					if isHDR {
						vramBytesPerPx = 8
						sc.vramFmt = "RGBA16F"
					} else if asset.BitDepth > 8 {
						vramBytesPerPx = 8
						sc.vramFmt = "RGBA16U"
					}
					sc.vramStr = FormatFileSize(totalPx * vramBytesPerPx)
					sc.sizeStr = FormatFileSize(asset.FileSize)
					sc.name = archive.DisplayName(curPath)
					sc.physicalPath = archive.ContainerPath(curPath)
					sc.dir = filepath.Dir(sc.physicalPath)
					if sc.physicalPath != curPath {
						sc.dir = sc.physicalPath
					}
					sc.copyPathTip = tr.CopyPathTip + sc.physicalPath
					sc.valid = true
				}
				totalPx := int64(outW) * int64(outH)
				orientBadge := tr.OrientLandscape
				if outH > outW {
					orientBadge = tr.OrientPortrait
				} else if outW == outH {
					orientBadge = tr.OrientSquare
				}
				resStr := sc.resStr
				aspect := sc.aspect
				mpStr := sc.mpStr
				badge := sc.badge
				colorSpace := sc.colorSpace
				bitBadge := sc.bitBadge
				bppBadge := sc.bppBadge
				vramStr := sc.vramStr
				vramFmt := sc.vramFmt
				sizeStr := sc.sizeStr

				myui.Column(c.Key("insp-specs-sec")).FillWidth().Gap(7).Children(func() {
					inspectorSectionHeading(c, tr.MetadataHeading)

					fmtTip := tr.CopyFilenameTip
					if len(asset.Warnings) > 0 {
						fmtTip = strings.Join(asset.Warnings, " · ") + "\n" + tr.CopyFilenameTip
					}

					// Unified 3×2 grouped specs surface with subtle internal hairlines (zero double-bordered box noise)
					specsCard := myui.Column(c.Key("insp-specs-grid")).FillWidth()
					a.styleInspectorGroup(specsCard)
					specsCard.Children(func() {
						// Row 1: Resolution + Megapixels
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-res", tr.SpecResolution, resStr, aspect, tr.CopyResTip, func() {
								c.WriteClipboard(resStr)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, resStr))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-mp", tr.SpecMegapixels, mpStr, orientBadge, tr.CopyPixelsTip, func() {
								pxTxt := fmt.Sprintf("%d px", totalPx)
								c.WriteClipboard(pxTxt)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, pxTxt))
							})
						})

						inspectorInsetDivider(c, dividerInset)

						// Row 2: Format + Color Space
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-fmt", tr.SpecFormat, asset.FormatLabel, badge, fmtTip, func() {
								name := sc.name
								c.WriteClipboard(name)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, name))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-color", tr.SpecColor, colorSpace, bitBadge, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(colorSpace)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, colorSpace))
							})
						})

						inspectorInsetDivider(c, dividerInset)

						// Row 3: File Size (with bpp) + Uncompressed VRAM Footprint
						myui.Row(c).FillWidth().AlignItems(myui.Stretch).Children(func() {
							groupedSpecCell(c, cellPad, "meta-size", tr.SpecSize, sizeStr, bppBadge, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(sizeStr)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, sizeStr))
							})
							inspectorVertDivider(c)
							groupedSpecCell(c, cellPad, "meta-vram", tr.SpecMemory, vramStr, vramFmt, tr.ClickCopyValueTip, func() {
								c.WriteClipboard(vramStr)
								a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, vramStr))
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
					var techBuf [6]infoRowSpec
					techBuf[0] = infoRowSpec{tr.SpecAspectExact, sc.exactAspect, true}
					techBuf[1] = infoRowSpec{tr.SpecAlpha, alphaVal, false}
					nTech := 2
					if rec.Meta.DPI != "" {
						techBuf[nTech] = infoRowSpec{tr.SpecDPI, rec.Meta.DPI, true}
						nTech++
					}
					if rec.Meta.Software != "" {
						techBuf[nTech] = infoRowSpec{tr.SpecSoftware, rec.Meta.Software, false}
						nTech++
					}
					exifExtra, hasExifExtra := a.exifExtraForPath(curPath)
					artistVal := rec.Meta.Artist
					if artistVal == "" && hasExifExtra {
						artistVal = exifExtra.Artist
					}
					if artistVal != "" {
						techBuf[nTech] = infoRowSpec{tr.SpecArtist, artistVal, false}
						nTech++
					}
					if rec.Meta.ModTime != "" {
						techBuf[nTech] = infoRowSpec{tr.SpecModified, rec.Meta.ModTime, true}
						nTech++
					}

					techCard := myui.Column(c.Key("insp-tech-card")).FillWidth().Padding(4, 0)
					a.styleInspectorGroup(techCard)
					techCard.Children(func() {
						for i := range nTech {
							pr := techBuf[i]
							if i > 0 {
								inspectorInsetDivider(c, 11)
							}
							rowKey := ""
							if i < len(techRowKeys) {
								rowKey = techRowKeys[i]
							} else {
								rowKey = fmt.Sprintf("tech-row-%d", i)
							}
							a.infoCopyableRow(c, rowKey, pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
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
					isGPS bool
				}
				var gearBuf [12]gearRowSpec
				nGear := 0
				if rec.Meta.Camera != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.CameraLabel, val: rec.Meta.Camera}
					nGear++
				}
				if rec.Meta.Lens != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.LensLabel, val: rec.Meta.Lens}
					nGear++
				}
				if rec.Meta.FocalLength35mm != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecFocal35, val: rec.Meta.FocalLength35mm, mono: true}
					nGear++
				}
				if rec.Meta.ExposureBias != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecExpBias, val: rec.Meta.ExposureBias, mono: true}
					nGear++
				}
				if wbLabel != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecWB, val: wbLabel}
					nGear++
				}
				if rec.Meta.MeteringMode != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecMetering, val: rec.Meta.MeteringMode}
					nGear++
				}
				exifExtra, hasExifExtra := a.exifExtraForPath(curPath)
				dateTakenVal := rec.Meta.DateTaken
				if dateTakenVal == "" && hasExifExtra {
					dateTakenVal = exifExtra.DateTimeOriginal
				}
				if dateTakenVal != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.CapturedLabel, val: dateTakenVal, mono: true}
					nGear++
				}
				if hasExifExtra && exifExtra.Description != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecDescription, val: exifExtra.Description}
					nGear++
				}
				if hasExifExtra && exifExtra.Copyright != "" && exifExtra.Copyright != rec.Meta.Artist {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecCopyright, val: exifExtra.Copyright}
					nGear++
				}
				if rec.Meta.GPS != "" {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecGPS, val: rec.Meta.GPS, mono: true, isGPS: rec.Meta.HasGPS}
					nGear++
				}
				if rec.Meta.HasGPSAlt {
					gearBuf[nGear] = gearRowSpec{label: tr.SpecGPSAlt, val: fmt.Sprintf("%.1f m", rec.Meta.GPSAlt), mono: true}
					nGear++
				}
				canMutateEXIF := curPath != "" && !archive.IsVirtualPath(curPath) && !app.IsTempClipboardPath(curPath) && !st.Playlist.IsArchive()
				hasEXIFBody := rec.Meta.HasEXIF || hasExposure || nGear > 0
				if hasEXIFBody || canMutateEXIF {
					myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
					myui.Column(c.Key("insp-exif-sec")).FillWidth().Gap(7).Children(func() {
						myui.Row(c.Key("insp-exif-hdr")).FillWidth().AlignItems(myui.Center).Gap(4).Children(func() {
							inspectorSectionHeading(c, tr.ExifHeading)
							myui.Spacer(c)
							if canMutateEXIF {
								editBtn := myui.Box(c.Key("insp-edit-exif-btn")).
									Size(22, 22).Center().
									Radius(RadiusSubControl).
									Transition(myui.ElementTransition{Duration: 95 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Tooltip(tr.ExifEditTip).
									Label(tr.ExifEditTitle)
								ehov := editBtn.Hovered()
								efg := ColorTextMuted
								if ehov {
									editBtn.Background(ColorChromeHoverBg)
									efg = ColorTextPrimary
								}
								editBtn.Children(func() {
									myui.Icon(c, IconEditPen).Size(11.5, 11.5).TextColor(efg)
								})
								if editBtn.Clicked() {
									a.openEXIFEditModal(curPath)
								}
							}
							if canMutateEXIF && hasEXIFBody {
								stripBtn := myui.Row(c.Key("insp-strip-meta-btn")).
									Height(22).Padding(0, 7).Gap(4).AlignItems(myui.Center).
									Radius(RadiusSubControl).
									Transition(myui.ElementTransition{Duration: 95 * time.Millisecond, Colors: true}).
									Cursor(myui.CursorPointer).
									Tooltip(tr.MenuStripMetadata).
									Label(tr.MenuStripMetadata)
								hov := stripBtn.Hovered()
								fg := ColorTextMuted
								if hov {
									stripBtn.Background(ColorChromeHoverBg)
									fg = ColorTextPrimary
								}
								stripBtn.Children(func() {
									myui.Icon(c, iconPrivacyShield).Size(11.5, 11.5).TextColor(fg).Shrink(0)
									stripLabel := "清除隐私"
									if st.Lang == i18n.LangEN {
										stripLabel = "Strip EXIF"
									}
									myui.Text(c, stripLabel).FontSize(10).FontWeight(500).TextColor(fg).NoWrap().Shrink(0)
								})
								if stripBtn.Clicked() {
									a.requestStripMetadata(curPath)
								}
							}
						})

						if hasExposure {
							type expTile struct {
								key   string
								label string
								val   string
							}
							var tileBuf [4]expTile
							nTiles := 0
							if rec.Meta.Aperture != "" {
								tileBuf[nTiles] = expTile{"exif-ap", tr.SpecAperture, rec.Meta.Aperture}
								nTiles++
							}
							if rec.Meta.Shutter != "" {
								tileBuf[nTiles] = expTile{"exif-sh", tr.SpecShutter, rec.Meta.Shutter}
								nTiles++
							}
							if rec.Meta.ISO != "" {
								tileBuf[nTiles] = expTile{"exif-iso", tr.SpecISO, rec.Meta.ISO}
								nTiles++
							}
							if rec.Meta.FocalLength != "" {
								tileBuf[nTiles] = expTile{"exif-fl", tr.SpecFocal, rec.Meta.FocalLength}
								nTiles++
							}
							renderExpRow := func(rowKey string, rowItems []expTile) {
								myui.Row(c.Key(rowKey)).FillWidth().AlignItems(myui.Stretch).Children(func() {
									for idx, t := range rowItems {
										if idx > 0 {
											inspectorVertDivider(c)
										}
										tile := myui.Column(c.Key(t.key)).
											Grow(1).Basis(0).MinWidth(0).Padding(8, cellPad).Gap(3).
											Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
											Cursor(myui.CursorPointer).
											Tooltip(t.label + ": " + t.val + "\n" + tr.ExposureParamsTip)
										if tile.Hovered() {
											tile.Background(colorInspectorCellHover)
										}
										tile.Children(func() {
											myui.Text(c, t.label).FontSize(10.5).FontWeight(500).TextColor(ColorTextMuted).NoWrap().Shrink(0)
											myui.Text(c, t.val).FontSize(12).FontWeight(600).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).FillWidth().MinWidth(0)
										})
										if tile.Clicked() {
											c.WriteClipboard(t.val)
											a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, t.val))
										}
									}
								})
							}
							expCard := myui.Column(c.Key("insp-exif-grid")).FillWidth()
							a.styleInspectorGroup(expCard)
							expCard.Children(func() {
								// 2-column grouped grid prevents `ISO 100` / `1/4000s` from ever truncating
								if nTiles > 2 {
									renderExpRow("exif-exp-r1", tileBuf[:2])
									inspectorInsetDivider(c, dividerInset)
									renderExpRow("exif-exp-r2", tileBuf[2:nTiles])
								} else {
									renderExpRow("exif-exp-r1", tileBuf[:nTiles])
								}
							})
						}

						if nGear > 0 {
							gearCard := myui.Column(c.Key("insp-gear-card")).FillWidth().Padding(4, 0)
							a.styleInspectorGroup(gearCard)
							gearCard.Children(func() {
								for i := range nGear {
									pr := gearBuf[i]
									if i > 0 {
										inspectorInsetDivider(c, 11)
									}
									rowKey := ""
									if i < len(exifRowKeys) {
										rowKey = exifRowKeys[i]
									} else {
										rowKey = fmt.Sprintf("exif-row-%d", i)
									}
									if pr.isGPS {
										a.gpsCopyableRow(c, rowKey, pr.label, pr.val, rec.Meta.GPSLat, rec.Meta.GPSLon)
									} else {
										a.infoCopyableRow(c, rowKey, pr.label, pr.val, pr.mono, tr.ClickCopyValueTip, tr.ToastCopiedFmt)
									}
								}
							})
						}
					})
				}

				// 5. File Location & Quick OS Actions
				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
				myui.Column(c.Key("insp-file-sec")).FillWidth().Gap(7).Children(func() {
					inspectorSectionHeading(c, tr.FileHeading)

					name := sc.name
					physicalPath := sc.physicalPath
					dir := sc.dir
					fileCard := myui.Column(c.Key("insp-file-card")).FillWidth().Padding(10, 11).Gap(9)
					a.styleInspectorGroup(fileCard)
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
								Tooltip(sc.copyPathTip).
								Label(tr.MenuCopyPath)
							a.styleInspectorActionBtn(copyPathBtn, RadiusControl, copyPathBtn.Hovered())
							copyPathBtn.Children(func() {
								myui.Icon(c, IconCopy).Size(12, 12).TextColor(ColorTextPrimary).Shrink(0)
								myui.Text(c, tr.MenuCopyPath).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
							})
							if copyPathBtn.Clicked() {
								c.WriteClipboard(physicalPath)
								a.notify(c, tr.ToastCopiedPath)
							}

							revealTip := tr.MenuShowInFolder
							if st.Playlist.IsArchive() {
								revealTip = tr.MenuShowArchiveInFolder
							}
							revealBtn := myui.Box(c.Key("meta-reveal")).
								Size(33, 29).Center().
								Cursor(myui.CursorPointer).
								Tooltip(revealTip).
								Label(revealTip)
							a.styleInspectorActionBtn(revealBtn, RadiusControl, revealBtn.Hovered())
							revealBtn.Children(func() {
								myui.Icon(c, IconFolder).Size(13.5, 13.5).TextColor(ColorTextPrimary)
							})
							if revealBtn.Clicked() && st.Host != nil && curPath != "" {
								st.Host.ShowInFolder(physicalPath)
							}
						})
					})

					if len(asset.SVGUnsupported) > 0 {
						myui.Box(c).FillWidth().Padding(8, 10).Radius(8).
							Background(ColorWarningSoft).
							Border(1, ColorWarningBorder).
							Children(func() {
								myui.Text(c, fmt.Sprintf(tr.SVGNoteFmt, len(asset.SVGUnsupported))).
									FontSize(11).TextColor(ColorWarningText)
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
		var fullTip string
		if tip != "" {
			fullTip = label + ": " + value + "\n" + tip
		} else {
			fullTip = label + ": " + value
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
				badgeBox := myui.Box(c)
				if narrow {
					badgeBox.MinWidth(0).Shrink(1)
				} else {
					badgeBox.MaxWidthPercent(55).Shrink(0)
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
				myui.Box(c.Key(i)).Grow(1).Height(34).Radius(RadiusControl).
					Background(colorInspectorGroupFill)
			}
		})
		return
	}

	myui.Row(c.Key("swatch-row")).FillWidth().Gap(6).Children(func() {
		tr := a.tr()
		for i, sw := range swatches {
			swKey := ""
			if i < len(swatchKeys) {
				swKey = swatchKeys[i]
			} else {
				swKey = fmt.Sprintf("sw-%d", i)
			}
			col := myui.Column(c.Key(swKey)).
				Grow(1).Gap(4).AlignItems(myui.Center).
				Cursor(myui.CursorPointer).
				Tooltip(tr.CopySwatchTip + sw.Hex).
				Label(sw.Hex)
			hovered := col.Hovered()

			col.Children(func() {
				swatchBox := myui.Box(c).FillWidth().Height(34).Radius(RadiusControl).
					Background(myui.RGB(sw.R, sw.G, sw.B))
				if hovered {
					swatchBox.Border(1.5, ColorTextPrimary)
				} else {
					swatchBox.Border(1, ColorSwatchRim)
				}
				hexCol := ColorTextMuted
				if hovered {
					hexCol = ColorTextPrimary
				}
				myui.Text(c, sw.Hex).FontSize(hexSize).Font(FontMono).FontFeatures("tnum").TextColor(hexCol).NoWrap().Shrink(0)
			})

			if col.Clicked() {
				c.WriteClipboard(sw.Hex)
				a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, sw.Hex))
			}
		}
	})
}

func (a *AppUI) infoCopyableRow(c *myui.Context, key, label, value string, mono bool, tip, copiedFmt string) {
	var fullTip string
	if tip != "" {
		fullTip = label + ": " + value + "\n" + tip
	} else {
		fullTip = label + ": " + value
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
		a.notify(c, fmt.Sprintf(copiedFmt, value))
	}
}

func (a *AppUI) gpsCopyableRow(c *myui.Context, key, label, value string, lat, lon float64) {
	tr := a.tr()
	mapURL := cache.MapURL(a.State.Settings.MapProvider, lat, lon)
	row := myui.Row(c.Key(key)).
		FillWidth().Padding(6, 8, 6, 11).Gap(6).
		AlignItems(myui.Center)
	row.Children(func() {
		copyBtn := myui.Row(c.Key(key + "-copy")).
			Grow(1).MinWidth(0).Gap(8).AlignItems(myui.Center).
			Radius(RadiusSubControl).Padding(1, 3).
			Transition(myui.ElementTransition{Duration: 110 * time.Millisecond, Colors: true}).
			Cursor(myui.CursorPointer).
			Tooltip(label + ": " + value + "\n" + tr.ClickCopyValueTip)
		if copyBtn.Hovered() {
			copyBtn.Background(colorInspectorCellHover)
		}
		copyBtn.Children(func() {
			myui.Text(c, label).FontSize(11.5).FontWeight(500).LineHeight(1.35).TextColor(ColorTextMuted).NoWrap().Shrink(0)
			myui.Text(c, value).
				Grow(1).Shrink(1).Basis(0).MinWidth(0).
				FontSize(11.5).Font(FontMono).FontFeatures("tnum").LineHeight(1.35).
				TextAlign(myui.End).
				TextColor(ColorTextPrimary)
		})
		if copyBtn.Clicked() {
			c.WriteClipboard(value)
			a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, value))
		}

		if mapURL != "" {
			mapBtn := myui.Box(c.Key(key+"-map")).
				Size(22, 22).Center().Radius(RadiusSubControl).Shrink(0).
				Transition(myui.ElementTransition{Duration: 100 * time.Millisecond, Colors: true}).
				Cursor(myui.CursorPointer).
				Tooltip(tr.GPSOpenMapTip).
				Label(tr.GPSOpenMapBtn)
			icoCol := ColorTextSecondary
			if mapBtn.Hovered() {
				mapBtn.Background(colorInspectorActionHover)
				icoCol = ColorAccentBright
			}
			mapBtn.Children(func() {
				myui.Icon(c, IconExternalLink).Size(12.5, 12.5).TextColor(icoCol)
			})
			if mapBtn.Clicked() {
				if err := openExternalURL(mapURL); err != nil {
					c.WriteClipboard(mapURL)
					a.notify(c, fmt.Sprintf(tr.ToastCopiedFmt, mapURL))
				}
			}
		}
	})
}
