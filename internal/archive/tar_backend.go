package archive

import (
	"archive/tar"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	maxTarSpillEntryBytes int64 = 32 << 20 // Cap eager spill prefill per entry to 32 MiB
	tarCursorIdleTimeout        = 2 * time.Second
)

type tarEntryLoc struct {
	entry  Entry
	offset int64 // Data offset in raw .tar file (only for uncompressed .tar)
}

type tarBackend struct {
	archivePath string
	compression string // "none", "gzip", "bzip2", "xz", "zstd"
	cli         CLIInfo

	mu          sync.Mutex
	streamMu    sync.Mutex // Serializes sequential scans and persistent forward cursor on compressed tar streams
	closeCtx    context.Context
	closeCancel context.CancelFunc
	cursorTR    *tar.Reader
	cursorClose func() error
	cursorTimer *time.Timer
	cursorGen   uint64
	file        *os.File // Kept open for O(1) ReadAt on uncompressed .tar
	entries     []Entry
	byPath      map[string]tarEntryLoc
	spill       *SpillCache
	closed      bool
}

func openTarBackend(
	ctx context.Context,
	archivePath string,
	compression string,
	customCLI string,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var cli CLIInfo
	if compression == "xz" || compression == "zstd" {
		detected, ok := DetectCLI(customCLI)
		if !ok {
			return nil, ErrBackendNotFound
		}
		cli = detected
	}

	if compression == "none" {
		return openUncompressedTar(ctx, archivePath, filter)
	}
	return openCompressedTar(ctx, archivePath, compression, cli, spillQuotaBytes, filter)
}

func openUncompressedTar(ctx context.Context, archivePath string, filter func(string) bool) (Backend, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(f)
	var entries []Entry
	byPath := make(map[string]tarEntryLoc)
	for {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return nil, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("tar list failed: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA && hdr.Typeflag != 0 {
			continue
		}
		clean, ok := SanitizeInnerPath(hdr.Name)
		if !ok {
			continue
		}
		if filter != nil && !filter(clean) {
			continue
		}
		if _, dup := byPath[clean]; dup {
			continue
		}
		off, serr := f.Seek(0, io.SeekCurrent)
		if serr != nil {
			_ = f.Close()
			return nil, serr
		}
		ent := Entry{
			Path:    clean,
			RawName: hdr.Name,
			Size:    hdr.Size,
			ModTime: hdr.ModTime,
		}
		entries = append(entries, ent)
		byPath[clean] = tarEntryLoc{entry: ent, offset: off}
	}
	return &tarBackend{
		archivePath: archivePath,
		compression: "none",
		file:        f,
		entries:     entries,
		byPath:      byPath,
	}, nil
}

func openTarStream(ctx context.Context, archivePath, compression string, cli CLIInfo) (io.Reader, func() error, error) {
	switch compression {
	case "gzip":
		f, err := os.Open(archivePath)
		if err != nil {
			return nil, nil, err
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, nil, fmt.Errorf("gzip open failed: %w", err)
		}
		cleanup := func() error {
			_ = gz.Close()
			return f.Close()
		}
		return gz, cleanup, nil
	case "bzip2":
		f, err := os.Open(archivePath)
		if err != nil {
			return nil, nil, err
		}
		return bzip2.NewReader(f), f.Close, nil
	case "xz", "zstd":
		cmd := exec.CommandContext(ctx, cli.Path, "x", "-so", "-bd", "-y", "-p", "--", archivePath)
		configureCommand(cmd)
		cmd.Stdin = nil
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		cleanup := func() error {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = stdout.Close()
			waitErr := cmd.Wait()
			if waitErr != nil && ctx.Err() == nil && stderr.Len() > 0 {
				return fmt.Errorf("%w (%s)", waitErr, strings.TrimSpace(stderr.String()))
			}
			return nil
		}
		return stdout, cleanup, nil
	default:
		return nil, nil, fmt.Errorf("unsupported tar compression %q", compression)
	}
}

