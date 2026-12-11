package ui

import (
	"fmt"
	"strings"
	"time"

	"aicsiy/internal/app"

	myui "github.com/egoist/mygo/ui"
)

type paletteEntry struct {
	id         string
	title      string
	subtitle   string
	shortcut   string
	keywords   string
	needsImage bool
	isFile     bool
	active     bool
	run        func(c *myui.Context)
}

const (
	palettePanelRadius = RadiusModal // 10: compact desktop command palette
	paletteListPad     = float32(4)
	paletteRowRadius   = palettePanelRadius - paletteListPad // 6 (RadiusControl): strict concentricity
)

// buildCommandPalette renders the Apple Spotlight-inspired floating command palette (Ctrl+K):
// restrained neutral Liquid Glass shell with strict concentric row radii and hairline edges.
func (a *AppUI) buildCommandPalette(c *myui.Context) {
	st := a.State
	winW, winH := c.Size()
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
			Padding(min(float32(88), max(winH*0.10, 24)), 16, 24, 16).
			Background(myui.RGBA(0, 0, 0, 0.42)).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("cmd-palette-panel")).
				Width(min(float32(520), max(winW-32, 280))).
				MaxHeight(min(float32(408), max(winH-100, 220))).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(a.tr().PaletteTitle).
				ObserveInput(func(ev myui.InputEvent) {
					if ev.Kind == myui.InputKeyDown && len(entries) > 0 {
						switch ev.Key {
						case myui.KeyDown:
							a.paletteSelected = (a.paletteSelected + 1) % len(entries)
							a.paletteScrollNeed = true
						case myui.KeyUp:
							a.paletteSelected = (a.paletteSelected - 1 + len(entries)) % len(entries)
							a.paletteScrollNeed = true
						}
					}
				})
			a.styleAcrylicPopover(panel, palettePanelRadius)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || a.matchOverlayShortcut(backdrop, app.ShortcutCommandPalette) || panel.PressedOutside() {
				st.PaletteOpen = false
				a.paletteQuery = ""
				a.paletteSelected = 0
				return
			}
			if a.matchOverlayShortcut(backdrop, app.ShortcutSettings) {
				a.setPaletteOpen(false)
				a.setSettingsOpen(true)
				return
			}

			panel.Children(func() {
				myui.Row(c.Key("cmd-search-row")).
					FillWidth().Height(50).Padding(0, 16).Gap(11).
					AlignItems(myui.Center).
					Children(func() {
						myui.Icon(c, IconSearch).Size(16, 16).TextColor(ColorTextSecondary).Shrink(0)
						inp := myui.TextInput(c.Key("cmd-search-input"), &a.paletteQuery).
							Grow(1).AutoFocus().
							FontSize(14).
							TextColor(ColorTextPrimary).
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
						myui.Box(c).Padding(2, 6).Radius(5).
							Background(myui.RGBA(255, 255, 255, 0.06)).
							Border(1, myui.RGBA(255, 255, 255, 0.085)).
							Shrink(0).
							Children(func() {
								myui.Text(c, "Esc").FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine()
							})
					})

				myui.Box(c).FillWidth().Height(1).Background(myui.RGBA(255, 255, 255, 0.08)).Shrink(0)

				myui.Scroll(c.Key("cmd-results-scroll")).Grow(1).FillWidth().Shrink(1).MinHeight(0).Children(func() {
					myui.Column(c).FillWidth().Padding(paletteListPad).Gap(2).Children(func() {
						if len(entries) == 0 {
							myui.Box(c).FillWidth().Padding(24).Center().Children(func() {
								myui.Text(c, a.tr().CmdNoResults).FontSize(12.5).TextColor(ColorTextMuted)
							})
							return
						}

						for i, item := range entries {
							i, item := i, item
							selected := i == a.paletteSelected
							row := myui.Row(c.Key("pal-"+item.id)).
								FillWidth().Height(36).Padding(0, 10).Gap(10).
								AlignItems(myui.Center).Radius(paletteRowRadius).
								Transition(myui.ElementTransition{Duration: 85 * time.Millisecond, Colors: true}).
								Cursor(myui.CursorPointer).
								Label(item.title)

							hov := row.Hovered()
							if selected {
								row.Background(ColorActiveNeutralBg)
								if a.paletteScrollNeed {
									row.ScrollIntoView()
									a.paletteScrollNeed = false
								}
							} else if hov {
								row.Background(ColorChromeHoverBg)
							}

							row.Children(func() {
								if selected {
									myui.Box(c).Absolute().Left(0).Top(7).Bottom(7).Width(2.5).Radius(1.25).Background(ColorAccentCyan)
								}
								if item.isFile {
									dotCol := ColorTextMuted
									if item.active {
										dotCol = ColorAccentCyan
									}
									myui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
								}
								titleWeight := 400
								if selected {
									titleWeight = 500
								}
								myui.Text(c, item.title).Grow(1).MinWidth(0).FontSize(13).FontWeight(titleWeight).TextColor(ColorTextPrimary).SingleLine().TruncateMiddle()
								if item.subtitle != "" {
									subCol := ColorTextMuted
									if selected {
										subCol = ColorTextSecondary
									}
									myui.Text(c, item.subtitle).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(subCol).NoWrap().Shrink(0)
								}
								if item.shortcut != "" {
									scCol := ColorTextSecondary
									scBg := myui.RGBA(255, 255, 255, 0.065)
									scBorder := myui.RGBA(255, 255, 255, 0.085)
									if selected {
										scCol = ColorTextPrimary
										scBg = myui.RGBA(255, 255, 255, 0.10)
										scBorder = myui.RGBA(255, 255, 255, 0.13)
									}
									myui.Box(c).Padding(2, 6).Radius(5).Background(scBg).Border(1, scBorder).Shrink(0).Children(func() {
										myui.Text(c, item.shortcut).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(scCol).NoWrap().Shrink(0)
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
			id: "cmd-settings", title: tr.MenuSettings, shortcut: a.scLabel(app.ShortcutSettings),
			keywords: "settings preferences config 设置 偏好",
			run:      func(_ *myui.Context) { a.setSettingsOpen(true) },
		},
		{
			id: "cmd-open", title: tr.CmdOpenImage, shortcut: a.scLabel(app.ShortcutOpenImage),
			keywords: "open image file browse 打开 图片 文件",
			run:      func(_ *myui.Context) { a.openFilePicker() },
		},
		{
			id: "cmd-open-newwin", title: tr.MenuOpenInNewWin, shortcut: a.scLabel(app.ShortcutOpenNewWin),
			keywords: "open new window 新窗口 打开",
			run:      func(c *myui.Context) { a.openFilePickerInNewWindow(c) },
		},
		{
			id: "cmd-openfolder", title: tr.CmdOpenFolder,
			keywords: "open folder directory 打开 文件夹 目录",
			run:      func(_ *myui.Context) { a.openFolderPicker() },
		},
		{
			id: "cmd-newwin", title: tr.CmdNewWindow, shortcut: a.scLabel(app.ShortcutNewWindow),
			keywords: "new window 新建 窗口",
			run:      func(c *myui.Context) { a.openNewWindow(c) },
		},
		{
			id: "cmd-paste", title: tr.CmdPasteImage, shortcut: a.scLabel(app.ShortcutPasteImage),
			keywords: "paste clipboard screenshot 粘贴 剪贴板 截图",
			run:      func(c *myui.Context) { a.pasteFromClipboard(c) },
		},
		{
			id: "cmd-edit", title: tr.CmdToggleEdit, shortcut: a.scLabel(app.ShortcutQuickEdit),
			keywords: "quick edit adjust color crop 调色 编辑 快编 裁剪", needsImage: true,
			run: func(_ *myui.Context) {
				if a.isEditingMode() {
					a.requestFinishEditing()
				} else {
					st.ToggleQuickEdit()
				}
			},
		},
		{
			id: "cmd-annotate", title: tr.AnnotateTool, shortcut: a.scLabel(app.ShortcutAnnotateTab),
			keywords: "annotate draw arrow mosaic text 标注 涂鸦 马赛克 文字", needsImage: true,
			run: func(_ *myui.Context) {
				if st.Mode == app.ModeAnnotate {
					a.commitPendingText()
					st.ExitAnnotate()
				} else {
					st.EnterAnnotate()
				}
			},
		},
		{
			id: "cmd-pure", title: tr.CmdTogglePure, shortcut: a.scLabel(app.ShortcutPureCanvas),
			keywords: "pure canvas zen hide ui 纯净 画布 隐藏 界面", needsImage: true,
			run: func(_ *myui.Context) { st.TogglePureCanvas() },
		},
		{
			id: "cmd-info", title: tr.CmdToggleInspector, shortcut: a.scLabel(app.ShortcutInspector),
			keywords: "inspector info exif histogram metadata 信息 参数 直方图", needsImage: true,
			run: func(_ *myui.Context) { st.ToggleSidebar() },
		},
		{
			id: "cmd-pin", title: tr.CmdTogglePin, shortcut: a.scLabel(app.ShortcutPin),
			keywords: "pin always on top float 置顶 悬浮",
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
			id: "cmd-fit", title: tr.CmdFitStage, shortcut: a.scLabel(app.ShortcutFitStage),
			keywords: "fit window stage zoom reset 适应 窗口 缩放", needsImage: true,
			run: func(_ *myui.Context) { st.Viewport.Fit() },
		},
		{
			id: "cmd-actual", title: tr.CmdActualSize, shortcut: a.scLabel(app.ShortcutActualSize),
			keywords: "actual size 100% 1:1 original zoom 实际 大小 原寸", needsImage: true,
			run: func(_ *myui.Context) {
				if _, ast, _ := st.CurrentAsset(); ast != nil {
					iw, ih := a.displayedBaseSize(float32(ast.Width), float32(ast.Height))
					st.Viewport.SetActualSize(-1, -1, st.StageW, st.StageH, iw, ih, st.ActiveInsets())
				}
			},
		},
		{
			id: "cmd-fit-width", title: tr.MenuFitWidth, shortcut: a.scLabel(app.ShortcutFitWidth),
			keywords: "fit width long image manga scroll 适应 宽度 长图 漫画", needsImage: true,
			run: func(c *myui.Context) {
				if _, ast, _ := st.CurrentAsset(); ast != nil {
					iw, ih := a.displayedBaseSize(float32(ast.Width), float32(ast.Height))
					st.Viewport.FitWidth(st.StageW, st.StageH, iw, ih, st.ActiveInsets())
					c.Toast(tr.ToastFitWidthOn)
				}
			},
		},
		{
			id: "cmd-lock-zoom", title: tr.MenuLockZoom, shortcut: a.scLabel(app.ShortcutLockZoom),
			keywords: "lock zoom pan keep scale compare 锁定 缩放 位置", needsImage: true,
			run: func(c *myui.Context) {
				st.Settings.LockZoom = !st.Settings.LockZoom
				st.PersistSettings()
				if st.Settings.LockZoom {
					c.Toast(tr.ToastLockZoomOn)
				} else {
					c.Toast(tr.ToastLockZoomOff)
				}
			},
		},
		{
			id: "cmd-alpha-light", title: tr.MenuAlphaGridLight, shortcut: a.scLabel(app.ShortcutAlphaGridMode),
			keywords: "alpha transparency checkerboard grid light dark 透明 棋盘格 浅色 深色", needsImage: true,
			run: func(c *myui.Context) {
				st.Settings.ShowAlphaGrid = true
				st.Settings.AlphaGridCustomized = true
				st.Settings.AlphaGridLight = !st.Settings.AlphaGridLight
				st.PersistSettings()
				if st.Settings.AlphaGridLight {
					c.Toast(tr.ToastAlphaLightOn)
				} else {
					c.Toast(tr.ToastAlphaLightOff)
				}
			},
		},
		{
			id: "cmd-rot-cw", title: tr.CmdRotateCW, shortcut: a.scLabel(app.ShortcutRotateCW),
			keywords: "rotate clockwise right 90 顺时针 旋转", needsImage: true,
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
			id: "cmd-rot-ccw", title: tr.CmdRotateCCW, shortcut: a.scLabel(app.ShortcutRotateCCW),
			keywords: "rotate counter-clockwise left 90 逆时针 旋转", needsImage: true,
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
			id: "cmd-flip-h", title: tr.FlipH, shortcut: a.scLabel(app.ShortcutFlipH),
			keywords: "flip horizontal mirror 水平 翻转 镜像", needsImage: true,
			run: func(_ *myui.Context) {
				if !st.HasImage() {
					return
				}
				if a.isEditingMode() {
					a.commitPendingText()
					a.recordEditSnapshot()
				}
				a.toggleFlipH()
			},
		},
		{
			id: "cmd-flip-v", title: tr.FlipV, shortcut: a.scLabel(app.ShortcutFlipV),
			keywords: "flip vertical 垂直 翻转", needsImage: true,
			run: func(_ *myui.Context) {
				if !st.HasImage() {
					return
				}
				if a.isEditingMode() {
					a.commitPendingText()
					a.recordEditSnapshot()
				}
				a.toggleFlipV()
			},
		},
		{
			id: "cmd-pix", title: tr.CmdTogglePixel, shortcut: a.scLabel(app.ShortcutPixelZoom),
			keywords: "pixel art nearest neighbor sharp 像素 模式 邻近", needsImage: true,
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
			id: "cmd-bg", title: tr.CmdCycleBg, shortcut: a.scLabel(app.ShortcutCycleBackdrop),
			keywords: "backdrop background mica desktop tinting ambient darkroom theme 背景 云母 壁纸 氛围",
			run: func(c *myui.Context) {
				st.CycleBgStyle()
				c.Toast(fmt.Sprintf(tr.ToastBackdropFmt, a.bgLabel(st.BgStyle)))
			},
		},
		{
			id: "cmd-copy", title: tr.CmdCopyImage, shortcut: a.scLabel(app.ShortcutCopyImage),
			keywords: "copy image pixels clipboard 复制 图片 图像", needsImage: true,
			run: func(c *myui.Context) { a.copyEditedToClipboard(c) },
		},
		{
			id: "cmd-copy-file", title: tr.MenuCopyFile, shortcut: a.scLabel(app.ShortcutCopyFile),
			keywords: "copy file object explorer 复制 文件", needsImage: true,
			run: func(c *myui.Context) { a.copyCurrentFileToClipboard(c) },
		},
		{
			id: "cmd-gallery", title: tr.MenuGallery, shortcut: a.scLabel(app.ShortcutGallery),
			keywords: "gallery grid thumbnails overview 缩略图 网格 图库 浏览", needsImage: true,
			run: func(_ *myui.Context) { a.openGallery() },
		},
		{
			id: "cmd-slideshow", title: tr.MenuSlideshow, shortcut: a.scLabel(app.ShortcutSlideshow),
			keywords: "slideshow autoplay present 幻灯片 放映 自动播放", needsImage: true,
			run: func(c *myui.Context) { a.toggleSlideshow(c) },
		},
		{
			id: "cmd-save-as", title: tr.MenuSaveAs,
			keywords: "save as export convert format 另存为 导出 转换 格式", needsImage: true,
			run: func(c *myui.Context) { a.saveAsCopyDirect(c) },
		},
		{
			id: "cmd-rename", title: tr.MenuRenameFile, shortcut: a.scLabel(app.ShortcutRenameFile),
			keywords: "rename file f2 重命名 改名", needsImage: true,
			run: func(_ *myui.Context) { a.openRenameModal() },
		},
		{
			id: "cmd-refresh", title: tr.MenuRefreshFolder, shortcut: a.scLabel(app.ShortcutRefresh),
			keywords: "refresh reload folder rescan 刷新 重新加载", needsImage: true,
			run: func(c *myui.Context) { a.refreshFolderAndCurrent(c) },
		},
		{
			id: "cmd-sort-time", title: tr.MenuSortBy + ": " + tr.SortByModTime + " (" + tr.SortDesc + ")",
			keywords: "sort date time newest 排序 修改时间 最新", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByModTime, true) },
		},
		{
			id: "cmd-sort-name", title: tr.MenuSortBy + ": " + tr.SortByName,
			keywords: "sort name alphabetical natural 排序 文件名", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByName, false) },
		},
		{
			id: "cmd-save", title: tr.CmdSaveCopy, shortcut: a.scLabel(app.ShortcutSave),
			keywords: "save export 保存 导出", needsImage: true,
			run: func(c *myui.Context) {
				if a.onSaveShortcut != nil {
					a.onSaveShortcut(c)
				}
			},
		},
		{
			id: "cmd-copypath", title: tr.CmdCopyPath,
			keywords: "copy path location 复制 路径", needsImage: true,
			run: func(c *myui.Context) {
				if p := st.Playlist.Current(); p != "" {
					c.WriteClipboard(p)
					c.Toast(tr.ToastCopiedPath)
				}
			},
		},
		{
			id: "cmd-reveal", title: tr.CmdShowInFolder,
			keywords: "show reveal folder explorer finder 文件夹 显示 定位", needsImage: true,
			run: func(_ *myui.Context) {
				if p := st.Playlist.Current(); p != "" && st.Host != nil {
					st.Host.ShowInFolder(p)
				}
			},
		},
		{
			id: "cmd-closeimg", title: tr.CmdCloseImage,
			keywords: "close image welcome home 关闭 图片 主页", needsImage: true,
			run: func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.CloseImage() }) },
		},
		{
			id: "cmd-trash", title: tr.CmdTrashFile, shortcut: a.scLabel(app.ShortcutTrashFile),
			keywords: "trash delete recycle remove 删除 回收站", needsImage: true,
			run: func(c *myui.Context) { a.requestTrashCurrent(c) },
		},
		{
			id: "cmd-perm-delete", title: tr.MenuPermDelete, shortcut: a.scLabel(app.ShortcutPermDelete),
			keywords: "permanent delete remove disk shift 永久 删除", needsImage: true,
			run: func(c *myui.Context) { a.requestPermDeleteCurrent(c) },
		},
		{
			id: "cmd-lang", title: tr.CmdSwitchLang, subtitle: st.Lang.DisplayName(),
			keywords: "language english chinese zh en 语言 切换 中文 英文",
			run: func(c *myui.Context) {
				st.ToggleLang()
				c.Toast(a.tr().ToastLangSwitched)
			},
		},
	}

	if a.shellExtras() != nil {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-wallpaper", title: tr.MenuSetWallpaper,
				keywords: "wallpaper desktop background 设为 壁纸 桌面", needsImage: true,
				run: func(c *myui.Context) { a.setCurrentAsWallpaper(c) },
			},
			paletteEntry{
				id: "cmd-print", title: tr.MenuPrintImage, shortcut: a.scLabel(app.ShortcutPrint),
				keywords: "print photo 打印", needsImage: true,
				run: func(c *myui.Context) { a.printCurrentImage(c) },
			},
			paletteEntry{
				id: "cmd-openwith", title: tr.MenuOpenWith,
				keywords: "open with external editor 打开方式", needsImage: true,
				run: func(c *myui.Context) { a.openCurrentWithDialog(c) },
			},
		)
	}

	if a.isEditingMode() {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-copy-recipe", title: tr.CopyRecipeBtn, shortcut: a.scLabel(app.ShortcutCopyRecipe),
				keywords: "copy recipe grade preset 复制 调色 配方", needsImage: true,
				run: func(c *myui.Context) { a.copyColorRecipe(c) },
			},
			paletteEntry{
				id: "cmd-paste-recipe", title: tr.PasteRecipeBtn, shortcut: a.scLabel(app.ShortcutPasteRecipe),
				keywords: "paste recipe grade preset 粘贴 调色 配方", needsImage: true,
				run: func(c *myui.Context) { a.pasteColorRecipe(c) },
			},
			paletteEntry{
				id: "cmd-auto-enhance", title: tr.HistoryAutoEnhance,
				keywords: "auto enhance magic level 自动 增强", needsImage: true,
				run: func(c *myui.Context) {
					if st.HasImage() {
						a.toggleAutoEnhance(c)
					}
				},
			},
		)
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

	hasImg := st.HasImage()
	for _, cmd := range allCmds {
		if cmd.needsImage && !hasImg {
			continue
		}
		if q == "" ||
			strings.Contains(strings.ToLower(cmd.title), q) ||
			strings.Contains(strings.ToLower(cmd.subtitle), q) ||
			strings.Contains(strings.ToLower(cmd.keywords), q) {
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
