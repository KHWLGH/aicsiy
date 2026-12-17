package archive

import (
	"archive/zip"
	"context"
	"fmt"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type zipBackend struct {
	mu      sync.Mutex
	rc      *zip.ReadCloser
	entries []Entry
	byPath  map[string]*zip.File
	closed  bool
}

func openZipBackend(ctx context.Context, archivePath string, filter func(string) bool) (Backend, error) {
	rc, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(rc.File))
	byPath := make(map[string]*zip.File, len(rc.File))
	for _, f := range rc.File {
		if err := ctx.Err(); err != nil {
			_ = rc.Close()
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		name := decodeZipEntryName(f)
		clean, ok := SanitizeInnerPath(name)
		if !ok {
			continue
		}
		if filter != nil && !filter(clean) {
			continue
		}
		// Bit 0 of general purpose bit flag indicates encryption (ZipCrypto or WinZip AES).
		if f.Flags&0x1 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) {
			_ = rc.Close()
			return nil, errZipNeedsCLI
		}
		if _, dup := byPath[clean]; dup {
			continue
		}
		size := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > 1<<62 {
			size = 1 << 62
		}
		entries = append(entries, Entry{
			Path:      clean,
			RawName:   f.Name,
			Size:      size,
			ModTime:   f.Modified,
			Encrypted: false,
		})
		byPath[clean] = f
	}
	return &zipBackend{
		rc:      rc,
		entries: entries,
		byPath:  byPath,
	}, nil
}

func decodeZipEntryName(f *zip.File) string {
	// Bit 11 (0x800) indicates UTF-8 encoding per ZIP spec.
	if f.Flags&0x800 != 0 || utf8.ValidString(f.Name) {
		return f.Name
	}
	// Legacy Windows archives commonly encode Chinese filenames in GBK/GB18030.
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().String(f.Name); err == nil && utf8.ValidString(decoded) {
		return decoded
	}
	return f.Name
}

func (z *zipBackend) Kind() string      { return "zip" }
func (z *zipBackend) IsEncrypted() bool { return false }
func (z *zipBackend) IsSolid() bool     { return false }

func (z *zipBackend) Entries() []Entry {
	out := make([]Entry, len(z.entries))
	copy(out, z.entries)
	return out
}

func (z *zipBackend) SetPassword(_ string) {}

func (z *zipBackend) ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	z.mu.Lock()
	if z.closed {
		z.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	f, ok := z.byPath[innerPath]
	z.mu.Unlock()
	if !ok {
		return nil, ErrEntryNotFound
	}
	if maxBytes > 0 && f.UncompressedSize64 > uint64(maxBytes) {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, f.UncompressedSize64)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	expected := int64(f.UncompressedSize64)
	if f.UncompressedSize64 > 1<<62 {
		expected = 0
	}
	return readBoundedExact(ctx, rc, expected, maxBytes, innerPath)
}

func (z *zipBackend) ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	z.mu.Lock()
	if z.closed {
		z.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	f, ok := z.byPath[innerPath]
	z.mu.Unlock()
	if !ok {
		return nil, ErrEntryNotFound
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	expected := int64(f.UncompressedSize64)
	if f.UncompressedSize64 > 1<<62 {
		expected = 0
	}
	return readPrefixBounded(ctx, rc, expected, maxHeaderBytes)
}

func (z *zipBackend) Close() error {
	z.mu.Lock()
	if z.closed {
		z.mu.Unlock()
		return nil
	}
	z.closed = true
	rc := z.rc
	z.rc = nil
	z.byPath = nil
	z.mu.Unlock()
	if rc != nil {
		return rc.Close()
	}
	return nil
}
