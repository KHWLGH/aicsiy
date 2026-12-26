package app

import (
	"runtime"
	"strings"
	"sync"

	myui "github.com/egoist/mygo/ui"
)

// ShortcutID uniquely identifies a customizable keyboard action across aicsiy.
type ShortcutID string

const (
	// Group 1: Viewing & Stage
	ShortcutPrevImage      ShortcutID = "prev_image"
	ShortcutNextImage      ShortcutID = "next_image"
	ShortcutFitStage       ShortcutID = "fit_stage"
	ShortcutActualSize     ShortcutID = "actual_size"
	ShortcutFitWidth       ShortcutID = "fit_width"
	ShortcutLockZoom       ShortcutID = "lock_zoom"
	ShortcutAlphaGridMode  ShortcutID = "alpha_grid_mode"
	ShortcutZoomIn         ShortcutID = "zoom_in"
	ShortcutZoomOut        ShortcutID = "zoom_out"
	ShortcutPureCanvas     ShortcutID = "pure_canvas"
	ShortcutFullscreen     ShortcutID = "fullscreen"
	ShortcutInspector      ShortcutID = "inspector"
	ShortcutFilmstrip      ShortcutID = "filmstrip"
	ShortcutPin            ShortcutID = "pin"
	ShortcutPixelZoom      ShortcutID = "pixel_zoom"
	ShortcutCycleBackdrop  ShortcutID = "cycle_backdrop"
	ShortcutTrashFile      ShortcutID = "trash_file"
	ShortcutPermDelete     ShortcutID = "perm_delete"
	ShortcutGallery        ShortcutID = "gallery"
	ShortcutDualCompare    ShortcutID = "dual_compare"
	ShortcutCompareFocus   ShortcutID = "compare_focus"
	ShortcutCompareSwap    ShortcutID = "compare_swap"
	ShortcutCompareLayout  ShortcutID = "compare_layout"
	ShortcutCompareSync    ShortcutID = "compare_sync"
	ShortcutSlideshow      ShortcutID = "slideshow"
	ShortcutRenameFile     ShortcutID = "rename_file"
	ShortcutRefresh        ShortcutID = "refresh"
	ShortcutTogglePlay     ShortcutID = "toggle_play"
	ShortcutPrevFrame      ShortcutID = "prev_frame"
	ShortcutNextFrame      ShortcutID = "next_frame"
	ShortcutPixelInspector ShortcutID = "pixel_inspector"
	ShortcutQuickTriage    ShortcutID = "quick_triage"
	ShortcutToggleDualPage ShortcutID = "toggle_dual_page"
	ShortcutCompareDiff    ShortcutID = "compare_diff"
	ShortcutCullPick       ShortcutID = "cull_pick"
	ShortcutCullReject     ShortcutID = "cull_reject"
	ShortcutCullClear      ShortcutID = "cull_clear"
	ShortcutCullRate0      ShortcutID = "cull_rate_0"
	ShortcutCullRate1      ShortcutID = "cull_rate_1"
	ShortcutCullRate2      ShortcutID = "cull_rate_2"
	ShortcutCullRate3      ShortcutID = "cull_rate_3"
	ShortcutCullRate4      ShortcutID = "cull_rate_4"
	ShortcutCullRate5      ShortcutID = "cull_rate_5"

	// Group 2: Quick Edit & Annotate
	ShortcutQuickEdit    ShortcutID = "quick_edit"
	ShortcutCropTab      ShortcutID = "crop_tab"
	ShortcutAnnotateTab  ShortcutID = "annotate_tab"
	ShortcutHoldOriginal ShortcutID = "hold_original"
	ShortcutClipWarn     ShortcutID = "clip_warn"
	ShortcutSwapAspect   ShortcutID = "swap_aspect"
	ShortcutCycleGrid    ShortcutID = "cycle_grid"
	ShortcutRotateCW     ShortcutID = "rotate_cw"
	ShortcutRotateCCW    ShortcutID = "rotate_ccw"
	ShortcutFlipH        ShortcutID = "flip_h"
	ShortcutFlipV        ShortcutID = "flip_v"
	ShortcutCopyRecipe   ShortcutID = "copy_recipe"
	ShortcutPasteRecipe  ShortcutID = "paste_recipe"

	// Group 2b: Dedicated Annotation Tools (ScopeAnnotate)
	ShortcutAnnSelect    ShortcutID = "ann_tool_select"
	ShortcutAnnArrow     ShortcutID = "ann_tool_arrow"
	ShortcutAnnLine      ShortcutID = "ann_tool_line"
	ShortcutAnnRect      ShortcutID = "ann_tool_rect"
	ShortcutAnnEllipse   ShortcutID = "ann_tool_ellipse"
	ShortcutAnnPen       ShortcutID = "ann_tool_pen"
	ShortcutAnnMarker    ShortcutID = "ann_tool_marker"
	ShortcutAnnStep      ShortcutID = "ann_tool_step"
	ShortcutAnnText      ShortcutID = "ann_tool_text"
	ShortcutAnnMosaic    ShortcutID = "ann_tool_mosaic"
	ShortcutAnnEraser    ShortcutID = "ann_tool_eraser"
	ShortcutAnnSpotlight ShortcutID = "ann_tool_spotlight"

	// Group 3: File & System
	ShortcutOpenImage      ShortcutID = "open_image"
	ShortcutOpenNewWin     ShortcutID = "open_new_win"
	ShortcutNewWindow      ShortcutID = "new_window"
	ShortcutCloseWindow    ShortcutID = "close_window"
	ShortcutSave           ShortcutID = "save"
	ShortcutSaveOverwrite  ShortcutID = "save_overwrite"
	ShortcutCopyImage      ShortcutID = "copy_image"
	ShortcutCopyFile       ShortcutID = "copy_file"
	ShortcutPasteImage     ShortcutID = "paste_image"
	ShortcutPrint          ShortcutID = "print"
	ShortcutUndo           ShortcutID = "undo"
	ShortcutRedo           ShortcutID = "redo"
	ShortcutCommandPalette ShortcutID = "command_palette"
	ShortcutSettings       ShortcutID = "settings"
)

