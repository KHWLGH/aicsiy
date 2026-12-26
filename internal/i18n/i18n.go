package i18n

import (
	"runtime"
	"strings"
)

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
	SetWinAssocTitle          string
	BtnRegisterAssoc          string
	BtnUnregisterAssoc        string
	SetShellThumbTitle        string
	SetShellThumbSub          string
	BtnEnableShellThumb       string
	BtnDisableShellThumb      string
	SetRAWEngineTitle         string
	SetWheelTitle             string
	WheelOptZoom              string
	WheelOptNav               string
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
	SortByName               string
	SortByModTime            string
	SortBySize               string
	SortByType               string
	SortAsc                  string
	SortDesc                 string
	MenuSortBy               string
	MenuTransformSub         string
	MenuCopySub              string
	MenuSaveAs               string
	MenuMoreSub              string
	MenuRenameFile           string
	MenuCopyFile             string
	MenuSetWallpaper         string
	MenuPrintImage           string
	MenuOpenWith             string
	MenuRefreshFolder        string
	MenuGallery              string
	MenuSlideshow            string
	RenameTitle              string
	RenamePlaceholder        string
	RenameConfirmBtn         string
	ConfirmDeleteTitle       string
	ConfirmDeleteDescFmt     string
	ConfirmDeleteBtn         string
	ToastRenamedFmt          string
	ToastRenameFailed        string
	ToastCopyFileClip        string
	ToastWallpaperSet        string
	ToastWallpaperFail       string
	ToastPrintStarted        string
	ToastPrintFailed         string
	ToastOpenWithFail        string
	ToastRefreshed           string
	ToastLosslessRotFmt      string
	ToastAnimStaticNote      string
	ResizeHeading            string
	ResizeResetBtn           string
	ResizeApplyTip           string
	SetColorMgmtTitle        string
	SetPreserveMetaTitle     string
	SetConfirmDelTitle       string
	SetLoopNavTitle          string
	SetSlideshowSecTitle     string
	ToastWrapToFirst         string
	ToastWrapToLast          string
	ToastAtFirstImage        string
	ToastAtLastImage         string
	BtnOpenDefaultApps       string
	GalleryTitle             string
	GallerySearchHint        string
	GalleryCountFmt          string
	GalleryPageFmt           string
	SlideshowBadgeFmt        string
	SlideshowPaused          string
	AnimPlayTip              string
	AnimPauseTip             string
	AnimPrevFrameTip         string
	AnimNextFrameTip         string
	AnimFrameFmt             string
	PageLabelFmt             string
	PagePrevTip              string
	PageNextTip              string
	SaveStripEXIFLabel       string
	SaveStripEXIFHint        string
	SaveNotReady             string
	SaveSourceChanged        string
	SaveTimeout              string
	SaveNoOverwriteTemp      string
	SaveNoOverwriteAnim      string
	SaveNoOverwriteMultiPage string
	SaveNoOverwriteHDR       string
	SaveNoOverwriteFmt       string
	SaveInProgressToast      string
	ScGallery                string
	ScSlideshow              string
	ScRenameFile             string
	ScRefresh                string
	ScCopyFile               string
	ScPrint                  string
	ScTogglePlay             string
	ScPrevFrame              string
	ScNextFrame              string
	MenuFitWidth             string
	ZoomStopFitWidth         string
	MenuLockZoom             string
	MenuAlphaGridLight       string
	SetFitNoUpscaleTitle     string
	SetLockZoomTitle         string
	ToastFitWidthOn          string
	ToastLockZoomOn          string
	ToastLockZoomOff         string
	ToastAlphaLightOn        string
	ToastAlphaLightOff       string
	ScFitWidth               string
	ScLockZoom               string
	ScAlphaGridMode          string
	ScPermDelete             string
	PermDeleteTitle          string
	PermDeleteDescFmt        string
	PermDeleteConfirm        string
	ToastPermDeletedFmt      string
	ToastPermDelFail         string
	MenuPermDelete           string
	TextMultilineHint        string
	AboutCheckUpdateBtn      string
	AboutCheckingUpdate      string
	AboutUpToDateFmt         string
	AboutUpdateAvailFmt      string
	AboutUpdateErrFmt        string
	AboutStarGitHubBtn       string
	AboutStarGitHubTip       string
	AboutSecUpdate           string
	AboutLastCheckedFmt      string
	AboutSkippedVerFmt       string
	AboutAutoUpdateTitle     string
	AboutAutoUpdateDesc      string
	AboutPrereleaseTitle     string
	AboutPrereleaseDesc      string
	AboutDownloadUpdateBtn   string
	AboutDownloadingFmt      string
	AboutSkipVersionBtn      string
	AboutBrowserReleaseBtn   string
	AboutReplaceConsentTitle string
	AboutReplaceConsentDesc  string
	AboutReplaceConfirmBtn   string
	AboutReplaceLaterBtn     string
	AboutDownloadedReady     string
	AboutOpenFileBtn         string
	AboutRetryDownloadBtn    string
	AboutReplaceErrFmt       string
	AboutDownloadErrFmt      string
	AboutPrereleaseBadge     string
	AspectA4Portrait         string
	GalleryPrevPage          string
	GalleryNextPage          string
	PaletteTitle             string
	SlideshowStop            string
	ResizeWidthLabel         string
	ResizeHeightLabel        string
	AnnBold                  string
	AnnItalic                string
	AnnUnderline             string
	AnnClear                 string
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
	ZoomStopFitHeight        string
	ZoomCustomPlaceholder    string
	DefZoomFitWidth          string
	ToastSlideshowFinished   string
	ScCompareFocus           string
	ScCompareSwap            string
	ScCompareLayout          string
	ScCompareSync            string
	ToastCompareFocusFmt     string
	CmdCompareSwitchFocus    string
	ScAliasesHeading         string
	ScAliasesSub             string
	ScAliasShadowed          string
	ToastScAliasShadowFmt    string
	SetArchiveCLITitle       string
	SetArchiveCLISub         string
	SetArchiveCLIPlaceholder string
	SetArchiveCLIBrowse      string
	SetArchiveCLIClear       string
	SetArchiveCLIInvalidErr  string

	// Wave 2: Sorting, Filtering, Gallery Multi-Select & Batch Ops
	SortByDateTaken          string
	SortByShuffle            string
	ReshuffleBtn             string
	ToastReshuffled          string
	FilterAll                string
	FilterRAW                string
	FilterAnimated           string
	FilterStatic             string
	GalleryFilterHint        string
	GallerySelectMode        string
	GallerySelectAll         string
	GalleryClearSelection    string
	GallerySelectedFmt       string
	GalleryBatchMove         string
	GalleryBatchCopy         string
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

	// Wave 2: Quick Triage Archiving & Undo
	TriageTitle          string
	TriageHint           string
	TriageMoveMode       string
	TriageCopyMode       string
	TriageEmptySlot      string
	TriageAssignFolder   string
	TriageClearSlot      string
	TriagePickFolder     string
	TriageUndoBtn        string
	TriageSettingsTitle  string
	TriageSettingsSub    string
	MenuQuickTriage      string
	CmdQuickTriage       string
	ScQuickTriage        string
	ToastTriageMovedFmt  string
	ToastTriageCopiedFmt string
	ToastTriageUndoneFmt string
	ToastTriageFailed    string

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
	PixelInspectorTitle    string
	PixelInspectorTip      string
	MenuPixelInspector     string
	CmdPixelInspector      string
	ScPixelInspector       string
	PixelCoordsFmt         string
	PixelRGBFmt            string
	PixelHexFmt            string
	PixelHSLFmt            string
	PixelRulerHint         string
	PixelRulerDistFmt      string
	PixelCopyHexTip        string
	ToastPixelInspectorOn  string
	ToastPixelInspectorOff string

	// Wave 2: GPS Map Jump, Privacy Strip & Histogram Hover / Parade
	SpecGPSAlt               string
	GPSOpenMapBtn            string
	GPSOpenMapTip            string
	SetMapProviderTitle      string
	SetMapProviderSub        string
	MapProviderOSM           string
	MapProviderGoogle        string
	MapProviderAMap          string
	MenuStripMetadata        string
	CmdStripMetadata         string
	ToastMetadataStrippedFmt string
	ToastMetadataStripFailed string
	HistHoverFmt             string
	HistModeRGB              string
	HistModeParade           string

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

	// Wave 3A: Session Culling (Pick/Reject/Stars), Filter Capsules & Syntax
	FilterPicked           string
	FilterRated            string
	CullingSubmenu         string
	CullPick               string
	CullReject             string
	CullClear              string
	CullRateClear          string
	CullRateStarsFmt       string
	GalleryTriagePicksBtn  string
	GallerySelectPicksBtn  string
	ToastCullPicked        string
	ToastCullRejected      string
	ToastCullCleared       string
	ToastCullRatedFmt      string
	ToastCullRatingCleared string
	ScCullPick             string
	ScCullReject           string
	ScCullClear            string
	ScCullRateFmt          string
	CmdCullPick            string
	CmdCullReject          string
	CmdCullClear           string

	// Wave 3A: Quad 2x2 Compare Mode
	CompareQuadTip          string
	CompareSwitchToQuad     string
	GalleryBatchCompareQuad string
	CompareReplaceSlotFmt   string
	CompareRemoveSlotFmt    string
	CompareInspectSlot      string
	ToastCompareQuadEntered string
	ToastCompareSlotRemoved string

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
	ToastExifSavedFmt      string
	ToastExifSaveFailed    string
	CmdEditExif            string
	SpecDescription        string
	SpecCopyright          string
}

