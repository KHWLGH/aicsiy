package ui

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"
	"aicsiy/internal/radiance"

	myui "github.com/egoist/mygo/ui"
)

type saveModalExtraState struct {
	formatOverride         string // "auto", ".png", ".jpg", ".webp", ".heic", ".avif", ".jxl", ".tif", ".bmp"
	qualityOverride        int    // 60..100
	frameWatermarkExpanded bool
	frameStyle             editor.PhotoFrameStyle
	frameShowEXIF          bool
	watermarkEnabled       bool
	watermarkText          string
	watermarkCorner        editor.WatermarkCorner
	watermarkOpacity       float64 // [0.10..1.0]
	exportOptionsOnly      bool

	estMu      sync.Mutex
	estKey     string
	estBytes   int64
	estRunning bool
	estGen     uint64
}

var saveModalExtraMap sync.Map // map[*AppUI]*saveModalExtraState

func (a *AppUI) saveExtra() *saveModalExtraState {
	if v, ok := saveModalExtraMap.Load(a); ok {
		return v.(*saveModalExtraState)
	}
	st := &saveModalExtraState{
		formatOverride:   "auto",
		qualityOverride:  92,
		frameShowEXIF:    true,
		watermarkCorner:  editor.WatermarkBottomRight,
		watermarkOpacity: 0.55,
	}
	actual, _ := saveModalExtraMap.LoadOrStore(a, st)
	return actual.(*saveModalExtraState)
}

type exportFormatOption struct {
	ext, label string
}

func exportFormatOptions(autoLabel, jpegLabel string) []exportFormatOption {
	options := []exportFormatOption{
		{"auto", autoLabel}, {".png", "PNG"}, {".jpg", jpegLabel}, {".webp", "WebP"},
		{".avif", "AVIF"}, {".jxl", "JXL"}, {".heic", "HEIC"}, {".tif", "TIFF"}, {".bmp", "BMP"},
	}
	if autoLabel == "" {
		return options[1:]
	}
	return options
}

func isLossyExportExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".webp", ".avif", ".jxl", ".heic", ".heif":
		return true
	default:
		return false
	}
}

func formatEstimateBytes(n int64) string {
	if n <= 0 {
		return "—"
	}
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("≈ %.2f MB", float64(n)/(1024.0*1024.0))
	case n >= 1024:
		return fmt.Sprintf("≈ %.0f KB", math.Round(float64(n)/1024.0))
	default:
		return fmt.Sprintf("≈ %d B", n)
	}
}

func (a *AppUI) effectiveSaveTargetExt(source string) string {
	sx := a.saveExtra()
	fmtPref := strings.TrimSpace(sx.formatOverride)
	if fmtPref == "" || fmtPref == "auto" {
		ext := strings.ToLower(archive.InnerExt(source))
		if ext == "" || !editor.SupportsEncodeExt(ext) || a.needsHDRCopy(ext) {
			return ".png"
		}
		return ext
	}
	return strings.ToLower(fmtPref)
}

func (a *AppUI) buildExportOptionsForSave(source string, asset *decoder.Asset, rec editor.Recipe, rot90 int, anns []editor.Annotation, strip, useModalOverrides bool) editor.ExportOptions {
	st := a.State
	qual := st.Settings.JPEGQuality
	if qual < 60 || qual > 100 {
		qual = 92
	}
	opts := editor.ExportOptions{
		Quality:          qual,
		PreserveMetadata: !strip,
		StripEXIF:        strip,
		SourcePath:       source,
		StripThumbnail:   rec.HasSpotHeals() || rec.HasColorEdits() || rec.HasGeometryEdits() || rec.HasResizeEdits() || len(anns) > 0 || rot90 != 0,
	}
	if !useModalOverrides {
		return opts
	}
	sx := a.saveExtra()
	if sx.qualityOverride >= 60 && sx.qualityOverride <= 100 {
		opts.Quality = sx.qualityOverride
	}
	if sx.frameStyle != editor.FrameNone {
		fr := editor.FrameOptions{
			Style:    sx.frameStyle,
			ShowEXIF: sx.frameShowEXIF,
		}
		if sx.frameShowEXIF && a.metaStore != nil && source != "" {
			var thumb *image.NRGBA
			if asset != nil {
				thumb = asset.Thumb
			}
			meta := a.metaStore.Get(source, thumb).Meta
			fr.Camera = meta.Camera
			fr.Lens = meta.Lens
			fr.FocalLength = meta.FocalLength
			fr.Aperture = meta.Aperture
			fr.Shutter = meta.Shutter
			fr.ISO = meta.ISO
			fr.DateTaken = meta.DateTaken
		}
		opts.Frame = fr
	}
	if sx.watermarkEnabled && strings.TrimSpace(sx.watermarkText) != "" {
		op := sx.watermarkOpacity
		if op <= 0 {
			op = 0.55
		}
		opts.Watermark = editor.WatermarkOptions{
			Enabled: true,
			Text:    strings.TrimSpace(sx.watermarkText),
			Corner:  sx.watermarkCorner,
			Opacity: clampF64(op, 0.10, 1.0),
		}
	}
	opts.StripThumbnail = opts.StripThumbnail || opts.Frame.Style != editor.FrameNone || opts.Watermark.Enabled
	return opts
}

