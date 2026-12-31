package i18n

import (
	"runtime"
	"strings"
)

// Lang identifies a supported UI language.
type Lang uint8

const (
	LangZH   Lang = iota // 简体中文 (zh-Hans)
	LangZHTW             // 繁體中文 (zh-Hant)
	LangEN               // English (en)
	LangJA               // 日本語 (ja)
)

var allLangs = [...]Lang{LangZH, LangZHTW, LangEN, LangJA}

// AllLangs returns all supported UI languages in canonical display/cycle order.
func AllLangs() []Lang {
	out := make([]Lang, len(allLangs))
	copy(out, allLangs[:])
	return out
}

// Code returns the BCP-47 language tag.
func (l Lang) Code() string {
	switch l {
	case LangZHTW:
		return "zh-Hant"
	case LangEN:
		return "en"
	case LangJA:
		return "ja"
	default:
		return "zh-Hans"
	}
}

// DisplayName returns the native display name of the language.
func (l Lang) DisplayName() string {
	switch l {
	case LangZHTW:
		return "繁體中文"
	case LangEN:
		return "English"
	case LangJA:
		return "日本語"
	default:
		return "简体中文"
	}
}

// ParseLangCode parses a BCP-47 / POSIX language tag or alias into a supported Lang.
// Normalizes "zh", "zh-CN", "zh-SG", "zh-Hans" -> LangZH;
// "zh-TW", "zh-HK", "zh-MO", "zh-Hant" -> LangZHTW;
// "en", "en-*" -> LangEN; "ja", "ja-*" -> LangJA.
func ParseLangCode(raw string) (Lang, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return LangZH, false
	}
	s = strings.ReplaceAll(s, "_", "-")
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	switch {
	case s == "zh-hant", strings.HasPrefix(s, "zh-hant-"),
		s == "zh-tw", strings.HasPrefix(s, "zh-tw-"),
		s == "zh-hk", strings.HasPrefix(s, "zh-hk-"),
		s == "zh-mo", strings.HasPrefix(s, "zh-mo-"):
		return LangZHTW, true
	case s == "zh", s == "zh-hans", strings.HasPrefix(s, "zh-hans-"),
		s == "zh-cn", strings.HasPrefix(s, "zh-cn-"),
		s == "zh-sg", strings.HasPrefix(s, "zh-sg-"),
		strings.HasPrefix(s, "zh-"):
		return LangZH, true
	case s == "ja", strings.HasPrefix(s, "ja-"):
		return LangJA, true
	case s == "en", strings.HasPrefix(s, "en-"):
		return LangEN, true
	default:
		return LangEN, false
	}
}

// Next cycles through all supported UI languages.
func (l Lang) Next() Lang {
	switch l {
	case LangZH:
		return LangZHTW
	case LangZHTW:
		return LangEN
	case LangEN:
		return LangJA
	default:
		return LangZH
	}
}

// DetectFromTags picks the first preferred language tag matching a supported Lang.
// Falls back to LangEN when tags are present but unmatched, or LangZH when tags is empty.
func DetectFromTags(tags []string) Lang {
	if len(tags) == 0 {
		return LangZH
	}
	for _, t := range tags {
		if lang, ok := ParseLangCode(t); ok {
			return lang
		}
	}
	return LangEN
}