var zhStrings = Strings{
	NewWindowTip:          "新建窗口 (Ctrl+N)",
	OpenImageAction:       "打开图片",
	PasteBtn:              "粘贴",
	HintPureCanvas:        "纯画布",
	HintQuickEdit:         "轻量快编",
	HintCommands:          "命令面板",
	DecodingImage:         "正在解码图像...",
	DownloadingCloudImage: "正在从云端加载...",
	DecodeFailed:          "无法解码该图像",
	ChooseAnother:         "选择其他文件",

	WinMinimize: "最小化",
	WinMaximize: "最大化",
	WinRestore:  "向下还原",
	WinClose:    "关闭",

	InspectorTitle:  "照片信息",
	BackToInspect:   "完成",
	BackToHome:      "关闭图片并返回主页",
	Fit:             "适应",
	ActualSize:      "1:1",
	RotateCW:        "顺时针旋转",
	RotateCWTip:     "顺时针旋转 (R)",
	RotateCCW:       "逆时针旋转",
	RotateCCWTip:    "逆时针旋转 (Shift+R)",
	Pin:             "置顶",
	Edit:            "快编",
	ModeGallery:     "图库",
	ModeInspect:     "看图",
	EditTip:         "快编 (E)",
	HoldOriginal:    "对比原图",
	HoldOriginalTip: "对比原图 (\\)",
	TitleClickTip:   "切换图片 (Ctrl+K)",
	ExitPureCanvas:  "退出纯画布 (Tab)",

	PrevImageTip: "上一张 (←)",
	NextImageTip: "下一张 (→)",
	InspectorTip: "照片信息 (I)",
	FilmstripTip: "胶片条 (T)",

	EmptyInspector:    "打开图片即可查看直方图、Oklab 主色卡与 EXIF 参数。",
	HistogramHeading:  "光色直方图",
	PaletteHeading:    "Oklab 主色调",
	MetadataHeading:   "图像规格",
	SpecResolution:    "分辨率",
	SpecFormat:        "格式",
	SpecSize:          "文件大小",
	SpecColor:         "色彩空间",
	ExifHeading:       "拍摄参数",
	SpecAperture:      "光圈",
	SpecShutter:       "快门",
	SpecISO:           "感光度",
	SpecFocal:         "焦距",
	FileHeading:       "文件位置",
	CopyResTip:        "点击复制分辨率",
	CopyFilenameTip:   "点击复制文件名",
	CopyPathTip:       "点击复制完整路径：",
	ExposureParamsTip: "点击复制拍摄参数",
	CameraLabel:       "相机",
	LensLabel:         "镜头",
	CapturedLabel:     "时间",
	SVGNoteFmt:        "SVG 提示：%d 项特性未渲染",
	CopySwatchTip:     "点击复制色值 ",
	HistMeanLuma:      "平均亮度",
	HistShadows:       "暗部占比",
	HistHighlights:    "亮部占比",
	SpecMegapixels:    "像素总量",
	OrientLandscape:   "横向",
	OrientPortrait:    "纵向",
	OrientSquare:      "方形",
	SpecMemory:        "显存占用",
	SpecAspectExact:   "宽高比例",
	SpecAlpha:         "透明通道",
	AlphaYes:          "包含透明",
	AlphaNo:           "不透明",
	SpecDPI:           "打印密度",
	SpecModified:      "修改时间",
	SpecSoftware:      "创作软件",
	SpecArtist:        "作者署名",
	SpecExpBias:       "曝光补偿",
	SpecWB:            "白平衡",
	WBAuto:            "自动",
	WBManual:          "手动",
	SpecMetering:      "测光模式",
	SpecFocal35:       "等效焦距",
	SpecGPS:           "拍摄坐标",
	CopyPixelsTip:     "点击复制总像素数",
	ClickCopyValueTip: "点击复制该参数",

	AspectHeading:          "裁剪比例",
	AspectFree:             "自由",
	AspectOrig:             "原图",
	AspectCustomLbl:        "自定义",
	CustomRatioApply:       "应用比例",
	LockAspectTip:          "锁定 / 解锁像素宽高比",
	FlipH:                  "水平翻转",
	FlipV:                  "垂直翻转",
	PresetsHeading:         "滤镜预设",
	PresetOrig:             "原片",
	PresetVivid:            "通透",
	PresetWarm:             "暖阳",
	PresetCool:             "冷冽",
	PresetMono:             "黑白",
	PresetPunch:            "高反差",
	PresetFuji:             "胶片",
	PresetCinema:           "青橙",
	PresetStrength:         "滤镜强度",
	AdjustHeading:          "光色调节",
	AutoEnhanceBtn:         "自动",
	AutoEnhanceTip:         "智能均衡光影与色偏（再次点击还原）",
	ToastAutoEnhanced:      "已应用智能光色优化",
	ToastAutoRestored:      "已还原自动优化前状态",
	WBEyedropperBtn:        "吸管",
	WBEyedropperTip:        "白平衡吸管",
	WBEyedropperHint:       "点击白色或中性灰区域校准白平衡",
	ToastWBPicked:          "已校准白平衡 (色温 %+d · 色调 %+d)",
	ClipWarnBtn:            "溢出",
	ClipWarnTip:            "溢出警告 (J)",
	BlackClipTip:           "暗部死黑溢出：%.1f%%（点击或按 J 切换画布提示）",
	WhiteClipTip:           "高光过曝溢出：%.1f%%（点击或按 J 切换画布提示）",
	CopyRecipeBtn:          "复制调色配方",
	CopyRecipeTip:          "复制配方 (Ctrl+Shift+C)",
	PasteRecipeBtn:         "粘贴调色配方",
	PasteRecipeTip:         "粘贴配方 (Ctrl+Shift+V)",
	ToastCopiedRecipe:      "已复制当前调色配方",
	ToastPastedRecipe:      "已粘贴调色配方",
	Exposure:               "曝光",
	Contrast:               "对比度",
	Highlights:             "高光",
	Shadows:                "阴影",
	Whites:                 "白场",
	Blacks:                 "黑场",
	Warmth:                 "色温",
	Tint:                   "色调",
	Vibrance:               "鲜艳度",
	Saturation:             "饱和度",
	Clarity:                "清晰度",
	Dehaze:                 "去雾",
	Sharpness:              "锐化",
	Vignette:               "暗角",
	SwapAspectTip:          "切换横竖构图比例 (X)",
	LightGroupHeading:      "光影",
	ColorGroupHeading:      "色彩",
	OpticsGroupHeading:     "质感",
	ResetGroupTip:          "重置本组参数",
	ToneCurveTab:           "曲线",
	HSLMixerTab:            "混色",
	LightSlidersTab:        "滑块",
	ColorGlobalTab:         "全局",
	CurveResetTip:          "重置当前通道曲线",
	CurveHint:              "单击添加锚点，拖拽塑形，双击删除锚点",
	HSLHue:                 "色相",
	HSLSat:                 "饱和度",
	HSLLum:                 "明度",
	ColorRed:               "红",
	ColorOrange:            "橙",
	ColorYellow:            "黄",
	ColorGreen:             "绿",
	ColorAqua:              "青",
	ColorBlue:              "蓝",
	SliderResetTip:         "双击归零",
	Reset:                  "重置",
	SaveOverwrite:          "覆盖原图",
	SaveActionBtn:          "保存",
	SaveActionTip:          "保存 (Ctrl+S)",
	SavePromptExitTitle:    "完成编辑并保存修改？",
	SavePromptSidebarTitle: "选择保存方式",
	SavePromptDirtyDescFmt: "「%s」包含未保存的编辑修改，请选择如何处理：",
	SavePromptCleanDescFmt: "选择将「%s」直接覆盖保存或另存为新文件：",
	SaveToCurrentBtn:       "保存到此图片",
	SaveAsNewBtn:           "另存为...",
	DontSaveBtn:            "不保存",
	CancelBtn:              "取消",
	ToastDiscardedEdits:    "已放弃本次编辑修改",
	CropTool:               "裁剪",
	EditTabAdjust:          "调色",
	AdjustTabTip:           "光影、色彩与胶片预设",
	CropTabTip:             "裁剪比例、旋转翻转、透视与校直 (C)",
	AnnotateTabTip:         "图形、序号、文字与马赛克标注 (A)",
	TransformHeading:       "旋转与翻转",
	StraightenHeading:      "水平校直",
	PerspectiveVTitle:      "垂直透视",
	PerspectiveHTitle:      "水平透视",
	DialModeLevelTip:       "水平校直 (-45° ~ +45°)",
	DialModePerspVTip:      "垂直透视校正（修正建筑仰拍倾倒）",
	DialModePerspHTip:      "水平透视校正（修正侧面斜拍畸变）",
	RulerToolBtn:           "拉直",
	RulerToolTip:           "画线拉直：沿地平线或垂直边缘拉一条线自动扶正",
	RulerStageHint:         "沿水平或垂直基准线拖拽即可扶正",
	ToastRulerLeveled:      "已按基准线自动校直 (%+.1f°)",
	ApplyCropBtn:           "应用裁剪",
	ApplyCropTip:           "应用当前裁剪画幅 (Enter)",
	ResetCropBtn:           "重置构图",
	Rotate90Tool:           "旋转 90°",
	AnnotateTool:           "标注",
	CompareTool:            "对比",
	CompareToolTip:         "开启 / 关闭前后分屏对比卷帘",
	StraightenDialTip:      "左右拖动调节 (-45° ~ +45° / 透视 ±30)，零点磁吸，双击归零",
	OriginalBadge:          "原图",
	EditedBadgeShort:       "调色后",
	CroppedSizeFmt:         "%d × %d",
	ExpandFullCropBtn:      "完整原图",
	ExpandFullCropTip:      "无损展开完整原图边界，重新调整裁剪范围",

	HistoryHeading:     "编辑记录",
	HistoryOriginal:    "初始原图",
	HistoryPresetFmt:   "预设 · %s",
	HistoryAutoEnhance: "智能自动调色",
	HistoryWBPick:      "吸管白平衡",
	HistoryCurveEdit:   "调整曲线",
	HistoryHSLEdit:     "调整混色 HSL",
	HistoryCropFmt:     "裁剪画面",
	HistoryExpandCrop:  "展开裁剪画幅",
	HistoryAddAnnFmt:   "添加%s",
	HistoryModifyAnn:   "调整标注",
	HistoryDeleteAnn:   "擦除/删除标注",
	HistoryClearAnn:    "清空标注",
	HistoryResetEdits:  "重置全部修改",
	HistoryTip:         "查看编辑记录并无损跳转步骤",

	ExactCropHeading:  "裁剪尺寸",
	ExactApplyBtn:     "应用尺寸",
	ExactApplyTip:     "按输入的像素宽高设置裁剪框 (Enter)",
	CropAlignHeading:  "画幅操作",
	CropCenterBtn:     "画面居中",
	CropFillCanvasBtn: "铺满画布",
	CropGridLabel:     "构图网格",
	GridThirds:        "九宫",
	GridGolden:        "黄金",
	GridSpiral:        "螺旋",
	GridDiag:          "对角",
	GridCenter:        "十字",
	GridNone:          "无",

	AnnotateHeading:       "标注工作区",
	AnnColorHeading:       "标注颜色",
	CustomColorBtn:        "自定义",
	CustomSwatchDotLabel:  "自定义取色器",
	CustomSwatchesLabel:   "自定义色板",
	SaveCustomColorTip:    "添加到自定义色板",
	RemoveCustomColorTip:  "移除自定义颜色",
	HexColorLabel:         "色值",
	AnnSizeHeading:        "笔触粗细",
	MosaicGrainHeading:    "马赛克粒度",
	MosaicBrushHeading:    "马赛克笔刷与粒度",
	AnnLayersHeading:      "已添加标注",
	AnnLayersEmpty:        "暂无标注",
	AnnInkStrokes:         "%d 笔",
	AnnNewInkLayer:        "新建图层",
	AnnNewInkLayerTip:     "下一笔画在新的墨迹图层上",
	ToolSelect:            "选择/漫游",
	ToolArrow:             "箭头",
	ToolLine:              "直线",
	ToolBox:               "矩形",
	ToolEllipse:           "椭圆",
	ToolPen:               "画笔",
	ToolMarker:            "荧光笔",
	ToolStep:              "序号",
	ToolText:              "文字",
	ToolMosaic:            "马赛克",
	ToolEraser:            "橡皮擦",
	EraserModeHeading:     "橡皮擦模式",
	EraserModePartial:     "局部擦除",
	EraserModeObject:      "对象擦除",
	EraserSizeHeading:     "橡皮大小",
	TextPlaceholder:       "输入标注文字...",
	TextStyleHeading:      "文字样式与排版",
	StylePlain:            "纯字",
	StyleBadge:            "卡片",
	StyleSolid:            "实底",
	StyleOutline:          "描边",
	StyleHighlight:        "底纹",
	FontMono:              "等宽",
	FontLabel:             "字体",
	FontDefault:           "系统默认",
	FontSearchPlaceholder: "搜索字体（支持中英文名称）...",
	FontNoMatch:           "无匹配字体",
	TextSizeLabel:         "字号",
	FillHeading:           "图形填充",
	FillOutline:           "仅描边",
	FillSoft:              "半透明",
	FillSolid:             "实心遮挡",
	OpacityLabel:          "不透明度",
	LayerFront:            "置顶",
	LayerBack:             "置底",
	LayerDuplicate:        "复制",
	LayerMoveUp:           "上移一层",
	LayerMoveDown:         "下移一层",
	LayerEditText:         "编辑文字",
	LayerMenuDelete:       "删除图层",
	MosaicShapeHeading:    "马赛克形状",
	MosaicShapeRect:       "矩形",
	MosaicShapeEllipse:    "椭圆",
	MosaicShapeBrush:      "涂抹",
	MosaicModeHeading:     "马赛克样式",
	MosaicModePixel:       "像素格",
	MosaicModeBlur:        "高斯磨砂",
	MosaicModeCrystal:     "蜂巢晶格",
	Undo:                  "撤销",
	Redo:                  "重做",
	Clear:                 "清空",

	CmdSearchPlaceholder: "搜索同目录图片或输入命令...",
	CmdNoResults:         "未找到匹配的命令或图片",
	CmdOpenImage:         "打开图片...",
	CmdOpenFolder:        "打开文件夹...",
	CmdNewWindow:         "新建看图窗口",
	CmdPasteImage:        "从剪贴板粘贴图片或文件",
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
	CmdCycleBg:           "切换外观主题（跟随系统 / 深色 / 浅色）",
	CmdCopyImage:         "复制合成图到剪贴板",
	CmdSaveCopy:          "保存编辑副本...",
	CmdCopyPath:          "复制当前文件完整路径",
	CmdShowInFolder:      "在文件资源管理器中显示",
	CmdTrashFile:         "移至回收站",
	CmdSwitchLang:        "切换界面语言（简体中文 / English）",

	MenuOpenImage:      "打开图片...",
	MenuOpenInNewWin:   "在新窗口打开图片...",
	MenuOpenFolder:     "打开文件夹...",
	MenuNewWindow:      "新建窗口",
	MenuPasteImage:     "粘贴图片",
	MenuShowInFolder:   "在资源管理器中显示",
	MenuCopyImage:      "复制图片",
	MenuCopyPath:       "复制文件路径",
	MenuFit:            "适应窗口",
	MenuActual:         "原始尺寸 1:1",
	MenuRotateCW:       "顺时针旋转 90°",
	MenuRotateCCW:      "逆时针旋转 90°",
	MenuPixelZoom:      "像素锐利放大",
	MenuQuickEdit:      "轻量快编",
	MenuExitQuickEdit:  "返回看图检视",
	MenuInspector:      "显示 / 隐藏信息栏",
	MenuPureCanvas:     "进入纯画布模式",
	MenuExitPureCanvas: "退出纯画布模式",
	MenuPin:            "窗口置顶",
	MenuBackdrop:       "外观主题",
	MenuViewDarkroom:   "视图与主题",
	MenuSwitchLang:     "Language: English",
	MenuCommandPalette: "打开命令面板",
	MenuSettings:       "设置...",
	MenuFullscreen:     "全屏模式",
	MenuFilmstrip:      "底部胶片缩略图条",
	MenuCloseImage:     "关闭图片",
	MenuMoveToTrash:    "移至回收站",

	ThemeSystem: "跟随系统",
	ThemeDark:   "深色",
	ThemeLight:  "浅色",

	ToastPinned:             "已开启窗口置顶",
	ToastUnpinned:           "已取消窗口置顶",
	ToastPixelOn:            "已开启像素风锐利放大",
	ToastPixelOff:           "已切换平滑插值缩放",
	ToastCopiedFmt:          "已复制 %s",
	ToastCopiedPath:         "已复制文件完整路径",
	ToastCopyingImg:         "正在合成图片到剪贴板...",
	ToastCopiedImg:          "已复制图片到剪贴板",
	ToastPastedImg:          "已打开剪贴板图片",
	ToastClipboardEmpty:     "剪贴板中没有可用的图片或图像文件",
	ArchiveOpening:          "正在读取压缩包目录，按 Esc 取消",
	ToastSavedCopyFmt:       "已保存副本：%s",
	ToastSavedOrigFmt:       "已安全覆盖原文件：%s",
	ToastResetEdits:         "已重置全部快编调整",
	ToastUndoAnn:            "已撤销上一笔标注",
	ToastRedoAnn:            "已重做标注",
	ToastDeletedAnn:         "已删除选中标注",
	ToastTrashedFmt:         "已移至回收站：%s",
	ToastBackdropFmt:        "外观主题：%s",
	ToastLangSwitched:       "已切换语言：简体中文",
	ToastCopyFailed:         "复制失败：",
	ToastSaveFailed:         "保存失败：",
	ToastTrashFailed:        "删除失败：",
	ToastAssocDone:          "已将 aicsiy 注册到 Windows「打开方式」菜单",
	ToastAssocRemoved:       "已移除 Windows「打开方式」关联",
	ToastAssocFailed:        "文件关联操作失败：",
	ToastShellThumbEnabled:  "已启用资源管理器缩略图扩展",
	ToastShellThumbDisabled: "已禁用资源管理器缩略图扩展",
	ToastShellThumbFailed:   "缩略图扩展设置失败：",
	ToastNewWinFailed:       "无法打开新窗口：",
	ToastClickCopyTip:       "点击复制提示内容",
	ToastCopiedBadge:        "已复制",
	ToastDismissTip:         "关闭提示",

	SettingsTip:               "设置 (Ctrl+,)",
	SettingsTitle:             "设置",
	CatGeneral:                "通用",
	CatAppearance:             "外观",
	CatViewing:                "看图",
	CatExport:                 "导出",
	CatShortcuts:              "快捷键",
	CatAbout:                  "关于",
	SetSecBackdrop:            "主题模式",
	SetSecSystem:              "系统集成",
	SetSecAppWindow:           "应用与窗口",
	SetSecFileSafety:          "文件安全",
	SetSecAlphaBg:             "透明背景",
	SetSecAccessibility:       "辅助清晰度",
	SetSecUiChrome:            "界面与显隐",
	SetSecZoomRender:          "缩放与渲染",
	SetSecBrowseSlide:         "浏览与放映",
	SetSecMetadata:            "元数据",
	SetAutoHideChromeTitle:    "静止自动隐藏工具栏",
	SetAutoHideChromeSub:      "鼠标在画布静止后轻盈淡隐，移动即恢复",
	SetAlphaGridToneTitle:     "棋盘格色调",
	AlphaToneDark:             "深色",
	AlphaToneLight:            "浅色",
	SetConfirmDelSub:          "移至回收站前弹出确认提示",
	SetFitNoUpscaleSub:        "适应窗口时不超过 100% 原始尺寸",
	SetLockZoomSub:            "切换图片时保持当前缩放与位置",
	AboutDesc:                 "原生 GPU 图像查看与轻量快编工具",
	AboutEngineLabel:          "渲染引擎",
	AboutEngineVal:            "MyGo Native GPU · 纯 Go 零依赖",
	AboutArchLabel:            "运行环境",
	AboutCodecsVal:            "PNG, APNG, JPG, JPEG, JPE, JFIF, WebP, GIF, BMP, DIB, TIF, TIFF, SVG, AVIF, HEIC, HEIF, JXL, EXR, PSD, DDS, TGA, ICO, CUR, QOI, KRA, JXR, WDP, HDP, CR2, CR3, NEF, ARW, DNG, RAF, ORF, RW2, PEF",
	AboutConfigLabel:          "配置文件",
	AboutUpdateIdle:           "手动检查 GitHub 是否有新版本",
	AboutFormatsTitleFmt:      "支持的文件格式（共 %d 种）",
	AboutFmtCommon:            "常用、动图与矢量",
	AboutFmtNextGen:           "次世代与 HDR",
	AboutFmtPro:               "专业图像与资产",
	AboutFmtRAW:               "相机 RAW 预览",
	AboutFmtExportFmt:         "支持导出格式（共 %d 种）",
	AboutSecRuntime:           "运行环境与诊断",
	AboutLogsLabel:            "崩溃日志",
	AboutCopyInfoShort:        "复制信息",
	AboutRevealShort:          "定位文件",
	AboutOpenDirShort:         "打开目录",
	SetLangTitle:              "界面语言",
	SetLangAuto:               "跟随系统",
	SetAlphaGridTitle:         "透明区域棋盘格",
	ZoomFineHeading:           "缩放",
	SetSecAccent:              "强调色",
	SetAccentModeTitle:        "色彩来源",
	AccentOptSystem:           "跟随系统",
	AccentOptCustom:           "自定义",
	SetAccentColorTitle:       "自定义颜色",
	SetReduceTransTitle:       "减弱透明度",
	SetIncContrastTitle:       "增强对比度",
	SetSecUIScale:             "界面缩放",
	SetUIScaleTitle:           "应用内缩放比例",
	SetUIScaleSub:             "独立调整工具栏、面板与文字大小，不影响画布实际像素缩放",
	SetUIScaleCustomTitle:     "自定义倍率",
	SetUIScaleCustomSub:       "75%–200% 微调，回车或失焦生效",
	UIScaleDecreaseTip:        "缩小界面 (-5%)",
	UIScaleIncreaseTip:        "放大界面 (+5%)",
	UIScaleResetBtn:           "恢复 100%",
	CmdUIScaleUp:              "界面缩放：放大",
	CmdUIScaleDown:            "界面缩放：缩小",
	CmdUIScaleReset:           "界面缩放：恢复 100%",
	ToastUIScaleFmt:           "界面缩放：%d%%",
	DualCompareTip:            "双图对比 (C)",
	MenuDualCompare:           "双图对比",
	MenuCompareWithCur:        "与当前图对比",
	CompareSideBySideTip:      "左右并排对比",
	CompareSplitTip:           "卷帘叠图对比",
	CompareSyncLockTip:        "同步缩放与平移（点击解锁）",
	CompareSyncUnlockTip:      "独立缩放与平移（点击同步）",
	CompareSwapTip:            "交换左右图片 (A ⇄ B)",
	CompareExitTip:            "退出双图对比 (Esc)",
	CompareEmptyTitle:         "选择或拖入对比图片",
	CompareEmptyHint:          "支持拖放图片到此处、选择文件或 Ctrl+V 粘贴",
	ComparePickBtn:            "选择图片",
	ComparePasteBtn:           "粘贴图片",
	CompareReplaceA:           "替换 A 图...",
	CompareReplaceB:           "替换 B 图...",
	CompareExitKeep:           "退出并保留当前焦点图",
	CompareCopySlotFmt:        "复制 %s 图",
	CompareShowInFolderFmt:    "在资源管理器中显示 %s 图",
	CompareSwitchToSplit:      "切换为卷帘对比",
	CompareSwitchToSideBySide: "切换为并排对比",
	CompareViewSub:            "视图",
	CompareSyncShort:          "同步缩放与平移",
	CompareSwapShort:          "交换 A / B",
	CompareExitShort:          "退出双图对比",
	CompareFlickerBadge:       "瞬切",
	CompareFlickerHint:        "按住 \\ 瞬切另一张",
	CompareDiffHeading:        "A / B 规格对照",
	CompareDiffSame:           "一致",
	CmdDualCompare:            "开启 / 退出双图对比",
	CmdCompareToggleLayout:    "双图对比：切换并排 / 卷帘",
	CmdCompareToggleSync:      "双图对比：切换同步缩放",
	CmdCompareSwap:            "双图对比：交换 A ⇄ B",
	CmdComparePickB:           "双图对比：选择替换 B 图...",
	ScDualCompare:             "双图对比",
	ToastCompareEntered:       "已进入双图对比（按住 \\ 瞬切，Esc 退出）",
	ToastCompareSyncOn:        "已开启同步缩放与平移",
	ToastCompareSyncOff:       "已切换为独立缩放与平移",
	ToastCompareSwapped:       "已交换 A / B 图片",
	SetPinTitle:               "窗口始终置顶",
	SetWinAssocTitle:          "默认打开方式",
	BtnRegisterAssoc:          "立即注册",
	BtnUnregisterAssoc:        "取消关联",
	SetShellThumbTitle:        "资源管理器缩略图扩展",
	SetShellThumbSub:          "为 PSD、EXR、DDS、TGA、QOI、KRA、SVG（及缺失系统解码器时的 JXL）提供缩略图",
	BtnEnableShellThumb:       "启用缩略图",
	BtnDisableShellThumb:      "禁用缩略图",
	SetRAWEngineTitle:         "RAW 解码引擎",
	SetWheelTitle:             "滚轮默认动作",
	WheelOptZoom:              "光标缩放",
	WheelOptNav:               "切换图片",
	SetOpenTargetTitle:        "打开新图片",
	OpenOptAsk:                "每次询问",
	OpenOptReplace:            "替换当前",
	OpenOptNewWin:             "新建窗口",
	SetOpenViewTitle:          "打开模式",
	OpenViewStandard:          "标准看图",
	OpenViewPureCanvas:        "纯画布",
	OpenChoiceTitle:           "选择打开方式",
	OpenChoiceDescFmt:         "当前窗口已有画面，如何打开「%s」？",
	OpenChoiceMultiFmt:        "当前窗口已有画面，如何打开所选的 %d 项内容？",
	OpenChoiceNewWinBtn:       "在新窗口中打开",
	OpenChoiceReplaceBtn:      "替换当前图片",
	OpenChoiceRemember:        "记住我的选择（可在「设置 → 通用」中更改）",
	SetDefZoomTitle:           "打开初始缩放",
	DefZoomFit:                "适应窗口",
	DefZoomActual:             "原始 1:1",
	SetPixelTitle:             "像素锐利放大",
	SetFilmstripTitle:         "底部胶片栏",
	SetMinimapTitle:           "缩放漫游小地图",
	SetExportFmtTitle:         "默认另存格式",
	ExportFmtAuto:             "跟随原图",
	SetWebPLosslessNote:       "WebP 导出使用纯 Go 无损编码（VP8L），不受上方有损品质滑块影响",
	SetJpegQualTitle:          "有损导出品质",
	SetResetDefaults:          "恢复默认设置",
	ToastSettingsReset:        "已恢复默认设置",
	SetSecExportPref:          "导出参数",
	SetSecFileSystem:          "文件与系统",
	ScSearchHint:              "搜索功能或快捷键...",
	ScPressNewKey:             "按下快捷键...",
	ScUnbound:                 "未绑定",
	ScClickToBind:             "点击录制快捷键（Esc 取消）",
	ScResetItemTip:            "恢复此项默认快捷键",
	ScDeleteItemTip:           "删除 / 解绑此快捷键",
	ScResetAllBtn:             "恢复全部默认",
	ToastScResetAll:           "已恢复全部默认快捷键",
	ToastScReboundFmt:         "已将「%s」快捷键设为 %s",
	ToastScConflictFmt:        "已将「%s」设为 %s（原「%s」已解除绑定）",
	ToastScDeletedFmt:         "已解除「%s」的快捷键绑定",
	ScPrevImage:               "上一张图片",
	ScNextImage:               "下一张图片",
	ScZoomIn:                  "放大画面",
	ScZoomOut:                 "缩小画面",
	ScCloseWindow:             "关闭当前窗口",

	SortByName:               "文件名",
	SortByModTime:            "修改时间",
	SortBySize:               "文件大小",
	SortByType:               "文件类型",
	SortAsc:                  "升序",
	SortDesc:                 "降序",
	MenuSortBy:               "文件夹排序",
	MenuTransformSub:         "旋转与翻转",
	MenuCopySub:              "复制",
	MenuSaveAs:               "另存为...",
	MenuMoreSub:              "更多",
	MenuRenameFile:           "重命名...",
	MenuCopyFile:             "复制文件",
	MenuSetWallpaper:         "设为桌面壁纸",
	MenuPrintImage:           "打印图片...",
	MenuOpenWith:             "用其他应用打开...",
	MenuRefreshFolder:        "刷新目录 / 重新加载",
	MenuGallery:              "缩略图网格视图",
	MenuSlideshow:            "幻灯片放映",
	RenameTitle:              "重命名图片",
	RenamePlaceholder:        "输入新文件名...",
	RenameConfirmBtn:         "重命名",
	ConfirmDeleteTitle:       "移至回收站？",
	ConfirmDeleteDescFmt:     "确定要将「%s」移至系统回收站吗？",
	ConfirmDeleteBtn:         "移至回收站",
	ToastRenamedFmt:          "已重命名为 %s",
	ToastRenameFailed:        "重命名失败：",
	ToastCopyFileClip:        "已复制原文件到剪贴板",
	ToastWallpaperSet:        "已设为桌面壁纸",
	ToastWallpaperFail:       "设置壁纸失败：",
	ToastPrintStarted:        "已调用系统打印",
	ToastPrintFailed:         "打印失败：",
	ToastOpenWithFail:        "打开方式调用失败：",
	ToastRefreshed:           "已刷新当前目录与画面",
	ToastLosslessRotFmt:      "已无损旋转保存 %s（完整保留 EXIF）",
	ToastAnimStaticNote:      "动图编辑仅导出当前暂停帧为静态图",
	ResizeHeading:            "输出尺寸",
	ResizeResetBtn:           "原始尺寸",
	ResizeApplyTip:           "应用目标导出分辨率",
	SetColorMgmtTitle:        "ICC 色彩管理",
	SetPreserveMetaTitle:     "默认保留 EXIF 元数据",
	SetConfirmDelTitle:       "删除前二次确认",
	SetLoopNavTitle:          "循环浏览文件夹",
	SetSlideshowSecTitle:     "幻灯片间隔",
	ToastWrapToFirst:         "已循环回到第 1 张",
	ToastWrapToLast:          "已循环跳至最后一张",
	ToastAtFirstImage:        "已是第一张图片",
	ToastAtLastImage:         "已是最后一张图片",
	BtnOpenDefaultApps:       "系统默认应用",
	GalleryTitle:             "图库网格",
	GallerySearchHint:        "筛选当前文件夹图片...",
	GalleryCountFmt:          "%d 张图片",
	GalleryPageFmt:           "第 %d/%d 页",
	SlideshowBadgeFmt:        "幻灯片 · %ds",
	SlideshowPaused:          "已暂停",
	AnimPlayTip:              "播放动图 (Space)",
	AnimPauseTip:             "暂停动图 (Space)",
	AnimPrevFrameTip:         "上一帧 (,)",
	AnimNextFrameTip:         "下一帧 (.)",
	AnimFrameFmt:             "帧 %d/%d",
	PageLabelFmt:             "第 %d/%d 页",
	PagePrevTip:              "上一页 (,)",
	PageNextTip:              "下一页 (.)",
	SaveStripEXIFLabel:       "去除 EXIF / GPS 等隐私元数据",
	SaveStripEXIFHint:        "仅对本次保存生效，不保存不会更改原图（仍保留 ICC 色彩配置）",
	SaveNotReady:             "图片尚未加载完成，暂时无法保存",
	SaveSourceChanged:        "源文件已被其他程序修改。已停止保存，请重新加载图片后再编辑。",
	SaveTimeout:              "保存还未完成，已暂停退出。请稍后重试。",
	SaveNoOverwriteTemp:      "剪贴板临时图像无原路径，请使用「另存为」导出",
	SaveNoOverwriteAnim:      "动图无法原地覆盖（会丢失动画帧），请使用「另存为」导出当前帧",
	SaveNoOverwriteMultiPage: "多页图像无法原地覆盖（会丢失其余页），请使用「另存为」导出当前页",
	SaveNoOverwriteHDR:       "HDR 图像请使用「另存为」导出 16-bit PQ PNG 以保留高动态范围",
	SaveNoOverwriteFmt:       "%s 格式为只读或不支持原地覆盖，请使用「另存为」导出副本",
	SaveInProgressToast:      "正在保存图片，请稍候…",
	ScGallery:                "切换缩略图网格",
	ScSlideshow:              "开始 / 停止幻灯片",
	ScRenameFile:             "重命名当前图片",
	ScRefresh:                "刷新目录与图片",
	ScCopyFile:               "复制原文件",
	ScPrint:                  "打印图片",
	ScTogglePlay:             "播放 / 暂停动图或幻灯片",
	ScPrevFrame:              "上一帧 / 上一页",
	ScNextFrame:              "下一帧 / 下一页",
	MenuFitWidth:             "适应宽度 (长图)",
	ZoomStopFitWidth:         "适宽",
	MenuLockZoom:             "切图锁定缩放与位置",
	MenuAlphaGridLight:       "浅色棋盘格",
	SetFitNoUpscaleTitle:     "小图禁止放大",
	SetLockZoomTitle:         "切图锁定缩放",
	ToastFitWidthOn:          "适应宽度（滚轮可上下浏览长图）",
	ToastLockZoomOn:          "已锁定缩放与位置（切图保持视角）",
	ToastLockZoomOff:         "已取消锁定缩放",
	ToastAlphaLightOn:        "透明背景棋盘格：浅色",
	ToastAlphaLightOff:       "透明背景棋盘格：深色",
	ScFitWidth:               "适应宽度（长图阅读）",
	ScLockZoom:               "切图锁定缩放与位置",
	ScAlphaGridMode:          "切换浅色 / 深色棋盘格",
	ScPermDelete:             "永久删除图片（跳过回收站）",
	PermDeleteTitle:          "永久删除此图片？",
	PermDeleteDescFmt:        "将直接从磁盘永久删除 %s，无法从回收站恢复。",
	PermDeleteConfirm:        "永久删除",
	ToastPermDeletedFmt:      "已永久删除 %s",
	ToastPermDelFail:         "永久删除失败：",
	MenuPermDelete:           "永久删除...",
	TextMultilineHint:        "Enter 确认 · Shift+Enter 换行",
	AboutCheckUpdateBtn:      "检查更新",
	AboutCheckingUpdate:      "正在检查 GitHub 最新版本...",
	AboutUpToDateFmt:         "当前已是最新版本 (%s)",
	AboutUpdateAvailFmt:      "发现新版本 %s",
	AboutUpdateErrFmt:        "检查更新失败：%s",
	AboutStarGitHubBtn:       "去 GitHub 给个 Star",
	AboutStarGitHubTip:       "在浏览器打开 aicsiy GitHub 仓库并点亮 Star",
	AboutSecUpdate:           "软件更新",
	AboutLastCheckedFmt:      "上次检查：%s",
	AboutSkippedVerFmt:       "已跳过版本 %s",
	AboutAutoUpdateTitle:     "自动检查更新",
	AboutAutoUpdateDesc:      "默认关闭；开启后会在启动片刻后静默检查（每 24 小时一次），发现新版仅以提示点提醒",
	AboutPrereleaseTitle:     "接收预发布 (Beta) 版本",
	AboutPrereleaseDesc:      "包含 GitHub 预发布测试版，关闭后仅检查正式稳定版",
	AboutDownloadUpdateBtn:   "下载更新",
	AboutDownloadingFmt:      "正在下载 %s · %s",
	AboutSkipVersionBtn:      "跳过此版本",
	AboutBrowserReleaseBtn:   "浏览器查看",
	AboutReplaceConsentTitle: "新版本已下载完成，是否立即替换并重启？",
	AboutReplaceConsentDesc:  "需经你同意才会替换当前便携程序（自动备份旧版，随后重启生效；点「暂不替换」不会更改任何文件）",
	AboutReplaceConfirmBtn:   "同意替换并重启",
	AboutReplaceLaterBtn:     "暂不替换",
	AboutDownloadedReady:     "更新安装包已下载完成",
	AboutOpenFileBtn:         "打开文件",
	AboutRetryDownloadBtn:    "重试下载",
	AboutReplaceErrFmt:       "替换程序失败：%s",
	AboutDownloadErrFmt:      "下载更新失败：%s",
	AboutPrereleaseBadge:     "Beta",
	AspectA4Portrait:         "A4竖",
	GalleryPrevPage:          "上一页",
	GalleryNextPage:          "下一页",
	PaletteTitle:             "命令面板",
	SlideshowStop:            "停止放映",
	ResizeWidthLabel:         "输出宽度",
	ResizeHeightLabel:        "输出高度",
	AnnBold:                  "加粗",
	AnnItalic:                "斜体",
	AnnUnderline:             "下划线",
	AnnClear:                 "清空搜索",
	ArchivePwdTitle:          "输入压缩包密码",
	ArchivePwdDescFmt:        "“%s”已加密，请输入密码解锁浏览（密码仅存内存，退出即销毁）",
	ArchivePwdPlaceholder:    "输入密码…",
	ArchivePwdUnlockBtn:      "解锁",
	ArchivePwdWrongErr:       "密码不正确，请重新输入",
	ArchivePwdShowTip:        "显示密码",
	ArchivePwdHideTip:        "隐藏密码",
	ArchiveReadOnlyBadge:     "压缩包",
	ArchiveEncryptedBadge:    "加密",
	SaveNoOverwriteArchive:   "压缩包内图片为只读，无法原地覆盖，已切换为另存为外部文件",
	MenuShowArchiveInFolder:  "在文件夹中显示压缩包",
	MenuExtractSaveAs:        "提取图片另存为…",
	ToastArchiveBackendMiss:  "需要安装 NanaZip 或 7-Zip 才能打开此格式或加密压缩包",
	ToastArchiveEmpty:        "压缩包里没有支持的图片",
	ToastArchiveOpenFailed:   "无法打开压缩包，请检查文件是否完整且可读取",
	ToastArchiveReadOnly:     "压缩包为只读模式，无法修改或删除内部文件",
	SetSecArchive:            "压缩包浏览",
	SetArchiveEngineTitle:    "外部解压引擎（7z / RAR / 加密包）",
	SetArchiveEngineDetected: "已检测到 %s",
	SetArchiveEngineMissing:  "未检测到 NanaZip 或 7-Zip（仅支持无加密 ZIP/CBZ）",
	SetArchiveQuotaTitle:     "固实压缩包缓存上限",
	SetArchiveQuotaSub:       "大固实包按配额写入临时盘（加密包全程 AES-256-GCM 密文落盘）",
	WallpaperModalTitle:      "设为桌面壁纸",
	WallpaperModeFill:        "填充",
	WallpaperModeFit:         "适应",
	WallpaperModeCenter:      "居中",
	WallpaperModeStretch:     "拉伸",
	WallpaperHint:            "拖动画面调整构图 · 滚轮或 +/- 缩放 · 双击重置",
	WallpaperBgLabel:         "背景色",
	WallpaperBgAutoTip:       "从图片边缘自动取色",
	WallpaperTaskbarTip:      "显示 / 隐藏任务栏遮挡预览",
	WallpaperResetTip:        "重置缩放与位置 (0)",
	WallpaperApplyBtn:        "设为壁纸",
	WallpaperApplyingBtn:     "正在设置…",
	WallpaperMonitorAll:      "全部屏幕",
	WallpaperMonitorFmt:      "屏幕 %d",
	WallpaperOutputFmt:       "输出 %d × %d",
	WallpaperZoomTip:         "壁纸缩放倍率",
	ZoomStopFitHeight:        "适应高度",
	ZoomCustomPlaceholder:    "自定义 %",
	DefZoomFitWidth:          "适应宽度",
	ToastSlideshowFinished:   "幻灯片已播至最后一张",
	ScCompareFocus:           "切换对比焦点 (A / B)",
	ScCompareSwap:            "交换对比图片 (A ↔ B)",
	ScCompareLayout:          "切换对比布局 (并排 / 卷帘)",
	ScCompareSync:            "切换对比同步缩放",
	ToastCompareFocusFmt:     "对比焦点已切换至槽位 %s",
	CmdCompareSwitchFocus:    "双图对比：切换 A / B 焦点",
	ScAliasesHeading:         "常用副键（第二绑定）",
	ScAliasesSub:             "默认启用；当主快捷键被重新绑定或发生冲突时自动让位",
	ScAliasShadowed:          "已让位",
	ToastScAliasShadowFmt:    "已将「%s」设为 %s（已停用「%s」的副键）",
	SetArchiveCLITitle:       "自定义解压程序路径",
	SetArchiveCLISub:         "留空自动检测 NanaZip / 7-Zip；也可指定 7z.exe 或 NanaZipC.exe 完整路径",
	SetArchiveCLIPlaceholder: "例如 C:\\Program Files\\7-Zip\\7z.exe",
	SetArchiveCLIBrowse:      "浏览",
	SetArchiveCLIClear:       "清除",
	SetArchiveCLIInvalidErr:  "路径不存在或不是可执行文件，请检查后重试",

	// Wave 2: Sorting, Filtering, Gallery Multi-Select & Batch Ops
	SortByDateTaken:          "拍摄时间",
	SortByShuffle:            "随机乱序",
	ReshuffleBtn:             "重新打乱",
	ToastReshuffled:          "已重新随机排列当前目录",
	FilterAll:                "全部",
	FilterRAW:                "RAW",
	FilterAnimated:           "动图",
	FilterStatic:             "静图",
	GalleryFilterHint:        "搜索文件名或输入 ext:cr3 / type:raw…",
	GallerySelectMode:        "多选",
	GallerySelectAll:         "全选",
	GalleryClearSelection:    "取消选择",
	GallerySelectedFmt:       "已选 %d 项",
	GalleryBatchMove:         "移动到…",
	GalleryBatchCopy:         "复制到…",
	GalleryBatchRename:       "批量重命名",
	GalleryBatchConvert:      "批量转码",
	GalleryBatchTrash:        "批量删除",
	GalleryBatchCompare:      "对比所选两张",
	BatchRenameTitle:         "批量重命名",
	BatchRenamePatternLbl:    "命名模板",
	BatchRenamePatternHint:   "支持 {name} 原名、{n} / {n:03} 序号、{date} 日期",
	BatchRenameStartLbl:      "起始序号",
	BatchRenamePreviewHdr:    "重命名预览",
	BatchRenameApplyBtn:      "开始重命名",
	ToastBatchRenamedFmt:     "已批量重命名 %d 个文件",
	ToastBatchRenameFailFmt:  "批量重命名部分失败：%s",
	BatchConvertTitle:        "批量转码导出",
	BatchConvertFormatLbl:    "目标格式",
	BatchConvertQualityLbl:   "有损品质",
	BatchConvertOutputLbl:    "输出目录",
	BatchConvertPickDir:      "选择目录…",
	BatchConvertStripMeta:    "剥离 EXIF / GPS 隐私元数据",
	BatchConvertStartBtn:     "开始转码",
	BatchConvertProgressFmt:  "正在转码 %d / %d…",
	ToastBatchConvertedFmt:   "已批量导出 %d 张图片",
	ToastBatchConvertFailFmt: "批量转码失败：%s",
	ToastBatchTrashedFmt:     "已将 %d 个文件移至回收站",

	// Wave 2: Quick Triage Archiving & Undo
	TriageTitle:          "快捷分类归档",
	TriageHint:           "按数字键 1–9 快速归档到对应目录 · Ctrl+Z 撤回上次移动",
	TriageMoveMode:       "移动",
	TriageCopyMode:       "复制",
	TriageEmptySlot:      "点击绑定归档目录",
	TriageAssignFolder:   "设置目录…",
	TriageClearSlot:      "清空槽位",
	TriagePickFolder:     "选择归档目标目录",
	TriageUndoBtn:        "撤回上次归档 (Ctrl+Z)",
	TriageSettingsTitle:  "快捷归档目录",
	TriageSettingsSub:    "最多配置 9 个常用分类目录，看图或图库中按 M 键一键分拣",
	MenuQuickTriage:      "快捷分类归档…",
	CmdQuickTriage:       "打开快捷分类归档 (1–9)",
	ScQuickTriage:        "快捷分类归档弹窗",
	ToastTriageMovedFmt:  "已移动 %d 项到「%s」（Ctrl+Z 可撤回）",
	ToastTriageCopiedFmt: "已复制 %d 项到「%s」",
	ToastTriageUndoneFmt: "已撤回上次归档（还原 %d 项）",
	ToastTriageFailed:    "归档操作失败：",

	// Wave 2: Custom Presets, .cube 3D LUT & 8-Color HSL
	PresetCustomHeading:   "自定义预设",
	PresetSaveBtn:         "存为预设",
	PresetSaveTitle:       "保存自定义调色预设",
	PresetNamePlaceholder: "输入预设名称…",
	PresetRenameBtn:       "重命名",
	PresetDeleteBtn:       "删除",
	PresetImportBtn:       "导入预设…",
	PresetExportBtn:       "导出预设…",
	ToastPresetSavedFmt:   "已保存预设「%s」",
	ToastPresetDeletedFmt: "已删除预设「%s」",
	ToastPresetImported:   "已导入调色预设",
	ToastPresetExported:   "已导出调色预设",
	ToastPresetFailed:     "预设操作失败：",
	LUTHeading:            "3D LUT (.cube)",
	LUTLoadBtn:            "加载 .cube…",
	LUTClearBtn:           "移除 LUT",
	LUTIntensity:          "LUT 强度",
	LUTNone:               "未加载 LUT",
	ToastLUTLoadedFmt:     "已加载 LUT：%s",
	ToastLUTFailed:        "无法加载 .cube LUT：",
	ColorPurple:           "紫",
	ColorMagenta:          "品红",

	// Wave 2: Denoise, Grain, Spot Heal, Smart Trim, Nearest Resize, Frame & Watermark
	Denoise:               "降噪",
	Grain:                 "胶片颗粒",
	SpotHealBtn:           "点修",
	SpotHealTip:           "瑕疵点修画笔（点击画面局部修复污点/灰尘）",
	SpotHealHint:          "点击瑕疵位置进行周边融合修复，右键或 Esc 退出",
	SpotHealSize:          "修复半径",
	SpotHealClear:         "清空点修",
	ToastSpotHealApplied:  "已添加局部点修",
	HistorySpotHeal:       "瑕疵点修",
	SmartTrimBtn:          "智能去白边",
	SmartTrimTip:          "自动检测并裁去图像四周纯色或透明白边",
	ToastSmartTrimmed:     "已智能裁去纯色/透明边距",
	ToastSmartTrimNone:    "未检测到可裁去的均匀边距",
	ResizeNearestLabel:    "邻近插值（像素画）",
	ResizeNearestTip:      "导出缩放时保留硬朗像素边缘，适合像素画与图标",
	FrameWatermarkHeading: "相框与水印",
	FrameExifToggle:       "导出 EXIF 相框",
	FrameStyleDarkroom:    "暗房黑边",
	FrameStyleWhite:       "画廊白边",
	FrameStyleMinimal:     "极简底栏",
	WatermarkToggle:       "角落文字水印",
	WatermarkPlaceholder:  "输入水印文字（如 © 摄影师）…",
	WatermarkPosition:     "水印位置",
	WatermarkPosBR:        "右下",
	WatermarkPosBL:        "左下",
	WatermarkPosTR:        "右上",
	WatermarkPosTL:        "左上",
	WatermarkOpacity:      "水印透明度",
	ClipShadowOnly:        "暗部溢出",
	ClipHighlightOnly:     "高光溢出",

	// Wave 2: Pixel Inspector Loupe & Ruler
	PixelInspectorTitle:    "像素取色与标尺",
	PixelInspectorTip:      "开启像素取色放大镜与测距标尺 (Shift+I)",
	MenuPixelInspector:     "像素取色放大镜 / 标尺",
	CmdPixelInspector:      "切换像素取色放大镜与标尺",
	ScPixelInspector:       "像素取色放大镜 / 标尺",
	PixelCoordsFmt:         "X %d · Y %d",
	PixelRGBFmt:            "RGB %d, %d, %d",
	PixelHexFmt:            "HEX %s",
	PixelHSLFmt:            "HSL %d° %d%% %d%%",
	PixelRulerHint:         "左键点击复制色值 · 拖拽两点测量像素距离与角度",
	PixelRulerDistFmt:      "距离 %.1f px · Δ(%d, %d) · %.1f°",
	PixelCopyHexTip:        "点击复制当前像素色值",
	ToastPixelInspectorOn:  "已开启像素取色放大镜（左键复制色值，拖拽测距）",
	ToastPixelInspectorOff: "已关闭像素取色放大镜",

	// Wave 2: GPS Map Jump, Privacy Strip & Histogram Hover / Parade
	SpecGPSAlt:               "拍摄海拔",
	GPSOpenMapBtn:            "在地图中查看",
	GPSOpenMapTip:            "在浏览器打开该拍摄坐标位置",
	SetMapProviderTitle:      "GPS 地图服务",
	SetMapProviderSub:        "点击照片拍摄坐标时默认跳转的在线地图",
	MapProviderOSM:           "OpenStreetMap",
	MapProviderGoogle:        "Google Maps",
	MapProviderAMap:          "高德地图",
	MenuStripMetadata:        "剥离隐私元数据另存为…",
	CmdStripMetadata:         "剥离 EXIF / GPS 隐私元数据并另存为…",
	ToastMetadataStrippedFmt: "已剥离隐私元数据并保存：%s",
	ToastMetadataStripFailed: "剥离元数据失败：",
	HistHoverFmt:             "灰阶 %d · 占比 %.2f%%",
	HistModeRGB:              "RGB 直方图",
	HistModeParade:           "RGB 分量波",

	// Wave 2: Dual-Page Manga/Comic Reading Mode
	ReadingSingle:     "单页模式",
	ReadingDualLTR:    "双页（从左到右）",
	ReadingDualRTL:    "双页（日漫从右到左）",
	MenuReadingLayout: "阅读排版",
	CmdToggleDualPage: "切换单页 / 双页漫画阅读模式",
	ScToggleDualPage:  "切换单页 / 双页阅读",
	ToastDualPageLTR:  "已切换为双页阅读（从左到右，跨页宽图自动单页）",
	ToastDualPageRTL:  "已切换为日漫双页阅读（从右到左，跨页宽图自动单页）",
	ToastSinglePage:   "已恢复单页看图模式",

	// Wave 2: Animation Speed & Frame Extraction
	AnimSpeedLabel:             "倍速",
	AnimSpeedTip:               "切换动图播放倍速 (0.25x – 2.0x)",
	AnimExportFramesBtn:        "拆帧导出",
	AnimExportFramesTip:        "将动图全部帧导出为 PNG 序列",
	MenuExportAnimFrames:       "导出动图全部帧…",
	CmdExportAnimFrames:        "动图拆帧导出为 PNG 序列…",
	ToastAnimSpeedFmt:          "动图播放速度：%.2gx",
	ToastAnimFramesExportedFmt: "已导出 %d 帧至「%s」",
	ToastAnimFramesFailed:      "动图拆帧失败：",

	// Wave 2: Annotation 12-Tool Shortcuts, Spotlight, Text Align & Step Start
	ToolSpotlight:         "聚光灯",
	SpotlightShapeRect:    "圆角矩形",
	SpotlightShapeEllipse: "椭圆聚光",
	SpotlightDimLabel:     "周边暗化",
	TextAlignHeading:      "对齐方式",
	TextAlignLeft:         "左对齐",
	TextAlignCenter:       "居中",
	TextAlignRight:        "右对齐",
	StepStartLabel:        "起始序号",
	ScAnnGroup:            "标注工具",
	ScAnnSelect:           "标注：选择/漫游",
	ScAnnArrow:            "标注：箭头",
	ScAnnLine:             "标注：直线",
	ScAnnRect:             "标注：矩形",
	ScAnnEllipse:          "标注：椭圆",
	ScAnnPen:              "标注：画笔",
	ScAnnMarker:           "标注：荧光笔",
	ScAnnStep:             "标注：序号",
	ScAnnText:             "标注：文字",
	ScAnnMosaic:           "标注：马赛克",
	ScAnnEraser:           "标注：橡皮擦",
	ScAnnSpotlight:        "标注：聚光灯",

	// Wave 2: Compare Top-Bottom & Diff Heatmap
	CompareTopBottomTip:      "上下并排对比",
	CompareDiffHeatmapTip:    "像素差异热力图 (Shift+D)",
	CompareSwitchToTopBottom: "切换为上下并排",
	CompareSwitchToDiff:      "切换为差异热力图",
	CmdCompareDiff:           "双图对比：切换差异热力图",
	ScCompareDiff:            "双图对比：差异热力图",
	ToastCompareDiffOn:       "已开启像素差异热力图 (|A - B| × 4)",
	ToastCompareDiffOff:      "已退出像素差异热力图",

	// Wave 2: Recent Files, OCR & QR Code Recognition
	RecentHeading:      "最近打开",
	RecentEmpty:        "暂无最近打开记录",
	RecentClearBtn:     "清空记录",
	MenuOpenRecent:     "最近打开",
	ToastRecentCleared: "已清空最近打开记录",
	MenuOCR:            "识别图中文字 (OCR)",
	CmdOCR:             "识别当前图片文字 (Windows 原生 OCR)",
	OCRRunning:         "正在识别文字…",
	OCRResultTitle:     "文字识别结果 (OCR)",
	OCRCopyAllBtn:      "复制全部文本",
	OCRNoText:          "未在当前图片中识别到可读文字",
	OCRUnsupported:     "当前系统不支持原生 OCR 识别",
	OCRFailedFmt:       "文字识别失败：%s",
	ToastOCRCopied:     "已复制识别出的文字",
	MenuScanQR:         "识别二维码",
	CmdScanQR:          "扫描识别当前图片中的二维码",
	QRResultTitle:      "二维码识别结果",
	QRCopyBtn:          "复制内容",
	QROpenURLBtn:       "打开链接",
	QRNotFound:         "未在当前图片中检测到标准二维码",
	QRFailedFmt:        "二维码识别失败：%s",
	ToastQRCopied:      "已复制二维码内容",

	// Wave 2: Slideshow Extras & Archive Encoding Override
	SetSlideshowShuffleTitle:    "幻灯片随机播放",
	SetSlideshowPureCanvasTitle: "放映时自动进入纯画布",
	SetArchiveEncodingTitle:     "压缩包文件名编码",
	SetArchiveEncodingSub:       "自动检测适用于绝大多数 CJK 压缩包；遇乱码可手动指定编码",
	ArchiveEncAuto:              "自动检测",
	ArchiveEncUTF8:              "UTF-8",
	ArchiveEncGB18030:           "简体中文 (GB18030)",
	ArchiveEncShiftJIS:          "日文 (Shift-JIS)",
	ArchiveEncBig5:              "繁体中文 (Big5)",
	ArchiveEncEUCKR:             "韩文 (EUC-KR)",
	ArchiveEncCP437:             "西文 DOS (CP437)",

	// Wave 3A: Session Culling (Pick/Reject/Stars), Filter Capsules & Syntax
	FilterPicked:           "已选精选",
	FilterRated:            "已打星",
	CullingSubmenu:         "挑片标记",
	CullPick:               "标为精选 (Pick)",
	CullReject:             "标为淘汰 (Reject)",
	CullClear:              "清除标记",
	CullRateClear:          "清除星级 (0)",
	CullRateStarsFmt:       "%d 星",
	GalleryTriagePicksBtn:  "精选归档",
	GallerySelectPicksBtn:  "选中精选",
	ToastCullPicked:        "已标为精选 (Pick)",
	ToastCullRejected:      "已标为淘汰 (Reject)",
	ToastCullCleared:       "已清除挑片标记",
	ToastCullRatedFmt:      "已评为 %d 星",
	ToastCullRatingCleared: "已清除星级评分",
	ScCullPick:             "挑片：标为精选",
	ScCullReject:           "挑片：标为淘汰",
	ScCullClear:            "挑片：清除标记",
	ScCullRateFmt:          "挑片：评为 %d 星",
	CmdCullPick:            "挑片：标为精选 (Pick)",
	CmdCullReject:          "挑片：标为淘汰 (Reject)",
	CmdCullClear:           "挑片：清除当前标记",

	// Wave 3A: Quad 2x2 Compare Mode
	CompareQuadTip:          "四图 2×2 网格对比",
	CompareSwitchToQuad:     "切换为四图 2×2 对比",
	GalleryBatchCompareQuad: "四图对比",
	CompareReplaceSlotFmt:   "替换 %s 图...",
	CompareRemoveSlotFmt:    "移除 %s 图",
	CompareInspectSlot:      "在检查器中查看",
	ToastCompareQuadEntered: "已进入四图 2×2 选片对比（Q 切焦点，Esc 退出）",
	ToastCompareSlotRemoved: "已移除槽位 %s",

	// Wave 3A: Basic EXIF Editor Modal
	ExifEditBtn:            "编辑",
	ExifEditTip:            "编辑基础 EXIF 信息（拍摄时间、描述、作者、版权）",
	ExifEditTitle:          "编辑 EXIF 元数据",
	ExifEditDateTimeLabel:  "拍摄时间",
	ExifEditDateTimeHint:   "YYYY-MM-DD HH:MM:SS（留空保持或清空）",
	ExifEditDescLabel:      "描述 / 备注",
	ExifEditDescHint:       "输入图像说明或拍摄备注...",
	ExifEditArtistLabel:    "作者",
	ExifEditArtistHint:     "输入摄影师或创作者名称...",
	ExifEditCopyrightLabel: "版权",
	ExifEditCopyrightHint:  "例如 © 2026 Author Name",
	ExifEditSaveBtn:        "保存修改",
	ExifEditUnavailable:    "当前构建尚未接入 EXIF 无损写回模块",
	ToastExifSavedFmt:      "已更新 EXIF 信息：%s",
	ToastExifSaveFailed:    "更新 EXIF 失败：",
	CmdEditExif:            "编辑当前图片基础 EXIF 信息...",
	SpecDescription:        "图像描述",
	SpecCopyright:          "版权声明",
}

