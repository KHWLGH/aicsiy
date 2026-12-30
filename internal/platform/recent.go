package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxRecentItems caps the number of persisted recently opened files/folders in recent.json.
const MaxRecentItems = 10

// ReadingProgress uses inner names so a new sort order cannot change the saved page.
type ReadingProgress struct {
	Size      int64    `json:"size,omitempty"`
	Modified  int64    `json:"modified,omitempty"`
	Entry     string   `json:"entry"`
	Page      int      `json:"page"`
	Total     int      `json:"total"`
	Bookmarks []string `json:"bookmarks,omitempty"`
	UpdatedAt int64    `json:"updated_at_ns,omitempty"`

	// Only explicit bookmark edits should replace another window's choices.
	EditedBookmarks []string `json:"-"`
}

// MergeReading applies queued page and bookmark changes to the latest saved
// copy. A delayed idle flush can arrive after a more recent page turn.
func (p *ReadingProgress) MergeReading(saved *ReadingProgress) *ReadingProgress {
	if p == nil || p.UpdatedAt == 0 {
		return p
	}
	merged := *p
	merged.EditedBookmarks = nil
	merged.Bookmarks = nil
	if saved != nil {
		if saved.UpdatedAt > p.UpdatedAt {
			merged = *saved
		}
		merged.Bookmarks = slices.Clone(saved.Bookmarks)
	}
	for _, entry := range p.EditedBookmarks {
		i := slices.Index(merged.Bookmarks, entry)
		if slices.Contains(p.Bookmarks, entry) {
			if i < 0 {
				merged.Bookmarks = append(merged.Bookmarks, entry)
			}
		} else if i >= 0 {
			merged.Bookmarks = slices.Delete(merged.Bookmarks, i, i+1)
		}
	}
	return &merged
}

// RecentItem records one recently opened file, archive, or directory.
type RecentItem struct {
	Reading  *ReadingProgress `json:"reading,omitempty"`
	Path     string           `json:"path"`
	IsDir    bool             `json:"is_dir,omitempty"`
	OpenedAt int64            `json:"opened_at"`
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

// RecentReadingAt loads only the requested archive, without probing unrelated drives.
func RecentReadingAt(storePath, path string) *ReadingProgress {
	if storePath == "" {
		return nil
	}
	recentMu.Lock()
	defer recentMu.Unlock()
	return recentReading(readRecentLocked(storePath), path)
}

func recentReading(items []RecentItem, path string) *ReadingProgress {
	for _, item := range items {
		if EqualPath(item.Path, path) {
			return item.Reading
		}
	}
	return nil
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

	return saveRecentAt(storePath, []RecentItem{{
		Path:     abs,
		IsDir:    info.IsDir(),
		OpenedAt: time.Now().Unix(),
	}}, false)
}

// RecordRecentBatchAt promotes a newest-first batch in one atomic write.
// When reset is set, only opens after the clear are eligible for the new list.
func RecordRecentBatchAt(storePath string, opened []RecentItem, reset bool) ([]RecentItem, error) {
	if storePath == "" {
		return nil, nil
	}
	items := appendRecent(nil, opened, true)
	if len(items) == 0 && !reset {
		return LoadRecentAt(storePath), nil
	}
	return saveRecentAt(storePath, items, reset)
}

func saveRecentAt(storePath string, out []RecentItem, reset bool) ([]RecentItem, error) {
	recentMu.Lock()
	defer recentMu.Unlock()
	unlock, err := lockRecentStore(storePath)
	if err != nil {
		return nil, err
	}
	defer unlock()

	var existing []RecentItem
	if !reset {
		existing = readRecentLocked(storePath)
	}
	for i, item := range out {
		if item.Reading == nil {
			continue
		}
		out[i].Reading = item.Reading.MergeReading(recentReading(existing, item.Path))
	}
	if len(out) < MaxRecentItems {
		out = appendRecent(out, existing, true)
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

	unlock, err := lockRecentStore(storePath)
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	_, err := RecordRecentBatchAt(storePath, nil, true)
	return err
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
	return appendRecent(nil, readRecentLocked(storePath), true)
}

func readRecentLocked(storePath string) []RecentItem {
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
	return items
}

// PreviewRecent normalizes and deduplicates pending and saved entries without
// filesystem checks while a background write is outstanding.
func PreviewRecent(items []RecentItem) []RecentItem {
	return appendRecent(nil, items, false)
}

func appendRecent(out, items []RecentItem, checkFiles bool) []RecentItem {
	if len(items) == 0 {
		return out
	}
	if out == nil {
		out = make([]RecentItem, 0, min(len(items), MaxRecentItems))
	}
	seen := make(map[string]struct{}, MaxRecentItems)
	for _, it := range out {
		seen[PathKey(it.Path)] = struct{}{}
	}
	for _, it := range items {
		p := normalizeRecentTarget(it.Path)
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
		}
		key := PathKey(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if checkFiles {
			info, err := os.Stat(p)
			if err != nil {
				continue // Filter deleted/missing entries automatically.
			}
			it.IsDir = info.IsDir()
		}
		it.Path = p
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
