package platform

import (
	"os"
	"strings"
	"sync"
	"time"
)

const (
	minICCProfileBytes = 132
	maxICCProfileBytes = 16 << 20
)

// isValidICCProfile verifies the minimum ICC header length and the mandatory "acsp"
// signature at bytes 36..40 (ICC.1 specification).
func isValidICCProfile(raw []byte) bool {
	return len(raw) >= minICCProfileBytes &&
		len(raw) <= maxICCProfileBytes &&
		string(raw[36:40]) == "acsp"
}

type cachedICCEntry struct {
	size    int64
	modTime time.Time
	raw     []byte
}

var (
	iccFileCacheMu sync.Mutex
	iccFileCache   = make(map[string]cachedICCEntry)
)

// readICCProfileFileCached reads and validates an ICC profile from disk, reusing the
// cached bytes when path, size, and mtime are unchanged so periodic display topology
// checks perform zero file reads on steady-state displays.
func readICCProfileFileCached(path string) []byte {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() < minICCProfileBytes || info.Size() > maxICCProfileBytes {
		return nil
	}

	key := PathKey(path)
	iccFileCacheMu.Lock()
	if ent, ok := iccFileCache[key]; ok && ent.size == info.Size() && ent.modTime.Equal(info.ModTime()) {
		raw := ent.raw
		iccFileCacheMu.Unlock()
		return raw
	}
	iccFileCacheMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil || !isValidICCProfile(raw) {
		return nil
	}

	iccFileCacheMu.Lock()
	if len(iccFileCache) >= 16 {
		clear(iccFileCache)
	}
	iccFileCache[key] = cachedICCEntry{
		size:    info.Size(),
		modTime: info.ModTime(),
		raw:     raw,
	}
	iccFileCacheMu.Unlock()
	return raw
}

// parseColormgrDisplayProfilePath extracts the active display ICC profile path from
// `colormgr get-devices-by-kind display` output. Used on Linux and tested cross-platform.
func parseColormgrDisplayProfilePath(out string) string {
	lines := strings.Split(out, "\n")
	var firstFilename string
	inEnabledDevice := false
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "Object Path:") {
			inEnabledDevice = true
			continue
		}
		if strings.HasPrefix(line, "Enabled:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "Enabled:"))
			if strings.EqualFold(val, "No") || strings.EqualFold(val, "false") {
				inEnabledDevice = false
			}
			continue
		}
		if !inEnabledDevice {
			continue
		}
		if strings.HasPrefix(line, "Filename:") {
			p := strings.TrimSpace(strings.TrimPrefix(line, "Filename:"))
			if p == "" || p == "(none)" {
				continue
			}
			low := strings.ToLower(p)
			if strings.HasSuffix(low, ".icc") || strings.HasSuffix(low, ".icm") {
				if firstFilename == "" {
					firstFilename = p
				}
				return p
			}
		}
	}
	return firstFilename
}