var enStrings = Strings{
	NewWindowTip:          "New Window (Ctrl+N)",
	OpenImageAction:       "Open Image",
	PasteBtn:              "Paste",
	HintPureCanvas:        "Pure Canvas",
	HintQuickEdit:         "Quick Edit",
	HintCommands:          "Commands",
	DecodingImage:         "Decoding image...",
	DownloadingCloudImage: "Loading from cloud...",
	DecodeFailed:          "Unable to decode image",
	ChooseAnother:         "Choose Another File",

	WinMinimize: "Minimize",
	WinMaximize: "Maximize",
	WinRestore:  "Restore Down",
	WinClose:    "Close",

	InspectorTitle:  "Inspector",
	BackToInspect:   "Done",
	BackToHome:      "Close image & return home",
	Fit:             "Fit",
	ActualSize:      "1:1",
	RotateCW:        "Rotate CW",
	RotateCWTip:     "Rotate Right (R)",
	RotateCCW:       "Rotate CCW",
	RotateCCWTip:    "Rotate Left (Shift+R)",
	Pin:             "Pin",
	Edit:            "Edit",
	ModeGallery:     "Gallery",
	ModeInspect:     "View",
	EditTip:         "Edit (E)",
	HoldOriginal:    "Original",
	HoldOriginalTip: "Original (\\)",
	TitleClickTip:   "Switch Image (Ctrl+K)",
	ExitPureCanvas:  "Exit Pure Canvas (Tab)",

	PrevImageTip: "Previous (←)",
	NextImageTip: "Next (→)",
	InspectorTip: "Inspector (I)",
	FilmstripTip: "Filmstrip (T)",

	EmptyInspector:    "Open an image to inspect its histogram, Oklab palette & EXIF.",
	HistogramHeading:  "Histogram",
	PaletteHeading:    "Oklab Palette",
	MetadataHeading:   "Image Specs",
	SpecResolution:    "Dimensions",
	SpecFormat:        "Format",
	SpecSize:          "File Size",
	SpecColor:         "Color Space",
	ExifHeading:       "Camera EXIF",
	SpecAperture:      "Aperture",
	SpecShutter:       "Shutter",
	SpecISO:           "ISO",
	SpecFocal:         "Focal",
	FileHeading:       "Location",
	CopyResTip:        "Click to copy resolution",
	CopyFilenameTip:   "Click to copy file name",
	CopyPathTip:       "Click to copy full path: ",
	ExposureParamsTip: "Click to copy exposure settings",
	CameraLabel:       "Camera",
	LensLabel:         "Lens",
	CapturedLabel:     "Captured",
	SVGNoteFmt:        "SVG note: %d unsupported feature(s)",
	CopySwatchTip:     "Click to copy ",
	HistMeanLuma:      "Avg Luma",
	HistShadows:       "Shadows",
	HistHighlights:    "Highlights",
	SpecMegapixels:    "Megapixels",
	OrientLandscape:   "Landscape",
	OrientPortrait:    "Portrait",
	OrientSquare:      "Square",
	SpecMemory:        "VRAM / RAM",
	SpecAspectExact:   "Aspect Ratio",
	SpecAlpha:         "Alpha Channel",
	AlphaYes:          "Present",
	AlphaNo:           "Opaque",
	SpecDPI:           "Density",
	SpecModified:      "Modified",
	SpecSoftware:      "Software",
	SpecArtist:        "Artist",
	SpecExpBias:       "Exposure Bias",
	SpecWB:            "White Balance",
	WBAuto:            "Auto",
	WBManual:          "Manual",
	SpecMetering:      "Metering",
	SpecFocal35:       "35mm Equiv",
	SpecGPS:           "GPS Coords",
	CopyPixelsTip:     "Click to copy total pixel count",
	ClickCopyValueTip: "Click to copy value",

	AspectHeading:          "Aspect",
	AspectFree:             "Free",
	AspectOrig:             "Orig",
	AspectCustomLbl:        "Custom",
	CustomRatioApply:       "Apply Ratio",
	LockAspectTip:          "Lock / unlock pixel aspect ratio",
	FlipH:                  "Flip Horizontal",
	FlipV:                  "Flip Vertical",
	PresetsHeading:         "Presets",
	PresetOrig:             "Original",
	PresetVivid:            "Vivid",
	PresetWarm:             "Golden",
	PresetCool:             "Nordic",
	PresetMono:             "Mono",
	PresetPunch:            "Punchy",
	PresetFuji:             "Fuji",
	PresetCinema:           "Cinema",
	PresetStrength:         "Intensity",
	AdjustHeading:          "Adjustments",
	AutoEnhanceBtn:         "Auto",
	AutoEnhanceTip:         "Auto-balance exposure, dynamic range & color cast (click again to restore)",
	ToastAutoEnhanced:      "Applied Auto Enhance",
	ToastAutoRestored:      "Restored pre-Auto adjustments",
	WBEyedropperBtn:        "Picker",
	WBEyedropperTip:        "White Balance Picker",
	WBEyedropperHint:       "Click a neutral white or gray spot to balance",
	ToastWBPicked:          "White balance calibrated (Warmth %+d · Tint %+d)",
	ClipWarnBtn:            "Clip",
	ClipWarnTip:            "Clipping Warning (J)",
	BlackClipTip:           "Shadow clipping: %.1f%% (click or press J to toggle overlay)",
	WhiteClipTip:           "Highlight clipping: %.1f%% (click or press J to toggle overlay)",
	CopyRecipeBtn:          "Copy Grading Recipe",
	CopyRecipeTip:          "Copy Recipe (Ctrl+Shift+C)",
	PasteRecipeBtn:         "Paste Grading Recipe",
	PasteRecipeTip:         "Paste Recipe (Ctrl+Shift+V)",
	ToastCopiedRecipe:      "Copied color grading recipe",
	ToastPastedRecipe:      "Pasted color grading recipe",
	Exposure:               "Exposure",
	Contrast:               "Contrast",
	Highlights:             "Highlights",
	Shadows:                "Shadows",
	Whites:                 "Whites",
	Blacks:                 "Blacks",
	Warmth:                 "Warmth",
	Tint:                   "Tint",
	Vibrance:               "Vibrance",
	Saturation:             "Saturation",
	Clarity:                "Clarity",
	Dehaze:                 "Dehaze",
	Sharpness:              "Sharpness",
	Vignette:               "Vignette",
	SwapAspectTip:          "Swap landscape / portrait aspect (X)",
	LightGroupHeading:      "Light",
	ColorGroupHeading:      "Color",
	OpticsGroupHeading:     "Detail",
	ResetGroupTip:          "Reset this group",
	ToneCurveTab:           "Curve",
	HSLMixerTab:            "HSL",
	LightSlidersTab:        "Sliders",
	ColorGlobalTab:         "Global",
	CurveResetTip:          "Reset active curve channel",
	CurveHint:              "Click to add point, drag to shape, double-click point to remove",
	HSLHue:                 "Hue",
	HSLSat:                 "Saturation",
	HSLLum:                 "Luminance",
	ColorRed:               "Red",
	ColorOrange:            "Orange",
	ColorYellow:            "Yellow",
	ColorGreen:             "Green",
	ColorAqua:              "Aqua",
	ColorBlue:              "Blue",
	SliderResetTip:         "Double-click to reset to 0",
	Reset:                  "Reset",
	SaveOverwrite:          "Overwrite",
	SaveActionBtn:          "Save",
	SaveActionTip:          "Save (Ctrl+S)",
	SavePromptExitTitle:    "Save changes to this image?",
	SavePromptSidebarTitle: "Save Image",
	SavePromptDirtyDescFmt: "Choose how to finish your edits to \"%s\":",
	SavePromptCleanDescFmt: "Overwrite \"%s\" or export as a new file:",
	SaveToCurrentBtn:       "Save to This Image",
	SaveAsNewBtn:           "Save As...",
	DontSaveBtn:            "Don't Save",
	CancelBtn:              "Cancel",
	ToastDiscardedEdits:    "Discarded unsaved edits",
	CropTool:               "Crop",
	EditTabAdjust:          "Adjust",
	AdjustTabTip:           "Light, color & film presets",
	CropTabTip:             "Crop, rotate, flip, perspective & straighten (C)",
	AnnotateTabTip:         "Shapes, steps, text & mosaic markup (A)",
	TransformHeading:       "Rotate & Flip",
	StraightenHeading:      "Straighten",
	PerspectiveVTitle:      "Vertical Perspective",
	PerspectiveHTitle:      "Horizontal Perspective",
	DialModeLevelTip:       "Straighten horizon (-45° to +45°)",
	DialModePerspVTip:      "Vertical perspective (fix converging verticals)",
	DialModePerspHTip:      "Horizontal perspective (fix angled horizontal skew)",
	RulerToolBtn:           "Level",
	RulerToolTip:           "Straighten Ruler: drag along a horizon or vertical edge to auto-level",
	RulerStageHint:         "Drag along a horizon or vertical edge to level",
	ToastRulerLeveled:      "Auto-leveled along reference line (%+.1f°)",
	ApplyCropBtn:           "Apply Crop",
	ApplyCropTip:           "Apply current crop frame (Enter)",
	ResetCropBtn:           "Reset Crop",
	Rotate90Tool:           "Rotate 90°",
	AnnotateTool:           "Annotate",
	CompareTool:            "Compare",
	CompareToolTip:         "Toggle before/after split curtain",
	StraightenDialTip:      "Drag to adjust (-45° to +45° / Perspective ±30), snaps at 0, double-click to reset",
	OriginalBadge:          "Original",
	EditedBadgeShort:       "Edited",
	CroppedSizeFmt:         "%d × %d",
	ExpandFullCropBtn:      "Full Image",
	ExpandFullCropTip:      "Non-destructively reveal full original image bounds",

	HistoryHeading:     "Edit History",
	HistoryOriginal:    "Initial",
	HistoryPresetFmt:   "Preset · %s",
	HistoryAutoEnhance: "Auto Enhance",
	HistoryWBPick:      "WB Picker",
	HistoryCurveEdit:   "Tone Curve",
	HistoryHSLEdit:     "HSL Mixer",
	HistoryCropFmt:     "Crop Frame",
	HistoryExpandCrop:  "Expand Crop Canvas",
	HistoryAddAnnFmt:   "Add %s",
	HistoryModifyAnn:   "Modify Markup",
	HistoryDeleteAnn:   "Delete Markup",
	HistoryClearAnn:    "Clear Markup",
	HistoryResetEdits:  "Reset All",
	HistoryTip:         "View edit history and jump to any step",

	ExactCropHeading:  "Dimensions",
	ExactApplyBtn:     "Set Size",
	ExactApplyTip:     "Set crop box to exact pixel width and height (Enter)",
	CropAlignHeading:  "Framing",
	CropCenterBtn:     "Center",
	CropFillCanvasBtn: "Fill Canvas",
	CropGridLabel:     "Grid",
	GridThirds:        "Thirds",
	GridGolden:        "Golden",
	GridSpiral:        "Spiral",
	GridDiag:          "Diag",
	GridCenter:        "Cross",
	GridNone:          "Off",

	AnnotateHeading:       "Annotate",
	AnnColorHeading:       "Ink Color",
	CustomColorBtn:        "Custom",
	CustomSwatchDotLabel:  "Custom Color Picker",
	CustomSwatchesLabel:   "Custom",
	SaveCustomColorTip:    "Save to custom swatches",
	RemoveCustomColorTip:  "Remove custom swatch",
	HexColorLabel:         "Hex",
	AnnSizeHeading:        "Stroke Size",
	MosaicGrainHeading:    "Mosaic Grain",
	MosaicBrushHeading:    "Mosaic Brush & Grain",
	AnnLayersHeading:      "Annotations",
	AnnLayersEmpty:        "No annotations",
	AnnInkStrokes:         "%d strokes",
	AnnNewInkLayer:        "New Layer",
	AnnNewInkLayerTip:     "Start the next stroke on a fresh ink layer",
	ToolSelect:            "Select / Pan",
	ToolArrow:             "Arrow",
	ToolLine:              "Line",
	ToolBox:               "Rectangle",
	ToolEllipse:           "Ellipse",
	ToolPen:               "Freehand Pen",
	ToolMarker:            "Highlighter",
	ToolStep:              "Step Counter",
	ToolText:              "Text",
	ToolMosaic:            "Mosaic",
	ToolEraser:            "Eraser",
	EraserModeHeading:     "Eraser Mode",
	EraserModePartial:     "Partial",
	EraserModeObject:      "Object",
	EraserSizeHeading:     "Eraser Size",
	TextPlaceholder:       "Type label...",
	TextStyleHeading:      "Text Style & Font",
	StylePlain:            "Plain",
	StyleBadge:            "Card",
	StyleSolid:            "Solid",
	StyleOutline:          "Outline",
	StyleHighlight:        "Ribbon",
	FontMono:              "Mono",
	FontLabel:             "Font",
	FontDefault:           "System Default",
	FontSearchPlaceholder: "Search fonts...",
	FontNoMatch:           "No matching fonts",
	TextSizeLabel:         "Size",
	FillHeading:           "Shape Fill",
	FillOutline:           "Stroke",
	FillSoft:              "Soft Fill",
	FillSolid:             "Solid",
	OpacityLabel:          "Opacity",
	LayerFront:            "Front",
	LayerBack:             "Back",
	LayerDuplicate:        "Clone",
	LayerMoveUp:           "Move Up",
	LayerMoveDown:         "Move Down",
	LayerEditText:         "Edit Text",
	LayerMenuDelete:       "Delete Layer",
	MosaicShapeHeading:    "Mosaic Shape",
	MosaicShapeRect:       "Rect",
	MosaicShapeEllipse:    "Ellipse",
	MosaicShapeBrush:      "Brush",
	MosaicModeHeading:     "Mosaic Style",
	MosaicModePixel:       "Pixelate",
	MosaicModeBlur:        "Blur",
	MosaicModeCrystal:     "Crystal",
	Undo:                  "Undo",
	Redo:                  "Redo",
	Clear:                 "Clear",

	CmdSearchPlaceholder: "Jump to image or run command...",
	CmdNoResults:         "No matching commands or images",
	CmdOpenImage:         "Open Image...",
	CmdOpenFolder:        "Open Folder...",
	CmdNewWindow:         "New Viewer Window",
	CmdPasteImage:        "Paste Image or File from Clipboard",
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
	CmdCycleBg:           "Cycle Theme (Follow System / Dark / Light)",
	CmdCopyImage:         "Copy Edited Image to Clipboard",
	CmdSaveCopy:          "Save Edited Copy...",
	CmdCopyPath:          "Copy Current File Path",
	CmdShowInFolder:      "Reveal in File Explorer",
	CmdTrashFile:         "Move to Trash",
	CmdSwitchLang:        "Switch Language (简体中文 / English)",

	MenuOpenImage:      "Open Image...",
	MenuOpenInNewWin:   "Open Image in New Window...",
	MenuOpenFolder:     "Open Folder...",
	MenuNewWindow:      "New Window",
	MenuPasteImage:     "Paste Image",
	MenuShowInFolder:   "Reveal in Explorer",
	MenuCopyImage:      "Copy Image",
	MenuCopyPath:       "Copy File Path",
	MenuFit:            "Fit to Window",
	MenuActual:         "Actual Size 1:1",
	MenuRotateCW:       "Rotate 90° CW",
	MenuRotateCCW:      "Rotate 90° CCW",
	MenuPixelZoom:      "Pixelated Crisp Zoom",
	MenuQuickEdit:      "Quick Edit",
	MenuExitQuickEdit:  "Return to Inspect",
	MenuInspector:      "Toggle Inspector",
	MenuPureCanvas:     "Pure Canvas Mode",
	MenuExitPureCanvas: "Exit Pure Canvas",
	MenuPin:            "Pin Always On Top",
	MenuBackdrop:       "Appearance Theme",
	MenuViewDarkroom:   "View & Theme",
	MenuSwitchLang:     "切换语言：简体中文",
	MenuCommandPalette: "Command Palette",
	MenuSettings:       "Settings...",
	MenuFullscreen:     "Fullscreen",
	MenuFilmstrip:      "Bottom Filmstrip",
	MenuCloseImage:     "Close Image",
	MenuMoveToTrash:    "Move to Trash",

	ThemeSystem: "Follow System",
	ThemeDark:   "Dark",
	ThemeLight:  "Light",

	ToastPinned:             "Pinned always on top",
	ToastUnpinned:           "Unpinned",
	ToastPixelOn:            "Pixelated crisp zoom ON",
	ToastPixelOff:           "Smooth zoom ON",
	ToastCopiedFmt:          "Copied %s",
	ToastCopiedPath:         "Copied file path",
	ToastCopyingImg:         "Copying image...",
	ToastCopiedImg:          "Copied image to clipboard",
	ToastPastedImg:          "Opened image from clipboard",
	ToastClipboardEmpty:     "No image or image file found on clipboard",
	ArchiveOpening:          "Reading archive. Press Esc to cancel.",
	ToastSavedCopyFmt:       "Saved copy: %s",
	ToastSavedOrigFmt:       "Saved in place: %s",
	ToastResetEdits:         "Reset all edits",
	ToastUndoAnn:            "Undo annotation",
	ToastRedoAnn:            "Redo annotation",
	ToastDeletedAnn:         "Deleted selected annotation",
	ToastTrashedFmt:         "Moved to trash: %s",
	ToastBackdropFmt:        "Theme: %s",
	ToastLangSwitched:       "Language: English",
	ToastCopyFailed:         "Copy failed: ",
	ToastSaveFailed:         "Save failed: ",
	ToastTrashFailed:        "Trash failed: ",
	ToastAssocDone:          "Registered aicsiy in Windows 'Open With' menu",
	ToastAssocRemoved:       "Removed Windows 'Open With' registration",
	ToastAssocFailed:        "Association update failed: ",
	ToastShellThumbEnabled:  "Enabled Explorer thumbnail extension",
	ToastShellThumbDisabled: "Disabled Explorer thumbnail extension",
	ToastShellThumbFailed:   "Thumbnail extension update failed: ",
	ToastNewWinFailed:       "Unable to launch new window: ",
	ToastClickCopyTip:       "Click to copy message",
	ToastCopiedBadge:        "Copied",
	ToastDismissTip:         "Dismiss toast",

	SettingsTip:               "Settings (Ctrl+,)",
	SettingsTitle:             "Settings",
	CatGeneral:                "General",
	CatAppearance:             "Appearance",
	CatViewing:                "Viewing",
	CatExport:                 "Export",
	CatShortcuts:              "Shortcuts",
	CatAbout:                  "About",
	SetSecBackdrop:            "Theme",
	SetSecSystem:              "System",
	SetSecAppWindow:           "App & Window",
	SetSecFileSafety:          "File Safety",
	SetSecAlphaBg:             "Transparency",
	SetSecAccessibility:       "Accessibility",
	SetSecUiChrome:            "Interface & Chrome",
	SetSecZoomRender:          "Zoom & Rendering",
	SetSecBrowseSlide:         "Browsing & Slideshow",
	SetSecMetadata:            "Metadata",
	SetAutoHideChromeTitle:    "Auto-Hide Toolbar When Idle",
	SetAutoHideChromeSub:      "Fade floating controls while pointer is idle; moves bring them back",
	SetAlphaGridToneTitle:     "Checkerboard Tone",
	AlphaToneDark:             "Dark",
	AlphaToneLight:            "Light",
	SetConfirmDelSub:          "Ask before moving images to the Recycle Bin",
	SetFitNoUpscaleSub:        "Cap Fit zoom at 100% actual pixels",
	SetLockZoomSub:            "Preserve zoom scale and pan position across switches",
	AboutDesc:                 "Native GPU image viewer and quick editor",
	AboutEngineLabel:          "Engine",
	AboutEngineVal:            "MyGo Native GPU · Pure Go",
	AboutArchLabel:            "Runtime",
	AboutCodecsVal:            "PNG, APNG, JPG, JPEG, JPE, JFIF, WebP, GIF, BMP, DIB, TIF, TIFF, SVG, AVIF, HEIC, HEIF, JXL, EXR, PSD, DDS, TGA, ICO, CUR, QOI, KRA, JXR, WDP, HDP, CR2, CR3, NEF, ARW, DNG, RAF, ORF, RW2, PEF",
	AboutConfigLabel:          "Config Path",
	AboutUpdateIdle:           "Check manually for a newer GitHub release",
	AboutFormatsTitleFmt:      "Supported File Formats (%d)",
	AboutFmtCommon:            "Standard, Animated & Vector",
	AboutFmtNextGen:           "Next-Gen & HDR",
	AboutFmtPro:               "Professional & Assets",
	AboutFmtRAW:               "Camera RAW Previews",
	AboutFmtExportFmt:         "Export Formats (%d)",
	AboutSecRuntime:           "Runtime & Diagnostics",
	AboutLogsLabel:            "Crash Logs",
	AboutCopyInfoShort:        "Copy Info",
	AboutRevealShort:          "Reveal",
	AboutOpenDirShort:         "Open Folder",
	SetLangTitle:              "Interface Language",
	SetLangAuto:               "System Auto",
	SetAlphaGridTitle:         "Transparency Grid",
	ZoomFineHeading:           "Zoom",
	SetSecAccent:              "Accent Color",
	SetAccentModeTitle:        "Color Source",
	AccentOptSystem:           "Follow System",
	AccentOptCustom:           "Custom",
	SetAccentColorTitle:       "Custom Color",
	SetReduceTransTitle:       "Reduce Transparency",
	SetIncContrastTitle:       "Increase Contrast",
	SetSecUIScale:             "Interface Scale",
	SetUIScaleTitle:           "UI Scale",
	SetUIScaleSub:             "Scale toolbars, panels, and text independently of canvas pixels",
	SetUIScaleCustomTitle:     "Custom Scale",
	SetUIScaleCustomSub:       "75%–200% fine-tune; Enter or blur to apply",
	UIScaleDecreaseTip:        "Decrease UI scale (-5%)",
	UIScaleIncreaseTip:        "Increase UI scale (+5%)",
	UIScaleResetBtn:           "Reset",
	CmdUIScaleUp:              "UI Scale: Increase",
	CmdUIScaleDown:            "UI Scale: Decrease",
	CmdUIScaleReset:           "UI Scale: Reset to 100%",
	ToastUIScaleFmt:           "UI Scale: %d%%",
	DualCompareTip:            "Dual-Image Compare (C)",
	MenuDualCompare:           "Dual-Image Compare",
	MenuCompareWithCur:        "Compare with Current",
	CompareSideBySideTip:      "Side-by-Side Compare",
	CompareSplitTip:           "Split Curtain Compare",
	CompareSyncLockTip:        "Sync Zoom & Pan (click to unlock)",
	CompareSyncUnlockTip:      "Independent Zoom & Pan (click to sync)",
	CompareSwapTip:            "Swap Images (A ⇄ B)",
	CompareExitTip:            "Exit Compare (Esc)",
	CompareEmptyTitle:         "Drop or Choose a Second Image",
	CompareEmptyHint:          "Drop an image here, browse files, or paste with Ctrl+V",
	ComparePickBtn:            "Choose Image",
	ComparePasteBtn:           "Paste Image",
	CompareReplaceA:           "Replace Image A...",
	CompareReplaceB:           "Replace Image B...",
	CompareExitKeep:           "Exit & Keep Focused Image",
	CompareCopySlotFmt:        "Copy Image %s",
	CompareShowInFolderFmt:    "Show Image %s in Folder",
	CompareSwitchToSplit:      "Switch to Split Curtain",
	CompareSwitchToSideBySide: "Switch to Side-by-Side",
	CompareViewSub:            "View",
	CompareSyncShort:          "Sync Zoom & Pan",
	CompareSwapShort:          "Swap A / B",
	CompareExitShort:          "Exit Compare",
	CompareFlickerBadge:       "Peek",
	CompareFlickerHint:        "Hold \\ to peek",
	CompareDiffHeading:        "A vs B Comparison",
	CompareDiffSame:           "Same",
	CmdDualCompare:            "Toggle Dual-Image Compare",
	CmdCompareToggleLayout:    "Compare: Toggle Side-by-Side / Split",
	CmdCompareToggleSync:      "Compare: Toggle Sync Zoom & Pan",
	CmdCompareSwap:            "Compare: Swap A ⇄ B",
	CmdComparePickB:           "Compare: Choose Image B...",
	ScDualCompare:             "Dual-Image Compare",
	ToastCompareEntered:       "Dual-Image Compare (hold \\ to peek, Esc to exit)",
	ToastCompareSyncOn:        "Sync zoom & pan enabled",
	ToastCompareSyncOff:       "Independent zoom & pan enabled",
	ToastCompareSwapped:       "Swapped images A and B",
	SetPinTitle:               "Always On Top",
	SetWinAssocTitle:          "Windows Open With",
	BtnRegisterAssoc:          "Register",
	BtnUnregisterAssoc:        "Unregister",
	SetShellThumbTitle:        "Explorer Thumbnail Extension",
	SetShellThumbSub:          "Thumbnails for PSD, EXR, DDS, TGA, QOI, KRA, SVG (and JXL when system codec is absent)",
	BtnEnableShellThumb:       "Enable",
	BtnDisableShellThumb:      "Disable",
	SetRAWEngineTitle:         "RAW Engine",
	SetWheelTitle:             "Scroll Wheel",
	WheelOptZoom:              "Zoom",
	WheelOptNav:               "Switch Image",
	SetOpenTargetTitle:        "Opening Images",
	OpenOptAsk:                "Ask",
	OpenOptReplace:            "Replace",
	OpenOptNewWin:             "New Window",
	SetOpenViewTitle:          "Open Mode",
	OpenViewStandard:          "Standard",
	OpenViewPureCanvas:        "Pure Canvas",
	OpenChoiceTitle:           "Open Image",
	OpenChoiceDescFmt:         "An image is already open. How would you like to open \"%s\"?",
	OpenChoiceMultiFmt:        "An image is already open. How would you like to open %d items?",
	OpenChoiceNewWinBtn:       "Open in New Window",
	OpenChoiceReplaceBtn:      "Replace Current Image",
	OpenChoiceRemember:        "Remember my choice (changeable in Settings → General)",
	SetDefZoomTitle:           "Initial Zoom",
	DefZoomFit:                "Fit Stage",
	DefZoomActual:             "Actual 1:1",
	SetPixelTitle:             "Pixelated Crisp Zoom",
	SetFilmstripTitle:         "Bottom Filmstrip",
	SetMinimapTitle:           "Zoom Minimap",
	SetExportFmtTitle:         "Default Format",
	ExportFmtAuto:             "Auto",
	SetWebPLosslessNote:       "WebP exports use pure-Go lossless VP8L (unaffected by lossy quality)",
	SetJpegQualTitle:          "Lossy Quality",
	SetResetDefaults:          "Restore Defaults",
	ToastSettingsReset:        "Restored factory default settings",
	SetSecExportPref:          "Export Preferences",
	SetSecFileSystem:          "File & System",
	ScSearchHint:              "Filter actions or keys...",
	ScPressNewKey:             "Press keys...",
	ScUnbound:                 "Unbound",
	ScClickToBind:             "Click to record shortcut (Esc to cancel)",
	ScResetItemTip:            "Reset to default shortcut",
	ScDeleteItemTip:           "Delete / unbind shortcut",
	ScResetAllBtn:             "Reset All",
	ToastScResetAll:           "Restored all default shortcuts",
	ToastScReboundFmt:         "Bound \"%s\" to %s",
	ToastScConflictFmt:        "Bound \"%s\" to %s (unbound \"%s\")",
	ToastScDeletedFmt:         "Unbound shortcut for \"%s\"",
	ScPrevImage:               "Previous Image",
	ScNextImage:               "Next Image",
	ScZoomIn:                  "Zoom In",
	ScZoomOut:                 "Zoom Out",
	ScCloseWindow:             "Close Window",

	SortByName:               "Name",
	SortByModTime:            "Date Modified",
	SortBySize:               "File Size",
	SortByType:               "File Type",
	SortAsc:                  "Ascending",
	SortDesc:                 "Descending",
	MenuSortBy:               "Sort Folder",
	MenuTransformSub:         "Rotate & Flip",
	MenuCopySub:              "Copy",
	MenuSaveAs:               "Save As...",
	MenuMoreSub:              "More",
	MenuRenameFile:           "Rename...",
	MenuCopyFile:             "Copy File",
	MenuSetWallpaper:         "Set as Wallpaper",
	MenuPrintImage:           "Print Image...",
	MenuOpenWith:             "Open With...",
	MenuRefreshFolder:        "Refresh / Reload",
	MenuGallery:              "Thumbnail Grid",
	MenuSlideshow:            "Slideshow",
	RenameTitle:              "Rename Image",
	RenamePlaceholder:        "Enter new filename...",
	RenameConfirmBtn:         "Rename",
	ConfirmDeleteTitle:       "Move to Recycle Bin?",
	ConfirmDeleteDescFmt:     "Move \"%s\" to the Recycle Bin?",
	ConfirmDeleteBtn:         "Move to Trash",
	ToastRenamedFmt:          "Renamed to %s",
	ToastRenameFailed:        "Rename failed: ",
	ToastCopyFileClip:        "Copied file to clipboard",
	ToastWallpaperSet:        "Set as desktop wallpaper",
	ToastWallpaperFail:       "Wallpaper failed: ",
	ToastPrintStarted:        "Opened system print dialog",
	ToastPrintFailed:         "Print failed: ",
	ToastOpenWithFail:        "Open With failed: ",
	ToastRefreshed:           "Refreshed folder & image",
	ToastLosslessRotFmt:      "Losslessly rotated %s (EXIF preserved)",
	ToastAnimStaticNote:      "Editing an animated image exports the paused frame",
	ResizeHeading:            "Export Size",
	ResizeResetBtn:           "Original Size",
	ResizeApplyTip:           "Apply target export dimensions",
	SetColorMgmtTitle:        "ICC Color Management",
	SetPreserveMetaTitle:     "Keep EXIF Metadata",
	SetConfirmDelTitle:       "Confirm Before Delete",
	SetLoopNavTitle:          "Loop Folder Navigation",
	SetSlideshowSecTitle:     "Slideshow Interval",
	ToastWrapToFirst:         "Wrapped to first image",
	ToastWrapToLast:          "Wrapped to last image",
	ToastAtFirstImage:        "Already at first image",
	ToastAtLastImage:         "Already at last image",
	BtnOpenDefaultApps:       "Default Apps",
	GalleryTitle:             "Gallery Grid",
	GallerySearchHint:        "Filter images in folder...",
	GalleryCountFmt:          "%d images",
	GalleryPageFmt:           "Page %d/%d",
	SlideshowBadgeFmt:        "Slideshow · %ds",
	SlideshowPaused:          "Paused",
	AnimPlayTip:              "Play Animation (Space)",
	AnimPauseTip:             "Pause Animation (Space)",
	AnimPrevFrameTip:         "Previous Frame (,)",
	AnimNextFrameTip:         "Next Frame (.)",
	AnimFrameFmt:             "Frame %d/%d",
	PageLabelFmt:             "Page %d/%d",
	PagePrevTip:              "Previous Page (,)",
	PageNextTip:              "Next Page (.)",
	SaveStripEXIFLabel:       "Strip EXIF / GPS privacy metadata",
	SaveStripEXIFHint:        "Applies to this save only; original stays untouched (ICC kept)",
	SaveNotReady:             "Wait for the image to load before saving.",
	SaveSourceChanged:        "The source file changed on disk. Saving stopped. Reload the image before editing again.",
	SaveTimeout:              "Still saving. Please try quitting again in a moment.",
	SaveNoOverwriteTemp:      "Clipboard images have no source file — use Save As to export",
	SaveNoOverwriteAnim:      "Animated images cannot be overwritten in place — use Save As for this frame",
	SaveNoOverwriteMultiPage: "Multi-page images cannot be overwritten in place — use Save As for this page",
	SaveNoOverwriteHDR:       "Use Save As to export HDR images as 16-bit PQ PNG without losing dynamic range",
	SaveNoOverwriteFmt:       "%s cannot be overwritten in place — use Save As to export a copy",
	SaveInProgressToast:      "Saving image. Please wait…",
	ScGallery:                "Toggle Gallery Grid",
	ScSlideshow:              "Start / Stop Slideshow",
	ScRenameFile:             "Rename Current Image",
	ScRefresh:                "Refresh Folder & Image",
	ScCopyFile:               "Copy File Object",
	ScPrint:                  "Print Image",
	ScTogglePlay:             "Play / Pause Animation or Slideshow",
	ScPrevFrame:              "Previous Frame / Page",
	ScNextFrame:              "Next Frame / Page",
	MenuFitWidth:             "Fit Width (Long Image)",
	ZoomStopFitWidth:         "Width",
	MenuLockZoom:             "Lock Zoom & Pan on Switch",
	MenuAlphaGridLight:       "Light Transparency Grid",
	SetFitNoUpscaleTitle:     "Don't Upscale Small Images",
	SetLockZoomTitle:         "Lock Zoom Across Images",
	ToastFitWidthOn:          "Fit Width — scroll wheel moves down long images",
	ToastLockZoomOn:          "Zoom & pan locked across image switches",
	ToastLockZoomOff:         "Zoom lock disabled",
	ToastAlphaLightOn:        "Transparency grid: Light",
	ToastAlphaLightOff:       "Transparency grid: Dark",
	ScFitWidth:               "Fit Width (Long Image)",
	ScLockZoom:               "Lock Zoom & Pan on Switch",
	ScAlphaGridMode:          "Toggle Light / Dark Alpha Grid",
	ScPermDelete:             "Permanently Delete Image (Skip Trash)",
	PermDeleteTitle:          "Permanently Delete Image?",
	PermDeleteDescFmt:        "Permanently delete %s from disk? This cannot be undone.",
	PermDeleteConfirm:        "Delete Permanently",
	ToastPermDeletedFmt:      "Permanently deleted %s",
	ToastPermDelFail:         "Permanent delete failed: ",
	MenuPermDelete:           "Delete Permanently...",
	TextMultilineHint:        "Enter to commit · Shift+Enter for newline",
	AboutCheckUpdateBtn:      "Check for Updates",
	AboutCheckingUpdate:      "Checking GitHub Releases...",
	AboutUpToDateFmt:         "You're up to date (%s)",
	AboutUpdateAvailFmt:      "Update available: %s",
	AboutUpdateErrFmt:        "Update check failed: %s",
	AboutStarGitHubBtn:       "Star on GitHub",
	AboutStarGitHubTip:       "Open the aicsiy GitHub repository in your browser to give it a Star",
	AboutSecUpdate:           "Software Updates",
	AboutLastCheckedFmt:      "Last checked: %s",
	AboutSkippedVerFmt:       "Skipped version %s",
	AboutAutoUpdateTitle:     "Automatic Update Checks",
	AboutAutoUpdateDesc:      "Off by default. When enabled, checks quietly after launch (once every 24 hours) and shows a subtle dot when an update is found",
	AboutPrereleaseTitle:     "Include Pre-releases (Beta)",
	AboutPrereleaseDesc:      "Check GitHub pre-release builds in addition to stable releases",
	AboutDownloadUpdateBtn:   "Download Update",
	AboutDownloadingFmt:      "Downloading %s · %s",
	AboutSkipVersionBtn:      "Skip Version",
	AboutBrowserReleaseBtn:   "View on GitHub",
	AboutReplaceConsentTitle: "Download complete — replace and relaunch now?",
	AboutReplaceConsentDesc:  "Your confirmation is required before replacing the current portable executable (old binary is backed up automatically; declining changes nothing)",
	AboutReplaceConfirmBtn:   "Replace & Relaunch",
	AboutReplaceLaterBtn:     "Not Now",
	AboutDownloadedReady:     "Update package downloaded",
	AboutOpenFileBtn:         "Open File",
	AboutRetryDownloadBtn:    "Retry Download",
	AboutReplaceErrFmt:       "Replace failed: %s",
	AboutDownloadErrFmt:      "Download failed: %s",
	AboutPrereleaseBadge:     "Beta",
	AspectA4Portrait:         "A4 Port.",
	GalleryPrevPage:          "Previous Page",
	GalleryNextPage:          "Next Page",
	PaletteTitle:             "Command Palette",
	SlideshowStop:            "Stop Slideshow",
	ResizeWidthLabel:         "Resize Width",
	ResizeHeightLabel:        "Resize Height",
	AnnBold:                  "Bold",
	AnnItalic:                "Italic",
	AnnUnderline:             "Underline",
	AnnClear:                 "Clear",
	ArchivePwdTitle:          "Unlock Encrypted Archive",
	ArchivePwdDescFmt:        "\"%s\" is encrypted. Enter password to browse (stored in RAM only, wiped on close).",
	ArchivePwdPlaceholder:    "Enter password…",
	ArchivePwdUnlockBtn:      "Unlock",
	ArchivePwdWrongErr:       "Incorrect password. Please try again.",
	ArchivePwdShowTip:        "Show password",
	ArchivePwdHideTip:        "Hide password",
	ArchiveReadOnlyBadge:     "Archive",
	ArchiveEncryptedBadge:    "Locked",
	SaveNoOverwriteArchive:   "Archive images are read-only; saving as a separate copy instead",
	MenuShowArchiveInFolder:  "Show Archive in Folder",
	MenuExtractSaveAs:        "Extract Image As…",
	ToastArchiveBackendMiss:  "Install NanaZip or 7-Zip to open this archive format or encrypted archive",
	ToastArchiveEmpty:        "This archive contains no supported images",
	ToastArchiveOpenFailed:   "Could not open the archive. Check that the file is complete and readable.",
	ToastArchiveReadOnly:     "Archive is read-only; internal files cannot be modified or deleted",
	SetSecArchive:            "Archive Browsing",
	SetArchiveEngineTitle:    "External Engine (7z / RAR / Encrypted)",
	SetArchiveEngineDetected: "Detected: %s",
	SetArchiveEngineMissing:  "NanaZip or 7-Zip not found (unencrypted ZIP/CBZ only)",
	SetArchiveQuotaTitle:     "Solid Archive Cache Quota",
	SetArchiveQuotaSub:       "Quota-bounded temp cache for solid archives (AES-256-GCM encrypted when locked)",
	WallpaperModalTitle:      "Set as Desktop Wallpaper",
	WallpaperModeFill:        "Fill",
	WallpaperModeFit:         "Fit",
	WallpaperModeCenter:      "Center",
	WallpaperModeStretch:     "Stretch",
	WallpaperHint:            "Drag to frame · Scroll or +/- to zoom · Double-click to reset",
	WallpaperBgLabel:         "Backdrop",
	WallpaperBgAutoTip:       "Auto-sample image edge color",
	WallpaperTaskbarTip:      "Show / hide taskbar safe-area preview",
	WallpaperResetTip:        "Reset zoom & position (0)",
	WallpaperApplyBtn:        "Set Wallpaper",
	WallpaperApplyingBtn:     "Applying…",
	WallpaperMonitorAll:      "All Displays",
	WallpaperMonitorFmt:      "Display %d",
	WallpaperOutputFmt:       "Output %d × %d",
	WallpaperZoomTip:         "Wallpaper zoom scale",
	ZoomStopFitHeight:        "Fit Height",
	ZoomCustomPlaceholder:    "Custom %",
	DefZoomFitWidth:          "Fit Width",
	ToastSlideshowFinished:   "Slideshow reached the last image",
	ScCompareFocus:           "Switch Compare Focus (A / B)",
	ScCompareSwap:            "Swap Compare Images (A ↔ B)",
	ScCompareLayout:          "Toggle Compare Layout (Side / Split)",
	ScCompareSync:            "Toggle Compare Sync Zoom",
	ToastCompareFocusFmt:     "Compare focus switched to Slot %s",
	CmdCompareSwitchFocus:    "Dual Compare: Switch A / B Focus",
	ScAliasesHeading:         "Secondary Ergonomic Keys",
	ScAliasesSub:             "Enabled by default; automatically yields if a primary binding conflicts",
	ScAliasShadowed:          "Overridden",
	ToastScAliasShadowFmt:    "Bound \"%s\" to %s (disabled \"%s\" alias)",
	SetArchiveCLITitle:       "Custom Extractor Path",
	SetArchiveCLISub:         "Leave blank to auto-detect NanaZip / 7-Zip, or specify path to 7z.exe / NanaZipC.exe",
	SetArchiveCLIPlaceholder: "e.g. C:\\Program Files\\7-Zip\\7z.exe",
	SetArchiveCLIBrowse:      "Browse",
	SetArchiveCLIClear:       "Clear",
	SetArchiveCLIInvalidErr:  "Path does not exist or is not a valid file",

	// Wave 2: Sorting, Filtering, Gallery Multi-Select & Batch Ops
	SortByDateTaken:          "Date Taken",
	SortByShuffle:            "Shuffle",
	ReshuffleBtn:             "Reshuffle",
	ToastReshuffled:          "Reshuffled folder order",
	FilterAll:                "All",
	FilterRAW:                "RAW",
	FilterAnimated:           "Animated",
	FilterStatic:             "Static",
	GalleryFilterHint:        "Filter name or ext:cr3 / type:raw…",
	GallerySelectMode:        "Select",
	GallerySelectAll:         "Select All",
	GalleryClearSelection:    "Clear",
	GallerySelectedFmt:       "%d selected",
	GalleryBatchMove:         "Move To…",
	GalleryBatchCopy:         "Copy To…",
	GalleryBatchRename:       "Batch Rename",
	GalleryBatchConvert:      "Batch Convert",
	GalleryBatchTrash:        "Move to Trash",
	GalleryBatchCompare:      "Compare 2 Selected",
	BatchRenameTitle:         "Batch Rename",
	BatchRenamePatternLbl:    "Naming Pattern",
	BatchRenamePatternHint:   "Tokens: {name} stem, {n} / {n:03} index, {date} date",
	BatchRenameStartLbl:      "Start Number",
	BatchRenamePreviewHdr:    "Preview",
	BatchRenameApplyBtn:      "Rename Files",
	ToastBatchRenamedFmt:     "Renamed %d files",
	ToastBatchRenameFailFmt:  "Batch rename finished with errors: %s",
	BatchConvertTitle:        "Batch Convert & Export",
	BatchConvertFormatLbl:    "Output Format",
	BatchConvertQualityLbl:   "Lossy Quality",
	BatchConvertOutputLbl:    "Output Folder",
	BatchConvertPickDir:      "Choose Folder…",
	BatchConvertStripMeta:    "Strip EXIF / GPS privacy metadata",
	BatchConvertStartBtn:     "Start Export",
	BatchConvertProgressFmt:  "Converting %d / %d…",
	ToastBatchConvertedFmt:   "Exported %d images",
	ToastBatchConvertFailFmt: "Batch conversion failed: %s",
	ToastBatchTrashedFmt:     "Moved %d files to Recycle Bin",

	// Wave 2: Quick Triage Archiving & Undo
	TriageTitle:          "Quick Triage",
	TriageHint:           "Press 1–9 to file into a folder · Ctrl+Z undoes last move",
	TriageMoveMode:       "Move",
	TriageCopyMode:       "Copy",
	TriageEmptySlot:      "Click to assign folder",
	TriageAssignFolder:   "Assign Folder…",
	TriageClearSlot:      "Clear Slot",
	TriagePickFolder:     "Choose Triage Folder",
	TriageUndoBtn:        "Undo Last Triage (Ctrl+Z)",
	TriageSettingsTitle:  "Quick Triage Folders",
	TriageSettingsSub:    "Configure up to 9 destination folders and press M to sort photos fast",
	MenuQuickTriage:      "Quick Triage…",
	CmdQuickTriage:       "Open Quick Triage (1–9)",
	ScQuickTriage:        "Quick Triage Popover",
	ToastTriageMovedFmt:  "Moved %d item(s) to \"%s\" (Ctrl+Z to undo)",
	ToastTriageCopiedFmt: "Copied %d item(s) to \"%s\"",
	ToastTriageUndoneFmt: "Undid last triage (restored %d item(s))",
	ToastTriageFailed:    "Triage failed: ",

	// Wave 2: Custom Presets, .cube 3D LUT & 8-Color HSL
	PresetCustomHeading:   "Custom Presets",
	PresetSaveBtn:         "Save Preset",
	PresetSaveTitle:       "Save Custom Preset",
	PresetNamePlaceholder: "Enter preset name…",
	PresetRenameBtn:       "Rename",
	PresetDeleteBtn:       "Delete",
	PresetImportBtn:       "Import…",
	PresetExportBtn:       "Export…",
	ToastPresetSavedFmt:   "Saved preset \"%s\"",
	ToastPresetDeletedFmt: "Deleted preset \"%s\"",
	ToastPresetImported:   "Imported custom preset",
	ToastPresetExported:   "Exported custom preset",
	ToastPresetFailed:     "Preset error: ",
	LUTHeading:            "3D LUT (.cube)",
	LUTLoadBtn:            "Load .cube…",
	LUTClearBtn:           "Remove LUT",
	LUTIntensity:          "LUT Strength",
	LUTNone:               "No LUT loaded",
	ToastLUTLoadedFmt:     "Loaded LUT: %s",
	ToastLUTFailed:        "Failed to load .cube LUT: ",
	ColorPurple:           "Purple",
	ColorMagenta:          "Magenta",

	// Wave 2: Denoise, Grain, Spot Heal, Smart Trim, Nearest Resize, Frame & Watermark
	Denoise:               "Denoise",
	Grain:                 "Film Grain",
	SpotHealBtn:           "Heal",
	SpotHealTip:           "Spot Heal Brush (click blemishes or sensor dust to blend)",
	SpotHealHint:          "Click a spot to heal with surrounding texture · Right-click or Esc to exit",
	SpotHealSize:          "Brush Radius",
	SpotHealClear:         "Clear Heals",
	ToastSpotHealApplied:  "Applied spot heal",
	HistorySpotHeal:       "Spot Heal",
	SmartTrimBtn:          "Smart Trim",
	SmartTrimTip:          "Auto-detect and crop uniform solid or transparent borders",
	ToastSmartTrimmed:     "Trimmed uniform borders",
	ToastSmartTrimNone:    "No uniform borders detected to trim",
	ResizeNearestLabel:    "Nearest-Neighbor (Pixel Art)",
	ResizeNearestTip:      "Preserve crisp hard pixel edges when resizing pixel art or sprites",
	FrameWatermarkHeading: "Frame & Watermark",
	FrameExifToggle:       "Export EXIF Frame",
	FrameStyleDarkroom:    "Darkroom",
	FrameStyleWhite:       "Gallery White",
	FrameStyleMinimal:     "Minimal Bar",
	WatermarkToggle:       "Corner Text Watermark",
	WatermarkPlaceholder:  "Watermark text (e.g. © Photographer)…",
	WatermarkPosition:     "Position",
	WatermarkPosBR:        "Bottom Right",
	WatermarkPosBL:        "Bottom Left",
	WatermarkPosTR:        "Top Right",
	WatermarkPosTL:        "Top Left",
	WatermarkOpacity:      "Opacity",
	ClipShadowOnly:        "Shadow Clip",
	ClipHighlightOnly:     "Highlight Clip",

	// Wave 2: Pixel Inspector Loupe & Ruler
	PixelInspectorTitle:    "Pixel Loupe & Ruler",
	PixelInspectorTip:      "Toggle Pixel Eyedropper Loupe & Distance Ruler (Shift+I)",
	MenuPixelInspector:     "Pixel Loupe / Ruler",
	CmdPixelInspector:      "Toggle Pixel Loupe & Ruler",
	ScPixelInspector:       "Pixel Loupe & Ruler",
	PixelCoordsFmt:         "X %d · Y %d",
	PixelRGBFmt:            "RGB %d, %d, %d",
	PixelHexFmt:            "HEX %s",
	PixelHSLFmt:            "HSL %d° %d%% %d%%",
	PixelRulerHint:         "Click to copy hex color · Drag to measure pixel distance & angle",
	PixelRulerDistFmt:      "Dist %.1f px · Δ(%d, %d) · %.1f°",
	PixelCopyHexTip:        "Click to copy pixel hex color",
	ToastPixelInspectorOn:  "Pixel Loupe ON (click to copy hex, drag to measure)",
	ToastPixelInspectorOff: "Pixel Loupe OFF",

	// Wave 2: GPS Map Jump, Privacy Strip & Histogram Hover / Parade
	SpecGPSAlt:               "Altitude",
	GPSOpenMapBtn:            "View on Map",
	GPSOpenMapTip:            "Open photo GPS coordinates in browser",
	SetMapProviderTitle:      "GPS Map Provider",
	SetMapProviderSub:        "Default online map opened when clicking photo GPS coordinates",
	MapProviderOSM:           "OpenStreetMap",
	MapProviderGoogle:        "Google Maps",
	MapProviderAMap:          "AMap (Gaode)",
	MenuStripMetadata:        "Export Without EXIF / GPS…",
	CmdStripMetadata:         "Strip Privacy Metadata (EXIF / GPS) & Save As…",
	ToastMetadataStrippedFmt: "Saved privacy-stripped copy: %s",
	ToastMetadataStripFailed: "Failed to strip metadata: ",
	HistHoverFmt:             "Level %d · %.2f%%",
	HistModeRGB:              "RGB Histogram",
	HistModeParade:           "RGB Parade",

	// Wave 2: Dual-Page Manga/Comic Reading Mode
	ReadingSingle:     "Single Page",
	ReadingDualLTR:    "Dual Page (L → R)",
	ReadingDualRTL:    "Dual Page (Manga R → L)",
	MenuReadingLayout: "Reading Layout",
	CmdToggleDualPage: "Toggle Single / Dual-Page Reading Mode",
	ScToggleDualPage:  "Toggle Dual-Page Reading",
	ToastDualPageLTR:  "Dual-Page Reading (Left-to-Right; wide spreads auto-solo)",
	ToastDualPageRTL:  "Manga Dual-Page Reading (Right-to-Left; wide spreads auto-solo)",
	ToastSinglePage:   "Returned to Single-Page Viewing",

	// Wave 2: Animation Speed & Frame Extraction
	AnimSpeedLabel:             "Speed",
	AnimSpeedTip:               "Cycle animation playback speed (0.25x – 2.0x)",
	AnimExportFramesBtn:        "Export Frames",
	AnimExportFramesTip:        "Extract all animation frames as a PNG sequence",
	MenuExportAnimFrames:       "Export Animation Frames…",
	CmdExportAnimFrames:        "Extract Animation Frames as PNG Sequence…",
	ToastAnimSpeedFmt:          "Animation speed: %.2gx",
	ToastAnimFramesExportedFmt: "Exported %d frames to \"%s\"",
	ToastAnimFramesFailed:      "Frame export failed: ",

	// Wave 2: Annotation 12-Tool Shortcuts, Spotlight, Text Align & Step Start
	ToolSpotlight:         "Spotlight",
	SpotlightShapeRect:    "Rounded Rect",
	SpotlightShapeEllipse: "Ellipse",
	SpotlightDimLabel:     "Backdrop Dim",
	TextAlignHeading:      "Alignment",
	TextAlignLeft:         "Left",
	TextAlignCenter:       "Center",
	TextAlignRight:        "Right",
	StepStartLabel:        "Start #",
	ScAnnGroup:            "Annotation Tools",
	ScAnnSelect:           "Annotate: Select / Pan",
	ScAnnArrow:            "Annotate: Arrow",
	ScAnnLine:             "Annotate: Line",
	ScAnnRect:             "Annotate: Rectangle",
	ScAnnEllipse:          "Annotate: Ellipse",
	ScAnnPen:              "Annotate: Pen",
	ScAnnMarker:           "Annotate: Highlighter",
	ScAnnStep:             "Annotate: Step Counter",
	ScAnnText:             "Annotate: Text",
	ScAnnMosaic:           "Annotate: Mosaic",
	ScAnnEraser:           "Annotate: Eraser",
	ScAnnSpotlight:        "Annotate: Spotlight",

	// Wave 2: Compare Top-Bottom & Diff Heatmap
	CompareTopBottomTip:      "Top / Bottom Compare",
	CompareDiffHeatmapTip:    "Pixel Diff Heatmap (Shift+D)",
	CompareSwitchToTopBottom: "Switch to Top / Bottom",
	CompareSwitchToDiff:      "Switch to Diff Heatmap",
	CmdCompareDiff:           "Compare: Toggle Diff Heatmap",
	ScCompareDiff:            "Compare: Diff Heatmap",
	ToastCompareDiffOn:       "Pixel Diff Heatmap ON (|A - B| × 4)",
	ToastCompareDiffOff:      "Exited Pixel Diff Heatmap",

	// Wave 2: Recent Files, OCR & QR Code Recognition
	RecentHeading:      "Recent",
	RecentEmpty:        "No recent items",
	RecentClearBtn:     "Clear Recent",
	MenuOpenRecent:     "Open Recent",
	ToastRecentCleared: "Cleared recent history",
	MenuOCR:            "Recognize Text (OCR)",
	CmdOCR:             "Recognize Text in Image (Windows Native OCR)",
	OCRRunning:         "Recognizing text…",
	OCRResultTitle:     "Recognized Text (OCR)",
	OCRCopyAllBtn:      "Copy All Text",
	OCRNoText:          "No readable text detected in this image",
	OCRUnsupported:     "Native OCR is not supported on this operating system",
	OCRFailedFmt:       "OCR failed: %s",
	ToastOCRCopied:     "Copied recognized text",
	MenuScanQR:         "Scan QR Code",
	CmdScanQR:          "Scan & Decode QR Code in Image",
	QRResultTitle:      "QR Code Result",
	QRCopyBtn:          "Copy",
	QROpenURLBtn:       "Open Link",
	QRNotFound:         "No standard QR code detected in this image",
	QRFailedFmt:        "QR scan failed: %s",
	ToastQRCopied:      "Copied QR content",

	// Wave 2: Slideshow Extras & Archive Encoding Override
	SetSlideshowShuffleTitle:    "Shuffle Slideshow Order",
	SetSlideshowPureCanvasTitle: "Auto Pure Canvas in Slideshow",
	SetArchiveEncodingTitle:     "Archive Filename Encoding",
	SetArchiveEncodingSub:       "Auto-detect works for most CJK archives; pick a codepage if names look garbled",
	ArchiveEncAuto:              "Auto Detect",
	ArchiveEncUTF8:              "UTF-8",
	ArchiveEncGB18030:           "Chinese Simplified (GB18030)",
	ArchiveEncShiftJIS:          "Japanese (Shift-JIS)",
	ArchiveEncBig5:              "Chinese Traditional (Big5)",
	ArchiveEncEUCKR:             "Korean (EUC-KR)",
	ArchiveEncCP437:             "Western DOS (CP437)",

	// Wave 3A: Session Culling (Pick/Reject/Stars), Filter Capsules & Syntax
	FilterPicked:           "Picked",
	FilterRated:            "Rated",
	CullingSubmenu:         "Culling Mark",
	CullPick:               "Flag as Pick",
	CullReject:             "Flag as Reject",
	CullClear:              "Clear Mark",
	CullRateClear:          "Clear Rating (0)",
	CullRateStarsFmt:       "%d Stars",
	GalleryTriagePicksBtn:  "Triage Picks",
	GallerySelectPicksBtn:  "Select Picks",
	ToastCullPicked:        "Flagged as Pick",
	ToastCullRejected:      "Flagged as Reject",
	ToastCullCleared:       "Cleared culling mark",
	ToastCullRatedFmt:      "Rated %d stars",
	ToastCullRatingCleared: "Cleared star rating",
	ScCullPick:             "Culling: Flag as Pick",
	ScCullReject:           "Culling: Flag as Reject",
	ScCullClear:            "Culling: Clear Mark",
	ScCullRateFmt:          "Culling: Rate %d Stars",
	CmdCullPick:            "Culling: Flag Current Image as Pick",
	CmdCullReject:          "Culling: Flag Current Image as Reject",
	CmdCullClear:           "Culling: Clear Current Mark",

	// Wave 3A: Quad 2x2 Compare Mode
	CompareQuadTip:          "2×2 Quad Compare",
	CompareSwitchToQuad:     "Switch to 2×2 Quad",
	GalleryBatchCompareQuad: "Quad Compare",
	CompareReplaceSlotFmt:   "Replace Image %s...",
	CompareRemoveSlotFmt:    "Remove Image %s",
	CompareInspectSlot:      "View in Inspector",
	ToastCompareQuadEntered: "Entered 2×2 Quad Compare (Q to switch focus, Esc to exit)",
	ToastCompareSlotRemoved: "Removed slot %s",

	// Wave 3A: Basic EXIF Editor Modal
	ExifEditBtn:            "Edit",
	ExifEditTip:            "Edit basic EXIF metadata (Date Taken, Description, Artist, Copyright)",
	ExifEditTitle:          "Edit EXIF Metadata",
	ExifEditDateTimeLabel:  "Date Taken",
	ExifEditDateTimeHint:   "YYYY-MM-DD HH:MM:SS",
	ExifEditDescLabel:      "Description",
	ExifEditDescHint:       "Add image description or notes...",
	ExifEditArtistLabel:    "Artist",
	ExifEditArtistHint:     "Photographer or creator name...",
	ExifEditCopyrightLabel: "Copyright",
	ExifEditCopyrightHint:  "e.g. © 2026 Author Name",
	ExifEditSaveBtn:        "Save EXIF",
	ExifEditUnavailable:    "Lossless EXIF writer is not connected in this build",
	ToastExifSavedFmt:      "Updated EXIF metadata: %s",
	ToastExifSaveFailed:    "Failed to update EXIF: ",
	CmdEditExif:            "Edit Basic EXIF Metadata...",
	SpecDescription:        "Description",
	SpecCopyright:          "Copyright",
}

var (
	zhStringsOS = buildStringsForOS(zhStrings, LangZH, runtime.GOOS)
	enStringsOS = buildStringsForOS(enStrings, LangEN, runtime.GOOS)
)

func buildStringsForOS(base Strings, lang Lang, goos string) Strings {
	s := base
	applyOSWording(&s, lang, goos)
	return s
}

func applyOSWording(s *Strings, lang Lang, goos string) {
	switch goos {
	case "darwin":
		if lang == LangEN {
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
		} else {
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
		if lang == LangEN {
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
		} else {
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
	if lang == LangEN {
		return &enStringsOS
	}
	return &zhStringsOS
}

// GetForOS returns the localized string table for lang adapted to the specified GOOS.
func GetForOS(lang Lang, goos string) *Strings {
	base := zhStrings
	if lang == LangEN {
		base = enStrings
	}
	s := buildStringsForOS(base, lang, goos)
	return &s
}
