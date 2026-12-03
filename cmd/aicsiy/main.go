package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	"aicsiy/internal/platform"
	appUI "aicsiy/internal/ui"
	"aicsiy/resources"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

type mygoHost struct {
	mu           sync.RWMutex
	win          *mygo.Window
	state        *app.State
	vibrancySet  bool
	lastVibrancy bool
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

func (h *mygoHost) OpenFileDialog(onPicked func(paths []string)) {
	w := h.window()
	zh := h.isZH()
	title := "Open Image — aicsiy"
	filterName := "All Supported Images"
	allFiles := "All Files"
	if zh {
		title = "打开图片 — aicsiy"
		filterName = "所有支持的图像格式"
		allFiles = "所有文件"
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   w,
			Title:    title,
			Multiple: true,
			Filters: []mygo.FileFilter{
				{
					Name:       filterName,
					Extensions: app.SupportedExtensions(),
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
	go func() {
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w,
			Title:       title,
			DefaultPath: defaultPath,
			ButtonLabel: btnLbl,
			Filters: []mygo.FileFilter{
				{Name: "PNG Image", Extensions: []string{"png"}},
				{Name: "JPEG Image", Extensions: []string{"jpg", "jpeg"}},
				{Name: "AVIF Image", Extensions: []string{"avif"}},
				{Name: "JPEG XL Image", Extensions: []string{"jxl"}},
				{Name: "HEIC Image", Extensions: []string{"heic"}},
			},
		})
		if err != nil || dst == "" {
			return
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
			if app.IsSupportedExt(f) {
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
	if path != "" {
		mygo.Shell.ShowItemInFolder(path)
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

func (h *mygoHost) SetVibrancyEnabled(enabled bool) {
	h.mu.Lock()
	w := h.win
	if w == nil || (h.vibrancySet && h.lastVibrancy == enabled) {
		h.mu.Unlock()
		return
	}
	h.vibrancySet = true
	h.lastVibrancy = enabled
	h.mu.Unlock()
	if enabled {
		w.SetVibrancy(mygo.VibrancyAcrylic)
		platform.ApplyWindowAcrylic(w.NativeHandle(), true)
	} else {
		platform.ApplyWindowAcrylic(w.NativeHandle(), false)
		w.SetVibrancy(mygo.VibrancyNone)
	}
}

func (h *mygoHost) IsFileAssociated() bool            { return platform.IsFileAssociated() }
func (h *mygoHost) RegisterFileAssociations() error   { return platform.RegisterFileAssociations() }
func (h *mygoHost) UnregisterFileAssociations() error { return platform.UnregisterFileAssociations() }

func (h *mygoHost) SpawnNewWindow(paths ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := make([]string, 0, len(paths))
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

func parseCLIImageArgs(args []string, workingDir string) (paths []string, action string) {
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
				continue
			}
		}
		p := a
		if !filepath.IsAbs(p) && workingDir != "" {
			p = filepath.Join(workingDir, p)
		}
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		} else if !endOfFlags && strings.HasPrefix(a, "-") {
			continue
		}
	}
	if len(paths) > 0 {
		action = ""
	}
	return paths, action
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
	// Tune Go GC for zero-stutter high-res photo scrubbing: halve GC frequency while capping soft heap.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(200)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(1536 << 20)
	}

	mygo.App.SetName("aicsiy")
	mygo.App.SetVersion(app.Version)
	mygo.App.SetLanguages("zh-Hans", "en")
	// Force native Dark Mode across Win32 dialogs, DWM borders, and Windows 11 Dark Acrylic
	mygo.Theme.SetSource(mygo.ThemeDark)

	// Multi-instance enabled: each launch opens an independent GPU viewer window for side-by-side comparison.
	host := &mygoHost{}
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
			recentPending = p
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

	// Load persisted settings early so CLI image decoding can start in parallel BEFORE Win32/D3D11 init!
	state.LoadUserSettings(app.DefaultSettingsPath(), nil)
	state.Viewport.SyncDeviceScale(platform.WindowScale(0))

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
			state.OpenPaths(paths)
		})
	}

	openIncoming := func(path string) {
		if path == "" {
			return
		}
		if w := host.window(); w != nil {
			w.Update(func() {
				dispatchPaths([]string{path})
				w.Restore()
				w.Focus()
			})
			return
		}
		pendingMu.Lock()
		pendingPaths = append(pendingPaths, path)
		pendingMu.Unlock()
	}

	triggerAction := func(act string) {
		if w := host.window(); w != nil {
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
			return
		}
		pendingMu.Lock()
		pendingAction = act
		pendingMu.Unlock()
	}

	mygo.App.OnOpenFile(func(path string) {
		openIncoming(path)
	})

	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		app.FlushPendingSettings()
	})

	var earlyOpened bool
	if len(os.Args) > 1 {
		wd, _ := os.Getwd()
		if ps, act := parseCLIImageArgs(os.Args[1:], wd); len(ps) > 0 {
			// Start decoding the primary photo IMMEDIATELY (0.05ms) and scan sibling directory
			// asynchronously so huge 10k-photo folders never delay window creation or first paint!
			earlyOpened = state.OpenPathsFast(ps)
			if !earlyOpened {
				pendingPaths = ps
			}
		} else if act != "" {
			pendingAction = act
		}
	}
	// Precompile primary Frame-1 shaders (Liquid Glass pill + image grader) concurrently with
	// Win32/D3D11 window creation so DXBC cache reads finish before Frame 1 draws.
	appUI.PrecompileStartupShaders()
	if !earlyOpened && state.BgStyle == app.BgAmbient && !state.Settings.ReduceTransparency {
		// Pre-synthesize the static Welcome silk backdrop in parallel with Win32/D3D11 window creation.
		go appUI.WarmWelcomeBackdrop()
	}

	mygo.App.WhenReady(func() {
		state.OSLangTags = mygo.App.PreferredLanguages()
		state.ApplySettings()

		// Initialize with VibrancyAcrylic (matching mygo examples/liquid-glass: no opaque BackgroundColor
		// or raw Transparent override) so Windows 11 DWM renders genuine system Dark Acrylic behind the view.
		initTitle := "aicsiy — All I Can See Is You"
		if cur := state.Playlist.Current(); cur != "" {
			initTitle = "aicsiy — " + filepath.Base(cur)
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             initTitle,
			Width:             1280,
			Height:            820,
			MinWidth:          640,
			MinHeight:         460,
			StateKey:          "aicsiy-main",
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			Vibrancy:          mygo.VibrancyAcrylic,
			Content:           ui.View(rootUI.View),
		})
		host.setWindow(win)
		state.ApplyPendingHydration()
		state.Viewport.SyncDeviceScale(platform.WindowScale(win.NativeHandle()))
		win.SetWindowButtonsTheme(mygo.ThemeDark)
		// On Windows, rsrc_windows_*.syso already registers multi-size RT_GROUP_ICON #1 on the window class.
		if runtime.GOOS != "windows" {
			_ = win.SetIcon(resources.IconPNG)
		}
		if state.BgStyle == app.BgDarkAcrylic {
			host.mu.Lock()
			host.vibrancySet = true
			host.lastVibrancy = true
			host.mu.Unlock()
			platform.ApplyWindowAcrylic(win.NativeHandle(), true)
		} else {
			host.mu.Lock()
			host.vibrancySet = true
			host.lastVibrancy = false
			host.mu.Unlock()
			platform.ApplyWindowAcrylic(win.NativeHandle(), false)
			win.SetVibrancy(mygo.VibrancyNone)
		}

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				win.Update(func() {
					dispatchPaths(e.Paths)
				})
			}
		})

		pendingMu.Lock()
		initial := append([]string(nil), pendingPaths...)
		act := pendingAction
		pendingPaths = nil
		pendingAction = ""
		pendingMu.Unlock()
		if len(initial) > 0 {
			win.Update(func() {
				state.OpenPaths(initial)
			})
		} else if act != "" {
			triggerAction(act)
		}

		// Register Explorer JumpList asynchronously AFTER first frame so COM IPC (~100-180ms) never delays startup!
		isZH := state.Lang == i18n.LangZH
		go func() {
			time.Sleep(250 * time.Millisecond)
			configureWindowsJumpList(isZH)
		}()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
