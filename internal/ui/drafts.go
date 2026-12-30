package ui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/cache"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// Only edit instructions are persisted. The source is always decoded again.
type editDraft struct {
	Version     int
	Source      string
	Size        int64
	Modified    int64
	Recipe      editor.Recipe
	Rotation    int
	Annotations []editor.Annotation
}

type draftSession struct {
	path     string
	source   string
	size     int64
	modified int64
	offer    *editDraft
	copyOnly bool
	next     time.Time
	last     *editDraft

	// Serialize background writes with explicit save, discard and undo to clean.
	mu       sync.Mutex
	revision atomic.Uint64
	failed   atomic.Uint64
	stored   bool
	version  editor.SourceVersion
}

func draftPath(settings, source string) string {
	key := sha256.Sum256([]byte(platform.PathKey(source)))
	return filepath.Join(filepath.Dir(settings), "drafts", fmt.Sprintf("%x.json", key))
}

func readDraft(path, source string) (*editDraft, editor.SourceVersion, error) {
	version, err := editor.ReadSourceVersion(path)
	if os.IsNotExist(err) {
		return nil, version, nil
	}
	if err != nil {
		return nil, version, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, version, err
	}
	var saved editDraft
	if json.Unmarshal(raw, &saved) != nil || saved.Version != 1 ||
		!platform.EqualPath(saved.Source, source) || !version.Matches(path) {
		return nil, version, fmt.Errorf("invalid or changed draft: %s", filepath.Base(path))
	}
	return &saved, version, nil
}

func (a *AppUI) prepareDraft() {
	st := a.State
	path := st.Playlist.Current()
	if a.draft != nil || path == "" || st.SettingsPath == "" || archive.IsVirtualPath(path) ||
		app.IsTempClipboardPath(path) || st.Compare.Active {
		return
	}
	status, asset, _ := st.CurrentAsset()
	if status != cache.StateReady || asset == nil || asset.AnimDecoder != nil || asset.PageCount > 1 {
		return
	}
	d := &draftSession{
		path:   draftPath(st.SettingsPath, path),
		source: path, size: asset.FileSize, modified: asset.SourceModified.UnixNano(),
	}
	a.draft = d
	saved, version, err := readDraft(d.path, path)
	if err != nil {
		a.pushToastError(a.tr().ToastSaveFailed + filepath.Base(d.path))
		d.path = ""
		return
	}
	d.stored, d.version, d.offer = saved != nil, version, saved
}

func (a *AppUI) renameDrafts(mapping map[string]string) error {
	settings := a.State.SettingsPath
	if settings == "" {
		return nil
	}
	d := a.draft
	if d == nil || mapping[platform.PathKey(d.source)] == "" {
		return moveDraftFiles(settings, mapping)
	}

	// A queued autosave uses d.last. Redirect it under the same lock as write.
	d.mu.Lock()
	defer d.mu.Unlock()
	dst := mapping[platform.PathKey(d.source)]
	d.source = dst
	if d.last != nil {
		d.last.Source = dst
	}
	if d.offer != nil {
		d.offer.Source = dst
	}
	var err error
	if d.stored && !d.version.Matches(d.path) {
		err = fmt.Errorf("draft changed in another window")
	} else {
		err = moveDraftFiles(settings, mapping)
	}
	if err == nil && d.path != "" {
		d.path = draftPath(settings, dst)
		if d.stored {
			d.version, err = editor.ReadSourceVersion(d.path)
		}
	}
	if err != nil {
		d.revision.Add(1)
		d.path, d.stored = "", false
	}
	return err
}

