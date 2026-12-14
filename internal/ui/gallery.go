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

func (a *AppUI) ToggleGallery() {
	a.guardUnsavedBeforeSwitch(a.toggleGallery)
}

func (a *AppUI) toggleGallery() {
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

// buildTopBarGalleryLeft renders Gallery search and match count inside the left zone of the 44px top bar.
func (a *AppUI) buildTopBarGalleryLeft(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State
	prevQuery := a.galleryQuery
	matches := st.Playlist.Filter(a.galleryQuery)

	myui.Box(c).Padding(2, 7).Radius(RadiusControl).Background(ColorControlFillBg).Border(1, ColorControlBorder).Shrink(0).Children(func() {
		myui.Text(c, fmt.Sprintf(tr.GalleryCountFmt, len(matches))).
			FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
	})

	searchMaxW := float32(210)
	if winW < 820 {
		searchMaxW = 136
	}
	searchBox := myui.Row(c.Key("gallery-search-box")).
		Grow(1).MinWidth(80).MaxWidth(searchMaxW).Height(26).Padding(0, 8).Gap(6).
		AlignItems(myui.Center).Radius(RadiusControl).
		Background(myui.RGBA(255, 255, 255, 0.05)).Border(1, ColorControlBorder)
	searchFocused := false
	searchBox.Children(func() {
		myui.Icon(c, IconSearch).Size(12, 12).TextColor(ColorTextMuted).Shrink(0)
		inp := myui.TextInputBase(c.Key("gallery-search-inp"), &a.galleryQuery).
			Grow(1).MinWidth(0).FontSize(11.5).Padding(0).
			Background(myui.Transparent).Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
			Placeholder(tr.GallerySearchHint).Label(tr.GallerySearchHint)
		searchFocused = inp.Focused()
		if inp.Submitted() && len(matches) > 0 {
			sel := max(min(a.gallerySelected, len(matches)-1), 0)
			target := matches[sel].Index
			st.GalleryOpen = false
			st.JumpTo(target)
		}
		if a.galleryQuery != "" {
			clr := myui.Box(c.Key("gallery-search-clr")).
				Size(18, 18).Radius(RadiusSubControl).Center().Shrink(0).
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
	if searchFocused {
		searchBox.Border(1, ColorAccentBorder)
	}
	if a.galleryQuery != prevQuery {
		a.galleryPage = 0
		a.gallerySelected = 0
	}
}

// buildTopBarGalleryRight renders compact sort controls inside the right zone of the 44px top bar.
func (a *AppUI) buildTopBarGalleryRight(c *myui.Context, winW float32, tr *i18n.Strings) {
	st := a.State

	if winW >= 980 {
		sortModes := []struct {
			mode  app.SortMode
			label string
		}{
			{app.SortByName, tr.SortByName},
			{app.SortByModTime, tr.SortByModTime},
			{app.SortBySize, tr.SortBySize},
			{app.SortByType, tr.SortByType},
		}
		track := myui.Row(c.Key("gallery-sort-track")).
			Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
			Radius(RadiusControl).Background(myui.RGBA(255, 255, 255, 0.042)).Border(1, ColorControlBorder)
		track.Children(func() {
			for _, sm := range sortModes {
				sm := sm
				act := st.Settings.SortMode == sm.mode
				btn := myui.Box(c.Key("gsort-"+strconv.Itoa(int(sm.mode)))).
					Height(20).Padding(0, 7).Center().Cursor(myui.CursorPointer).Label(sm.label)
				btn.Radius(RadiusSubControl)
				if act {
					btn.Background(ColorActiveNeutralBg)
				} else if btn.Hovered() {
					btn.Background(ColorChromeHoverBg)
				}
				fg := ColorTextMuted
				weight := 500
				if act {
					fg = ColorTextPrimary
					weight = 600
				} else if btn.Hovered() {
					fg = ColorTextPrimary
				}
				btn.Children(func() {
					myui.Text(c, sm.label).FontSize(11).FontWeight(weight).TextColor(fg).NoWrap()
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
			Size(26, 26).Center().Cursor(myui.CursorPointer).
			Tooltip(tr.SortAsc + " / " + tr.SortDesc).Label(dirLbl)
		StyleSubtleBtn(dirBtn, RadiusControl, false, dirBtn.Hovered())
		dirBtn.Children(func() {
			myui.Text(c, dirLbl).FontSize(11.5).Font(FontMono).Bold().TextColor(ColorTextPrimary)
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
			Height(26).Padding(0, 8).Gap(4).AlignItems(myui.Center).Shrink(0).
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

	panel := myui.Box(c.Key("gallery-panel")).
		Fill().Padding(topBarHeight, 0, 0, 0).
		Label(tr.GalleryTitle).
		ObserveInput(func(ev myui.InputEvent) {
			if a.confirmDeleteOpen || a.renameOpen || a.archivePwdOpen || a.savePrompt != savePromptNone || len(a.pendingOpenPaths) > 0 || st.SettingsOpen || st.PaletteOpen {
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
	if a.effectiveReduceTransparency() {
		panel.Background(ColorDarkroomBg)
	}

	panel.Children(func() {
		startIdx := a.galleryPage * galleryPageSize
		if startIdx > len(matches) {
			startIdx = 0
		}
		visible := matches[startIdx:min(startIdx+galleryPageSize, len(matches))]
		curPath := st.Playlist.Current()

		bottomPad := float32(20)
		if totalPages > 1 {
			bottomPad = bottomBarHeight + 20
		}
		myui.Scroll(c.Key("gallery-scroll-" + strconv.Itoa(a.galleryPage))).Fill().Clip().Children(func() {
			myui.Column(c).FillWidth().Padding(14, padX, bottomPad, padX).Gap(gap).Children(func() {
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
								card.Background(myui.RGBA(255, 255, 255, 0.05)).
									Border(1.5, ColorAccentCyan)
							case isSel || hov:
								card.Background(myui.RGBA(255, 255, 255, 0.08)).
									Border(1, myui.RGBA(255, 255, 255, 0.16))
							default:
								card.Background(ColorSettingsCardBg).
									Border(1, myui.Transparent)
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

		// Clean full-width docked pagination bar floating over the bottom edge of the gallery scroll
		if totalPages > 1 {
			pager := myui.Row(c.Key("gallery-pager")).
				Absolute().Bottom(0).Left(0).Right(0).
				Height(bottomBarHeight).Padding(0, padX).Gap(6).
				Justify(myui.Center).AlignItems(myui.Center)
			a.styleScrollChromeBar(pager)
			pager.Children(func() {
				prevBtn := myui.Box(c.Key("gpage-prev")).Size(28, 28).Center().Label(tr.GalleryPrevPage)
				if a.galleryPage > 0 {
					prevBtn.Cursor(myui.CursorPointer)
					StyleMattePill(prevBtn, RadiusControl, false, prevBtn.Hovered())
				} else {
					prevBtn.Opacity(0.35)
				}
				prevBtn.Children(func() {
					myui.Icon(c, IconChevronLeft).Size(12.5, 12.5).TextColor(ColorTextPrimary)
				})
				if a.galleryPage > 0 && prevBtn.Clicked() {
					setPage(a.galleryPage - 1)
				}

				myui.Text(c, fmt.Sprintf(tr.GalleryPageFmt, a.galleryPage+1, totalPages)).
					Padding(0, 8).FontSize(11.5).Font(FontMono).FontFeatures("tnum").
					TextColor(ColorTextSecondary).NoWrap().Shrink(0)

				nextBtn := myui.Box(c.Key("gpage-next")).Size(28, 28).Center().Label(tr.GalleryNextPage)
				if a.galleryPage < totalPages-1 {
					nextBtn.Cursor(myui.CursorPointer)
					StyleMattePill(nextBtn, RadiusControl, false, nextBtn.Hovered())
				} else {
					nextBtn.Opacity(0.35)
				}
				nextBtn.Children(func() {
					myui.Icon(c, IconChevronRight).Size(12.5, 12.5).TextColor(ColorTextPrimary)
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
