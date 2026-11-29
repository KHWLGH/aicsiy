package i18n

import "strings"

// Lang identifies a supported UI language.
type Lang uint8

const (
	LangZH Lang = iota // 简体中文
	LangEN             // English
)

// Code returns the BCP-47 language tag.
func (l Lang) Code() string {
	if l == LangEN {
		return "en"
	}
	return "zh-Hans"
}

// DisplayName returns the native display name of the language.
func (l Lang) DisplayName() string {
	if l == LangEN {
		return "English"
	}
	return "简体中文"
}

// Next toggles between Simplified Chinese and English.
func (l Lang) Next() Lang {
	if l == LangZH {
		return LangEN
	}
	return LangZH
}

// DetectFromTags picks LangZH if any preferred language tag starts with "zh", else LangEN.
// If tags is empty, defaults to LangZH.
func DetectFromTags(tags []string) Lang {
	if len(tags) == 0 {
		return LangZH
	}
	for _, t := range tags {
		lt := strings.ToLower(strings.TrimSpace(t))
		if strings.HasPrefix(lt, "zh") {
			return LangZH
		}
		if strings.HasPrefix(lt, "en") {
			return LangEN
		}
	}
	return LangEN
}

// Strings holds every localized user-facing string in aicsiy.
type Strings struct {
	// Brand & Welcome
	BrandSubtitle   string
	WelcomeTagline  string
	OpenImageAction string
	OpenFolderBtn   string
	HintOpen        string
	HintPureCanvas  string
	HintQuickEdit   string
	HintCommands    string
	DecodingImage   string
	DecodeFailed    string
	ChooseAnother   string

	// Window controls
	WinMinimize string
	WinMaximize string
	WinRestore  string
	WinClose    string

	// Top bar & Navigation
	BackToInspect   string
	BackToHome      string
	EditedBadge     string
	Fit             string
	FitTip          string
	ActualSize      string
	ActualSizeTip   string
	Rotate          string
	RotateTip       string
	Pin             string
	PinTip          string
	Edit            string
	EditTip         string
	HoldPrefix      string
	HoldOriginal    string
	HoldOriginalTip string
	TitleClickTip   string
	ExitPureCanvas  string

	// Bottom dock (Inspect)
	PrevImageTip string
	NextImageTip string
	ZoomOutTip   string
	ZoomInTip    string
	ZoomPctTip   string
	InspectorTip string

	// Inspector Drawer
	EmptyInspector    string
	CopyResTip        string
	CopyFilenameTip   string
	CopyPathTip       string
	ExposureParamsTip string
	CameraLabel       string
	LensLabel         string
	CapturedLabel     string
	SVGNoteFmt        string
	ShortcutsHeading  string
	PureCanvasLabel   string
	QuickEditLabel    string
	PixelZoomLabel    string
	BackdropLabel     string
	CommandsLabel     string
	CopyImageLabel    string
	CopySwatchTip     string
	LanguageLabel     string

	// Quick Edit Drawer & Dock
	AspectHeading     string
	AspectFree        string
	AdjustHeading     string
	Exposure          string
	Contrast          string
	Warmth            string
	SliderResetTip    string
	Reset             string
	SaveCopy          string
	CropTool          string
	Rotate90Tool      string
	AnnotateTool      string
	CompareTool       string
	StraightenDialTip string
	OriginalBadge     string
	EditedBadgeShort  string

	// Annotate sub-panel
	AnnotateHeading string
	MarksCountFmt   string
	ToolArrow       string
	ToolBox         string
	ToolMarker      string
	ToolMosaic      string
	Undo            string
	Redo            string
	Clear           string
	DoneAnnotate    string

	// Command Palette
	CmdSearchPlaceholder string
	CmdNoResults         string
	CmdOpenImage         string
	CmdOpenFolder        string
	CmdCloseImage        string
	CmdToggleEdit        string
	CmdTogglePure        string
	CmdToggleInspector   string
	CmdTogglePin         string
	CmdFitStage          string
	CmdActualSize        string
	CmdRotateCW          string
	CmdRotateCCW         string
	CmdTogglePixel       string
	CmdCycleBg           string
	CmdCopyImage         string
	CmdSaveCopy          string
	CmdCopyPath          string
	CmdShowInFolder      string
	CmdTrashFile         string
	CmdSwitchLang        string

	// Context Menu sections & items
	MenuOpenImage      string
	MenuOpenFolder     string
	MenuShowInFolder   string
	MenuCopyImage      string
	MenuCopyPath       string
	MenuCopyName       string
	MenuFit            string
	MenuActual         string
	MenuRotateCW       string
	MenuRotateCCW      string
	MenuPixelZoom      string
	MenuQuickEdit      string
	MenuExitQuickEdit  string
	MenuSaveCopy       string
	MenuInspector      string
	MenuPureCanvas     string
	MenuExitPureCanvas string
	MenuPin            string
	MenuBackdrop       string
	MenuViewDarkroom   string
	MenuSwitchLang     string
	MenuCommandPalette string
	MenuCloseImage     string
	MenuMoveToTrash    string

	// Backdrop names
	BgAmbient    string
	BgDarkroom   string
	BgPureBlack  string
	BgChecker    string

	// Toasts
	ToastPinned        string
	ToastUnpinned      string
	ToastPixelOn       string
	ToastPixelOff      string
	ToastCopiedFmt     string
	ToastCopiedPath    string
	ToastCopyingImg    string
	ToastCopiedImg     string
	ToastSavingCopy    string
	ToastSavedCopyFmt  string
	ToastResetEdits    string
	ToastUndoAnn       string
	ToastRedoAnn       string
	ToastTrashedFmt    string
	ToastBackdropFmt   string
	ToastLangSwitched  string
	ToastCopyFailed    string
	ToastSaveFailed    string
	ToastTrashFailed   string

	// v0.6 Workspace Hierarchy & Quick Edit 3-Tabs
	TabCrop           string
	TabAdjust         string
	TabAnnotate       string
	SettingsBtn       string
	SettingsTip       string
	InfoBtn           string
	WelcomeFormats    string
	WelcomeDropHint   string
	HistogramHeading  string
	PaletteHeading    string
	MetadataHeading   string
	TransformHeading  string
	RotLeft           string
	RotRight          string
	FlipH             string
	FlipV             string
	AspectOrig        string
	StraightenHeading string
	ResetGeo          string
	ApplyCrop         string
	CroppedSizeFmt    string
	PresetsHeading    string
	PresetOrig        string
	PresetVivid       string
	PresetWarm        string
	PresetCool        string
	PresetMono        string
	PresetPunch       string
	Highlights        string
	Shadows           string
	Saturation        string
	ToolEllipse       string
	DeleteSelected    string
	SelectAnnHint     string
	SaveOverwrite     string
	SaveOverwriteTip  string
	ToastSavedOrigFmt string
	ToastDeletedAnn   string
	FilmstripTip      string
	FullscreenTip     string

	// Independent Settings Center
	SettingsTitle        string
	SettingsSubtitle     string
	CatAppearance        string
	CatViewing           string
	CatExport            string
	CatShortcuts         string
	SetLangTitle         string
	SetLangDesc          string
	SetLangAuto          string
	SetBgTitle           string
	SetBgDesc            string
	SetGlassTitle        string
	SetGlassDesc         string
	GlassStd             string
	GlassVivid           string
	GlassCrystal         string
	SetPinTitle          string
	SetPinDesc           string
	SetWheelTitle        string
	SetWheelDesc         string
	WheelOptZoom         string
	WheelOptNav          string
	SetDefZoomTitle      string
	SetDefZoomDesc       string
	DefZoomFit           string
	DefZoomActual        string
	SetPixelTitle        string
	SetPixelDesc         string
	SetFilmstripTitle    string
	SetFilmstripDesc     string
	SetMinimapTitle      string
	SetMinimapDesc       string
	SetExportFmtTitle    string
	SetExportFmtDesc     string
	ExportFmtAuto        string
	SetJpegQualTitle     string
	SetJpegQualDesc      string
	SetFormatsHeading    string
	SetResetDefaults     string
	ToastSettingsReset   string
	MenuSettings         string
	MenuFullscreen       string
	MenuFilmstrip        string
}