func openCompressedTar(
	ctx context.Context,
	archivePath string,
	compression string,
	cli CLIInfo,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	r, closeStream, err := openTarStream(ctx, archivePath, compression, cli)
	if err != nil {
		return nil, err
	}
	defer closeStream()

	spill, _ := NewSpillCache(false, spillQuotaBytes)
	tr := tar.NewReader(r)
	var entries []Entry
	byPath := make(map[string]tarEntryLoc)
	var prefillBudget int64 = spillQuotaBytes
	if prefillBudget <= 0 {
		prefillBudget = DefaultSpillQuotaBytes
	}

	for {
		if err := ctx.Err(); err != nil {
			if spill != nil {
				spill.Close()
			}
			return nil, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			if spill != nil {
				spill.Close()
			}
			return nil, fmt.Errorf("compressed tar list failed: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA && hdr.Typeflag != 0 {
			continue
		}
		clean, ok := SanitizeInnerPath(hdr.Name)
		if !ok {
			continue
		}
		if filter != nil && !filter(clean) {
			continue
		}
		if _, dup := byPath[clean]; dup {
			continue
		}
		ent := Entry{
			Path:    clean,
			RawName: hdr.Name,
			Size:    hdr.Size,
			ModTime: hdr.ModTime,
		}
		entries = append(entries, ent)
		byPath[clean] = tarEntryLoc{entry: ent}

		// Eagerly populate SpillCache during the initial sequential scan so browsing images
		// inside .tar.gz/.tar.bz2/.tar.xz/.tar.zst is O(1) instant without re-decompressing.
		if spill != nil && hdr.Size > 0 && hdr.Size <= maxTarSpillEntryBytes && hdr.Size <= prefillBudget {
			data, rerr := readBoundedExact(ctx, tr, hdr.Size, maxTarSpillEntryBytes, clean)
			if rerr == nil && int64(len(data)) == hdr.Size {
				if spill.Put(clean, data) == nil {
					prefillBudget -= hdr.Size
				}
			}
		}
	}

	closeCtx, closeCancel := context.WithCancel(context.Background())
	return &tarBackend{
		archivePath: archivePath,
		compression: compression,
		cli:         cli,
		closeCtx:    closeCtx,
		closeCancel: closeCancel,
		entries:     entries,
		byPath:      byPath,
		spill:       spill,
	}, nil
}

func (t *tarBackend) Kind() string {
	if t.compression == "xz" || t.compression == "zstd" {
		return t.cli.Kind
	}
	return "tar"
}

func (t *tarBackend) IsEncrypted() bool { return false }
func (t *tarBackend) IsSolid() bool     { return t.compression != "none" }
func (t *tarBackend) SetPassword(_ string) {
}

func (t *tarBackend) Entries() []Entry {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Entry, len(t.entries))
	copy(out, t.entries)
	return out
}

func (t *tarBackend) ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	loc, ok := t.byPath[innerPath]
	byPath := t.byPath
	file := t.file
	spill := t.spill
	comp := t.compression
	cli := t.cli
	arcPath := t.archivePath
	closeCtx := t.closeCtx
	t.mu.Unlock()

	if !ok {
		return nil, ErrEntryNotFound
	}
	if maxBytes > 0 && loc.entry.Size > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, loc.entry.Size)
	}

	// Fast path 1: O(1) direct seek on uncompressed .tar
	if comp == "none" {
		if file == nil {
			return nil, ErrEntryNotFound
		}
		if loc.entry.Size <= 0 {
			return nil, nil
		}
		sec := io.NewSectionReader(file, loc.offset, loc.entry.Size)
		return readBoundedExact(ctx, sec, loc.entry.Size, maxBytes, innerPath)
	}

	// Fast path 2: hit on quota-bounded spill cache
	if spill != nil {
		if data, hit := spill.Get(innerPath); hit {
			return data, nil
		}
	}

	// Fallback: serialized sequential scan using persistent forward cursor + opportunistic spilling
	// of un-cached image entries passed along the stream, turning O(N^2) re-decompression into O(N).
	t.streamMu.Lock()
	defer t.streamMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if closeCtx != nil && closeCtx.Err() != nil {
		return nil, ErrEntryNotFound
	}
	if spill != nil {
		if data, hit := spill.Get(innerPath); hit {
			return data, nil
		}
	}

	scanStream := func(tr *tar.Reader) ([]byte, bool, error) {
		spillHalfCap := int64(0)
		if spill != nil {
			spillHalfCap = min(spill.MaxBytes()/2, maxTarSpillEntryBytes)
		}
		for {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			hdr, err := tr.Next()
			if err == io.EOF {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, err
			}
			if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA && hdr.Typeflag != 0 {
				continue
			}
			clean, valid := SanitizeInnerPath(hdr.Name)
			if !valid {
				continue
			}
			if clean == innerPath {
				if maxBytes > 0 && hdr.Size > maxBytes {
					return nil, false, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, hdr.Size)
				}
				data, rerr := readBoundedExact(ctx, tr, hdr.Size, maxBytes, innerPath)
				if rerr != nil {
					return nil, false, rerr
				}
				if spill != nil && len(data) > 0 {
					_ = spill.Put(innerPath, data)
				}
				return data, true, nil
			}
			// Opportunistically spill un-cached image entries we already have to decompress past.
			if spill != nil && hdr.Size > 0 && hdr.Size <= spillHalfCap {
				if _, isKnownImg := byPath[clean]; isKnownImg && !spill.Has(clean) {
					data, rerr := readBoundedExact(ctx, tr, hdr.Size, spillHalfCap, clean)
					if rerr != nil {
						if ctx.Err() != nil {
							return nil, false, ctx.Err()
						}
						return nil, false, rerr
					}
					if len(data) > 0 {
						_ = spill.Put(clean, data)
					}
				}
			}
		}
	}

	// 1. Continue from warm forward cursor if open (O(1) for sequential browsing past spill quota!).
	if t.cursorTR != nil {
		t.stopCursorTimerLocked()
		data, found, err := scanStream(t.cursorTR)
		if found {
			t.armCursorIdleTimerLocked()
			return data, nil
		}
		t.closeCursorLocked()
		if err != nil {
			return nil, err
		}
	}

	// 2. Open fresh stream from byte 0 (first miss or backwards jump past spill quota).
	streamCtx := closeCtx
	if streamCtx == nil {
		streamCtx = ctx
	}
	r, closeStream, err := openTarStream(streamCtx, arcPath, comp, cli)
	if err != nil {
		return nil, err
	}
	t.cursorTR = tar.NewReader(r)
	t.cursorClose = closeStream

	data, found, err := scanStream(t.cursorTR)
	if found {
		t.armCursorIdleTimerLocked()
		return data, nil
	}
	t.closeCursorLocked()
	if err != nil {
		return nil, err
	}
	return nil, ErrEntryNotFound
}