// Stage all rewritten drafts before moving any of them. The same exclusive
// moves and rollback as batch rename handle overlapping names and swaps.
func moveDraftFiles(settings string, mapping map[string]string) error {
	dir := filepath.Join(filepath.Dir(settings), "drafts")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	var plan []batchRenameItem
	var staging string
	versions := make(map[string]editor.SourceVersion)
	for src, dst := range mapping {
		oldPath := draftPath(settings, src)
		saved, version, err := readDraft(oldPath, src)
		if err != nil {
			return err
		}
		if saved == nil {
			continue
		}
		if staging == "" {
			staging, err = os.MkdirTemp(dir, ".rename-*")
			if err != nil {
				return err
			}
			defer os.Remove(staging)
		}
		saved.Source = dst
		raw, err := json.Marshal(saved)
		if err != nil {
			return err
		}
		backup := filepath.Join(staging, filepath.Base(oldPath))
		staged := backup + ".new"
		if err := editor.SaveNewAtomic(context.Background(), staged, raw); err != nil {
			return err
		}
		defer os.Remove(staged)
		versions[oldPath] = version
		plan = append(plan, batchRenameItem{Src: oldPath, Dst: backup},
			batchRenameItem{Src: staged, Dst: draftPath(settings, dst)})
	}
	for path, version := range versions {
		if !version.Matches(path) {
			return fmt.Errorf("draft changed in another window")
		}
	}
	if _, err := executeBatchRename(plan); err != nil {
		return err
	}
	for path := range versions {
		if err := os.Remove(filepath.Join(staging, filepath.Base(path))); err != nil {
			return err
		}
	}
	return nil
}

func (a *AppUI) draftOffered() bool {
	return a.draft != nil && a.draft.offer != nil && a.isEditingMode()
}

func (a *AppUI) canKeepDraft() bool {
	d := a.draft
	return d != nil && d.path != "" && !d.copyOnly && d.offer == nil && a.State.Settings.AutoDrafts
}

func (d *draftSession) changed() bool {
	return d.offer.Size != d.size || d.offer.Modified != d.modified
}

func (v *editDraft) snapshot() editSnapshot {
	return editSnapshot{
		recipe: v.Recipe, rotation90: v.Rotation,
		annotations: editor.AnnotationStack{Items: v.Annotations},
	}
}

func (a *AppUI) restoreDraft() {
	d := a.draft
	if !a.draftOffered() {
		return
	}
	v := d.offer
	d.copyOnly = d.changed()
	d.last, d.offer = v, nil
	a.recordEditSnapshot()
	a.applyEditSnapshot(v.snapshot())
	if d.copyOnly {
		a.pushToast(a.tr().DraftChanged)
	}
}

func (a *AppUI) snapshotDraft() *editDraft {
	d := a.draft
	snap := a.currentEditSnapshot()
	if a.hasPendingCrop() {
		snap.recipe.Crop = a.effectiveDraftCrop()
	}
	items := snap.annotations.Items
	if item, idx, ok := a.pendingText(); ok {
		if idx < 0 {
			items = append(items, item)
		} else {
			items[idx] = item
		}
	}
	return &editDraft{
		Version: 1, Source: d.source, Size: d.size, Modified: d.modified,
		Recipe: snap.recipe, Rotation: snap.rotation90, Annotations: items,
	}
}