// ShortcutUnboundSpec marks an explicitly deleted / unbound shortcut in settings.json.
const ShortcutUnboundSpec = "none"

// ShortcutScope defines which workspace contexts an action listens in, for smart conflict resolution.
type ShortcutScope uint8

const (
	ScopeGlobal ShortcutScope = iota
	ScopeInspect
	ScopeCompare
	ScopeEditing
	ScopeCrop
	ScopeAnnotate
)

func scopesOverlap(a, b ShortcutScope) bool {
	if a == ScopeGlobal || b == ScopeGlobal || a == b {
		return true
	}
	if (a == ScopeEditing && b == ScopeCrop) || (a == ScopeCrop && b == ScopeEditing) {
		return true
	}
	if (a == ScopeEditing && b == ScopeAnnotate) || (a == ScopeAnnotate && b == ScopeEditing) {
		return true
	}
	if (a == ScopeInspect && b == ScopeCompare) || (a == ScopeCompare && b == ScopeInspect) {
		return true
	}
	return false
}

// KeyChord represents a normalized (Modifiers, Key) combination.
type KeyChord struct {
	Mods myui.Modifiers
	Key  myui.Key
}

func (kc KeyChord) IsEmpty() bool {
	return kc.Key == myui.KeyUnknown
}

// ShortcutDef describes the factory default binding and scope of a ShortcutID.
type ShortcutDef struct {
	ID          ShortcutID
	Scope       ShortcutScope
	DefaultSpec string
}

