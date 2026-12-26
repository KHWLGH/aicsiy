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
	"unicode/utf8"

	"golang.org/x/text/encoding"
)

const (
	maxTarSpillEntryBytes int64 = 32 << 20 // Cap eager spill prefill per entry to 32 MiB
	maxTarMemPrefillBytes int64 = 32 << 20 // Cap temporary RAM buffer for non-UTF-8 tar entries awaiting joint encoding vote
	tarCursorIdleTimeout        = 25 * time.Second
)

type tarEntryLoc struct {
	entry  Entry
	offset int64 // Data offset in raw .tar file (only for uncompressed .tar)
}

type tarBackend struct {
	archivePath    string
	compression    string // "none", "gzip", "bzip2", "xz", "zstd"
	cli            CLIInfo
	enc            encoding.Encoding
	forceUTF8      bool
	hasEncOverride bool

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
	return openTarBackendWithEncoding(ctx, archivePath, compression, customCLI, "", spillQuotaBytes, filter)
}

func openTarBackendWithEncoding(
	ctx context.Context,
	archivePath string,
	compression string,
	customCLI string,
	encodingOverride string,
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
		return openUncompressedTarWithEncoding(ctx, archivePath, encodingOverride, filter)
	}
	return openCompressedTarWithEncoding(ctx, archivePath, compression, cli, encodingOverride, spillQuotaBytes, filter)
}

func openUncompressedTar(ctx context.Context, archivePath string, filter func(string) bool) (Backend, error) {
	return openUncompressedTarWithEncoding(ctx, archivePath, "", filter)
}

func openUncompressedTarWithEncoding(ctx context.Context, archivePath, encodingOverride string, filter func(string) bool) (Backend, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(f)
	type rawTarEntry struct {
		rawName string
		size    int64
		modTime time.Time
		offset  int64
	}
	var rawEntries []rawTarEntry
	var nonUTF8Names []string
	overrideEnc, _, _ := parseEncodingOverride(encodingOverride)
	hasExplicitOverride := overrideEnc != nil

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
		off, serr := f.Seek(0, io.SeekCurrent)
		if serr != nil {
			_ = f.Close()
			return nil, serr
		}
		if !hasExplicitOverride && !utf8.ValidString(hdr.Name) {
			nonUTF8Names = append(nonUTF8Names, hdr.Name)
		}
		rawEntries = append(rawEntries, rawTarEntry{
			rawName: hdr.Name,
			size:    hdr.Size,
			modTime: hdr.ModTime,
			offset:  off,
		})
	}

	enc, forceUTF8 := selectArchiveEncoding(encodingOverride, nonUTF8Names)
	entries := make([]Entry, 0, len(rawEntries))
	byPath := make(map[string]tarEntryLoc, len(rawEntries))
	for _, re := range rawEntries {
		decoded := decodeArchiveEntryName(re.rawName, false, enc, forceUTF8, hasExplicitOverride)
		clean, ok := SanitizeInnerPath(decoded)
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
			RawName: re.rawName,
			Size:    re.size,
			ModTime: re.modTime,
		}
		entries = append(entries, ent)
		byPath[clean] = tarEntryLoc{entry: ent, offset: re.offset}
	}
	return &tarBackend{
		archivePath:    archivePath,
		compression:    "none",
		enc:            enc,
		forceUTF8:      forceUTF8,
		hasEncOverride: hasExplicitOverride,
		file:           f,
		entries:        entries,
		byPath:         byPath,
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
		cmd := exec.CommandContext(ctx, cli.Path, "x", "-so", "-bd", "-y", "-spd", "-p", "--", safeCLIArchivePath(archivePath))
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
	return openCompressedTarWithEncoding(ctx, archivePath, compression, cli, "", spillQuotaBytes, filter)
}