func (a *AppUI) requestSaveSizeEstimate(source string, asset *decoder.Asset) (int64, bool) {
	if asset == nil {
		return 0, false
	}
	sx := a.saveExtra()
	ext := a.effectiveSaveTargetExt(source)
	rec, rot90, anns := a.effectiveExportState()
	key := fmt.Sprintf("%s|%s|%d|%v|%d|%v|%v|%s|%d|%.2f|%dx%d|%.3f,%.3f,%.3f,%.3f|%d|%v|%d|%v|%v|%.2f,%.2f,%.2f|%.2f,%.2f,%.2f|%d",
		source, ext, sx.qualityOverride, a.saveStripEXIF,
		sx.frameStyle, sx.frameShowEXIF, sx.watermarkEnabled, strings.TrimSpace(sx.watermarkText),
		sx.watermarkCorner, sx.watermarkOpacity,
		rec.ResizeW, rec.ResizeH, rec.Crop.Left, rec.Crop.Top, rec.Crop.Right, rec.Crop.Bottom,
		len(anns), rec.HasColorEdits(),
		rot90, rec.FlipH, rec.FlipV,
		rec.StraightenDeg, rec.PerspectiveV, rec.PerspectiveH,
		rec.Exposure, rec.Contrast, rec.Saturation,
		rec.ActivePreset)

	sx.estMu.Lock()
	if sx.estKey == key {
		b, run := sx.estBytes, sx.estRunning
		sx.estMu.Unlock()
		return b, run
	}
	sx.estKey = key
	sx.estRunning = true
	sx.estGen++
	gen := sx.estGen
	sx.estMu.Unlock()

	proxy := asset.Preview
	if proxy == nil {
		proxy = asset.Thumb
	}
	if proxy == nil {
		sx.estMu.Lock()
		if sx.estGen == gen {
			sx.estRunning = false
			sx.estBytes = asset.FileSize
		}
		b := sx.estBytes
		sx.estMu.Unlock()
		return b, false
	}

	opts := a.buildExportOptionsForSave(source, asset, rec, rot90, anns, a.saveStripEXIF, true)
	opts.SourcePath = "" // avoid disk metadata re-read during fast background size estimate
	srcW, srcH := asset.SourceDimensions()
	if srcW <= 0 || srcH <= 0 {
		srcW, srcH = proxy.Bounds().Dx(), proxy.Bounds().Dy()
	}
	outW := max(int(math.Round(float64(srcW)*rec.Crop.Width())), 1)
	outH := max(int(math.Round(float64(srcH)*rec.Crop.Height())), 1)
	if rot90 == 90 || rot90 == 270 {
		outW, outH = outH, outW
	}
	outW, outH = rec.EffectiveOutputSize(outW, outH)
	host := a.State.Host

	go func() {
		// Scale proxy down to <= 360px long edge so estimation finishes in a few milliseconds.
		pb := proxy.Bounds()
		pw, ph := pb.Dx(), pb.Dy()
		sampleImg := proxy
		if max(pw, ph) > 360 {
			scale := 360.0 / float64(max(pw, ph))
			tw := max(int(math.Round(float64(pw)*scale)), 1)
			th := max(int(math.Round(float64(ph)*scale)), 1)
			sampleImg = resampleCoverNRGBA(proxy, tw, th)
		}
		if sampleImg == nil {
			sampleImg = proxy
		}
		// Render color edits & optional frame/watermark onto compact sample for realistic compressibility.
		sampleRec := rec.Clone()
		sampleRec.ResizeW = 0
		sampleRec.ResizeH = 0
		rendered := editor.RenderOutput(sampleImg, sampleRec, rot90, anns)
		data, err := editor.EncodeWithOptions(rendered, ext, opts)
		var est int64
		if err == nil && len(data) > 0 {
			rb := rendered.Bounds()
			sampleArea := max(float64(rb.Dx()*rb.Dy()), 1.0)
			targetArea := max(float64(outW*outH), 1.0)
			if opts.Frame.Style != editor.FrameNone {
				targetArea *= 1.24
			}
			ratio := targetArea / sampleArea
			if ratio < 1.0 {
				ratio = 1.0
			}
			// Compressed photo size scales slightly sub-linearly with pixel area (~0.88 exponent for lossy/PNG).
			est = int64(math.Round(float64(len(data)) * math.Pow(ratio, 0.88)))
		}
		sx.estMu.Lock()
		current := sx.estGen == gen
		if current {
			sx.estBytes = est
			sx.estRunning = false
		}
		sx.estMu.Unlock()
		if current && host != nil {
			host.Update(func() {})
		}
	}()

	return 0, true
}

type savePromptMode uint8

const (
	savePromptNone savePromptMode = iota
	savePromptExit
	savePromptSidebar
	savePromptSwitch
)

func (a *AppUI) clearSavePrompt() {
	a.savePrompt = savePromptNone
	a.pendingSwitchAction = nil
	a.saveExtra().exportOptionsOnly = false
}

func (a *AppUI) dismissSavePrompt() {
	a.clearSavePrompt()
	a.drainQueuedOpenPaths()
}

func (a *AppUI) initSaveModalOpts() {
	a.saveStripEXIF = !a.State.Settings.PreserveMetadata
	sx := a.saveExtra()
	fmtPref := strings.TrimSpace(a.State.Settings.ExportFormat)
	if fmtPref == "" {
		fmtPref = "auto"
	}
	sx.formatOverride = fmtPref
	qual := a.State.Settings.JPEGQuality
	if qual < 60 || qual > 100 {
		qual = 92
	}
	sx.qualityOverride = qual
	sx.frameWatermarkExpanded = false
	sx.frameStyle = editor.FrameNone
	sx.frameShowEXIF = true
	sx.watermarkEnabled = false
	sx.exportOptionsOnly = false
	sx.estMu.Lock()
	sx.estKey = ""
	sx.estBytes = 0
	sx.estRunning = false
	sx.estMu.Unlock()
}

// openExportOptionsModal opens the unified export confirmation dialog directly (e.g. from Inspect
// context menu or Command Palette) with per-export format, quality, strip-EXIF, and frame/watermark controls.
func (a *AppUI) openExportOptionsModal() {
	if a == nil || a.State == nil || a.saveInFlight.Load() || !a.State.HasImage() {
		return
	}
	a.initSaveModalOpts()
	a.saveExtra().exportOptionsOnly = true
	a.savePrompt = savePromptSidebar
}

