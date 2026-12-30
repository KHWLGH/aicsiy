package ui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"aicsiy/internal/archive"
	"aicsiy/internal/editor"
	"aicsiy/internal/platform"
	myui "github.com/egoist/mygo/ui"
)

func TestAutoDraftRecoveryAndReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.png")
	writeTestPNG(t, path, 160, 90, color.RGBA{G: 125, A: 255})
	original := readTestFile(t, path)
	settings := filepath.Join(t.TempDir(), "settings.json")
	open := func() *AppUI {
		_, st, a := newWave2BApp(t, path)
		st.SettingsPath = settings
		st.EnterQuickEdit(false)
		t.Cleanup(a.ReleaseResources)
		t.Cleanup(st.CloseImage)
		return a
	}
	a := open()
	a.Recipe.Exposure = 0.65
	a.Recipe.SpotHeals = []editor.SpotHeal{{X: 0.25, Y: 0.4, Radius: 0.02}}
	a.editRotation90 = 90
	a.setDraftCrop(editor.CropRect{Left: 0.1, Top: 0.2, Right: 0.7, Bottom: 0.9})
	a.annotateUI.EditingText = true
	a.annotateUI.EditingIdx = -1
	a.annotateUI.TextDraft = "uncommitted"
	tt := myui.NewTester(a.View, 1024, 750)
	tt.Frame()
	if !a.WaitForPendingSaves(3*time.Second) || a.draft == nil || !a.draft.stored {
		t.Fatalf("autosave missing: %v", wave2bToasts(a))
	}
	draftFile := a.draft.path
	a.State.CloseImage()

	b := open()
	b.prepareDraft()
	if !b.draftOffered() || b.draft.changed() {
		t.Fatal("expected a draft for the same file")
	}
	b.restoreDraft()
	if b.Recipe.Exposure != 0.65 || len(b.Recipe.SpotHeals) != 1 || b.editRotation90 != 90 ||
		b.Recipe.Crop.Left != 0.1 || len(b.Annotations.Items) != 1 || b.Annotations.Items[0].Text != "uncommitted" {
		t.Fatalf("draft lost edits: %+v %+v", b.Recipe, b.Annotations.Items)
	}
	b.Recipe.Exposure = 0.8
	b.requestFinishEditing()
	b.keepDraftAndFinish()
	if b.isEditingMode() || b.hasUnsavedEdits() || !bytes.Equal(original, readTestFile(t, path)) {
		t.Fatal("keep draft changed source or left live edits")
	}
	b.State.CloseImage()
	writeTestPNG(t, path, 72, 64, color.RGBA{R: 128, A: 255})
	c := open()
	c.prepareDraft()
	c.restoreDraft()
	if ok, _ := c.canOverwriteCurrent(); ok || c.Recipe.Exposure != 0.8 || c.canKeepDraft() {
		t.Fatal("changed source should only allow saving a copy")
	}
	c.discardAndFinish(nil)
	c.State.EnterQuickEdit(false)
	c.prepareDraft()
	if !c.draftOffered() {
		t.Fatal("preview removed the original draft")
	}
	c.deleteDraft()
	if _, err := os.Stat(draftFile); !os.IsNotExist(err) {
		t.Fatalf("draft still on disk after explicit deletion: %v", err)
	}
}

