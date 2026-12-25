package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"sync"
	"unicode/utf8"
)

type zipBackend struct {
	mu      sync.Mutex
	rc      *zip.ReadCloser
	entries []Entry
	byPath  map[string]*zip.File
	closed  bool
}

func openZipBackend(ctx context.Context, archivePath string, filter func(string) bool) (Backend, error) {
	return openZipBackendWithEncoding(ctx, archivePath, "", filter)
}

func openZipBackendWithEncoding(ctx context.Context, archivePath, encodingOverride string, filter func(string) bool) (Backend, error) {
	rc, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}

	// Pass 1: collect non-UTF-8 raw entry names so the entire archive votes jointly on one
	// consistent legacy encoding (Shift-JIS / GB18030 / Big5 / EUC-KR / CP437).
	overrideEnc, _, _ := parseEncodingOverride(encodingOverride)
	hasExplicitOverride := overrideEnc != nil
	var nonUTF8Names []string
	if !hasExplicitOverride {
		for _, f := range rc.File {
			if err := ctx.Err(); err != nil {
				_ = rc.Close()
				return nil, err
			}
			if f.FileInfo().IsDir() {
				continue
			}
			if f.Flags&0x800 == 0 && !utf8.ValidString(f.Name) {
				nonUTF8Names = append(nonUTF8Names, f.Name)
			}
		}
	}
	enc, forceUTF8 := selectArchiveEncoding(encodingOverride, nonUTF8Names)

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
		name := decodeArchiveEntryName(f.Name, f.Flags&0x800 != 0, enc, forceUTF8, hasExplicitOverride)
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

type zipMemEntry struct {
	entry   Entry
	fileIdx int
}

// listZipBytesWithEncoding parses an in-memory ZIP/CBZ buffer purely in RAM (zero disk writes),
// applying archive-level legacy encoding detection, path sanitization, and total uncompressed
// byte limits against nested zip bombs. Encrypted or unsupported compression entries are skipped safely.
func listZipBytesWithEncoding(ctx context.Context, data []byte, encodingOverride string, maxExpandedBytes int64, filter func(string) bool) ([]zipMemEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	overrideEnc, _, _ := parseEncodingOverride(encodingOverride)
	hasExplicitOverride := overrideEnc != nil
	var nonUTF8Names []string
	var totalUncompressed uint64
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if maxExpandedBytes > 0 {
			if f.UncompressedSize64 > uint64(maxExpandedBytes) || totalUncompressed > uint64(maxExpandedBytes)-f.UncompressedSize64 {
				return nil, fmt.Errorf("%w: nested zip exceeds %d uncompressed bytes", ErrEntryTooLarge, maxExpandedBytes)
			}
			totalUncompressed += f.UncompressedSize64
		}
		if !hasExplicitOverride && f.Flags&0x800 == 0 && !utf8.ValidString(f.Name) {
			nonUTF8Names = append(nonUTF8Names, f.Name)
		}
	}
	enc, forceUTF8 := selectArchiveEncoding(encodingOverride, nonUTF8Names)

	out := make([]zipMemEntry, 0, len(zr.File))
	seen := make(map[string]bool, len(zr.File))
	for i, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Flags&0x1 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) {
			continue
		}
		name := decodeArchiveEntryName(f.Name, f.Flags&0x800 != 0, enc, forceUTF8, hasExplicitOverride)
		clean, ok := SanitizeInnerPath(name)
		if !ok || seen[clean] {
			continue
		}
		if filter != nil && !filter(clean) {
			continue
		}
		seen[clean] = true
		size := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > 1<<62 {
			size = 1 << 62
		}
		out = append(out, zipMemEntry{
			entry: Entry{
				Path:      clean,
				RawName:   f.Name,
				Size:      size,
				ModTime:   f.Modified,
				Encrypted: false,
			},
			fileIdx: i,
		})
	}
	return out, nil
}

func readZipBytesEntry(ctx context.Context, data []byte, fileIdx int, innerPath string, maxBytes int64, headerOnly bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if fileIdx < 0 || fileIdx >= len(zr.File) {
		return nil, ErrEntryNotFound
	}
	f := zr.File[fileIdx]
	if f.Flags&0x1 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) {
		return nil, ErrEntryNotFound
	}
	if !headerOnly && maxBytes > 0 && f.UncompressedSize64 > uint64(maxBytes) {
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
	if headerOnly {
		return readPrefixBounded(ctx, rc, expected, maxBytes)
	}
	return readBoundedExact(ctx, rc, expected, maxBytes, innerPath)
}
