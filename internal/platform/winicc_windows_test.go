//go:build windows

package platform

import (
	"testing"
	"time"
)

func TestWindowsWCSDisplayICCAndWatcher(t *testing.T) {
	// Smoke-test MonitorDeviceName, WCS device key lookup, color directory, and MonitorDisplayColorInfo.
	devName := MonitorDeviceName(0)
	t.Logf("primary MonitorDeviceName=%q", devName)

	colorDir := windowsColorDirectory()
	if colorDir == "" {
		t.Fatal("expected non-empty Windows color directory from GetColorDirectoryW")
	}
	t.Logf("windowsColorDirectory=%q", colorDir)

	devKey := monitorWCSDeviceKey(devName)
	t.Logf("monitorWCSDeviceKey=%q", devKey)

	wcsRaw := readMonitorWCSICCForDevice(devName)
	if len(wcsRaw) > 0 && !isValidICCProfile(wcsRaw) {
		t.Fatalf("WCS returned invalid ICC profile (%d bytes)", len(wcsRaw))
	}
	t.Logf("readMonitorWCSICCForDevice len=%d", len(wcsRaw))

	icc, nits, resolvedDev := MonitorDisplayColorInfo(0)
	if nits < 80.0 || nits > 600.0 {
		t.Fatalf("unexpected SDR white nits: %v", nits)
	}
	if len(icc) > 0 && !isValidICCProfile(icc) {
		t.Fatalf("MonitorDisplayColorInfo returned invalid ICC (%d bytes)", len(icc))
	}
	t.Logf("MonitorDisplayColorInfo dev=%q nits=%.1f iccLen=%d", resolvedDev, nits, len(icc))

	// Verify WatchDisplayChanges receives WM_DISPLAYCHANGE and stops cleanly.
	fired := make(chan struct{}, 1)
	stop := WatchDisplayChanges(func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	})
	defer stop()

	var targetHWND uintptr
	dispWatchMu.Lock()
	for h := range dispWatchHandlers {
		targetHWND = h
		break
	}
	dispWatchMu.Unlock()
	if targetHWND == 0 {
		t.Fatal("expected WatchDisplayChanges to register helper window")
	}
	procPostMessageW.Call(targetHWND, wmDisplayChange, 32, 0)
	select {
	case <-fired:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for WM_DISPLAYCHANGE callback")
	}

	stop()
	// Second stop must be a safe idempotent no-op.
	stop()
}
