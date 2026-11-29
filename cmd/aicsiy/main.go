package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"aicsiy/internal/app"
	"aicsiy/internal/i18n"
	appUI "aicsiy/internal/ui"
	"aicsiy/resources"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

type mygoHost struct {
	mu    sync.RWMutex
	win   *mygo.Window
	state *app.State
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
					Name: filterName,
					Extensions: []string{
						"png", "jpg", "jpeg", "webp", "bmp", "tif", "tiff", "gif", "apng", "svg",
						"avif", "heic", "heif", "jxl",
						"exr", "dds", "tga", "ico", "qoi", "kra", "jxr",
						"cr2", "cr3", "nef", "arw", "dng", "raf", "orf", "rw2", "pef",
					},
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
		title = "另存编辑副本 — aicsiy"
		btnLbl = "另存副本"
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

func firstCLIImageArg(args []string, workingDir string) string {
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		p := a
		if !filepath.IsAbs(p) && workingDir != "" {
			p = filepath.Join(workingDir, p)
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func main() {
	mygo.App.SetName("aicsiy")
	mygo.App.SetVersion("0.6.0")
	mygo.App.SetLanguages("zh-Hans", "en")

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	host := &mygoHost{}
	state := app.NewState(host)
	host.state = state
	rootUI := appUI.NewAppUI(state)

	var pendingMu sync.Mutex
	var pendingPath string

	openIncoming := func(path string) {
		if path == "" {
			return
		}
		if w := host.window(); w != nil {
			w.Update(func() {
				_ = state.OpenPath(path)
				w.Restore()
				w.Focus()
			})
			return
		}
		pendingMu.Lock()
		pendingPath = path
		pendingMu.Unlock()
	}

	mygo.App.OnOpenFile(func(path string) {
		openIncoming(path)
	})

	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if len(args) > 1 {
			if p := firstCLIImageArg(args[1:], workingDir); p != "" {
				openIncoming(p)
				return
			}
		}
		if w := host.window(); w != nil {
			w.Restore()
			w.Focus()
		}
	})

	// Check initial CLI arguments before launching the window
	if len(os.Args) > 1 {
		wd, _ := os.Getwd()
		if p := firstCLIImageArg(os.Args[1:], wd); p != "" {
			pendingPath = p
		}
	}

	mygo.App.WhenReady(func() {
		state.LoadUserSettings(app.DefaultSettingsPath(), mygo.App.PreferredLanguages())
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             "aicsiy — All I Can See Is You",
			Width:             1280,
			Height:            820,
			MinWidth:          760,
			MinHeight:         500,
			StateKey:          "aicsiy-main",
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			BackgroundColor:   "#161618",
			Content:           ui.View(rootUI.View),
		})
		host.setWindow(win)
		_ = win.SetIcon(resources.IconPNG)

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) > 0 {
				win.Update(func() {
					state.OpenPaths(e.Paths)
				})
			}
		})

		pendingMu.Lock()
		initial := pendingPath
		pendingPath = ""
		pendingMu.Unlock()
		if initial != "" {
			win.Update(func() {
				_ = state.OpenPath(initial)
			})
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
