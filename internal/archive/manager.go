package archive

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	maxRecentPasswords = 3
	recentPasswordTTL  = 15 * time.Minute
)

type recentPasswordEntry struct {
	secret    []byte
	expiresAt time.Time
}

func wipeRecentPasswordEntry(e *recentPasswordEntry) {
	if len(e.secret) > 0 {
		clear(e.secret)
		e.secret = nil
	}
	e.expiresAt = time.Time{}
}

func wipePasswordSlices(list [][]byte) {
	for i := range list {
		if len(list[i]) > 0 {
			clear(list[i])
			list[i] = nil
		}
	}
}

type passwordBackend interface {
	Password() string
	ReadEntryWithPassword(ctx context.Context, innerPath, password string, maxBytes int64) ([]byte, error)
}

type headerBackend interface {
	ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error)
}

// Session represents an open read-only archive browsing session.
type Session struct {
	ArchivePath string
	Backend     Backend

	probeMu     sync.Mutex
	mu          sync.RWMutex
	entryByPath map[string]Entry
}

// Entries returns a copy of the archive's image entries.
func (s *Session) Entries() []Entry {
	if s == nil || s.Backend == nil {
		return nil
	}
	return s.Backend.Entries()
}

// EntryInfo looks up metadata for a single internal entry path.
func (s *Session) EntryInfo(innerPath string) (Entry, bool) {
	if s == nil {
		return Entry{}, false
	}
	s.mu.RLock()
	e, ok := s.entryByPath[innerPath]
	s.mu.RUnlock()
	return e, ok
}

// IsEncrypted reports whether the archive or any of its entries is encrypted.
func (s *Session) IsEncrypted() bool {
	return s != nil && s.Backend != nil && s.Backend.IsEncrypted()
}

// IsSolid reports whether the archive uses solid compression.
func (s *Session) IsSolid() bool {
	return s != nil && s.Backend != nil && s.Backend.IsSolid()
}

// Kind returns the active backend identifier ("zip", "nanazip", "7zip", "custom").
func (s *Session) Kind() string {
	if s == nil || s.Backend == nil {
		return ""
	}
	return s.Backend.Kind()
}

// Password returns the active in-memory password for this session, if any.
func (s *Session) Password() string {
	if s == nil || s.Backend == nil {
		return ""
	}
	if pb, ok := s.Backend.(passwordBackend); ok {
		return pb.Password()
	}
	return ""
}

// SetPassword updates the in-memory password for this session (never persisted).
func (s *Session) SetPassword(password string) {
	if s == nil || s.Backend == nil {
		return
	}
	s.Backend.SetPassword(password)
}

// ReadEntry extracts a single internal entry into memory (bounded by maxBytes).
func (s *Session) ReadEntry(ctx context.Context, innerPath string, maxBytes int64) ([]byte, error) {
	if s == nil || s.Backend == nil {
		return nil, ErrEntryNotFound
	}
	return s.Backend.ReadEntry(ctx, innerPath, maxBytes)
}

// ReadEntryHeader reads up to maxHeaderBytes from the beginning of an internal entry
// (avoiding full decompression for metadata/EXIF inspection on ZIP/TAR/spilled entries).
func (s *Session) ReadEntryHeader(ctx context.Context, innerPath string, maxHeaderBytes int64) ([]byte, error) {
	if s == nil || s.Backend == nil {
		return nil, ErrEntryNotFound
	}
	if hb, ok := s.Backend.(headerBackend); ok {
		return hb.ReadEntryHeader(ctx, innerPath, maxHeaderBytes)
	}
	data, err := s.Backend.ReadEntry(ctx, innerPath, 32<<20)
	if err != nil {
		return nil, err
	}
	if maxHeaderBytes > 0 && int64(len(data)) > maxHeaderBytes {
		return data[:maxHeaderBytes], nil
	}
	return data, nil
}

func (s *Session) readEntryWithPassword(ctx context.Context, innerPath, password string, maxBytes int64) ([]byte, error) {
	if s == nil || s.Backend == nil {
		return nil, ErrEntryNotFound
	}
	if pb, ok := s.Backend.(passwordBackend); ok {
		return pb.ReadEntryWithPassword(ctx, innerPath, password, maxBytes)
	}
	return s.Backend.ReadEntry(ctx, innerPath, maxBytes)
}