// canOverwriteCurrent reports whether the active asset can safely be overwritten in place without
// destroying animations, multi-page frames, HDR dynamic range, or read-only/unencodable formats.
func (a *AppUI) canOverwriteCurrent() (bool, string) {
	tr := a.tr()
	if a.draft != nil && a.draft.copyOnly {
		return false, tr.DraftChanged
	}
	if a.State.Compare.Active {
		return false, ""
	}
	curPath := a.State.Playlist.Current()
	if curPath == "" || app.IsTempClipboardPath(curPath) {
		return false, tr.SaveNoOverwriteTemp
	}
	if a.State.Playlist.IsArchive() || archive.IsVirtualPath(curPath) {
		return false, tr.SaveNoOverwriteArchive
	}
	status, asset, _ := a.State.CurrentAsset()
	if status != cache.StateReady || asset == nil || !platform.EqualPath(asset.Path, curPath) {
		return false, tr.SaveNotReady
	}
	if asset.AnimDecoder != nil {
		return false, tr.SaveNoOverwriteAnim
	}
	if asset.PageCount > 1 {
		return false, tr.SaveNoOverwriteMultiPage
	}
	ext := filepath.Ext(curPath)
	if a.needsHDRCopy(ext) {
		return false, tr.SaveNoOverwriteHDR
	}
	if !editor.SupportsEncodeExt(ext) || !assetFormatMatchesExt(asset.Format, ext) {
		return false, fmt.Sprintf(tr.SaveNoOverwriteFmt, extDisplayLabel(ext))
	}
	if isFileReadOnlyOnDisk(curPath) {
		return false, tr.SaveNoOverwriteReadOnly
	}
	return true, ""
}

func (a *AppUI) guardUnsavedBeforeSwitch(next func()) {
	if next == nil || a.saveInFlight.Load() || a.savePrompt != savePromptNone {
		return
	}
	if a.hasUnsavedEdits() {
		a.pendingSwitchAction = next
		a.initSaveModalOpts()
		a.savePrompt = savePromptSwitch
		return
	}
	if a.isEditingMode() {
		a.State.ExitQuickEdit()
	}
	next()
}

// RequestWindowClose is called by OS window close hooks (Alt+F4, taskbar close, titlebar ×).
// Returns true if the close may proceed immediately, or false if an unsaved-changes dialog was opened.
func (a *AppUI) RequestWindowClose(proceed func()) bool {
	ws := a.w2b()
	run := ws.batch.currentRun()
	if (run != nil && !run.finished.Load()) || ws.play.animExportBusy {
		a.pushToast(a.tr().SaveInProgressToast)
		return false
	}
	if a.exifEdit.saving || a.confirmStripMetaSaving {
		a.pushToast(a.tr().SaveInProgressToast)
		return false
	}
	if s := &a.exifEdit; s.open && s.original != (editableEXIFValues{s.dateTime, s.desc, s.artist, s.copyright}) {
		s.errMsg = a.tr().ExifDraftOpen
		return false
	}
	if a.saveInFlight.Load() {
		a.pushToast(a.tr().SaveInProgressToast)
		return false
	}
	if !a.hasUnsavedEdits() {
		return true
	}
	a.pendingSwitchAction = proceed
	a.initSaveModalOpts()
	a.savePrompt = savePromptSwitch
	return false
}

func (a *AppUI) hasUnsavedEdits() bool {
	hasPendingText := a.annotateUI.EditingText && strings.TrimSpace(a.annotateUI.TextDraft) != ""
	return a.Recipe.IsModified() || a.hasPendingCrop() || a.editRotation90 != 0 || a.hasAnnotations() || hasPendingText
}

func (a *AppUI) discardCurrentEdits() {
	if d := a.draft; d != nil && !d.copyOnly && d.offer == nil {
		a.deleteDraft()
	}
	a.resetLiveEditState()
	a.State.Viewport.Fit()
}

func (a *AppUI) ToggleQuickEdit() {
	if a.saveInFlight.Load() || a.savePrompt != savePromptNone {
		return
	}
	if a.isEditingMode() {
		a.requestFinishEditing()
	} else {
		if a.State.Compare.Active {
			a.exitCompareCleanup(true)
		}
		a.State.EnterQuickEdit(false)
	}
}

