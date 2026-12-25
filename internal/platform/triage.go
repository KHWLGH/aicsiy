package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TriageItem records a single completed file move or copy operation for undo support.
type TriageItem struct {
	SrcPath string
	DstPath string
}

// TriageBatchRecord captures one batch of quick-triage file moves or copies so Ctrl+Z can revert it.
type TriageBatchRecord struct {
	DestDir   string
	CopyMode  bool
	Items     []TriageItem
	Timestamp time.Time
}

// TriageUndoStack is a bounded LIFO stack of TriageBatchRecord entries for Ctrl+Z triage undo.
type TriageUndoStack struct {
	mu      sync.Mutex
	records []TriageBatchRecord
	maxLen  int
}

// NewTriageUndoStack creates a bounded undo stack (default capacity 32 when maxLen <= 0).
func NewTriageUndoStack(maxLen int) *TriageUndoStack {
	if maxLen <= 0 {
		maxLen = 32
	}
	return &TriageUndoStack{maxLen: maxLen}
}

// Push records a non-empty triage batch onto the undo stack.
func (s *TriageUndoStack) Push(rec TriageBatchRecord) {
	if s == nil || len(rec.Items) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) >= s.maxLen {
		copy(s.records, s.records[1:])
		s.records[len(s.records)-1] = rec
		return
	}
	s.records = append(s.records, rec)
}

// Pop removes and returns the most recent triage batch from the stack.
func (s *TriageUndoStack) Pop() (TriageBatchRecord, bool) {
	if s == nil {
		return TriageBatchRecord{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return TriageBatchRecord{}, false
	}
	last := s.records[len(s.records)-1]
	s.records[len(s.records)-1] = TriageBatchRecord{}
	s.records = s.records[:len(s.records)-1]
	return last, true
}

// Peek returns the most recent triage batch without removing it.
func (s *TriageUndoStack) Peek() (TriageBatchRecord, bool) {
	if s == nil {
		return TriageBatchRecord{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return TriageBatchRecord{}, false
	}
	return s.records[len(s.records)-1], true
}

// Len returns the number of undoable triage batches currently stored.
func (s *TriageUndoStack) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}

// Clear empties the undo stack.
func (s *TriageUndoStack) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.records = nil
	s.mu.Unlock()
}

// MoveOrCopyToFolder moves (copyMode=false) or copies (copyMode=true) srcPaths into destDir.
// Existing destination filenames are never overwritten: collisions auto-increment ("photo (1).jpg").
// Moves automatically fall back to atomic copy+sync+remove across different volumes/drives.
// Any completed items are returned in TriageBatchRecord even if a later file returns an error.
func MoveOrCopyToFolder(srcPaths []string, destDir string, copyMode bool) (TriageBatchRecord, error) {
	rec := TriageBatchRecord{
		CopyMode:  copyMode,
		Timestamp: time.Now(),
	}
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		return rec, errors.New("destination folder is empty")
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return rec, err
	}
	if info, err := os.Stat(absDest); err == nil {
		if !info.IsDir() {
			return rec, fmt.Errorf("destination is not a directory: %s", absDest)
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(absDest, 0o755); err != nil {
			return rec, err
		}
	} else {
		return rec, err
	}
	rec.DestDir = absDest

	seen := make(map[string]struct{}, len(srcPaths))
	var errs []error

	for _, raw := range srcPaths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.IndexByte(raw, '|') >= 0 {
			errs = append(errs, fmt.Errorf("cannot triage archive entry directly: %s", raw))
			continue
		}
		absSrc, err := filepath.Abs(raw)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		key := PathKey(absSrc)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		info, err := os.Stat(absSrc)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if info.IsDir() {
			errs = append(errs, fmt.Errorf("source is a directory: %s", absSrc))
			continue
		}
		// Moving a file into its own containing folder is a safe no-op.
		if !copyMode && EqualPath(filepath.Dir(absSrc), absDest) {
			continue
		}

		dst, err := uniqueDestPath(absDest, filepath.Base(absSrc))
		if err != nil {
			errs = append(errs, err)
			continue
		}

		if copyMode {
			if err := copyFileAtomic(absSrc, dst, info); err != nil {
				errs = append(errs, err)
				continue
			}
		} else {
			if err := moveFileSafe(absSrc, dst, info); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		rec.Items = append(rec.Items, TriageItem{
			SrcPath: absSrc,
			DstPath: dst,
		})
	}

	return rec, errors.Join(errs...)
}

