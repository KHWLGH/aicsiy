package archive

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultCLIListTimeout         = 30 * time.Second
	defaultCLIExtractTimeout      = 60 * time.Second
	defaultCLIBatchExtractTimeout = 90 * time.Second
	maxConcurrentCLIProcs         = 2

	solidBatchMaxEntries           = 24
	solidBatchMaxBytesCap    int64 = 32 << 20
	solidBatchMaxEntryBytes  int64 = 32 << 20
	solidBatchDirectArgLimit       = 8 * 1024
)

var errSolidBatchMismatch = errors.New("solid batch stdout byte count mismatch")

type cliEntryMeta struct {
	entry Entry
	index int    // 0-based archive storage order as reported by `l -slt`
	block string // solid block ID from `l -slt` (may be empty for formats like RAR)
}

type cliBackend struct {
	cli             CLIInfo
	archivePath     string
	codePage        string // optional 7z -mcp=<code> (applied when archive format supports it)
	spillQuotaBytes int64

	mu           sync.Mutex
	password     []byte
	entries      []Entry
	metas        []cliEntryMeta
	byPath       map[string]cliEntryMeta
	encrypted    bool
	solid        bool
	spill        *SpillCache
	sem          chan struct{}
	blockLocks   map[string]chan struct{}
	disableBatch bool
	closed       bool
}