// requestFinishEditing handles leaving Quick Edit ("完成" / Esc / E):
//   - If unmodified, exits cleanly to Inspect with zero friction.
//   - If modified, opens the Save / Save As / Don't Save confirmation sheet.
func (a *AppUI) requestFinishEditing() {
	if a.saveInFlight.Load() {
		return
	}
	if !a.hasUnsavedEdits() {
		a.State.ExitQuickEdit()
		return
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptExit
}

func (a *AppUI) requestSave(c *myui.Context) {
	if a.saveInFlight.Load() || !a.State.HasImage() {
		return
	}
	if a.State.Compare.Active {
		a.saveAsCopyAndFinish(c)
		return
	}
	if a.isEditingMode() || a.hasUnsavedEdits() {
		a.openSaveChoiceModal(c)
		return
	}
	a.saveAsCopyAndFinish(c)
}

// openSaveChoiceModal opens the unified Save confirmation sheet from the right-sidebar Save button or Ctrl+S.
func (a *AppUI) openSaveChoiceModal(_ *myui.Context) {
	if a.saveInFlight.Load() || !a.State.HasImage() {
		return
	}
	a.initSaveModalOpts()
	a.savePrompt = savePromptSidebar
}

func (a *AppUI) saveOverwriteAndFinish(_ *myui.Context) {
	a.startSave(true)
}

func (a *AppUI) saveAsCopyAndFinish(_ *myui.Context) {
	a.startSave(false)
}

type imageExport struct {
	editSnapshot
	source   string
	hdr      bool
	size     int64
	modified time.Time
	page     int
	frame    image.Image
	options  editor.ExportOptions
}

func (job imageExport) checkSource(changedMessage string) error {
	if job.modified.IsZero() {
		return nil
	}
	info, err := os.Stat(job.source)
	if err != nil {
		return err
	}
	if info.Size() != job.size || !info.ModTime().Equal(job.modified) {
		return fmt.Errorf("%s", changedMessage)
	}
	return nil
}

func (job imageExport) encode(destination string, overwrite bool, hdrWarning string) ([]byte, bool, error) {
	ext := filepath.Ext(destination)
	if overwrite && job.options.StripEXIF && !job.options.Watermark.Enabled &&
		job.options.Frame.Style == editor.FrameNone && !job.recipe.IsModified() &&
		job.rotation90 == 0 && len(job.annotations.Items) == 0 && job.frame == nil && job.page == 0 {
		raw, err := os.ReadFile(job.source)
		if err != nil {
			return nil, false, err
		}
		if clean, ok := stripPrivacyMetadataBytes(raw, ext); ok {
			return clean, false, nil
		}
	}
	isJPEG := func(path string) bool {
		ext := filepath.Ext(path)
		return strings.EqualFold(ext, ".jpg") || strings.EqualFold(ext, ".jpeg")
	}
	if job.options.Frame.Style == editor.FrameNone && !job.options.Watermark.Enabled &&
		job.frame == nil && job.page == 0 && isJPEG(job.source) && isJPEG(destination) && job.recipe.CanLosslessRotateFlip(job.rotation90, len(job.annotations.Items)) {
		var raw []byte
		var readErr error
		if archive.IsVirtualPath(job.source) {
			raw, readErr = archive.ReadEntry(context.Background(), job.source, 256<<20)
		} else {
			raw, readErr = os.ReadFile(job.source)
		}
		if readErr == nil {
			if job.options.StripEXIF {
				if rotated, ok := editor.TryLosslessJPEGRotateDCT(raw, job.rotation90, job.recipe.FlipH, job.recipe.FlipV, true); ok {
					return rotated, true, nil
				}
			} else if rotated, ok := editor.TryLosslessJPEGRotate(raw, job.rotation90, job.recipe.FlipH, job.recipe.FlipV); ok {
				return rotated, true, nil
			}
		}
	}
	source := job.frame
	if source == nil {
		var err error
		source, _, err = decoder.DecodeSourcePage(context.Background(), job.source, job.page)
		if err != nil {
			return nil, false, err
		}
	}
	linear, hdr := source.(*radiance.Image)
	if overwrite && ((hdr && !strings.EqualFold(ext, ".png")) || (job.hdr && (!hdr || linear.SDRSource))) {
		return nil, false, fmt.Errorf("%s", hdrWarning)
	}
	rendered := editor.RenderOutput(source, job.recipe, job.rotation90, job.annotations.Items)
	data, err := editor.EncodeWithOptions(rendered, ext, job.options)
	if err == nil && overwrite && hdr && !linear.SDRSource {
		// Check the actual output after all effects have been applied.
		transfer := editor.ExtractMetadata(data).CICPTransfer
		if len(data) < 25 || data[24] != 16 || (transfer != 16 && transfer != 18) {
			return nil, false, fmt.Errorf("%s", hdrWarning)
		}
	}
	return data, false, err
}

func (a *AppUI) overwriteHasChanges() bool {
	if a.hasUnsavedEdits() {
		return true
	}
	if a.savePrompt == savePromptNone {
		return false
	}
	opts := a.saveExtra()
	return a.saveStripEXIF || opts.frameStyle != editor.FrameNone ||
		(opts.watermarkEnabled && strings.TrimSpace(opts.watermarkText) != "")
}

func (a *AppUI) startSave(overwrite bool) {
	state, tr := a.State, a.tr()
	inCompare := state.Compare.Active
	source := a.activeTargetPath()
	status, asset, _ := a.activeAsset()
	if status != cache.StateReady || asset == nil || !platform.EqualPath(asset.Path, source) {
		a.pushToast(tr.SaveNotReady)
		return
	}
	if inCompare {
		overwrite = false
	} else if overwrite {
		if !a.overwriteHasChanges() {
			a.pushToast(tr.SaveUnchanged)
			return
		}
		if ok, reason := a.canOverwriteCurrent(); !ok {
			a.pushToast(reason)
			overwrite = false
		}
	}
	host := state.Host
	if (!overwrite && host == nil) || !a.saveInFlight.CompareAndSwap(false, true) {
		return
	}
	state.CancelArchiveOpen()
	a.commitPendingText()
	a.commitPendingCropIfActive()
	prompt, next := a.savePrompt, a.pendingSwitchAction
	strip := a.saveStripEXIF
	useModalOverrides := prompt != savePromptNone
	if !useModalOverrides {
		strip = !state.Settings.PreserveMetadata
	}
	rec, rot90, anns := a.effectiveExportState()
	snap := editSnapshot{
		recipe:      rec.Clone(),
		rotation90:  rot90,
		annotations: editor.AnnotationStack{Items: anns},
	}
	fmtPref := state.Settings.ExportFormat
	if useModalOverrides {
		if f := strings.TrimSpace(a.saveExtra().formatOverride); f != "" {
			fmtPref = f
		}
	}
	exportOpts := a.buildExportOptionsForSave(source, asset, rec, rot90, anns, strip, useModalOverrides)
	job := imageExport{
		editSnapshot: snap, source: source, page: asset.PageIndex, frame: captureAssetAnimFrame(asset),
		size: asset.FileSize, modified: asset.SourceModified, hdr: asset.IsHDR(),
		options: exportOpts,
	}
	a.clearSavePrompt()
	watcher := state.Watcher
	write := func(destination string) {
		if destination == "" {
			a.saveInFlight.Store(false)
			a.drainQueuedOpenPaths()
			return
		}
		a.saveWG.Add(1)
		go func() {
			defer a.saveWG.Done()
			var data []byte
			var lossless bool
			err := job.checkSource(tr.SaveSourceChanged)
			if err == nil {
				data, lossless, err = job.encode(destination, overwrite, tr.SaveNoOverwriteHDR)
			}
			if err == nil && overwrite {
				err = job.checkSource(tr.SaveSourceChanged)
			}
			saved := destination
			if err == nil {
				if overwrite {
					if watcher != nil {
						watcher.SuppressPath(source, 2*time.Second)
					}
					err = editor.SaveOverwriteChecked(source, data, func() error {
						return job.checkSource(tr.SaveSourceChanged)
					})
				} else {
					saved, err = editor.SaveCopyAtomic(source, destination, data)
				}
			}
			finish := func() {
				a.saveInFlight.Store(false)
				if err != nil {
					a.pushToastError(tr.ToastSaveFailed + err.Error())
					a.savePrompt, a.pendingSwitchAction = prompt, next
					return
				}
				message := tr.ToastSavedCopyFmt
				if overwrite {
					message = tr.ToastSavedOrigFmt
				}
				if lossless {
					message = tr.ToastLosslessRotFmt
				}
				a.pushToast(fmt.Sprintf(message, filepath.Base(saved)))
				if platform.EqualPath(state.Playlist.Current(), saved) {
					state.ReloadCurrentFile()
				} else {
					state.Cache.Invalidate(saved)
					if state.OnFileReloaded != nil {
						state.OnFileReloaded(saved)
					}
				}
				if !platform.EqualPath(state.Playlist.Current(), source) || a.hasPendingCrop() || !a.snapshotsEqual(job.editSnapshot, a.currentEditSnapshot()) {
					a.drainQueuedOpenPaths()
					return
				}
				if a.isEditingMode() || a.hasUnsavedEdits() {
					a.discardCurrentEdits()
					state.ExitQuickEdit()
				}
				if next != nil {
					next()
				} else {
					a.drainQueuedOpenPaths()
				}
			}
			var finishOnce sync.Once
			runFinish := func() {
				finishOnce.Do(func() {
					a.saveFinishMu.Lock()
					a.pendingSaveFinish = nil
					a.saveFinishMu.Unlock()
					finish()
				})
			}
			a.saveFinishMu.Lock()
			a.pendingSaveFinish = runFinish
			a.saveFinishMu.Unlock()
			if host != nil {
				host.Update(runFinish)
			} else {
				runFinish()
			}
		}()
	}
	if overwrite {
		write(source)
	} else {
		host.SaveFileDialog(a.suggestCopyPathWithPref(source, fmtPref), write)
	}
}

func (a *AppUI) needsHDRCopy(ext string) bool {
	_, asset, _ := a.activeAsset()
	return asset != nil && asset.IsHDR() && !strings.EqualFold(ext, ".png")
}

func (a *AppUI) suggestCopyPath(path string) string {
	return a.suggestCopyPathWithPref(path, a.State.Settings.ExportFormat)
}

func sanitizeExportFileName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if clean == "" {
		return "image.png"
	}
	ext := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	upper := strings.ToUpper(strings.TrimRight(stem, ". "))
	switch upper {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		clean = "_" + clean
	}
	return clean
}

