package ui

import (
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"strings"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// galleryPageSize is kept well below ThumbStore capacity (320) so switching pages or scrolling
// never triggers cache eviction thrashing even on 10,000+ photo directories.
const galleryPageSize = 120

func (a *AppUI) openGallery() {
	st := a.State
	if !st.HasImage() {
		return
	}
	st.GalleryOpen = !st.GalleryOpen
	if st.GalleryOpen {
		st.SettingsOpen = false
		st.PaletteOpen = false
		a.dismissTransientPopovers()
		idx := max(st.Playlist.Index(), 0)
		a.gallerySelected = idx
		a.galleryPage = idx / galleryPageSize
		a.galleryQuery = ""
	}
}

// buildTopBarGalleryContents renders Gallery Light Table navigation, search, and sort controls
// directly inside the unified 44px full-width desktop top bar (zero duplicate headers or modal chrome).
func (a *AppUI) buildTopBarGalleryContents(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	prevQuery := a.galleryQuery
	matches := st.Playlist.Filter(a.galleryQuery)

	backBtn := topTextActionBtn(c, "gallery-back-btn", IconArrowLeft, tr.BackToInspect, false, tr.WinClose+" (Esc)")
	if backBtn.Clicked() {
		st.GalleryOpen = false
	}
	pillDivider(c, 2)

	myui.Text(c, tr.GalleryTitle).FontSize(13).FontWeight(600).TextColor(ColorTextPrimary).NoWrap().Shrink(0)
	myui.Box(c).Padding(2, 7).Radius(RadiusControl).Background(ColorControlFillBg).Shrink(0).Children(func() {
		myui.Text(c, fmt.Sprintf(tr.GalleryCountFmt, len(matches))).
			FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
	})

	// Compact inline search field
	searchMaxW := float32(220)
	if winW < 760 {
		searchMaxW = 150
	}
	searchBox := myui.Row(c.Key("gallery-search-box")).
		Grow(1).MinWidth(84).MaxWidth(searchMaxW).Height(28).Padding(0, 8).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
	searchBox.Children(func() {
		myui.Icon(c, IconSearch).Size(12, 12).TextColor(ColorTextMuted).Shrink(0)
		inp := myui.TextInputBase(c.Key("gallery-search-inp"), &a.galleryQuery).
			Grow(1).MinWidth(0).FontSize(12).Padding(0).
			Background(myui.Transparent).Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
			Placeholder(tr.GallerySearchHint).Label(tr.GallerySearchHint)
		if inp.Submitted() && len(matches) > 0 {
			sel := max(min(a.gallerySelected, len(matches)-1), 0)
			target := matches[sel].Index
			st.GalleryOpen = false
			st.JumpTo(target)
		}
		if a.galleryQuery != "" {
			clr := myui.Box(c.Key("gallery-search-clr")).
				Size(18, 18).Radius(4).Center().Shrink(0).
				Cursor(myui.CursorPointer).Label(tr.CancelBtn)
			if clr.Hovered() {
				clr.Background(ColorChromeHoverBg)
			}
			clr.Children(func() {
				myui.Icon(c, IconWinClose).Size(9, 9).TextColor(ColorTextMuted)
			})
			if clr.Clicked() {
				a.galleryQuery = ""
				a.galleryPage = 0
				a.gallerySelected = 0
			}
		}
	})
	if a.galleryQuery != prevQuery {
		a.galleryPage = 0
		a.gallerySelected = 0
	}

	myui.Box(c.Key("top-drag-spacer-gallery")).Grow(1).FillHeight().DragWindow()

	// Sort controls aligned on the right of the unified top bar
	if winW >= 780 {
		sortModes := []struct {
			mode  app.SortMode
			label string
		}{
			{app.SortByName, tr.SortByName},
			{app.SortByModTime, tr.SortByModTime},
			{app.SortBySize, tr.SortBySize},
			{app.SortByType, tr.SortByType},
		}
		track := myui.Row(c.Key("gallery-sort-track")).Padding(2).Gap(2).Shrink(0)
		StyleSegmentedTrack(track, 8)
		track.Children(func() {
			for _, sm := range sortModes {
				sm := sm
				act := st.Settings.SortMode == sm.mode
				btn := myui.Box(c.Key("gsort-"+strconv.Itoa(int(sm.mode)))).
					Height(24).Padding(0, 8).Center().Cursor(myui.CursorPointer).Label(sm.label)
				btn.Radius(RadiusControl)
				if act {
					btn.Background(ColorAccentSoft).Border(1, ColorAccentBorder)
				} else if btn.Hovered() {
					btn.Background(ColorChromeHoverBg)
				}
				fg := ColorTextSecondary
				if act {
					fg = ColorTextPrimary
				}
				btn.Children(func() {
					myui.Text(c, sm.label).FontSize(11).FontWeight(500).TextColor(fg).NoWrap()
				})
				if btn.Clicked() {
					if act {
						st.SetSort(sm.mode, !st.Settings.SortDesc)
					} else {
						st.SetSort(sm.mode, sm.mode == app.SortByModTime || sm.mode == app.SortBySize)
					}
				}
			}
		})

		dirLbl := "↑"
		if st.Settings.SortDesc {
			dirLbl = "↓"
		}
		dirBtn := myui.Box(c.Key("gallery-sort-dir")).
			Size(28, 28).Center().Cursor(myui.CursorPointer).
			Tooltip(tr.SortAsc + " / " + tr.SortDesc).Label(dirLbl)
		StyleSubtleBtn(dirBtn, RadiusControl, false, dirBtn.Hovered())
		dirBtn.Children(func() {
			myui.Text(c, dirLbl).FontSize(12).Font(FontMono).Bold().TextColor(ColorTextPrimary)
		})
		if dirBtn.Clicked() {
			st.SetSort(st.Settings.SortMode, !st.Settings.SortDesc)
		}
	} else {
		curSortLbl := tr.SortByName
		switch st.Settings.SortMode {
		case app.SortByModTime:
			curSortLbl = tr.SortByModTime
		case app.SortBySize:
			curSortLbl = tr.SortBySize
		case app.SortByType:
			curSortLbl = tr.SortByType
		}
		dirSym := "↑"
		if st.Settings.SortDesc {
			dirSym = "↓"
		}
		cycBtn := myui.Row(c.Key("gallery-sort-compact")).
			Height(28).Padding(0, 8).Gap(4).AlignItems(myui.Center).Shrink(0).
			Cursor(myui.CursorPointer).Label(curSortLbl)
		StyleSubtleBtn(cycBtn, RadiusControl, false, cycBtn.Hovered())
		cycBtn.Children(func() {
			myui.Text(c, curSortLbl).FontSize(11).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
			myui.Text(c, dirSym).FontSize(11).Font(FontMono).Bold().TextColor(ColorTextSecondary).NoWrap()
		})
		if cycBtn.Clicked() {
			nextMode := app.SortMode((int(st.Settings.SortMode) + 1) % 4)
			st.SetSort(nextMode, nextMode == app.SortByModTime || nextMode == app.SortBySize)
		}
	}
}

// buildGalleryOverlay renders a full-window first-class Light Table workspace (G) directly
// below the 44px unified top bar — zero floating modal box, zero peeking chrome.
func (a *AppUI) buildGalleryOverlay(c *myui.Context) {
	st := a.State
	if !st.GalleryOpen || !st.HasImage() {
		return
	}
	tr := a.tr()
	winW, _ := c.Size()

	matches := st.Playlist.Filter(a.galleryQuery)
	if a.gallerySelected >= len(matches) {
		a.gallerySelected = max(len(matches)-1, 0)
	}
	if a.gallerySelected < 0 {
		a.gallerySelected = 0
	}

	totalPages := max((len(matches)+galleryPageSize-1)/galleryPageSize, 1)
	if a.galleryPage >= totalPages {
		a.galleryPage = totalPages - 1
	}
	if a.galleryPage < 0 {
		a.galleryPage = 0
	}

	padX := float32(20)
	if winW < 720 {
		padX = 12
	}
	innerW := max(winW-padX*2, 240)
	tileW := float32(164)
	if innerW < 560 {
		tileW = 120
	}
	gap := float32(10)
	cols := max(int((innerW+gap)/(tileW+gap)), 2)

	selectItem := func(idx int) {
		if len(matches) == 0 {
			a.gallerySelected = 0
			a.galleryPage = 0
			return
		}
		if idx < 0 {
			idx = 0
		}
		if idx >= len(matches) {
			idx = len(matches) - 1
		}
		a.gallerySelected = idx
		a.galleryPage = idx / galleryPageSize
		a.galleryScrollNeed = true
	}

	setPage := func(page int) {
		if page < 0 {
			page = 0
		}
		if page >= totalPages {
			page = totalPages - 1
		}
		a.galleryPage = page
		start := page * galleryPageSize
		end := min(start+galleryPageSize, len(matches))
		if a.gallerySelected < start || a.gallerySelected >= end {
			a.gallerySelected = start
		}
	}

	panel := myui.Column(c.Key("gallery-panel")).
		Fill().Padding(topBarHeight, 0, 0, 0).
		Label(tr.GalleryTitle).
		ObserveInput(func(ev myui.InputEvent) {
			if a.confirmDeleteOpen || a.renameOpen || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 || st.SettingsOpen || st.PaletteOpen {
				return
			}
			if ev.Kind == myui.InputKeyDown && len(matches) > 0 && !c.FocusTakesText() {
				switch ev.Key {
				case myui.KeyRight:
					selectItem(a.gallerySelected + 1)
				case myui.KeyLeft:
					selectItem(a.gallerySelected - 1)
				case myui.KeyDown:
					selectItem(a.gallerySelected + cols)
				case myui.KeyUp:
					selectItem(a.gallerySelected - cols)
				case myui.KeyPageDown:
					setPage(a.galleryPage + 1)
				case myui.KeyPageUp:
					setPage(a.galleryPage - 1)
				case myui.KeyHome:
					selectItem(0)
				case myui.KeyEnd:
					selectItem(len(matches) - 1)
				case myui.KeyEnter:
					target := matches[a.gallerySelected].Index
					st.GalleryOpen = false
					st.JumpTo(target)
				case myui.KeyDelete:
					target := matches[a.gallerySelected].Index
					st.JumpTo(target)
					if ev.Mods&myui.Shift != 0 {
						a.requestPermDeleteCurrent(c)
					} else {
						a.requestTrashCurrent(c)
					}
				case myui.KeyF2:
					target := matches[a.gallerySelected].Index
					st.GalleryOpen = false
					st.JumpTo(target)
					a.openRenameModal()
				}
			}
		})
	if a.effectiveReduceTransparency() || !a.hasOSMaterial {
		if st.BgStyle != app.BgAmbient {
			panel.Background(ColorDarkroomBg)
		}
	}

	panel.Children(func() {
		startIdx := a.galleryPage * galleryPageSize
		if startIdx > len(matches) {
			startIdx = 0
		}
		visible := matches[startIdx:min(startIdx+galleryPageSize, len(matches))]
		curPath := st.Playlist.Current()

		myui.Scroll(c.Key("gallery-scroll-" + strconv.Itoa(a.galleryPage))).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
			myui.Column(c).FillWidth().Padding(16, padX, 20, padX).Gap(gap).Children(func() {
				if len(visible) == 0 {
					myui.Box(c).FillWidth().Padding(48).Center().Children(func() {
						myui.Text(c, tr.CmdNoResults).FontSize(13).TextColor(ColorTextMuted)
					})
					return
				}
				for r := 0; r < len(visible); r += cols {
					rowEnd := min(r+cols, len(visible))
					myui.Row(c.Key("grow-" + strconv.Itoa(startIdx+r))).FillWidth().Gap(gap).Children(func() {
						for i := r; i < rowEnd; i++ {
							m := visible[i]
							absPos := startIdx + i
							isCurrent := platform.EqualPath(m.Path, curPath)
							isSel := absPos == a.gallerySelected

							card := myui.Column(c.Key("gtile-" + strconv.Itoa(m.Index))).
								Grow(1).Basis(0).MinWidth(0).Padding(6).Gap(6).
								Radius(RadiusContainer).Cursor(myui.CursorPointer).
								Tooltip(fmt.Sprintf("#%d · %s", m.Index+1, m.Name)).
								Label(m.Name)
							hov := card.Hovered()
							switch {
							case isCurrent:
								card.Background(ColorAccentSoft).Border(1.5, ColorAccentCyan)
							case isSel || hov:
								card.Background(myui.RGBA(255, 255, 255, 0.08)).Border(1, myui.RGBA(255, 255, 255, 0.20))
							default:
								card.Background(myui.RGBA(255, 255, 255, 0.03)).Border(1, myui.RGBA(255, 255, 255, 0.055))
							}

							if isSel && a.galleryScrollNeed {
								card.ScrollIntoView()
								a.galleryScrollNeed = false
							}

							bmp := a.thumbStore.Bitmap(m.Path)
							drawAlphaGrid := st.Settings.ShowAlphaGrid && bmp != nil && a.thumbHasAlpha(m.Path, a.thumbStore.Image(m.Path))
							card.Children(func() {
								thumbBox := myui.Box(c).FillWidth().Height(tileW * 0.70).Radius(RadiusControl)
								thumbBox.Draw(func(p *myui.Painter, rect myui.Rect) {
									if bmp != nil {
										p.Clip(rect, RadiusControl, func() {
											if drawAlphaGrid {
												a.drawInBoundsAlphaGrid(p, rect)
											}
											p.Image(bmp, rect, myui.Cover)
										})
									} else {
										p.Fill(rect, myui.RGBA(255, 255, 255, 0.05), RadiusControl)
									}
								})
								myui.Row(c).FillWidth().AlignItems(myui.Center).Gap(4).Children(func() {
									myui.Text(c, filepath.Base(m.Name)).
										Grow(1).MinWidth(0).FontSize(11).TextColor(ColorTextPrimary).
										SingleLine().TruncateMiddle()
									if _, _, edited := a.findSessionEdit(m.Path); edited {
										myui.Box(c).Size(6, 6).Radius(3).Background(ColorAccentCyan).Shrink(0)
									}
								})
							})

							if card.Clicked() {
								a.gallerySelected = absPos
								st.GalleryOpen = false
								st.JumpTo(m.Index)
							}
						}
						for pad := rowEnd - r; pad < cols; pad++ {
							myui.Box(c).Grow(1).Basis(0).MinWidth(0)
						}
					})
				}
			})
		})

		// Clean full-width docked pagination bar when folder exceeds 1 page
		if totalPages > 1 {
			pager := myui.Row(c.Key("gallery-pager")).
				FillWidth().Height(36).Padding(0, padX).Gap(6).
				Justify(myui.Center).AlignItems(myui.Center).Shrink(0)
			a.styleDockedChromeBar(pager, true, false)
			pager.Children(func() {
				prevBtn := myui.Box(c.Key("gpage-prev")).Size(26, 26).Center().Label(tr.GalleryPrevPage)
				if a.galleryPage > 0 {
					prevBtn.Cursor(myui.CursorPointer)
					StyleMattePill(prevBtn, RadiusControl, false, prevBtn.Hovered())
				} else {
					prevBtn.Opacity(0.35)
				}
				prevBtn.Children(func() {
					myui.Icon(c, IconChevronLeft).Size(12, 12).TextColor(ColorTextPrimary)
				})
				if a.galleryPage > 0 && prevBtn.Clicked() {
					setPage(a.galleryPage - 1)
				}

				myui.Text(c, fmt.Sprintf(tr.GalleryPageFmt, a.galleryPage+1, totalPages)).
					Padding(0, 8).FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					TextColor(ColorTextSecondary).NoWrap().Shrink(0)

				nextBtn := myui.Box(c.Key("gpage-next")).Size(26, 26).Center().Label(tr.GalleryNextPage)
				if a.galleryPage < totalPages-1 {
					nextBtn.Cursor(myui.CursorPointer)
					StyleMattePill(nextBtn, RadiusControl, false, nextBtn.Hovered())
				} else {
					nextBtn.Opacity(0.35)
				}
				nextBtn.Children(func() {
					myui.Icon(c, IconChevronRight).Size(12, 12).TextColor(ColorTextPrimary)
				})
				if a.galleryPage < totalPages-1 && nextBtn.Clicked() {
					setPage(a.galleryPage + 1)
				}
			})
		}
	})
}

func formatIsAlwaysOpaque(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".jpe", ".jfif",
		".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef":
		return true
	default:
		return false
	}
}

func imageNRGBAHasTransparency(img *image.NRGBA) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 3; x < len(row); x += 4 {
			if row[x] < 255 {
				return true
			}
		}
	}
	return false
}

func (a *AppUI) thumbHasAlpha(path string, img *image.NRGBA) bool {
	if path == "" || formatIsAlwaysOpaque(filepath.Ext(path)) || img == nil {
		return false
	}
	key := platform.PathKey(path)
	if a.thumbAlphaCache == nil {
		a.thumbAlphaCache = make(map[string]thumbAlphaEntry)
	}
	if ent, ok := a.thumbAlphaCache[key]; ok && ent.img == img {
		return ent.hasAlpha
	}
	if len(a.thumbAlphaCache) >= 512 {
		clear(a.thumbAlphaCache)
	}
	hasAlpha := imageNRGBAHasTransparency(img)
	a.thumbAlphaCache[key] = thumbAlphaEntry{img: img, hasAlpha: hasAlpha}
	return hasAlpha
}
