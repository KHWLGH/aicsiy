//go:build darwin || linux

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type ipcPayload struct {
	Paths  []string `json:"paths,omitempty"`
	Action string   `json:"action,omitempty"`
}

const maxUnixIPCPayloadBytes = 2 << 20

var (
	activeUnixInstMu  sync.Mutex
	activeUnixInstDir string
	activeUnixInstID  string
)

func ensurePrivateUnixDir(dir string) bool {
	if dir == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Uid != uint32(os.Getuid()) {
		return false
	}
	_ = os.Chmod(dir, 0o700)
	return true
}

func defaultUnixInstanceDir() string {
	uid := strconv.Itoa(os.Getuid())
	// Keep Unix domain socket paths well below macOS's 104-byte sun_path limit.
	var candidates []string
	if rt := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); rt != "" && filepath.IsAbs(rt) {
		candidates = append(candidates, filepath.Join(rt, "aicsiy-ipc-"+uid))
	}
	candidates = append(candidates, filepath.Join("/tmp", "aicsiy-"+uid))
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		candidates = append(candidates, filepath.Join(cacheDir, "aicsiy", "ipc"))
	}
	for _, cand := range candidates {
		// Leave room for "/<pid>.sock" (up to ~18 bytes) inside the 104-byte sun_path cap.
		if len(filepath.Join(cand, "99999999.sock")) >= 100 {
			continue
		}
		if ensurePrivateUnixDir(cand) {
			return cand
		}
	}
	return filepath.Join("/tmp", "aicsiy-"+uid)
}

func unixSocketPathFor(dir, id string) string {
	return filepath.Join(dir, id+".sock")
}

func writeUnixInstanceMarker(dir, id string) {
	if dir == "" || id == "" {
		return
	}
	if !ensurePrivateUnixDir(dir) {
		return
	}
	payload := fmt.Sprintf("%d", time.Now().UnixNano())
	_ = os.WriteFile(filepath.Join(dir, id+".inst"), []byte(payload), 0o600)
}

func removeUnixInstanceArtifacts(dir, id string) {
	if dir == "" || id == "" {
		return
	}
	_ = os.Remove(filepath.Join(dir, id+".inst"))
	_ = os.Remove(unixSocketPathFor(dir, id))
}

func isUnixPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// MarkInstanceActive updates the MRU timestamp marker so subsequent Finder/file-manager opens
// route cleanly to the most-recently-focused window.
func MarkInstanceActive() {
	activeUnixInstMu.Lock()
	dir, id := activeUnixInstDir, activeUnixInstID
	activeUnixInstMu.Unlock()
	if dir != "" && id != "" {
		writeUnixInstanceMarker(dir, id)
	}
}

// BeginInstanceBootstrap serializes simultaneous cold-start launches via an exclusive flock
// in the private per-user IPC directory and forwards to an already-running instance when tryForward is true.
func BeginInstanceBootstrap(tryForward bool, paths []string, action string) (forwarded bool, release func()) {
	noop := func() {}
	dir := defaultUnixInstanceDir()
	var f *os.File
	if ensurePrivateUnixDir(dir) {
		lockPath := filepath.Join(dir, "launch.lock")
		if lf, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			deadline := time.Now().Add(1500 * time.Millisecond)
			locked := false
			for {
				if ferr := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); ferr == nil {
					locked = true
					break
				}
				if time.Now().After(deadline) {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if locked {
				f = lf
			} else {
				_ = lf.Close()
			}
		}
	}

	var relOnce sync.Once
	rel := func() {
		relOnce.Do(func() {
			if f != nil {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}
		})
	}
	if tryForward && tryForwardUnixInDir(dir, strconv.Itoa(os.Getpid()), paths, action) {
		rel()
		return true, noop
	}
	return false, rel
}

func tryForwardUnixInDir(dir, skipID string, paths []string, action string) bool {
	if len(paths) == 0 && action == "" {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return false
	}
	type candidate struct {
		id         string
		markerPath string
		ts         int64
	}
	cands := make([]candidate, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".inst") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".inst")
		if id == "" || id == skipID {
			continue
		}
		full := filepath.Join(dir, e.Name())
		var ts int64
		if b, err := os.ReadFile(full); err == nil {
			ts, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
		if ts == 0 {
			if info, err := e.Info(); err == nil {
				ts = info.ModTime().UnixNano()
			}
		}
		cands = append(cands, candidate{id: id, markerPath: full, ts: ts})
	}
	if len(cands) == 0 {
		return false
	}
	sort.Slice(cands, func(i, j int) bool {
		return cands[i].ts > cands[j].ts
	})

	raw, err := json.Marshal(ipcPayload{Paths: paths, Action: action})
	if err != nil {
		return false
	}
	for _, c := range cands {
		if pid, perr := strconv.Atoi(c.id); perr == nil && pid > 0 && !isUnixPIDAlive(pid) {
			removeUnixInstanceArtifacts(dir, c.id)
			continue
		}
		if sendUnixIPCMessage(unixSocketPathFor(dir, c.id), raw, 1500*time.Millisecond) {
			return true
		}
		if pid, perr := strconv.Atoi(c.id); perr == nil && pid > 0 && !isUnixPIDAlive(pid) {
			removeUnixInstanceArtifacts(dir, c.id)
		}
	}
	return false
}

func sendUnixIPCMessage(sockPath string, raw []byte, timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	conn, err := net.DialTimeout("unix", sockPath, timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))

	if _, err := conn.Write(raw); err != nil {
		return false
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	var ack [8]byte
	n, _ := conn.Read(ack[:])
	return n >= 2 && ack[0] == 'O' && ack[1] == 'K'
}

// StartInstanceListener listens on a private per-instance Unix domain socket (mode 0600).
func StartInstanceListener(onIncoming func(paths []string, action string)) func() {
	dir := defaultUnixInstanceDir()
	id := strconv.Itoa(os.Getpid())
	activeUnixInstMu.Lock()
	activeUnixInstDir = dir
	activeUnixInstID = id
	activeUnixInstMu.Unlock()
	return startUnixInstanceListenerWithID(dir, id, onIncoming)
}

func startUnixInstanceListenerWithID(dir, id string, onIncoming func(paths []string, action string)) func() {
	if onIncoming == nil || !ensurePrivateUnixDir(dir) {
		return func() {}
	}
	sockPath := unixSocketPathFor(dir, id)
	// Remove any stale socket left by a crashed run with the same PID.
	if _, err := os.Lstat(sockPath); err == nil {
		_ = os.Remove(sockPath)
	}
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return func() {}
	}
	_ = os.Chmod(sockPath, 0o600)
	writeUnixInstanceMarker(dir, id)

	var stopped atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			removeUnixInstanceArtifacts(dir, id)
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				if stopped.Load() {
					return
				}
				return
			}
			handleUnixIPCConn(conn, onIncoming)
		}
	}()

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			stopped.Store(true)
			removeUnixInstanceArtifacts(dir, id)
			_ = ln.Close()
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
			}
		})
	}
}

func handleUnixIPCConn(conn net.Conn, onIncoming func(paths []string, action string)) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1000 * time.Millisecond))
	data, err := io.ReadAll(io.LimitReader(conn, maxUnixIPCPayloadBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxUnixIPCPayloadBytes {
		return
	}
	var msg ipcPayload
	if json.Unmarshal(data, &msg) != nil || (len(msg.Paths) == 0 && msg.Action == "") {
		return
	}
	_, _ = conn.Write([]byte("OK"))
	onIncoming(msg.Paths, msg.Action)
}
