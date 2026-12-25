package archive

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const (
	// maxArchiveNestDepth caps recursive nested archive expansion:
	// depth 0 = outer container, depth 1 = child archive (outer.zip|vol1.cbz|01.jpg),
	// depth 2 = grandchild archive (outer.zip|part1.zip|vol1.cbz|01.jpg). Depth >= 3 is blocked.
	maxArchiveNestDepth = 2
)

// Guardrail budgets for nested archive expansion (package variables so bomb unit tests
// can exercise tight limits quickly while production enforces strict defaults).
var (
	maxNestedArchiveBytes      int64 = 64 << 20  // 64 MiB max per nested sub-archive container
	maxNestedTotalArchiveBytes int64 = 256 << 20 // 256 MiB total nested container bytes per session
	maxNestedTotalEntries            = 10000     // max combined entries across outer + nested archives
	maxNestedArchiveCount            = 64        // max sub-archives expanded per session
)

type nestedContainerStep struct {
	name    string // sanitized entry path inside its parent container
	rawName string // exact raw entry name inside its parent container (for tar lookup)
	zipIdx  int    // >= 0 when parent is a ZIP/CBZ, -1 for outer backend or TAR
}

type nestedEntryRef struct {
	entry       Entry
	steps       []nestedContainerStep // chain of nested containers from outer backend down to leaf's parent
	leafRawName string
	leafZipIdx  int // >= 0 when innermost container is ZIP/CBZ, -1 for TAR
}

type nestedExpandState struct {
	encOverride   string
	filter        func(string) bool
	entries       []Entry
	seen          map[string]bool
	direct        map[string]bool
	nested        map[string]nestedEntryRef
	spill         *SpillCache
	memContainers map[string][]byte
	totalBytes    int64
	nestedCount   int
	encrypted     bool
	sawPwdErr     error
}

type nestedBackend struct {
	parent        Backend
	encOverride   string
	encrypted     bool
	entries       []Entry
	direct        map[string]bool
	nested        map[string]nestedEntryRef
	spill         *SpillCache
	memContainers map[string][]byte
	mu            sync.Mutex
	closed        bool
}

func hasNestedArchiveEntries(entries []Entry) bool {
	for _, e := range entries {
		if IsNestedArchiveExt(e.Path) {
			return true
		}
	}
	return false
}

func nestedContainerKey(steps []nestedContainerStep) string {
	if len(steps) == 1 {
		return steps[0].name
	}
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = s.name
	}
	return strings.Join(parts, VirtualSep)
}

// expandNestedBackend wraps parent in a read-only nestedBackend when parent contains any
// supported nested sub-archives (.zip/.cbz/.tar/.tar.gz/.tar.bz2).
// Encrypted parent archives NEVER write plaintext sub-archives or images to disk: sub-archives
// are kept in memory or in an ephemeral AES-256-GCM encrypted SpillCache.
func expandNestedBackend(
	ctx context.Context,
	parent Backend,
	encodingOverride string,
	spillQuotaBytes int64,
	filter func(string) bool,
) (Backend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parentEntries := parent.Entries()
	if !hasNestedArchiveEntries(parentEntries) {
		return parent, nil
	}

	parentEnc := parent.IsEncrypted()
	if !parentEnc {
		for _, e := range parentEntries {
			if e.Encrypted {
				parentEnc = true
				break
			}
		}
	}

	var spill *SpillCache
	if sc, err := NewSpillCache(parentEnc, spillQuotaBytes); err == nil {
		spill = sc
	}

	st := &nestedExpandState{
		encOverride:   encodingOverride,
		filter:        filter,
		entries:       make([]Entry, 0, len(parentEntries)),
		seen:          make(map[string]bool, len(parentEntries)),
		direct:        make(map[string]bool),
		nested:        make(map[string]nestedEntryRef),
		spill:         spill,
		memContainers: make(map[string][]byte),
		encrypted:     parentEnc,
	}

	for _, e := range parentEntries {
		if err := ctx.Err(); err != nil {
			st.cleanup()
			return nil, err
		}
		if len(st.entries) >= maxNestedTotalEntries {
			break
		}
		if IsNestedArchiveExt(e.Path) {
			if maxArchiveNestDepth < 1 {
				continue
			}
			if st.nestedCount >= maxNestedArchiveCount {
				continue
			}
			if e.Size > maxNestedArchiveBytes || st.totalBytes+max(e.Size, 0) > maxNestedTotalArchiveBytes {
				continue
			}
			readLimit := min(maxNestedArchiveBytes, maxNestedTotalArchiveBytes-st.totalBytes)
			if readLimit <= 0 {
				continue
			}
			subBytes, rerr := parent.ReadEntry(ctx, e.Path, readLimit)
			if rerr != nil {
				if errors.Is(rerr, ErrPasswordRequired) || errors.Is(rerr, ErrWrongPassword) {
					if st.sawPwdErr == nil {
						st.sawPwdErr = rerr
					}
				}
				continue
			}
			if len(subBytes) == 0 || int64(len(subBytes)) > readLimit {
				continue
			}
			st.nestedCount++
			st.totalBytes += int64(len(subBytes))
			step := nestedContainerStep{
				name:    e.Path,
				rawName: e.RawName,
				zipIdx:  -1,
			}
			steps := []nestedContainerStep{step}
			st.expandContainerBytes(ctx, steps, subBytes, 1, parentEnc || e.Encrypted)
			continue
		}

		if filter != nil && !filter(e.Path) {
			continue
		}
		if st.seen[e.Path] {
			continue
		}
		st.seen[e.Path] = true
		st.direct[e.Path] = true
		st.entries = append(st.entries, e)
	}

	if len(st.entries) == 0 && st.sawPwdErr != nil {
		st.cleanup()
		return nil, st.sawPwdErr
	}

	return &nestedBackend{
		parent:        parent,
		encOverride:   encodingOverride,
		encrypted:     st.encrypted,
		entries:       st.entries,
		direct:        st.direct,
		nested:        st.nested,
		spill:         st.spill,
		memContainers: st.memContainers,
	}, nil
}

