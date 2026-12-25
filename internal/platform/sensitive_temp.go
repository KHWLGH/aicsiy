package platform

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	sensitiveWipeChunkBytes = 64 << 10
	sensitiveWipeMaxBytes   = 256 << 20
)

var (
	sensitiveTempMu    sync.Mutex
	sensitiveTempPaths = make(map[string]string) // PathKey(clean) -> clean path
)

// RegisterSensitiveTempFile records a temporary file containing sensitive plaintext
// (such as clipboard PNGs materialized from encrypted archives) so CleanupSensitiveTempFiles
// overwrites its bytes with zeros and removes it before process exit.
func RegisterSensitiveTempFile(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	clean := filepath.Clean(path)
	key := PathKey(clean)
	sensitiveTempMu.Lock()
	sensitiveTempPaths[key] = clean
	sensitiveTempMu.Unlock()
}

// CleanupSensitiveTempFiles securely overwrites every registered sensitive temporary file
// with zero bytes and removes it from disk. Safe to call multiple times (idempotent).
func CleanupSensitiveTempFiles() {
	sensitiveTempMu.Lock()
	if len(sensitiveTempPaths) == 0 {
		sensitiveTempMu.Unlock()
		return
	}
	paths := make([]string, 0, len(sensitiveTempPaths))
	for _, p := range sensitiveTempPaths {
		paths = append(paths, p)
	}
	clear(sensitiveTempPaths)
	sensitiveTempMu.Unlock()

	for _, p := range paths {
		secureWipeAndRemove(p)
	}
}

func overwriteFileWithZeros(path string) {
	fi, err := os.Lstat(path)
	if err != nil || fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return
	}
	sz := fi.Size()
	if sz <= 0 {
		return
	}
	if sz > sensitiveWipeMaxBytes {
		sz = sensitiveWipeMaxBytes
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return
	}
	zeros := make([]byte, min(int64(sensitiveWipeChunkBytes), sz))
	for rem := sz; rem > 0; {
		n := min(rem, int64(len(zeros)))
		if _, werr := f.Write(zeros[:n]); werr != nil {
			break
		}
		rem -= n
	}
	_ = f.Sync()
	_ = f.Close()
}

func secureWipeAndRemove(path string) {
	fi, err := os.Lstat(path)
	if err != nil {
		return
	}
	if fi.IsDir() {
		return
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		overwriteFileWithZeros(path)
	}
	_ = os.Remove(path)
}
