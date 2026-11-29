package ui

import (
	"fmt"
	"strings"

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

// buildCommandPalette renders the Raycast-inspired floating Liquid Glass command palette (Ctrl+K)
// built on MyGo ui.Overlay + Modal backdrop for rapid actions & fuzzy folder image jump.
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
				Width(520).MaxHeight(420).
				Radius(16).Clip().
				Material(ModalGlass()).
				Border(1, ColorPillBorderHi).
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

			// Keyboard navigation inside modal overlay
			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				st.PaletteOpen = false
				a.paletteQuery = ""
				a.paletteSelected = 0
				return
			}

			panel.Children(func() {
				// Search input header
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
							Placeholder("Jump to image or run command...").
							Label("Command search")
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

				// Results list
				myui.Scroll(c.Key("cmd-results-scroll")).Grow(1).FillWidth().Shrink(1).Children(func() {
					myui.Column(c).FillWidth().Padding(8, 8, 12, 8).Gap(2).Children(func() {
						if len(entries) == 0 {
							myui.Box(c).FillWidth().Padding(20).Center().Children(func() {
								myui.Text(c, "No matching commands or images").FontSize(12.5).TextColor(ColorTextMuted)
							})
							return
						}

						for i, item := range entries {
							i, item := i, item
							selected := i == a.paletteSelected
							row := myui.Row(c.Key("pal-"+item.id)).
								FillWidth().Height(36).Padding(0, 10).Gap(10).
								AlignItems(myui.Center).Radius(8).
								Cursor(myui.CursorPointer).
								Label(item.title)

							if selected {
								row.Background(ColorAccentSoft).Border(1, myui.RGBA(56, 189, 248, 0.35))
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
								myui.Text(c, item.title).Grow(1).FontSize(12.5).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
								if item.subtitle != "" {
									myui.Text(c, item.subtitle).FontSize(11).Font("monospace").TextColor(ColorTextMuted).SingleLine()
								}
								if item.shortcut != "" {
									myui.Box(c).Padding(2, 6).Radius(5).Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Children(func() {
										myui.Text(c, item.shortcut).FontSize(10.5).Font("monospace").TextColor(ColorTextSecondary).SingleLine()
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
	q := strings.ToLower(strings.TrimSpace(a.paletteQuery))

	allCmds := []paletteEntry{
		{
			id: "cmd-open", title: "Open Image...", shortcut: cmdKeySymbol() + "O",
			run: func(_ *myui.Context) { a.openFilePicker() },
		},
		{
			id: "cmd-edit", title: "Toggle Quick Edit Mode", shortcut: "E",
			run: func(_ *myui.Context) { st.ToggleQuickEdit() },
		},
		{
			id: "cmd-pure", title: "Toggle Pure Canvas (All I Can See Is You)", shortcut: "Tab",
			run: func(_ *myui.Context) { st.TogglePureCanvas() },
		},
		{
			id: "cmd-info", title: "Toggle Inspector Sidebar", shortcut: "I",
			run: func(_ *myui.Context) { st.ToggleSidebar() },
		},
		{
			id: "cmd-pin", title: "Toggle Pin Always On Top", shortcut: "P",
			run: func(_ *myui.Context) { st.TogglePin() },
		},
		{
			id: "cmd-fit", title: "Fit to Safe Stage", shortcut: "0",
			run: func(_ *myui.Context) { st.Viewport.Fit() },
		},
		{
			id: "cmd-rot", title: "Rotate 90° Clockwise", shortcut: "R",
			run: func(_ *myui.Context) { st.Viewport.RotateCW() },
		},
		{
			id: "cmd-pix", title: "Toggle Pixelated Crisp Zoom", shortcut: "Z",
			run: func(c *myui.Context) {
				st.Viewport.Pixelated = !st.Viewport.Pixelated
				if st.Viewport.Pixelated {
					c.Toast("Pixelated crisp zoom ON")
				} else {
					c.Toast("Smooth zoom ON")
				}
			},
		},
		{
			id: "cmd-bg", title: "Cycle Darkroom Backdrop (Charcoal / Black / Checkerboard)", shortcut: "B",
			run: func(_ *myui.Context) { st.CycleBgStyle() },
		},
		{
			id: "cmd-copy", title: "Copy Edited Image to Clipboard", shortcut: cmdKeySymbol() + "C",
			run: func(c *myui.Context) { a.copyEditedToClipboard(c) },
		},
		{
			id: "cmd-save", title: "Save Edited Copy...", shortcut: cmdKeySymbol() + "S",
			run: func(c *myui.Context) { a.saveEditedCopy(c) },
		},
		{
			id: "cmd-copypath", title: "Copy Current File Path",
			run: func(c *myui.Context) {
				if p := st.Playlist.Current(); p != "" {
					c.WriteClipboard(p)
					c.Toast("Copied file path")
				}
			},
		},
	}

	out := make([]paletteEntry, 0, 32)
	// When query is non-empty, prioritize matching folder images right at the top for instant jump!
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
				run:      func(_ *myui.Context) { st.JumpTo(m.Index) },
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
				run:      func(_ *myui.Context) { st.JumpTo(m.Index) },
			})
			if len(out) >= 32 {
				break
			}
		}
	}

	return out
}
