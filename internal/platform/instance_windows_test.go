//go:build windows

package platform

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"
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

func TestIPCOverlappedCancelTimeoutAndStalledClient(t *testing.T) {
	// 1. Repeated idle start/stop exercises ConnectNamedPipe CancelIoEx + GetOverlappedResult(bWait=TRUE).
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("cancel-%d-%d", os.Getpid(), i)
		stop := startInstanceListenerWithID(dir, id, func(_ []string, _ string) {})
		start := time.Now()
		stop()
		if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
			t.Fatalf("idle stop %d took %v (expected clean immediate overlapped cancel)", i, elapsed)
		}
	}

	// 2. Stalled client that writes a valid payload and NEVER reads "OK" ACK must NOT wedge the listener
	//    (verifies replacement of unbounded blocking FlushFileBuffers with bounded overlapped EOF drain).
	id := fmt.Sprintf("stalled-%d", os.Getpid())
	gotCh := make(chan []string, 4)
	stop := startInstanceListenerWithID(dir, id, func(paths []string, _ string) {
		gotCh <- paths
	})
	defer stop()

	pipeName := instancePipeNameFor(id)
	namePtr, err := syscall.UTF16PtrFromString(pipeName)
	if err != nil {
		t.Fatal(err)
	}
	const genericRW = syscall.GENERIC_READ | syscall.GENERIC_WRITE
	stalledH, err := syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("connect stalled client: %v", err)
	}
	defer syscall.CloseHandle(stalledH)

	payload := []byte(`{"paths":["stalled.png"]}`)
	var written uint32
	if err := syscall.WriteFile(stalledH, payload, &written, nil); err != nil {
		t.Fatalf("stalled client write: %v", err)
	}
	// Deliberately DO NOT read "OK" ACK and keep stalledH open!
	select {
	case got := <-gotCh:
		if len(got) != 1 || got[0] != "stalled.png" {
			t.Fatalf("unexpected stalled payload: %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stalled client payload delivery")
	}

	// Subsequent healthy client MUST succeed promptly even while stalledH is still open!
	if !tryForwardInDir(dir, "sender", []string{"healthy_after_stalled.png"}, "") {
		t.Fatal("expected healthy forward to succeed after stalled client (listener must not wedge on FlushFileBuffers)")
	}
	select {
	case got := <-gotCh:
		if len(got) != 1 || got[0] != "healthy_after_stalled.png" {
			t.Fatalf("unexpected healthy payload: %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for healthy client payload after stalled client")
	}

	// 3. Stalled client that connects and writes NOTHING must time out cleanly via readOverlappedMessage cancel+drain.
	silentH, err := syscall.CreateFile(namePtr, genericRW, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatalf("connect silent client: %v", err)
	}
	defer syscall.CloseHandle(silentH)
	if !tryForwardInDir(dir, "sender", []string{"after_silent.png"}, "") {
		t.Fatal("expected forward after silent client timeout to succeed")
	}
	select {
	case got := <-gotCh:
		if len(got) != 1 || got[0] != "after_silent.png" {
			t.Fatalf("unexpected payload after silent client: %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for payload after silent client")
	}

	// 4. Stalled server that accepts a pipe and NEVER writes "OK" ACK: client trySendToPipeTimeout
	//    must cancel overlapped ReadFile, drain GetOverlappedResult(..., TRUE), and return cleanly.
	stuckPipe := instancePipeNameFor(fmt.Sprintf("stuck-srv-%d", os.Getpid()))
	stuckPtr, err := syscall.UTF16PtrFromString(stuckPipe)
	if err != nil {
		t.Fatal(err)
	}
	const (
		pipeAccessDuplex    = 0x00000003
		pipeTypeMessage     = 0x00000004
		pipeReadmodeMessage = 0x00000002
		pipeWait            = 0x00000000
	)
	srvH, _, callErr := procCreateNamedPipeW.Call(
		uintptr(unsafe.Pointer(stuckPtr)),
		pipeAccessDuplex,
		pipeTypeMessage|pipeReadmodeMessage|pipeWait,
		1, 4096, 4096, 0, 0,
	)
	if srvH == 0 || srvH == ^uintptr(0) {
		t.Fatalf("CreateNamedPipeW failed: %v", callErr)
	}
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		defer syscall.CloseHandle(syscall.Handle(srvH))
		_, _, _ = procConnectNamedPipe.Call(srvH, 0)
		var buf [256]byte
		var n uint32
		_ = syscall.ReadFile(syscall.Handle(srvH), buf[:], &n, nil)
		// Deliberately hold pipe open without sending ACK until client times out and disconnects.
		time.Sleep(350 * time.Millisecond)
		_, _, _ = procDisconnectNamedPipe.Call(srvH)
	}()

	t0 := time.Now()
	delivered, notFound := trySendToPipeTimeout(stuckPipe, []byte(`{"paths":["x.png"]}`), false, 120*time.Millisecond)
	elapsed := time.Since(t0)
	if delivered || notFound {
		t.Fatalf("expected timeout (false, false) on stalled server, got delivered=%v notFound=%v", delivered, notFound)
	}
	if elapsed < 80*time.Millisecond || elapsed > 600*time.Millisecond {
		t.Fatalf("unexpected client timeout duration: %v", elapsed)
	}
	<-srvDone
}

func TestPrintWizardABIStructAndStartupMonitorICC(t *testing.T) {
	// Verify Win32 SHELLEXECUTEINFOW struct ABI size matches Windows SDK exactly.
	wantSize := uintptr(60)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize = 112
	}
	if got := unsafe.Sizeof(shellExecuteInfoW{}); got != wantSize {
		t.Fatalf("sizeof(shellExecuteInfoW) = %d, want %d", got, wantSize)
	}
	// Empty or missing files must return error cleanly without launching any print handler.
	if err := PrintImageFile(""); err == nil {
		t.Fatal("expected error for empty PrintImageFile path")
	}
	if err := PrintImageFileWait(`C:\nonexistent-aicsiy-print-test-file-99999.png`); err == nil {
		t.Fatal("expected error for missing PrintImageFileWait path")
	}
	// Startup hwnd==0 monitor probe must resolve primary monitor device name cleanly and not panic.
	_, nits, devName := MonitorDisplayColorInfo(0)
	if nits < 80 || nits > 600 {
		t.Fatalf("MonitorDisplayColorInfo(0) returned out-of-range SDR white nits: %v", nits)
	}
	if devName == "" {
		t.Log("MonitorDisplayColorInfo(0) returned empty devName (headless session)")
	}
	_ = readMonitorGDIICCForDevice(devName)
}