// Close releases all backend resources, wipes ephemeral keys, and deletes temp spill files.
func (s *Session) Close() error {
	if s == nil || s.Backend == nil {
		return nil
	}
	return s.Backend.Close()
}

// Manager coordinates open archive sessions, CLI detection, spill cache quota,
// optional filename encoding override, and an in-memory TTL-bounded pool of recently
// successful passwords stored as zeroable byte slices (never written to disk).
type Manager struct {
	mu               sync.Mutex
	sessions         map[string]*Session
	customCLIPath    string
	encodingOverride string
	spillQuotaBytes  int64
	recentPasswords  []recentPasswordEntry
	nowFunc          func() time.Time
}

// NewManager constructs an isolated Manager (useful for unit tests).
func NewManager() *Manager {
	return &Manager{
		sessions:        make(map[string]*Session),
		spillQuotaBytes: DefaultSpillQuotaBytes,
	}
}

// DefaultManager is the application-wide archive session manager.
var DefaultManager = NewManager()

func normArchiveKey(p string) string {
	c := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(c)
	}
	return c
}

func (m *Manager) now() time.Time {
	if m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

// SetCustomCLI configures an optional user-specified path to NanaZipC.exe or 7z.exe.
func (m *Manager) SetCustomCLI(path string) {
	m.mu.Lock()
	m.customCLIPath = strings.TrimSpace(path)
	m.mu.Unlock()
}

// SetEncodingOverride configures an optional archive filename encoding or Windows codepage
// override (e.g. "", "auto", "utf-8", "shift-jis"/"932", "gb18030"/"936", "big5"/"950",
// "euc-kr"/"949", "cp437"/"437"). Empty or "auto" enables archive-level auto-detection.
func (m *Manager) SetEncodingOverride(enc string) {
	m.mu.Lock()
	m.encodingOverride = strings.TrimSpace(enc)
	m.mu.Unlock()
}

// EncodingOverride returns the currently configured archive filename encoding override.
func (m *Manager) EncodingOverride() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.encodingOverride
}

// SetSpillQuotaMB sets the temporary disk spill budget for solid archives (clamped to [32, 2048] MiB).
func (m *Manager) SetSpillQuotaMB(mb int) {
	if mb < 32 {
		mb = 32
	}
	if mb > 2048 {
		mb = 2048
	}
	m.mu.Lock()
	m.spillQuotaBytes = int64(mb) << 20
	m.mu.Unlock()
}

// DetectActiveCLI returns the currently detected external 7-Zip/NanaZip CLI if available.
func (m *Manager) DetectActiveCLI() (CLIInfo, bool) {
	m.mu.Lock()
	custom := m.customCLIPath
	m.mu.Unlock()
	return DetectCLI(custom)
}

func (m *Manager) pruneExpiredPasswordsLocked(now time.Time) {
	if len(m.recentPasswords) == 0 {
		return
	}
	kept := m.recentPasswords[:0]
	for i := range m.recentPasswords {
		if m.recentPasswords[i].expiresAt.After(now) && len(m.recentPasswords[i].secret) > 0 {
			kept = append(kept, m.recentPasswords[i])
		} else {
			wipeRecentPasswordEntry(&m.recentPasswords[i])
		}
	}
	for i := len(kept); i < len(m.recentPasswords); i++ {
		m.recentPasswords[i] = recentPasswordEntry{}
	}
	m.recentPasswords = kept
}

func (m *Manager) recordRecentPassword(pwd string) {
	if pwd == "" {
		return
	}
	m.recordRecentPasswordBytes([]byte(pwd))
}