func (st *nestedExpandState) cleanup() {
	if st.spill != nil {
		st.spill.Close()
		st.spill = nil
	}
	for k, b := range st.memContainers {
		clear(b)
		delete(st.memContainers, k)
	}
}

func (st *nestedExpandState) storeContainer(key string, data []byte) {
	if len(data) == 0 {
		return
	}
	if st.spill != nil {
		if err := st.spill.Put(key, data); err == nil && st.spill.Has(key) {
			return
		}
	}
	// Bounded in-memory fallback if SpillCache unavailable or entry exceeded spill quota.
	cp := make([]byte, len(data))
	copy(cp, data)
	st.memContainers[key] = cp
}

func (st *nestedExpandState) expandContainerBytes(
	ctx context.Context,
	steps []nestedContainerStep,
	data []byte,
	depth int,
	inheritedEncrypted bool,
) {
	if err := ctx.Err(); err != nil || depth > maxArchiveNestDepth || len(st.entries) >= maxNestedTotalEntries {
		return
	}
	containerName := steps[len(steps)-1].name
	prefix := nestedContainerKey(steps)
	subFilter := func(p string) bool {
		if IsNestedArchiveExt(p) {
			return true
		}
		return st.filter == nil || st.filter(p)
	}

	addedAnyLeaf := false
	if IsZipExt(containerName) {
		zEntries, err := listZipBytesWithEncoding(ctx, data, st.encOverride, maxNestedArchiveBytes, subFilter)
		if err != nil {
			return
		}
		for _, ze := range zEntries {
			if ctx.Err() != nil || len(st.entries) >= maxNestedTotalEntries {
				break
			}
			e := ze.entry
			if IsNestedArchiveExt(e.Path) {
				if depth >= maxArchiveNestDepth || st.nestedCount >= maxNestedArchiveCount {
					continue
				}
				if e.Size > maxNestedArchiveBytes || st.totalBytes+max(e.Size, 0) > maxNestedTotalArchiveBytes {
					continue
				}
				readLimit := min(maxNestedArchiveBytes, maxNestedTotalArchiveBytes-st.totalBytes)
				if readLimit <= 0 {
					continue
				}
				childBytes, rerr := readZipBytesEntry(ctx, data, ze.fileIdx, e.Path, readLimit, false)
				if rerr != nil || len(childBytes) == 0 || int64(len(childBytes)) > readLimit {
					continue
				}
				st.nestedCount++
				st.totalBytes += int64(len(childBytes))
				childSteps := append(append([]nestedContainerStep(nil), steps...), nestedContainerStep{
					name:    e.Path,
					rawName: e.RawName,
					zipIdx:  ze.fileIdx,
				})
				st.expandContainerBytes(ctx, childSteps, childBytes, depth+1, inheritedEncrypted || e.Encrypted)
				continue
			}
			if st.filter != nil && !st.filter(e.Path) {
				continue
			}
			fullInner := prefix + VirtualSep + e.Path
			if st.seen[fullInner] {
				continue
			}
			st.seen[fullInner] = true
			outEnt := Entry{
				Path:      fullInner,
				RawName:   e.RawName,
				Size:      e.Size,
				ModTime:   e.ModTime,
				Encrypted: inheritedEncrypted || e.Encrypted,
			}
			st.entries = append(st.entries, outEnt)
			st.nested[fullInner] = nestedEntryRef{
				entry:       outEnt,
				steps:       append([]nestedContainerStep(nil), steps...),
				leafRawName: e.RawName,
				leafZipIdx:  ze.fileIdx,
			}
			addedAnyLeaf = true
		}
		if addedAnyLeaf {
			st.storeContainer(prefix, data)
		}
		return
	}

	comp, ok := tarCompressionRaw(containerName)
	if !ok || (comp != "none" && comp != "gzip" && comp != "bzip2") {
		return
	}
	tEntries, err := listTarBytesWithEncoding(ctx, data, comp, st.encOverride, maxNestedArchiveBytes, subFilter)
	if err != nil {
		return
	}
	for _, e := range tEntries {
		if ctx.Err() != nil || len(st.entries) >= maxNestedTotalEntries {
			break
		}
		if IsNestedArchiveExt(e.Path) {
			if depth >= maxArchiveNestDepth || st.nestedCount >= maxNestedArchiveCount {
				continue
			}
			if e.Size > maxNestedArchiveBytes || st.totalBytes+max(e.Size, 0) > maxNestedTotalArchiveBytes {
				continue
			}
			readLimit := min(maxNestedArchiveBytes, maxNestedTotalArchiveBytes-st.totalBytes)
			if readLimit <= 0 {
				continue
			}
			childBytes, rerr := readTarBytesEntry(ctx, data, comp, e.RawName, e.Path, maxNestedArchiveBytes, readLimit, false)
			if rerr != nil || len(childBytes) == 0 || int64(len(childBytes)) > readLimit {
				continue
			}
			st.nestedCount++
			st.totalBytes += int64(len(childBytes))
			childSteps := append(append([]nestedContainerStep(nil), steps...), nestedContainerStep{
				name:    e.Path,
				rawName: e.RawName,
				zipIdx:  -1,
			})
			st.expandContainerBytes(ctx, childSteps, childBytes, depth+1, inheritedEncrypted || e.Encrypted)
			continue
		}
		if st.filter != nil && !st.filter(e.Path) {
			continue
		}
		fullInner := prefix + VirtualSep + e.Path
		if st.seen[fullInner] {
			continue
		}
		st.seen[fullInner] = true
		outEnt := Entry{
			Path:      fullInner,
			RawName:   e.RawName,
			Size:      e.Size,
			ModTime:   e.ModTime,
			Encrypted: inheritedEncrypted || e.Encrypted,
		}
		st.entries = append(st.entries, outEnt)
		st.nested[fullInner] = nestedEntryRef{
			entry:       outEnt,
			steps:       append([]nestedContainerStep(nil), steps...),
			leafRawName: e.RawName,
			leafZipIdx:  -1,
		}
		addedAnyLeaf = true
	}
	if addedAnyLeaf {
		st.storeContainer(prefix, data)
	}
}