func (d *draftSession) write(revision uint64, payload *editDraft) (err error) {
	d.mu.Lock()
	defer func() {
		if err != nil {
			d.failed.Store(revision)
		}
		d.mu.Unlock()
	}()
	if d.revision.Load() != revision {
		return nil
	}
	check := func() error {
		if !d.version.Matches(d.path) {
			return fmt.Errorf("draft changed in another window")
		}
		return nil
	}
	if payload == nil {
		if !d.stored {
			return nil
		}
		if err := check(); err != nil {
			return err
		}
		if err := os.Remove(d.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		d.stored = false
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if d.stored {
		err = editor.SaveOverwriteChecked(d.path, raw, check)
	} else if err = os.MkdirAll(filepath.Dir(d.path), 0o700); err == nil {
		err = editor.SaveNewAtomic(context.Background(), d.path, raw)
	}
	if err != nil {
		return err
	}
	d.stored = true
	d.version, err = editor.ReadSourceVersion(d.path)
	return err
}

func (a *AppUI) deleteDraft() {
	d := a.draft
	if d == nil {
		return
	}
	if err := d.write(d.revision.Add(1), nil); err != nil {
		a.pushToastError(a.tr().ToastSaveFailed + err.Error())
		return
	}
	d.offer, d.last = nil, nil
}

func (a *AppUI) tickDraft(c *myui.Context) {
	if !a.canKeepDraft() || a.saveInFlight.Load() || !a.isEditingMode() {
		return
	}
	d := a.draft
	if !a.hasUnsavedEdits() {
		if d.last != nil {
			a.deleteDraft()
		}
		return
	}
	pending := a.annotateUI.EditingText || a.hasPendingCrop()
	// A failed write must not suppress the next attempt for the same edits.
	failed := d.failed.Load()
	retry := failed != 0 && failed == d.revision.Load()
	if !retry && d.last != nil && !pending && a.currentMatchesSnapshot(d.last.snapshot()) {
		return
	}
	now := c.Now()
	if !d.next.IsZero() && now.Before(d.next) {
		c.After(d.next.Sub(now))
		return
	}
	payload := a.snapshotDraft()
	if !retry && d.last != nil && pending && a.snapshotsEqual(d.last.snapshot(), payload.snapshot()) {
		return
	}
	d.next = now.Add(800 * time.Millisecond)
	d.last = payload
	revision := d.revision.Add(1)
	message := a.tr().ToastSaveFailed
	a.saveWG.Add(1)
	go func() {
		defer a.saveWG.Done()
		if err := d.write(revision, payload); err != nil && d.revision.Load() == revision {
			if !retry {
				a.pushToastError(message + err.Error())
			} else if a.State.Host != nil {
				a.State.Host.Update(func() {})
			}
		}
	}()
}

func (a *AppUI) keepDraftAndFinish() {
	if !a.canKeepDraft() {
		return
	}
	d := a.draft
	if err := d.write(d.revision.Add(1), a.snapshotDraft()); err != nil {
		a.pushToastError(a.tr().ToastSaveFailed + err.Error())
		return
	}
	next := a.pendingSwitchAction
	a.clearSavePrompt()
	a.resetLiveEditState()
	a.State.ExitQuickEdit()
	if next != nil {
		next()
	} else {
		a.drainQueuedOpenPaths()
	}
}

func (a *AppUI) buildDraftPrompt(c *myui.Context) {
	tr := a.tr()
	w, _ := c.Size()
	myui.Overlay(c, func() {
		back := myui.Column(c.Key("draft-back")).Absolute().Fill().Center().Background(ColorModalScrim).Modal()
		back.Children(func() {
			panel := myui.Column(c.Key("draft-panel")).Width(min(w-32, 440)).Padding(20).Gap(14).Role(myui.RoleDialog).Label(tr.RestoreDraft)
			a.styleAcrylicSheet(panel, RadiusModal)
			panel.Children(func() {
				myui.Text(c, tr.RestoreDraft).FontWeight(600).FontSize(15).TextColor(ColorTextPrimary)
				myui.Text(c, filepath.Base(a.draft.source)).FontSize(12).SingleLine().TruncateMiddle().TextColor(ColorTextSecondary)
				if a.draft.changed() {
					myui.Text(c, tr.DraftChanged).FontSize(12).TextColor(ColorDangerText)
				}
				myui.Row(c).FillWidth().Justify(myui.End).Wrap().Gap(6).Children(func() {
					if studioDialogBtn(c, "draft-discard", tr.DiscardDraft, "", dialogBtnDanger).Clicked() {
						a.deleteDraft()
					} else if studioDialogBtn(c, "draft-cancel", tr.CancelBtn, "Esc", dialogBtnGhost).Clicked() || back.OverlayShortcut(0, myui.KeyEscape) {
						a.State.ExitQuickEdit()
					} else if studioDialogBtn(c, "draft-restore", tr.RestoreDraft, "", dialogBtnPrimary).Clicked() {
						a.restoreDraft()
					}
				})
			})
		})
	})
}
