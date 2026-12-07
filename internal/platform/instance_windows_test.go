//go:build windows

package platform

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestMultiInstanceIPCMRUAndIsolatedShutdown(t *testing.T) {
	dir := t.TempDir()
	pidBase := os.Getpid()
	id1 := fmt.Sprintf("test-%d-a", pidBase)
	id2 := fmt.Sprintf("test-%d-b", pidBase)

	ch1 := make(chan []string, 4)
	ch2 := make(chan []string, 4)

	stop1 := startInstanceListenerWithID(dir, id1, func(paths []string, _ string) {
		ch1 <- paths
	})
	defer stop1()

	time.Sleep(15 * time.Millisecond)
	stop2 := startInstanceListenerWithID(dir, id2, func(paths []string, _ string) {
		ch2 <- paths
	})
	defer stop2()

	// Window 2 started more recently -> should receive first forward.
	if !tryForwardInDir(dir, "sender", []string{"first.png"}, "") {
		t.Fatal("expected first forward to succeed")
	}
	select {
	case got := <-ch2:
		if len(got) != 1 || got[0] != "first.png" {
			t.Fatalf("unexpected payload on inst2: %v", got)
		}
	case got := <-ch1:
		t.Fatalf("expected MRU inst2 to receive first forward, got on inst1: %v", got)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first IPC delivery")
	}

	// Focus Window 1 -> MRU switches to Window 1.
	time.Sleep(15 * time.Millisecond)
	writeInstanceMarker(dir, id1)
	if !tryForwardInDir(dir, "sender", []string{"second.png"}, "") {
		t.Fatal("expected second forward to succeed")
	}
	select {
	case got := <-ch1:
		if len(got) != 1 || got[0] != "second.png" {
			t.Fatalf("unexpected payload on inst1: %v", got)
		}
	case got := <-ch2:
		t.Fatalf("expected newly focused inst1 to receive second forward, got on inst2: %v", got)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second IPC delivery")
	}

	// Stopping Window 2 must NOT disturb Window 1's listener.
	stop2()
	if !tryForwardInDir(dir, "sender", []string{"third.png"}, "") {
		t.Fatal("expected third forward to Window 1 to succeed after Window 2 shutdown")
	}
	select {
	case got := <-ch1:
		if len(got) != 1 || got[0] != "third.png" {
			t.Fatalf("unexpected payload on inst1 after inst2 exit: %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for third IPC delivery")
	}
}

func TestCloudPlaceholderAttributeDetection(t *testing.T) {
	if !isCloudPlaceholderAttr(0x00400000) {
		t.Fatal("expected FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS to be detected as cloud placeholder")
	}
	if !isCloudPlaceholderAttr(0x00040000) {
		t.Fatal("expected FILE_ATTRIBUTE_RECALL_ON_OPEN to be detected as cloud placeholder")
	}
	if !isCloudPlaceholderAttr(0x00001000) {
		t.Fatal("expected FILE_ATTRIBUTE_OFFLINE to be detected as cloud placeholder")
	}
	if !isCloudPlaceholderAttr(0x00000020 | 0x00400000) {
		t.Fatal("expected ARCHIVE|RECALL_ON_DATA_ACCESS to be detected as cloud placeholder")
	}
	if isCloudPlaceholderAttr(0x00000020) {
		t.Fatal("normal ARCHIVE file must not be treated as cloud placeholder")
	}
	if isCloudPlaceholderAttr(^uint32(0)) {
		t.Fatal("INVALID_FILE_ATTRIBUTES must not be treated as cloud placeholder")
	}
}

func TestIPCUnicodeUserIsolationLargePayloadAndLongPathPrefix(t *testing.T) {
	// 1. CJK Windows usernames must never collide on "default".
	origUser := os.Getenv("USERNAME")
	t.Cleanup(func() { _ = os.Setenv("USERNAME", origUser) })
	_ = os.Setenv("USERNAME", "张三")
	u1 := sanitizedIPCUser()
	_ = os.Setenv("USERNAME", "李四")
	u2 := sanitizedIPCUser()
	if u1 == u2 || u1 == "default" || u2 == "default" {
		t.Fatalf("expected distinct hashed IPC namespaces for CJK usernames, got %q and %q", u1, u2)
	}

	// 2. >64 KiB multi-file IPC payload must be received intact via ERROR_MORE_DATA loop!
	dir := t.TempDir()
	id := fmt.Sprintf("large-%d", os.Getpid())
	gotCh := make(chan []string, 1)
	stop := startInstanceListenerWithID(dir, id, func(paths []string, _ string) {
		gotCh <- paths
	})
	defer stop()

	many := make([]string, 450)
	for i := range many {
		many[i] = fmt.Sprintf(`C:\Users\张三\Pictures\VeryLongAlbumFolderName_2026_Vacation_Part_%03d\DSC_20261207_%05d_RAW_Exported_Copy.png`, i, i)
	}
	if !tryForwardInDir(dir, "sender", many, "") {
		t.Fatal("expected >64KiB IPC forward to succeed")
	}
	select {
	case got := <-gotCh:
		if len(got) != len(many) || got[len(got)-1] != many[len(many)-1] {
			t.Fatalf("large IPC payload mismatch: got %d items, want %d", len(got), len(many))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for large IPC payload")
	}

	// 3. Long path (>248 chars) gets \\?\ or \\?\UNC\ extended-length prefix cleanly!
	longLocal := `C:\` + fmt.Sprintf("%0250d", 1) + `\photo.png`
	if got := toWin32LongPath(longLocal); got != `\\?\`+longLocal {
		t.Fatalf("toWin32LongPath(local) = %q", got)
	}
	longUNC := `\\server\share\` + fmt.Sprintf("%0250d", 1) + `\photo.png`
	if got := toWin32LongPath(longUNC); got != `\\?\UNC\server\share\`+fmt.Sprintf("%0250d", 1)+`\photo.png` {
		t.Fatalf("toWin32LongPath(UNC) = %q", got)
	}
}
