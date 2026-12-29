package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"
	appUI "aicsiy/internal/ui"
	"aicsiy/resources"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

type mygoHost struct {
	mu              sync.RWMutex
	win             *mygo.Window
	state           *app.State
	themeSet        bool
	lastThemeMode   app.ThemeMode
	lastDark        bool
	startExe        string
	startDir        string
	relaunchPending atomic.Bool
}

func (h *mygoHost) strings() *i18n.Strings {
	h.mu.RLock()
	st := h.state
	h.mu.RUnlock()
	if st == nil {
		return i18n.GetForOS(i18n.LangZH, runtime.GOOS)
	}
	return st.Strings()
}

func (h *mygoHost) setWindow(w *mygo.Window) {
	h.mu.Lock()
	h.win = w
	h.mu.Unlock()
}

func (h *mygoHost) window() *mygo.Window {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.win
}

func (h *mygoHost) Minimize() {
	if w := h.window(); w != nil {
		w.Minimize()
	}
}

func (h *mygoHost) ToggleMaximize() {
	if w := h.window(); w != nil {
		w.ToggleMaximize()
	}
}

func (h *mygoHost) IsMaximized() bool {
	if w := h.window(); w != nil {
		return w.IsMaximized()
	}
	return false
}

func (h *mygoHost) Close() {
	if w := h.window(); w != nil {
		w.Close()
	}
}

func (h *mygoHost) SetAlwaysOnTop(v bool) {
	if w := h.window(); w != nil {
		w.SetAlwaysOnTop(v)
	}
}

func (h *mygoHost) SetTitle(title string) {
	if w := h.window(); w != nil {
		w.SetTitle(title)
	}
}

func (h *mygoHost) Update(fn func()) {
	if w := h.window(); w != nil {
		w.Update(fn)
	}
}

func (h *mygoHost) RelaunchApp() {
	platform.AllowForegroundRelaunch()
	h.relaunchPending.Store(true)
	mygo.App.Quit()
}

func (h *mygoHost) QuitApp() {
	mygo.App.Quit()
}

func (h *mygoHost) OpenFileDialog(onPicked func(paths []string)) {
	h.openDialog(h.strings().DialogOpenFileFilter, app.SupportedOpenExtensions(), true, onPicked)
}

func (h *mygoHost) OpenDataFileDialog(label, extension string, onPicked func([]string)) {
	h.openDialog(label, []string{extension}, false, onPicked)
}

func (h *mygoHost) openDialog(label string, extensions []string, multiple bool, onPicked func([]string)) {
	w := h.window()
	tr := h.strings()
	title := tr.DialogOpenFileTitle
	if !multiple {
		title = label
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   w,
			Title:    title,
			Multiple: multiple,
			Filters: []mygo.FileFilter{
				{Name: label, Extensions: extensions},
				{Name: tr.DialogAllFiles, Extensions: []string{"*"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if w != nil {
			w.Update(func() {
				onPicked(paths)
			})
		} else {
			onPicked(paths)
		}
	}()
}

func (h *mygoHost) OpenFolderDialog(onPicked func(dir string)) {
	w := h.window()
	title := h.strings().DialogOpenFolderTitle
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    w,
			Title:     title,
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if w != nil {
			w.Update(func() {
				onPicked(paths[0])
			})
		} else {
			onPicked(paths[0])
		}
	}()
}

func (h *mygoHost) SaveFileDialog(defaultPath string, onPicked func(dstPath string)) {
	w := h.window()
	tr := h.strings()
	title := tr.DialogSaveCopyTitle
	btnLbl := tr.DialogSaveCopyBtn
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(defaultPath), "."))
	filters := []mygo.FileFilter{
		{Name: "PNG Image", Extensions: []string{"png"}},
		{Name: "JPEG Image", Extensions: []string{"jpg", "jpeg"}},
		{Name: "WebP Image", Extensions: []string{"webp"}},
		{Name: "AVIF Image", Extensions: []string{"avif"}},
		{Name: "JPEG XL Image", Extensions: []string{"jxl"}},
		{Name: "HEIC Image", Extensions: []string{"heic"}},
		{Name: "TIFF Image", Extensions: []string{"tif", "tiff"}},
		{Name: "BMP Image", Extensions: []string{"bmp"}},
	}
	if ext == "json" {
		title = tr.FilePreset
		filters = []mygo.FileFilter{{Name: title, Extensions: []string{"json"}}}
	}
	if ext != "" {
		for i, f := range filters {
			matched := false
			for _, fe := range f.Extensions {
				if fe == ext {
					matched = true
					break
				}
			}
			if matched && i > 0 {
				chosen := filters[i]
				copy(filters[1:i+1], filters[0:i])
				filters[0] = chosen
				break
			}
		}
	}
	go func() {
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w,
			Title:       title,
			DefaultPath: defaultPath,
			ButtonLabel: btnLbl,
			Filters:     filters,
		})
		if err != nil {
			dst = ""
		}
		if w != nil {
			w.Update(func() {
				onPicked(dst)
			})
		} else {
			onPicked(dst)
		}
	}()
}

func (h *mygoHost) WriteClipboardImage(pngBytes []byte) error {
	return mygo.Clipboard.WriteImage(pngBytes)
}

func (h *mygoHost) ReadClipboardImageOrFiles() ([]byte, []string) {
	if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
		valid := make([]string, 0, len(files))
		for _, f := range files {
			if app.IsSupportedExt(f) || archive.IsArchiveExt(f) {
				valid = append(valid, f)
				continue
			}
			// Also allow pasting copied folders directly from Explorer/Finder/file manager.
			if info, err := os.Stat(f); err == nil && info.IsDir() {
				valid = append(valid, f)
			}
		}
		if len(valid) > 0 {
			return nil, valid
		}
	}
	if pngBytes := mygo.Clipboard.ReadImage(); len(pngBytes) > 0 {
		return pngBytes, nil
	}
	return nil, nil
}

func (h *mygoHost) ShowInFolder(path string) {
	if path == "" {
		return
	}
	target := archive.ContainerPath(path)
	if info, err := os.Stat(target); err == nil {
		if info.IsDir() {
			_ = mygo.Shell.OpenPath(target)
			return
		}
		mygo.Shell.ShowItemInFolder(target)
		return
	}
	parent := filepath.Dir(target)
	if parent != "" && parent != "." {
		_ = os.MkdirAll(parent, 0o755)
		_ = mygo.Shell.OpenPath(parent)
	}
}

func (h *mygoHost) TrashFile(path string) error {
	return mygo.Shell.TrashItem(path)
}

func (h *mygoHost) ToggleFullScreen() {
	if w := h.window(); w != nil {
		w.ToggleFullScreen()
	}
}

func (h *mygoHost) IsFullScreen() bool {
	if w := h.window(); w != nil {
		return w.IsFullScreen()
	}
	return false
}

