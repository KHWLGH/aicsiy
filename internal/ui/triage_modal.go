package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// triageModalState drives the Fluent 2 quick-triage (快捷分类归档) dialog: up to nine destination
// slots (Settings.TriageFolders), move / copy mode, and undo of the last batch via State.TriageUndo.
type triageModalState struct {
	open     bool
	paths    []string // nil = the current image at execution time
	copyMode bool
	busy     bool
}

var triageSlotKeys = [...]myui.Key{
	myui.Key1, myui.Key2, myui.Key3, myui.Key4, myui.Key5,
	myui.Key6, myui.Key7, myui.Key8, myui.Key9,
}

func triageSlotForKey(key myui.Key) int {
	for i, k := range triageSlotKeys {
		if k == key {
			return i
		}
	}
	return -1
}

func triageEligiblePath(p string) bool {
	return p != "" && !archive.IsVirtualPath(p) && !app.IsTempClipboardPath(p)
}

// openTriageModal opens the quick-triage dialog for paths (nil / empty = the current image).
func (a *AppUI) openTriageModal(paths []string) {
	st := a.State
	if st.Playlist.IsArchive() {
		a.pushToast(a.tr().ToastArchiveReadOnly)
		return
	}
	s := &a.w2b().triage
	var targets []string
	if len(paths) > 0 {
		targets = make([]string, 0, len(paths))
		for _, p := range paths {
			if triageEligiblePath(p) {
				targets = append(targets, p)
			}
		}
		if len(targets) == 0 {
			return
		}
	} else if !triageEligiblePath(st.Playlist.Current()) {
		return
	}
	if st.TriageUndo == nil {
		st.TriageUndo = platform.NewTriageUndoStack(32)
	}
	s.open = true
	s.paths = targets
	a.dismissTransientPopovers()
}

// openTriageModalForPaths is the gallery batch-bar entry point (multi-selection → quick triage).
func (a *AppUI) openTriageModalForPaths(paths []string) {
	a.openTriageModal(paths)
}

// openQuickTriage is the M-shortcut entry point: gallery multi-selection when present,
// all picked images when viewing the Picked filter in Gallery, else the current image.
func (a *AppUI) openQuickTriage() {
	if a.State.GalleryOpen {
		if sel := a.gallerySelectionPaths(); len(sel) > 0 {
			a.openTriageModal(sel)
			return
		}
		if a.State.Playlist.FilterKind() == app.FilterPicked {
			if picks := a.State.PickedPaths(); len(picks) > 0 {
				a.openTriageModal(picks)
				return
			}
		}
	}
	a.openTriageModal(nil)
}

// triageModalOpen reports whether the quick-triage dialog is visible.
func (a *AppUI) triageModalOpen() bool {
	return a.w2b().triage.open
}

func (a *AppUI) closeTriageModal() {
	s := &a.w2b().triage
	s.open = false
	s.paths = nil
}

// triageTargets resolves the files the dialog will act on.
func (a *AppUI) triageTargets() []string {
	s := &a.w2b().triage
	if s.paths != nil {
		return append([]string(nil), s.paths...)
	}
	if cur := a.State.Playlist.Current(); triageEligiblePath(cur) {
		return []string{cur}
	}
	return nil
}

// triageFolder returns the destination bound to 0-based slot (empty when unbound).
func (a *AppUI) triageFolder(slot int) string {
	f := a.State.Settings.TriageFolders
	if slot < 0 || slot >= len(f) {
		return ""
	}
	return f[slot]
}

// assignTriageFolder binds dir to 0-based slot (appending when the slot is beyond the bound list,
// matching Settings normalization which compacts empty slots) and persists settings.json.
func (a *AppUI) assignTriageFolder(slot int, dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" || slot < 0 || slot >= app.MaxTriageFolders {
		return false
	}
	dir = filepath.Clean(dir)
	st := a.State
	folders := append([]string(nil), st.Settings.TriageFolders...)
	for i, f := range folders {
		if platform.EqualPath(f, dir) {
			if i != slot && slot < len(folders) {
				folders[i], folders[slot] = folders[slot], folders[i]
				st.Settings.TriageFolders = folders
				st.PersistSettings()
			}
			return true
		}
	}
	if slot < len(folders) {
		folders[slot] = dir
	} else {
		if len(folders) >= app.MaxTriageFolders {
			return false
		}
		folders = append(folders, dir)
	}
	st.Settings.TriageFolders = folders
	st.PersistSettings()
	return true
}

