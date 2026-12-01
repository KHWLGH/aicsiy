package ui

import (
	"fmt"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
)

type paletteEntry struct {
	id       string
	title    string
	subtitle string
	shortcut string
	isFile   bool
	active   bool
	run      func(c *myui.Context)
}

// buildCommandPalette renders the Raycast-inspired floating command palette (Ctrl+K):
// outer shell uses ModalGlass, inner rows use calm standard matte surfaces.
func (a *AppUI) buildCommandPalette(c *myui.Context) {
	st := a.State
	entries := a.buildPaletteEntries()

	if a.paletteSelected >= len(entries) {
		a.paletteSelected = max(len(entries)-1, 0)
	}
	if a.paletteSelected < 0 {
		a.paletteSelected = 0
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("cmd-palette-backdrop")).
			Absolute().Fill().
			AlignItems(myui.Center).
			Padding(88, 24, 24, 24).
			Background(myui.RGBA(8, 9, 12, 0.48)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("cmd-palette-panel")).
				Width(520).MaxHeight(405).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label("Command Palette").
				ObserveInput(func(ev myui.InputEvent) {
					if ev.Kind == myui.InputKeyDown && len(entries) > 0 {
						switch ev.Key {
						case myui.KeyDown:
							a.paletteSelected = (a.paletteSelected + 1) % len(entries)
						case myui.KeyUp:
							a.paletteSelected = (a.paletteSelected - 1 + len(entries)) % len(entries)
						}
					}
				})
			a.styleFloatingMenuPanel(panel, 18)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || backdrop.OverlayShortcut(myui.Cmd, myui.KeyK) || panel.PressedOutside() {
				st.PaletteOpen = false
				a.paletteQuery = ""
				a.paletteSelected = 0
				return
			}
			if backdrop.OverlayShortcut(myui.Cmd, myui.KeyComma) {
				st.PaletteOpen = false
				a.paletteQuery = ""
				a.paletteSelected = 0
				st.SettingsOpen = true
				return
			}

			panel.Children(func() {
				myui.Row(c.Key("cmd-search-row")).
					FillWidth().Height(48).Padding(0, 14).Gap(10).
					AlignItems(myui.Center).
					Children(func() {
						myui.Icon(c, IconSearch).Size(15, 15).TextColor(ColorTextMuted)
						inp := myui.TextInput(c.Key("cmd-search-input"), &a.paletteQuery).
							Grow(1).AutoFocus().
							Background(myui.Transparent).
							Border(0, myui.Transparent).
							FocusRingColor(myui.Transparent).
							Placeholder(a.tr().CmdSearchPlaceholder).
							Label(a.tr().HintCommands)
						if inp.Submitted() && len(entries) > 0 && a.paletteSelected < len(entries) {
							act := entries[a.paletteSelected].run
							st.PaletteOpen = false
							a.paletteQuery = ""
							a.paletteSelected = 0
							if act != nil {
								act(c)
							}
						}
						myui.Box(c).Padding(2, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
							myui.Text(c, "Esc").FontSize(10.5).Font("monospace").TextColor(ColorTextMuted).SingleLine()
						})
					})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline)

				myui.Scroll(c.Key("cmd-results-scroll")).Grow(1).FillWidth().Shrink(1).MinHeight(0).Children(func() {
					myui.Column(c).FillWidth().Padding(8).Gap(2).Children(func() {
						if len(entries) == 0 {
							myui.Box(c).FillWidth().Padding(20).Center().Children(func() {
								myui.Text(c, a.tr().CmdNoResults).FontSize(12.5).TextColor(ColorTextMuted)
							})
							return
						}

						for i, item := range entries {
							i, item := i, item
							selected := i == a.paletteSelected
							row := myui.Row(c.Key("pal-" + item.id)).
								FillWidth().Height(36).Padding(0, 10).Gap(10).
								AlignItems(myui.Center).Radius(8).
								Cursor(myui.CursorPointer).
								Label(item.title)

							if selected {
								row.Background(ColorPillActive)
							} else if row.Hovered() {
								row.Background(ColorPillHover)
							}

							row.Children(func() {
								if item.isFile {
									dotCol := ColorTextMuted
									if item.active {
										dotCol = ColorAccentCyan
									}
									myui.Box(c).Size(6, 6).Radius(3).Background(dotCol)
								}
								myui.Text(c, item.title).Grow(1).MinWidth(0).FontSize(12.5).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
								if item.subtitle != "" {
									myui.Text(c, item.subtitle).FontSize(11).Font("monospace").TextColor(ColorTextMuted).NoWrap().Shrink(0)
								}
								if item.shortcut != "" {
									myui.Box(c).Padding(2, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).Children(func() {
										myui.Text(c, item.shortcut).FontSize(10.5).Font("monospace").TextColor(ColorTextSecondary).NoWrap().Shrink(0)
									})
								}
							})

							if row.Clicked() {
								st.PaletteOpen = false
								a.paletteQuery = ""
								a.paletteSelected = 0
								if item.run != nil {
									item.run(c)
								}
							}
						}
					})
				})
			})
		})
	})
}

