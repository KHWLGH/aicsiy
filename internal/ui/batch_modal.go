package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/decoder"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// batchModalMode selects which lightweight gallery batch dialog is shown.
type batchModalMode uint8

const (
	batchModeNone batchModalMode = iota
	batchModeRename
	batchModeConvert
	batchModeTrash
)

// batchConvertQualities lists the lossy quality presets offered by the batch transcoder.
var batchConvertQualities = []int{70, 80, 90, 95, 100}

// batchConvertRun tracks one asynchronous batch transcode (progress + cancellation).
type batchConvertRun struct {
	cancel   context.CancelFunc
	total    int
	done     atomic.Int32
	finished atomic.Bool
	summary  string
	results  []batchResult
	scroll   myui.ScrollState
}

type batchResult struct {
	source string
	output string
	err    error
}

// batchModalState holds the batch rename / transcode / trash dialog state.
type batchModalState struct {
	mode          batchModalMode
	paths         []string
	allPaths      []string
	visiblePaths  []string
	includeHidden bool
	preview       renamePreview
	previewScroll myui.ScrollState

	renamePattern string
	renameStart   string
	renameErr     string

	convFormat   string
	convQuality  int
	convOutDir   string
	convLongEdge string
	convStrip    bool
	firstOnly    bool
	convRecipe   bool

	runMu sync.Mutex
	run   *batchConvertRun
}

func (s *batchModalState) currentRun() *batchConvertRun {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	return s.run
}

func (s *batchModalState) setRun(r *batchConvertRun) {
	s.runMu.Lock()
	s.run = r
	s.runMu.Unlock()
}

// cancelRunning aborts an in-flight batch transcode (no-op when idle).
func (s *batchModalState) cancelRunning() {
	if r := s.currentRun(); r != nil && r.cancel != nil && !r.finished.Load() {
		r.cancel()
	}
}

func batchEditablePaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p != "" && !archive.IsVirtualPath(p) {
			out = append(out, p)
		}
	}
	return out
}

func (a *AppUI) visibleBatchPaths(paths []string) []string {
	pl := a.State.Playlist
	if !a.State.GalleryOpen || (a.galleryQuery == "" && pl.FilterKind() == app.FilterAll) {
		return paths
	}
	matches := pl.Filter(a.galleryQuery)
	visible := make(map[string]bool, len(matches))
	for _, match := range matches {
		visible[match.Path] = true
	}
	var out []string
	for _, path := range paths {
		if visible[path] {
			out = append(out, path)
		}
	}
	return out
}

func (a *AppUI) setBatchScope(paths []string) {
	s := &a.w2b().batch
	s.resetPreview()
	s.allPaths = paths
	s.visiblePaths = a.visibleBatchPaths(paths)
	s.paths = s.visiblePaths
	s.includeHidden = false
}

func (a *AppUI) batchScopeRow(c *myui.Context, enabled bool) {
	s := &a.w2b().batch
	hidden := len(s.allPaths) - len(s.visiblePaths)
	if hidden <= 0 {
		return
	}
	label := fmt.Sprintf(a.tr().BatchIncludeHiddenFmt, hidden)
	if batchCheckRow(c, "batch-include-hidden", label, s.includeHidden, enabled).Clicked() && enabled {
		s.includeHidden = !s.includeHidden
		s.paths = s.visiblePaths
		if s.includeHidden {
			s.paths = s.allPaths
		}
		s.resetPreview()
	}
}

// batchModalOpen reports whether a batch dialog (rename / transcode / trash) is visible.
func (a *AppUI) batchModalOpen() bool {
	return a.w2b().batch.mode != batchModeNone
}

func (a *AppUI) closeBatchModal() {
	s := &a.w2b().batch
	if r := s.currentRun(); r != nil && !r.finished.Load() {
		r.cancel()
		return
	}
	s.mode = batchModeNone
	s.resetPreview()
	s.paths, s.allPaths, s.visiblePaths = nil, nil, nil
	s.renameErr = ""
	s.setRun(nil)
}

// openBatchRename opens the prefix + start-number batch rename dialog with live conflict preview.
func (a *AppUI) openBatchRename(paths []string) bool {
	if a.State.Playlist.IsArchive() {
		a.pushToast(a.tr().ToastArchiveReadOnly)
		return false
	}
	targets := batchEditablePaths(paths)
	if len(targets) == 0 {
		return false
	}
	s := &a.w2b().batch
	s.mode = batchModeRename
	a.setBatchScope(targets)
	if s.renamePattern == "" {
		s.renamePattern = defaultBatchRenamePrefix(targets[0])
	}
	if s.renameStart == "" {
		s.renameStart = "1"
	}
	s.renameErr = ""
	a.dismissTransientPopovers()
	return true
}