func (m *Manager) recordRecentPasswordBytes(pwd []byte) {
	if len(pwd) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.pruneExpiredPasswordsLocked(now)

	exp := now.Add(recentPasswordTTL)
	fresh := recentPasswordEntry{
		secret:    cloneBytes(pwd),
		expiresAt: exp,
	}
	next := make([]recentPasswordEntry, 0, maxRecentPasswords)
	next = append(next, fresh)
	for i := range m.recentPasswords {
		if bytes.Equal(m.recentPasswords[i].secret, pwd) {
			wipeRecentPasswordEntry(&m.recentPasswords[i])
			continue
		}
		if len(next) < maxRecentPasswords {
			next = append(next, m.recentPasswords[i])
		} else {
			wipeRecentPasswordEntry(&m.recentPasswords[i])
		}
	}
	m.recentPasswords = next
}

func (m *Manager) snapshotRecentPasswords() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneExpiredPasswordsLocked(m.now())
	if len(m.recentPasswords) == 0 {
		return nil
	}
	out := make([][]byte, len(m.recentPasswords))
	for i := range m.recentPasswords {
		out[i] = cloneBytes(m.recentPasswords[i].secret)
	}
	return out
}

// ClearPasswords wipes all cached in-memory recent archive passwords immediately.
func (m *Manager) ClearPasswords() {
	m.mu.Lock()
	for i := range m.recentPasswords {
		wipeRecentPasswordEntry(&m.recentPasswords[i])
	}
	m.recentPasswords = nil
	m.mu.Unlock()
}

// Open opens archivePath (closing any previous session for the same archive) and filters entries.
// When password == "", it automatically tries the built-in zip backend first for .zip/.cbz,
// falls back to NanaZipC/7z on encrypted zip or non-zip formats, and silently tries recent
// in-memory passwords before returning ErrPasswordRequired.
func (m *Manager) Open(ctx context.Context, archivePath, password string, filter func(string) bool) (*Session, error) {
	session, err := m.Prepare(ctx, archivePath, password, filter)
	if err != nil {
		return nil, err
	}
	m.Activate(session)
	return session, nil
}

func (m *Manager) Prepare(ctx context.Context, archivePath, password string, filter func(string) bool) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(archivePath)
	if err != nil {
		abs = filepath.Clean(archivePath)
	}
	m.mu.Lock()
	customCLI := m.customCLIPath
	encOverride := m.encodingOverride
	quota := m.spillQuotaBytes
	m.mu.Unlock()

	// Include supported nested sub-archives (.zip/.cbz/.tar/.tar.gz/.tar.bz2) in outer scan
	// so multi-volume archive collections expand transparently (read-only) with strict bomb guards.
	outerFilter := filter
	if filter != nil {
		outerFilter = func(p string) bool {
			return filter(p) || IsNestedArchiveExt(p)
		}
	}

	var backend Backend
	// 1. Fast path: built-in pure Go archive/zip for unencrypted .zip / .cbz.
	if IsZipExt(abs) && password == "" {
		b, zerr := openZipBackendWithEncoding(ctx, abs, encOverride, outerFilter)
		if zerr == nil {
			backend = b
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		} else if !errors.Is(zerr, errZipNeedsCLI) {
			if _, ok := DetectCLI(customCLI); !ok {
				return nil, zerr
			}
		}
	}

	// 1b. Native & two-stage tar path (.tar, .tar.gz/.tgz, .tar.bz2/.tbz2, .tar.xz/.txz, .tar.zst/.tzst).
	if backend == nil {
		if comp, isTar := TarCompression(abs); isTar {
			b, terr := openTarBackendWithEncoding(ctx, abs, comp, customCLI, encOverride, quota, outerFilter)
			if terr != nil {
				return nil, terr
			}
			backend = b
		}
	}

	// 2. External 7-Zip / NanaZip CLI backend.
	var matchedRecent []byte
	defer clear(matchedRecent)
	if backend == nil {
		cli, ok := DetectCLI(customCLI)
		if !ok {
			return nil, ErrBackendNotFound
		}
		b, cerr := openCLIBackendWithEncoding(ctx, cli, abs, password, encOverride, quota, outerFilter)
		if cerr != nil && password == "" && errors.Is(cerr, ErrPasswordRequired) {
			// Silently try recent in-memory passwords before prompting the user.
			cands := m.snapshotRecentPasswords()
			defer wipePasswordSlices(cands)
			for _, cand := range cands {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if b2, err2 := openCLIBackendWithEncoding(ctx, cli, abs, string(cand), encOverride, quota, outerFilter); err2 == nil {
					b = b2
					cerr = nil
					matchedRecent = cloneBytes(cand)
					break
				}
			}
		}
		if cerr != nil {
			return nil, cerr
		}
		backend = b
	}

	// 3. Read-only recursive expansion of nested archives (up to maxArchiveNestDepth = 2).
	if hasNestedArchiveEntries(backend.Entries()) {
		nb, nerr := expandNestedBackend(ctx, backend, encOverride, quota, filter)
		if nerr != nil && password == "" && errors.Is(nerr, ErrPasswordRequired) {
			// Content-encrypted outer archive containing only nested archives: silently try recent passwords.
			cands := m.snapshotRecentPasswords()
			defer wipePasswordSlices(cands)
			for _, cand := range cands {
				if ctx.Err() != nil {
					_ = backend.Close()
					return nil, ctx.Err()
				}
				candStr := string(cand)
				backend.SetPassword(candStr)
				if nb2, err2 := expandNestedBackend(ctx, backend, encOverride, quota, filter); err2 == nil {
					nb = nb2
					nerr = nil
					matchedRecent = cloneBytes(cand)
					break
				}
			}
			if nerr != nil {
				backend.SetPassword("")
			}
		}
		if nerr != nil {
			_ = backend.Close()
			return nil, nerr
		}
		backend = nb
	}

	entries := backend.Entries()
	if filter != nil && len(entries) == 0 {
		_ = backend.Close()
		return nil, ErrNoImages
	}
	if password != "" {
		m.recordRecentPassword(password)
	} else if len(matchedRecent) > 0 {
		m.recordRecentPasswordBytes(matchedRecent)
	}

	byPath := make(map[string]Entry, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			_ = backend.Close()
			return nil, err
		}
		byPath[e.Path] = e
	}
	return &Session{
		ArchivePath: abs,
		Backend:     backend,
		entryByPath: byPath,
	}, nil
}