func cloneBytes(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

// safeCLIArchivePath guards relative archive paths starting with '@' or '-' against
// 7-Zip/NanaZip interpreting them as listfiles or switches.
func safeCLIArchivePath(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	if strings.HasPrefix(p, "@") || strings.HasPrefix(p, "-") {
		return "." + string(filepath.Separator) + p
	}
	return p
}

// supportsCLICodePage reports whether 7-Zip/NanaZip accepts `-mcp=<code>` on this archive container.
// Note: 7z/NanaZip rejects `-mcp=` on `.7z` archives (which always store UTF-16LE filenames).
func supportsCLICodePage(archivePath string) bool {
	return IsZipExt(archivePath)
}

// applyCLIPassword configures password delivery without ever placing a plaintext secret on argv.
// When pwd is empty, "-p" is appended so 7z/NanaZipC never blocks waiting for interactive input.
// When pwd is non-empty, "-p" is omitted and the password is fed via an anonymous stdin pipe;
// the returned cleanup zeroes the temporary byte buffer immediately after execution.
func applyCLIPassword(args []string, pwd []byte) ([]string, io.Reader, func()) {
	if len(pwd) == 0 {
		return append(args, "-p"), nil, func() {}
	}
	buf := make([]byte, len(pwd)+1)
	copy(buf, pwd)
	buf[len(pwd)] = '\n'
	return args, bytes.NewReader(buf), func() { clear(buf) }
}

// appendCLIIncludeArgs passes target archive entry names safely without positional `@listfile`
// ambiguity (entries like "@artist/01.jpg" or "-cover.png" are never parsed as listfiles or flags).
// Single entries and compact batches use `-ir-!<rawName>` (zero temp files on disk, avoiding any
// filename leakage for header-encrypted archives); larger batches use a short-lived UTF-8 listfile
// (`-scsUTF-8 -ir-@<listfile>`) that is removed immediately by cleanup.
func appendCLIIncludeArgs(args []string, rawNames []string, forceListFile bool) ([]string, func(), error) {
	noop := func() {}
	if len(rawNames) == 0 {
		return args, noop, nil
	}
	totalBytes := 0
	canQuoteListFile := true
	for _, rn := range rawNames {
		totalBytes += len(rn) + 6
		if strings.ContainsAny(rn, "\"\r\n") {
			canQuoteListFile = false
		}
	}
	useListFile := canQuoteListFile && (forceListFile || (len(rawNames) > 1 && totalBytes > solidBatchDirectArgLimit))
	if !useListFile {
		for _, rn := range rawNames {
			args = append(args, "-ir-!"+rn)
		}
		return args, noop, nil
	}

	tmp, err := os.CreateTemp("", "aicsiy-list-*.txt")
	if err != nil {
		// Fall back to direct -ir-! flags if temp file creation fails.
		for _, rn := range rawNames {
			args = append(args, "-ir-!"+rn)
		}
		return args, noop, nil
	}
	tmpPath := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	var content strings.Builder
	content.Grow(totalBytes)
	for _, rn := range rawNames {
		content.WriteByte('"')
		content.WriteString(rn)
		content.WriteString("\"\n")
	}
	if _, err := io.WriteString(tmp, content.String()); err != nil {
		_ = tmp.Close()
		cleanup()
		return nil, noop, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return nil, noop, err
	}
	args = append(args, "-scsUTF-8", "-ir-@"+tmpPath)
	return args, cleanup, nil
}

func openCLIBackend(
	ctx context.Context,
	cli CLIInfo,
	archivePath string,
	password string,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	return openCLIBackendWithEncoding(ctx, cli, archivePath, password, "", spillQuotaBytes, filter)
}

func openCLIBackendWithEncoding(
	ctx context.Context,
	cli CLIInfo,
	archivePath string,
	password string,
	encodingOverride string,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	pwdBytes := cloneBytes([]byte(password))
	_, _, codePage := parseEncodingOverride(encodingOverride)
	if codePage != "" && !supportsCLICodePage(archivePath) {
		codePage = ""
	}

	runList := func(cp string) ([]byte, string, error) {
		listCtx, cancel := context.WithTimeout(ctx, defaultCLIListTimeout)
		defer cancel()

		// Omit -ba so we receive the archive-level header ("Solid = +", "Encrypted = +").
		args := []string{"l", "-slt", "-spd", "-sccUTF-8", "-y"}
		if cp != "" {
			args = append(args, "-mcp="+cp)
		}
		args, stdin, wipeStdin := applyCLIPassword(args, pwdBytes)
		defer wipeStdin()
		args = append(args, "--", safeCLIArchivePath(archivePath))

		cmd := exec.CommandContext(listCtx, cli.Path, args...)
		configureCommand(cmd)
		cmd.Stdin = stdin
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.Bytes(), stderr.String(), err
	}

	stdoutBytes, stderrStr, err := runList(codePage)
	if err != nil && codePage != "" && ctx.Err() == nil {
		// If a .cbz is actually a renamed .7z/.rar, 7z rejects -mcp=<code>; retry once without -mcp.
		combined := stderrStr + "\n" + string(stdoutBytes)
		if classifyCLIError(combined, len(pwdBytes) > 0) == nil {
			codePage = ""
			stdoutBytes, stderrStr, err = runList("")
		}
	}
	if err != nil {
		clear(pwdBytes)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		combined := stderrStr + "\n" + string(stdoutBytes)
		if cerr := classifyCLIError(combined, password != ""); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("archive list failed: %w (%s)", err, strings.TrimSpace(stderrStr))
	}

	metas, solid, anyEncrypted := parseSLTReaderMeta(bytes.NewReader(stdoutBytes), filter)
	entries := make([]Entry, len(metas))
	byPath := make(map[string]cliEntryMeta, len(metas))
	for i, m := range metas {
		entries[i] = m.entry
		byPath[m.entry.Path] = m
	}
	// If the user already needed a password to list (header-encrypted), mark encrypted even if entries lack the flag.
	isEncrypted := anyEncrypted || len(pwdBytes) > 0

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
		codePage:        codePage,
		spillQuotaBytes: spillQuotaBytes,
		password:        pwdBytes,
		entries:         entries,
		metas:           metas,
		byPath:          byPath,
		encrypted:       isEncrypted,
		solid:           solid,
		spill:           spill,
		sem:             make(chan struct{}, maxConcurrentCLIProcs),
		blockLocks:      make(map[string]chan struct{}),
	}, nil
}

// parseSLTOutput parses `7z l -slt` / `NanaZipC l -slt` output into normalized Entry items.
func parseSLTOutput(out string, filter func(string) bool) (entries []Entry, solid bool, anyEncrypted bool) {
	return parseSLTReader(strings.NewReader(out), filter)
}

func parseSLTReader(r io.Reader, filter func(string) bool) (entries []Entry, solid bool, anyEncrypted bool) {
	metas, s, enc := parseSLTReaderMeta(r, filter)
	entries = make([]Entry, len(metas))
	for i, m := range metas {
		entries[i] = m.entry
	}
	return entries, s, enc
}