func defaultBatchRenamePrefix(path string) string {
	dir := filepath.Base(filepath.Dir(path))
	if dir == "" || dir == "." || dir == string(filepath.Separator) || strings.HasSuffix(dir, ":") || strings.HasSuffix(dir, `:\`) {
		return "image_"
	}
	return sanitizeExportFileName(dir) + "_"
}

// openBatchConvert opens the batch transcode / resize / recipe dialog.
func (a *AppUI) openBatchConvert(paths []string) bool {
	targets := make([]string, 0, len(paths))
	for _, p := range paths {
		if p != "" {
			targets = append(targets, p)
		}
	}
	if len(targets) == 0 {
		return false
	}
	s := &a.w2b().batch
	if r := s.currentRun(); r != nil && !r.finished.Load() {
		s.mode = batchModeConvert
		return true
	}
	s.mode = batchModeConvert
	a.setBatchScope(targets)
	s.setRun(nil)
	if s.convFormat == "" {
		s.convFormat = a.State.Settings.ExportFormat
		if s.convFormat == "" || s.convFormat == "auto" {
			s.convFormat = ".jpg"
		}
	}
	if s.convQuality == 0 {
		q := a.State.Settings.JPEGQuality
		if q < 60 || q > 100 {
			q = 92
		}
		s.convQuality = q
	}
	if s.convOutDir == "" {
		base := archive.ContainerPath(targets[0])
		s.convOutDir = filepath.Join(filepath.Dir(base), "aicsiy-export")
	}
	s.firstOnly = false
	s.convStrip = !a.State.Settings.PreserveMetadata
	s.convRecipe = s.convRecipe && a.hasCopiedRecipe
	a.dismissTransientPopovers()
	return true
}

// openBatchTrash asks to confirm (when Settings.ConfirmDelete) and moves the selection to the Recycle Bin.
func (a *AppUI) openBatchTrash(paths []string) bool {
	if a.State.Playlist.IsArchive() {
		a.pushToast(a.tr().ToastArchiveReadOnly)
		return false
	}
	targets := batchEditablePaths(paths)
	if len(targets) == 0 {
		return false
	}
	s := &a.w2b().batch
	a.setBatchScope(targets)
	if !a.State.Settings.ConfirmDelete && len(s.visiblePaths) == len(targets) {
		a.trashBatchPaths(targets)
		return true
	}
	s.mode = batchModeTrash
	a.dismissTransientPopovers()
	return true
}

func (a *AppUI) forgetPathCaches(p string) {
	if a.thumbStore != nil {
		a.thumbStore.Invalidate(p)
	}
	if a.metaStore != nil {
		a.metaStore.Invalidate(p)
	}
	a.invalidateThumbAlpha(p)
	a.invalidateEXIFExtra(p)
}

// trashBatchPaths moves paths to the Recycle Bin (asynchronously on desktop hosts) and prunes the playlist.
func (a *AppUI) trashBatchPaths(paths []string) {
	st := a.State
	host := st.Host
	if host == nil || len(paths) == 0 {
		return
	}
	tr := a.tr()
	if st.Watcher != nil {
		for _, p := range paths {
			st.Watcher.SuppressPath(p, 3*time.Second)
		}
		st.Watcher.MarkDirSynced(3 * time.Second)
	}
	finish := func(ok []string, errs []error) {
		for _, p := range ok {
			a.forgetPathCaches(p)
			a.gallerySetSelected(p, false)
			if st.Playlist.IndexOf(p) >= 0 {
				st.RemovePathFromPlaylist(p)
			}
		}
		if len(ok) > 0 {
			a.pushToast(fmt.Sprintf(tr.ToastBatchTrashedFmt, len(ok)))
		}
		if err := errors.Join(errs...); err != nil {
			a.pushToastError(tr.ToastTrashFailed + err.Error())
		}
	}
	run := func() ([]string, []error) {
		var ok []string
		var errs []error
		for _, p := range paths {
			if err := host.TrashFile(p); err != nil {
				errs = append(errs, err)
				continue
			}
			ok = append(ok, p)
		}
		return ok, errs
	}
	if a.shellExtras() == nil {
		finish(run())
		return
	}
	go func() {
		ok, errs := run()
		host.Update(func() { finish(ok, errs) })
	}()
}

// handleBatchModalKey routes keys while a batch dialog is open (Esc closes / cancels, Enter confirms trash).
func (a *AppUI) handleBatchModalKey(key myui.Key, mod myui.Modifiers) bool {
	if !a.batchModalOpen() {
		return false
	}
	s := &a.w2b().batch
	switch key {
	case myui.KeyEscape:
		a.closeBatchModal()
		return true
	case myui.KeyEnter:
		if mod == 0 {
			switch s.mode {
			case batchModeTrash:
				if len(s.paths) == 0 {
					return true
				}
				paths := s.paths
				a.closeBatchModal()
				a.trashBatchPaths(paths)
				return true
			case batchModeRename:
				a.applyBatchRename()
				return true
			}
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Batch rename planning & atomic execution
// ---------------------------------------------------------------------------

// batchRenameItem is one planned rename with an optional conflict reason.
type batchRenameItem struct {
	Src      string
	Dst      string
	Conflict string
}

const (
	batchConflictInvalid   = "invalid"
	batchConflictDuplicate = "duplicate"
	batchConflictExists    = "exists"
)

// expandBatchRenamePattern builds a new stem. Plain text is a prefix followed by the zero-padded
// sequence number; templates support {name}, {n}, {n:03} and {date} (file modification date).
func expandBatchRenamePattern(pattern, src string, n, width int, date time.Time) string {
	ext := filepath.Ext(src)
	stem := strings.TrimSuffix(filepath.Base(src), ext)
	if !strings.Contains(pattern, "{") {
		return pattern + fmt.Sprintf("%0*d", width, n)
	}
	var b strings.Builder
	for i := 0; i < len(pattern); {
		if pattern[i] != '{' {
			b.WriteByte(pattern[i])
			i++
			continue
		}
		end := strings.IndexByte(pattern[i:], '}')
		if end < 0 {
			b.WriteString(pattern[i:])
			break
		}
		tok := pattern[i+1 : i+end]
		switch {
		case tok == "name":
			b.WriteString(stem)
		case tok == "n":
			b.WriteString(strconv.Itoa(n))
		case strings.HasPrefix(tok, "n:"):
			w, err := strconv.Atoi(strings.TrimLeft(tok[2:], "0"))
			if err != nil || w <= 0 {
				w = len(tok[2:])
			}
			b.WriteString(fmt.Sprintf("%0*d", min(w, 12), n))
		case tok == "date":
			if date.IsZero() {
				date = time.Now()
			}
			b.WriteString(date.Format("20060102"))
		default:
			b.WriteString(pattern[i : i+end+1])
		}
		i += end + 1
	}
	return b.String()
}

// planBatchRename computes the rename plan with live conflict detection (invalid names,
// duplicates inside the batch, and existing files that are not themselves being renamed).
func planBatchRename(paths []string, pattern string, start int) []batchRenameItem {
	return planBatchRenameContext(context.Background(), paths, pattern, start)
}

func planBatchRenameContext(ctx context.Context, paths []string, pattern string, start int) []batchRenameItem {
	if len(paths) == 0 {
		return nil
	}
	width := max(len(strconv.Itoa(start+len(paths)-1)), 2)
	srcKeys := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		srcKeys[platform.PathKey(p)] = struct{}{}
	}
	plan := make([]batchRenameItem, len(paths))
	seen := make(map[string]int, len(paths))
	for i, src := range paths {
		if ctx.Err() != nil {
			return nil
		}
		var mod time.Time
		if strings.Contains(pattern, "{date}") {
			if info, err := os.Stat(src); err == nil {
				mod = info.ModTime()
			}
		}
		stem := strings.TrimSpace(expandBatchRenamePattern(pattern, src, start+i, width, mod))
		it := batchRenameItem{Src: src}
		stemClean := strings.TrimRight(stem, ". ")
		if stemClean == "" || strings.ContainsAny(stem, `/\:*?"<>|`) || stemClean != stem {
			it.Conflict = batchConflictInvalid
			it.Dst = filepath.Join(filepath.Dir(src), stem+filepath.Ext(src))
			plan[i] = it
			continue
		}
		it.Dst = filepath.Join(filepath.Dir(src), stem+filepath.Ext(src))
		key := platform.PathKey(it.Dst)
		if j, dup := seen[key]; dup {
			it.Conflict = batchConflictDuplicate
			if plan[j].Conflict == "" {
				plan[j].Conflict = batchConflictDuplicate
			}
		} else {
			seen[key] = i
			if _, isSrc := srcKeys[key]; !isSrc {
				if _, err := os.Lstat(it.Dst); err == nil {
					it.Conflict = batchConflictExists
				}
			}
		}
		plan[i] = it
	}
	return plan
}