func (t *tarBackend) ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	loc, ok := t.byPath[innerPath]
	file := t.file
	spill := t.spill
	comp := t.compression
	t.mu.Unlock()
	if !ok {
		return nil, ErrEntryNotFound
	}
	if comp == "none" {
		if file == nil {
			return nil, ErrEntryNotFound
		}
		if loc.entry.Size <= 0 {
			return nil, nil
		}
		n := min(loc.entry.Size, maxHeaderBytes)
		if n <= 0 {
			return nil, nil
		}
		sec := io.NewSectionReader(file, loc.offset, n)
		return readPrefixBounded(ctx, sec, n, maxHeaderBytes)
	}
	if spill != nil {
		if data, hit := spill.GetPrefix(innerPath, maxHeaderBytes); hit {
			return data, nil
		}
	}
	// Fall back to cancellable ReadEntry (which populates SpillCache so Decode reuses it).
	data, err := t.ReadEntry(ctx, innerPath, 32<<20)
	if err != nil {
		return nil, err
	}
	if maxHeaderBytes > 0 && int64(len(data)) > maxHeaderBytes {
		return data[:maxHeaderBytes], nil
	}
	return data, nil
}

func (t *tarBackend) stopCursorTimerLocked() {
	if t.cursorTimer != nil {
		t.cursorTimer.Stop()
		t.cursorTimer = nil
	}
}

func (t *tarBackend) armCursorIdleTimerLocked() {
	t.stopCursorTimerLocked()
	t.cursorGen++
	gen := t.cursorGen
	t.cursorTimer = time.AfterFunc(tarCursorIdleTimeout, func() {
		t.streamMu.Lock()
		if t.cursorGen == gen {
			t.cursorTimer = nil
			t.closeCursorLocked()
		}
		t.streamMu.Unlock()
	})
}

func (t *tarBackend) closeCursorLocked() {
	t.cursorGen++
	t.stopCursorTimerLocked()
	if t.cursorClose != nil {
		_ = t.cursorClose()
		t.cursorClose = nil
	}
	t.cursorTR = nil
}

func (t *tarBackend) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	file := t.file
	t.file = nil
	spill := t.spill
	t.spill = nil
	cancel := t.closeCancel
	t.closeCancel = nil
	t.byPath = nil
	t.entries = nil
	t.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	t.streamMu.Lock()
	t.closeCursorLocked()
	t.streamMu.Unlock()

	var err error
	if file != nil {
		err = file.Close()
	}
	if spill != nil {
		spill.Close()
	}
	return err
}