// UndoTriageBatch reverts a prior MoveOrCopyToFolder batch (in reverse order):
// - For move batches: restores each DstPath back to SrcPath (auto-incrementing if SrcPath was later occupied).
// - For copy batches: removes each created copy DstPath cleanly.
func UndoTriageBatch(rec TriageBatchRecord) error {
	if len(rec.Items) == 0 {
		return nil
	}
	var errs []error
	for i := len(rec.Items) - 1; i >= 0; i-- {
		it := rec.Items[i]
		if it.DstPath == "" {
			continue
		}
		if rec.CopyMode {
			if err := os.Remove(it.DstPath); err != nil && !os.IsNotExist(err) {
				errs = append(errs, err)
			}
			continue
		}
		info, err := os.Stat(it.DstPath)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		srcDir := filepath.Dir(it.SrcPath)
		if err := os.MkdirAll(srcDir, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		target := it.SrcPath
		if _, err := os.Lstat(target); err == nil {
			// Never overwrite a newer file created at the original path.
			alt, uerr := uniqueDestPath(srcDir, filepath.Base(it.SrcPath))
			if uerr != nil {
				errs = append(errs, uerr)
				continue
			}
			target = alt
		} else if !os.IsNotExist(err) {
			errs = append(errs, err)
			continue
		}
		if err := moveFileSafe(it.DstPath, target, info); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// uniqueDestPath returns a non-colliding path inside dir for baseName ("foo.jpg", "foo (1).jpg", ...).
func uniqueDestPath(dir, baseName string) (string, error) {
	cand := filepath.Join(dir, baseName)
	if _, err := os.Lstat(cand); os.IsNotExist(err) {
		return cand, nil
	} else if err != nil {
		return "", err
	}
	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	for i := 1; i <= 10000; i++ {
		name := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		cand = filepath.Join(dir, name)
		if _, err := os.Lstat(cand); os.IsNotExist(err) {
			return cand, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("too many filename collisions for %q in %s", baseName, dir)
}

func moveFileSafe(src, dst string, srcInfo os.FileInfo) error {
	// Fast path: atomic same-volume rename.
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-volume or transient lock fallback: atomic copy + fsync + mtime preserve + remove source.
	return moveFileCrossVolume(src, dst, srcInfo)
}

func moveFileCrossVolume(src, dst string, srcInfo os.FileInfo) error {
	if err := copyFileAtomic(src, dst, srcInfo); err != nil {
		return err
	}
	var rmErr error
	for attempt := 0; attempt < 4; attempt++ {
		if rmErr = os.Remove(src); rmErr == nil || os.IsNotExist(rmErr) {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	// Failed to remove source after copy: roll back destination so we don't silently duplicate.
	_ = os.Remove(dst)
	return fmt.Errorf("move cleanup failed for %s: %w", src, rmErr)
}

func copyFileAtomic(src, dst string, srcInfo os.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if srcInfo == nil {
		if fi, statErr := in.Stat(); statErr == nil {
			srcInfo = fi
		}
	}

	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".aicsiy-triage-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if srcInfo != nil {
		_ = os.Chmod(tmpPath, srcInfo.Mode().Perm())
		mt := srcInfo.ModTime()
		if !mt.IsZero() {
			_ = os.Chtimes(tmpPath, mt, mt)
		}
	}
	// Avoid overwriting dst if created concurrently.
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("destination already exists: %s", dst)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}