func batchRenameConflicts(plan []batchRenameItem) int {
	n := 0
	for _, it := range plan {
		if it.Conflict != "" {
			n++
		}
	}
	return n
}

// executeBatchRename performs a two-phase atomic rename (src → temp → dst) so chains and swaps
// inside the batch never collide; any failure rolls every file back to its original name.
func executeBatchRename(plan []batchRenameItem) ([]batchRenameItem, error) {
	if batchRenameConflicts(plan) > 0 {
		return nil, errors.New("batch rename plan has conflicts")
	}
	work := make([]batchRenameItem, 0, len(plan))
	for _, it := range plan {
		if it.Src != it.Dst {
			work = append(work, it)
		}
	}
	if len(work) == 0 {
		return nil, nil
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	tmps := make([]string, len(work))
	for i, it := range work {
		tmps[i] = filepath.Join(filepath.Dir(it.Src), fmt.Sprintf(".aicsiy-ren-%s-%d.tmp", stamp, i))
	}
	// Use exclusive moves both ways. A concurrent file creation must never be
	// overwritten by a commit or by its rollback.
	rollback := func(cause error, staged, committed int) error {
		errs := []error{cause}
		for i := committed - 1; i >= 0; i-- {
			if err := platform.MoveNewFile(work[i].Dst, tmps[i]); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", work[i].Dst, err))
				tmps[i] = ""
			}
		}
		for i := staged - 1; i >= 0; i-- {
			if tmps[i] == "" {
				continue
			}
			if err := platform.MoveNewFile(tmps[i], work[i].Src); err != nil {
				errs = append(errs, fmt.Errorf("%s → %s: %w", tmps[i], work[i].Src, err))
			}
		}
		return errors.Join(errs...)
	}
	// Phase 1: src → temp
	for i, it := range work {
		if err := platform.MoveNewFile(it.Src, tmps[i]); err != nil {
			return nil, rollback(fmt.Errorf("%s: %w", it.Src, err), i, 0)
		}
	}
	// Phase 2: temp → dst
	for i, it := range work {
		if err := platform.MoveNewFile(tmps[i], it.Dst); err != nil {
			return nil, rollback(fmt.Errorf("%s: %w", it.Dst, err), len(work), i)
		}
	}
	return work, nil
}

func (a *AppUI) batchRenameStart() int {
	n, err := strconv.Atoi(strings.TrimSpace(a.w2b().batch.renameStart))
	if err != nil || n < 0 {
		return 1
	}
	return n
}

type renamePreview struct {
	pattern string
	start   int
	plan    []batchRenameItem
	cancel  context.CancelFunc
	ready   chan []batchRenameItem
}

func (s *batchModalState) resetPreview() {
	if s.preview.cancel != nil {
		s.preview.cancel()
	}
	s.preview = renamePreview{}
	s.previewScroll = myui.ScrollState{}
}

