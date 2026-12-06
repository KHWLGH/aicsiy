package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"time"
)

// CrashLogDir returns the persistent directory where aicsiy writes crash & diagnostic logs.
func CrashLogDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "aicsiy", "logs")
}

// InstallCrashOutput hooks Go's runtime crash output (debug.SetCrashOutput) so panics or fatal
// runtime crashes on ANY goroutine (decoders, WIC, UI, export) are persisted to disk even under
// -H=windowsgui. Promotes any non-empty leftover crash file from a previous crashed run and returns
// a cleanup function that removes the empty runtime log on clean exit.
func InstallCrashOutput(version string) func() {
	dir := CrashLogDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return func() {}
	}
	promoteLeftoverRuntimeCrashes(dir)

	tmpName := fmt.Sprintf("crash-runtime-%d.log", os.Getpid())
	tmpPath := filepath.Join(dir, tmpName)
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return func() {}
	}
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return func() {}
	}
	_ = version
	return func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && info.Size() == 0 {
			_ = os.Remove(tmpPath)
		} else if statErr == nil && info.Size() > 0 {
			promoteRuntimeFile(dir, tmpPath)
		}
	}
}

func promoteLeftoverRuntimeCrashes(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "crash-runtime-") || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Size() == 0 {
			_ = os.Remove(full)
			continue
		}
		promoteRuntimeFile(dir, full)
	}
}

func promoteRuntimeFile(dir, src string) {
	dst := filepath.Join(dir, fmt.Sprintf("crash-%s.log", time.Now().Format("20060102-150405")))
	if err := os.Rename(src, dst); err != nil {
		return
	}
	pruneCrashLogs(dir, 20)
}

// WriteCrashReport persists a structured crash report for a recovered panic (crucial under -H=windowsgui)
// and prunes old crash logs beyond the 20 most recent files.
func WriteCrashReport(recovered any, version string) string {
	dir := CrashLogDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	now := time.Now()
	name := fmt.Sprintf("crash-%s.log", now.Format("20060102-150405"))
	path := filepath.Join(dir, name)
	var b strings.Builder
	fmt.Fprintf(&b, "aicsiy Crash Report\n")
	fmt.Fprintf(&b, "Time:    %s\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "Version: %s\n", version)
	fmt.Fprintf(&b, "Runtime: %s/%s (%s)\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "Panic:   %v\n\n", recovered)
	b.Write(debug.Stack())
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return ""
	}
	pruneCrashLogs(dir, 20)
	return path
}

func pruneCrashLogs(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "crash-") && strings.HasSuffix(e.Name(), ".log") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Strings(names)
	for _, old := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(dir, old))
	}
}