// clearTriageFolder unbinds 0-based slot and persists settings.json.
func (a *AppUI) clearTriageFolder(slot int) bool {
	st := a.State
	folders := st.Settings.TriageFolders
	if slot < 0 || slot >= len(folders) {
		return false
	}
	next := make([]string, 0, len(folders)-1)
	next = append(next, folders[:slot]...)
	next = append(next, folders[slot+1:]...)
	if len(next) == 0 {
		next = nil
	}
	st.Settings.TriageFolders = next
	st.PersistSettings()
	return true
}

// pickTriageFolder opens the system folder picker and binds the chosen directory to slot.
func (a *AppUI) pickTriageFolder(slot int) {
	if a.State.Host == nil {
		return
	}
	a.State.Host.OpenFolderDialog(func(dir string) {
		if dir != "" {
			a.assignTriageFolder(slot, dir)
		}
	})
}

// triageToSlot moves / copies the targets into slot's folder, or opens the picker for an empty slot.
func (a *AppUI) triageToSlot(slot int) bool {
	dir := a.triageFolder(slot)
	if dir == "" {
		a.pickTriageFolder(slot)
		return false
	}
	return a.triageToFolder(dir)
}

// triageToFolder runs platform.MoveOrCopyToFolder for the dialog targets (asynchronously on desktop hosts).
func (a *AppUI) triageToFolder(dir string) bool {
	st := a.State
	s := &a.w2b().triage
	if s.busy || dir == "" {
		return false
	}
	targets := a.triageTargets()
	if len(targets) == 0 {
		return false
	}
	copyMode := s.copyMode
	if st.Watcher != nil {
		for _, p := range targets {
			st.Watcher.SuppressPath(p, 3*time.Second)
		}
		st.Watcher.MarkDirSynced(3 * time.Second)
	}
	host := st.Host
	if a.shellExtras() == nil || host == nil {
		rec, err := platform.MoveOrCopyToFolder(targets, dir, copyMode)
		a.applyTriageResult(rec, err, copyMode)
		return len(rec.Items) > 0
	}
	s.busy = true
	go func() {
		rec, err := platform.MoveOrCopyToFolder(targets, dir, copyMode)
		host.Update(func() {
			a.w2b().triage.busy = false
			a.applyTriageResult(rec, err, copyMode)
		})
	}()
	return true
}

func (a *AppUI) forgetPathCaches(p string) {
	if a.thumbStore != nil {
		a.thumbStore.Invalidate(p)
	}
	if a.metaStore != nil {
		a.metaStore.Invalidate(p)
	}
	a.invalidateThumbAlpha(p)
}

// applyTriageResult records the batch for undo, prunes moved files from the playlist and posts a toast.
func (a *AppUI) applyTriageResult(rec platform.TriageBatchRecord, err error, copyMode bool) {
	st := a.State
	tr := a.tr()
	if st.TriageUndo == nil {
		st.TriageUndo = platform.NewTriageUndoStack(32)
	}
	if len(rec.Items) > 0 {
		st.TriageUndo.Push(rec)
	}
	if !copyMode {
		for _, it := range rec.Items {
			a.forgetPathCaches(it.SrcPath)
			a.gallerySetSelected(it.SrcPath, false)
			if st.Playlist.IndexOf(it.SrcPath) >= 0 {
				st.RemovePathFromPlaylist(it.SrcPath)
			}
		}
	} else if len(rec.Items) > 0 && !st.Playlist.IsArchive() {
		if cur := st.Playlist.Current(); cur != "" && platform.EqualPath(filepath.Dir(cur), rec.DestDir) {
			a.refreshAfterTriage()
		}
	}
	if n := len(rec.Items); n > 0 {
		name := filepath.Base(rec.DestDir)
		if copyMode {
			a.pushToast(fmt.Sprintf(tr.ToastTriageCopiedFmt, n, name))
		} else {
			a.pushToast(formatPlatformShortcutText(fmt.Sprintf(tr.ToastTriageMovedFmt, n, name)))
		}
	}
	if err != nil {
		a.pushToastError(tr.ToastTriageFailed + err.Error())
	}
	if len(rec.Items) > 0 && err == nil {
		a.closeTriageModal()
	}
}

func (a *AppUI) refreshAfterTriage() {
	st := a.State
	if st.Playlist.IsArchive() {
		return
	}
	if st.Host != nil && a.shellExtras() != nil {
		st.RefreshFolderAsync()
	} else {
		st.RefreshFolder()
	}
}