func themeSourceForMode(mode app.ThemeMode) mygo.ThemeSource {
	switch mode {
	case app.ThemeDark:
		return mygo.ThemeDark
	case app.ThemeLight:
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

func applyHostTheme(w *mygo.Window, mode app.ThemeMode, dark bool) {
	src := themeSourceForMode(mode)
	mygo.Theme.SetSource(src)
	w.SetVibrancy(mygo.VibrancyNone)
	w.SetWindowButtonsTheme(src)
	if dark {
		_ = w.SetBackgroundColor("#18181A")
	} else {
		_ = w.SetBackgroundColor("#F3F3F5")
	}
	platform.ApplyWindowTheme(w.NativeHandle(), dark)
}

// applyInitialHostTheme finishes OS-level DWM frame theming right after NewWindow without
// redundantly re-setting Vibrancy or BackgroundColor already applied in WindowOptions.
func applyInitialHostTheme(w *mygo.Window, mode app.ThemeMode, dark bool) {
	src := themeSourceForMode(mode)
	if src != mygo.ThemeSystem {
		mygo.Theme.SetSource(src)
	}
	w.SetWindowButtonsTheme(src)
	platform.ApplyWindowTheme(w.NativeHandle(), dark)
}

func installMacOSMenuBar(viewer *appUI.AppUI, host *mygoHost, dispatchPaths func([]string)) {
	if runtime.GOOS != "darwin" {
		return
	}
	state := viewer.State
	tr := state.Strings()
	onUI := func(fn func()) {
		if w := host.window(); w != nil {
			w.Update(fn)
			return
		}
		fn()
	}
	fileLabel, viewLabel := tr.MacMenuFile, tr.MacMenuView
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "aicsiy",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				{Type: mygo.MenuItemSeparator},
				{
					Label:       tr.SettingsTitle,
					Accelerator: "CmdOrCtrl+,",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						onUI(func() { viewer.ToggleSettings() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleServices},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleQuit},
			},
		},
		{
			Label: fileLabel,
			Submenu: []*mygo.MenuItem{
				{
					Label:       tr.MenuOpenImage,
					Accelerator: "CmdOrCtrl+O",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						host.OpenFileDialog(func(paths []string) {
							if len(paths) > 0 {
								dispatchPaths(paths)
							}
						})
					},
				},
				{
					Label: tr.MenuOpenFolder,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						host.OpenFolderDialog(func(dir string) {
							if dir != "" {
								dispatchPaths([]string{dir})
							}
						})
					},
				},
				{
					Label:       tr.MenuNewWindow,
					Accelerator: "CmdOrCtrl+N",
					Click: func(*mygo.MenuItem, *mygo.Window) {
						_ = host.SpawnNewWindow()
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleClose},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: viewLabel,
			Submenu: []*mygo.MenuItem{
				{
					Label: tr.Edit,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						onUI(func() {
							viewer.ToggleQuickEdit()
						})
					},
				},
				{
					Label: tr.InspectorTitle,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						onUI(func() {
							if state.HasImage() {
								state.ToggleSidebar()
							}
						})
					},
				},
				{
					Label: tr.MenuGallery,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						onUI(func() {
							if state.Playlist.Len() > 1 {
								viewer.ToggleGallery()
							}
						})
					},
				},
				{
					Label: tr.OpenViewPureCanvas,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						onUI(func() {
							if state.HasImage() {
								state.PureCanvas = !state.PureCanvas
							}
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleToggleFullScreen},
			},
		},
		{Role: mygo.RoleWindowMenu},
	}))
}

func (h *mygoHost) SetWindowTheme(mode app.ThemeMode, dark bool) {
	h.mu.Lock()
	w := h.win
	st := h.state
	if w == nil {
		h.mu.Unlock()
		return
	}
	if mode == app.ThemeSystem {
		// Refresh real OS preference when switching back to Follow System.
		if runtime.GOOS == "windows" {
			dark = platform.IsSystemDark()
		} else {
			mygo.Theme.SetSource(mygo.ThemeSystem)
			dark = mygo.Theme.IsDark()
		}
		if st != nil {
			st.SystemDark = dark
		}
	}
	if h.themeSet && h.lastThemeMode == mode && h.lastDark == dark {
		h.mu.Unlock()
		return
	}
	h.themeSet = true
	h.lastThemeMode = mode
	h.lastDark = dark
	h.mu.Unlock()
	applyHostTheme(w, mode, dark)
}

func (h *mygoHost) IsFileAssociated() bool            { return platform.IsFileAssociated() }
func (h *mygoHost) RegisterFileAssociations() error   { return platform.RegisterFileAssociations() }
func (h *mygoHost) UnregisterFileAssociations() error { return platform.UnregisterFileAssociations() }
func (h *mygoHost) IsShellThumbAvailable() bool       { return platform.IsShellThumbAvailable() }
func (h *mygoHost) IsShellThumbRegistered() bool      { return platform.IsShellThumbRegistered() }
func (h *mygoHost) RegisterShellThumb() error         { return platform.RegisterShellThumb() }
func (h *mygoHost) UnregisterShellThumb() error       { return platform.UnregisterShellThumb() }

func (h *mygoHost) CopyFilesToClipboard(paths []string) error {
	return platform.CopyFilesToClipboard(paths)
}

func (h *mygoHost) SetWallpaper(path string) error {
	return platform.SetDesktopWallpaper(path)
}

func (h *mygoHost) DesktopMonitors() []platform.DisplayMonitor {
	var hwnd uintptr
	if w := h.window(); w != nil {
		hwnd = w.NativeHandle()
	}
	return platform.DesktopMonitors(hwnd)
}

func (h *mygoHost) SetWallpaperForMonitor(monitorID, path string) error {
	return platform.SetDesktopWallpaperForMonitor(monitorID, path)
}

func (h *mygoHost) PrintFile(path string) error {
	return platform.PrintImageFile(path)
}

func (h *mygoHost) ShowOpenWith(path string) error {
	var hwnd uintptr
	if w := h.window(); w != nil {
		hwnd = w.NativeHandle()
	}
	return platform.ShowOpenWithDialog(hwnd, path)
}

func (h *mygoHost) OpenDefaultApps() error {
	return platform.OpenDefaultAppsSettings()
}

func supportsDesktopShell(goos string) bool {
	return goos == "windows" || goos == "darwin" || goos == "linux"
}

func (h *mygoHost) SupportsOpenWith() bool    { return supportsDesktopShell(runtime.GOOS) }
func (h *mygoHost) SupportsPrint() bool       { return supportsDesktopShell(runtime.GOOS) }
func (h *mygoHost) SupportsWallpaper() bool   { return supportsDesktopShell(runtime.GOOS) }
func (h *mygoHost) SupportsDefaultApps() bool { return supportsDesktopShell(runtime.GOOS) }

func normalizePOSIXLocaleTag(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '@'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "_", "-"))
	low := strings.ToLower(s)
	if low == "" {
		return ""
	}
	if low == "c" || low == "posix" {
		return "en"
	}
	return s
}

func isPOSIXCLocale(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	return low == "c" || low == "posix" || strings.HasPrefix(low, "c.") || strings.HasPrefix(low, "c@") ||
		strings.HasPrefix(low, "posix.") || strings.HasPrefix(low, "posix@")
}