func (m *Manager) Activate(sess *Session) {
	key := normArchiveKey(sess.ArchivePath)
	m.mu.Lock()
	old := m.sessions[key]
	m.sessions[key] = sess
	m.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

// ActiveSession returns the open session for archivePath (or virtualPath), if any.
func (m *Manager) ActiveSession(pathOrVirtual string) *Session {
	arc := ContainerPath(pathOrVirtual)
	if arc == "" {
		return nil
	}
	key := normArchiveKey(arc)
	m.mu.Lock()
	sess := m.sessions[key]
	m.mu.Unlock()
	return sess
}

// ActivePassword returns the active in-memory password for an open archive session, if any.
func (m *Manager) ActivePassword(pathOrVirtual string) string {
	if sess := m.ActiveSession(pathOrVirtual); sess != nil {
		return sess.Password()
	}
	return ""
}

// UpdatePassword updates the password of an already-open content-encrypted session.
// Recent-password recording is deferred until an entry is successfully decrypted so typos
// never evict valid passwords from the in-memory recent pool.
func (m *Manager) UpdatePassword(archivePath, password string) {
	if sess := m.ActiveSession(archivePath); sess != nil {
		sess.SetPassword(password)
	}
}

// ReadEntry reads a virtual path ("archive.7z|dir/01.jpg") using its active session.
// If the entry is content-encrypted and no password was set yet, it silently attempts
// recent in-memory passwords without mutating shared session state until one succeeds.
func (m *Manager) ReadEntry(ctx context.Context, virtualPath string, maxBytes int64) ([]byte, error) {
	arc, inner, ok := SplitVirtualPath(virtualPath)
	if !ok {
		return nil, ErrEntryNotFound
	}
	sess := m.ActiveSession(arc)
	if sess == nil {
		return nil, ErrEntryNotFound
	}
	data, err := sess.ReadEntry(ctx, inner, maxBytes)
	if err == nil {
		if pwd := sess.Password(); pwd != "" {
			m.recordRecentPassword(pwd)
		}
		return data, nil
	}
	if errors.Is(err, ErrPasswordRequired) {
		sess.probeMu.Lock()
		defer sess.probeMu.Unlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Another goroutine or user input may have unlocked the session while we waited.
		if pwd := sess.Password(); pwd != "" {
			if d2, err2 := sess.ReadEntry(ctx, inner, maxBytes); err2 == nil {
				m.recordRecentPassword(pwd)
				return d2, nil
			} else {
				return nil, err2
			}
		}
		cands := m.snapshotRecentPasswords()
		defer wipePasswordSlices(cands)
		for _, cand := range cands {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			candStr := string(cand)
			if d2, err2 := sess.readEntryWithPassword(ctx, inner, candStr, maxBytes); err2 == nil {
				sess.SetPassword(candStr)
				m.recordRecentPasswordBytes(cand)
				return d2, nil
			}
		}
	}
	return data, err
}

// ReadEntryHeader reads up to maxHeaderBytes from a virtual path for fast EXIF/header inspection.
func (m *Manager) ReadEntryHeader(ctx context.Context, virtualPath string, maxHeaderBytes int64) ([]byte, error) {
	arc, inner, ok := SplitVirtualPath(virtualPath)
	if !ok {
		return nil, ErrEntryNotFound
	}
	sess := m.ActiveSession(arc)
	if sess == nil {
		return nil, ErrEntryNotFound
	}
	return sess.ReadEntryHeader(ctx, inner, maxHeaderBytes)
}

// EntryInfo returns metadata for a virtual path from its active session.
func (m *Manager) EntryInfo(virtualPath string) (Entry, bool) {
	arc, inner, ok := SplitVirtualPath(virtualPath)
	if !ok {
		return Entry{}, false
	}
	sess := m.ActiveSession(arc)
	if sess == nil {
		return Entry{}, false
	}
	return sess.EntryInfo(inner)
}

// CloseSession closes and removes the session for archivePath.
func (m *Manager) CloseSession(archivePath string) {
	key := normArchiveKey(ContainerPath(archivePath))
	m.mu.Lock()
	sess := m.sessions[key]
	delete(m.sessions, key)
	m.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
}

// CloseAll closes all open archive sessions and wipes in-memory passwords.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	all := make([]*Session, 0, len(m.sessions))
	for k, s := range m.sessions {
		all = append(all, s)
		delete(m.sessions, k)
	}
	for i := range m.recentPasswords {
		wipeRecentPasswordEntry(&m.recentPasswords[i])
	}
	m.recentPasswords = nil
	m.mu.Unlock()
	for _, s := range all {
		_ = s.Close()
	}
}