func (a *AppUI) previewRename() []batchRenameItem {
	s := &a.w2b().batch
	pattern, start := s.renamePattern, a.batchRenameStart()
	p := &s.preview
	if p.pattern != pattern || p.start != start {
		s.resetPreview()
		p.pattern, p.start = pattern, start
		if len(s.paths) <= 64 {
			p.plan = planBatchRename(s.paths, pattern, start)
		} else {
			ctx, cancel := context.WithCancel(context.Background())
			ready := make(chan []batchRenameItem, 1)
			p.cancel, p.ready = cancel, ready
			paths, host := s.paths, a.State.Host
			go func() {
				select {
				case <-ctx.Done():
					return
				case <-time.After(60 * time.Millisecond):
				}
				ready <- planBatchRenameContext(ctx, paths, pattern, start)
				if ctx.Err() == nil && host != nil {
					host.Update(func() {})
				}
			}()
		}
	}
	select {
	case p.plan = <-p.ready:
		p.ready = nil
	default:
	}
	return p.plan
}

// Recheck the filesystem on apply even if the preview is cached.
func (a *AppUI) batchRenamePlan() []batchRenameItem {
	s := &a.w2b().batch
	return planBatchRename(s.paths, s.renamePattern, a.batchRenameStart())
}

// applyBatchRename executes the planned rename and re-keys playlist, cache, thumbnails and selection.
func (a *AppUI) applyBatchRename() bool {
	st := a.State
	tr := a.tr()
	s := &a.w2b().batch
	if s.mode != batchModeRename || a.saveInFlight.Load() {
		return false
	}
	plan := a.batchRenamePlan()
	if n := batchRenameConflicts(plan); n > 0 || len(plan) == 0 {
		s.resetPreview()
		s.renameErr = fmt.Sprintf(tr.ToastBatchRenameFailFmt, strconv.Itoa(n))
		return false
	}
	if st.Watcher != nil {
		for _, it := range plan {
			st.Watcher.SuppressPath(it.Src, 3*time.Second)
			st.Watcher.SuppressPath(it.Dst, 3*time.Second)
		}
	}
	st.StopGalleryScan()
	a.thumbStore.CancelOutside(nil)
	a.galleryCancelKey.valid = false
	done, err := executeBatchRename(plan)
	if err != nil {
		s.resetPreview()
		s.renameErr = err.Error()
		a.pushToastError(fmt.Sprintf(tr.ToastBatchRenameFailFmt, err.Error()))
		return false
	}
	mapping := make(map[string]string, len(done))
	selected := a.gallerySelectionPaths()
	for _, it := range done {
		mapping[platform.PathKey(it.Src)] = it.Dst
		a.forgetPathCaches(it.Src)
		a.forgetPathCaches(it.Dst)
	}
	st.ApplyBatchRename(mapping)
	a.galleryClearSelection()
	for _, path := range selected {
		if dst, ok := mapping[platform.PathKey(path)]; ok {
			path = dst
		}
		a.gallerySetSelected(path, true)
	}
	if st.Watcher != nil {
		st.Watcher.MarkDirSynced(3 * time.Second)
	}
	a.pushToast(fmt.Sprintf(tr.ToastBatchRenamedFmt, len(done)))
	a.closeBatchModal()
	return true
}

// ---------------------------------------------------------------------------
// Batch transcode / resize / recipe
// ---------------------------------------------------------------------------

// batchConvertJob is an immutable batch transcode specification.
type batchConvertJob struct {
	Paths     []string
	OutDir    string
	Ext       string
	Quality   int
	LongEdge  int
	StripMeta bool
	FirstOnly bool
	Recipe    *editor.Recipe
}

// Each generated name is claimed by an exclusive commit, including across windows.
func saveUniqueOutput(ctx context.Context, dir, name string, data []byte) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for seq := 0; ; seq++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		candidate := name
		if seq > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, seq, ext)
		}
		path := filepath.Join(dir, candidate)
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		err := editor.SaveNewAtomic(ctx, path, data)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, nil
	}
}