func (a *AppUI) suggestCopyPathWithPref(path, format string) string {
	basePath := path
	if arc, _, ok := archive.SplitVirtualPath(path); ok {
		basePath = filepath.Join(filepath.Dir(arc), sanitizeExportFileName(archive.DisplayName(path)))
	}
	if (format == "" || format == "auto") && a.needsHDRCopy(archive.InnerExt(path)) {
		format = ".png"
	}
	return editor.SuggestCopyPathWithFormat(basePath, format)
}

func (a *AppUI) discardAndFinish(c *myui.Context) {
	if a.saveInFlight.Load() {
		return
	}
	next := a.pendingSwitchAction
	a.clearSavePrompt()
	a.discardCurrentEdits()
	a.State.ExitQuickEdit()
	if c != nil {
		a.notify(c, a.tr().ToastDiscardedEdits)
	} else {
		a.pushToast(a.tr().ToastDiscardedEdits)
	}
	if next != nil {
		next()
	} else {
		a.drainQueuedOpenPaths()
	}
}

const saveSheetRadius = RadiusModal // 10: compact desktop dialog sheet

func (a *AppUI) buildSaveConfirmModal(c *myui.Context) {
	if a.savePrompt == savePromptNone {
		return
	}
	tr := a.tr()
	sx := a.saveExtra()
	winW, winH := c.Size()
	curPath := a.activeTargetPath()
	fileName := archive.DisplayName(curPath)
	_, curAsset, _ := a.activeAsset()
	dirty := a.hasUnsavedEdits()
	canOverwrite, overwriteReason := a.canOverwriteCurrent()
	targetExt := a.effectiveSaveTargetExt(curPath)
	if sx.formatOverride != "" && sx.formatOverride != "auto" && !editor.SameFormatFamily(sx.formatOverride, filepath.Ext(curPath)) {
		canOverwrite = false
	}

	title := tr.SavePromptExitTitle
	if a.savePrompt == savePromptSidebar {
		title = tr.SavePromptSidebarTitle
	}
	desc := fmt.Sprintf(tr.SavePromptDirtyDescFmt, fileName)
	if !dirty {
		desc = fmt.Sprintf(tr.SavePromptCleanDescFmt, fileName)
	}
	showExportOpts := dirty || a.savePrompt == savePromptSidebar
	var estBytes int64
	var estRunning bool
	if showExportOpts {
		estBytes, estRunning = a.requestSaveSizeEstimate(curPath, curAsset)
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("save-confirm-backdrop")).
			Absolute().Fill().
			Center().
			Padding(24, 16).
			Background(ColorModalScrim).
			Modal()

		backdrop.Children(func() {
			panel := myui.Column(c.Key("save-confirm-panel")).
				Width(min(float32(510), max(winW-32, 300))).
				Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleAcrylicSheet(panel, saveSheetRadius)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) || panel.PressedOutside() {
				a.dismissSavePrompt()
				return
			}
			allowOverwriteBtn := canOverwrite && !sx.exportOptionsOnly && a.overwriteHasChanges()
			if allowOverwriteBtn && a.matchOverlayShortcut(backdrop, app.ShortcutSaveOverwrite) {
				a.saveOverwriteAndFinish(c)
				return
			}
			if showExportOpts && !c.FocusTakesText() && backdrop.OverlayShortcut(0, myui.KeyEnter) {
				a.saveAsCopyAndFinish(c)
				return
			}

			panel.Children(func() {
				// Keep the title and action buttons reachable at the minimum window height.
				myui.Column(c).FillWidth().Shrink(0).Padding(18, 22, 10, 22).Gap(5).Children(func() {
					myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
					myui.Text(c, desc).FontSize(12).LineHeight(1.4).TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
				})
				if showExportOpts {
					buildOptions := func() {
						// Compact single-row format selector + background output size estimate
						myui.Column(c.Key("save-opt-format-sec")).FillWidth().Gap(7).Children(func() {
							myui.Row(c.Key("save-opt-format-hdr")).FillWidth().AlignItems(myui.Center).Gap(6).Children(func() {
								myui.Text(c, tr.BatchConvertFormatLbl).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
								myui.Spacer(c)
								estTxt := formatEstimateBytes(estBytes)
								if estRunning && estBytes == 0 {
									estTxt = "≈ …"
								}
								myui.Box(c.Key("save-opt-est-badge")).
									Padding(1, 7).Radius(RadiusSubControl).
									Background(ColorKeyCapBg).Border(1, ColorKeyCapBorder).Shrink(0).
									Children(func() {
										myui.Text(c, estTxt).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap()
									})
							})

							fmtOpts := exportFormatOptions(tr.ExportFmtAuto, "JPG")
							myui.Row(c.Key("save-opt-fmt-row")).FillWidth().Gap(4).Wrap().Children(func() {
								for _, fo := range fmtOpts {
									fo := fo
									act := strings.EqualFold(sx.formatOverride, fo.ext)
									chip := myui.Box(c.Key("save-fmt-"+fo.ext)).
										Height(24).Padding(0, 8).Center().Shrink(0).
										Radius(RadiusSubControl).
										Cursor(myui.CursorPointer).
										Label("Export Format " + fo.label)
									StyleMattePill(chip, RadiusSubControl, act, chip.Hovered())
									fg := ColorTextSecondary
									weight := 500
									if act {
										fg = ColorTextPrimary
										weight = 600
									}
									chip.Children(func() {
										myui.Text(c, fo.label).FontSize(10.5).FontWeight(weight).TextColor(fg).NoWrap()
									})
									if chip.Clicked() {
										sx.formatOverride = fo.ext
									}
								}
							})

							// WebP quality 100 selects lossless encoding.
							if isLossyExportExt(targetExt) {
								qf := float64(sx.qualityOverride)
								myui.Row(c.Key("save-opt-qual-row")).FillWidth().Height(24).Gap(8).AlignItems(myui.Center).Children(func() {
									myui.Text(c, tr.BatchConvertQualityLbl).FontSize(11).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
									sl := myui.SliderBase(c.Key("save-opt-qual-slider"), &qf, 60, 100).
										Grow(1).Height(18).Padding(0, 6).Cursor(myui.CursorPointer).Label(tr.BatchConvertQualityLbl)
									hot := sl.Hovered() || sl.Pressed()
									sl.Draw(func(p *myui.Painter, r myui.Rect) {
										midY := r.Y + r.H/2
										pad := float32(6)
										tw := max(r.W-2*pad, 1)
										tx := r.X + pad
										p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
										t := clamp01F32(float32((qf - 60.0) / 40.0))
										kx := tx + t*tw
										p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
										drawFluentSliderThumb(p, kx, midY, 5.4, hot, sl.Pressed())
									})
									nq := int(math.Round(clampF64(qf, 60, 100)))
									if nq != sx.qualityOverride {
										sx.qualityOverride = nq
									}
									qualityText := fmt.Sprintf("%d%%", sx.qualityOverride)
									if targetExt == ".webp" && sx.qualityOverride == 100 {
										qualityText = tr.WebPLossless
									}
									myui.Text(c, qualityText).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
								})
							}
						})

						stripRow := myui.Row(c.Key("save-opt-strip-exif")).
							FillWidth().Padding(2, 0).Gap(10).AlignItems(myui.Center).
							Cursor(myui.CursorPointer).
							Label(tr.SaveStripEXIFLabel)
						stripRow.Children(func() {
							cb := myui.Box(c).Size(15, 15).Center().Radius(4).Shrink(0)
							if a.saveStripEXIF {
								cb.Background(ColorAccentCyan)
							} else {
								cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
							}
							cb.Children(func() {
								if a.saveStripEXIF {
									myui.Icon(c, IconCheck).Size(10.5, 10.5).TextColor(ColorAccentText)
								}
							})
							myui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								myui.Text(c, tr.SaveStripEXIFLabel).FontSize(12).FontWeight(500).TextColor(ColorTextPrimary)
								myui.Text(c, tr.SaveStripEXIFHint).FontSize(11).TextColor(ColorTextMuted)
							})
						})
						if stripRow.Clicked() {
							a.saveStripEXIF = !a.saveStripEXIF
						}

						// Collapsible lightweight Frame & Watermark section
						myui.Box(c).FillWidth().Height(1).Background(ColorHairline)
						fwMod := sx.frameStyle != editor.FrameNone || (sx.watermarkEnabled && strings.TrimSpace(sx.watermarkText) != "")
						fwHdr := myui.Row(c.Key("save-fw-toggle")).
							FillWidth().Height(24).Padding(0, 2).Gap(6).AlignItems(myui.Center).
							Radius(RadiusSubControl).
							Cursor(myui.CursorPointer).
							Label(tr.FrameWatermarkHeading)
						if fwHdr.Hovered() {
							fwHdr.Background(ColorChromeHoverBg)
						}
						fwHdr.Children(func() {
							chev := IconChevronRight
							if sx.frameWatermarkExpanded {
								chev = IconChevronDown
							}
							myui.Icon(c, chev).Size(10.5, 10.5).TextColor(ColorTextMuted).Shrink(0)
							myui.Text(c, tr.FrameWatermarkHeading).FontSize(11.5).FontWeight(600).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
							if fwMod {
								myui.Box(c).Size(5, 5).Radius(2.5).Background(ColorAccentCyan).Shrink(0)
							}
							myui.Spacer(c)
						})
						if fwHdr.Clicked() {
							sx.frameWatermarkExpanded = !sx.frameWatermarkExpanded
						}

						if sx.frameWatermarkExpanded {
							myui.Column(c.Key("save-fw-body")).FillWidth().Shrink(0).Padding(4, 2, 2, 2).Gap(8).Children(func() {
								// Photo frame style pills
								frameOpts := []struct {
									style editor.PhotoFrameStyle
									key   string
									label string
								}{
									{editor.FrameNone, "none", tr.GridNone},
									{editor.FrameWhite, "white", tr.FrameStyleWhite},
									{editor.FrameDarkroom, "darkroom", tr.FrameStyleDarkroom},
									{editor.FramePolaroid, "polaroid", tr.FrameStyleMinimal},
								}
								fTrack := myui.Row(c.Key("save-frame-style-bar")).FillWidth().Shrink(0).Padding(2).Gap(2)
								StyleSegmentedTrack(fTrack, RadiusControl)
								fTrack.Children(func() {
									for _, opt := range frameOpts {
										opt := opt
										act := sx.frameStyle == opt.style
										b := myui.Box(c.Key("save-frame-" + opt.key)).Grow(1).Height(24).Center().
											Cursor(myui.CursorPointer).Label("Frame " + opt.label)
										StyleMattePill(b, RadiusSubControl, act, b.Hovered())
										fg := ColorTextSecondary
										if act {
											fg = ColorTextPrimary
										}
										b.Children(func() {
											myui.Text(c, opt.label).FontSize(10.5).FontWeight(500).TextColor(fg).NoWrap()
										})
										if b.Clicked() {
											sx.frameStyle = opt.style
										}
									}
								})

								if sx.frameStyle != editor.FrameNone {
									exifRow := myui.Row(c.Key("save-frame-exif-toggle")).
										FillWidth().Height(24).Shrink(0).Gap(8).AlignItems(myui.Center).
										Cursor(myui.CursorPointer).Label(tr.FrameExifToggle)
									exifRow.Children(func() {
										cb := myui.Box(c).Size(14, 14).Center().Radius(3.5).Shrink(0)
										if sx.frameShowEXIF {
											cb.Background(ColorAccentCyan)
										} else {
											cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
										}
										cb.Children(func() {
											if sx.frameShowEXIF {
												myui.Icon(c, IconCheck).Size(9.5, 9.5).TextColor(ColorAccentText)
											}
										})
										myui.Text(c, tr.FrameExifToggle).FontSize(11).TextColor(ColorTextSecondary).NoWrap()
									})
									if exifRow.Clicked() {
										sx.frameShowEXIF = !sx.frameShowEXIF
									}
								}

								// Corner text watermark toggle + controls
								wmRow := myui.Row(c.Key("save-wm-toggle")).
									FillWidth().Height(24).Shrink(0).Gap(8).AlignItems(myui.Center).
									Cursor(myui.CursorPointer).Label(tr.WatermarkToggle)
								wmRow.Children(func() {
									cb := myui.Box(c).Size(14, 14).Center().Radius(3.5).Shrink(0)
									if sx.watermarkEnabled {
										cb.Background(ColorAccentCyan)
									} else {
										cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
									}
									cb.Children(func() {
										if sx.watermarkEnabled {
											myui.Icon(c, IconCheck).Size(9.5, 9.5).TextColor(ColorAccentText)
										}
									})
									myui.Text(c, tr.WatermarkToggle).FontSize(11.5).FontWeight(500).TextColor(ColorTextPrimary).NoWrap()
								})
								if wmRow.Clicked() {
									sx.watermarkEnabled = !sx.watermarkEnabled
								}

								if sx.watermarkEnabled {
									inpWrap := myui.Row(c.Key("save-wm-text-wrap")).
										FillWidth().Height(28).Padding(0, 8).AlignItems(myui.Center).
										Radius(RadiusSubControl).Background(ColorMatteTrackBg).Border(1, ColorMatteBorder)
									inpWrap.Children(func() {
										inp := myui.TextInputBase(c.Key("save-wm-text-input"), &sx.watermarkText).
											Grow(1).MinWidth(0).Padding(0).FontSize(11.5).
											Background(myui.Transparent).Border(0, myui.Transparent).
											FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
											Placeholder(tr.WatermarkPlaceholder).
											Label(tr.WatermarkPlaceholder)
										if inp.Focused() {
											inpWrap.Border(1, ColorAccentBorder)
										}
									})

									corners := []struct {
										pos   editor.WatermarkCorner
										key   string
										label string
									}{
										{editor.WatermarkBottomRight, "br", tr.WatermarkPosBR},
										{editor.WatermarkBottomLeft, "bl", tr.WatermarkPosBL},
										{editor.WatermarkTopRight, "tr", tr.WatermarkPosTR},
										{editor.WatermarkTopLeft, "tl", tr.WatermarkPosTL},
									}
									myui.Row(c.Key("save-wm-corner-row")).FillWidth().Gap(4).AlignItems(myui.Center).Children(func() {
										myui.Text(c, tr.WatermarkPosition).FontSize(10.5).TextColor(ColorTextMuted).NoWrap().Shrink(0)
										for _, co := range corners {
											co := co
											act := sx.watermarkCorner == co.pos
											cb := myui.Box(c.Key("save-wm-pos-" + co.key)).
												Grow(1).Height(22).Center().Cursor(myui.CursorPointer).Label(co.label)
											StyleMattePill(cb, RadiusSubControl, act, cb.Hovered())
											fg := ColorTextSecondary
											if act {
												fg = ColorTextPrimary
											}
											cb.Children(func() {
												myui.Text(c, co.label).FontSize(10).TextColor(fg).NoWrap()
											})
											if cb.Clicked() {
												sx.watermarkCorner = co.pos
											}
										}
									})

									opPct := clampF64(sx.watermarkOpacity*100.0, 10, 100)
									myui.Row(c.Key("save-wm-op-row")).FillWidth().Height(22).Gap(8).AlignItems(myui.Center).Children(func() {
										myui.Text(c, tr.WatermarkOpacity).FontSize(10.5).TextColor(ColorTextMuted).NoWrap().Shrink(0)
										sl := myui.SliderBase(c.Key("save-wm-op-sl"), &opPct, 10, 100).
											Grow(1).Height(16).Padding(0, 5).Cursor(myui.CursorPointer).Label(tr.WatermarkOpacity)
										hot := sl.Hovered() || sl.Pressed()
										sl.Draw(func(p *myui.Painter, r myui.Rect) {
											midY := r.Y + r.H/2
											pad := float32(5)
											tw := max(r.W-2*pad, 1)
											tx := r.X + pad
											p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: tw, H: 3.0}, ColorSliderTrack, 1.5)
											t := clamp01F32(float32((opPct - 10.0) / 90.0))
											kx := tx + t*tw
											p.Fill(myui.Rect{X: tx, Y: midY - 1.5, W: kx - tx, H: 3.0}, ColorAccentCyan, 1.5)
											drawFluentSliderThumb(p, kx, midY, 5.0, hot, sl.Pressed())
										})
										sx.watermarkOpacity = clampF64(opPct/100.0, 0.10, 1.0)
										myui.Text(c, fmt.Sprintf("%d%%", int(math.Round(opPct)))).FontSize(10.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorAccentBright).NoWrap().Shrink(0)
									})
								}
							})
						}

						if !canOverwrite && !sx.exportOptionsOnly && overwriteReason != "" {
							myui.Text(c.Key("save-no-overwrite-hint"), overwriteReason).
								FontSize(11).LineHeight(1.35).TextColor(ColorTextMuted)
						}
					}
					myui.Scroll(c.Key("save-options-scroll")).FillWidth().MaxHeight(max(winH-204, 64)).Clip().Children(func() {
						myui.Column(c).FillWidth().Padding(2, 22, 16, 22).Gap(10).Children(buildOptions)
					})
				}

				// 2. Crisp 1px architectural dialog hairline
				myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)

				// 3. Unified Native Desktop Dialog Footer Strip
				myui.Row(c.Key("save-dialog-footer")).
					FillWidth().Shrink(0).MinHeight(52).Padding(10, 18).Gap(8).Wrap().
					AlignItems(myui.Center).
					Background(ColorSheetFooterBg).
					Children(func() {
						if dirty || a.savePrompt != savePromptSidebar {
							if studioDialogBtn(c, "save-opt-discard", tr.DontSaveBtn, "", dialogBtnDanger).Clicked() {
								a.discardAndFinish(c)
								return
							}
						}

						if dirty && a.canKeepDraft() && a.savePrompt != savePromptSidebar {
							if studioDialogBtn(c, "save-keep-draft", tr.DraftSaved, "", dialogBtnGhost).Clicked() {
								a.keepDraftAndFinish()
								return
							}
						}
						myui.Spacer(c)

						// Right: Cancel · Overwrite (if supported) · Primary Save As...
						if studioDialogBtn(c, "save-opt-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
							a.dismissSavePrompt()
							return
						}
						if dirty || a.savePrompt == savePromptSidebar {
							if allowOverwriteBtn {
								if studioDialogBtn(c, "save-opt-overwrite", tr.SaveToCurrentBtn, a.scLabel(app.ShortcutSaveOverwrite), dialogBtnSecondary).Clicked() {
									a.saveOverwriteAndFinish(c)
									return
								}
							}
							if studioDialogBtn(c, "save-opt-save-as", tr.SaveAsNewBtn, "Enter", dialogBtnPrimary).Clicked() {
								a.saveAsCopyAndFinish(c)
								return
							}
						}
					})
			})
		})
	})
}