func parseSLTReaderMeta(r io.Reader, filter func(string) bool) (metas []cliEntryMeta, solid bool, anyEncrypted bool) {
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
		metas = append(metas, cliEntryMeta{
			entry: Entry{
				Path:      clean,
				RawName:   cur.path,
				Size:      cur.size,
				ModTime:   cur.modTime,
				Encrypted: cur.encrypted,
			},
			index: len(metas),
			block: cur.blockID,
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
	return metas, solid, anyEncrypted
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
	if len(b.password) == 0 {
		return ""
	}
	return string(b.password)
}

func (b *cliBackend) SetPassword(password string) {
	var oldPlain *SpillCache
	b.mu.Lock()
	if len(b.password) > 0 {
		clear(b.password)
		b.password = nil
	}
	if password != "" {
		b.password = cloneBytes([]byte(password))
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

func (b *cliBackend) acquireBlockLock(ctx context.Context, blockID string) (func(), error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	if b.blockLocks == nil {
		b.blockLocks = make(map[string]chan struct{})
	}
	ch, ok := b.blockLocks[blockID]
	if !ok {
		ch = make(chan struct{}, 1)
		b.blockLocks[blockID] = ch
	}
	b.mu.Unlock()

	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// selectSolidBatch picks a bounded window of un-cached entries from the same solid block
// starting at target (preferring forward neighbors, then nearby backward neighbors), sorted
// strictly in archive storage order (index ascending) to match `7z e -so` output order.
func (b *cliBackend) selectSolidBatch(target cliEntryMeta, spill *SpillCache) []cliEntryMeta {
	if spill == nil || target.entry.Size <= 0 {
		return nil
	}
	budget := min(spill.MaxBytes()/2, solidBatchMaxBytesCap)
	if budget <= 0 {
		return nil
	}
	const encOverhead int64 = 28 // 12-byte GCM nonce + 16-byte tag
	entryCost := func(sz int64) int64 {
		if spill.Encrypted() {
			return sz + encOverhead
		}
		return sz
	}
	targetCost := entryCost(target.entry.Size)
	if targetCost > budget || target.entry.Size > solidBatchMaxEntryBytes {
		return nil
	}

	b.mu.Lock()
	metas := b.metas
	b.mu.Unlock()
	if len(metas) < 2 || target.index < 0 || target.index >= len(metas) {
		return nil
	}

	batch := make([]cliEntryMeta, 0, solidBatchMaxEntries)
	batch = append(batch, target)
	usedBytes := targetCost
	usedRaw := map[string]bool{target.entry.RawName: true}

	canAdd := func(m cliEntryMeta) bool {
		if m.block != target.block || m.entry.Encrypted != target.entry.Encrypted {
			return false
		}
		if m.entry.Size <= 0 || m.entry.Size > solidBatchMaxEntryBytes || m.entry.RawName == "" {
			return false
		}
		if usedRaw[m.entry.RawName] || spill.Has(m.entry.Path) {
			return false
		}
		return usedBytes+entryCost(m.entry.Size) <= budget
	}

	// 1. Prefer forward neighbors (sequential gallery / manga browsing).
	for i := target.index + 1; i < len(metas) && len(batch) < solidBatchMaxEntries; i++ {
		m := metas[i]
		if !canAdd(m) {
			continue
		}
		batch = append(batch, m)
		usedBytes += entryCost(m.entry.Size)
		usedRaw[m.entry.RawName] = true
	}

	// 2. Fill remaining batch budget backward if room remains (e.g. user jumped near end of
	// solid block or concurrent gallery reads hit entries out of order; solid decompression
	// must walk past earlier entries in the block anyway).
	for i := target.index - 1; i >= 0 && len(batch) < solidBatchMaxEntries; i-- {
		m := metas[i]
		if !canAdd(m) {
			continue
		}
		batch = append(batch, m)
		usedBytes += entryCost(m.entry.Size)
		usedRaw[m.entry.RawName] = true
	}

	if len(batch) < 2 {
		return nil
	}
	sort.Slice(batch, func(i, j int) bool {
		return batch[i].index < batch[j].index
	})
	return batch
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
	meta, ok := b.byPath[innerPath]
	var pwd []byte
	if useOverride {
		pwd = cloneBytes([]byte(overridePwd))
	} else {
		pwd = cloneBytes(b.password)
	}
	spill := b.spill
	solid := b.solid
	b.mu.Unlock()
	defer clear(pwd)

	if !ok {
		return nil, ErrEntryNotFound
	}
	entry := meta.entry
	if maxBytes > 0 && entry.Size > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, entry.Size)
	}
	// Fast-fail known encrypted entries before spawning a doomed CLI process (prevents Gallery/ThumbStore CLI storms).
	if entry.Encrypted && len(pwd) == 0 {
		return nil, ErrPasswordRequired
	}

	// Fast path for solid archives: check quota-bounded (and AES-256-GCM encrypted when needed) spill cache.
	if solid && spill != nil && (!useOverride || !entry.Encrypted) {
		if data, hit := spill.Get(innerPath); hit {
			return data, nil
		}
	}

	// Solid archive block-window batch extraction: serialize per solid block so concurrent readers
	// coalesce into a single CLI decompression pass (turning O(N^2) solid seeks into O(N)),
	// keeping zero plaintext on disk even for encrypted solid archives.
	if solid && spill != nil && !useOverride && entry.Size > 0 {
		releaseBlock, err := b.acquireBlockLock(ctx, meta.block)
		if err != nil {
			return nil, err
		}
		defer releaseBlock()

		// Re-check spill cache: a peer goroutine may have just populated our entire window.
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return nil, ErrEntryNotFound
		}
		curSpill := b.spill
		batchDisabled := b.disableBatch
		b.mu.Unlock()

		if curSpill != nil {
			if data, hit := curSpill.Get(innerPath); hit {
				return data, nil
			}
		}

		if curSpill != nil && !batchDisabled && (!entry.Encrypted || curSpill.Encrypted()) {
			if batch := b.selectSolidBatch(meta, curSpill); len(batch) >= 2 {
				select {
				case b.sem <- struct{}{}:
					data, berr := b.extractSolidBatch(ctx, batch, innerPath, pwd)
					<-b.sem
					if berr == nil {
						return data, nil
					}
					if errors.Is(berr, ErrPasswordRequired) || errors.Is(berr, ErrWrongPassword) || ctx.Err() != nil {
						return nil, berr
					}
					if errors.Is(berr, errSolidBatchMismatch) {
						b.mu.Lock()
						b.disableBatch = true
						b.mu.Unlock()
					}
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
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

	data, err := b.extractSingleEntry(ctx, entry, pwd, maxBytes)
	if err != nil {
		return nil, err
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

func (b *cliBackend) baseExtractArgs() []string {
	// -spd disables wildcard interpretation so filenames with '[' / '*' / '?' match literally.
	// -ssc enforces case-sensitive matching on Windows so Photo.png and photo.png never concatenate.
	args := []string{"e", "-so", "-bd", "-y", "-spd", "-sccUTF-8"}
	if runtime.GOOS == "windows" {
		args = append(args, "-ssc")
	}
	if b.codePage != "" {
		args = append(args, "-mcp="+b.codePage)
	}
	return args
}

func (b *cliBackend) extractSingleEntry(ctx context.Context, entry Entry, pwd []byte, maxBytes int64) ([]byte, error) {
	extCtx, cancel := context.WithTimeout(ctx, defaultCLIExtractTimeout)
	defer cancel()

	args := b.baseExtractArgs()
	args, cleanInc, err := appendCLIIncludeArgs(args, []string{entry.RawName}, false)
	if err != nil {
		return nil, err
	}
	defer cleanInc()

	args, stdin, wipeStdin := applyCLIPassword(args, pwd)
	defer wipeStdin()
	args = append(args, "--", safeCLIArchivePath(b.archivePath))

	cmd := exec.CommandContext(extCtx, b.cli.Path, args...)
	configureCommand(cmd)
	cmd.Stdin = stdin
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	data, readErr := readBoundedExact(extCtx, stdoutPipe, entry.Size, maxBytes, entry.Path)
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
		if cerr := classifyCLIError(stderr.String(), len(pwd) > 0); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("archive extract failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	if len(data) == 0 && entry.Size > 0 {
		// Some archives return exit 0 with empty stdout when password is missing or entry did not match.
		if entry.Encrypted {
			if len(pwd) == 0 {
				return nil, ErrPasswordRequired
			}
			return nil, ErrWrongPassword
		}
		return nil, ErrEntryNotFound
	}
	return data, nil
}

// extractSolidBatch extracts an archive-ordered batch of entries via a single `7z e -so` call,
// splitting stdout in memory by each entry's exact `Size` from `-slt`, verifying zero truncation
// and zero extra trailing bytes before committing every entry into SpillCache (AES-256-GCM
// encrypted when the archive is encrypted — zero plaintext ever touches disk).
func (b *cliBackend) extractSolidBatch(ctx context.Context, batch []cliEntryMeta, targetPath string, pwd []byte) ([]byte, error) {
	extCtx, cancel := context.WithTimeout(ctx, defaultCLIBatchExtractTimeout)
	defer cancel()

	rawNames := make([]string, len(batch))
	for i, m := range batch {
		rawNames[i] = m.entry.RawName
	}

	args := b.baseExtractArgs()
	args, cleanInc, err := appendCLIIncludeArgs(args, rawNames, false)
	if err != nil {
		return nil, err
	}
	defer cleanInc()

	args, stdin, wipeStdin := applyCLIPassword(args, pwd)
	defer wipeStdin()
	args = append(args, "--", safeCLIArchivePath(b.archivePath))

	cmd := exec.CommandContext(extCtx, b.cli.Path, args...)
	configureCommand(cmd)
	cmd.Stdin = stdin
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	results := make([][]byte, len(batch))
	var readErr error
	for i, m := range batch {
		buf := make([]byte, m.entry.Size)
		if err := readExactChunked(extCtx, stdoutPipe, buf); err != nil {
			readErr = err
			break
		}
		results[i] = buf
	}

	var extraN int
	var extraErr error
	if readErr == nil {
		var extra [1]byte
		extraN, extraErr = io.ReadFull(stdoutPipe, extra[:])
		if extraN > 0 {
			// Runaway / misaligned multi-entry stream: kill child immediately and fall back cleanly.
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
			return nil, errSolidBatchMismatch
		}
	} else if extCtx.Err() != nil {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if waitErr != nil {
		if cerr := classifyCLIError(stderr.String(), len(pwd) > 0); cerr != nil {
			return nil, cerr
		}
		if readErr != nil {
			return nil, fmt.Errorf("archive batch extract failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("archive batch extract failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	if readErr != nil {
		// Process exited 0, yet stdout yielded fewer bytes than sum(entry.Size).
		if cerr := classifyCLIError(stderr.String(), len(pwd) > 0); cerr != nil {
			return nil, cerr
		}
		return nil, errSolidBatchMismatch
	}
	if extraErr != nil && extraErr != io.EOF && extraErr != io.ErrUnexpectedEOF {
		return nil, errSolidBatchMismatch
	}

	// Commit every entry atomically into SpillCache (target last so it stays hottest in LRU).
	b.mu.Lock()
	curSpill := b.spill
	b.mu.Unlock()

	var targetData []byte
	targetIdx := -1
	for i, m := range batch {
		if m.entry.Path == targetPath {
			targetData = results[i]
			targetIdx = i
			continue
		}
		if curSpill != nil && (!m.entry.Encrypted || curSpill.Encrypted()) {
			_ = curSpill.Put(m.entry.Path, results[i])
		}
	}
	if targetIdx >= 0 && curSpill != nil && (!batch[targetIdx].entry.Encrypted || curSpill.Encrypted()) {
		_ = curSpill.Put(targetPath, targetData)
	}
	if targetData == nil {
		return nil, errSolidBatchMismatch
	}
	return targetData, nil
}

func readExactChunked(ctx context.Context, r io.Reader, dst []byte) error {
	var off int64
	total := int64(len(dst))
	for off < total {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(off+readChunkBytes, total)
		n, err := io.ReadFull(r, dst[off:end])
		off += int64(n)
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *cliBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	if len(b.password) > 0 {
		clear(b.password)
		b.password = nil
	}
	spill := b.spill
	b.spill = nil
	b.byPath = nil
	b.entries = nil
	b.metas = nil
	b.blockLocks = nil
	b.mu.Unlock()

	if spill != nil {
		spill.Close()
	}
	return nil
}