type Strings struct {
	// Suppress Go's auto-generated ~45 KiB struct equality function (Strings is always passed by pointer).
	_ [0]func()

	// Brand & Welcome
	NewWindowTip          string
	OpenImageAction       string
	PasteBtn              string
	HintPureCanvas        string
	HintQuickEdit         string
	HintCommands          string
	DecodingImage         string
	DownloadingCloudImage string
	DecodeFailed          string
	ChooseAnother         string

	// Window controls
	WinMinimize string
	WinMaximize string
	WinRestore  string
	WinClose    string

	// Top bar & Navigation
	InspectorTitle  string
	BackToInspect   string
	BackToHome      string
	Fit             string
	ActualSize      string
	RotateCW        string
	RotateCWTip     string
	RotateCCW       string
	RotateCCWTip    string
	Pin             string
	PinTip          string
	UnpinTip        string
	Edit            string
	ModeGallery     string
	ModeInspect     string
	EditTip         string
	HoldOriginal    string
	HoldOriginalTip string
	TitleClickTip   string
	ExitPureCanvas  string

	// Bottom dock (Inspect)
	PrevImageTip string
	NextImageTip string
	InspectorTip string
	FilmstripTip string

	// Inspector Drawer
	EmptyInspector    string
	HistogramHeading  string
	PaletteHeading    string
	MetadataHeading   string
	SpecResolution    string
	SpecFormat        string
	SpecSize          string
	SpecColor         string
	ExifHeading       string
	SpecAperture      string
	SpecShutter       string
	SpecISO           string
	SpecFocal         string
	FileHeading       string
	CopyResTip        string
	CopyFilenameTip   string
	CopyPathTip       string
	ExposureParamsTip string
	CameraLabel       string
	LensLabel         string
	CapturedLabel     string
	SVGNoteFmt        string
	CopySwatchTip     string
	HistMeanLuma      string
	HistShadows       string
	HistHighlights    string
	SpecMegapixels    string
	OrientLandscape   string
	OrientPortrait    string
	OrientSquare      string
	SpecMemory        string
	SpecAspectExact   string
	SpecAlpha         string
	AlphaYes          string
	AlphaNo           string
	SpecDPI           string
	SpecModified      string
	SpecSoftware      string
	SpecArtist        string
	SpecExpBias       string
	SpecWB            string
	WBAuto            string
	WBManual          string
	SpecMetering      string
	SpecFocal35       string
	SpecGPS           string
	CopyPixelsTip     string
	ClickCopyValueTip string

	// Quick Edit Drawer & Blueprint Fig. 2 Bottom Dock
	AspectHeading          string
	AspectFree             string
	AspectOrig             string
	AspectCustomLbl        string
	CustomRatioApply       string
	LockAspectTip          string
	FlipH                  string
	FlipV                  string
	PresetsHeading         string
	PresetOrig             string
	PresetVivid            string
	PresetWarm             string
	PresetCool             string
	PresetMono             string
	PresetPunch            string
	PresetFuji             string
	PresetCinema           string
	PresetStrength         string
	AdjustHeading          string
	AutoEnhanceBtn         string
	AutoEnhanceTip         string
	ToastAutoEnhanced      string
	ToastAutoRestored      string
	WBEyedropperBtn        string
	WBEyedropperTip        string
	WBEyedropperHint       string
	ToastWBPicked          string
	ClipWarnBtn            string
	ClipWarnTip            string
	BlackClipTip           string
	WhiteClipTip           string
	CopyRecipeBtn          string
	CopyRecipeTip          string
	PasteRecipeBtn         string
	PasteRecipeTip         string
	ToastCopiedRecipe      string
	ToastPastedRecipe      string
	Exposure               string
	Contrast               string
	Highlights             string
	Shadows                string
	Whites                 string
	Blacks                 string
	Warmth                 string
	Tint                   string
	Vibrance               string
	Saturation             string
	Clarity                string
	Dehaze                 string
	Sharpness              string
	Vignette               string
	SwapAspectTip          string
	LightGroupHeading      string
	ColorGroupHeading      string
	OpticsGroupHeading     string
	ResetGroupTip          string
	ToneCurveTab           string
	HSLMixerTab            string
	LightSlidersTab        string
	ColorGlobalTab         string
	CurveResetTip          string
	CurveHint              string
	HSLHue                 string
	HSLSat                 string
	HSLLum                 string
	ColorRed               string
	ColorOrange            string
	ColorYellow            string
	ColorGreen             string
	ColorAqua              string
	ColorBlue              string
	SliderResetTip         string
	Reset                  string
	SaveOverwrite          string
	SaveActionBtn          string
	SaveActionTip          string
	SavePromptExitTitle    string
	SavePromptSidebarTitle string
	SavePromptDirtyDescFmt string
	SavePromptCleanDescFmt string
	SaveToCurrentBtn       string
	SaveAsNewBtn           string
	DontSaveBtn            string
	CancelBtn              string
	ToastDiscardedEdits    string
	CropTool               string
	EditTabAdjust          string
	AdjustTabTip           string
	CropTabTip             string
	AnnotateTabTip         string
	TransformHeading       string
	StraightenHeading      string
	PerspectiveVTitle      string
	PerspectiveHTitle      string
	DialModeLevelTip       string
	DialModePerspVTip      string
	DialModePerspHTip      string
	RulerToolBtn           string
	RulerToolTip           string
	RulerStageHint         string
	ToastRulerLeveled      string
	ApplyCropBtn           string
	ApplyCropTip           string
	ResetCropBtn           string
	Rotate90Tool           string
	AnnotateTool           string
	CompareTool            string
	CompareToolTip         string
	StraightenDialTip      string
	OriginalBadge          string
	EditedBadgeShort       string
	CroppedSizeFmt         string
	ExpandFullCropBtn      string
	ExpandFullCropTip      string

	// Edit History Timeline
	HistoryHeading     string
	HistoryOriginal    string
	HistoryPresetFmt   string
	HistoryAutoEnhance string
	HistoryWBPick      string
	HistoryCurveEdit   string
	HistoryHSLEdit     string
	HistoryCropFmt     string
	HistoryExpandCrop  string
	HistoryAddAnnFmt   string
	HistoryModifyAnn   string
	HistoryDeleteAnn   string
	HistoryClearAnn    string
	HistoryResetEdits  string
	HistoryTip         string

	// Crop Studio Sidebar
	ExactCropHeading  string
	ExactApplyBtn     string
	ExactApplyTip     string
	CropAlignHeading  string
	CropCenterBtn     string
	CropFillCanvasBtn string
	CropGridLabel     string
	GridThirds        string
	GridGolden        string
	GridSpiral        string
	GridDiag          string
	GridCenter        string
	GridNone          string

	// Dedicated Annotation Workspace (10 Tools + Zoom & Pan)
	AnnotateHeading       string
	AnnColorHeading       string
	CustomColorBtn        string
	CustomSwatchDotLabel  string
	CustomSwatchesLabel   string
	SaveCustomColorTip    string
	RemoveCustomColorTip  string
	HexColorLabel         string
	AnnSizeHeading        string
	MosaicGrainHeading    string
	MosaicBrushHeading    string
	AnnLayersHeading      string
	AnnLayersEmpty        string
	AnnInkStrokes         string
	AnnNewInkLayer        string
	AnnNewInkLayerTip     string
	ToolSelect            string
	ToolArrow             string
	ToolLine              string
	ToolBox               string
	ToolEllipse           string
	ToolPen               string
	ToolMarker            string
	ToolStep              string
	ToolText              string
	ToolMosaic            string
	ToolEraser            string
	EraserModeHeading     string
	EraserModePartial     string
	EraserModeObject      string
	EraserSizeHeading     string
	TextPlaceholder       string
	TextStyleHeading      string
	StylePlain            string
	StyleBadge            string
	StyleSolid            string
	StyleOutline          string
	StyleHighlight        string
	FontMono              string
	FontLabel             string
	FontDefault           string
	FontSearchPlaceholder string
	FontNoMatch           string
	TextSizeLabel         string
	FillHeading           string
	FillOutline           string
	FillSoft              string
	FillSolid             string
	OpacityLabel          string
	LayerFront            string
	LayerBack             string
	LayerDuplicate        string
	LayerMoveUp           string
	LayerMoveDown         string
	LayerEditText         string
	LayerMenuDelete       string
	MosaicShapeHeading    string
	MosaicShapeRect       string
	MosaicShapeEllipse    string
	MosaicShapeBrush      string
	MosaicModeHeading     string
	MosaicModePixel       string
	MosaicModeBlur        string
	MosaicModeCrystal     string
	Undo                  string
	Redo                  string
	Clear                 string

	// Command Palette
	CmdSearchPlaceholder string
	CmdNoResults         string
	CmdOpenImage         string
	CmdOpenFolder        string
	CmdNewWindow         string
	CmdPasteImage        string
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

	// Context Menu
	MenuOpenImage      string
	MenuOpenInNewWin   string
	MenuOpenFolder     string
	MenuNewWindow      string
	MenuPasteImage     string
	MenuShowInFolder   string
	MenuCopyImage      string
	MenuCopyPath       string
	MenuFit            string
	MenuActual         string
	MenuRotateCW       string
	MenuRotateCCW      string
	MenuPixelZoom      string
	MenuQuickEdit      string
	MenuExitQuickEdit  string
	MenuInspector      string
	MenuPureCanvas     string
	MenuExitPureCanvas string
	MenuPin            string
	MenuBackdrop       string
	MenuViewDarkroom   string
	MenuSwitchLang     string
	MenuCommandPalette string
	MenuSettings       string
	MenuFullscreen     string
	MenuFilmstrip      string
	MenuCloseImage     string
	MenuMoveToTrash    string

	// 3 Theme Modes (Follow System / Dark / Light)
	ThemeSystem string
	ThemeDark   string
	ThemeLight  string

	// Toasts
	ToastPinned             string
	ToastUnpinned           string
	ToastPixelOn            string
	ToastPixelOff           string
	ToastCopiedFmt          string
	ToastCopiedPath         string
	ToastCopyingImg         string
	ToastCopiedImg          string
	ToastPastedImg          string
	ToastClipboardEmpty     string
	ArchiveOpening          string
	ToastSavedCopyFmt       string
	ToastSavedOrigFmt       string
	ToastResetEdits         string
	ToastUndoAnn            string
	ToastRedoAnn            string
	ToastDeletedAnn         string
	ToastTrashedFmt         string
	ToastBackdropFmt        string
	ToastLangSwitched       string
	ToastCopyFailed         string
	ToastSaveFailed         string
	ToastTrashFailed        string
	ToastAssocDone          string
	ToastAssocRemoved       string
	ToastAssocFailed        string
	ToastShellThumbEnabled  string
	ToastShellThumbDisabled string
	ToastShellThumbFailed   string
	ToastNewWinFailed       string
	ToastClickCopyTip       string
	ToastCopiedBadge        string
	ToastDismissTip         string

	// Independent Settings Center
	SettingsTip               string
	SettingsTitle             string
	CatGeneral                string
	CatAppearance             string
	CatViewing                string
	CatExport                 string
	CatShortcuts              string
	CatAbout                  string
	SetSecBackdrop            string
	SetSecSystem              string
	SetSecAppWindow           string
	SetSecFileSafety          string
	SetSecAlphaBg             string
	SetSecPhoto               string
	PhotoPresetNative         string
	PhotoPresetSoft           string
	PhotoPresetFloating       string
	PhotoPreview              string
	SetPhotoRadiusTitle       string
	SetPhotoShadowTitle       string
	PhotoShadowOff            string
	PhotoShadowSoft           string
	PhotoShadowStandard       string
	PhotoShadowStrong         string
	SetPhotoRimTitle          string
	PhotoResetBtn             string
	SetSecAccessibility       string
	SetSecUiChrome            string
	SetSecZoomRender          string
	SetSecBrowseSlide         string
	SetSecMetadata            string
	SetAutoHideChromeTitle    string
	SetAutoHideChromeSub      string
	SetAlphaGridToneTitle     string
	AlphaToneDark             string
	AlphaToneLight            string
	SetConfirmDelSub          string
	SetFitNoUpscaleSub        string
	SetLockZoomSub            string
	AboutDesc                 string
	AboutEngineLabel          string
	AboutEngineVal            string
	AboutArchLabel            string
	AboutCodecsVal            string
	AboutConfigLabel          string
	AboutUpdateIdle           string
	AboutFormatsTitleFmt      string
	AboutFmtCommon            string
	AboutFmtNextGen           string
	AboutFmtPro               string
	AboutFmtRAW               string
	AboutFmtExportFmt         string
	AboutSecRuntime           string
	AboutLogsLabel            string
	AboutCopyInfoShort        string
	AboutRevealShort          string
	AboutOpenDirShort         string
	SetLangTitle              string
	SetLangAuto               string
	SetAlphaGridTitle         string
	ZoomFineHeading           string
	SetSecAccent              string
	SetAccentModeTitle        string
	AccentOptSystem           string
	AccentOptCustom           string
	SetAccentColorTitle       string
	SetReduceTransTitle       string
	SetIncContrastTitle       string
	SetSecUIScale             string
	SetUIScaleTitle           string
	SetUIScaleSub             string
	SetUIScaleCustomTitle     string
	SetUIScaleCustomSub       string
	UIScaleDecreaseTip        string
	UIScaleIncreaseTip        string
	UIScaleResetBtn           string
	CmdUIScaleUp              string
	CmdUIScaleDown            string
	CmdUIScaleReset           string
	ToastUIScaleFmt           string
	DualCompareTip            string
	MenuDualCompare           string
	MenuCompareWithCur        string
	CompareSideBySideTip      string
	CompareSplitTip           string
	CompareSyncLockTip        string
	CompareSyncUnlockTip      string
	CompareSwapTip            string
	CompareExitTip            string
	CompareEmptyTitle         string
	CompareEmptyHint          string
	ComparePickBtn            string
	ComparePasteBtn           string
	CompareReplaceA           string
	CompareReplaceB           string
	CompareExitKeep           string
	CompareCopySlotFmt        string
	CompareShowInFolderFmt    string
	CompareSwitchToSplit      string
	CompareSwitchToSideBySide string
	CompareViewSub            string
	CompareSyncShort          string
	CompareSwapShort          string
	CompareExitShort          string
	CompareFlickerBadge       string
	CompareFlickerHint        string
	CompareDiffHeading        string
	CompareDiffSame           string
	CmdDualCompare            string
	CmdCompareToggleLayout    string
	CmdCompareToggleSync      string
	CmdCompareSwap            string
	CmdComparePickB           string
	ScDualCompare             string
	ToastCompareEntered       string
	ToastCompareSyncOn        string
	ToastCompareSyncOff       string
	ToastCompareSwapped       string
	SetPinTitle               string
	SetLowResourceModeTitle   string
	SetLowResourceModeSub     string
	SetWinAssocTitle          string
	BtnRegisterAssoc          string
	BtnUnregisterAssoc        string
	SetShellThumbTitle        string
	SetShellThumbSub          string
	BtnEnableShellThumb       string
	BtnDisableShellThumb      string
	SetRAWEngineTitle         string
	SetWheelTitle             string
	SetWheelSub               string
	WheelOptZoom              string
	WheelOptNav               string
	WheelOptPan               string
	SetOpenTargetTitle        string
	OpenOptAsk                string
	OpenOptReplace            string
	OpenOptNewWin             string
	SetOpenViewTitle          string
	OpenViewStandard          string
	OpenViewPureCanvas        string
	OpenChoiceTitle           string
	OpenChoiceDescFmt         string
	OpenChoiceMultiFmt        string
	OpenChoiceNewWinBtn       string
	OpenChoiceReplaceBtn      string
	OpenChoiceRemember        string
	SetDefZoomTitle           string
	DefZoomFit                string
	DefZoomActual             string
	SetPixelTitle             string
	SetFilmstripTitle         string
	SetMinimapTitle           string
	SetExportFmtTitle         string
	ExportFmtAuto             string
	SetWebPLosslessNote       string
	SetJpegQualTitle          string
	SetResetDefaults          string
	ToastSettingsReset        string
	SetSecExportPref          string
	SetSecFileSystem          string
	ScSearchHint              string
	ScPressNewKey             string
	ScUnbound                 string
	ScClickToBind             string
	ScResetItemTip            string
	ScDeleteItemTip           string
	ScResetAllBtn             string
	ToastScResetAll           string
	ToastScReboundFmt         string
	ToastScConflictFmt        string
	ToastScDeletedFmt         string
	ScPrevImage               string
	ScNextImage               string
	ScZoomIn                  string
	ScZoomOut                 string
	ScCloseWindow             string

	// Daily-Driver Features (Sort, File Ops, Color Management, Export, Animation, Gallery, Slideshow)
	SortByName                string
	SortByModTime             string
	SortBySize                string
	SortByType                string
	SortAsc                   string
	SortDesc                  string
	MenuSortBy                string
	MenuTransformSub          string
	MenuCopySub               string
	MenuSaveAs                string
	MenuMoreSub               string
	MenuRenameFile            string
	MenuCopyFile              string
	MenuSetWallpaper          string
	MenuPrintImage            string
	MenuOpenWith              string
	MenuRefreshFolder         string
	MenuGallery               string
	MenuSlideshow             string
	RenameTitle               string
	RenamePlaceholder         string
	RenameConfirmBtn          string
	ConfirmDeleteTitle        string
	ConfirmDeleteDescFmt      string
	ConfirmDeleteBtn          string
	ToastRenamedFmt           string
	ToastRenameFailed         string
	ToastCopyFileClip         string
	ToastWallpaperSet         string
	ToastWallpaperFail        string
	ToastPrintStarted         string
	ToastPrintFailed          string
	ToastOpenWithFail         string
	ToastRefreshed            string
	ToastLosslessRotFmt       string
	ToastAnimStaticNote       string
	ResizeHeading             string
	ResizeResetBtn            string
	ResizeApplyTip            string
	SetColorMgmtTitle         string
	SetPreserveMetaTitle      string
	SetConfirmDelTitle        string
	SetLoopNavTitle           string
	SetSlideshowSecTitle      string
	ToastWrapToFirst          string
	ToastWrapToLast           string
	ToastAtFirstImage         string
	ToastAtLastImage          string
	BtnOpenDefaultApps        string
	GalleryTitle              string
	GallerySearchHint         string
	GalleryCountFmt           string
	GalleryPageFmt            string
	SlideshowBadgeFmt         string
	SlideshowPaused           string
	AnimPlayTip               string
	AnimPauseTip              string
	AnimPrevFrameTip          string
	AnimNextFrameTip          string
	AnimFrameFmt              string
	PageLabelFmt              string
	PagePrevTip               string
	PageNextTip               string
	SaveStripEXIFLabel        string
	SaveStripEXIFHint         string
	SaveNotReady              string
	SaveUnchanged             string
	ExifDraftOpen             string
	GalleryHiddenFmt          string
	BatchIncludeHiddenFmt     string
	GalleryUnknownFmt         string
	GalleryBadTypeFmt         string
	BatchFirstOnly            string
	BatchSkipSequences        string
	BatchRetryFmt             string
	BatchResultFmt            string
	BatchNotStarted           string
	BatchCanceled             string
	FilePreset                string
	FileLUT                   string
	WebPLossless              string
	AddPageBookmark           string
	RemovePageBookmark        string
	PageBookmarkFmt           string
	ArchiveResumeFmt          string
	ArchiveStart              string
	DraftEnable               string
	DraftHelp                 string
	RestoreDraft              string
	DiscardDraft              string
	DraftChanged              string
	DraftSaved                string
	ArchivePageMissing        string
	CancelFrameExport         string
	FrameExportStoppedFmt     string
	SaveSourceChanged         string
	SaveTimeout               string
	SaveNoOverwriteTemp       string
	SaveNoOverwriteAnim       string
	SaveNoOverwriteMultiPage  string
	SaveNoOverwriteHDR        string
	SaveNoOverwriteFmt        string
	SaveNoOverwriteReadOnly   string
	ToastUnsupportedExportFmt string
	SaveInProgressToast       string
	ScGallery                 string
	ScSlideshow               string
	ScRenameFile              string
	ScRefresh                 string
	ScCopyFile                string
	ScPrint                   string
	ScTogglePlay              string
	ScPrevFrame               string
	ScNextFrame               string
	MenuFitWidth              string
	ZoomStopFitWidth          string
	MenuLockZoom              string
	MenuAlphaGridLight        string
	SetFitNoUpscaleTitle      string
	SetLockZoomTitle          string
	ToastFitWidthOn           string
	ToastLockZoomOn           string
	ToastLockZoomOff          string
	ToastAlphaLightOn         string
	ToastAlphaLightOff        string
	ScFitWidth                string
	ScLockZoom                string
	ScAlphaGridMode           string
	ScPermDelete              string
	PermDeleteTitle           string
	PermDeleteDescFmt         string
	PermDeleteConfirm         string
	ToastPermDeletedFmt       string
	ToastPermDelFail          string
	MenuPermDelete            string
	TextMultilineHint         string
	AboutCheckUpdateBtn       string
	AboutCheckingUpdate       string
	AboutUpToDateFmt          string
	AboutUpdateAvailFmt       string
	AboutUpdateErrFmt         string
	AboutStarGitHubBtn        string
	AboutStarGitHubTip        string
	AboutSecUpdate            string
	AboutLastCheckedFmt       string
	AboutSkippedVerFmt        string
	AboutAutoUpdateTitle      string
	AboutAutoUpdateDesc       string
	AboutPrereleaseTitle      string
	AboutPrereleaseDesc       string
	AboutDownloadUpdateBtn    string
	AboutDownloadingFmt       string
	AboutSkipVersionBtn       string
	AboutBrowserReleaseBtn    string
	AboutReplaceConsentTitle  string
	AboutReplaceConsentDesc   string
	AboutReplaceConfirmBtn    string
	AboutReplaceLaterBtn      string
	AboutDownloadedReady      string
	AboutOpenFileBtn          string
	AboutRetryDownloadBtn     string
	AboutReplaceErrFmt        string
	AboutDownloadErrFmt       string
	AboutPrereleaseBadge      string
	AspectA4Portrait          string
	GalleryPrevPage           string
	GalleryNextPage           string
	PaletteTitle              string
	SlideshowStop             string
	ResizeWidthLabel          string
	ResizeHeightLabel         string
	AnnBold                   string
	AnnItalic                 string
	AnnUnderline              string
	AnnClear                  string
	// Archive browsing & encrypted archive modal
	ArchivePwdTitle          string
	ArchivePwdDescFmt        string
	ArchivePwdPlaceholder    string
	ArchivePwdUnlockBtn      string
	ArchivePwdWrongErr       string
	ArchivePwdShowTip        string
	ArchivePwdHideTip        string
	ArchiveReadOnlyBadge     string
	ArchiveEncryptedBadge    string
	SaveNoOverwriteArchive   string
	MenuShowArchiveInFolder  string
	MenuExtractSaveAs        string
	ToastArchiveBackendMiss  string
	ToastArchiveEmpty        string
	ToastArchiveOpenFailed   string
	ToastArchiveReadOnly     string
	SetSecArchive            string
	SetArchiveEngineTitle    string
	SetArchiveEngineDetected string
	SetArchiveEngineMissing  string
	SetArchiveQuotaTitle     string
	SetArchiveQuotaSub       string
	// Wallpaper crop & framing modal
	WallpaperModalTitle  string
	WallpaperModeFill    string
	WallpaperModeFit     string
	WallpaperModeCenter  string
	WallpaperModeStretch string
	WallpaperHint        string
	WallpaperBgLabel     string
	WallpaperBgAutoTip   string
	WallpaperTaskbarTip  string
	WallpaperResetTip    string
	WallpaperApplyBtn    string
	WallpaperApplyingBtn string
	WallpaperMonitorAll  string
	WallpaperMonitorFmt  string
	WallpaperOutputFmt   string
	WallpaperZoomTip     string
	// Wave 1 UI & workflow refinements
	ZoomStopFitHeight              string
	ZoomCustomPlaceholder          string
	DefZoomFitWidth                string
	ToastSlideshowFinished         string
	ScCompareFocus                 string
	ScCompareSwap                  string
	ScCompareLayout                string
	ScCompareSync                  string
	ToastCompareFocusFmt           string
	CmdCompareSwitchFocus          string
	ScAliasesHeading               string
	ScAliasesSub                   string
	ScAliasShadowed                string
	ToastScAliasShadowFmt          string
	SetArchiveCLITitle             string
	SetArchiveCLISub               string
	SetArchiveCLISubUnix           string
	SetArchiveCLIPlaceholder       string
	SetArchiveCLIPlaceholderDarwin string
	SetArchiveCLIPlaceholderLinux  string
	SetArchiveCLIBrowse            string
	SetArchiveCLIClear             string
	SetArchiveCLIInvalidErr        string

	// Wave 2: Sorting, Filtering, Gallery Multi-Select & Batch Ops
	SortByDateTaken          string
	SortByShuffle            string
	ReshuffleBtn             string
	ToastReshuffled          string
	FilterAll                string
	FilterRAW                string
	FilterAnimated           string
	FilterStatic             string
	GalleryFilterBtn         string
	GallerySortBtn           string
	GalleryTypeHeading       string
	GalleryDensityHeading    string
	GalleryDensityCompact    string
	GalleryDensityStandard   string
	GalleryDensityLarge      string
	GalleryOrderHeading      string
	GalleryFilterHint        string
	GallerySelectMode        string
	GallerySelectAll         string
	GalleryClearSelection    string
	GallerySelectedFmt       string
	GalleryBatchRename       string
	GalleryBatchConvert      string
	GalleryBatchTrash        string
	GalleryBatchCompare      string
	BatchRenameTitle         string
	BatchRenamePatternLbl    string
	BatchRenamePatternHint   string
	BatchRenameStartLbl      string
	BatchRenamePreviewHdr    string
	BatchRenameApplyBtn      string
	ToastBatchRenamedFmt     string
	ToastBatchRenameFailFmt  string
	BatchConvertTitle        string
	BatchConvertFormatLbl    string
	BatchConvertQualityLbl   string
	BatchConvertOutputLbl    string
	BatchConvertPickDir      string
	BatchConvertStripMeta    string
	BatchConvertStartBtn     string
	BatchConvertProgressFmt  string
	ToastBatchConvertedFmt   string
	ToastBatchConvertFailFmt string
	ToastBatchTrashedFmt     string

	// Wave 2: Custom Presets, .cube 3D LUT & 8-Color HSL
	PresetCustomHeading   string
	PresetSaveBtn         string
	PresetSaveTitle       string
	PresetNamePlaceholder string
	PresetRenameBtn       string
	PresetDeleteBtn       string
	PresetImportBtn       string
	PresetExportBtn       string
	ToastPresetSavedFmt   string
	ToastPresetDeletedFmt string
	ToastPresetImported   string
	ToastPresetExported   string
	ToastPresetFailed     string
	LUTHeading            string
	LUTLoadBtn            string
	LUTClearBtn           string
	LUTIntensity          string
	LUTNone               string
	ToastLUTLoadedFmt     string
	ToastLUTFailed        string
	ColorPurple           string
	ColorMagenta          string

	// Wave 2: Denoise, Grain, Spot Heal, Smart Trim, Nearest Resize, Frame & Watermark
	Denoise               string
	Grain                 string
	SpotHealBtn           string
	SpotHealTip           string
	SpotHealHint          string
	SpotHealSize          string
	SpotHealClear         string
	ToastSpotHealApplied  string
	HistorySpotHeal       string
	SmartTrimBtn          string
	SmartTrimTip          string
	ToastSmartTrimmed     string
	ToastSmartTrimNone    string
	ResizeNearestLabel    string
	ResizeNearestTip      string
	FrameWatermarkHeading string
	FrameExifToggle       string
	FrameStyleDarkroom    string
	FrameStyleWhite       string
	FrameStyleMinimal     string
	WatermarkToggle       string
	WatermarkPlaceholder  string
	WatermarkPosition     string
	WatermarkPosBR        string
	WatermarkPosBL        string
	WatermarkPosTR        string
	WatermarkPosTL        string
	WatermarkOpacity      string
	ClipShadowOnly        string
	ClipHighlightOnly     string

	// Wave 2: Pixel Inspector Loupe & Ruler
	PixelInspectorTitle string
	PixelInspectorTip   string
	MenuPixelInspector  string
	CmdPixelInspector   string
	ScPixelInspector    string
	PixelToolEyedropper string
	PixelToolRuler      string
	EyedropperHint      string
	RulerHint           string
	RulerClearBtn       string
	RulerCopyTip        string
	PixelCoordsFmt      string
	PixelRGBFmt         string
	PixelHexFmt         string
	PixelHSLFmt         string
	PixelRulerHint      string
	PixelRulerDistFmt   string
	PixelCopyHexTip     string

	// Wave 2: GPS Map Jump, Privacy Strip & Histogram Hover / Parade
	SpecGPSAlt                    string
	GPSOpenMapBtn                 string
	GPSOpenMapTip                 string
	SetMapProviderTitle           string
	SetMapProviderSub             string
	MapProviderOSM                string
	MapProviderGoogle             string
	MapProviderAMap               string
	MenuStripMetadata             string
	CmdStripMetadata              string
	StripMetaModalTitle           string
	StripMetaModalDescFmt         string
	StripMetaModalCopyOnlyDescFmt string
	ToastMetadataStrippedFmt      string
	ToastMetadataStrippedOrigFmt  string
	ToastMetadataStripFailed      string
	HistHoverFmt                  string
	HistModeRGB                   string
	HistModeParade                string

	// Wave 2: Dual-Page Manga/Comic Reading Mode
	ReadingSingle     string
	ReadingDualLTR    string
	ReadingDualRTL    string
	MenuReadingLayout string
	CmdToggleDualPage string
	ScToggleDualPage  string
	ToastDualPageLTR  string
	ToastDualPageRTL  string
	ToastSinglePage   string

	// Wave 2: Animation Speed & Frame Extraction
	AnimSpeedLabel             string
	AnimSpeedTip               string
	AnimExportFramesBtn        string
	AnimExportFramesTip        string
	MenuExportAnimFrames       string
	CmdExportAnimFrames        string
	ToastAnimSpeedFmt          string
	ToastAnimFramesExportedFmt string
	ToastAnimFramesFailed      string

	// Wave 2: Annotation 12-Tool Shortcuts, Spotlight, Text Align & Step Start
	ToolSpotlight         string
	SpotlightShapeRect    string
	SpotlightShapeEllipse string
	SpotlightDimLabel     string
	TextAlignHeading      string
	TextAlignLeft         string
	TextAlignCenter       string
	TextAlignRight        string
	StepStartLabel        string
	ScAnnGroup            string
	ScAnnSelect           string
	ScAnnArrow            string
	ScAnnLine             string
	ScAnnRect             string
	ScAnnEllipse          string
	ScAnnPen              string
	ScAnnMarker           string
	ScAnnStep             string
	ScAnnText             string
	ScAnnMosaic           string
	ScAnnEraser           string
	ScAnnSpotlight        string

	// Wave 2: Compare Top-Bottom & Diff Heatmap
	CompareTopBottomTip      string
	CompareDiffHeatmapTip    string
	CompareSwitchToTopBottom string
	CompareSwitchToDiff      string
	CmdCompareDiff           string
	ScCompareDiff            string
	ToastCompareDiffOn       string
	ToastCompareDiffOff      string

	// Wave 2: Recent Files, OCR & QR Code Recognition
	RecentHeading      string
	RecentEmpty        string
	RecentClearBtn     string
	MenuOpenRecent     string
	ToastRecentCleared string
	MenuOCR            string
	CmdOCR             string
	OCRRunning         string
	OCRResultTitle     string
	OCRCopyAllBtn      string
	OCRNoText          string
	OCRUnsupported     string
	OCRFailedFmt       string
	ToastOCRCopied     string
	MenuScanQR         string
	CmdScanQR          string
	QRResultTitle      string
	QRCopyBtn          string
	QROpenURLBtn       string
	QRNotFound         string
	QRFailedFmt        string
	ToastQRCopied      string

	// Wave 2: Slideshow Extras & Archive Encoding Override
	SetSlideshowShuffleTitle    string
	SetSlideshowPureCanvasTitle string
	SetArchiveEncodingTitle     string
	SetArchiveEncodingSub       string
	ArchiveEncAuto              string
	ArchiveEncUTF8              string
	ArchiveEncGB18030           string
	ArchiveEncShiftJIS          string
	ArchiveEncBig5              string
	ArchiveEncEUCKR             string
	ArchiveEncCP437             string

	// Dual Compare slot management
	CompareReplaceSlotFmt string
	CompareRemoveSlotFmt  string
	CompareInspectSlot    string

	// Wave 3A: Basic EXIF Editor Modal
	ExifEditBtn            string
	ExifEditTip            string
	ExifEditTitle          string
	ExifEditDateTimeLabel  string
	ExifEditDateTimeHint   string
	ExifEditDescLabel      string
	ExifEditDescHint       string
	ExifEditArtistLabel    string
	ExifEditArtistHint     string
	ExifEditCopyrightLabel string
	ExifEditCopyrightHint  string
	ExifEditSaveBtn        string
	ExifEditUnavailable    string
	ExifEditUnsupportedFmt string
	ToastExifSavedFmt      string
	ToastExifSavedCopyFmt  string
	ToastExifSaveFailed    string
	CmdEditExif            string
	SpecDescription        string
	SpecCopyright          string

	// Platform status, RAW engine & menu labels
	MacAppBundleManaged        string
	MacAppBundleRequired       string
	RAWEngineRust              string
	RAWEngineWindowsWIC        string
	RAWEngineBuiltinFallback   string
	MenuToolsSubmenu           string
	MenuExportOptions          string
	MenuExportAnimCurrentFrame string

	// Empty-state, inspector badges, native dialogs, macOS menus & JumpList
	EmptyStateHintFmt      string
	BadgeJPEGPreview       string
	StripPrivacyShort      string
	DialogOpenFileTitle    string
	DialogOpenFileFilter   string
	DialogAllFiles         string
	DialogOpenFolderTitle  string
	DialogSaveCopyTitle    string
	DialogSaveCopyBtn      string
	MacMenuFile            string
	MacMenuView            string
	JumpListNewWindow      string
	JumpListNewWindowDesc  string
	JumpListOpenImage      string
	JumpListOpenImageDesc  string
	JumpListOpenFolder     string
	JumpListOpenFolderDesc string
}

