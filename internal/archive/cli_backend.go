package archive

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultCLIListTimeout    = 30 * time.Second
	defaultCLIExtractTimeout = 60 * time.Second
	maxConcurrentCLIProcs    = 2
)

type cliBackend struct {
	cli             CLIInfo
	archivePath     string
	spillQuotaBytes int64

	mu        sync.Mutex
	password  string
	entries   []Entry
	byPath    map[string]Entry
	encrypted bool
	solid     bool
	spill     *SpillCache
	sem       chan struct{}
	closed    bool
}

func openCLIBackend(
	ctx context.Context,
	cli CLIInfo,
	archivePath string,
	password string,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	listCtx, cancel := context.WithTimeout(ctx, defaultCLIListTimeout)
	defer cancel()

	// Note: omit -ba so we receive the archive-level header ("Solid = +").
	// Passing "-p" + password (even when password == "") prevents 7z/NanaZipC from ever blocking on stdin.
	args := []string{
		"l", "-slt", "-sccUTF-8", "-y", "-p" + password, "--", archivePath,
	}
	cmd := exec.CommandContext(listCtx, cli.Path, args...)
	configureCommand(cmd)
	cmd.Stdin = nil
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		combined := stderr.String() + "\n" + stdout.String()
		if cerr := classifyCLIError(combined, password != ""); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("archive list failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	entries, solid, anyEncrypted := parseSLTReader(bytes.NewReader(stdout.Bytes()), filter)
	byPath := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byPath[e.Path] = e
	}
	// If the user already needed a password to list (header-encrypted), mark encrypted even if entries lack the flag.
	isEncrypted := anyEncrypted || password != ""

	var spill *SpillCache
	if solid {
		sc, serr := NewSpillCache(isEncrypted, spillQuotaBytes)
		if serr == nil {
			spill = sc
		}
	}

	return &cliBackend{
		cli:             cli,
		archivePath:     archivePath,
		spillQuotaBytes: spillQuotaBytes,
		password:        password,
		entries:         entries,
		byPath:          byPath,
		encrypted:       isEncrypted,
		solid:           solid,
		spill:           spill,
		sem:             make(chan struct{}, maxConcurrentCLIProcs),
	}, nil
}

// parseSLTOutput parses `7z l -slt` / `NanaZipC l -slt` output into normalized Entry items.
func parseSLTOutput(out string, filter func(string) bool) (entries []Entry, solid bool, anyEncrypted bool) {
	return parseSLTReader(strings.NewReader(out), filter)
}

func parseSLTReader(r io.Reader, filter func(string) bool) (entries []Entry, solid bool, anyEncrypted bool) {
	scanner := bufio.NewScanner(r)
	// Allow long paths inside archives.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	inEntries := false
	blockCounts := make(map[string]int)

	type rawBlock struct {
		path      string
		size      int64
		folder    bool
		encrypted bool
		modTime   time.Time
		blockID   string
	}
	var cur rawBlock
	hasCur := false

	seen := make(map[string]bool)
	flush := func() {
		if !hasCur {
			return
		}
		defer func() {
			cur = rawBlock{}
			hasCur = false
		}()
		if cur.encrypted {
			anyEncrypted = true
		}
		if cur.folder || cur.path == "" {
			return
		}
		if cur.blockID != "" {
			blockCounts[cur.blockID]++
			if blockCounts[cur.blockID] > 1 {
				solid = true
			}
		}
		clean, ok := SanitizeInnerPath(cur.path)
		if !ok {
			return
		}
		if filter != nil && !filter(clean) {
			return
		}
		if seen[clean] {
			return
		}
		seen[clean] = true
		entries = append(entries, Entry{
			Path:      clean,
			RawName:   cur.path,
			Size:      cur.size,
			ModTime:   cur.modTime,
			Encrypted: cur.encrypted,
		})
	}

	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if !inEntries {
			if strings.HasPrefix(line, "----------") {
				inEntries = true
				continue
			}
			if k, v, ok := splitKV(line); ok {
				tv := strings.TrimSpace(v)
				if k == "Solid" && tv == "+" {
					solid = true
				}
				if k == "Encrypted" && tv == "+" {
					anyEncrypted = true
				}
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		k, v, ok := splitKV(line)
		if !ok {
			continue
		}
		tv := strings.TrimSpace(v)
		switch k {
		case "Path":
			if hasCur {
				flush()
			}
			hasCur = true
			cur.path = v
		case "Size":
			if n, err := strconv.ParseInt(tv, 10, 64); err == nil {
				cur.size = n
			}
		case "Folder":
			cur.folder = tv == "+"
		case "Attributes":
			if strings.HasPrefix(tv, "D") {
				cur.folder = true
			}
		case "Encrypted":
			cur.encrypted = tv == "+"
		case "Block":
			cur.blockID = tv
		case "Modified":
			cur.modTime = parse7zTime(tv)
		}
	}
	flush()
	return entries, solid, anyEncrypted
}

func splitKV(line string) (string, string, bool) {
	idx := strings.Index(line, " = ")
	if idx <= 0 {
		return "", "", false
	}
	// Preserve leading/trailing spaces in value so archive entry RawName is never mutated.
	return strings.TrimSpace(line[:idx]), line[idx+3:], true
}

func parse7zTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	// Strip fractional nanoseconds if present (e.g. "2026-12-12 00:01:11.7660000")
	if dot := strings.IndexByte(s, '.'); dot > 0 {
		s = s[:dot]
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

func classifyCLIError(text string, passwordProvided bool) error {
	low := strings.ToLower(text)
	isPwdErr := strings.Contains(low, "wrong password") ||
		strings.Contains(low, "cannot open encrypted archive") ||
		strings.Contains(low, "can not open encrypted archive") ||
		strings.Contains(low, "data error in encrypted file") ||
		strings.Contains(low, "crc failed in encrypted file") ||
		(strings.Contains(low, "encrypted") && strings.Contains(low, "password"))
	if !isPwdErr {
		return nil
	}
	if passwordProvided {
		return ErrWrongPassword
	}
	return ErrPasswordRequired
}

func (b *cliBackend) Kind() string { return b.cli.Kind }

func (b *cliBackend) IsEncrypted() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.encrypted
}

func (b *cliBackend) IsSolid() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.solid
}

