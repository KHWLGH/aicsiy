package app

import (
	"sync"
	"sync/atomic"

	"aicsiy/internal/platform"
)

// CullingFlag marks a session-only photo triage decision (zero database, zero disk writes).
type CullingFlag uint8

const (
	MarkNone   CullingFlag = iota // Unflagged (default)
	MarkPick                      // Selected / Picked (精选)
	MarkReject                    // Rejected / Marked for discard (淘汰)
)

// CullingMark holds the ephemeral session flag and 0-5 star rating of one image.
type CullingMark struct {
	Flag   CullingFlag
	Rating uint8 // 0..5
}

// IsZero reports whether the mark carries neither a flag nor a star rating.
func (m CullingMark) IsZero() bool {
	return m.Flag == MarkNone && m.Rating == 0
}

// CullingMarks stores session-level culling flags and star ratings keyed by normalized path.
// It is strictly in-memory, concurrency-safe, and never creates databases or sidecar files.
type CullingMarks struct {
	mu    sync.RWMutex
	marks map[string]CullingMark
	gen   atomic.Uint64
}

// NewCullingMarks returns an empty session culling mark table.
func NewCullingMarks() *CullingMarks {
	return &CullingMarks{
		marks: make(map[string]CullingMark),
	}
}

// Gen returns a monotonically increasing revision counter bumped on every mutation.
func (cm *CullingMarks) Gen() uint64 {
	if cm == nil {
		return 0
	}
	return cm.gen.Load()
}

// Get returns the current CullingMark for path (zero value when unmarked).
func (cm *CullingMarks) Get(path string) CullingMark {
	if cm == nil || path == "" {
		return CullingMark{}
	}
	key := platform.PathKey(path)
	cm.mu.RLock()
	m := cm.marks[key]
	cm.mu.RUnlock()
	return m
}

// Flag returns the culling flag for path.
func (cm *CullingMarks) Flag(path string) CullingFlag {
	return cm.Get(path).Flag
}

// Rating returns the 0..5 star rating for path.
func (cm *CullingMarks) Rating(path string) int {
	return int(cm.Get(path).Rating)
}

// SetFlag updates the flag of path (preserving its star rating) and returns whether it changed.
func (cm *CullingMarks) SetFlag(path string, flag CullingFlag) bool {
	if cm == nil || path == "" {
		return false
	}
	if flag > MarkReject {
		flag = MarkNone
	}
	key := platform.PathKey(path)
	cm.mu.Lock()
	if cm.marks == nil {
		cm.marks = make(map[string]CullingMark)
	}
	cur := cm.marks[key]
	if cur.Flag == flag {
		cm.mu.Unlock()
		return false
	}
	cur.Flag = flag
	if cur.IsZero() {
		delete(cm.marks, key)
	} else {
		cm.marks[key] = cur
	}
	cm.gen.Add(1)
	cm.mu.Unlock()
	return true
}

// SetRating updates the 0..5 star rating of path (preserving its flag) and returns whether it changed.
func (cm *CullingMarks) SetRating(path string, rating int) bool {
	if cm == nil || path == "" {
		return false
	}
	if rating < 0 {
		rating = 0
	} else if rating > 5 {
		rating = 5
	}
	r := uint8(rating)
	key := platform.PathKey(path)
	cm.mu.Lock()
	if cm.marks == nil {
		cm.marks = make(map[string]CullingMark)
	}
	cur := cm.marks[key]
	if cur.Rating == r {
		cm.mu.Unlock()
		return false
	}
	cur.Rating = r
	if cur.IsZero() {
		delete(cm.marks, key)
	} else {
		cm.marks[key] = cur
	}
	cm.gen.Add(1)
	cm.mu.Unlock()
	return true
}

// Clear removes both flag and star rating for path, returning whether an entry existed.
func (cm *CullingMarks) Clear(path string) bool {
	if cm == nil || path == "" {
		return false
	}
	key := platform.PathKey(path)
	cm.mu.Lock()
	_, existed := cm.marks[key]
	if existed {
		delete(cm.marks, key)
		cm.gen.Add(1)
	}
	cm.mu.Unlock()
	return existed
}