// convertBatchItem decodes, optionally grades / downsizes, encodes and writes one file.
func convertBatchItem(ctx context.Context, job batchConvertJob, src string) (string, error) {
	img, archiveData, err := decoder.DecodeBatchSource(ctx, src, job.FirstOnly)
	if err != nil {
		return "", err
	}
	if job.Recipe != nil {
		img = editor.RenderOutput(img, *job.Recipe, 0, nil)
	}
	if job.LongEdge > 0 && img != nil {
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		if long := max(w, h); long > job.LongEdge {
			scale := float64(job.LongEdge) / float64(long)
			rec := editor.NewRecipe()
			rec.ResizeW = max(int(float64(w)*scale+0.5), 1)
			rec.ResizeH = max(int(float64(h)*scale+0.5), 1)
			img = editor.RenderOutput(img, rec, 0, nil)
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	opts := editor.ExportOptions{
		Quality:          job.Quality,
		PreserveMetadata: !job.StripMeta,
		StripEXIF:        job.StripMeta,
		StripThumbnail:   true,
		SourcePath:       src,
	}
	if archiveData != nil {
		opts.Metadata = editor.ExtractMetadata(archiveData)
		opts.SourcePath = ""
	}
	data, err := editor.EncodeWithOptions(img, job.Ext, opts)
	if err != nil {
		return "", err
	}
	name := sanitizeExportFileName(archive.DisplayName(src))
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	return saveUniqueOutput(ctx, job.OutDir, stem+job.Ext, data)
}

// runBatchConvert transcodes every job path sequentially, honoring ctx cancellation and
// reporting progress after each file. It returns the written outputs and per-file errors.
func runBatchConvert(ctx context.Context, job batchConvertJob, progress func(done int, output string, err error)) ([]string, []error) {
	if err := os.MkdirAll(job.OutDir, 0o755); err != nil {
		return nil, []error{err}
	}
	var written []string
	var errs []error
	for i, p := range job.Paths {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		out, err := convertBatchItem(ctx, job, p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", archive.DisplayName(p), err))
		} else {
			written = append(written, out)
		}
		if progress != nil {
			progress(i+1, out, err)
		}
	}
	return written, errs
}

func parseLongEdge(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return 0
	}
	return min(n, 32768)
}

// batchConvertJobFromState snapshots the dialog into an immutable job.
func (a *AppUI) batchConvertJobFromState() batchConvertJob {
	s := &a.w2b().batch
	job := batchConvertJob{
		Paths:     append([]string(nil), s.paths...),
		OutDir:    s.convOutDir,
		Ext:       s.convFormat,
		Quality:   s.convQuality,
		LongEdge:  parseLongEdge(s.convLongEdge),
		StripMeta: s.convStrip,
		FirstOnly: s.firstOnly,
	}
	if s.convRecipe && a.hasCopiedRecipe {
		rec := editor.NewRecipe()
		rec.CopyColorGradeFrom(a.copiedRecipe)
		job.Recipe = &rec
	}
	return job
}

// startBatchConvert launches the asynchronous transcode with progress and cancel support
// (runs synchronously on headless hosts without ShellExtras for deterministic tests).
func (a *AppUI) startBatchConvert() bool {
	s := &a.w2b().batch
	if s.mode != batchModeConvert || len(s.paths) == 0 || strings.TrimSpace(s.convOutDir) == "" {
		return false
	}
	if r := s.currentRun(); r != nil && !r.finished.Load() {
		return false
	}
	job := a.batchConvertJobFromState()
	ctx, cancel := context.WithCancel(context.Background())
	run := &batchConvertRun{cancel: cancel, total: len(job.Paths)}
	s.setRun(run)
	tr := a.tr()
	host := a.State.Host
	results := make([]batchResult, len(job.Paths))
	for i, path := range job.Paths {
		results[i].source = path
	}
	progress := func(done int, output string, err error) {
		results[done-1].output, results[done-1].err = output, err
		run.done.Store(int32(done))
		if host != nil && a.shellExtras() != nil {
			host.Update(func() {})
		}
	}
	finish := func(written []string, errs []error) {
		run.finished.Store(true)
		cancel()
		if s.currentRun() != run {
			return
		}
		if len(written) > 0 {
			a.pushToast(fmt.Sprintf(tr.ToastBatchConvertedFmt, len(written)))
		}
		if len(errs) == 0 {
			a.closeBatchModal()
			return
		}
		run.results = results
		s.paths = nil
		failed := 0
		for _, result := range results {
			if result.output != "" {
				continue
			}
			s.paths = append(s.paths, result.source)
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				failed++
			}
		}
		s.allPaths, s.visiblePaths = s.paths, s.paths
		run.summary = fmt.Sprintf(tr.BatchResultFmt, len(written), failed, len(s.paths)-failed)
		for _, err := range errs {
			if errors.Is(err, context.Canceled) {
				continue
			}
			msg := err.Error()
			if errors.Is(err, decoder.ErrSequence) {
				msg = strings.Replace(msg, decoder.ErrSequence.Error(), tr.BatchSkipSequences, 1)
			}
			a.pushToastError(fmt.Sprintf(tr.ToastBatchConvertFailFmt, msg))
			break
		}
	}
	if host == nil || a.shellExtras() == nil {
		finish(runBatchConvert(ctx, job, progress))
		return true
	}
	a.saveWG.Add(1)
	go func() {
		defer a.saveWG.Done()
		written, errs := runBatchConvert(ctx, job, progress)
		host.Update(func() { finish(written, errs) })
	}()
	return true
}

func (a *AppUI) buildBatchResults(c *myui.Context, run *batchConvertRun) {
	tr := a.tr()
	myui.Text(c, run.summary).FontSize(12).TextColor(ColorTextPrimary)
	const stride = 22
	list := myui.Scroll(c.Key("batch-results")).FillWidth().MaxHeight(154).Clip()
	list.TrackScroll(&run.scroll)
	list.Children(func() {
		myui.Column(c).FillWidth().Children(func() {
			start := min(max(int(run.scroll.Y)/stride-2, 0), max(len(run.results)-9, 0))
			end := min(start+12, len(run.results))
			myui.Box(c).Height(float32(start * stride)).Shrink(0)
			for _, item := range run.results[start:end] {
				detail, color := tr.BatchNotStarted, ColorTextMuted
				switch {
				case item.output != "":
					detail, color = item.output, ColorTextSecondary
				case errors.Is(item.err, context.Canceled):
					detail = tr.BatchCanceled
				case errors.Is(item.err, decoder.ErrSequence):
					detail = tr.BatchSkipSequences
				case item.err != nil:
					detail, color = item.err.Error(), ColorDangerText
				}
				myui.Text(c, archive.DisplayName(item.source)+" → "+detail).
					Height(stride).FillWidth().Shrink(0).FontSize(11).TextColor(color).
					SingleLine().TruncateMiddle().Tooltip(item.source + " → " + detail)
			}
			myui.Box(c).Height(float32((len(run.results) - end) * stride)).Shrink(0)
		})
	})
}

// ---------------------------------------------------------------------------
// Dialog rendering
// ---------------------------------------------------------------------------