// undoLastTriage reverts the most recent quick-triage batch (Ctrl+Z inside the dialog).
func (a *AppUI) undoLastTriage() bool {
	st := a.State
	if st.TriageUndo == nil {
		return false
	}
	rec, ok := st.TriageUndo.Pop()
	if !ok {
		return false
	}
	tr := a.tr()
	if st.Watcher != nil {
		for _, it := range rec.Items {
			st.Watcher.SuppressPath(it.SrcPath, 3*time.Second)
		}
		st.Watcher.MarkDirSynced(3 * time.Second)
	}
	err := platform.UndoTriageBatch(rec)
	for _, it := range rec.Items {
		a.forgetPathCaches(it.DstPath)
	}
	if !rec.CopyMode {
		if !st.HasImage() && len(rec.Items) > 0 {
			_ = st.OpenPath(rec.Items[0].SrcPath)
		} else {
			a.refreshAfterTriage()
		}
	} else if cur := st.Playlist.Current(); cur != "" && platform.EqualPath(filepath.Dir(cur), rec.DestDir) {
		a.refreshAfterTriage()
	}
	a.pushToast(fmt.Sprintf(tr.ToastTriageUndoneFmt, len(rec.Items)))
	if err != nil {
		a.pushToastError(tr.ToastTriageFailed + err.Error())
	}
	return true
}

// handleTriageKey routes keys while the dialog is open: 1–9 archive, Ctrl+Z undo, Esc close.
func (a *AppUI) handleTriageKey(key myui.Key, mod myui.Modifiers) bool {
	if !a.triageModalOpen() {
		return false
	}
	switch {
	case key == myui.KeyEscape:
		a.closeTriageModal()
		return true
	case key == myui.KeyZ && mod&(myui.Ctrl|myui.Cmd|myui.Super) != 0:
		a.undoLastTriage()
		return true
	case mod&(myui.Ctrl|myui.Alt|myui.Super) == 0:
		if slot := triageSlotForKey(key); slot >= 0 {
			a.triageToSlot(slot)
			return true
		}
	}
	return false
}

// buildTriageModal renders the centered Fluent 2 quick-triage dialog (call from the root overlay pass).
func (a *AppUI) buildTriageModal(c *myui.Context) {
	if !a.triageModalOpen() {
		return
	}
	st := a.State
	tr := a.tr()
	s := &a.w2b().triage
	winW, _ := c.Size()
	targets := a.triageTargets()
	if len(targets) == 0 && !s.busy {
		a.closeTriageModal()
		return
	}
	summary := ""
	if len(targets) == 1 {
		summary = filepath.Base(targets[0])
	} else {
		summary = fmt.Sprintf(tr.GallerySelectedFmt, len(targets))
	}
	undoAvail := st.TriageUndo != nil && st.TriageUndo.Len() > 0

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("triage-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()
		backdrop.Children(func() {
			panel := myui.Column(c.Key("triage-panel")).
				Width(min(float32(580), max(winW-32, 300))).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(tr.TriageTitle)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.closeTriageModal()
				return
			}
			if undoAvail && (backdrop.OverlayShortcut(myui.Cmd, myui.KeyZ) || backdrop.OverlayShortcut(myui.Ctrl, myui.KeyZ)) {
				a.undoLastTriage()
				return
			}
			for i, k := range triageSlotKeys {
				if backdrop.OverlayShortcut(0, k) {
					a.triageToSlot(i)
					return
				}
			}

			panel.Children(func() {
				myui.Column(c).FillWidth().Padding(18, 20, 12, 20).Gap(5).Children(func() {
					myui.Row(c).FillWidth().Gap(10).AlignItems(myui.Center).Children(func() {
						myui.Text(c, tr.TriageTitle).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
						myui.Text(c.Key("triage-summary"), summary).
							Grow(1).MinWidth(0).FontSize(11.5).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
						a.buildTriageModeSegment(c)
					})
					myui.Text(c, formatPlatformShortcutText(tr.TriageHint)).FontSize(11.5).LineHeight(1.35).TextColor(ColorTextSecondary)
				})

				myui.Column(c.Key("triage-grid")).FillWidth().Padding(2, 20, 16, 20).Gap(8).Children(func() {
					for row := 0; row < 3; row++ {
						myui.Row(c).FillWidth().Gap(8).Children(func() {
							for col := 0; col < 3; col++ {
								a.buildTriageSlot(c, row*3+col)
							}
						})
					}
				})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				myui.Row(c.Key("triage-footer")).FillWidth().MinHeight(50).Padding(10, 18).Gap(8).
					AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
					undoBtn := studioDialogBtn(c, "triage-undo", formatPlatformShortcutText(tr.TriageUndoBtn), "", dialogBtnSecondary)
					if !undoAvail {
						undoBtn.Opacity(0.45)
					}
					if undoAvail && undoBtn.Clicked() {
						a.undoLastTriage()
					}
					myui.Spacer(c)
					if studioDialogBtn(c, "triage-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
						a.closeTriageModal()
					}
				})
			})
		})
	})
}

