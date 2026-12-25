package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// MaxRecentItems caps the number of persisted recently opened files/folders in recent.json.
const MaxRecentItems = 10

// RecentItem records one recently opened file, archive, or directory.
type RecentItem struct {
	Path     string `json:"path"`
	IsDir    bool   `json:"is_dir,omitempty"`
	OpenedAt int64  `json:"opened_at"`
}

var recentMu sync.Mutex

// DefaultRecentPath returns the persistent recent.json path following AppDataDir() / portable.txt policy.
func DefaultRecentPath() string {
	dir := AppDataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "recent.json")
}

// LoadRecent loads up to MaxRecentItems existing recent items from DefaultRecentPath().
func LoadRecent() []RecentItem {
	return LoadRecentAt(DefaultRecentPath())
}

// LoadRecentAt loads recent items from storePath, deduplicating, capping to MaxRecentItems,
// and filtering out paths that no longer exist on disk.
func LoadRecentAt(storePath string) []RecentItem {
	if storePath == "" {
		return nil
	}
	recentMu.Lock()
	defer recentMu.Unlock()
	return readAndCleanRecentLocked(storePath)
}

// RecordRecent adds or promotes target to the top of DefaultRecentPath()'s recent list.
func RecordRecent(target string) ([]RecentItem, error) {
	return RecordRecentAt(DefaultRecentPath(), target)
}

// RecordRecentAt adds or promotes target to the top of storePath's recent list,
// deduplicating (case-insensitive on Windows), filtering deleted entries, and capping at MaxRecentItems.
func RecordRecentAt(storePath, target string) ([]RecentItem, error) {
	if storePath == "" {
		return nil, nil
	}
	cleanTarget := normalizeRecentTarget(target)
	if cleanTarget == "" {
		return LoadRecentAt(storePath), nil
	}
	abs, err := filepath.Abs(cleanTarget)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}

	recentMu.Lock()
	defer recentMu.Unlock()

	existing := readAndCleanRecentLocked(storePath)
	out := make([]RecentItem, 0, min(len(existing)+1, MaxRecentItems))
	out = append(out, RecentItem{
		Path:     abs,
		IsDir:    info.IsDir(),
		OpenedAt: time.Now().Unix(),
	})
	for _, item := range existing {
		if EqualPath(item.Path, abs) {
			continue
		}
		out = append(out, item)
		if len(out) >= MaxRecentItems {
			break
		}
	}
	if err := writeRecentAtomicLocked(storePath, out); err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveRecent removes target from DefaultRecentPath()'s recent list.
func RemoveRecent(target string) ([]RecentItem, error) {
	return RemoveRecentAt(DefaultRecentPath(), target)
}

// RemoveRecentAt removes target from storePath's recent list and writes back atomically.
func RemoveRecentAt(storePath, target string) ([]RecentItem, error) {
	if storePath == "" {
		return nil, nil
	}
	cleanTarget := normalizeRecentTarget(target)
	if abs, err := filepath.Abs(cleanTarget); err == nil && cleanTarget != "" {
		cleanTarget = abs
	}

	recentMu.Lock()
	defer recentMu.Unlock()

	existing := readAndCleanRecentLocked(storePath)
	out := make([]RecentItem, 0, len(existing))
	for _, item := range existing {
		if cleanTarget != "" && EqualPath(item.Path, cleanTarget) {
			continue
		}
		out = append(out, item)
	}
	if err := writeRecentAtomicLocked(storePath, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ClearRecent clears all persisted recent items at DefaultRecentPath().
func ClearRecent() error {
	return ClearRecentAt(DefaultRecentPath())
}

// ClearRecentAt empties the persisted recent list at storePath atomically.
func ClearRecentAt(storePath string) error {
	if storePath == "" {
		return nil
	}
	recentMu.Lock()
	defer recentMu.Unlock()
	return writeRecentAtomicLocked(storePath, []RecentItem{})
}

func normalizeRecentTarget(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip virtual archive suffix ("archive.cbz|001.jpg" -> "archive.cbz") so archives are recorded cleanly.
	if sep := strings.IndexByte(s, '|'); sep >= 0 {
		s = strings.TrimSpace(s[:sep])
	}
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

func readAndCleanRecentLocked(storePath string) []RecentItem {
	raw, err := os.ReadFile(storePath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var items []RecentItem
	if err := json.Unmarshal(raw, &items); err != nil {
		// Backward-tolerant fallback in case a hand-edited JSON array of plain path strings exists.
		var plain []string
		if err2 := json.Unmarshal(raw, &plain); err2 != nil {
			return nil
		}
		for _, p := range plain {
			items = append(items, RecentItem{Path: p})
		}
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]RecentItem, 0, min(len(items), MaxRecentItems))
	for _, it := range items {
		p := normalizeRecentTarget(it.Path)
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		key := PathKey(p)
		if _, dup := seen[key]; dup {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue // Filter deleted/missing entries automatically.
		}
		seen[key] = struct{}{}
		it.Path = p
		it.IsDir = info.IsDir()
		out = append(out, it)
		if len(out) >= MaxRecentItems {
			break
		}
	}
	return out
}

func writeRecentAtomicLocked(storePath string, items []RecentItem) error {
	dir := filepath.Dir(storePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if items == nil {
		items = []RecentItem{}
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".recent-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(tmpPath, 0o644)
	var renameErr error
	for attempt := 0; attempt < 6; attempt++ {
		if renameErr = os.Rename(tmpPath, storePath); renameErr == nil {
			return nil
		}
		if attempt+1 < 6 {
			time.Sleep(15 * time.Millisecond)
		}
	}
	_ = os.Remove(tmpPath)
	return renameErr
}
