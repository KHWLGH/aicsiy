package platform

import (
	"syscall"
	"time"
)

// MoveNewFile moves a file within its volume, refusing to replace another file.
func MoveNewFile(source, dest string) error {
	from, err := syscall.UTF16PtrFromString(toWin32LongPath(source))
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(toWin32LongPath(dest))
	if err != nil {
		return err
	}
	// Canceled thumbnail and metadata reads may still be closing their handles.
	const sharingViolation = syscall.Errno(32)
	for attempt := 0; ; attempt++ {
		err = syscall.MoveFile(from, to)
		if attempt == 4 || (err != sharingViolation && err != syscall.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(time.Millisecond << attempt)
	}
}