func resolveOSPreferredLanguages(goos string, native []string, getenv func(string) string) []string {
	if goos != "linux" {
		var out []string
		for _, t := range native {
			if s := strings.TrimSpace(t); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	var out []string
	for _, t := range native {
		if norm := normalizePOSIXLocaleTag(t); norm != "" {
			out = append(out, norm)
		}
	}
	if len(out) > 0 {
		return out
	}
	if getenv != nil {
		primary := ""
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			if v := strings.TrimSpace(getenv(key)); v != "" {
				primary = v
				break
			}
		}
		if isPOSIXCLocale(primary) {
			return []string{"en"}
		}
		if langs := strings.TrimSpace(getenv("LANGUAGE")); langs != "" {
			for _, part := range strings.Split(langs, ":") {
				if norm := normalizePOSIXLocaleTag(part); norm != "" {
					out = append(out, norm)
				}
			}
		}
		if norm := normalizePOSIXLocaleTag(primary); norm != "" {
			out = append(out, norm)
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{"en"}
}

func resolveRelaunchExecutable(goos, exePath, appImageEnv string) string {
	if goos == "linux" {
		if ai := strings.TrimSpace(appImageEnv); ai != "" {
			if info, err := os.Stat(ai); err == nil && !info.IsDir() {
				return ai
			}
		}
	}
	return strings.TrimSpace(exePath)
}

func (h *mygoHost) SpawnNewWindow(paths ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe = resolveRelaunchExecutable(runtime.GOOS, exe, os.Getenv("APPIMAGE"))
	args := make([]string, 0, len(paths)+2)
	args = append(args, "--new-window")
	if w := h.window(); w != nil {
		x, y := w.Position()
		ww, wh := w.Size()
		if ww > 0 && wh > 0 {
			args = append(args, fmt.Sprintf("--window-origin=%d,%d,%d,%d", x+28, y+28, ww, wh))
		}
	}
	for _, p := range paths {
		if p != "" {
			args = append(args, p)
		}
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

type parsedCLI struct {
	paths        []string
	action       string
	forceNewWin  bool
	scope        string
	printerName  string
	hasWinOrigin bool
	winX, winY   int
	winW, winH   int
}

func parseCLIArgsFull(args []string, workingDir string) parsedCLI {
	var out parsedCLI
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "" {
			continue
		}
		if !endOfFlags {
			switch {
			case a == "--":
				endOfFlags = true
				continue
			case a == "--open":
				if len(out.paths) == 0 {
					out.action = "open"
				}
				continue
			case a == "--open-folder":
				if len(out.paths) == 0 {
					out.action = "open-folder"
				}
				continue
			case a == "--new-window":
				out.forceNewWin = true
				continue
			case a == "--health-check":
				out.action = "health-check"
				continue
			case a == "--print":
				out.action = "print"
				continue
			case a == "--print-to":
				out.action = "print-to"
				continue
			case a == "--register-shell-thumb":
				out.action = "register-shell-thumb"
				continue
			case a == "--unregister-shell-thumb":
				out.action = "unregister-shell-thumb"
				continue
			case strings.HasPrefix(a, "--scope="):
				out.scope = strings.TrimSpace(strings.TrimPrefix(a, "--scope="))
				continue
			case a == "--scope" && i+1 < len(args):
				i++
				out.scope = strings.TrimSpace(args[i])
				continue
			case strings.HasPrefix(a, "--window-origin="):
				raw := strings.TrimPrefix(a, "--window-origin=")
				parts := strings.Split(raw, ",")
				if len(parts) == 4 {
					x, e1 := strconv.Atoi(parts[0])
					y, e2 := strconv.Atoi(parts[1])
					w, e3 := strconv.Atoi(parts[2])
					h, e4 := strconv.Atoi(parts[3])
					if e1 == nil && e2 == nil && e3 == nil && e4 == nil && w >= 640 && h >= 460 {
						out.hasWinOrigin = true
						out.winX, out.winY, out.winW, out.winH = x, y, w, h
					}
				}
				continue
			}
		}
		if out.action == "print-to" && len(out.paths) >= 1 && out.printerName == "" {
			out.printerName = a
			continue
		}
		p := a
		if !filepath.IsAbs(p) && workingDir != "" {
			p = filepath.Join(workingDir, p)
		}
		if _, err := os.Stat(p); err == nil {
			out.paths = append(out.paths, p)
		}
	}
	if len(out.paths) > 0 && out.action != "print" && out.action != "print-to" &&
		out.action != "register-shell-thumb" && out.action != "unregister-shell-thumb" &&
		out.action != "health-check" {
		out.action = ""
	}
	return out
}

func parseCLIImageArgs(args []string, workingDir string) (paths []string, action string, forceNewWin bool) {
	parsed := parseCLIArgsFull(args, workingDir)
	return parsed.paths, parsed.action, parsed.forceNewWin
}

// readImageHeaderForPrint streams only the header/metadata prefix of path instead of reading a
// 200 MiB PNG/TIFF completely into memory just to inspect ICC / PNG cICP chunks.
func readImageHeaderForPrint(path, ext string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if ext == ".png" {
		var sig [8]byte
		if _, err := io.ReadFull(f, sig[:]); err != nil {
			return nil, err
		}
		const maxPNGMetaBytes = 2 << 20
		var out bytes.Buffer
		out.Write(sig[:])
		var hdr [8]byte
		for out.Len() < maxPNGMetaBytes {
			if _, err := io.ReadFull(f, hdr[:]); err != nil {
				break
			}
			chunkLen := binary.BigEndian.Uint32(hdr[0:4])
			chunkType := string(hdr[4:8])
			if chunkType == "IDAT" || chunkType == "IEND" {
				// All PNG color metadata chunks (iCCP, cICP, sRGB, gAMA, cHRM) precede IDAT.
				break
			}
			if int64(chunkLen) > maxPNGMetaBytes-int64(out.Len()) {
				// Skip oversized non-color ancillary chunk without loading it into RAM.
				if _, err := f.Seek(int64(chunkLen)+4, io.SeekCurrent); err != nil {
					break
				}
				continue
			}
			out.Write(hdr[:])
			if _, err := io.CopyN(&out, f, int64(chunkLen)+4); err != nil {
				break
			}
		}
		return out.Bytes(), nil
	}

	// For JPEG/TIFF/BMP, ICC profiles live inside the leading metadata block (cap at 1 MiB).
	const maxHeaderBytes = 1 << 20
	return io.ReadAll(io.LimitReader(f, maxHeaderBytes))
}

func preparePrintFile(path string) (printPath string, isTemp bool, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	nativePrint := ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp" || ext == ".tif" || ext == ".tiff"
	var raw []byte
	var icc []byte
	var pngPrim, pngTr uint16
	if nativePrint {
		if b, rerr := readImageHeaderForPrint(path, ext); rerr == nil {
			raw = b
			icc = radiance.ExtractICC(raw)
			if len(icc) == 0 && (ext == ".tif" || ext == ".tiff") {
				// TIFF IFDs can sit at the end of the file; use targeted metadata extraction without full ReadFile.
				icc = editor.ExtractMetadataFile(path).ICC
			}
			needsColorConvert := false
			if len(icc) >= 132 {
				if p, ok := radiance.ParseICC(icc); ok && !p.IsSRGB() {
					needsColorConvert = true
				} else if string(icc[16:20]) == "CMYK" || string(icc[16:20]) == "Lab " {
					needsColorConvert = true
				}
			}
			if ext == ".png" {
				pngPrim, pngTr = radiance.PNGColor(raw)
			}
			isHDRPNG := ext == ".png" && (pngTr == 16 || pngTr == 18)
			isWideCICPPNG := ext == ".png" && (pngPrim == 9 || pngPrim == 12)
			if !needsColorConvert && !isHDRPNG && !isWideCICPPNG {
				return path, false, nil
			}
		}
	}
	src, _, err := decoder.DecodeSource(context.Background(), path)
	if err != nil {
		return path, false, err
	}
	if hdr, ok := src.(*radiance.Image); ok {
		src = hdr.ToSDRNRGBA()
	} else {
		// Convert wide-gamut / CMYK / Lab source images cleanly into sRGB before encoding an
		// untagged 8-bit PNG for Windows Photo Printing Wizard so colors never desaturate.
		if len(icc) == 0 {
			meta := editor.ExtractMetadataFile(path)
			icc = meta.ICC
		}
		if len(icc) > 0 {
			src = radiance.ConvertImageToSRGB(src, icc)
		} else if ext == ".png" {
			if pngPrim == 0 && pngTr == 0 && len(raw) == 0 {
				if b, rerr := readImageHeaderForPrint(path, ext); rerr == nil {
					pngPrim, pngTr = radiance.PNGColor(b)
				}
			}
			if (pngPrim == 9 || pngPrim == 12) && pngTr != 16 && pngTr != 18 {
				nrgba := editor.RenderEdited(src, editor.Recipe{}, 0, nil)
				if _, changed := radiance.ConvertSDRCICPToSRGB(nrgba, pngPrim, pngTr); changed {
					src = nrgba
				}
			}
		}
	}
	pngData, err := editor.EncodeBytes(editor.RenderEdited(src, editor.Recipe{}, 0, nil), ".png")
	if err != nil {
		return "", false, err
	}
	appUI.PruneOldPrintTemps(2 * time.Hour)
	tmpFile, err := os.CreateTemp("", "aicsiy-print-*.png")
	if err != nil {
		return "", false, err
	}
	tmpPath := tmpFile.Name()
	_, werr := tmpFile.Write(pngData)
	cerr := tmpFile.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpPath)
		if werr != nil {
			return "", false, werr
		}
		return "", false, cerr
	}
	return tmpPath, true, nil
}

func runShellPrintCommand(path string) {
	// Defense-in-depth recursion guard in case any external shell hook routes back to --print.
	if os.Getenv("AICSIY_PRINT_ACTIVE") == "1" {
		return
	}
	_ = os.Setenv("AICSIY_PRINT_ACTIVE", "1")

	printPath, isTemp, err := preparePrintFile(path)
	if err != nil {
		if printPath != "" {
			_ = platform.PrintImageFileWait(printPath)
		}
		return
	}
	_ = platform.PrintImageFileWait(printPath)
	if isTemp {
		_ = os.Remove(printPath)
	}
}

func runShellPrintToCommand(path, printerName string) {
	if os.Getenv("AICSIY_PRINT_ACTIVE") == "1" {
		return
	}
	_ = os.Setenv("AICSIY_PRINT_ACTIVE", "1")

	printPath, isTemp, err := preparePrintFile(path)
	if err != nil {
		if printPath != "" {
			_ = platform.PrintImageFileToPrinterWait(printPath, printerName)
		}
		return
	}
	_ = platform.PrintImageFileToPrinterWait(printPath, printerName)
	if isTemp {
		_ = os.Remove(printPath)
	}
}

// resolveCascadedWindowOrigin computes a cascaded (+28,+28) position for --new-window instances
// either from explicit --window-origin args or by reading the saved primary window-state.json.
func resolveCascadedWindowOrigin(parsed parsedCLI, userDataDir string) (x, y, w, h int, ok bool) {
	if parsed.hasWinOrigin {
		return parsed.winX, parsed.winY, parsed.winW, parsed.winH, true
	}
	if userDataDir == "" {
		return 0, 0, 0, 0, false
	}
	raw, err := os.ReadFile(filepath.Join(userDataDir, "window-state.json"))
	if err != nil || len(raw) == 0 {
		return 0, 0, 0, 0, false
	}
	var all map[string]struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return 0, 0, 0, 0, false
	}
	st, exists := all["aicsiy-main"]
	if !exists || st.Width < 640 || st.Height < 460 {
		return 0, 0, 0, 0, false
	}
	return st.X + 28, st.Y + 28, st.Width, st.Height, true
}

// mergeStartupPaths merges paths already opened via OpenPathsFast (earlyPaths, when earlyOpened is true)
// with any additional paths forwarded over single-instance IPC before WhenReady ran.
// Returns (merged, shouldOpen). If earlyOpened is true and all forwarded paths duplicate earlyPaths,
// returns (nil, false) so ongoing single-file sibling directory hydration is preserved intact.
func mergeStartupPaths(earlyOpened bool, earlyPaths, forwarded []string) ([]string, bool) {
	if len(forwarded) == 0 {
		return nil, false
	}
	normKey := func(p string) string {
		clean := filepath.Clean(p)
		if runtime.GOOS == "windows" {
			return strings.ToLower(clean)
		}
		return clean
	}
	seen := make(map[string]bool, len(earlyPaths)+len(forwarded))
	merged := make([]string, 0, len(earlyPaths)+len(forwarded))
	if earlyOpened {
		for _, p := range earlyPaths {
			if p == "" {
				continue
			}
			k := normKey(p)
			if !seen[k] {
				seen[k] = true
				merged = append(merged, p)
			}
		}
	}
	addedNew := false
	for _, p := range forwarded {
		if p == "" {
			continue
		}
		k := normKey(p)
		if !seen[k] {
			seen[k] = true
			merged = append(merged, p)
			addedNew = true
		}
	}
	if !addedNew || len(merged) == 0 {
		return nil, false
	}
	return merged, true
}

// openFileCoalescer batches burst OnOpenFile callbacks (e.g., macOS Finder multi-select opening
// multiple files via application:openURLs:) into a single dispatch while deduplicating paths.
type openFileCoalescer struct {
	mu       sync.Mutex
	delay    time.Duration
	pending  []string
	seen     map[string]struct{}
	timer    *time.Timer
	stopped  bool
	dispatch func([]string)
}

func newOpenFileCoalescer(delay time.Duration, dispatch func([]string)) *openFileCoalescer {
	return &openFileCoalescer{
		delay:    delay,
		seen:     make(map[string]struct{}),
		dispatch: dispatch,
	}
}

func (c *openFileCoalescer) enqueue(path string) {
	if path == "" {
		return
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	if _, dup := c.seen[path]; !dup {
		c.seen[path] = struct{}{}
		c.pending = append(c.pending, path)
	}
	if c.timer == nil {
		c.timer = time.AfterFunc(c.delay, c.flush)
	}
	c.mu.Unlock()
}

func (c *openFileCoalescer) flush() {
	c.mu.Lock()
	if c.stopped {
		c.timer = nil
		c.pending = nil
		clear(c.seen)
		c.mu.Unlock()
		return
	}
	paths := c.pending
	c.pending = nil
	clear(c.seen)
	c.timer = nil
	dispatch := c.dispatch
	c.mu.Unlock()
	if len(paths) > 0 && dispatch != nil {
		dispatch(paths)
	}
}

func (c *openFileCoalescer) stop() {
	c.mu.Lock()
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	c.pending = nil
	clear(c.seen)
	c.mu.Unlock()
}

func configureWindowsJumpList(tr *i18n.Strings) {
	if runtime.GOOS != "windows" {
		return
	}
	if tr == nil {
		tr = i18n.GetForOS(i18n.LangEN, runtime.GOOS)
	}
	_ = mygo.App.JumpList.SetTasks([]mygo.JumpListTask{
		{Title: tr.JumpListNewWindow, Description: tr.JumpListNewWindowDesc, Args: []string{"--new-window"}},
		{Title: tr.JumpListOpenImage, Description: tr.JumpListOpenImageDesc, Args: []string{"--open"}},
		{Title: tr.JumpListOpenFolder, Description: tr.JumpListOpenFolderDesc, Args: []string{"--open-folder"}},
	})
}

func shouldPrecompileStartupShadersEagerly(cliPaths []string, cliAction string) bool {
	return len(cliPaths) > 0 || cliAction != ""
}

func main() {
	// Restrict unqualified Win32 DLL lookups to System32 immediately (CWE-427 defense-in-depth
	// before any Win32/COM/graphics call; absolute-path companion DLLs are unaffected).
	platform.HardenDLLSearchPath()

	// Fast post-update health-check probe: exits 0 immediately so ReplaceSelfExecutable can verify
	// a newly installed binary starts cleanly before retiring the old process.
	for _, a := range os.Args[1:] {
		if a == "--health-check" {
			return
		}
		if a == "--" {
			break
		}
	}

	// Register only the zero-I/O panic hook and process-exit cleanup chain synchronously here;
	// runtime crash-log creation and old log directory cleanup are deferred until after CLI
	// single-instance forwarding and OpenPathsFast so cold-start image decode starts first.
	var (
		crashCleanupMu sync.Mutex
		crashCleanupFn func()
		crashClosed    bool
	)
	runCrashCleanup := func() {
		crashCleanupMu.Lock()
		crashClosed = true
		fn := crashCleanupFn
		crashCleanupFn = nil
		crashCleanupMu.Unlock()
		if fn != nil {
			fn()
		}
	}
	defer archive.CloseAll()
	defer platform.CleanupSensitiveTempFiles()
	defer func() {
		if r := recover(); r != nil {
			platform.WriteCrashReport(r, app.Version)
			panic(r)
		}
		runCrashCleanup()
	}()

	// Tune Go GC for fast high-res photo scrubbing without excessive dead-heap bloat:
	// GOGC=75 + GOMEMLIMIT=384 MiB pairs with FitProxy neighbor prefetch (~10-23 MiB/slot) and
	// single-active full-res L0 to keep steady RAM lean while preserving full native WIC speed.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(75)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(384 << 20)
	}

	mygo.App.SetName("aicsiy")
	mygo.App.SetVersion(app.Version)
	mygo.App.SetLanguages("zh-Hans", "zh-Hant", "en", "ja")
	// Keep window-state.json, shader cache, logs, and app user data strictly alongside aicsiy.exe in true portable mode!
	appDataDir, portableMode := platform.AppDataDirInfo()
	if portableMode {
		mygo.App.SetPath(mygo.PathUserData, appDataDir)
		mygo.App.SetPath(mygo.PathCache, filepath.Join(appDataDir, "cache"))
		mygo.App.SetPath(mygo.PathLogs, filepath.Join(appDataDir, "logs"))
		_ = os.Setenv("MYGO_SHADER_CACHE_DIR", filepath.Join(appDataDir, "ShaderCache"))
	}
	// Force native Dark Mode across Win32 dialogs, DWM borders, and Windows 11 System Mica
	mygo.Theme.SetSource(mygo.ThemeDark)

	// Multi-instance enabled: each launch opens an independent GPU viewer window for side-by-side comparison.
	startExe, _ := os.Executable()
	startDir, _ := os.Getwd()
	host := &mygoHost{
		startExe: startExe,
		startDir: startDir,
	}
	state := app.NewState(host)
	host.state = state
	state.SetMemoryLimitHook(func(limit int64) {
		if os.Getenv("GOMEMLIMIT") == "" {
			debug.SetMemoryLimit(limit)
		}
	})

	var startupShadersOnce sync.Once
	ensureStartupShaders := func() {
		startupShadersOnce.Do(func() {
			appUI.PrecompileStartupShaders()
		})
	}

	var recentMu sync.Mutex
	var recentTimer *time.Timer
	var recentPending string
	prevChanged := state.OnImageChanged
	state.OnImageChanged = func(p string) {
		if p != "" {
			ensureStartupShaders()
		}
		if p != "" && !app.IsTempClipboardPath(p) {
			// Debounce Windows Shell SHAddToRecentDocs so rapid photo scrubbing never spams .lnk I/O.
			recentMu.Lock()
			recentPending = archive.ContainerPath(p)
			if recentTimer == nil {
				recentTimer = time.AfterFunc(350*time.Millisecond, func() {
					recentMu.Lock()
					target := recentPending
					recentPending = ""
					recentTimer = nil
					recentMu.Unlock()
					if target != "" {
						_ = mygo.App.AddRecentDocument(target)
					}
				})
			} else {
				recentTimer.Reset(350 * time.Millisecond)
			}
			recentMu.Unlock()
		}
		if prevChanged != nil {
			prevChanged(p)
		}
	}

	// Load persisted settings early so CLI image decoding & single-instance IPC can start BEFORE Win32/D3D11 init!
	settingsPath := ""
	if appDataDir != "" {
		settingsPath = filepath.Join(appDataDir, "settings.json")
	}
	state.LoadUserSettings(settingsPath, nil)
	initWinScale := platform.WindowScale(0)
	state.SyncDeviceScale(initWinScale * state.Settings.EffectiveUIScale())

	var parsedCLIArgs parsedCLI
	var cliPaths []string
	var cliAction string
	var forceNewWin bool
	if len(os.Args) > 1 {
		parsedCLIArgs = parseCLIArgsFull(os.Args[1:], startDir)
		cliPaths, cliAction, forceNewWin = parsedCLIArgs.paths, parsedCLIArgs.action, parsedCLIArgs.forceNewWin
		if cliAction == "health-check" {
			return
		}
		if cliAction == "print" {
			if len(cliPaths) > 0 {
				runShellPrintCommand(cliPaths[0])
			}
			return
		}
		if cliAction == "print-to" {
			if len(cliPaths) > 0 {
				runShellPrintToCommand(cliPaths[0], parsedCLIArgs.printerName)
			}
			return
		}
		if cliAction == "register-shell-thumb" {
			scope := parsedCLIArgs.scope
			if scope == "" {
				scope = "user"
			}
			_ = platform.RegisterShellThumbForScope(scope)
			return
		}
		if cliAction == "unregister-shell-thumb" {
			scope := parsedCLIArgs.scope
			if scope == "" {
				scope = "auto"
			}
			_ = platform.UnregisterShellThumbForScope(scope)
			return
		}
	}
	shouldForward := !forceNewWin && state.Settings.OpenTarget != app.OpenInNewWindow && (len(cliPaths) > 0 || cliAction != "")
	forwarded, releaseBootstrap := platform.BeginInstanceBootstrap(shouldForward, cliPaths, cliAction)
	if forwarded {
		return
	}
	defer releaseBootstrap()

	rootUI := appUI.NewAppUI(state)

	var pendingMu sync.Mutex
	var pendingPaths []string
	var pendingAction string

	// Direct CLI launch without forwarding: kick off OpenPathsFast BEFORE installing runtime
	// crash-log files, old log directory cleanup, or display/IPC background probes so primary
	// image decoding starts immediately on Frame 0!
	if runtime.GOOS == "windows" {
		if initScale := float64(initWinScale); initScale > 0 {
			state.SyncFitProxyHint(1280, 820, initScale)
		}
	} else if runtime.GOOS == "darwin" {
		initScale := float64(initWinScale)
		if initScale < 2.0 {
			initScale = 2.0
		}
		state.SyncFitProxyHint(1280, 820, initScale)
	}
	var earlyOpened bool
	if len(cliPaths) > 0 {
		if len(cliPaths) != 1 || !archive.IsArchiveExt(cliPaths[0]) {
			earlyOpened = state.OpenPathsFast(cliPaths)
		}
		if !earlyOpened {
			pendingMu.Lock()
			pendingPaths = append(append([]string(nil), cliPaths...), pendingPaths...)
			pendingMu.Unlock()
		}
	} else if cliAction != "" {
		pendingMu.Lock()
		if pendingAction == "" {
			pendingAction = cliAction
		}
		pendingMu.Unlock()
	}

	// Empty-window cold start (no CLI paths/action) defers startup shader precompilation until
	// the first file is opened or dropped, reducing idle memory and cold-start latency.
	if shouldPrecompileStartupShadersEagerly(cliPaths, cliAction) {
		ensureStartupShaders()
	}

	// Capture unhandled crashes across ALL goroutines and clean stale logs/temp dirs asynchronously
	// off the cold-start critical path now that direct-open decoding is already underway.
	go func() {
		fn := platform.InstallCrashOutput()
		crashCleanupMu.Lock()
		if crashClosed {
			crashCleanupMu.Unlock()
			if fn != nil {
				fn()
			}
			return
		}
		crashCleanupFn = fn
		crashCleanupMu.Unlock()
	}()
	go archive.CleanupStaleTempDirs()

	var initMonMu sync.Mutex
	var initMonName string
	var iccGen atomic.Uint64
	var needDisplayICCReload atomic.Bool
	var needDisplayRepaint atomic.Bool
	// Probe display ICC + SDR white level off the startup critical path so QueryDisplayConfig / WCS /
	// disk ICC I/O never delays OpenPathsFast or Win32/D3D11 window creation. Standard sRGB monitors are a
	// 0ms no-op; if a custom wide-gamut / calibrated display ICC or non-default HDR SDR white level is
	// detected, refresh the active photo cleanly.
	startGen := iccGen.Add(1)
	go func(gen uint64) {
		icc, nits, devName := platform.MonitorDisplayColorInfo(0)
		initMonMu.Lock()
		if iccGen.Load() != gen {
			initMonMu.Unlock()
			return
		}
		initMonName = devName
		prevNits := radiance.DisplaySDRWhiteNits()
		radiance.SetDisplaySDRWhiteNits(nits)
		nitsChanged := radiance.DisplaySDRWhiteNits() != prevNits
		var reload bool
		if len(icc) > 0 {
			prevActive := radiance.HasActiveDisplayICC()
			changed := radiance.SetDisplayICCProfile(icc)
			nowActive := radiance.HasActiveDisplayICC()
			reload = changed && (prevActive || nowActive)
		}
		initMonMu.Unlock()
		if reload || nitsChanged {
			if w := host.window(); w != nil {
				w.Update(func() {
					if reload && state.Settings.ColorManagement && state.HasImage() {
						state.ReloadColorManagedImages()
					}
				})
			} else {
				if reload {
					needDisplayICCReload.Store(true)
				}
				if nitsChanged {
					needDisplayRepaint.Store(true)
				}
				if w := host.window(); w != nil {
					doReload := needDisplayICCReload.Swap(false)
					doRepaint := needDisplayRepaint.Swap(false)
					if doReload || doRepaint {
						w.Update(func() {
							if doReload && state.Settings.ColorManagement && state.HasImage() {
								state.ReloadColorManagedImages()
							}
						})
					}
				}
			}
		}
	}(startGen)

	dispatchPaths := func(paths []string) {
		if len(paths) == 0 {
			return
		}
		ensureStartupShaders()
		if state.OnOpenTargets != nil {
			state.OnOpenTargets(paths)
			return
		}
		state.RunExternalOpen(func() {
			state.OpenPathsFast(paths)
		})
	}

	var allowClose atomic.Bool
	openCoalescer := newOpenFileCoalescer(40*time.Millisecond, func(paths []string) {
		if allowClose.Load() {
			return
		}
		w := host.window()
		if w == nil {
			pendingMu.Lock()
			pendingPaths = append(pendingPaths, paths...)
			pendingMu.Unlock()
			return
		}
		w.Update(func() {
			if allowClose.Load() {
				return
			}
			dispatchPaths(paths)
			w.Show()
			w.Restore()
			w.Focus()
		})
	})

	openIncoming := func(path string) {
		if path == "" {
			return
		}
		pendingMu.Lock()
		w := host.window()
		if w == nil {
			pendingPaths = append(pendingPaths, path)
			pendingMu.Unlock()
			return
		}
		pendingMu.Unlock()
		openCoalescer.enqueue(path)
	}

	triggerAction := func(act string) {
		pendingMu.Lock()
		w := host.window()
		if w == nil {
			pendingAction = act
			pendingMu.Unlock()
			return
		}
		pendingMu.Unlock()
		w.Show()
		w.Restore()
		w.Focus()
		switch act {
		case "open":
			host.OpenFileDialog(func(paths []string) {
				if len(paths) > 0 {
					dispatchPaths(paths)
				}
			})
		case "open-folder":
			host.OpenFolderDialog(func(dir string) {
				if dir != "" {
					dispatchPaths([]string{dir})
				}
			})
		}
	}

	mygo.App.OnOpenFile(func(path string) {
		openIncoming(path)
	})

	stopIPC := platform.StartInstanceListener(func(paths []string, act string) {
		pendingMu.Lock()
		w := host.window()
		if w == nil {
			if len(paths) > 0 {
				pendingPaths = append(pendingPaths, paths...)
			} else if act != "" {
				pendingAction = act
			}
			pendingMu.Unlock()
			return
		}
		pendingMu.Unlock()
		w.Update(func() {
			if len(paths) > 0 {
				dispatchPaths(paths)
			} else if act != "" {
				triggerAction(act)
			}
			w.Show()
			w.Restore()
			w.Focus()
		})
	})
	releaseBootstrap()

	var moveMu sync.Mutex
	var moveTimer *time.Timer
	var dispWatchMu sync.Mutex
	var stopDisplayWatcher func()
	var dispStopCh chan struct{}
	stopDisplayMonitoring := func() {
		dispWatchMu.Lock()
		stopFn := stopDisplayWatcher
		stopDisplayWatcher = nil
		ch := dispStopCh
		dispStopCh = nil
		dispWatchMu.Unlock()
		if ch != nil {
			close(ch)
		}
		if stopFn != nil {
			stopFn()
		}
	}
	mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if !rootUI.WaitForPendingSaves(5*time.Second) && !event.SessionEnding {
			host.relaunchPending.Store(false)
			event.PreventDefault()
			return
		}
		rootUI.FlushCompletedSaves()
		if !event.SessionEnding && !rootUI.RequestWindowClose(mygo.App.Quit) {
			host.relaunchPending.Store(false)
			event.PreventDefault()
			host.Update(func() {})
			return
		}
		allowClose.Store(true)
		openCoalescer.stop()
		recentMu.Lock()
		if recentTimer != nil {
			recentTimer.Stop()
			recentTimer = nil
		}
		recentMu.Unlock()
		moveMu.Lock()
		if moveTimer != nil {
			moveTimer.Stop()
			moveTimer = nil
		}
		moveMu.Unlock()
		stopDisplayMonitoring()
		state.CancelArchiveOpen()
		platform.CleanupSensitiveTempFiles()
		appUI.CleanupEncryptedPrintTemps()
		appUI.PruneOldPrintTemps(30 * time.Minute)
		if stopIPC != nil {
			stopIPC()
		}
		if state.Watcher != nil {
			state.Watcher.Stop()
		}
		rootUI.FlushRecent()
		rootUI.ReleaseResources()
		app.FlushPendingSettings()
		runCrashCleanup()
	})

	mygo.App.WhenReady(func() {
		state.OSLangTags = resolveOSPreferredLanguages(runtime.GOOS, mygo.App.PreferredLanguages(), os.Getenv)
		mygo.Theme.SetSource(mygo.ThemeSystem)
		if runtime.GOOS == "windows" {
			state.SystemDark = platform.IsSystemDark()
		} else {
			state.SystemDark = mygo.Theme.IsDark()
		}
		state.ApplySettings()

		// Platform-adaptive opaque matte window chrome:
		//   - macOS: native inset traffic lights centered on the 40px top bar centerline
		//   - Windows: hidden title bar with custom Snap-Layouts buttons + native DWM Dark/Light rounded frame
		//   - Linux: hidden title bar respecting native desktop CSD layout via c.TitleBar()
		initTitle := "aicsiy — All I Can See Is You"
		if cur := state.Playlist.Current(); cur != "" {
			initTitle = "aicsiy — " + filepath.Base(cur)
		}
		initDark := state.EffectiveDark()
		initBg := "#18181A"
		if !initDark {
			initBg = "#F3F3F5"
		}
		winOpts := mygo.WindowOptions{
			Title:             initTitle,
			Width:             1280,
			Height:            820,
			MinWidth:          640,
			MinHeight:         460,
			StateKey:          "aicsiy-main",
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    40,
			HideWindowButtons: true,
			BackgroundColor:   initBg,
			Vibrancy:          mygo.VibrancyNone,
			Content:           ui.View(rootUI.View),
		}
		if forceNewWin {
			// Secondary --new-window instances never overwrite the primary window's persisted geometry
			// and cascade by (+28px, +28px) so multiple side-by-side windows do not stack identically.
			winOpts.StateKey = ""
			userDataDir, _ := mygo.App.Path(mygo.PathUserData)
			if cx, cy, cw, ch, ok := resolveCascadedWindowOrigin(parsedCLIArgs, userDataDir); ok {
				winOpts.X = cx
				winOpts.Y = cy
				winOpts.Width = cw
				winOpts.Height = ch
			}
		}
		switch runtime.GOOS {
		case "darwin":
			winOpts.TitleBarStyle = mygo.TitleBarHiddenInset
			winOpts.HideWindowButtons = false
			winOpts.TrafficLightPosition = &mygo.Point{X: 16, Y: 14}
		case "linux":
			winOpts.HideWindowButtons = false
		}
		installMacOSMenuBar(rootUI, host, dispatchPaths)
		state.OnLanguageChanged = func(lang i18n.Lang) {
			installMacOSMenuBar(rootUI, host, dispatchPaths)
			go configureWindowsJumpList(i18n.GetForOS(lang, runtime.GOOS))
		}
		win := mygo.NewWindow(winOpts)
		pendingMu.Lock()
		host.setWindow(win)
		initial := append([]string(nil), pendingPaths...)
		act := pendingAction
		pendingPaths = nil
		pendingAction = ""
		pendingMu.Unlock()

		// Merge any paths forwarded over IPC during cold-start (e.g. Explorer multi-select launching
		// processes 1..N) with earlyOpened cliPaths so process 1's image is never dropped.
		openedMerged := false
		if merged, shouldOpen := mergeStartupPaths(earlyOpened, cliPaths, initial); shouldOpen {
			ensureStartupShaders()
			state.OpenPathsFast(merged)
			openedMerged = true
		}

		doReload := needDisplayICCReload.Swap(false)
		doRepaint := needDisplayRepaint.Swap(false)
		if doReload && state.Settings.ColorManagement && state.HasImage() {
			state.ReloadColorManagedImages()
		} else if doRepaint {
			win.Update(func() {})
		}

		var lastWinScale atomic.Uint32
		refreshDisplayColor := func(syncScaleAlways bool) {
			gen := iccGen.Add(1)
			hwnd := win.NativeHandle()
			scale := platform.WindowScale(hwnd)
			scaleBits := math.Float32bits(scale)
			scaleChanged := lastWinScale.Swap(scaleBits) != scaleBits
			icc, nits, devName := platform.MonitorDisplayColorInfo(hwnd)
			initMonMu.Lock()
			if iccGen.Load() != gen {
				initMonMu.Unlock()
				return
			}
			if devName != "" {
				initMonName = devName
			}
			prevNits := radiance.DisplaySDRWhiteNits()
			radiance.SetDisplaySDRWhiteNits(nits)
			nitsChanged := radiance.DisplaySDRWhiteNits() != prevNits
			prevActive := radiance.HasActiveDisplayICC()
			changed := radiance.SetDisplayICCProfile(icc)
			nowActive := radiance.HasActiveDisplayICC()
			initMonMu.Unlock()
			needReload := changed && (prevActive || nowActive)
			if syncScaleAlways || scaleChanged || needReload || nitsChanged {
				win.Update(func() {
					if syncScaleAlways || scaleChanged {
						state.SyncDeviceScale(scale * state.Settings.EffectiveUIScale())
					}
					if needReload && state.Settings.ColorManagement && state.HasImage() {
						state.ReloadColorManagedImages()
					}
				})
			}
		}
		scheduleDisplayRefresh := func(delay time.Duration, syncScaleAlways bool) {
			moveMu.Lock()
			if moveTimer == nil {
				moveTimer = time.AfterFunc(delay, func() {
					moveMu.Lock()
					moveTimer = nil
					moveMu.Unlock()
					refreshDisplayColor(syncScaleAlways)
				})
			} else {
				moveTimer.Reset(delay)
			}
			moveMu.Unlock()
		}

		var dispPaused atomic.Bool
		win.OnFocus(func() {
			go platform.MarkInstanceActive()
			scheduleDisplayRefresh(250*time.Millisecond, false)
		})
		win.OnMinimize(func() {
			dispPaused.Store(true)
			rootUI.SetWindowHidden(true)
		})
		win.OnHide(func() {
			dispPaused.Store(true)
			rootUI.SetWindowHidden(true)
		})
		win.OnRestore(func() {
			dispPaused.Store(false)
			rootUI.SetWindowHidden(false)
			go refreshDisplayColor(false)
		})
		win.OnShow(func() {
			if dispPaused.Swap(false) {
				rootUI.SetWindowHidden(false)
				go refreshDisplayColor(false)
			}
		})
		state.ApplyPendingHydration()
		hwndInit := win.NativeHandle()
		initScale := platform.WindowScale(hwndInit)
		lastWinScale.Store(math.Float32bits(initScale))
		state.SyncDeviceScale(initScale * state.Settings.EffectiveUIScale())
		// Fast check (~0.01ms): re-query display ICC / SDR white level off the UI thread if the restored
		// window landed on a different monitor than the primary display probed at startup, or if the
		// startup probe has not resolved the monitor name yet.
		initMonMu.Lock()
		prevMon := initMonName
		initMonMu.Unlock()
		if curMon := platform.MonitorDeviceName(hwndInit); curMon != "" && (prevMon == "" || curMon != prevMon) {
			go refreshDisplayColor(false)
		}
		// Refresh monitor scale, SDR white level & ICC profile smoothly when dragged onto another monitor,
		// when Windows broadcasts WM_DISPLAYCHANGE, or when display ICC/topology changes in system settings.
		win.OnMove(func() {
			scheduleDisplayRefresh(300*time.Millisecond, true)
		})
		dispStop := make(chan struct{})
		dispWatchMu.Lock()
		dispStopCh = dispStop
		dispWatchMu.Unlock()
		go func(stopCh <-chan struct{}) {
			watcherStop := platform.WatchDisplayChanges(func() {
				scheduleDisplayRefresh(250*time.Millisecond, true)
			})
			dispWatchMu.Lock()
			if dispStopCh != stopCh {
				dispWatchMu.Unlock()
				watcherStop()
				return
			}
			stopDisplayWatcher = watcherStop
			dispWatchMu.Unlock()
		}(dispStop)
		go func(stopCh <-chan struct{}) {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					if !dispPaused.Load() {
						refreshDisplayColor(false)
					}
				}
			}
		}(dispStop)
		state.StartWatcher()
		win.OnClose(func(e *mygo.CloseEvent) {
			if allowClose.Load() {
				return
			}
			if runtime.GOOS == "darwin" {
				if !forceNewWin {
					e.PreventDefault()
					hideWin := func() {
						if win.IsFullScreen() {
							win.SetFullScreen(false)
						}
						win.Hide()
					}
					if rootUI.RequestWindowClose(hideWin) {
						hideWin()
					} else {
						win.Show()
						win.Restore()
						win.Focus()
						win.Update(func() {})
					}
					return
				}
				if rootUI.RequestWindowClose(func() {
					allowClose.Store(true)
					mygo.App.Quit()
				}) {
					allowClose.Store(true)
					mygo.App.Quit()
				} else {
					e.PreventDefault()
					win.Show()
					win.Restore()
					win.Focus()
					win.Update(func() {})
				}
				return
			}
			if !rootUI.RequestWindowClose(func() {
				allowClose.Store(true)
				win.Close()
			}) {
				e.PreventDefault()
				win.Restore()
				win.Focus()
				win.Update(func() {})
			}
		})
		// On Windows, rsrc_windows_*.syso already registers multi-size RT_GROUP_ICON #1 on the window class.
		if runtime.GOOS != "windows" {
			_ = win.SetIcon(resources.IconPNG)
		}
		if runtime.GOOS == "darwin" {
			_ = mygo.App.Dock.SetIcon(resources.IconPNG)
			mygo.App.OnActivate(func(hasVisibleWindows bool) {
				if w := host.window(); w != nil && !hasVisibleWindows {
					w.Show()
					w.Restore()
					w.Focus()
				}
			})
		}
		themeMode := state.ThemeMode
		effDark := state.EffectiveDark()
		host.mu.Lock()
		host.themeSet = true
		host.lastThemeMode = themeMode
		host.lastDark = effDark
		host.mu.Unlock()
		applyInitialHostTheme(win, themeMode, effDark)
		mygo.Theme.OnUpdated(func() {
			if state.ThemeMode != app.ThemeSystem {
				return
			}
			var sysDark bool
			if runtime.GOOS == "windows" {
				sysDark = platform.IsSystemDark()
			} else {
				sysDark = mygo.Theme.IsDark()
			}
			if sysDark == state.SystemDark {
				return
			}
			win.Update(func() {
				state.SetSystemDark(sysDark)
			})
		})
		if state.Pinned {
			win.SetAlwaysOnTop(true)
		}

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				ensureStartupShaders()
				win.Update(func() {
					dispatchPaths(e.Paths)
				})
			}
		})

		if !openedMerged && act != "" {
			triggerAction(act)
		}

		// Register Explorer JumpList and clean stale update packages asynchronously
		// after the first frame. HDR and Quick Edit shaders carry precompiled DXBC
		// and initialize lazily on demand (<0.1ms) without allocating unused GPU state.
		initStrings := state.Strings()
		go func() {
			go platform.CleanupStaleOldExecutable()
			go platform.CleanupUpdateDownloads(app.Version, 7*24*time.Hour)
			if runtime.GOOS == "windows" {
				time.Sleep(250 * time.Millisecond)
				configureWindowsJumpList(initStrings)
				time.Sleep(250 * time.Millisecond)
			} else {
				time.Sleep(500 * time.Millisecond)
			}
			rootUI.MaybeScheduleOptInAutoUpdateCheck()
		}()
	})

	if runtime.GOOS != "windows" {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(sigCh)
		go func() {
			sig, ok := <-sigCh
			if !ok {
				return
			}
			archive.CloseAll()
			platform.CleanupSensitiveTempFiles()
			appUI.CleanupEncryptedPrintTemps()
			rootUI.FlushRecent()
			app.FlushPendingSettings()
			runCrashCleanup()
			code := 143
			if sig == os.Interrupt {
				code = 130
			}
			os.Exit(code)
		}()
	}

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	if host.relaunchPending.Load() {
		archive.CloseAll()
		_ = relaunchProcess(host.startExe, host.startDir)
	}
}

func relaunchProcess(exePath, workDir string) error {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}
	exePath = resolveRelaunchExecutable(runtime.GOOS, exePath, os.Getenv("APPIMAGE"))
	if exePath == "" {
		return nil
	}
	cmd := exec.Command(exePath)
	if workDir != "" {
		cmd.Dir = workDir
	}
	if runtime.GOOS != "windows" {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}
