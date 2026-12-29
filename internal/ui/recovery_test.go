package ui

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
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
	b.clearRecentHistory(nil)
	b.FlushRecent()
	if len(b.pageBookmarks) > 0 || platform.RecentReadingAt(store, path) != nil {
		t.Fatal("clearing history kept reading data")
	}
}
