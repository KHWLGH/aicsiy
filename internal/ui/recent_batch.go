package ui

import (
	"slices"
	"strings"
	"sync"
	"time"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

const (
	recentIdle = 220 * time.Millisecond
	// Keep spare candidates for files that disappear before validation.
	recentBatchLimit = 64
)

type recentBatch struct {
	once  sync.Once
	path  string
	async bool
	host  app.WindowHost

	mu       sync.Mutex
	writer   sync.Mutex
	timer    *time.Timer
	due      time.Time
	revision uint64
	clear    bool
	pending  []platform.RecentItem // newest first, including any in-flight batch
	saved    []platform.RecentItem
	loaded   bool
	loading  bool
}

func (a *AppUI) recents() *recentBatch {
	b := &a.recentBatch
	b.once.Do(func() {
		// Resolving portable mode probes the filesystem. Do it once per window.
		b.path = a.effectiveRecentPath()
		b.async = a.shellExtras() != nil || a.asyncOffloadForce
		if a.State != nil {
			b.host = a.State.Host
		}
	})
	return b
}

func (a *AppUI) recordRecentAsync(target string) {
	a.recordRecent(target, "")
}

func (a *AppUI) recordRecent(target, editedBookmark string) {
	b := a.recents()
	var progress *platform.ReadingProgress
	if book, entry, ok := archive.SplitVirtualPath(target); ok && a.State != nil {
		pl := a.State.Playlist
		if pl != nil && pl.IsArchive() && !pl.IsArchiveEncrypted() && platform.EqualPath(book, pl.ArchivePath()) {
			progress = &platform.ReadingProgress{
				Entry: entry, Page: pl.Index() + 1, Total: pl.Len(),
				Size: a.bookSize, Modified: a.bookModified, Bookmarks: slices.Clone(a.pageBookmarks),
			}
		}
	}
	target = archive.ContainerPath(strings.TrimSpace(target))
	if b.path == "" || target == "" {
		return
	}
	b.mu.Lock()
	// Promote in memory even if the writer is blocked or the store is offline.
	i := slices.IndexFunc(b.pending, func(it platform.RecentItem) bool { return platform.EqualPath(it.Path, target) })
	now := time.Now()
	if progress != nil {
		progress.UpdatedAt = now.UnixNano()
		if i >= 0 && b.pending[i].Reading != nil {
			progress.EditedBookmarks = b.pending[i].Reading.EditedBookmarks
		}
		if editedBookmark != "" && !slices.Contains(progress.EditedBookmarks, editedBookmark) {
			progress.EditedBookmarks = append(slices.Clone(progress.EditedBookmarks), editedBookmark)
		}
	}
	if i < 0 {
		if len(b.pending) < recentBatchLimit {
			b.pending = append(b.pending, platform.RecentItem{})
		}
		i = len(b.pending) - 1
	}
	copy(b.pending[1:], b.pending[:i])
	b.pending[0] = platform.RecentItem{Path: target, OpenedAt: now.Unix(), Reading: progress}
	b.revision++
	if !b.async {
		b.mu.Unlock()
		b.flush(true)
		return
	}
	b.due = now.Add(recentIdle)
	if b.timer == nil {
		b.timer = time.AfterFunc(recentIdle, b.run)
	} else {
		b.timer.Reset(recentIdle)
	}
	b.mu.Unlock()
}

func (b *recentBatch) run() {
	if b.flush(false) && b.host != nil {
		b.host.Update(func() {})
	}
}

// FlushRecent waits for any in-flight work and persists the last burst before exit.
func (a *AppUI) FlushRecent() {
	a.recentBatch.flush(true)
}

// Serialize disk operations before taking work, so even a delayed timer sees
// any intervening clear. Leave the batch visible to snapshots during I/O.
func (b *recentBatch) flush(force bool) bool {
	b.writer.Lock()
	defer b.writer.Unlock()
	b.mu.Lock()
	// A callback can already be running when a later display resets the timer.
	if (!b.clear && len(b.pending) == 0) || (!force && time.Now().Before(b.due)) {
		b.mu.Unlock()
		return false
	}
	if b.timer != nil {
		b.timer.Stop()
	}
	batch, reset, revision := slices.Clone(b.pending), b.clear, b.revision
	b.mu.Unlock()

	items, err := platform.RecordRecentBatchAt(b.path, batch, reset)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil || b.revision != revision {
		// Keep the latest batch and any clear for the next idle or exit flush.
		return false
	}
	b.pending, b.clear = nil, false
	b.saved, b.loaded = items, true
	return true
}

func (a *AppUI) recentSnapshot() []platform.RecentItem {
	b := a.recents()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.loaded && !b.loading && b.path != "" {
		if !b.async {
			b.saved, b.loaded = platform.LoadRecentAt(b.path), true
		} else {
			b.loading = true
			go func() {
				items := platform.LoadRecentAt(b.path)
				b.mu.Lock()
				if !b.loaded { // A clear or a newer write takes precedence.
					b.saved, b.loaded = items, true
				}
				b.loading = false
				b.mu.Unlock()
				if b.host != nil {
					b.host.Update(func() {})
				}
			}()
		}
	}
	if len(b.pending) == 0 {
		return slices.Clone(b.saved)
	}
	return platform.PreviewRecent(slices.Concat(b.pending, b.saved))
}

func (a *AppUI) clearRecentHistory(c *myui.Context) {
	a.pageBookmarks = nil
	b := a.recents()
	b.mu.Lock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.revision++
	b.due = time.Time{}
	b.pending, b.saved = nil, nil
	b.loaded = true
	b.clear = b.path != ""
	b.mu.Unlock()
	if b.async {
		go b.run()
	} else {
		b.flush(true)
	}
	a.notify(c, a.tr().ToastRecentCleared)
}