var allShortcutDefs = []ShortcutDef{
	// Viewing & Stage
	{ShortcutPrevImage, ScopeInspect, "Left"},
	{ShortcutNextImage, ScopeInspect, "Right"},
	{ShortcutFitStage, ScopeGlobal, "0"},
	{ShortcutActualSize, ScopeGlobal, "1"},
	{ShortcutFitWidth, ScopeGlobal, "2"},
	{ShortcutLockZoom, ScopeInspect, "L"},
	{ShortcutAlphaGridMode, ScopeGlobal, "Shift+G"},
	{ShortcutZoomIn, ScopeGlobal, "Equal"},
	{ShortcutZoomOut, ScopeGlobal, "Minus"},
	{ShortcutPureCanvas, ScopeGlobal, "Tab"},
	{ShortcutFullscreen, ScopeGlobal, "F11"},
	{ShortcutInspector, ScopeGlobal, "I"},
	{ShortcutFilmstrip, ScopeInspect, "T"},
	{ShortcutPin, ScopeInspect, "P"},
	{ShortcutPixelZoom, ScopeGlobal, "Z"},
	{ShortcutCycleBackdrop, ScopeGlobal, "B"},
	{ShortcutTrashFile, ScopeInspect, "Delete"},
	{ShortcutPermDelete, ScopeInspect, "Shift+Delete"},
	{ShortcutGallery, ScopeInspect, "G"},
	{ShortcutDualCompare, ScopeInspect, "C"},
	{ShortcutCompareFocus, ScopeCompare, "Q"},
	{ShortcutCompareSwap, ScopeCompare, "X"},
	{ShortcutCompareLayout, ScopeCompare, "W"},
	{ShortcutCompareSync, ScopeCompare, "K"},
	{ShortcutSlideshow, ScopeInspect, "S"},
	{ShortcutRenameFile, ScopeInspect, "F2"},
	{ShortcutRefresh, ScopeInspect, "F5"},
	{ShortcutTogglePlay, ScopeInspect, "Space"},
	{ShortcutPrevFrame, ScopeInspect, "Comma"},
	{ShortcutNextFrame, ScopeInspect, "Period"},
	{ShortcutPixelInspector, ScopeInspect, "Shift+I"},
	{ShortcutQuickTriage, ScopeInspect, "M"},
	{ShortcutToggleDualPage, ScopeInspect, "3"},
	{ShortcutCompareDiff, ScopeCompare, "Shift+D"},
	{ShortcutCullPick, ScopeInspect, "Shift+P"},
	{ShortcutCullReject, ScopeInspect, "Shift+X"},
	{ShortcutCullClear, ScopeInspect, "U"},
	{ShortcutCullRate0, ScopeInspect, "Mod+0"},
	{ShortcutCullRate1, ScopeInspect, "Mod+1"},
	{ShortcutCullRate2, ScopeInspect, "Mod+2"},
	{ShortcutCullRate3, ScopeInspect, "Mod+3"},
	{ShortcutCullRate4, ScopeInspect, "Mod+4"},
	{ShortcutCullRate5, ScopeInspect, "Mod+5"},

	// Quick Edit & Annotate
	{ShortcutQuickEdit, ScopeGlobal, "E"},
	{ShortcutCropTab, ScopeEditing, "C"},
	{ShortcutAnnotateTab, ScopeEditing, "A"},
	{ShortcutHoldOriginal, ScopeEditing, "Backslash"},
	{ShortcutClipWarn, ScopeEditing, "J"},
	{ShortcutSwapAspect, ScopeCrop, "X"},
	{ShortcutCycleGrid, ScopeCrop, "O"},
	{ShortcutRotateCW, ScopeGlobal, "R"},
	{ShortcutRotateCCW, ScopeGlobal, "Shift+R"},
	{ShortcutFlipH, ScopeGlobal, "H"},
	{ShortcutFlipV, ScopeGlobal, "V"},
	{ShortcutCopyRecipe, ScopeEditing, "Mod+Shift+C"},
	{ShortcutPasteRecipe, ScopeEditing, "Mod+Shift+V"},

	// Annotation Tools (ScopeAnnotate — zero overlap with ScopeGlobal / ScopeEditing / aliases)
	{ShortcutAnnSelect, ScopeAnnotate, "S"},
	{ShortcutAnnArrow, ScopeAnnotate, "W"},
	{ShortcutAnnLine, ScopeAnnotate, "L"},
	{ShortcutAnnRect, ScopeAnnotate, "U"},
	{ShortcutAnnEllipse, ScopeAnnotate, "O"},
	{ShortcutAnnPen, ScopeAnnotate, "P"},
	{ShortcutAnnMarker, ScopeAnnotate, "K"},
	{ShortcutAnnStep, ScopeAnnotate, "N"},
	{ShortcutAnnText, ScopeAnnotate, "T"},
	{ShortcutAnnMosaic, ScopeAnnotate, "M"},
	{ShortcutAnnEraser, ScopeAnnotate, "X"},
	{ShortcutAnnSpotlight, ScopeAnnotate, "G"},

	// File & System
	{ShortcutOpenImage, ScopeGlobal, "Mod+O"},
	{ShortcutOpenNewWin, ScopeGlobal, "Mod+Shift+O"},
	{ShortcutNewWindow, ScopeGlobal, "Mod+N"},
	{ShortcutCloseWindow, ScopeGlobal, "Mod+W"},
	{ShortcutSave, ScopeGlobal, "Mod+S"},
	{ShortcutSaveOverwrite, ScopeEditing, "Mod+Shift+S"},
	{ShortcutCopyImage, ScopeGlobal, "Mod+C"},
	{ShortcutCopyFile, ScopeGlobal, "Mod+Alt+C"},
	{ShortcutPasteImage, ScopeGlobal, "Mod+V"},
	{ShortcutPrint, ScopeGlobal, "Mod+P"},
	{ShortcutUndo, ScopeEditing, "Mod+Z"},
	{ShortcutRedo, ScopeEditing, "Mod+Y"},
	{ShortcutCommandPalette, ScopeGlobal, "Mod+K"},
	{ShortcutSettings, ScopeGlobal, "Mod+Comma"},
}

