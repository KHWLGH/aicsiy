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