type dialogBtnStyle uint8

const (
	dialogBtnGhost dialogBtnStyle = iota
	dialogBtnSecondary
	dialogBtnPrimary
	dialogBtnDanger
)

func studioDialogBtn(c *myui.Context, key, label, tip string, style dialogBtnStyle) myui.Element {
	btn := myui.Row(c.Key(key)).
		Height(30).Padding(0, 13).Gap(6).
		AlignItems(myui.Center).Justify(myui.Center).
		Radius(RadiusControl).Shrink(0).
		Transition(myui.ElementTransition{Duration: 95 * time.Millisecond, Colors: true}).
		Cursor(myui.CursorPointer).
		Label(label)
	if tip != "" {
		btn.Tooltip(label + " (" + tip + ")")
	}
	hov := btn.Hovered()
	fg := ColorTextPrimary
	weight := 500
	switch style {
	case dialogBtnPrimary:
		weight = 600
		fg = ColorAccentText
		if btn.Pressed() {
			btn.Background(ColorAccentBtnPressed).Border(1, ColorAccentBtnPressed)
		} else if hov {
			btn.Background(ColorAccentBtnHover).Border(1, ColorAccentBtnHover)
		} else {
			btn.Background(ColorAccentBtnBg).Border(1, ColorAccentBtnBg)
		}
	case dialogBtnDanger:
		fg = ColorDangerText
		if hov {
			btn.Background(ColorDangerSoft).Border(1, ColorDangerBorder)
		} else {
			btn.Background(myui.Transparent).Border(1, myui.Transparent)
		}
	case dialogBtnSecondary:
		if hov {
			btn.Background(ColorControlHoverBg).Border(1, ColorControlHoverBorder)
		} else {
			btn.Background(ColorControlFillBg).Border(1, ColorControlBorder)
		}
	default: // dialogBtnGhost
		fg = ColorTextSecondary
		if hov {
			fg = ColorTextPrimary
			btn.Background(ColorChromeHoverBg).Border(1, ColorControlBorder)
		} else {
			btn.Background(myui.Transparent).Border(1, myui.Transparent)
		}
	}
	btn.Children(func() {
		myui.Text(c, label).FontSize(12).FontWeight(weight).TextColor(fg).NoWrap().Shrink(0)
	})
	return btn
}

// isEditingMode reports whether Quick Edit or Annotate workspace is currently active.
func (a *AppUI) isEditingMode() bool {
	return a.State.Mode == app.ModeQuickEdit || a.State.Mode == app.ModeAnnotate
}