var shortcutDefMap = func() map[ShortcutID]ShortcutDef {
	m := make(map[ShortcutID]ShortcutDef, len(allShortcutDefs))
	for _, d := range allShortcutDefs {
		m[d.ID] = d
	}
	return m
}()

// LookupShortcutDef returns the definition of id.
func LookupShortcutDef(id ShortcutID) (ShortcutDef, bool) {
	d, ok := shortcutDefMap[id]
	return d, ok
}

// AllShortcutDefs returns a copy of all registered shortcut definitions.
func AllShortcutDefs() []ShortcutDef {
	out := make([]ShortcutDef, len(allShortcutDefs))
	copy(out, allShortcutDefs)
	return out
}

type keyTokenEntry struct {
	key     myui.Key
	canon   string
	display string
}

var keyTokenTable = []keyTokenEntry{
	{myui.KeyA, "A", "A"},
	{myui.KeyB, "B", "B"},
	{myui.KeyC, "C", "C"},
	{myui.KeyD, "D", "D"},
	{myui.KeyE, "E", "E"},
	{myui.KeyF, "F", "F"},
	{myui.KeyG, "G", "G"},
	{myui.KeyH, "H", "H"},
	{myui.KeyI, "I", "I"},
	{myui.KeyJ, "J", "J"},
	{myui.KeyK, "K", "K"},
	{myui.KeyL, "L", "L"},
	{myui.KeyM, "M", "M"},
	{myui.KeyN, "N", "N"},
	{myui.KeyO, "O", "O"},
	{myui.KeyP, "P", "P"},
	{myui.KeyQ, "Q", "Q"},
	{myui.KeyR, "R", "R"},
	{myui.KeyS, "S", "S"},
	{myui.KeyT, "T", "T"},
	{myui.KeyU, "U", "U"},
	{myui.KeyV, "V", "V"},
	{myui.KeyW, "W", "W"},
	{myui.KeyX, "X", "X"},
	{myui.KeyY, "Y", "Y"},
	{myui.KeyZ, "Z", "Z"},
	{myui.Key0, "0", "0"},
	{myui.Key1, "1", "1"},
	{myui.Key2, "2", "2"},
	{myui.Key3, "3", "3"},
	{myui.Key4, "4", "4"},
	{myui.Key5, "5", "5"},
	{myui.Key6, "6", "6"},
	{myui.Key7, "7", "7"},
	{myui.Key8, "8", "8"},
	{myui.Key9, "9", "9"},
	{myui.KeyF1, "F1", "F1"},
	{myui.KeyF2, "F2", "F2"},
	{myui.KeyF3, "F3", "F3"},
	{myui.KeyF4, "F4", "F4"},
	{myui.KeyF5, "F5", "F5"},
	{myui.KeyF6, "F6", "F6"},
	{myui.KeyF7, "F7", "F7"},
	{myui.KeyF8, "F8", "F8"},
	{myui.KeyF9, "F9", "F9"},
	{myui.KeyF10, "F10", "F10"},
	{myui.KeyF11, "F11", "F11"},
	{myui.KeyF12, "F12", "F12"},
	{myui.KeyEnter, "Enter", "Enter"},
	{myui.KeyTab, "Tab", "Tab"},
	{myui.KeySpace, "Space", "Space"},
	{myui.KeyBackspace, "Backspace", "Backspace"},
	{myui.KeyDelete, "Delete", "Del"},
	{myui.KeyInsert, "Insert", "Ins"},
	{myui.KeyHome, "Home", "Home"},
	{myui.KeyEnd, "End", "End"},
	{myui.KeyPageUp, "PageUp", "PgUp"},
	{myui.KeyPageDown, "PageDown", "PgDn"},
	{myui.KeyLeft, "Left", "←"},
	{myui.KeyRight, "Right", "→"},
	{myui.KeyUp, "Up", "↑"},
	{myui.KeyDown, "Down", "↓"},
	{myui.KeyMinus, "Minus", "-"},
	{myui.KeyEqual, "Equal", "+"},
	{myui.KeyComma, "Comma", ","},
	{myui.KeyPeriod, "Period", "."},
	{myui.KeySlash, "Slash", "/"},
	{myui.KeySemicolon, "Semicolon", ";"},
	{myui.KeyQuote, "Quote", "'"},
	{myui.KeyBracketLeft, "BracketLeft", "["},
	{myui.KeyBracketRight, "BracketRight", "]"},
	{myui.KeyBackslash, "Backslash", "\\"},
	{myui.KeyBackquote, "Backquote", "`"},
	{myui.KeyBack, "MouseBack", "Back"},
	{myui.KeyForward, "MouseForward", "Fwd"},
}

