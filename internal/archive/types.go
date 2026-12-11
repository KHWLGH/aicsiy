package archive

import (
	"context"
	"time"
)

// Entry describes a single image entry inside an archive container.
type Entry struct {
	Path      string    // Normalized forward-slash internal path (used in virtual paths)
	RawName   string    // Exact raw name reported by the archive backend for extraction
	Size      int64     // Uncompressed size in bytes (when known)
	ModTime   time.Time // Modification timestamp (when known)
	Encrypted bool      // True if this entry is encrypted
}

// Backend abstracts an archive reader (built-in pure Go zip or external 7-Zip/NanaZip CLI).
type Backend interface {
	Kind() string
	Entries() []Entry
	IsEncrypted() bool
	IsSolid() bool
	ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error)
	SetPassword(password string)
	Close() error
}