func (a *AppUI) buildPaletteEntries() []paletteEntry {
	st := a.State
	tr := a.tr()
	q := strings.ToLower(strings.TrimSpace(a.paletteQuery))

	allCmds := []paletteEntry{
		{
			id: "cmd-settings", title: tr.MenuSettings, shortcut: cmdKeySymbol() + ",",
			run: func(_ *myui.Context) { st.SettingsOpen = true },
		},
		{
			id: "cmd-open", title: tr.CmdOpenImage, shortcut: cmdKeySymbol() + "O",
			run: func(_ *myui.Context) { a.openFilePicker() },
		},
		{
			id: "cmd-open-newwin", title: tr.MenuOpenInNewWin, shortcut: cmdKeySymbol() + "Shift+O",
			run: func(c *myui.Context) { a.openFilePickerInNewWindow(c) },
		},
		{
			id: "cmd-openfolder", title: tr.CmdOpenFolder,
			run: func(_ *myui.Context) { a.openFolderPicker() },
		},
		{
			id: "cmd-newwin", title: tr.CmdNewWindow, shortcut: cmdKeySymbol() + "N",
			run: func(c *myui.Context) { a.openNewWindow(c) },
		},
		{
			id: "cmd-paste", title: tr.CmdPasteImage, shortcut: cmdKeySymbol() + "V",
			run: func(c *myui.Context) { a.pasteFromClipboard(c) },
		},
		{
			id: "cmd-edit", title: tr.CmdToggleEdit, shortcut: "E",
			run: func(_ *myui.Context) {
				if a.isEditingMode() {
					a.requestFinishEditing()
				} else {
					st.ToggleQuickEdit()
				}
			},
		},
		{
			id: "cmd-pure", title: tr.CmdTogglePure, shortcut: "Tab",
			run: func(_ *myui.Context) { st.TogglePureCanvas() },
		},
		{
			id: "cmd-info", title: tr.CmdToggleInspector, shortcut: "I",
			run: func(_ *myui.Context) { st.ToggleSidebar() },
		},
		{
			id: "cmd-pin", title: tr.CmdTogglePin, shortcut: "P",
			run: func(c *myui.Context) {
				st.TogglePin()
				if st.Pinned {
					c.Toast(tr.ToastPinned)
				} else {
					c.Toast(tr.ToastUnpinned)
				}
			},
		},
		{
			id: "cmd-fit", title: tr.CmdFitStage, shortcut: "0",
			run: func(_ *myui.Context) { st.Viewport.Fit() },
		},
		{
			id: "cmd-rot-cw", title: tr.CmdRotateCW, shortcut: "R",
			run: func(_ *myui.Context) {
				if !st.HasImage() {
					return
				}
				if a.isEditingMode() {
					a.commitPendingText()
					a.recordEditSnapshot()
				}
				a.rotateCW()
			},
		},
		{
			id: "cmd-rot-ccw", title: tr.CmdRotateCCW, shortcut: "Shift+R",
			run: func(_ *myui.Context) {
				if !st.HasImage() {
					return
				}
				if a.isEditingMode() {
					a.commitPendingText()
					a.recordEditSnapshot()
				}
				a.rotateCCW()
			},
		},
		{
			id: "cmd-pix", title: tr.CmdTogglePixel, shortcut: "Z",
			run: func(c *myui.Context) {
				st.Viewport.Pixelated = !st.Viewport.Pixelated
				st.Settings.Pixelated = st.Viewport.Pixelated
				st.PersistSettings()
				if st.Viewport.Pixelated {
					c.Toast(tr.ToastPixelOn)
				} else {
					c.Toast(tr.ToastPixelOff)
				}
			},
		},
		{
			id: "cmd-bg", title: tr.CmdCycleBg, shortcut: "B",
			run: func(c *myui.Context) {
				st.CycleBgStyle()
				c.Toast(fmt.Sprintf(tr.ToastBackdropFmt, a.bgLabel(st.BgStyle)))
			},
		},
		{
			id: "cmd-copy", title: tr.CmdCopyImage, shortcut: cmdKeySymbol() + "C",
			run: func(c *myui.Context) { a.copyEditedToClipboard(c) },
		},
		{
			id: "cmd-copy-recipe", title: tr.CopyRecipeBtn, shortcut: cmdKeySymbol() + "Shift+C",
			run: func(c *myui.Context) { a.copyColorRecipe(c) },
		},
		{
			id: "cmd-paste-recipe", title: tr.PasteRecipeBtn, shortcut: cmdKeySymbol() + "Shift+V",
			run: func(c *myui.Context) { a.pasteColorRecipe(c) },
		},
		{
			id: "cmd-auto-enhance", title: tr.HistoryAutoEnhance,
			run: func(c *myui.Context) {
				if st.HasImage() {
					if !a.isEditingMode() {
						st.EnterQuickEdit(false)
					}
					a.toggleAutoEnhance(c)
				}
			},
		},
		{
			id: "cmd-save", title: tr.CmdSaveCopy, shortcut: cmdKeySymbol() + "S",
			run: func(c *myui.Context) {
				if a.onSaveShortcut != nil {
					a.onSaveShortcut(c)
				}
			},
		},
		{
			id: "cmd-copypath", title: tr.CmdCopyPath,
			run: func(c *myui.Context) {
				if p := st.Playlist.Current(); p != "" {
					c.WriteClipboard(p)
					c.Toast(tr.ToastCopiedPath)
				}
			},
		},
		{
			id: "cmd-reveal", title: tr.CmdShowInFolder,
			run: func(_ *myui.Context) {
				if p := st.Playlist.Current(); p != "" && st.Host != nil {
					st.Host.ShowInFolder(p)
				}
			},
		},
		{
			id: "cmd-closeimg", title: tr.CmdCloseImage,
			run: func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.CloseImage() }) },
		},
		{
			id: "cmd-trash", title: tr.CmdTrashFile, shortcut: "Del",
			run: func(c *myui.Context) { a.trashCurrentImage(c) },
		},
		{
			id: "cmd-lang", title: tr.CmdSwitchLang, subtitle: st.Lang.DisplayName(),
			run: func(c *myui.Context) {
				st.ToggleLang()
				c.Toast(a.tr().ToastLangSwitched)
			},
		},
	}

	out := make([]paletteEntry, 0, 32)
	matches := st.Playlist.Filter(q)
	if q != "" {
		for _, m := range matches {
			m := m
			out = append(out, paletteEntry{
				id:       fmt.Sprintf("file-%d", m.Index),
				title:    m.Name,
				subtitle: fmt.Sprintf("#%d", m.Index+1),
				isFile:   true,
				active:   m.Index == st.Playlist.Index(),
				run:      func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.JumpTo(m.Index) }) },
			})
			if len(out) >= 16 {
				break
			}
		}
	}

	for _, cmd := range allCmds {
		if q == "" || strings.Contains(strings.ToLower(cmd.title), q) {
			out = append(out, cmd)
		}
	}

	if q == "" && len(matches) > 1 {
		for _, m := range matches {
			m := m
			out = append(out, paletteEntry{
				id:       fmt.Sprintf("file-%d", m.Index),
				title:    m.Name,
				subtitle: fmt.Sprintf("#%d", m.Index+1),
				isFile:   true,
				active:   m.Index == st.Playlist.Index(),
				run:      func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.JumpTo(m.Index) }) },
			})
			if len(out) >= 32 {
				break
			}
		}
	}

	return out
}