// Package-level convenience wrappers around DefaultManager.
func SetCustomCLI(path string)          { DefaultManager.SetCustomCLI(path) }
func SetEncodingOverride(enc string)    { DefaultManager.SetEncodingOverride(enc) }
func EncodingOverride() string          { return DefaultManager.EncodingOverride() }
func SetSpillQuotaMB(mb int)            { DefaultManager.SetSpillQuotaMB(mb) }
func DetectActiveCLI() (CLIInfo, bool)  { return DefaultManager.DetectActiveCLI() }
func ActiveSession(p string) *Session   { return DefaultManager.ActiveSession(p) }
func ActivePassword(p string) string    { return DefaultManager.ActivePassword(p) }
func UpdatePassword(arc, pwd string)    { DefaultManager.UpdatePassword(arc, pwd) }
func ClearPasswords()                   { DefaultManager.ClearPasswords() }
func CloseSession(arc string)           { DefaultManager.CloseSession(arc) }
func CloseAll()                         { DefaultManager.CloseAll() }
func EntryInfo(vp string) (Entry, bool) { return DefaultManager.EntryInfo(vp) }
func ReadEntry(ctx context.Context, vp string, maxBytes int64) ([]byte, error) {
	return DefaultManager.ReadEntry(ctx, vp, maxBytes)
}
func ReadEntryHeader(ctx context.Context, vp string, maxHeaderBytes int64) ([]byte, error) {
	return DefaultManager.ReadEntryHeader(ctx, vp, maxHeaderBytes)
}
