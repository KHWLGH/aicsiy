package ui

import (
	"fmt"
	"os"
	"slices"

	"aicsiy/internal/app"
	"aicsiy/internal/archive"
	"aicsiy/internal/platform"

	myui "github.com/egoist/mygo/ui"
)

// A local page turn may still be queued. Once flushed, another window can
// update or clear the book, so read the shared store again on each open.
func (a *AppUI) readingProgress(path string) *platform.ReadingProgress {
	b := a.recents()
	b.mu.Lock()
	var pending *platform.ReadingProgress
	for _, item := range b.pending {
		if platform.EqualPath(item.Path, path) {
			pending = item.Reading
			break
		}
	}
	cleared := b.clear
	b.mu.Unlock()
	if cleared {
		return pending
	}
	saved := platform.RecentReadingAt(b.path, path)
	if pending != nil {
		return pending.MergeReading(saved)
	}
	return saved
}

func (a *AppUI) resumeArchive(pl *app.Playlist) {
	a.pageBookmarks = nil
	if pl.IsArchiveEncrypted() {
		return
	}
	a.bookSize, a.bookModified = 0, 0
	if info, err := os.Stat(pl.ArchivePath()); err == nil {
		a.bookSize, a.bookModified = info.Size(), info.ModTime().UnixNano()
	}
	progress := a.readingProgress(pl.ArchivePath())
	if progress == nil {
		return
	}
	for _, entry := range progress.Bookmarks {
		if pl.IndexOf(archive.JoinVirtualPath(pl.ArchivePath(), entry)) >= 0 {
			a.pageBookmarks = append(a.pageBookmarks, entry)
		}
	}
	index := pl.IndexOf(archive.JoinVirtualPath(pl.ArchivePath(), progress.Entry))
	if index < 0 {
		a.pushToast(a.tr().ArchivePageMissing)
		return
	}
	pl.Jump(index)
	if index > 0 || (progress.Modified != 0 && (progress.Modified != a.bookModified || progress.Size != a.bookSize)) {
		a.pushToast(fmt.Sprintf(a.tr().ArchiveResumeFmt, index+1, pl.Len()))
	}
}

func (a *AppUI) archiveCommands() []paletteEntry {
	st, tr := a.State, a.tr()
	path := st.Playlist.Current()
	book, entry, _ := archive.SplitVirtualPath(path)
	title := tr.AddPageBookmark
	if slices.Contains(a.pageBookmarks, entry) {
		title = tr.RemovePageBookmark
	}
	commands := []paletteEntry{
		{
			id: "archive-bookmark", title: title, keywords: "bookmark page 收藏 书签",
			run: func(_ *myui.Context) {
				if st.Playlist.Current() != path {
					return
				}
				if i := slices.Index(a.pageBookmarks, entry); i >= 0 {
					a.pageBookmarks = slices.Delete(a.pageBookmarks, i, i+1)
				} else {
					a.pageBookmarks = append(a.pageBookmarks, entry)
				}
				a.recordRecent(path, entry)
				a.pushToast(title)
			},
		},
		{
			id: "archive-start", title: tr.ArchiveStart, keywords: "first page 首页",
			run: func(_ *myui.Context) { a.guardUnsavedBeforeSwitch(func() { st.JumpTo(0) }) },
		},
	}
	for i, name := range a.pageBookmarks {
		target := archive.JoinVirtualPath(book, name)
		commands = append(commands, paletteEntry{
			id: fmt.Sprintf("archive-page-%d", i), title: fmt.Sprintf(tr.PageBookmarkFmt, name),
			keywords: "bookmark page 收藏 书签 " + name,
			run: func(_ *myui.Context) {
				a.guardUnsavedBeforeSwitch(func() {
					if index := st.Playlist.IndexOf(target); index >= 0 {
						st.JumpTo(index)
					}
				})
			},
		})
	}
	return commands
}