var zhStrings = Strings{
	BrandSubtitle:   "All I Can See Is You",
	WelcomeTagline:  "/ˈaɪ.siː/  ·  零遮挡液态玻璃暗房看图器",
	OpenImageAction: "打开图片或直接拖入窗口",
	OpenFolderBtn:   "打开文件夹",
	HintOpen:        "打开",
	HintPureCanvas:  "纯画布",
	HintQuickEdit:   "轻量快编",
	HintCommands:    "命令面板",
	DecodingImage:   "正在解码图像...",
	DecodeFailed:    "无法解码该图像",
	ChooseAnother:   "选择其他文件",

	WinMinimize: "最小化",
	WinMaximize: "最大化",
	WinRestore:  "还原窗口",
	WinClose:    "关闭窗口",

	BackToInspect:   "返回检视",
	BackToHome:      "关闭图片并返回主页",
	EditedBadge:     "已编辑",
	Fit:             "适应",
	FitTip:          "适应安全画幅 (0 / F)",
	ActualSize:      "1:1",
	ActualSizeTip:   "原始像素 100% (1)",
	Rotate:          "旋转",
	RotateTip:       "顺时针旋转 90° (R)",
	Pin:             "置顶",
	PinTip:          "窗口始终置顶 (P)",
	Edit:            "快编",
	EditTip:         "原地进入轻量快编 (E)",
	HoldPrefix:      "按住",
	HoldOriginal:    "对比原图",
	HoldOriginalTip: "按住 \\ 键或按住此按钮瞬间闪回未修原图",
	TitleClickTip:   "点击快速切换同目录图片 (Ctrl+K)",
	ExitPureCanvas:  "退出纯画布 (Tab)",

	PrevImageTip: "上一张 (← / A)",
	NextImageTip: "下一张 (→ / D)",
	ZoomOutTip:   "缩小 (-)",
	ZoomInTip:    "放大 (+)",
	ZoomPctTip:   "点击切换适应窗口 / 1:1",
	InspectorTip: "展开 / 收起右侧检查器 (I)",

	EmptyInspector:    "打开图片即可提取主色卡与 EXIF 参数。",
	CopyResTip:        "点击复制分辨率",
	CopyFilenameTip:   "点击复制文件名",
	CopyPathTip:       "点击复制完整路径：",
	ExposureParamsTip: "点击复制拍摄参数",
	CameraLabel:       "机身",
	LensLabel:         "镜头",
	CapturedLabel:     "拍摄时间",
	SVGNoteFmt:        "SVG 提示：%d 项特性未渲染",
	ShortcutsHeading:  "快捷操作",
	PureCanvasLabel:   "纯画布模式",
	QuickEditLabel:    "轻量快编",
	PixelZoomLabel:    "像素锐利放大",
	BackdropLabel:     "切换暗房底色",
	CommandsLabel:     "命令面板",
	CopyImageLabel:    "复制合成图",
	CopySwatchTip:     "点击复制色值 ",
	LanguageLabel:     "界面语言",

	AspectHeading:     "裁剪比例",
	AspectFree:        "自由",
	AdjustHeading:     "光色调节",
	Exposure:          "曝光",
	Contrast:          "对比度",
	Warmth:            "色温",
	SliderResetTip:    "双击瞬间归零",
	Reset:             "重置",
	SaveCopy:          "另存副本",
	CropTool:          "裁剪",
	Rotate90Tool:      "旋转 90°",
	AnnotateTool:      "标注",
	CompareTool:       "分屏对比",
	StraightenDialTip: "左右拖动校直 (-15° ~ +15°) · ±0.3° 磁吸归零 · 双击复位",
	OriginalBadge:     "原图",
	EditedBadgeShort:  "调色后",

	AnnotateHeading: "矢量快标",
	MarksCountFmt:   "%d 处标注",
	ToolArrow:       "箭头",
	ToolBox:         "方框",
	ToolMarker:      "荧光笔",
	ToolMosaic:      "马赛克",
	Undo:            "撤销",
	Redo:            "重做",
	Clear:           "清空",
	DoneAnnotate:    "完成标注",

	CmdSearchPlaceholder: "搜索同目录图片或输入命令...",
	CmdNoResults:         "未找到匹配的命令或图片",
	CmdOpenImage:         "打开图片...",
	CmdOpenFolder:        "打开文件夹...",
	CmdCloseImage:        "关闭当前图片（返回欢迎页）",
	CmdToggleEdit:        "进入 / 退出轻量快编",
	CmdTogglePure:        "切换纯画布模式（眼里只有你）",
	CmdToggleInspector:   "展开 / 收起右侧检查器",
	CmdTogglePin:         "切换窗口置顶",
	CmdFitStage:          "适应安全画幅",
	CmdActualSize:        "原始像素 1:1",
	CmdRotateCW:          "顺时针旋转 90°",
	CmdRotateCCW:         "逆时针旋转 90°",
	CmdTogglePixel:       "切换像素锐利放大",
	CmdCycleBg:           "切换暗房背景（氛围微光 / 纯炭灰 / 纯黑 / 棋盘格）",
	CmdCopyImage:         "复制合成图到剪贴板",
	CmdSaveCopy:          "另存编辑副本...",
	CmdCopyPath:          "复制当前文件完整路径",
	CmdShowInFolder:      "在文件资源管理器中显示",
	CmdTrashFile:         "移至回收站",
	CmdSwitchLang:        "切换界面语言（简体中文 / English）",

	MenuOpenImage:      "打开图片...",
	MenuOpenFolder:     "打开文件夹...",
	MenuShowInFolder:   "在资源管理器中显示",
	MenuCopyImage:      "复制图片",
	MenuCopyPath:       "复制文件路径",
	MenuCopyName:       "复制文件名",
	MenuFit:            "适应窗口",
	MenuActual:         "原始尺寸 1:1",
	MenuRotateCW:       "顺时针旋转 90°",
	MenuRotateCCW:      "逆时针旋转 90°",
	MenuPixelZoom:      "像素锐利放大",
	MenuQuickEdit:      "进入轻量快编",
	MenuExitQuickEdit:  "返回看图检视",
	MenuSaveCopy:       "另存副本...",
	MenuInspector:      "显示 / 隐藏检查器",
	MenuPureCanvas:     "进入纯画布模式",
	MenuExitPureCanvas: "退出纯画布模式",
	MenuPin:            "窗口置顶",
	MenuBackdrop:       "切换暗房底色",
	MenuViewDarkroom:   "视图与暗房",
	MenuSwitchLang:     "Language: English",
	MenuCommandPalette: "打开命令面板",
	MenuCloseImage:     "关闭图片（返回主页）",
	MenuMoveToTrash:    "移至回收站",

	BgAmbient:   "液态微光暗房",
	BgDarkroom:  "无色偏炭灰",
	BgPureBlack: "极夜纯黑",
	BgChecker:   "透明棋盘格",

	ToastPinned:       "已开启窗口置顶",
	ToastUnpinned:     "已取消窗口置顶",
	ToastPixelOn:      "已开启像素风锐利放大",
	ToastPixelOff:     "已切换平滑插值缩放",
	ToastCopiedFmt:    "已复制 %s",
	ToastCopiedPath:   "已复制文件完整路径",
	ToastCopyingImg:   "正在合成图片到剪贴板...",
	ToastCopiedImg:    "已复制合成图到剪贴板",
	ToastSavingCopy:   "正在保存编辑副本...",
	ToastSavedCopyFmt: "已另存副本：%s",
	ToastResetEdits:   "已重置全部快编调整",
	ToastUndoAnn:      "已撤销上一笔标注",
	ToastRedoAnn:      "已重做标注",
	ToastTrashedFmt:   "已移至回收站：%s",
	ToastBackdropFmt:  "暗房底色：%s",
	ToastLangSwitched: "已切换语言：简体中文",
	ToastCopyFailed:   "复制失败：",
	ToastSaveFailed:   "保存失败：",
	ToastTrashFailed:  "删除失败：",

	TabCrop:           "裁剪构图",
	TabAdjust:         "光色调节",
	TabAnnotate:       "矢量标注",
	SettingsBtn:       "设置",
	SettingsTip:       "打开独立设置中心 (Ctrl+,)",
	InfoBtn:           "信息",
	WelcomeFormats:    "原生零依赖支持 PNG · JPG · WebP · AVIF · HEIC · JXL · EXR · SVG · GIF/APNG · 9 大相机 RAW",
	WelcomeDropHint:   "拖放任意图片或文件夹至此，瞬间开启 120Hz 暗房检视",
	HistogramHeading:  "实时光色直方图",
	PaletteHeading:    "Oklab 感知主色卡",
	MetadataHeading:   "图像与 EXIF 参数",
	TransformHeading:  "旋转与镜像",
	RotLeft:           "左转 90°",
	RotRight:          "右转 90°",
	FlipH:             "水平翻转",
	FlipV:             "垂直翻转",
	AspectOrig:        "原比例",
	StraightenHeading: "水平校直",
	ResetGeo:          "重置裁剪与角度",
	ApplyCrop:         "预览裁剪效果",
	CroppedSizeFmt:    "输出画幅：%d × %d px",
	PresetsHeading:    "暗房胶片预设",
	PresetOrig:        "原片",
	PresetVivid:       "通透",
	PresetWarm:        "暖阳",
	PresetCool:        "冷冽",
	PresetMono:        "银盐黑白",
	PresetPunch:       "高反差",
	Highlights:        "高光",
	Shadows:           "阴影",
	Saturation:        "饱和度",
	ToolEllipse:       "椭圆",
	DeleteSelected:    "删除选中",
	SelectAnnHint:     "提示：点击已有标注可选中拖拽移动，按 Delete 删除",
	SaveOverwrite:     "覆盖原图",
	SaveOverwriteTip:  "原子写入覆盖当前文件 (Ctrl+Shift+S)",
	ToastSavedOrigFmt: "已安全覆盖保存：%s",
	ToastDeletedAnn:   "已删除选中标注",
	FilmstripTip:      "展开 / 收起底部胶片缩略图条 (T)",
	FullscreenTip:     "切换沉浸全屏 (F11)",

	SettingsTitle:      "设置中心",
	SettingsSubtitle:   "自定义暗房外观、看图操控与导出偏好（自动持久保存）",
	CatAppearance:      "外观与暗房",
	CatViewing:         "看图与操控",
	CatExport:          "快编与导出",
	CatShortcuts:       "快捷键与格式",
	SetLangTitle:       "界面语言",
	SetLangDesc:        "即时切换全界面、右键菜单与系统对话框语言",
	SetLangAuto:        "跟随系统",
	SetBgTitle:         "暗房画布底色",
	SetBgDesc:          "检视图片时的默认无色偏背景风格 (快捷键 B 循环切换)",
	SetGlassTitle:      "液态玻璃光学质感",
	SetGlassDesc:       "调节悬浮胶囊、抽屉与半圆透镜的折射清晰度与边光强度",
	GlassStd:           "沉稳雾面",
	GlassVivid:         "灵动折射",
	GlassCrystal:       "冰晶高透",
	SetPinTitle:        "窗口始终置顶",
	SetPinDesc:         "将看图窗口固定在所有桌面窗口最前方作为参考图 (P)",
	SetWheelTitle:      "鼠标滚轮默认行为",
	SetWheelDesc:       "画布上直接滚动滚轮时的动作（按住 Ctrl+滚轮 始终缩放）",
	WheelOptZoom:       "光标锚点缩放",
	WheelOptNav:        "切换上下张图片",
	SetDefZoomTitle:    "打开图片默认缩放",
	SetDefZoomDesc:     "切换图片时的初始画幅适配策略",
	DefZoomFit:         "适应安全画幅 (0% 遮挡)",
	DefZoomActual:      "1:1 原始像素",
	SetPixelTitle:      "像素风锐利放大",
	SetPixelDesc:       "放大查看像素画或 UI 截图时禁用平滑插值，显示锐利像素晶格 (Z)",
	SetFilmstripTitle:  "底部胶片缩略图条",
	SetFilmstripDesc:   "浏览多图文件夹时在底部展示快速切图胶片预览栏 (T)",
	SetMinimapTitle:    "放大漫游小地图",
	SetMinimapDesc:     "放大超过画幅时在右下角显示可拖拽定位全局导航器",
	SetExportFmtTitle:  "默认另存格式",
	SetExportFmtDesc:   "快编另存副本时的首选编码格式",
	ExportFmtAuto:      "跟随原图",
	SetJpegQualTitle:   "JPEG 导出品质",
	SetJpegQualDesc:    "导出 JPG 时的压缩质量百分比",
	SetFormatsHeading:  "纯 Go 零 CGo 原生解码矩阵 (共 28 种格式)",
	SetResetDefaults:   "恢复默认设置",
	ToastSettingsReset: "已恢复全部默认设置",
	MenuSettings:       "设置中心...",
	MenuFullscreen:     "全屏模式",
	MenuFilmstrip:      "底部胶片缩略图条",
}

