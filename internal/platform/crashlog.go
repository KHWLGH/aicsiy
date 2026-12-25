package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CrashLogDir returns the persistent directory where aicsiy writes crash & diagnostic logs.
// Respects portable mode automatically via AppDataDir().
func CrashLogDir() string {
	return filepath.Join(AppDataDir(), "logs")
}

// InstallCrashOutput hooks Go's runtime crash output (debug.SetCrashOutput) so panics or fatal
// runtime crashes on ANY goroutine (decoders, WIC, UI, export) are persisted to disk even under
// -H=windowsgui. Promotes any non-empty leftover crash file from a previous crashed run and returns
// a cleanup function that removes the empty runtime log on clean exit.
func InstallCrashOutput() func() {
	dir := CrashLogDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return func() {}
	}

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
	// Promote/prune leftover crash files from dead prior PIDs asynchronously off the cold-start critical path.
	go func() {
		promoteLeftoverRuntimeCrashes(dir)
		pruneCrashLogs(dir, 20)
	}()
	return func() {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && info.Size() == 0 {
			_ = os.Remove(tmpPath)
		} else if statErr == nil && info.Size() > 0 {
			promoteRuntimeFile(dir, tmpPath, os.Getpid())
		}
	}
}

func parseRuntimeCrashPID(name string) (int, bool) {
	if !strings.HasPrefix(name, "crash-runtime-") || !strings.HasSuffix(name, ".log") {
		return 0, false
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(name, "crash-runtime-"), ".log")
	pid, err := strconv.Atoi(raw)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func promoteLeftoverRuntimeCrashes(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	myPID := os.Getpid()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		pid, ok := parseRuntimeCrashPID(e.Name())
		if !ok || pid == myPID || isCrashPIDAlive(pid) {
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
		promoteRuntimeFile(dir, full, pid)
	}
}

func promoteRuntimeFile(dir, src string, pid int) {
	stamp := time.Now().Format("20060102-150405")
	base := fmt.Sprintf("crash-%s-%d", stamp, pid)
	dst := filepath.Join(dir, base+".log")
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			break
		}
		dst = filepath.Join(dir, fmt.Sprintf("%s-%d.log", base, suffix))
	}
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