func (b *nestedBackend) Kind() string      { return b.parent.Kind() }
func (b *nestedBackend) IsEncrypted() bool { return b.encrypted || b.parent.IsEncrypted() }
func (b *nestedBackend) IsSolid() bool     { return b.parent.IsSolid() }

func (b *nestedBackend) Entries() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Entry, len(b.entries))
	copy(out, b.entries)
	return out
}

func (b *nestedBackend) Password() string {
	if pb, ok := b.parent.(passwordBackend); ok {
		return pb.Password()
	}
	return ""
}

func (b *nestedBackend) SetPassword(password string) {
	b.parent.SetPassword(password)
}

func (b *nestedBackend) loadContainerBytes(ctx context.Context, steps []nestedContainerStep) ([]byte, error) {
	if len(steps) == 0 {
		return nil, ErrEntryNotFound
	}
	key := nestedContainerKey(steps)

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	spill := b.spill
	if mem, ok := b.memContainers[key]; ok {
		cp := make([]byte, len(mem))
		copy(cp, mem)
		b.mu.Unlock()
		return cp, nil
	}
	b.mu.Unlock()

	if spill != nil {
		if data, hit := spill.Get(key); hit {
			return data, nil
		}
	}

	// Spill miss (e.g. LRU eviction under quota pressure): re-extract cleanly in memory from parent.
	var data []byte
	var err error
	if len(steps) == 1 {
		data, err = b.parent.ReadEntry(ctx, steps[0].name, maxNestedArchiveBytes)
	} else {
		parentBytes, perr := b.loadContainerBytes(ctx, steps[:len(steps)-1])
		if perr != nil {
			return nil, perr
		}
		last := steps[len(steps)-1]
		parentName := steps[len(steps)-2].name
		if IsZipExt(parentName) && last.zipIdx >= 0 {
			data, err = readZipBytesEntry(ctx, parentBytes, last.zipIdx, last.name, maxNestedArchiveBytes, false)
		} else if comp, ok := tarCompressionRaw(parentName); ok {
			data, err = readTarBytesEntry(ctx, parentBytes, comp, last.rawName, last.name, maxNestedArchiveBytes, maxNestedArchiveBytes, false)
		} else {
			return nil, ErrEntryNotFound
		}
	}
	if err != nil {
		return nil, err
	}
	if spill != nil && len(data) > 0 {
		_ = spill.Put(key, data)
	}
	return data, nil
}