var enStrings = Strings{
	BrandSubtitle:   "All I Can See Is You",
	WelcomeTagline:  "/ˈaɪ.siː/  ·  Zero-Occlusion Liquid Glass Darkroom Viewer",
	OpenImageAction: "Open Image or Drop Files Here",
	OpenFolderBtn:   "Open Folder",
	HintOpen:        "Open",
	HintPureCanvas:  "Pure Canvas",
	HintQuickEdit:   "Quick Edit",
	HintCommands:    "Commands",
	DecodingImage:   "Decoding image...",
	DecodeFailed:    "Unable to decode image",
	ChooseAnother:   "Choose Another File",

	WinMinimize: "Minimize",
	WinMaximize: "Maximize",
	WinRestore:  "Restore",
	WinClose:    "Close",

	BackToInspect:   "Done",
	BackToHome:      "Close image & return home",
	EditedBadge:     "Edited",
	Fit:             "Fit",
	FitTip:          "Fit to safe stage (0 / F)",
	ActualSize:      "1:1",
	ActualSizeTip:   "Actual pixels 100% (1)",
	Rotate:          "Rotate",
	RotateTip:       "Rotate 90° clockwise (R)",
	Pin:             "Pin",
	PinTip:          "Keep window always on top (P)",
	Edit:            "Edit",
	EditTip:         "Enter Quick Edit mode (E)",
	HoldPrefix:      "Hold",
	HoldOriginal:    "Original",
	HoldOriginalTip: "Hold \\ key or press to preview unedited original",
	TitleClickTip:   "Click to jump to another image in folder (Ctrl+K)",
	ExitPureCanvas:  "Exit Pure Canvas (Tab)",

	PrevImageTip: "Previous image (← / A)",
	NextImageTip: "Next image (→ / D)",
	ZoomOutTip:   "Zoom out (-)",
	ZoomInTip:    "Zoom in (+)",
	ZoomPctTip:   "Click to toggle Fit / 1:1",
	InspectorTip: "Toggle inspector sidebar (I)",

	EmptyInspector:    "Open an image to inspect its palette & EXIF metadata.",
	CopyResTip:        "Click to copy resolution",
	CopyFilenameTip:   "Click to copy file name",
	CopyPathTip:       "Click to copy full path: ",
	ExposureParamsTip: "Click to copy exposure settings",
	CameraLabel:       "Camera",
	LensLabel:         "Lens",
	CapturedLabel:     "Captured",
	SVGNoteFmt:        "SVG note: %d unsupported feature(s)",
	ShortcutsHeading:  "Keyboard Shortcuts",
	PureCanvasLabel:   "Pure Canvas",
	QuickEditLabel:    "Quick Edit",
	PixelZoomLabel:    "Pixelated Zoom",
	BackdropLabel:     "Cycle Backdrop",
	CommandsLabel:     "Command Palette",
	CopyImageLabel:    "Copy Image",
	CopySwatchTip:     "Click to copy ",
	LanguageLabel:     "Language",

	AspectHeading:     "Aspect",
	AspectFree:        "Free",
	AdjustHeading:     "Adjustments",
	Exposure:          "Exposure",
	Contrast:          "Contrast",
	Warmth:            "Warmth",
	SliderResetTip:    "Double-click to reset to 0",
	Reset:             "Reset",
	SaveCopy:          "Save Copy",
	CropTool:          "Crop",
	Rotate90Tool:      "Rotate 90°",
	AnnotateTool:      "Annotate",
	CompareTool:       "Compare",
	StraightenDialTip: "Drag to straighten (-15° to +15°) · ±0.3° magnetic zero · Double-click to reset",
	OriginalBadge:     "Original",
	EditedBadgeShort:  "Edited",

	AnnotateHeading: "Annotate",
	MarksCountFmt:   "%d mark(s)",
	ToolArrow:       "Arrow",
	ToolBox:         "Box",
	ToolMarker:      "Marker",
	ToolMosaic:      "Mosaic",
	Undo:            "Undo",
	Redo:            "Redo",
	Clear:           "Clear",
	DoneAnnotate:    "Done Annotating",

	CmdSearchPlaceholder: "Jump to image or run command...",
	CmdNoResults:         "No matching commands or images",
	CmdOpenImage:         "Open Image...",
	CmdOpenFolder:        "Open Folder...",
	CmdCloseImage:        "Close Image (Return Home)",
	CmdToggleEdit:        "Toggle Quick Edit Mode",
	CmdTogglePure:        "Toggle Pure Canvas (All I Can See Is You)",
	CmdToggleInspector:   "Toggle Inspector Sidebar",
	CmdTogglePin:         "Toggle Pin Always On Top",
	CmdFitStage:          "Fit to Safe Stage",
	CmdActualSize:        "Actual Size 1:1",
	CmdRotateCW:          "Rotate 90° Clockwise",
	CmdRotateCCW:         "Rotate 90° Counter-Clockwise",
	CmdTogglePixel:       "Toggle Pixelated Crisp Zoom",
	CmdCycleBg:           "Cycle Darkroom Backdrop (Ambient / Charcoal / Black / Checker)",
	CmdCopyImage:         "Copy Edited Image to Clipboard",
	CmdSaveCopy:          "Save Edited Copy...",
	CmdCopyPath:          "Copy Current File Path",
	CmdShowInFolder:      "Reveal in File Explorer",
	CmdTrashFile:         "Move to Trash",
	CmdSwitchLang:        "Switch Language (简体中文 / English)",

	MenuOpenImage:      "Open Image...",
	MenuOpenFolder:     "Open Folder...",
	MenuShowInFolder:   "Reveal in Explorer",
	MenuCopyImage:      "Copy Image",
	MenuCopyPath:       "Copy File Path",
	MenuCopyName:       "Copy File Name",
	MenuFit:            "Fit to Window",
	MenuActual:         "Actual Size 1:1",
	MenuRotateCW:       "Rotate 90° CW",
	MenuRotateCCW:      "Rotate 90° CCW",
	MenuPixelZoom:      "Pixelated Crisp Zoom",
	MenuQuickEdit:      "Quick Edit",
	MenuExitQuickEdit:  "Return to Inspect",
	MenuSaveCopy:       "Save Edited Copy...",
	MenuInspector:      "Toggle Inspector",
	MenuPureCanvas:     "Pure Canvas Mode",
	MenuExitPureCanvas: "Exit Pure Canvas",
	MenuPin:            "Pin Always On Top",
	MenuBackdrop:       "Darkroom Backdrop",
	MenuViewDarkroom:   "View & Darkroom",
	MenuSwitchLang:     "切换语言：简体中文",
	MenuCommandPalette: "Command Palette",
	MenuCloseImage:     "Close Image (Home)",
	MenuMoveToTrash:    "Move to Trash",

	BgAmbient:   "Ambient Glass Darkroom",
	BgDarkroom:  "Neutral Charcoal",
	BgPureBlack: "Pure Black",
	BgChecker:   "Transparency Checker",

	ToastPinned:       "Pinned always on top",
	ToastUnpinned:     "Unpinned",
	ToastPixelOn:      "Pixelated crisp zoom ON",
	ToastPixelOff:     "Smooth zoom ON",
	ToastCopiedFmt:    "Copied %s",
	ToastCopiedPath:   "Copied file path",
	ToastCopyingImg:   "Copying image...",
	ToastCopiedImg:    "Copied image to clipboard",
	ToastSavingCopy:   "Saving copy...",
	ToastSavedCopyFmt: "Saved copy: %s",
	ToastResetEdits:   "Reset all edits",
	ToastUndoAnn:      "Undo annotation",
	ToastRedoAnn:      "Redo annotation",
	ToastTrashedFmt:   "Moved to trash: %s",
	ToastBackdropFmt:  "Backdrop: %s",
	ToastLangSwitched: "Language: English",
	ToastCopyFailed:   "Copy failed: ",
	ToastSaveFailed:   "Save failed: ",
	ToastTrashFailed:  "Trash failed: ",

	TabCrop:           "Crop & Geo",
	TabAdjust:         "Light & Color",
	TabAnnotate:       "Annotate",
	SettingsBtn:       "Settings",
	SettingsTip:       "Open Settings Center (Ctrl+,)",
	InfoBtn:           "Info",
	WelcomeFormats:    "Zero-CGo Native Support: PNG · JPG · WebP · AVIF · HEIC · JXL · EXR · SVG · GIF/APNG · 9 Camera RAWs",
	WelcomeDropHint:   "Drop any image or folder here for instant 120Hz darkroom inspection",
	HistogramHeading:  "Live RGB Histogram",
	PaletteHeading:    "Oklab Dominant Palette",
	MetadataHeading:   "Image & EXIF Metadata",
	TransformHeading:  "Rotate & Flip",
	RotLeft:           "Rotate -90°",
	RotRight:          "Rotate +90°",
	FlipH:             "Flip H",
	FlipV:             "Flip V",
	AspectOrig:        "Original",
	StraightenHeading: "Straighten",
	ResetGeo:          "Reset Geometry",
	ApplyCrop:         "Preview Crop",
	CroppedSizeFmt:    "Output: %d × %d px",
	PresetsHeading:    "Darkroom Presets",
	PresetOrig:        "Original",
	PresetVivid:       "Vivid",
	PresetWarm:        "Golden",
	PresetCool:        "Nordic",
	PresetMono:        "Silver B&W",
	PresetPunch:       "Punchy",
	Highlights:        "Highlights",
	Shadows:           "Shadows",
	Saturation:        "Saturation",
	ToolEllipse:       "Ellipse",
	DeleteSelected:    "Delete",
	SelectAnnHint:     "Tip: Click any mark to select & move, press Delete to remove",
	SaveOverwrite:     "Overwrite",
	SaveOverwriteTip:  "Atomically overwrite current file (Ctrl+Shift+S)",
	ToastSavedOrigFmt: "Saved in place: %s",
	ToastDeletedAnn:   "Deleted selected annotation",
	FilmstripTip:      "Toggle bottom thumbnail filmstrip (T)",
	FullscreenTip:     "Toggle fullscreen (F11)",

	SettingsTitle:      "Settings",
	SettingsSubtitle:   "Customize darkroom optics, navigation controls & export defaults (auto-saved)",
	CatAppearance:      "Appearance",
	CatViewing:         "Viewing & Input",
	CatExport:          "Edit & Export",
	CatShortcuts:       "Shortcuts & Codecs",
	SetLangTitle:       "Interface Language",
	SetLangDesc:        "Switch UI, context menus, and native dialogs immediately",
	SetLangAuto:        "System Auto",
	SetBgTitle:         "Darkroom Backdrop",
	SetBgDesc:          "Default neutral canvas backdrop behind images (Shortcut: B)",
	SetGlassTitle:      "Liquid Glass Optics",
	SetGlassDesc:       "Adjust refraction clarity and specular rim brilliance across floating chrome",
	GlassStd:           "Smoked Matte",
	GlassVivid:         "Vivid Refraction",
	GlassCrystal:       "Crystal Clear",
	SetPinTitle:        "Always On Top",
	SetPinDesc:         "Keep viewer pinned above other desktop windows as a reference board (P)",
	SetWheelTitle:      "Mouse Wheel Action",
	SetWheelDesc:       "Primary wheel gesture over the canvas (Ctrl+Wheel always zooms)",
	WheelOptZoom:       "Cursor-Anchored Zoom",
	WheelOptNav:        "Previous / Next Image",
	SetDefZoomTitle:    "Initial Zoom Mode",
	SetDefZoomDesc:     "Default framing strategy when opening or switching images",
	DefZoomFit:         "Fit Safe Stage (0% Occlusion)",
	DefZoomActual:      "1:1 Actual Pixels",
	SetPixelTitle:      "Pixelated Crisp Upscale",
	SetPixelDesc:       "Use nearest-neighbor crisp pixel grid instead of smooth interpolation (Z)",
	SetFilmstripTitle:  "Bottom Filmstrip",
	SetFilmstripDesc:   "Show floating thumbnail strip when browsing multi-image folders (T)",
	SetMinimapTitle:    "Zoom Navigator Minimap",
	SetMinimapDesc:     "Show interactive corner viewport minimap when zoomed beyond Fit",
	SetExportFmtTitle:  "Default Export Format",
	SetExportFmtDesc:   "Preferred file format when saving an edited copy",
	ExportFmtAuto:      "Match Source",
	SetJpegQualTitle:   "JPEG Export Quality",
	SetJpegQualDesc:    "Compression quality percentage for JPEG exports",
	SetFormatsHeading:  "Pure-Go Zero-CGo Codec Matrix (28 Formats)",
	SetResetDefaults:   "Restore Defaults",
	ToastSettingsReset: "Restored factory default settings",
	MenuSettings:       "Settings...",
	MenuFullscreen:     "Fullscreen",
	MenuFilmstrip:      "Bottom Filmstrip",
}

// Get returns the full localized string table for lang.
func Get(lang Lang) *Strings {
	if lang == LangEN {
		return &enStrings
	}
	return &zhStrings
}