// buildBatchModal renders the active batch dialog (call from the root overlay pass).
func (a *AppUI) buildBatchModal(c *myui.Context) {
	s := &a.w2b().batch
	if s.mode == batchModeNone {
		return
	}
	tr := a.tr()
	winW, winH := c.Size()
	title := tr.BatchRenameTitle
	width := float32(560)
	switch s.mode {
	case batchModeConvert:
		title = tr.BatchConvertTitle
		width = 520
	case batchModeTrash:
		title = tr.ConfirmDeleteTitle
		width = 420
	}

	myui.Overlay(c, func() {
		backdrop := myui.Column(c.Key("batch-backdrop")).
			Absolute().Fill().Center().Padding(24).
			Background(ColorModalScrim).
			Modal()
		backdrop.Children(func() {
			panel := myui.Column(c.Key("batch-panel")).
				Width(min(width, max(winW-32, 300))).MaxHeight(max(winH-48, 240)).Clip().
				Transition(myui.ElementTransition{
					Duration: 120 * time.Millisecond,
					Enter:    &myui.Motion{Y: 6},
				}).
				Role(myui.RoleDialog).
				Label(title)
			a.styleAcrylicSheet(panel, RadiusModal)

			if backdrop.OverlayShortcut(0, myui.KeyEscape) {
				a.closeBatchModal()
				return
			}
			running := false
			if r := s.currentRun(); r != nil && !r.finished.Load() {
				running = true
			}
			if !running && panel.PressedOutside() {
				a.closeBatchModal()
				return
			}
			if s.mode == batchModeTrash && len(s.paths) > 0 && backdrop.OverlayShortcut(0, myui.KeyEnter) {
				paths := s.paths
				a.closeBatchModal()
				a.trashBatchPaths(paths)
				return
			}
			if s.mode == batchModeRename && backdrop.OverlayShortcut(0, myui.KeyEnter) {
				a.applyBatchRename()
				return
			}

			panel.Children(func() {
				switch s.mode {
				case batchModeRename:
					a.buildBatchRenameBody(c, title)
				case batchModeConvert:
					a.buildBatchConvertBody(c, title)
				case batchModeTrash:
					a.buildBatchTrashBody(c, title)
				}
			})
		})
	})
}

func batchFieldLabel(c *myui.Context, text string) {
	myui.Text(c, text).FontSize(11.5).FontWeight(500).TextColor(ColorTextSecondary).NoWrap().Shrink(0)
}

func batchTextInput(c *myui.Context, key string, value *string, placeholder, label string, width float32) myui.Element {
	wrap := myui.Row(c.Key(key+"-wrap")).
		Height(30).Padding(0, 9).AlignItems(myui.Center).
		Radius(RadiusInput).Background(ColorMatteTrackBg).Border(1, ColorControlBorder)
	if width > 0 {
		wrap.Width(width).Shrink(0)
	} else {
		wrap.Grow(1).MinWidth(0)
	}
	var inp myui.Element
	wrap.Children(func() {
		inp = myui.TextInputBase(c.Key(key), value).
			Grow(1).MinWidth(0).FontSize(12.5).Padding(0).
			Background(myui.Transparent).Border(0, myui.Transparent).
			FocusRingColor(myui.Transparent).TextColor(ColorTextPrimary).
			Placeholder(placeholder).Label(label)
		if inp.Focused() {
			wrap.Border(1, ColorAccentBorder)
		}
	})
	return inp
}

func batchCheckRow(c *myui.Context, key, label string, checked, enabled bool) myui.Element {
	row := myui.Row(c.Key(key)).FillWidth().Padding(3, 0).Gap(10).AlignItems(myui.Center).Label(label)
	if enabled {
		row.Cursor(myui.CursorPointer)
	} else {
		row.Opacity(0.45)
	}
	row.Children(func() {
		cb := myui.Box(c).Size(15, 15).Center().Radius(4).Shrink(0)
		if checked {
			cb.Background(ColorAccentCyan)
		} else {
			cb.Background(ColorCheckboxOffBg).Border(1, ColorCheckboxOffBorder)
		}
		cb.Children(func() {
			if checked {
				myui.Icon(c, IconCheck).Size(10.5, 10.5).TextColor(ColorAccentText)
			}
		})
		myui.Text(c, label).Grow(1).MinWidth(0).FontSize(12).TextColor(ColorTextPrimary).SingleLine()
	})
	return row
}