func (b *cliBackend) Entries() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Entry, len(b.entries))
	copy(out, b.entries)
	return out
}

func (b *cliBackend) Password() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.password
}

func (b *cliBackend) SetPassword(password string) {
	var oldPlain *SpillCache
	b.mu.Lock()
	b.password = password
	if password != "" {
		b.encrypted = true
		if b.solid && b.spill != nil && !b.spill.Encrypted() {
			oldPlain = b.spill
			if sc, err := NewSpillCache(true, b.spillQuotaBytes); err == nil {
				b.spill = sc
			} else {
				b.spill = nil
			}
		}
	}
	b.mu.Unlock()
	if oldPlain != nil {
		oldPlain.Close()
	}
}

func (b *cliBackend) ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	return b.readEntry(ctx, innerPath, "", false, maxBytes)
}

func (b *cliBackend) ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	spill := b.spill
	solid := b.solid
	b.mu.Unlock()
	if solid && spill != nil {
		if data, hit := spill.GetPrefix(innerPath, maxHeaderBytes); hit {
			return data, nil
		}
	}
	// Fallback extracts via ReadEntry (capped at 32 MiB; populates SpillCache on solid archives
	// so decoder.Decode immediately hits SpillCache without spawning a second CLI process).
	data, err := b.ReadEntry(ctx, innerPath, 32<<20)
	if err != nil {
		return nil, err
	}
	if maxHeaderBytes > 0 && int64(len(data)) > maxHeaderBytes {
		return data[:maxHeaderBytes], nil
	}
	return data, nil
}

func (b *cliBackend) ReadEntryWithPassword(ctx context.Context, innerPath, password string, maxBytes int64) ([]byte, error) {
	return b.readEntry(ctx, innerPath, password, true, maxBytes)
}

func (b *cliBackend) readEntry(ctx context.Context, innerPath, overridePwd string, useOverride bool, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	entry, ok := b.byPath[innerPath]
	pwd := b.password
	if useOverride {
		pwd = overridePwd
	}
	spill := b.spill
	solid := b.solid
	b.mu.Unlock()
	if !ok {
		return nil, ErrEntryNotFound
	}
	if maxBytes > 0 && entry.Size > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, entry.Size)
	}
	// Fast-fail known encrypted entries before spawning a doomed CLI process (prevents Gallery/ThumbStore CLI storms).
	if entry.Encrypted && pwd == "" {
		return nil, ErrPasswordRequired
	}

	// Fast path for solid archives: check quota-bounded (and AES-256-GCM encrypted when needed) spill cache.
	if solid && spill != nil && (!useOverride || !entry.Encrypted) {
		if data, hit := spill.Get(innerPath); hit {
			return data, nil
		}
	}

	// Concurrency backpressure: cap active external CLI extract processes.
	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	// Re-check spill cache after acquiring semaphore in case another goroutine populated it.
	if solid && spill != nil && (!useOverride || !entry.Encrypted) {
		if data, hit := spill.Get(innerPath); hit {
			return data, nil
		}
	}

	extCtx, cancel := context.WithTimeout(ctx, defaultCLIExtractTimeout)
	defer cancel()

	// -spd disables wildcard interpretation so filenames with '[' / '*' / '?' match literally.
	// -ssc enforces case-sensitive matching on Windows so Photo.png and photo.png never concatenate.
	args := []string{
		"e", "-so", "-bd", "-y", "-spd", "-sccUTF-8",
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-ssc")
	}
	args = append(args, "-p"+pwd, "--", b.archivePath, entry.RawName)
	cmd := exec.CommandContext(extCtx, b.cli.Path, args...)
	configureCommand(cmd)
	cmd.Stdin = nil
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, readErr := readBoundedExact(extCtx, stdoutPipe, entry.Size, maxBytes, innerPath)
	if errors.Is(readErr, ErrEntryTooLarge) {
		// Kill runaway decompression (zip bomb) immediately.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return nil, readErr
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if cerr := classifyCLIError(stderr.String(), pwd != ""); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("archive extract failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	if len(data) == 0 && entry.Size > 0 {
		// Some archives return exit 0 with empty stdout when password is missing or entry did not match.
		if entry.Encrypted {
			if pwd == "" {
				return nil, ErrPasswordRequired
			}
			return nil, ErrWrongPassword
		}
		return nil, ErrEntryNotFound
	}

	if solid && len(data) > 0 && !useOverride {
		b.mu.Lock()
		curSpill := b.spill
		b.mu.Unlock()
		if curSpill != nil && (!entry.Encrypted || curSpill.Encrypted()) {
			_ = curSpill.Put(innerPath, data)
		}
	}
	return data, nil
}

func (b *cliBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.password = ""
	spill := b.spill
	b.spill = nil
	b.byPath = nil
	b.entries = nil
	b.mu.Unlock()

	if spill != nil {
		spill.Close()
	}
	return nil
}
