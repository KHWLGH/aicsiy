package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"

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

	if a.paletteQuery != a.palettePrevQuery {
		a.palettePrevQuery = a.paletteQuery
		a.paletteSelected = 0
		a.paletteScrollNeed = true
	}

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
			Background(ColorModalScrim.Alpha(0.5)).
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
				a.palettePrevQuery = ""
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
							a.palettePrevQuery = ""
							a.paletteSelected = 0
							if act != nil {
								act(c)
							}
						}
						myui.Box(c).Padding(2, 6).Radius(5).
							Background(ColorKeyCapBg).
							Border(1, ColorKeyCapBorder).
							Shrink(0).
							Children(func() {
								myui.Text(c, "Esc").FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextMuted).SingleLine()
							})
					})

				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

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
									scBg := ColorKeyCapBg
									scBorder := ColorKeyCapBorder
									if selected {
										scCol = ColorTextPrimary
										scBg = ColorControlHoverBg
										scBorder = ColorControlHoverBorder
									}
									myui.Box(c).Padding(2, 6).Radius(5).Background(scBg).Border(1, scBorder).Shrink(0).Children(func() {
										myui.Text(c, item.shortcut).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(scCol).NoWrap().Shrink(0)
									})
								}
							})

							if row.Clicked() {
								st.PaletteOpen = false
								a.paletteQuery = ""
								a.palettePrevQuery = ""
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
			run:      a.openFilePickerInNewWindow,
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
			run:      a.pasteFromClipboard,
		},
		{
			id: "cmd-edit", title: tr.CmdToggleEdit, shortcut: a.scLabel(app.ShortcutQuickEdit),
			keywords: "quick edit adjust color crop 调色 编辑 快编 裁剪", needsImage: true,
			run: func(_ *myui.Context) {
				a.ToggleQuickEdit()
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
			run: func(_ *myui.Context) {
				if st.Compare.Active {
					pW, pH := comparePaneSize(st.Compare.Layout, st.StageW, st.StageH)
					pIns := comparePaneInsets(st.Compare.Layout, st.ActiveInsets(), st.PureCanvas)
					st.CompareFocusedSlot().Viewport.Fit()
					a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
					return
				}
				st.Viewport.Fit()
			},
		},
		{
			id: "cmd-actual", title: tr.CmdActualSize, shortcut: a.scLabel(app.ShortcutActualSize),
			keywords: "actual size 100% 1:1 original zoom 实际 大小 原寸", needsImage: true,
			run: func(_ *myui.Context) {
				if st.Compare.Active {
					pW, pH := comparePaneSize(st.Compare.Layout, st.StageW, st.StageH)
					pIns := comparePaneInsets(st.Compare.Layout, st.ActiveInsets(), st.PureCanvas)
					_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
					if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
						st.CompareFocusedSlot().Viewport.SetActualSize(-1, -1, pW, pH, fw, fh, pIns)
						a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
					}
					return
				}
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
				if st.Compare.Active {
					pW, pH := comparePaneSize(st.Compare.Layout, st.StageW, st.StageH)
					pIns := comparePaneInsets(st.Compare.Layout, st.ActiveInsets(), st.PureCanvas)
					_, fAsset, _ := st.CompareAsset(st.Compare.Focus)
					if fw, fh := compareAssetDims(fAsset); fw > 0 && fh > 0 {
						st.CompareFocusedSlot().Viewport.FitWidth(pW, pH, fw, fh, pIns)
						a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
						c.Toast(tr.ToastFitWidthOn)
					}
					return
				}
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
				st.Settings.Pixelated = !st.Settings.Pixelated
				st.ApplySettings()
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
			keywords: "theme appearance dark light system backdrop background 主题 外观 深色 浅色 黑白 跟随系统",
			run: func(c *myui.Context) {
				st.CycleThemeMode()
				c.Toast(fmt.Sprintf(tr.ToastBackdropFmt, a.themeLabel(st.ThemeMode)))
			},
		},
		{
			id: "cmd-ui-scale-up", title: tr.CmdUIScaleUp, subtitle: fmt.Sprintf("%d%%", app.ClampUIScale(st.Settings.UIScale)),
			keywords: "ui scale zoom larger bigger interface dpi 界面 缩放 放大 倍率",
			run: func(c *myui.Context) {
				next := app.StepUIScale(st.Settings.UIScale, +1)
				a.setUIScalePct(c, next)
				c.Toast(fmt.Sprintf(tr.ToastUIScaleFmt, next))
			},
		},
		{
			id: "cmd-ui-scale-down", title: tr.CmdUIScaleDown, subtitle: fmt.Sprintf("%d%%", app.ClampUIScale(st.Settings.UIScale)),
			keywords: "ui scale zoom smaller interface dpi 界面 缩放 缩小 倍率",
			run: func(c *myui.Context) {
				next := app.StepUIScale(st.Settings.UIScale, -1)
				a.setUIScalePct(c, next)
				c.Toast(fmt.Sprintf(tr.ToastUIScaleFmt, next))
			},
		},
		{
			id: "cmd-ui-scale-reset", title: tr.CmdUIScaleReset, subtitle: fmt.Sprintf("%d%%", app.ClampUIScale(st.Settings.UIScale)),
			keywords: "ui scale reset 100% default interface dpi 界面 缩放 重置 恢复 默认",
			run: func(c *myui.Context) {
				a.setUIScalePct(c, app.DefaultUIScale)
				c.Toast(fmt.Sprintf(tr.ToastUIScaleFmt, app.DefaultUIScale))
			},
		},
		{
			id: "cmd-copy", title: tr.CmdCopyImage, shortcut: a.scLabel(app.ShortcutCopyImage),
			keywords: "copy image pixels clipboard 复制 图片 图像", needsImage: true,
			run: a.copyEditedToClipboard,
		},
		{
			id: "cmd-copy-file", title: tr.MenuCopyFile, shortcut: a.scLabel(app.ShortcutCopyFile),
			keywords: "copy file object explorer 复制 文件", needsImage: true,
			run: a.copyCurrentFileToClipboard,
		},
		{
			id: "cmd-gallery", title: tr.MenuGallery, shortcut: a.scLabel(app.ShortcutGallery),
			keywords: "gallery grid thumbnails overview 缩略图 网格 图库 浏览", needsImage: true,
			run: func(_ *myui.Context) { a.ToggleGallery() },
		},
		{
			id: "cmd-dual-compare", title: tr.CmdDualCompare, shortcut: a.scLabel(app.ShortcutDualCompare),
			keywords: "compare dual side by side split curtain ab flicker 对比 双图 并排 卷帘 瞬切", needsImage: true,
			run: func(c *myui.Context) {
				if st.ToggleCompare() {
					c.Toast(tr.ToastCompareEntered)
				}
			},
		},
		{
			id: "cmd-compare-quad", title: tr.CompareQuadTip,
			keywords: "compare quad 2x2 four grid select 对比 四图 网格 选片", needsImage: true,
			run: func(c *myui.Context) {
				if st.Compare.Active {
					a.setCompareLayout(app.CompareQuad, st.StageW, st.StageH, st.ActiveInsets())
					c.Toast(tr.ToastCompareQuadEntered)
				} else if st.EnterCompareQuad(nil) {
					c.Toast(tr.ToastCompareQuadEntered)
				}
			},
		},
		{
			id: "cmd-cull-pick", title: tr.CmdCullPick, shortcut: a.scLabel(app.ShortcutCullPick),
			keywords: "cull pick flag select star 挑片 精选 旗标 标记", needsImage: true,
			run: func(c *myui.Context) {
				if p := a.activeTargetPath(); p != "" {
					a.applyCullingFlag(c, []string{p}, app.MarkPick)
				}
			},
		},
		{
			id: "cmd-cull-reject", title: tr.CmdCullReject, shortcut: a.scLabel(app.ShortcutCullReject),
			keywords: "cull reject flag discard 挑片 淘汰 旗标 标记", needsImage: true,
			run: func(c *myui.Context) {
				if p := a.activeTargetPath(); p != "" {
					a.applyCullingFlag(c, []string{p}, app.MarkReject)
				}
			},
		},
		{
			id: "cmd-cull-clear", title: tr.CmdCullClear, shortcut: a.scLabel(app.ShortcutCullClear),
			keywords: "cull clear unflag mark 挑片 清除 取消 旗标 标记", needsImage: true,
			run: func(c *myui.Context) {
				if p := a.activeTargetPath(); p != "" {
					a.clearCullingOnPaths(c, []string{p})
				}
			},
		},
		{
			id: "cmd-edit-exif", title: tr.CmdEditExif,
			keywords: "exif edit metadata datetime description artist copyright 编辑 元数据 拍摄时间 描述 作者 版权", needsImage: true,
			run: func(_ *myui.Context) {
				a.openEXIFEditModal(a.activeTargetPath())
			},
		},
		{
			id: "cmd-pixel-inspector", title: tr.CmdPixelInspector, shortcut: a.scLabel(app.ShortcutPixelInspector),
			keywords: "pixel inspector loupe eyedropper color picker ruler measure 像素 取色 放大镜 标尺 测距", needsImage: true,
			run: func(c *myui.Context) {
				if st.Mode == app.ModeInspect && !st.Compare.Active {
					a.togglePixelInspector(c)
				}
			},
		},
		{
			id: "cmd-toggle-dual-page", title: tr.CmdToggleDualPage, shortcut: a.scLabel(app.ShortcutToggleDualPage),
			keywords: "dual page manga comic spread reading layout ltr rtl 双页 漫画 阅读 排版", needsImage: true,
			run: func(c *myui.Context) {
				layout := st.ToggleDualPage()
				if layout == app.ReadingDualLTR {
					c.Toast(tr.ToastDualPageLTR)
				} else {
					c.Toast(tr.ToastSinglePage)
				}
			},
		},
		{
			id: "cmd-dual-rtl", title: tr.MenuReadingLayout + ": " + tr.ReadingDualRTL,
			keywords: "dual page manga rtl right to left 日漫 双页 右到左", needsImage: true,
			run: func(c *myui.Context) {
				st.SetReadingLayout(app.ReadingDualRTL)
				c.Toast(tr.ToastDualPageRTL)
			},
		},
		{
			id: "cmd-ocr", title: tr.CmdOCR,
			keywords: "ocr text recognize extract copy 文字 识别 提取", needsImage: true,
			run: a.startOCR,
		},
		{
			id: "cmd-scan-qr", title: tr.CmdScanQR,
			keywords: "qr qrcode scan barcode 二维码 扫描 识别", needsImage: true,
			run: a.startQRScan,
		},
		{
			id: "cmd-slideshow", title: tr.MenuSlideshow, shortcut: a.scLabel(app.ShortcutSlideshow),
			keywords: "slideshow autoplay present 幻灯片 放映 自动播放", needsImage: true,
			run: a.toggleSlideshow,
		},
		{
			id: "cmd-save-as", title: tr.MenuSaveAs,
			keywords: "save as export convert format 另存为 导出 转换 格式", needsImage: true,
			run: a.saveAsCopyAndFinish,
		},
		{
			id: "cmd-export-options", title: exportOptionsMenuLabel(st.Lang),
			keywords: "export options format quality exif frame watermark 导出 选项 格式 品质 相框 水印 去隐私", needsImage: true,
			run: func(_ *myui.Context) { a.openExportOptionsModal() },
		},
		{
			id: "cmd-refresh", title: tr.MenuRefreshFolder, shortcut: a.scLabel(app.ShortcutRefresh),
			keywords: "refresh reload folder rescan 刷新 重新加载", needsImage: true,
			run: a.refreshFolderAndCurrent,
		},
		{
			id: "cmd-sort-name", title: tr.MenuSortBy + ": " + tr.SortByName,
			keywords: "sort name alphabetical natural 排序 文件名", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByName, false) },
		},
		{
			id: "cmd-sort-time", title: tr.MenuSortBy + ": " + tr.SortByModTime + " (" + tr.SortDesc + ")",
			keywords: "sort date time newest 排序 修改时间 最新", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByModTime, true) },
		},
		{
			id: "cmd-sort-date-taken", title: tr.MenuSortBy + ": " + tr.SortByDateTaken + " (" + tr.SortDesc + ")",
			keywords: "sort exif date taken photo shooting 排序 拍摄时间", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByDateTaken, true) },
		},
		{
			id: "cmd-sort-shuffle", title: tr.MenuSortBy + ": " + tr.SortByShuffle,
			keywords: "sort shuffle random order 排序 随机 乱序", needsImage: true,
			run: func(_ *myui.Context) {
				if st.Settings.SortMode == app.SortByShuffle {
					st.Reshuffle()
				} else {
					st.SetSort(app.SortByShuffle, false)
				}
			},
		},
		{
			id: "cmd-sort-size", title: tr.MenuSortBy + ": " + tr.SortBySize + " (" + tr.SortDesc + ")",
			keywords: "sort size bytes largest file 排序 文件大小 大小", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortBySize, true) },
		},
		{
			id: "cmd-sort-type", title: tr.MenuSortBy + ": " + tr.SortByType,
			keywords: "sort type format extension 排序 格式 类型 扩展名", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(app.SortByType, false) },
		},
		{
			id: "cmd-sort-dir", title: tr.MenuSortBy + ": " + tr.SortAsc + " / " + tr.SortDesc,
			keywords: "sort reverse ascending descending direction 排序 升序 降序 反转", needsImage: true,
			run: func(_ *myui.Context) { st.SetSort(st.Settings.SortMode, !st.Settings.SortDesc) },
		},
		{
			id: "cmd-save", title: tr.CmdSaveCopy, shortcut: a.scLabel(app.ShortcutSave),
			keywords: "save export 保存 导出", needsImage: true,
			run: a.requestSave,
		},
		{
			id: "cmd-copypath", title: tr.CmdCopyPath,
			keywords: "copy path location 复制 路径", needsImage: true,
			run: func(c *myui.Context) {
				if p := a.activeTargetPath(); p != "" {
					c.WriteClipboard(archive.ContainerPath(p))
					c.Toast(tr.ToastCopiedPath)
				}
			},
		},
		{
			id: "cmd-reveal", title: func() string {
				if p := a.activeTargetPath(); archive.IsVirtualPath(p) || (!st.Compare.Active && st.Playlist.IsArchive()) {
					return tr.MenuShowArchiveInFolder
				}
				return tr.CmdShowInFolder
			}(),
			keywords: "show reveal folder explorer finder archive 文件夹 显示 定位 压缩包", needsImage: true,
			run: func(_ *myui.Context) {
				if p := a.activeTargetPath(); p != "" && st.Host != nil {
					st.Host.ShowInFolder(archive.ContainerPath(p))
				}
			},
		},
		{
			id: "cmd-closeimg", title: tr.CmdCloseImage,
			keywords: "close image welcome home 关闭 图片 主页", needsImage: true,
			run: func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.CloseImage() }) },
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

	if st.Compare.Active {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-compare-focus", title: tr.CmdCompareSwitchFocus, shortcut: a.scLabel(app.ShortcutCompareFocus),
				keywords: "compare focus slot a b c d switch 对比 焦点 切换 槽位", needsImage: true,
				run: func(c *myui.Context) {
					nextSlot := st.CycleCompareFocus()
					c.Toast(fmt.Sprintf(tr.ToastCompareFocusFmt, compareSlotTag(nextSlot)))
				},
			},
			paletteEntry{
				id: "cmd-compare-layout", title: tr.CmdCompareToggleLayout, shortcut: a.scLabel(app.ShortcutCompareLayout),
				keywords: "compare layout side by side split curtain top bottom quad 2x2 对比 并排 卷帘 上下 四图", needsImage: true,
				run: func(_ *myui.Context) {
					a.toggleCompareLayout(st.StageW, st.StageH, st.ActiveInsets())
				},
			},
			paletteEntry{
				id: "cmd-compare-diff", title: tr.CmdCompareDiff, shortcut: a.scLabel(app.ShortcutCompareDiff),
				keywords: "compare diff heatmap difference thermal 对比 差异 热力图", needsImage: true,
				run: func(c *myui.Context) {
					a.toggleCompareDiffHeatmap(c, st.StageW, st.StageH, st.ActiveInsets())
				},
			},
			paletteEntry{
				id: "cmd-compare-sync", title: tr.CmdCompareToggleSync, shortcut: a.scLabel(app.ShortcutCompareSync),
				keywords: "compare sync lock zoom pan 对比 同步 缩放", needsImage: true,
				run: func(c *myui.Context) {
					st.Compare.SyncLock = !st.Compare.SyncLock
					if st.Compare.SyncLock {
						pW, pH := comparePaneSize(st.Compare.Layout, st.StageW, st.StageH)
						pIns := comparePaneInsets(st.Compare.Layout, st.ActiveInsets(), st.PureCanvas)
						a.syncComparePartner(st.Compare.Focus, pW, pH, pIns)
						c.Toast(tr.ToastCompareSyncOn)
					} else {
						c.Toast(tr.ToastCompareSyncOff)
					}
				},
			},
			paletteEntry{
				id: "cmd-compare-swap", title: tr.CmdCompareSwap, shortcut: a.scLabel(app.ShortcutCompareSwap),
				keywords: "compare swap ab 对比 交换", needsImage: true,
				run: func(c *myui.Context) {
					st.SwapCompareSlots()
					c.Toast(tr.ToastCompareSwapped)
				},
			},
			paletteEntry{
				id: "cmd-compare-pick-b", title: tr.CmdComparePickB,
				keywords: "compare replace pick b file 对比 替换 选择", needsImage: true,
				run: func(_ *myui.Context) {
					a.openCompareFilePicker(app.CompareSlotB)
				},
			},
		)
	}

	if _, ast, _ := a.activeAsset(); ast != nil && ast.AnimDecoder != nil {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-anim-speed", title: tr.AnimSpeedLabel,
				subtitle: fmt.Sprintf("%.2g×", st.EffectiveAnimSpeed()),
				keywords: "animation speed rate gif webp apng 动图 倍速 播放速度", needsImage: true,
				run: func(c *myui.Context) { a.cycleAnimSpeed(c) },
			},
			paletteEntry{
				id: "cmd-anim-export-frame", title: animExportCurrentFrameLabel(st.Lang),
				keywords: "animation export current frame png gif webp 动图 导出 当前帧", needsImage: true,
				run: func(_ *myui.Context) { a.exportCurrentAnimFrame() },
			},
			paletteEntry{
				id: "cmd-anim-export-all", title: tr.CmdExportAnimFrames,
				keywords: "animation export all frames extract png sequence gif webp 动图 拆帧 导出 全部帧", needsImage: true,
				run: func(_ *myui.Context) { a.exportAllAnimFrames() },
			},
		)
	}

	if !st.Playlist.IsArchive() && !st.Compare.Active {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-quick-triage", title: tr.CmdQuickTriage, shortcut: a.scLabel(app.ShortcutQuickTriage),
				keywords: "triage classify move copy folder slot 快捷 归档 分类 移动 复制 目录", needsImage: true,
				run: func(_ *myui.Context) { a.openQuickTriage() },
			},
			paletteEntry{
				id: "cmd-strip-metadata", title: tr.CmdStripMetadata,
				keywords: "strip metadata exif gps privacy clean 剥离 清除 隐私 元数据", needsImage: true,
				run: func(_ *myui.Context) { a.requestStripMetadata(a.activeTargetPath()) },
			},
			paletteEntry{
				id: "cmd-rename", title: tr.MenuRenameFile, shortcut: a.scLabel(app.ShortcutRenameFile),
				keywords: "rename file f2 重命名 改名", needsImage: true,
				run: func(_ *myui.Context) { a.openRenameModal() },
			},
			paletteEntry{
				id: "cmd-trash", title: tr.CmdTrashFile, shortcut: a.scLabel(app.ShortcutTrashFile),
				keywords: "trash delete recycle remove 删除 回收站", needsImage: true,
				run: a.requestTrashCurrent,
			},
			paletteEntry{
				id: "cmd-perm-delete", title: tr.MenuPermDelete, shortcut: a.scLabel(app.ShortcutPermDelete),
				keywords: "permanent delete remove disk shift 永久 删除", needsImage: true,
				run: a.requestPermDeleteCurrent,
			},
		)
	}

	if a.canSetWallpaper() {
		allCmds = append(allCmds, paletteEntry{
			id: "cmd-wallpaper", title: tr.MenuSetWallpaper,
			keywords: "wallpaper desktop background crop 设为 壁纸 桌面 裁剪", needsImage: true,
			run: a.openWallpaperModal,
		})
	}
	if a.canPrintImage() {
		allCmds = append(allCmds, paletteEntry{
			id: "cmd-print", title: tr.MenuPrintImage, shortcut: a.scLabel(app.ShortcutPrint),
			keywords: "print photo 打印", needsImage: true,
			run: a.printCurrentImage,
		})
	}
	if a.canOpenWith() && !st.Playlist.IsArchive() {
		allCmds = append(allCmds, paletteEntry{
			id: "cmd-openwith", title: tr.MenuOpenWith,
			keywords: "open with external editor 打开方式", needsImage: true,
			run: a.openCurrentWithDialog,
		})
	}

	if a.isEditingMode() {
		allCmds = append(allCmds,
			paletteEntry{
				id: "cmd-copy-recipe", title: tr.CopyRecipeBtn, shortcut: a.scLabel(app.ShortcutCopyRecipe),
				keywords: "copy recipe grade preset 复制 调色 配方", needsImage: true,
				run: a.copyColorRecipe,
			},
			paletteEntry{
				id: "cmd-paste-recipe", title: tr.PasteRecipeBtn, shortcut: a.scLabel(app.ShortcutPasteRecipe),
				keywords: "paste recipe grade preset 粘贴 调色 配方", needsImage: true,
				run: a.pasteColorRecipe,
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
	if q == "" {
		recent := a.recentSnapshot()
		for i, it := range recent {
			it := it
			name := filepath.Base(it.Path)
			if name == "" || name == "." {
				name = it.Path
			}
			sub := tr.RecentHeading
			if it.IsDir {
				sub = tr.RecentHeading + " · DIR"
			}
			out = append(out, paletteEntry{
				id:       fmt.Sprintf("recent-%d", i),
				title:    name,
				subtitle: sub,
				isFile:   true,
				run: func(_ *myui.Context) {
					if !st.HasImage() {
						a.openTargetsInCurrentWindow([]string{it.Path})
					} else {
						a.requestOpenTargets([]string{it.Path})
					}
				},
			})
		}
		if len(recent) > 0 {
			out = append(out, paletteEntry{
				id:       "recent-clear",
				title:    tr.RecentClearBtn,
				subtitle: tr.RecentHeading,
				run:      a.clearRecentHistory,
			})
		}
	}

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