var (
	keyByCanonLower = func() map[string]keyTokenEntry {
		m := make(map[string]keyTokenEntry, len(keyTokenTable)+16)
		for _, e := range keyTokenTable {
			m[strings.ToLower(e.canon)] = e
			m[strings.ToLower(e.display)] = e
		}
		m["="] = keyTokenEntry{myui.KeyEqual, "Equal", "+"}
		m["del"] = keyTokenEntry{myui.KeyDelete, "Delete", "Del"}
		m["pgup"] = keyTokenEntry{myui.KeyPageUp, "PageUp", "PgUp"}
		m["pgdn"] = keyTokenEntry{myui.KeyPageDown, "PageDown", "PgDn"}
		return m
	}()
	entryByKey = func() map[myui.Key]keyTokenEntry {
		m := make(map[myui.Key]keyTokenEntry, len(keyTokenTable))
		for _, e := range keyTokenTable {
			m[e.key] = e
		}
		return m
	}()
)

// IsBindableKey reports whether k can serve as the main trigger key of a custom shortcut.
func IsBindableKey(k myui.Key) bool {
	if k == myui.KeyUnknown || k == myui.KeyEscape {
		return false
	}
	_, ok := entryByKey[k]
	return ok
}

// ParseKeySpec parses a serialized spec (e.g. "Mod+Shift+C", "F11", "none") into a KeyChord.
func ParseKeySpec(spec string) (chord KeyChord, unbound bool, valid bool) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return KeyChord{}, false, false
	}
	if strings.EqualFold(s, ShortcutUnboundSpec) {
		return KeyChord{}, true, true
	}
	var parts []string
	if s == "+" {
		parts = []string{"+"}
	} else if strings.HasSuffix(s, "++") {
		parts = append(strings.Split(strings.TrimSuffix(s, "++"), "+"), "+")
	} else {
		parts = strings.Split(s, "+")
	}
	var mods myui.Modifiers
	var mainTok string
	for i, raw := range parts {
		p := strings.TrimSpace(raw)
		pl := strings.ToLower(p)
		if i < len(parts)-1 {
			switch pl {
			case "mod", "cmdorctrl":
				mods |= myui.Cmd
			case "ctrl", "control":
				mods |= myui.Ctrl
			case "alt", "opt", "option":
				mods |= myui.Alt
			case "shift":
				mods |= myui.Shift
			case "super", "win", "meta", "cmd", "command":
				mods |= myui.Super
			default:
				return KeyChord{}, false, false
			}
		} else {
			mainTok = p
		}
	}
	ent, ok := keyByCanonLower[strings.ToLower(mainTok)]
	if !ok {
		return KeyChord{}, false, false
	}
	return KeyChord{Mods: mods, Key: ent.key}, false, true
}