func openCompressedTarWithEncoding(
	ctx context.Context,
	archivePath string,
	compression string,
	cli CLIInfo,
	encodingOverride string,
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

	overrideEnc, _, _ := parseEncodingOverride(encodingOverride)
	hasExplicitOverride := overrideEnc != nil

	type scannedTarItem struct {
		rawName    string
		cleanUTF8  string // non-empty when already validated & filtered via UTF-8 fast path
		size       int64
		modTime    time.Time
		pendingBuf []byte // buffered payload for non-UTF-8 entry awaiting archive-level encoding vote
	}
	var scanned []scannedTarItem
	var nonUTF8Names []string
	seenFast := make(map[string]bool)

	var prefillBudget int64 = spillQuotaBytes
	if prefillBudget <= 0 {
		prefillBudget = DefaultSpillQuotaBytes
	}
	var memBuffered int64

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

		if !hasExplicitOverride && utf8.ValidString(hdr.Name) {
			clean, ok := SanitizeInnerPath(hdr.Name)
			if !ok {
				continue
			}
			if filter != nil && !filter(clean) {
				continue
			}
			if seenFast[clean] {
				continue
			}
			seenFast[clean] = true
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
			scanned = append(scanned, scannedTarItem{
				rawName:   hdr.Name,
				cleanUTF8: clean,
				size:      hdr.Size,
				modTime:   hdr.ModTime,
			})
			continue
		}

		// Non-UTF-8 filename (or explicit encoding override): defer final path decoding until
		// we have seen all non-UTF-8 names in the archive for joint encoding voting.
		if !hasExplicitOverride && !isPureASCII(hdr.Name) {
			nonUTF8Names = append(nonUTF8Names, hdr.Name)
		}
		var pending []byte
		if spill != nil && hdr.Size > 0 && hdr.Size <= maxTarSpillEntryBytes && hdr.Size <= prefillBudget && memBuffered+hdr.Size <= maxTarMemPrefillBytes {
			data, rerr := readBoundedExact(ctx, tr, hdr.Size, maxTarSpillEntryBytes, hdr.Name)
			if rerr == nil && int64(len(data)) == hdr.Size {
				pending = data
				memBuffered += hdr.Size
				prefillBudget -= hdr.Size
			}
		}
		scanned = append(scanned, scannedTarItem{
			rawName:    hdr.Name,
			size:       hdr.Size,
			modTime:    hdr.ModTime,
			pendingBuf: pending,
		})
	}

	enc, forceUTF8 := selectArchiveEncoding(encodingOverride, nonUTF8Names)
	entries := make([]Entry, 0, len(scanned))
	byPath := make(map[string]tarEntryLoc, len(scanned))
	for _, it := range scanned {
		clean := it.cleanUTF8
		if clean == "" {
			decoded := decodeArchiveEntryName(it.rawName, false, enc, forceUTF8, hasExplicitOverride)
			var ok bool
			clean, ok = SanitizeInnerPath(decoded)
			if !ok {
				continue
			}
			if filter != nil && !filter(clean) {
				continue
			}
		}
		if _, dup := byPath[clean]; dup {
			continue
		}
		if spill != nil && len(it.pendingBuf) > 0 {
			_ = spill.Put(clean, it.pendingBuf)
		}
		ent := Entry{
			Path:    clean,
			RawName: it.rawName,
			Size:    it.size,
			ModTime: it.modTime,
		}
		entries = append(entries, ent)
		byPath[clean] = tarEntryLoc{entry: ent}
	}

	closeCtx, closeCancel := context.WithCancel(context.Background())
	return &tarBackend{
		archivePath:    archivePath,
		compression:    compression,
		cli:            cli,
		enc:            enc,
		forceUTF8:      forceUTF8,
		hasEncOverride: hasExplicitOverride,
		closeCtx:       closeCtx,
		closeCancel:    closeCancel,
		entries:        entries,
		byPath:         byPath,
		spill:          spill,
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
			decoded := decodeArchiveEntryName(hdr.Name, false, t.enc, t.forceUTF8, t.hasEncOverride)
			clean, valid := SanitizeInnerPath(decoded)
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

func openTarBytesStream(data []byte, compression string, maxExpandedBytes int64) (io.Reader, func(), error) {
	base := bytes.NewReader(data)
	var r io.Reader
	cleanup := func() {}
	switch compression {
	case "none":
		r = base
	case "gzip":
		gz, err := gzip.NewReader(base)
		if err != nil {
			return nil, cleanup, err
		}
		r = gz
		cleanup = func() { _ = gz.Close() }
	case "bzip2":
		r = bzip2.NewReader(base)
	default:
		return nil, cleanup, fmt.Errorf("unsupported nested tar compression %q", compression)
	}
	if maxExpandedBytes > 0 {
		r = io.LimitReader(r, maxExpandedBytes+1)
	}
	return r, cleanup, nil
}

// listTarBytesWithEncoding scans an in-memory .tar / .tar.gz / .tar.bz2 buffer with strict
// decompressed stream byte limits against decompression bombs (zero disk writes).
func listTarBytesWithEncoding(ctx context.Context, data []byte, compression, encodingOverride string, maxExpandedBytes int64, filter func(string) bool) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r, cleanup, err := openTarBytesStream(data, compression, maxExpandedBytes)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	tr := tar.NewReader(r)
	overrideEnc, _, _ := parseEncodingOverride(encodingOverride)
	hasExplicitOverride := overrideEnc != nil

	type rawEnt struct {
		rawName string
		size    int64
		modTime time.Time
	}
	var rawList []rawEnt
	var nonUTF8 []string
	var totalDecompressed int64

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Size < 0 {
			continue
		}
		if maxExpandedBytes > 0 && (hdr.Size > maxExpandedBytes || totalDecompressed > maxExpandedBytes-hdr.Size) {
			return nil, fmt.Errorf("%w: nested tar exceeds %d bytes", ErrEntryTooLarge, maxExpandedBytes)
		}
		totalDecompressed += hdr.Size
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA && hdr.Typeflag != 0 {
			continue
		}
		if !hasExplicitOverride && !utf8.ValidString(hdr.Name) {
			nonUTF8 = append(nonUTF8, hdr.Name)
		}
		rawList = append(rawList, rawEnt{
			rawName: hdr.Name,
			size:    hdr.Size,
			modTime: hdr.ModTime,
		})
	}

	enc, forceUTF8 := selectArchiveEncoding(encodingOverride, nonUTF8)
	out := make([]Entry, 0, len(rawList))
	seen := make(map[string]bool, len(rawList))
	for _, re := range rawList {
		decoded := decodeArchiveEntryName(re.rawName, false, enc, forceUTF8, hasExplicitOverride)
		clean, ok := SanitizeInnerPath(decoded)
		if !ok || seen[clean] {
			continue
		}
		if filter != nil && !filter(clean) {
			continue
		}
		seen[clean] = true
		out = append(out, Entry{
			Path:    clean,
			RawName: re.rawName,
			Size:    re.size,
			ModTime: re.modTime,
		})
	}
	return out, nil
}

func readTarBytesEntry(ctx context.Context, data []byte, compression, targetRawName string, innerPath string, maxExpandedBytes, maxBytes int64, headerOnly bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r, cleanup, err := openTarBytesStream(data, compression, maxExpandedBytes)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA && hdr.Typeflag != 0 {
			continue
		}
		if hdr.Name != targetRawName {
			continue
		}
		if headerOnly {
			return readPrefixBounded(ctx, tr, hdr.Size, maxBytes)
		}
		if maxBytes > 0 && hdr.Size > maxBytes {
			return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, hdr.Size)
		}
		return readBoundedExact(ctx, tr, hdr.Size, maxBytes, innerPath)
	}
	return nil, ErrEntryNotFound
}
