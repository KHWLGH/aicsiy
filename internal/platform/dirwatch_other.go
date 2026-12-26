//go:build !windows && !darwin && !linux

package platform

// DirChangeKind identifies the kind of filesystem event reported by DirPushWatcher.
type DirChangeKind uint8

const (
	DirChangeCreate DirChangeKind = iota + 1
	DirChangeDelete
	DirChangeRename
	DirChangeUpdate
	DirChangeDirRescan
)

// DirChangeEvent describes a filesystem push notification.
type DirChangeEvent struct {
	Kind    DirChangeKind
	Path    string
	NewPath string
}

// IsLocalVolumePath reports false on unsupported platforms where DirWatcher uses adaptive polling.
func IsLocalVolumePath(_ string) bool { return false }

// DirPushWatcher is a no-op stub on unsupported platforms.
type DirPushWatcher struct{}

func NewDirPushWatcher(_ func(DirChangeEvent)) *DirPushWatcher { return nil }
func (*DirPushWatcher) SetDir(_ string)                        {}
func (*DirPushWatcher) Stop()                                  {}