// FormatKeySpec converts a KeyChord into a canonical portable config string (using "Mod" for platform Cmd).
func FormatKeySpec(kc KeyChord) string {
	ent, ok := entryByKey[kc.Key]
	if !ok {
		return ""
	}
	var parts []string
	mods := kc.Mods
	if mods&myui.Cmd != 0 {
		parts = append(parts, "Mod")
		mods &^= myui.Cmd
	}
	if mods&myui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&myui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&myui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if mods&myui.Super != 0 {
		parts = append(parts, "Super")
	}
	parts = append(parts, ent.canon)
	return strings.Join(parts, "+")
}

// FormatChordDisplay formats a KeyChord for human-readable UI badges, menus & tooltips
// (e.g. "Ctrl+Shift+C" on Windows/Linux, "⌘⇧C" or "⌘+Shift+C" clean platform style).
func FormatChordDisplay(kc KeyChord) string {
	ent, ok := entryByKey[kc.Key]
	if !ok {
		return ""
	}
	if runtime.GOOS == "darwin" {
		var b strings.Builder
		if kc.Mods&myui.Ctrl != 0 {
			b.WriteString("⌃")
		}
		if kc.Mods&myui.Alt != 0 {
			b.WriteString("⌥")
		}
		if kc.Mods&myui.Shift != 0 {
			b.WriteString("⇧")
		}
		if kc.Mods&myui.Super != 0 {
			b.WriteString("⌘")
		}
		b.WriteString(ent.display)
		return b.String()
	}
	var parts []string
	if kc.Mods&myui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if kc.Mods&myui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if kc.Mods&myui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if kc.Mods&myui.Super != 0 {
		parts = append(parts, "Win")
	}
	parts = append(parts, ent.display)
	return strings.Join(parts, "+")
}

type resolvedShortcut struct {
	chord KeyChord
	label string
}

type parsedKeySpec struct {
	chord   KeyChord
	unbound bool
	valid   bool
}

var (
	defaultShortcutTable = func() map[ShortcutID]resolvedShortcut {
		m := make(map[ShortcutID]resolvedShortcut, len(allShortcutDefs))
		for _, d := range allShortcutDefs {
			kc, ub, _ := ParseKeySpec(d.DefaultSpec)
			lbl := ""
			if !ub && !kc.IsEmpty() {
				lbl = FormatChordDisplay(kc)
			}
			m[d.ID] = resolvedShortcut{chord: kc, label: lbl}
		}
		return m
	}()

	keySpecCacheMu sync.RWMutex
	keySpecCache   = map[string]parsedKeySpec{}
	chordLblMu     sync.RWMutex
	chordLblCache  = map[KeyChord]string{}
)

func parseKeySpecCached(spec string) (KeyChord, bool, bool) {
	keySpecCacheMu.RLock()
	ent, ok := keySpecCache[spec]
	keySpecCacheMu.RUnlock()
	if ok {
		return ent.chord, ent.unbound, ent.valid
	}
	kc, ub, valid := ParseKeySpec(spec)
	keySpecCacheMu.Lock()
	if len(keySpecCache) >= 256 {
		clear(keySpecCache)
	}
	keySpecCache[spec] = parsedKeySpec{chord: kc, unbound: ub, valid: valid}
	keySpecCacheMu.Unlock()
	return kc, ub, valid
}

func formatChordDisplayCached(kc KeyChord) string {
	chordLblMu.RLock()
	lbl, ok := chordLblCache[kc]
	chordLblMu.RUnlock()
	if ok {
		return lbl
	}
	lbl = FormatChordDisplay(kc)
	chordLblMu.Lock()
	if len(chordLblCache) >= 256 {
		clear(chordLblCache)
	}
	chordLblCache[kc] = lbl
	chordLblMu.Unlock()
	return lbl
}

// ShortcutChord returns the active KeyChord for id, whether it is unbound, and whether it uses the factory default.
func (s *Settings) ShortcutChord(id ShortcutID) (chord KeyChord, unbound bool, isDefault bool) {
	def, ok := defaultShortcutTable[id]
	if !ok {
		return KeyChord{}, true, true
	}
	if s != nil && len(s.Keybindings) > 0 {
		if raw, exists := s.Keybindings[string(id)]; exists {
			if kc, ub, valid := parseKeySpecCached(raw); valid {
				if !ub && kc == def.chord {
					return kc, false, true
				}
				return kc, ub, false
			}
		}
	}
	return def.chord, false, true
}

