package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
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

func (h *mygoHost) isZH() bool {
	h.mu.RLock()
	st := h.state
	h.mu.RUnlock()
	return st == nil || st.Lang == i18n.LangZH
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
	w := h.window()
	zh := h.isZH()
	title := "Open Image — aicsiy"
	filterName := "All Supported Images"
	allFiles := "All Files"
	if zh {
		title = "打开图片或压缩包 — aicsiy"
		filterName = "所有支持的图像与压缩包"
		allFiles = "所有文件"
	} else {
		title = "Open Image or Archive — aicsiy"
		filterName = "All Supported Images & Archives"
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   w,
			Title:    title,
			Multiple: true,
			Filters: []mygo.FileFilter{
				{
					Name:       filterName,
					Extensions: app.SupportedOpenExtensions(),
				},
				{Name: allFiles, Extensions: []string{"*"}},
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
	title := "Open Folder — aicsiy"
	if h.isZH() {
		title = "打开图片文件夹 — aicsiy"
	}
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
	title := "Save Edited Copy — aicsiy"
	btnLbl := "Save Copy"
	if h.isZH() {
		title = "保存编辑副本 — aicsiy"
		btnLbl = "保存副本"
	}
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
	fileLabel, viewLabel := "File", "View"
	if state.Lang == i18n.LangZH {
		fileLabel, viewLabel = "文件", "视图"
	}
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

func (h *mygoHost) SupportsOpenWith() bool    { return runtime.GOOS == "windows" }
func (h *mygoHost) SupportsPrint() bool       { return runtime.GOOS == "windows" }
func (h *mygoHost) SupportsWallpaper() bool   { return runtime.GOOS == "windows" }
func (h *mygoHost) SupportsDefaultApps() bool { return runtime.GOOS == "windows" }

func (h *mygoHost) SpawnNewWindow(paths ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := make([]string, 0, len(paths)+1)
	args = append(args, "--new-window")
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

func parseCLIImageArgs(args []string, workingDir string) (paths []string, action string, forceNewWin bool) {
	endOfFlags := false
	for _, a := range args {
		if a == "" {
			continue
		}
		if !endOfFlags {
			switch a {
			case "--":
				endOfFlags = true
				continue
			case "--open":
				if len(paths) == 0 {
					action = "open"
				}
				continue
			case "--open-folder":
				if len(paths) == 0 {
					action = "open-folder"
				}
				continue
			case "--new-window":
				forceNewWin = true
				continue
			case "--print":
				action = "print"
				continue
			case "--register-shell-thumb":
				action = "register-shell-thumb"
				continue
			case "--unregister-shell-thumb":
				action = "unregister-shell-thumb"
				continue
			}
		}
		p := a
		if !filepath.IsAbs(p) && workingDir != "" {
			p = filepath.Join(workingDir, p)
		}
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	if len(paths) > 0 && action != "print" && action != "register-shell-thumb" && action != "unregister-shell-thumb" {
		action = ""
	}
	return paths, action, forceNewWin
}

func preparePrintFile(path string) (printPath string, isTemp bool, err error) {
	ext := strings.ToLower(filepath.Ext(path))
	nativePrint := ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".bmp" || ext == ".tif" || ext == ".tiff"
	var raw []byte
	var icc []byte
	var pngPrim, pngTr uint16
	if nativePrint {
		if b, rerr := os.ReadFile(path); rerr == nil {
			raw = b
			icc = radiance.ExtractICC(raw)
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
				if b, rerr := os.ReadFile(path); rerr == nil {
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

func configureWindowsJumpList(zh bool) {
	newWinTitle, newWinDesc := "New Window", "Open an independent aicsiy viewer window"
	openTitle, openDesc := "Open Image...", "Choose image files to inspect"
	dirTitle, dirDesc := "Open Folder...", "Open an entire image folder"
	if zh {
		newWinTitle, newWinDesc = "新建窗口", "开启独立看图窗口以便多图并排对比"
		openTitle, openDesc = "打开图片...", "选择要查看或快编的图片"
		dirTitle, dirDesc = "打开文件夹...", "浏览整个图片目录"
	}
	_ = mygo.App.JumpList.SetTasks([]mygo.JumpListTask{
		{Title: newWinTitle, Description: newWinDesc, Args: []string{"--new-window"}},
		{Title: openTitle, Description: openDesc, Args: []string{"--open"}},
		{Title: dirTitle, Description: dirDesc, Args: []string{"--open-folder"}},
	})
}

func main() {
	// Capture unhandled crashes across ALL goroutines (not just main) cleanly under -H=windowsgui.
	cleanupCrashLog := platform.InstallCrashOutput()
	go archive.CleanupStaleTempDirs()
	defer archive.CloseAll()
	defer func() {
		if r := recover(); r != nil {
			platform.WriteCrashReport(r, app.Version)
			panic(r)
		}
		if cleanupCrashLog != nil {
			cleanupCrashLog()
		}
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
	mygo.App.SetLanguages("zh-Hans", "en")
	// Keep window-state.json, shader cache, logs, and app user data strictly alongside aicsiy.exe in true portable mode!
	if platform.IsPortableMode() {
		dataDir := platform.AppDataDir()
		mygo.App.SetPath(mygo.PathUserData, dataDir)
		mygo.App.SetPath(mygo.PathCache, filepath.Join(dataDir, "cache"))
		mygo.App.SetPath(mygo.PathLogs, filepath.Join(dataDir, "logs"))
		_ = os.Setenv("MYGO_SHADER_CACHE_DIR", filepath.Join(dataDir, "ShaderCache"))
	}
	// Force native Dark Mode across Win32 dialogs, DWM borders, and Windows 11 System Mica
	mygo.Theme.SetSource(mygo.ThemeDark)

	// Multi-instance enabled: each launch opens an independent GPU viewer window for side-by-side comparison.
	startExe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(startExe); err == nil && resolved != "" {
		startExe = resolved
	}
	startDir, _ := os.Getwd()
	host := &mygoHost{
		startExe: startExe,
		startDir: startDir,
	}
	state := app.NewState(host)
	host.state = state

	var recentMu sync.Mutex
	var recentTimer *time.Timer
	var recentPending string
	prevChanged := state.OnImageChanged
	state.OnImageChanged = func(p string) {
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
	state.LoadUserSettings(app.DefaultSettingsPath(), nil)
	state.SyncDeviceScale(platform.WindowScale(0) * state.Settings.EffectiveUIScale())

	var cliPaths []string
	var cliAction string
	var forceNewWin bool
	if len(os.Args) > 1 {
		wd, _ := os.Getwd()
		cliPaths, cliAction, forceNewWin = parseCLIImageArgs(os.Args[1:], wd)
		if cliAction == "print" {
			if len(cliPaths) > 0 {
				runShellPrintCommand(cliPaths[0])
			}
			return
		}
		if cliAction == "register-shell-thumb" {
			_ = platform.RegisterShellThumb()
			return
		}
		if cliAction == "unregister-shell-thumb" {
			_ = platform.UnregisterShellThumb()
			return
		}
	}
	shouldForward := !forceNewWin && state.Settings.OpenTarget != app.OpenInNewWindow && (len(cliPaths) > 0 || cliAction != "")
	forwarded, releaseBootstrap := platform.BeginInstanceBootstrap(shouldForward, cliPaths, cliAction)
	if forwarded {
		return
	}
	defer releaseBootstrap()

	var initMonMu sync.Mutex
	var initMonName string
	var iccGen atomic.Uint64
	var needDisplayICCReload atomic.Bool
	var needDisplayRepaint atomic.Bool
	// Probe display ICC + SDR white level off the startup critical path so QueryDisplayConfig / GDI DC /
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

	rootUI := appUI.NewAppUI(state)

	var pendingMu sync.Mutex
	var pendingPaths []string
	var pendingAction string

	dispatchPaths := func(paths []string) {
		if len(paths) == 0 {
			return
		}
		if state.OnOpenTargets != nil {
			state.OnOpenTargets(paths)
			return
		}
		state.RunExternalOpen(func() {
			state.OpenPathsFast(paths)
		})
	}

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
		w.Update(func() {
			dispatchPaths([]string{path})
			w.Restore()
			w.Focus()
		})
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
			w.Restore()
			w.Focus()
		})
	})
	releaseBootstrap()

	var allowClose atomic.Bool
	var moveMu sync.Mutex
	var moveTimer *time.Timer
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
		state.CancelArchiveOpen()
		appUI.CleanupEncryptedPrintTemps()
		appUI.PruneOldPrintTemps(30 * time.Minute)
		if stopIPC != nil {
			stopIPC()
		}
		if state.Watcher != nil {
			state.Watcher.Stop()
		}
		app.FlushPendingSettings()
		if cleanupCrashLog != nil {
			cleanupCrashLog()
			cleanupCrashLog = nil
		}
	})

	var earlyOpened bool
	if len(cliPaths) > 0 {
		// Start decoding the primary photo IMMEDIATELY (0.05ms) and scan sibling directory
		// asynchronously so huge 10k-photo folders never delay window creation or first paint!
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
	// Precompile primary Frame-1 shaders (Fluent 2 acrylic + viewer presentation) concurrently with
	// Win32/D3D11 window creation so DXBC cache reads finish before Frame 1 draws.
	appUI.PrecompileStartupShaders()

	mygo.App.WhenReady(func() {
		state.OSLangTags = mygo.App.PreferredLanguages()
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
			go configureWindowsJumpList(lang == i18n.LangZH)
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
		win.OnFocus(func() {
			go platform.MarkInstanceActive()
		})
		state.ApplyPendingHydration()
		hwndInit := win.NativeHandle()
		state.SyncDeviceScale(platform.WindowScale(hwndInit) * state.Settings.EffectiveUIScale())
		// Fast check (~0.01ms): re-query display ICC / SDR white level off the UI thread if the restored
		// window landed on a different monitor than the primary display probed at startup, or if the
		// startup probe has not resolved the monitor name yet.
		initMonMu.Lock()
		prevMon := initMonName
		initMonMu.Unlock()
		if curMon := platform.MonitorDeviceName(hwndInit); curMon != "" && (prevMon == "" || curMon != prevMon) {
			gen := iccGen.Add(1)
			go func(h uintptr, gen uint64) {
				icc, nits, devName := platform.MonitorDisplayColorInfo(h)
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
				if needReload || nitsChanged {
					win.Update(func() {
						if needReload && state.Settings.ColorManagement && state.HasImage() {
							state.ReloadColorManagedImages()
						}
					})
				}
			}(hwndInit, gen)
		}
		// Refresh monitor scale, SDR white level & ICC profile smoothly when dragged onto another monitor.
		win.OnMove(func() {
			moveMu.Lock()
			if moveTimer == nil {
				moveTimer = time.AfterFunc(300*time.Millisecond, func() {
					moveMu.Lock()
					moveTimer = nil
					moveMu.Unlock()
					gen := iccGen.Add(1)
					hwnd := win.NativeHandle()
					scale := platform.WindowScale(hwnd)
					icc, nits, devName := platform.MonitorDisplayColorInfo(hwnd)
					initMonMu.Lock()
					if iccGen.Load() != gen {
						initMonMu.Unlock()
						return
					}
					if devName != "" {
						initMonName = devName
					}
					prevActive := radiance.HasActiveDisplayICC()
					radiance.SetDisplaySDRWhiteNits(nits)
					changed := radiance.SetDisplayICCProfile(icc)
					nowActive := radiance.HasActiveDisplayICC()
					initMonMu.Unlock()
					win.Update(func() {
						state.SyncDeviceScale(scale * state.Settings.EffectiveUIScale())
						if changed && (prevActive || nowActive) && state.Settings.ColorManagement && state.HasImage() {
							state.ReloadColorManagedImages()
						}
					})
				})
			} else {
				moveTimer.Reset(300 * time.Millisecond)
			}
			moveMu.Unlock()
		})
		state.StartWatcher()
		win.OnClose(func(e *mygo.CloseEvent) {
			if allowClose.Load() {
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
		themeMode := state.ThemeMode
		effDark := state.EffectiveDark()
		host.mu.Lock()
		host.themeSet = true
		host.lastThemeMode = themeMode
		host.lastDark = effDark
		host.mu.Unlock()
		applyHostTheme(win, themeMode, effDark)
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
		isZH := state.Lang == i18n.LangZH
		go func() {
			go platform.CleanupStaleOldExecutable()
			go platform.CleanupUpdateDownloads(app.Version, 7*24*time.Hour)
			time.Sleep(250 * time.Millisecond)
			configureWindowsJumpList(isZH)
			time.Sleep(250 * time.Millisecond)
			rootUI.MaybeScheduleOptInAutoUpdateCheck()
		}()
	})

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