// Rename migrates any culling mark recorded under oldPath to newPath.
func (cm *CullingMarks) Rename(oldPath, newPath string) {
	if cm == nil || oldPath == "" || newPath == "" {
		return
	}
	oldKey := platform.PathKey(oldPath)
	newKey := platform.PathKey(newPath)
	if oldKey == newKey {
		return
	}
	cm.mu.Lock()
	if m, ok := cm.marks[oldKey]; ok {
		delete(cm.marks, oldKey)
		if !m.IsZero() {
			if cm.marks == nil {
				cm.marks = make(map[string]CullingMark)
			}
			cm.marks[newKey] = m
		}
		cm.gen.Add(1)
	}
	cm.mu.Unlock()
}

// ClearAll removes all session culling marks.
func (cm *CullingMarks) ClearAll() {
	if cm == nil {
		return
	}
	cm.mu.Lock()
	if len(cm.marks) > 0 {
		clear(cm.marks)
		cm.gen.Add(1)
	}
	cm.mu.Unlock()
}

// Len returns the number of images currently carrying any flag or star rating.
func (cm *CullingMarks) Len() int {
	if cm == nil {
		return 0
	}
	cm.mu.RLock()
	n := len(cm.marks)
	cm.mu.RUnlock()
	return n
}

func (s *State) cullingMarks() *CullingMarks {
	if s.CullingMarks == nil {
		s.CullingMarks = NewCullingMarks()
	}
	return s.CullingMarks
}

// CullingMark returns the session culling flag and star rating for path.
func (s *State) CullingMark(path string) CullingMark {
	if s == nil || s.CullingMarks == nil {
		return CullingMark{}
	}
	return s.CullingMarks.Get(path)
}

// SetCullingFlag sets the session flag (MarkNone / MarkPick / MarkReject) for path.
func (s *State) SetCullingFlag(path string, flag CullingFlag) bool {
	if s == nil || path == "" {
		return false
	}
	return s.cullingMarks().SetFlag(path, flag)
}

// SetCullingRating sets the session 0..5 star rating for path.
func (s *State) SetCullingRating(path string, rating int) bool {
	if s == nil || path == "" {
		return false
	}
	return s.cullingMarks().SetRating(path, rating)
}

// ClearCullingMark removes both flag and star rating for path.
func (s *State) ClearCullingMark(path string) bool {
	if s == nil || s.CullingMarks == nil || path == "" {
		return false
	}
	return s.CullingMarks.Clear(path)
}

// PickedPaths returns all playlist paths currently flagged as MarkPick, in playlist order.
func (s *State) PickedPaths() []string {
	if s == nil || s.Playlist == nil || s.CullingMarks == nil || s.CullingMarks.Len() == 0 {
		return nil
	}
	n := s.Playlist.Len()
	var out []string
	for i := 0; i < n; i++ {
		p := s.Playlist.At(i)
		if s.CullingMarks.Flag(p) == MarkPick {
			out = append(out, p)
		}
	}
	return out
}

// RatedPaths returns all playlist paths with a star rating >= minStars, in playlist order.
func (s *State) RatedPaths(minStars int) []string {
	if s == nil || s.Playlist == nil || s.CullingMarks == nil || s.CullingMarks.Len() == 0 {
		return nil
	}
	if minStars < 1 {
		minStars = 1
	}
	n := s.Playlist.Len()
	var out []string
	for i := 0; i < n; i++ {
		p := s.Playlist.At(i)
		if s.CullingMarks.Rating(p) >= minStars {
			out = append(out, p)
		}
	}
	return out
}

// CullingCounts returns the number of Picked, Rejected, and Rated (>=1 star) images in the active playlist.
func (s *State) CullingCounts() (picks, rejects, rated int) {
	if s == nil || s.Playlist == nil || s.CullingMarks == nil || s.CullingMarks.Len() == 0 {
		return 0, 0, 0
	}
	n := s.Playlist.Len()
	for i := 0; i < n; i++ {
		m := s.CullingMarks.Get(s.Playlist.At(i))
		if m.Flag == MarkPick {
			picks++
		} else if m.Flag == MarkReject {
			rejects++
		}
		if m.Rating > 0 {
			rated++
		}
	}
	return picks, rejects, rated
}