func (a *AppUI) buildBatchRenameBody(c *myui.Context, title string) {
	tr := a.tr()
	s := &a.w2b().batch
	plan := a.previewRename()
	conflicts := batchRenameConflicts(plan)

	myui.Column(c).FillWidth().Padding(18, 22, 12, 22).Gap(10).Children(func() {
		myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
			myui.Spacer(c)
			myui.Text(c, fmt.Sprintf(a.tr().GallerySelectedFmt, len(s.paths))).FontSize(11.5).TextColor(ColorTextMuted).NoWrap()
		})
		myui.Row(c).FillWidth().Gap(10).AlignItems(myui.Center).Children(func() {
			batchFieldLabel(c, tr.BatchRenamePatternLbl)
			inp := batchTextInput(c, "batch-rename-pattern", &s.renamePattern, tr.BatchRenamePatternHint, tr.BatchRenamePatternLbl, 0)
			if inp.Submitted() {
				a.applyBatchRename()
			}
			batchFieldLabel(c, tr.BatchRenameStartLbl)
			batchTextInput(c, "batch-rename-start", &s.renameStart, "1", tr.BatchRenameStartLbl, 64)
		})
		a.batchScopeRow(c, true)
		myui.Text(c, tr.BatchRenamePatternHint).FontSize(11).TextColor(ColorTextMuted)
	})

	myui.Column(c).FillWidth().Padding(0, 22, 12, 22).Gap(6).Children(func() {
		batchFieldLabel(c, tr.BatchRenamePreviewHdr)
		list := myui.Scroll(c.Key("batch-rename-preview")).FillWidth().MaxHeight(240).Clip().
			Radius(RadiusControl).Background(ColorSettingsCardBg).Border(1, ColorSettingsCardBorder)
		list.TrackScroll(&s.previewScroll)
		list.Children(func() {
			myui.Column(c).FillWidth().Padding(6, 10).Children(func() {
				if s.preview.ready != nil {
					myui.Text(c, "…").FontSize(12).TextColor(ColorTextMuted)
				}
				const stride = 24
				start := min(max(int(s.previewScroll.Y)/stride-2, 0), max(len(plan)-12, 0))
				end := min(start+16, len(plan))
				if start > 0 {
					myui.Box(c).Height(float32(start * stride)).Shrink(0)
				}
				for i := start; i < end; i++ {
					it := plan[i]
					row := myui.Row(c.Key("batch-rename-row-" + strconv.Itoa(i))).FillWidth().Height(stride).Shrink(0).Gap(8).AlignItems(myui.Center)
					if it.Conflict != "" {
						row.Tooltip(it.Conflict)
					}
					row.Children(func() {
						myui.Text(c, filepath.Base(it.Src)).Grow(1).Basis(0).MinWidth(0).FontSize(11.5).
							TextColor(ColorTextSecondary).SingleLine().TruncateMiddle()
						myui.Text(c, "→").FontSize(11).TextColor(ColorTextMuted).Shrink(0)
						fg := ColorTextPrimary
						if it.Conflict != "" {
							fg = ColorDangerText
						}
						myui.Text(c, filepath.Base(it.Dst)).Grow(1).Basis(0).MinWidth(0).FontSize(11.5).
							Font(FontMono).TextColor(fg).SingleLine().TruncateMiddle()
						if it.Conflict != "" {
							myui.Icon(c, IconClipWarn).Size(12, 12).TextColor(ColorDangerText).Shrink(0)
						}
					})
				}
				if end < len(plan) {
					myui.Box(c).Height(float32((len(plan) - end) * stride)).Shrink(0)
				}
			})
		})
		if s.renameErr != "" {
			myui.Text(c, s.renameErr).FontSize(11.5).TextColor(ColorDangerText)
		}
	})

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)
	myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
		AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
		if studioDialogBtn(c, "batch-rename-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
			a.closeBatchModal()
			return
		}
		apply := studioDialogBtn(c, "batch-rename-apply", tr.BatchRenameApplyBtn, "Enter", dialogBtnPrimary)
		if conflicts > 0 || len(plan) == 0 {
			apply.Opacity(0.45)
		} else if apply.Clicked() {
			a.applyBatchRename()
		}
	})
}