// ShortcutLabel returns the live UI display string for id (or "" when deleted/unbound).
func (s *Settings) ShortcutLabel(id ShortcutID) string {
	def, ok := defaultShortcutTable[id]
	if !ok {
		return ""
	}
	if s == nil || len(s.Keybindings) == 0 {
		return def.label
	}
	raw, exists := s.Keybindings[string(id)]
	if !exists {
		return def.label
	}
	kc, ub, valid := parseKeySpecCached(raw)
	if !valid {
		return def.label
	}
	if ub || kc.IsEmpty() {
		return ""
	}
	if kc == def.chord {
		return def.label
	}
	return formatChordDisplayCached(kc)
}

// IsShortcutModified reports whether id differs from its factory default (custom bound or deleted).
func (s *Settings) IsShortcutModified(id ShortcutID) bool {
	_, _, isDef := s.ShortcutChord(id)
	return !isDef
}

// HasCustomShortcuts reports whether any shortcut has been customized or deleted,
// or secondary ergonomic aliases have been disabled.
func (s *Settings) HasCustomShortcuts() bool {
	if s == nil {
		return false
	}
	if s.DisableShortcutAliases {
		return true
	}
	if len(s.Keybindings) == 0 {
		return false
	}
	for _, def := range allShortcutDefs {
		if s.IsShortcutModified(def.ID) {
			return true
		}
	}
	return false
}

// ShortcutAliasDef describes a built-in ergonomic secondary keybinding active when its
// target shortcut stays at factory default and aliases are not disabled/shadowed.
type ShortcutAliasDef struct {
	TargetID ShortcutID
	Spec     string
	Scope    ShortcutScope
	Chord    KeyChord
}

var allShortcutAliases = func() []ShortcutAliasDef {
	raw := []struct {
		target ShortcutID
		spec   string
		scope  ShortcutScope
	}{
		{ShortcutInspector, "Alt+Enter", ScopeGlobal},
		{ShortcutRedo, "Mod+Shift+Z", ScopeEditing},
		{ShortcutFitStage, "F", ScopeGlobal},
		{ShortcutZoomIn, "Mod+Equal", ScopeGlobal},
		{ShortcutZoomIn, "Mod+Shift+Equal", ScopeGlobal},
		{ShortcutZoomIn, "Shift+Equal", ScopeGlobal},
		{ShortcutZoomOut, "Mod+Minus", ScopeGlobal},
		{ShortcutPrevImage, "A", ScopeInspect},
		{ShortcutPrevImage, "PageUp", ScopeInspect},
		{ShortcutPrevImage, "MouseBack", ScopeInspect},
		{ShortcutNextImage, "D", ScopeInspect},
		{ShortcutNextImage, "PageDown", ScopeInspect},
		{ShortcutNextImage, "MouseForward", ScopeInspect},
	}
	out := make([]ShortcutAliasDef, 0, len(raw))
	for _, r := range raw {
		kc, ub, valid := ParseKeySpec(r.spec)
		if !valid || ub || kc.IsEmpty() {
			continue
		}
		out = append(out, ShortcutAliasDef{
			TargetID: r.target,
			Spec:     r.spec,
			Scope:    r.scope,
			Chord:    kc,
		})
	}
	return out
}()

// ShortcutAliases returns the immutable registry of built-in ergonomic secondary bindings.
func ShortcutAliases() []ShortcutAliasDef {
	out := make([]ShortcutAliasDef, len(allShortcutAliases))
	copy(out, allShortcutAliases)
	return out
}

// ShortcutAliasesFor returns all secondary aliases targeting id.
func ShortcutAliasesFor(id ShortcutID) []ShortcutAliasDef {
	var out []ShortcutAliasDef
	for _, al := range allShortcutAliases {
		if al.TargetID == id {
			out = append(out, al)
		}
	}
	return out
}

// AliasShadowedBy reports whether al is currently shadowed by a primary shortcut in an overlapping scope.
func (s *Settings) AliasShadowedBy(al ShortcutAliasDef) ShortcutID {
	if s == nil {
		return ""
	}
	for _, other := range allShortcutDefs {
		if other.ID == al.TargetID || !scopesOverlap(al.Scope, other.Scope) {
			continue
		}
		otherKC, otherUnbound, _ := s.ShortcutChord(other.ID)
		if !otherUnbound && otherKC == al.Chord {
			return other.ID
		}
	}
	return ""
}

