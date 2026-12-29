package app

import (
	"image/color"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"aicsiy/internal/platform"
)

func TestGalleryAndDateScansSkipOfflineFiles(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "local.png")
	offline := filepath.Join(dir, "offline.png")
	for _, path := range []string{local, offline} {
		writeTestPNG(t, path, 50, 30, color.RGBA{A: 255})
	}
	name, err := syscall.UTF16PtrFromString(offline)
	if err != nil {
		t.Fatal(err)
	}
	const fileAttributeOffline = 0x1000
	if err := syscall.SetFileAttributes(name, fileAttributeOffline); err != nil || !platform.IsCloudPlaceholder(offline) {
		t.Skipf("test volume does not support the offline attribute: %v", err)
	}
	defer syscall.SetFileAttributes(name, syscall.FILE_ATTRIBUTE_NORMAL)
	updates := make(chan func(), 4)
	st := NewState(&asyncQueueHost{enqueue: func(fn func()) { updates <- fn }})
	defer st.StopGalleryScan()
	defer st.Cache.Clear()
	if _, err := st.Playlist.Open(local); err != nil {
		t.Fatal(err)
	}
	st.Playlist.ScanDateTaken(t.Context())
	if pending := st.Playlist.PendingDateTakenPaths(); len(pending) != 1 || pending[0] != offline {
		t.Fatalf("pending dates: %v", pending)
	}
	st.GalleryFilterStatus("w>20")
	select {
	case fn := <-updates:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("gallery scan did not finish")
	}
	if matches := st.Playlist.Filter("w>20"); len(matches) != 1 || matches[0].Path != local {
		t.Fatalf("expected only the local file: %+v", matches)
	}
}