func (a *AppUI) buildTriageModeSegment(c *myui.Context) {
	tr := a.tr()
	s := &a.w2b().triage
	track := myui.Row(c.Key("triage-mode-track")).
		Height(26).Padding(2).Gap(2).Shrink(0).AlignItems(myui.Center).
		Radius(RadiusControl).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
	track.Children(func() {
		for _, copyMode := range []bool{false, true} {
			copyMode := copyMode
			label := tr.TriageMoveMode
			key := "triage-mode-move"
			if copyMode {
				label = tr.TriageCopyMode
				key = "triage-mode-copy"
			}
			act := s.copyMode == copyMode
			btn := myui.Box(c.Key(key)).Height(20).Padding(0, 10).Center().
				Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(label)
			if act {
				btn.Background(ColorSegmentedThumbBg)
			} else if btn.Hovered() {
				btn.Background(ColorChromeHoverBg)
			}
			fg := ColorTextMuted
			weight := 500
			if act {
				fg = ColorTextPrimary
				weight = 600
			}
			btn.Children(func() {
				myui.Text(c, label).FontSize(11.5).FontWeight(weight).TextColor(fg).NoWrap()
			})
			if btn.Clicked() {
				s.copyMode = copyMode
			}
		}
	})
}

func (a *AppUI) buildTriageSlot(c *myui.Context, slot int) {
	tr := a.tr()
	dir := a.triageFolder(slot)
	num := strconv.Itoa(slot + 1)
	label := num + " · " + tr.TriageEmptySlot
	if dir != "" {
		label = num + " · " + filepath.Base(dir)
	}
	card := myui.Row(c.Key("triage-slot-"+num)).
		Grow(1).Basis(0).MinWidth(0).Height(60).Padding(9, 8, 9, 10).Gap(9).
		AlignItems(myui.Center).Radius(RadiusContainer).Cursor(myui.CursorPointer).
		Transition(myui.ElementTransition{Duration: 90 * time.Millisecond, Colors: true}).
		Tooltip(func() string {
			if dir == "" {
				return tr.TriagePickFolder
			}
			return dir
		}()).
		Label(label)
	hov := card.Hovered()
	switch {
	case dir == "" && hov:
		card.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
	case dir == "":
		card.Background(myui.Transparent).Border(1, ColorControlBorder)
	case hov:
		card.Background(ColorSurfaceCardHover).Border(1, ColorAccentBorder)
	default:
		card.Background(ColorSettingsCardBg).Border(1, ColorSettingsCardBorder)
	}
	card.Children(func() {
		badge := myui.Box(c).Size(22, 22).Radius(RadiusSubControl).Center().Shrink(0)
		if dir != "" {
			badge.Background(ColorAccentBtnBg)
		} else {
			badge.Background(ColorControlFillBg)
		}
		badge.Children(func() {
			fg := ColorTextMuted
			if dir != "" {
				fg = ColorAccentText
			}
			myui.Text(c, num).FontSize(11.5).Font(FontMono).FontWeight(700).TextColor(fg).NoWrap()
		})
		myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if dir == "" {
				myui.Text(c, tr.TriageEmptySlot).FontSize(12).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
				return
			}
			myui.Text(c, filepath.Base(dir)).FontSize(12.5).FontWeight(500).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
			myui.Text(c, dir).FontSize(10.5).TextColor(ColorTextMuted).SingleLine().TruncateMiddle()
		})
		if dir != "" && hov {
			re := myui.Box(c.Key("triage-slot-pick-"+num)).Size(22, 22).Center().Shrink(0).
				Radius(RadiusSubControl).Cursor(myui.CursorPointer).
				Tooltip(tr.TriageAssignFolder).Label(tr.TriageAssignFolder + " " + num)
			StyleSubtleBtn(re, RadiusSubControl, false, re.Hovered())
			re.Children(func() {
				myui.Icon(c, IconFolder).Size(11, 11).TextColor(ColorTextSecondary)
			})
			if re.Clicked() {
				a.pickTriageFolder(slot)
			}
			clr := myui.Box(c.Key("triage-slot-clear-"+num)).Size(22, 22).Center().Shrink(0).
				Radius(RadiusSubControl).Cursor(myui.CursorPointer).
				Tooltip(tr.TriageClearSlot).Label(tr.TriageClearSlot + " " + num)
			StyleSubtleBtn(clr, RadiusSubControl, false, clr.Hovered())
			clr.Children(func() {
				myui.Icon(c, IconWinClose).Size(8.5, 8.5).TextColor(ColorTextSecondary)
			})
			if clr.Clicked() {
				a.clearTriageFolder(slot)
			}
		}
	})
	if card.Clicked() {
		a.triageToSlot(slot)
	}
}
