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

// Prefer pending updates: the reader can reopen a book before the idle flush.
func (a *AppUI) readingProgress(path string) *platform.ReadingProgress {
	b := a.recents()
	b.mu.Lock()
	for _, list := range [][]platform.RecentItem{b.pending, b.saved} {
		for _, item := range list {
			if platform.EqualPath(item.Path, path) {
				b.mu.Unlock()
				return item.Reading
			}
		}
	}
	cleared := b.clear
	b.mu.Unlock()
	if cleared {
		return nil
	}
	return platform.RecentReadingAt(b.path, path)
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
				a.recordRecentAsync(path)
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