// IsAliasActive reports whether ergonomic secondary alias al should fire at runtime.
func (s *Settings) IsAliasActive(al ShortcutAliasDef) bool {
	if s == nil || s.DisableShortcutAliases {
		return false
	}
	_, unbound, isDef := s.ShortcutChord(al.TargetID)
	if unbound || !isDef {
		return false
	}
	return s.AliasShadowedBy(al) == ""
}

// FindActiveAliasConflict returns the target ShortcutID of any active ergonomic secondary alias
// in an overlapping scope that uses chord (excluding aliases belonging to id itself).
func (s *Settings) FindActiveAliasConflict(id ShortcutID, chord KeyChord) ShortcutID {
	if s == nil || s.DisableShortcutAliases {
		return ""
	}
	def, ok := shortcutDefMap[id]
	if !ok {
		return ""
	}
	for _, al := range allShortcutAliases {
		if al.TargetID == id || al.Chord != chord || !scopesOverlap(def.Scope, al.Scope) {
			continue
		}
		if s.IsAliasActive(al) {
			return al.TargetID
		}
	}
	return ""
}

// SetShortcutWithAlias assigns chord to id, automatically unbinding any conflicting primary action
// in an overlapping scope and reporting any active secondary ergonomic alias shadowed by chord.
func (s *Settings) SetShortcutWithAlias(id ShortcutID, chord KeyChord) (displaced ShortcutID, shadowedAlias ShortcutID) {
	if _, ok := shortcutDefMap[id]; !ok || !IsBindableKey(chord.Key) {
		return "", ""
	}
	shadowedAlias = s.FindActiveAliasConflict(id, chord)
	displaced = s.SetShortcut(id, chord)
	return displaced, shadowedAlias
}

// SetShortcut assigns chord to id, automatically unbinding any conflicting action in an overlapping scope.
// Returns the displaced ShortcutID (if any) so the caller can surface a clear toast notification.
func (s *Settings) SetShortcut(id ShortcutID, chord KeyChord) (displaced ShortcutID) {
	def, ok := shortcutDefMap[id]
	if !ok || !IsBindableKey(chord.Key) {
		return ""
	}
	if s.Keybindings == nil {
		s.Keybindings = make(map[string]string)
	}

	// Detect & unbind conflicting shortcut in overlapping scopes
	for _, other := range allShortcutDefs {
		if other.ID == id || !scopesOverlap(def.Scope, other.Scope) {
			continue
		}
		otherKC, otherUnbound, _ := s.ShortcutChord(other.ID)
		if !otherUnbound && otherKC == chord {
			s.Keybindings[string(other.ID)] = ShortcutUnboundSpec
			if displaced == "" {
				displaced = other.ID
			}
		}
	}

	defKC, _, _ := ParseKeySpec(def.DefaultSpec)
	if chord == defKC {
		delete(s.Keybindings, string(id))
	} else {
		s.Keybindings[string(id)] = FormatKeySpec(chord)
	}
	if len(s.Keybindings) == 0 {
		s.Keybindings = nil
	}
	return displaced
}

// DeleteShortcut unbinds id ("none") so pressing its old key no longer triggers the action.
func (s *Settings) DeleteShortcut(id ShortcutID) {
	if _, ok := shortcutDefMap[id]; !ok {
		return
	}
	if s.Keybindings == nil {
		s.Keybindings = make(map[string]string)
	}
	s.Keybindings[string(id)] = ShortcutUnboundSpec
}

// ResetShortcut restores id back to its factory default keybinding (clearing any conflict with that default).
func (s *Settings) ResetShortcut(id ShortcutID) (displaced ShortcutID) {
	def, ok := shortcutDefMap[id]
	if !ok {
		return ""
	}
	defKC, _, valid := ParseKeySpec(def.DefaultSpec)
	if !valid {
		delete(s.Keybindings, string(id))
		return ""
	}
	return s.SetShortcut(id, defKC)
}

// ResetAllShortcuts restores every shortcut back to factory defaults.
func (s *Settings) ResetAllShortcuts() {
	if s == nil {
		return
	}
	s.Keybindings = nil
	s.DisableShortcutAliases = false
}