func TestDraftFollowsRenameAndKeepsOverwriteProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.png")
	writeTestPNG(t, path, 160, 90, color.RGBA{G: 125, A: 255})
	host, st, a := newWave2BApp(t, path)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.EnterQuickEdit(false)
	a.prepareDraft()
	originalDraft := a.draft.path
	a.Recipe.Exposure = 0.65
	a.requestFinishEditing()
	a.keepDraftAndFinish()

	renamed, err := st.RenameCurrent("renamed.png")
	if err != nil {
		t.Fatal(err)
	}
	st.EnterQuickEdit(false)
	a.prepareDraft()
	if !a.draftOffered() || a.draft.changed() || wave2bFileExists(originalDraft) {
		t.Fatal("rename did not migrate the saved draft")
	}
	st.ExitQuickEdit()
	st.CloseImage()
	writeTestPNG(t, renamed, 72, 64, color.RGBA{R: 128, A: 255})
	replacement := readTestFile(t, renamed)
	if err := st.OpenPath(renamed); err != nil {
		t.Fatal(err)
	}
	waitReady(t, st)
	st.EnterQuickEdit(false)
	a.prepareDraft()
	a.restoreDraft()
	if ok, _ := a.canOverwriteCurrent(); ok || a.Recipe.Exposure != 0.65 {
		t.Fatal("expected a copy-only draft")
	}
	a.openRenameModal()
	a.renameDraft = "again"
	a.submitRename(nil)
	a.prepareDraft()
	if a.renameOpen || a.draftOffered() || a.canKeepDraft() || a.Recipe.Exposure != 0.65 {
		t.Fatal("rename lost the copy-only session")
	}
	host.cancelSaveDialog = true
	a.saveOverwriteAndFinish(nil)
	if !a.WaitForPendingSaves(3*time.Second) || host.saveDialogCalls != 1 ||
		!bytes.Equal(replacement, readTestFile(t, st.Playlist.Current())) {
		t.Fatal("overwrite after rename must only offer saving a copy")
	}
	st.ExitQuickEdit()
	st.EnterQuickEdit(false)
	a.prepareDraft()
	if !a.draftOffered() || !a.draft.changed() {
		t.Fatal("second rename lost the original draft fingerprint")
	}
}

func TestDraftBatchRenameChain(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "pic_01.png"), filepath.Join(dir, "pic_02.png"), filepath.Join(dir, "pic_03.png")}
	for _, path := range paths[:2] {
		writeTestPNG(t, path, 80, 40, color.RGBA{A: 255})
	}
	_, st, a := newWave2BApp(t, paths[0])
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	for i := range 2 {
		st.JumpTo(i)
		waitReady(t, st)
		st.EnterQuickEdit(false)
		a.prepareDraft()
		a.Recipe.Exposure = float64(i + 1)
		a.keepDraftAndFinish()
	}
	st.Settings.AutoDrafts = false
	a.openBatchRename(paths[:2])
	s := &a.w2b().batch
	s.renamePattern, s.renameStart = "pic_", "2"
	if !a.applyBatchRename() || wave2bFileExists(draftPath(st.SettingsPath, paths[0])) {
		t.Fatal("batch rename left a draft behind")
	}
	for i, dst := range paths[1:] {
		saved, _, err := readDraft(draftPath(st.SettingsPath, dst), dst)
		if err != nil || saved == nil || saved.Recipe.Exposure != float64(i+1) {
			t.Fatalf("wrong draft for %s: %+v, %v", dst, saved, err)
		}
	}
	// The destination already has a separate draft. Both must survive.
	first := draftPath(st.SettingsPath, paths[1])
	second := draftPath(st.SettingsPath, paths[2])
	before, other := readTestFile(t, first), readTestFile(t, second)
	if err := moveDraftFiles(st.SettingsPath, map[string]string{paths[1]: paths[2]}); err == nil ||
		!bytes.Equal(before, readTestFile(t, first)) || !bytes.Equal(other, readTestFile(t, second)) {
		t.Fatal("draft conflict did not preserve both versions")
	}
}

func TestDraftRenameDuringAutosave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.png")
	writeTestPNG(t, path, 80, 40, color.RGBA{A: 255})
	_, st, a := newWave2BApp(t, path)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.EnterQuickEdit(false)
	a.prepareDraft()
	old := a.draft.path
	a.Recipe.Exposure = 0.45
	myui.NewTester(a.View, 1024, 750).Frame()
	dst, err := st.RenameCurrent("renamed.png")
	if err != nil {
		t.Fatal(err)
	}
	if !a.WaitForPendingSaves(3*time.Second) || wave2bFileExists(old) {
		t.Fatal("autosave finished at the old path")
	}
	saved, _, err := readDraft(draftPath(st.SettingsPath, dst), dst)
	if err != nil || saved == nil || saved.Recipe.Exposure != 0.45 {
		t.Fatalf("autosave missing after rename: %+v %v", saved, err)
	}
	a.discardAndFinish(nil)
	if wave2bFileExists(draftPath(st.SettingsPath, dst)) {
		t.Fatal("discard could not remove the renamed draft")
	}
}

func TestAutoDraftRetriesUnchangedEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.png")
	writeTestPNG(t, path, 80, 40, color.RGBA{A: 255})
	_, st, a := newWave2BApp(t, path)
	defer a.ReleaseResources()
	defer st.CloseImage()
	st.SettingsPath = filepath.Join(t.TempDir(), "settings.json")
	st.EnterQuickEdit(false)
	a.prepareDraft()
	dir := filepath.Dir(a.draft.path)
	if err := os.WriteFile(dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a.Recipe.Exposure = 0.55
	tt := myui.NewTester(a.View, 1024, 750)
	tt.Frame()
	if !a.WaitForPendingSaves(3*time.Second) || a.draft.stored {
		t.Fatal("expected the first write to fail")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if !a.WaitForPendingSaves(3*time.Second) || !wave2bFileExists(a.draft.path) {
		t.Fatal("autosave did not retry after the directory became writable")
	}
}

func TestArchiveReadingProgressAndBookmarks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.cbz")
	store := filepath.Join(t.TempDir(), "recent.json")
	writeRegressionArchive(t, path, "1.png", "2.png", "3.png")
	open := func() *AppUI {
		_, st, a := newWave2BApp(t, "")
		a.recentStorePath = store
		if err := st.OpenPath(path); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.ReleaseResources)
		t.Cleanup(st.CloseImage)
		return a
	}
	a := open()
	a.State.JumpTo(1)
	a.archiveCommands()[0].run(nil)
	a.State.JumpTo(2)
	a.FlushRecent()
	a.State.CloseImage()
	progress := platform.RecentReadingAt(store, path)
	if progress == nil || progress.Page != 3 || progress.Total != 3 || len(progress.Bookmarks) != 1 {
		t.Fatalf("wrong progress on disk: %+v", progress)
	}
	writeRegressionArchive(t, path, "0.png", "1.png", "2.png", "3.png")
	b := open()
	if archive.DisplayName(b.State.Playlist.Current()) != "3.png" || len(b.pageBookmarks) != 1 {
		t.Fatalf("did not resume by name: %s %v", b.State.Playlist.Current(), b.pageBookmarks)
	}
	b.archiveCommands()[2].run(nil)
	if archive.DisplayName(b.State.Playlist.Current()) != "2.png" {
		t.Fatal("bookmark pointed to the wrong page")
	}
	b.FlushRecent()
	b.State.CloseImage()
	if err := a.State.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	a.FlushRecent()
	if got := platform.RecentReadingAt(store, path); got == nil || got.Entry != "2.png" || len(got.Bookmarks) != 1 {
		t.Fatalf("older window clobbered newer reading progress: %+v", got)
	}
	if err := b.State.OpenPath(path); err != nil {
		t.Fatal(err)
	}
	b.archiveCommands()[0].run(nil) // remove the bookmark on 2.png
	b.State.JumpTo(1)
	b.archiveCommands()[0].run(nil) // bookmark 1.png
	b.FlushRecent()
	a.State.JumpTo(3)
	a.FlushRecent()
	if got := platform.RecentReadingAt(store, path); got == nil || got.Entry != "3.png" || !slices.Equal(got.Bookmarks, []string{"1.png"}) {
		t.Fatalf("turning a page overwrote another window's bookmark edits: %+v", got)
	}
	b.clearRecentHistory(nil)
	b.FlushRecent()
	if len(b.pageBookmarks) > 0 || platform.RecentReadingAt(store, path) != nil {
		t.Fatal("clearing history kept reading data")
	}
	if a.readingProgress(path) != nil {
		t.Fatal("old window resurrected cleared history")
	}
}