func (a *AppUI) buildBatchConvertBody(c *myui.Context, title string) {
	tr := a.tr()
	s := &a.w2b().batch
	run := s.currentRun()
	running := run != nil && !run.finished.Load()

	_, winH := c.Size()
	buildOptions := func() {
		myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
			myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary).NoWrap()
			myui.Spacer(c)
			myui.Text(c, fmt.Sprintf(tr.GallerySelectedFmt, len(s.paths))).FontSize(11.5).TextColor(ColorTextMuted).NoWrap()
		})

		a.batchScopeRow(c, !running && run == nil)
		// Target format
		myui.Column(c).FillWidth().Gap(6).Children(func() {
			batchFieldLabel(c, tr.BatchConvertFormatLbl)
			myui.Row(c.Key("batch-conv-formats")).Gap(2).Padding(2).Radius(RadiusControl).
				Background(ColorMatteTrackBg).Border(1, ColorControlBorder).Wrap().Children(func() {
				for _, opt := range exportFormatOptions("", "JPG") {
					ext, lbl := opt.ext, opt.label
					act := s.convFormat == ext
					btn := myui.Box(c.Key("batch-conv-fmt-"+lbl)).Height(22).Padding(0, 10).Center().
						Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(lbl)
					if act {
						btn.Background(ColorSegmentedThumbBg)
					} else if btn.Hovered() {
						btn.Background(ColorChromeHoverBg)
					}
					fg := ColorTextMuted
					if act {
						fg = ColorTextPrimary
					}
					btn.Children(func() {
						myui.Text(c, lbl).FontSize(11).Font(FontMono).FontWeight(600).TextColor(fg).NoWrap()
					})
					if btn.Clicked() && !running {
						s.convFormat = ext
					}
				}
			})
		})

		// Lossy quality presets
		lossy := isLossyExportExt(s.convFormat)
		myui.Column(c).FillWidth().Gap(6).Children(func() {
			qualityLabel := tr.BatchConvertQualityLbl
			if lossy {
				qualityLabel += fmt.Sprintf(" · %d%%", s.convQuality)
			}
			batchFieldLabel(c, qualityLabel)
			track := myui.Row(c.Key("batch-conv-quality")).Gap(2).Padding(2).Radius(RadiusControl).
				Background(ColorMatteTrackBg).Border(1, ColorControlBorder).Shrink(0)
			if !lossy {
				track.Opacity(0.45)
			}
			track.Children(func() {
				for _, q := range batchConvertQualities {
					q := q
					lbl := strconv.Itoa(q)
					if s.convFormat == ".webp" && q == 100 {
						lbl = tr.WebPLossless
					}
					act := s.convQuality == q
					btn := myui.Box(c.Key("batch-conv-q-"+lbl)).Height(22).Padding(0, 10).Center().
						Radius(RadiusSubControl).Cursor(myui.CursorPointer).Label(tr.BatchConvertQualityLbl + " " + lbl)
					if act {
						btn.Background(ColorSegmentedThumbBg)
					} else if btn.Hovered() {
						btn.Background(ColorChromeHoverBg)
					}
					btn.Children(func() {
						myui.Text(c, lbl).FontSize(11).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextPrimary).NoWrap()
					})
					if btn.Clicked() && !running && lossy {
						s.convQuality = q
					}
				}
			})
		})

		// Output directory
		myui.Column(c).FillWidth().Gap(6).Children(func() {
			batchFieldLabel(c, tr.BatchConvertOutputLbl)
			myui.Row(c).FillWidth().Gap(8).AlignItems(myui.Center).Children(func() {
				batchTextInput(c, "batch-conv-outdir", &s.convOutDir, tr.BatchConvertOutputLbl, tr.BatchConvertOutputLbl, 0)
				if studioDialogBtn(c, "batch-conv-pick", tr.BatchConvertPickDir, "", dialogBtnSecondary).Clicked() && !running && a.State.Host != nil {
					a.State.Host.OpenFolderDialog(func(dir string) {
						if dir != "" {
							a.w2b().batch.convOutDir = dir
						}
					})
				}
			})
		})

		// Long-edge resize
		myui.Row(c).FillWidth().Gap(10).AlignItems(myui.Center).Children(func() {
			batchFieldLabel(c, tr.ResizeHeading)
			batchTextInput(c, "batch-conv-longedge", &s.convLongEdge, "—", tr.ResizeHeading, 96)
			myui.Text(c, "px").FontSize(11.5).TextColor(ColorTextMuted).NoWrap()
		})

		if batchCheckRow(c, "batch-conv-strip", tr.BatchConvertStripMeta, s.convStrip, !running).Clicked() && !running {
			s.convStrip = !s.convStrip
		}
		recipeOK := a.hasCopiedRecipe
		if batchCheckRow(c, "batch-conv-recipe", tr.PasteRecipeBtn, s.convRecipe && recipeOK, recipeOK && !running).Clicked() && recipeOK && !running {
			s.convRecipe = !s.convRecipe
		}

		if batchCheckRow(c, "batch-first-only", tr.BatchFirstOnly, s.firstOnly, !running).Clicked() && !running {
			s.firstOnly = !s.firstOnly
		}
		if run != nil && run.summary != "" {
			a.buildBatchResults(c, run)
		}
		if running {
			done := int(run.done.Load())
			frac := float32(done) / float32(max(run.total, 1))
			myui.Column(c.Key("batch-conv-progress")).FillWidth().Gap(5).Children(func() {
				myui.Text(c, fmt.Sprintf(tr.BatchConvertProgressFmt, done, run.total)).
					FontSize(11.5).Font(FontMono).FontFeatures("tnum").TextColor(ColorTextSecondary).NoWrap()
				myui.Box(c).FillWidth().Height(4).Shrink(0).Draw(func(p *myui.Painter, r myui.Rect) {
					p.Fill(r, ColorSliderTrack, 2)
					if frac > 0 {
						p.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W * min(frac, 1), H: r.H}, ColorAccentCyan, 2)
					}
				})
			})
		}
	}
	myui.Scroll(c.Key("batch-options-scroll")).FillWidth().MaxHeight(max(winH-110, 120)).Clip().Children(func() {
		myui.Column(c).FillWidth().Padding(18, 22, 14, 22).Gap(9).Children(buildOptions)
	})

	myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)
	myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
		AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
		if studioDialogBtn(c, "batch-conv-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
			if running {
				s.cancelRunning()
			} else {
				a.closeBatchModal()
			}
			return
		}
		label := tr.BatchConvertStartBtn
		if run != nil && run.finished.Load() {
			label = fmt.Sprintf(tr.BatchRetryFmt, len(s.paths))
		}
		start := studioDialogBtn(c, "batch-conv-start", label, "", dialogBtnPrimary)
		if running || len(s.paths) == 0 {
			start.Opacity(0.45)
		} else if start.Clicked() {
			a.startBatchConvert()
		}
	})
}

func (a *AppUI) buildBatchTrashBody(c *myui.Context, title string) {
	tr := a.tr()
	s := &a.w2b().batch
	desc := fmt.Sprintf(tr.ConfirmDeleteDescFmt, fmt.Sprintf(tr.GallerySelectedFmt, len(s.paths)))
	myui.Column(c).FillWidth().Padding(20, 22, 18, 22).Gap(6).Children(func() {
		myui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(ColorTextPrimary)
		a.batchScopeRow(c, true)
		myui.Text(c, desc).FontSize(12).LineHeight(1.4).TextColor(ColorTextSecondary)
		myui.Scroll(c.Key("batch-trash-files")).FillWidth().MaxHeight(120).Clip().Children(func() {
			myui.Column(c).FillWidth().Children(func() {
				for _, path := range s.paths {
					myui.Text(c, filepath.Base(path)).FontSize(11).TextColor(ColorTextMuted).SingleLine().TruncateMiddle().Tooltip(path)
				}
			})
		})
	})
	myui.Box(c).FillWidth().Height(1).Background(ColorHairline).Shrink(0)
	myui.Row(c).FillWidth().MinHeight(50).Padding(10, 18).Justify(myui.End).Gap(8).
		AlignItems(myui.Center).Background(ColorSheetFooterBg).Children(func() {
		if studioDialogBtn(c, "batch-trash-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() {
			a.closeBatchModal()
			return
		}
		if studioDialogBtn(c, "batch-trash-ok", tr.GalleryBatchTrash, "Enter", dialogBtnDanger).Clicked() && len(s.paths) > 0 {
			paths := s.paths
			a.closeBatchModal()
			a.trashBatchPaths(paths)
		}
	})
}