func (b *nestedBackend) readNestedLeaf(ctx context.Context, ref nestedEntryRef, innerPath string, maxBytes int64, headerOnly bool) ([]byte, error) {
	if !headerOnly && maxBytes > 0 && ref.entry.Size > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, ref.entry.Size)
	}
	containerBytes, err := b.loadContainerBytes(ctx, ref.steps)
	if err != nil {
		return nil, err
	}
	containerName := ref.steps[len(ref.steps)-1].name
	if IsZipExt(containerName) && ref.leafZipIdx >= 0 {
		return readZipBytesEntry(ctx, containerBytes, ref.leafZipIdx, innerPath, maxBytes, headerOnly)
	}
	if comp, ok := tarCompressionRaw(containerName); ok {
		return readTarBytesEntry(ctx, containerBytes, comp, ref.leafRawName, innerPath, maxNestedArchiveBytes, maxBytes, headerOnly)
	}
	return nil, ErrEntryNotFound
}

func (b *nestedBackend) ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	isDirect := b.direct[innerPath]
	ref, isNested := b.nested[innerPath]
	b.mu.Unlock()

	if isDirect {
		return b.parent.ReadEntry(ctx, innerPath, maxBytes)
	}
	if isNested {
		return b.readNestedLeaf(ctx, ref, innerPath, maxBytes, false)
	}
	return nil, ErrEntryNotFound
}

func (b *nestedBackend) ReadEntryWithPassword(ctx context.Context, innerPath, password string, maxBytes int64) ([]byte, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	isDirect := b.direct[innerPath]
	b.mu.Unlock()

	if isDirect {
		if pb, ok := b.parent.(passwordBackend); ok {
			return pb.ReadEntryWithPassword(ctx, innerPath, password, maxBytes)
		}
		return b.parent.ReadEntry(ctx, innerPath, maxBytes)
	}
	return b.ReadEntry(ctx, innerPath, maxBytes)
}

func (b *nestedBackend) ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrEntryNotFound
	}
	isDirect := b.direct[innerPath]
	ref, isNested := b.nested[innerPath]
	b.mu.Unlock()

	if isDirect {
		if hb, ok := b.parent.(headerBackend); ok {
			return hb.ReadEntryHeader(ctx, innerPath, maxHeaderBytes)
		}
		data, err := b.parent.ReadEntry(ctx, innerPath, 32<<20)
		if err != nil {
			return nil, err
		}
		if maxHeaderBytes > 0 && int64(len(data)) > maxHeaderBytes {
			return data[:maxHeaderBytes], nil
		}
		return data, nil
	}
	if isNested {
		return b.readNestedLeaf(ctx, ref, innerPath, maxHeaderBytes, true)
	}
	return nil, ErrEntryNotFound
}

func (b *nestedBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	spill := b.spill
	b.spill = nil
	for k, v := range b.memContainers {
		clear(v)
		delete(b.memContainers, k)
	}
	b.direct = nil
	b.nested = nil
	b.entries = nil
	b.mu.Unlock()

	if spill != nil {
		spill.Close()
	}
	return b.parent.Close()
}