var (
	zhStringsOS   = buildStringsForOS(zhStrings, LangZH, runtime.GOOS)
	zhTWStringsOS = buildStringsForOS(zhTWStrings, LangZHTW, runtime.GOOS)
	enStringsOS   = buildStringsForOS(enStrings, LangEN, runtime.GOOS)
	jaStringsOS   = buildStringsForOS(jaStrings, LangJA, runtime.GOOS)
)

func buildStringsForOS(base Strings, lang Lang, goos string) Strings {
	s := base
	applyOSWording(&s, lang, goos)
	return s
}

func applyOSWording(s *Strings, lang Lang, goos string) {
	switch goos {
	case "darwin":
		switch lang {
		case LangEN:
			s.CmdShowInFolder = "Reveal in Finder"
			s.MenuShowInFolder = "Reveal in Finder"
			s.CompareShowInFolderFmt = "Reveal %s in Finder"
			s.SetConfirmDelSub = "Ask before moving images to the Trash"
			s.ConfirmDeleteTitle = "Move to Trash?"
			s.ConfirmDeleteDescFmt = "Move \"%s\" to the Trash?"
			s.ToastBatchTrashedFmt = "Moved %d files to Trash"
			s.ToastAssocDone = "Refreshed aicsiy in Launch Services"
			s.ToastAssocRemoved = "Removed app association"
			s.SetWinAssocTitle = "Default Open With"
			s.SetShellThumbTitle = "Finder Thumbnail Extension"
			s.ToastShellThumbEnabled = "Enabled Finder thumbnail extension"
			s.ToastShellThumbDisabled = "Disabled Finder thumbnail extension"
			s.CmdOCR = "Recognize Text in Image (System OCR)"
			s.OCRUnsupported = "System OCR unavailable (requires macOS Vision or tesseract)"
			s.WallpaperTaskbarTip = "Show / hide Dock & menu bar safe-area preview"
		case LangZHTW:
			s.CmdShowInFolder = "在 Finder 中顯示"
			s.MenuShowInFolder = "在 Finder 中顯示"
			s.CompareShowInFolderFmt = "在 Finder 中顯示 %s 圖片"
			s.CmdTrashFile = "丟到垃圾桶"
			s.MenuMoveToTrash = "丟到垃圾桶"
			s.ToastTrashedFmt = "已丟到垃圾桶：%s"
			s.SetConfirmDelSub = "丟到垃圾桶前顯示確認提示"
			s.ConfirmDeleteTitle = "丟到垃圾桶？"
			s.ConfirmDeleteDescFmt = "確定要將「%s」丟到垃圾桶嗎？"
			s.ConfirmDeleteBtn = "丟到垃圾桶"
			s.ScPermDelete = "永久刪除圖片（略過垃圾桶）"
			s.PermDeleteDescFmt = "將直接從磁碟永久刪除 %s，無法從垃圾桶復原。"
			s.ToastBatchTrashedFmt = "已將 %d 個檔案丟到垃圾桶"
			s.ToastAssocDone = "已在系統啟動服務中重新整理 aicsiy"
			s.ToastAssocRemoved = "已移除應用程式關聯"
			s.SetWinAssocTitle = "預設開啟方式"
			s.SetShellThumbTitle = "Finder 縮圖擴充功能"
			s.ToastShellThumbEnabled = "已啟用 Finder 縮圖擴充功能"
			s.ToastShellThumbDisabled = "已停用 Finder 縮圖擴充功能"
			s.CmdOCR = "辨識目前圖片文字（系統 OCR）"
			s.OCRUnsupported = "系統 OCR 無法使用（需 macOS Vision 或安裝 tesseract）"
			s.WallpaperTaskbarTip = "顯示 / 隱藏 Dock 與選單列安全區域預覽"
		case LangJA:
			s.CmdShowInFolder = "Finder で表示"
			s.MenuShowInFolder = "Finder で表示"
			s.CompareShowInFolderFmt = "Finder で画像 %s を表示"
			s.CmdTrashFile = "ゴミ箱に入れる"
			s.MenuMoveToTrash = "ゴミ箱に入れる"
			s.ToastTrashedFmt = "ゴミ箱に入れました：%s"
			s.SetConfirmDelSub = "ゴミ箱に入れる前に確認する"
			s.ConfirmDeleteTitle = "ゴミ箱に入れますか？"
			s.ConfirmDeleteDescFmt = "「%s」をゴミ箱に入れますか？"
			s.ConfirmDeleteBtn = "ゴミ箱に入れる"
			s.ScPermDelete = "画像を完全に削除（ゴミ箱をバイパス）"
			s.PermDeleteDescFmt = "%s をディスクから完全に削除します。ゴミ箱からは復元できません。"
			s.ToastBatchTrashedFmt = "%d 個のファイルをゴミ箱に入れました"
			s.ToastAssocDone = "Launch Services に aicsiy を再登録しました"
			s.ToastAssocRemoved = "アプリの関連付けを解除しました"
			s.SetWinAssocTitle = "デフォルトの開き方"
			s.SetShellThumbTitle = "Finder サムネイル拡張機能"
			s.ToastShellThumbEnabled = "Finder サムネイル拡張機能を有効にしました"
			s.ToastShellThumbDisabled = "Finder サムネイル拡張機能を無効にしました"
			s.CmdOCR = "画像内のテキストを認識（システム OCR）"
			s.OCRUnsupported = "システム OCR は利用できません（macOS Vision または tesseract が必要）"
			s.WallpaperTaskbarTip = "Dock とメニューバー領域のプレビュー表示を切替"
		default:
			s.CmdShowInFolder = "在访达中显示"
			s.MenuShowInFolder = "在访达中显示"
			s.CompareShowInFolderFmt = "在访达中显示 %s 图"
			s.CmdTrashFile = "移到废纸篓"
			s.MenuMoveToTrash = "移到废纸篓"
			s.ToastTrashedFmt = "已移到废纸篓：%s"
			s.SetConfirmDelSub = "移到废纸篓前弹出确认提示"
			s.ConfirmDeleteTitle = "移到废纸篓？"
			s.ConfirmDeleteDescFmt = "确定要将「%s」移到废纸篓吗？"
			s.ConfirmDeleteBtn = "移到废纸篓"
			s.ScPermDelete = "永久删除图片（跳过废纸篓）"
			s.PermDeleteDescFmt = "将直接从磁盘永久删除 %s，无法从废纸篓恢复。"
			s.ToastBatchTrashedFmt = "已将 %d 个文件移到废纸篓"
			s.ToastAssocDone = "已在系统启动服务中刷新 aicsiy"
			s.ToastAssocRemoved = "已移除应用关联"
			s.SetWinAssocTitle = "默认打开方式"
			s.SetShellThumbTitle = "访达缩略图扩展"
			s.ToastShellThumbEnabled = "已启用访达缩略图扩展"
			s.ToastShellThumbDisabled = "已禁用访达缩略图扩展"
			s.CmdOCR = "识别当前图片文字 (系统 OCR)"
			s.OCRUnsupported = "系统 OCR 不可用（需 macOS Vision 或安装 tesseract）"
			s.WallpaperTaskbarTip = "显示 / 隐藏程序坞与菜单栏预览"
		}
	case "linux":
		switch lang {
		case LangEN:
			s.CmdShowInFolder = "Reveal in File Manager"
			s.MenuShowInFolder = "Reveal in File Manager"
			s.CompareShowInFolderFmt = "Reveal %s in File Manager"
			s.SetConfirmDelSub = "Ask before moving images to Trash"
			s.ConfirmDeleteTitle = "Move to Trash?"
			s.ConfirmDeleteDescFmt = "Move \"%s\" to Trash?"
			s.ToastBatchTrashedFmt = "Moved %d files to Trash"
			s.ToastAssocDone = "Registered desktop entry (.desktop) & app menu"
			s.ToastAssocRemoved = "Removed desktop entry (.desktop)"
			s.SetWinAssocTitle = "Desktop Integration"
			s.SetShellThumbTitle = "File Manager Thumbnail Extension"
			s.ToastShellThumbEnabled = "Enabled file manager thumbnail extension"
			s.ToastShellThumbDisabled = "Disabled file manager thumbnail extension"
			s.CmdOCR = "Recognize Text in Image (Tesseract OCR)"
			s.OCRUnsupported = "Tesseract OCR not found (install tesseract-ocr and language packs)"
			s.WallpaperTaskbarTip = "Show / hide panel safe-area preview"
		case LangZHTW:
			s.CmdShowInFolder = "在檔案管理員中顯示"
			s.MenuShowInFolder = "在檔案管理員中顯示"
			s.CompareShowInFolderFmt = "在檔案管理員中顯示 %s 圖片"
			s.CmdTrashFile = "移至垃圾桶"
			s.MenuMoveToTrash = "移至垃圾桶"
			s.ToastTrashedFmt = "已移至垃圾桶：%s"
			s.SetConfirmDelSub = "移至垃圾桶前顯示確認提示"
			s.ConfirmDeleteTitle = "移至垃圾桶？"
			s.ConfirmDeleteDescFmt = "確定要將「%s」移至垃圾桶嗎？"
			s.ConfirmDeleteBtn = "移至垃圾桶"
			s.ScPermDelete = "永久刪除圖片（略過垃圾桶）"
			s.PermDeleteDescFmt = "將直接從磁碟永久刪除 %s，無法從垃圾桶復原。"
			s.ToastBatchTrashedFmt = "已將 %d 個檔案移至垃圾桶"
			s.ToastAssocDone = "已註冊桌面項目 (.desktop) 與應用程式選單"
			s.ToastAssocRemoved = "已移除桌面項目 (.desktop)"
			s.SetWinAssocTitle = "桌面整合與開啟方式"
			s.SetShellThumbTitle = "檔案管理員縮圖擴充功能"
			s.ToastShellThumbEnabled = "已啟用檔案管理員縮圖擴充功能"
			s.ToastShellThumbDisabled = "已停用檔案管理員縮圖擴充功能"
			s.CmdOCR = "辨識目前圖片文字（Tesseract OCR）"
			s.OCRUnsupported = "未偵測到 Tesseract OCR（請安裝 tesseract-ocr 與語言包）"
			s.WallpaperTaskbarTip = "顯示 / 隱藏面板安全區域預覽"
		case LangJA:
			s.CmdShowInFolder = "ファイルマネージャーで表示"
			s.MenuShowInFolder = "ファイルマネージャーで表示"
			s.CompareShowInFolderFmt = "ファイルマネージャーで画像 %s を表示"
			s.SetConfirmDelSub = "ゴミ箱に移動する前に確認する"
			s.ConfirmDeleteTitle = "ゴミ箱に移動しますか？"
			s.ConfirmDeleteDescFmt = "「%s」をゴミ箱に移動しますか？"
			s.ToastBatchTrashedFmt = "%d 個のファイルをゴミ箱に移動しました"
			s.ToastAssocDone = "デスクトップエントリ (.desktop) とアプリメニューに登録しました"
			s.ToastAssocRemoved = "デスクトップエントリ (.desktop) を削除しました"
			s.SetWinAssocTitle = "デスクトップ統合"
			s.SetShellThumbTitle = "ファイルマネージャー サムネイル拡張機能"
			s.ToastShellThumbEnabled = "ファイルマネージャー サムネイル拡張機能を有効にしました"
			s.ToastShellThumbDisabled = "ファイルマネージャー サムネイル拡張機能を無効にしました"
			s.CmdOCR = "画像内のテキストを認識（Tesseract OCR）"
			s.OCRUnsupported = "Tesseract OCR が見つかりません（tesseract-ocr と言語パックをインストールしてください）"
			s.WallpaperTaskbarTip = "パネル安全領域プレビューの表示を切替"
		default:
			s.CmdShowInFolder = "在文件管理器中显示"
			s.MenuShowInFolder = "在文件管理器中显示"
			s.CompareShowInFolderFmt = "在文件管理器中显示 %s 图"
			s.ToastAssocDone = "已注册桌面入口 (.desktop) 与应用菜单"
			s.ToastAssocRemoved = "已移除桌面入口 (.desktop)"
			s.SetWinAssocTitle = "桌面集成与打开方式"
			s.SetShellThumbTitle = "文件管理器缩略图扩展"
			s.ToastShellThumbEnabled = "已启用文件管理器缩略图扩展"
			s.ToastShellThumbDisabled = "已禁用文件管理器缩略图扩展"
			s.CmdOCR = "识别当前图片文字 (Tesseract OCR)"
			s.OCRUnsupported = "未检测到 Tesseract OCR（请安装 tesseract-ocr 及语言包）"
			s.WallpaperTaskbarTip = "显示 / 隐藏面板安全区域预览"
		}
	}
}

// Get returns the full localized string table for lang adapted to runtime.GOOS.
func Get(lang Lang) *Strings {
	switch lang {
	case LangZHTW:
		return &zhTWStringsOS
	case LangEN:
		return &enStringsOS
	case LangJA:
		return &jaStringsOS
	default:
		return &zhStringsOS
	}
}

// GetForOS returns the localized string table for lang adapted to the specified GOOS.
func GetForOS(lang Lang, goos string) *Strings {
	base := zhStrings
	switch lang {
	case LangZHTW:
		base = zhTWStrings
	case LangEN:
		base = enStrings
	case LangJA:
		base = jaStrings
	}
	s := buildStringsForOS(base, lang, goos)
	return &s
}
