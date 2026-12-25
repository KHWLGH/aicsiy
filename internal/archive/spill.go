package archive

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	// DefaultSpillQuotaBytes is the default disk budget for solid-archive temporary spill caches (256 MiB).
	DefaultSpillQuotaBytes int64 = 256 << 20
	tempDirPrefix                = "aicsiy-arc-"
)

type spillItem struct {
	key      string
	fileName string
	size     int64
	lastUsed int64
}

// SpillCache is a quota-bounded temporary disk cache for solid archives.
// When encrypted is true, every entry is encrypted in memory with a per-session ephemeral
// AES-256-GCM key before touching disk, ensuring zero plaintext is ever written to %TEMP%.
type SpillCache struct {
	mu        sync.RWMutex
	dir       string
	encrypted bool
	maxBytes  int64
	curBytes  int64
	clock     int64
	key       []byte
	gcm       cipher.AEAD
	items     map[string]*spillItem
	closed    bool
}

// NewSpillCache creates a new session-scoped temporary spill cache.
func NewSpillCache(encrypted bool, maxBytes int64) (*SpillCache, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultSpillQuotaBytes
	}
	var rnd [6]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	var dirName string
	if startTok := currentProcessStartToken(); startTok > 0 {
		dirName = fmt.Sprintf("%s%d-%d-%s", tempDirPrefix, os.Getpid(), startTok, hex.EncodeToString(rnd[:]))
	} else {
		dirName = fmt.Sprintf("%s%d-%s", tempDirPrefix, os.Getpid(), hex.EncodeToString(rnd[:]))
	}
	dir := filepath.Join(os.TempDir(), dirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	sc := &SpillCache{
		dir:       dir,
		encrypted: encrypted,
		maxBytes:  maxBytes,
		items:     make(map[string]*spillItem),
	}
	if encrypted {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			clear(key)
			_ = os.RemoveAll(dir)
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			clear(key)
			_ = os.RemoveAll(dir)
			return nil, err
		}
		sc.key = key
		sc.gcm = gcm
	}
	return sc, nil
}

// Dir returns the temporary directory path (used for diagnostics and tests).
func (sc *SpillCache) Dir() string {
	if sc == nil {
		return ""
	}
	return sc.dir
}

// Encrypted reports whether entries written to disk are AES-256-GCM encrypted.
func (sc *SpillCache) Encrypted() bool {
	return sc != nil && sc.encrypted
}

// MaxBytes returns the configured byte quota of this spill cache.
func (sc *SpillCache) MaxBytes() int64 {
	if sc == nil {
		return 0
	}
	return sc.maxBytes
}

// Has reports whether entryKey is currently tracked in the spill cache without performing disk I/O.
func (sc *SpillCache) Has(entryKey string) bool {
	if sc == nil || entryKey == "" {
		return false
	}
	sc.mu.RLock()
	_, ok := sc.items[entryKey]
	closed := sc.closed
	sc.mu.RUnlock()
	return !closed && ok
}

// UsedBytes returns the current on-disk byte usage of this spill cache.
func (sc *SpillCache) UsedBytes() int64 {
	if sc == nil {
		return 0
	}
	sc.mu.RLock()
	defer sc.mu.RUnlock()
	return sc.curBytes
}

func spillFileName(entryKey string, encrypted bool) string {
	sum := sha256.Sum256([]byte(entryKey))
	ext := ".bin"
	if encrypted {
		ext = ".enc"
	}
	return hex.EncodeToString(sum[:16]) + ext
}

// Put stores plaintext bytes for entryKey in the spill cache (encrypting with AES-256-GCM if enabled).
// AES-GCM encryption runs lock-free and temp-file writes run under RLock (concurrent with Gets,
// while still blocking Close()'s os.RemoveAll until handles close); exclusive Lock is held only
// for atomic rename + quota/map updates. Entries larger than maxBytes are skipped without error.
func (sc *SpillCache) Put(entryKey string, plain []byte) error {
	if sc == nil || entryKey == "" || len(plain) == 0 {
		return nil
	}
	sc.mu.RLock()
	if sc.closed {
		sc.mu.RUnlock()
		return nil
	}
	encrypted := sc.encrypted
	gcm := sc.gcm
	maxBytes := sc.maxBytes
	dir := sc.dir
	sc.mu.RUnlock()

	var payload []byte
	if encrypted {
		if gcm == nil {
			return nil
		}
		ns := gcm.NonceSize()
		if int64(ns+len(plain)+gcm.Overhead()) > maxBytes {
			return nil
		}
		// Single pre-allocated buffer avoids gcm.Seal reallocating and copying the nonce.
		out := make([]byte, ns, ns+len(plain)+gcm.Overhead())
		if _, err := rand.Read(out[:ns]); err != nil {
			return err
		}
		payload = gcm.Seal(out, out[:ns], plain, []byte(entryKey))
	} else {
		payload = plain
	}
	size := int64(len(payload))
	if size > maxBytes {
		return nil
	}

	// Write temp file under RLock so concurrent Get() reads are never blocked by disk writes,
	// while Close() (which takes exclusive Lock) waits for all open temp handles before RemoveAll.
	sc.mu.RLock()
	if sc.closed {
		sc.mu.RUnlock()
		return nil
	}
	tmp, err := os.CreateTemp(dir, ".spill-*.tmp")
	if err != nil {
		sc.mu.RUnlock()
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		sc.mu.RUnlock()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		sc.mu.RUnlock()
		return err
	}
	sc.mu.RUnlock()

	fn := spillFileName(entryKey, encrypted)
	dst := filepath.Join(dir, fn)

	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		_ = os.Remove(tmpName)
		return nil
	}
	if old, ok := sc.items[entryKey]; ok {
		sc.curBytes -= old.size
		_ = os.Remove(filepath.Join(sc.dir, old.fileName))
		delete(sc.items, entryKey)
	}
	sc.evictLocked(sc.maxBytes - size)
	if err := os.Rename(tmpName, dst); err != nil {
		sc.mu.Unlock()
		_ = os.Remove(tmpName)
		return err
	}
	sc.clock++
	sc.items[entryKey] = &spillItem{
		key:      entryKey,
		fileName: fn,
		size:     size,
		lastUsed: sc.clock,
	}
	sc.curBytes += size
	sc.mu.Unlock()
	return nil
}

// GetPrefix reads at most maxBytes from a cached entry. For unencrypted spill files it reads
// only the requested leading bytes from disk instead of loading the full entry.
func (sc *SpillCache) GetPrefix(entryKey string, maxBytes int64) ([]byte, bool) {
	if sc == nil || entryKey == "" || maxBytes <= 0 {
		return nil, false
	}
	sc.mu.RLock()
	if sc.closed {
		sc.mu.RUnlock()
		return nil, false
	}
	it, ok := sc.items[entryKey]
	if !ok {
		sc.mu.RUnlock()
		return nil, false
	}
	if sc.encrypted {
		sc.mu.RUnlock()
		plain, hit := sc.Get(entryKey)
		if !hit {
			return nil, false
		}
		if int64(len(plain)) > maxBytes {
			return plain[:maxBytes], true
		}
		return plain, true
	}
	fullPath := filepath.Join(sc.dir, it.fileName)
	f, err := os.Open(fullPath)
	if err != nil {
		sc.mu.RUnlock()
		sc.removeItem(entryKey, it)
		return nil, false
	}
	limit := min(it.size, maxBytes)
	if limit <= 0 {
		_ = f.Close()
		sc.mu.RUnlock()
		return nil, true
	}
	buf := make([]byte, limit)
	n, rerr := f.Read(buf)
	for int64(n) < limit && rerr == nil {
		var m int
		m, rerr = f.Read(buf[n:])
		n += m
	}
	_ = f.Close()
	sc.mu.RUnlock()
	if n == 0 && rerr != nil {
		sc.removeItem(entryKey, it)
		return nil, false
	}
	sc.touchItem(it)
	return buf[:n], true
}

// Get retrieves and (when encrypted) decrypts entryKey from the spill cache.
// Holds RLock across os.ReadFile so Close() waits for active readers before os.RemoveAll(dir),
// eliminating Windows handle-in-use directory leaks and Put/Get partial-read races.
func (sc *SpillCache) Get(entryKey string) ([]byte, bool) {
	if sc == nil || entryKey == "" {
		return nil, false
	}
	sc.mu.RLock()
	if sc.closed {
		sc.mu.RUnlock()
		return nil, false
	}
	it, ok := sc.items[entryKey]
	if !ok {
		sc.mu.RUnlock()
		return nil, false
	}
	fullPath := filepath.Join(sc.dir, it.fileName)
	encrypted := sc.encrypted
	gcm := sc.gcm
	raw, err := os.ReadFile(fullPath)
	sc.mu.RUnlock()

	if err != nil {
		sc.removeItem(entryKey, it)
		return nil, false
	}
	if !encrypted {
		sc.touchItem(it)
		return raw, true
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		sc.removeItem(entryKey, it)
		return nil, false
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], []byte(entryKey))
	if err != nil {
		sc.removeItem(entryKey, it)
		return nil, false
	}
	sc.touchItem(it)
	return plain, true
}

func (sc *SpillCache) touchItem(target *spillItem) {
	sc.mu.Lock()
	if !sc.closed && sc.items[target.key] == target {
		sc.clock++
		target.lastUsed = sc.clock
	}
	sc.mu.Unlock()
}

func (sc *SpillCache) removeItem(entryKey string, expected *spillItem) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if it, ok := sc.items[entryKey]; ok && it == expected {
		sc.curBytes -= it.size
		_ = os.Remove(filepath.Join(sc.dir, it.fileName))
		delete(sc.items, entryKey)
	}
}

func (sc *SpillCache) evictLocked(targetBytes int64) {
	if targetBytes < 0 {
		targetBytes = 0
	}
	for sc.curBytes > targetBytes && len(sc.items) > 0 {
		var oldest *spillItem
		for _, it := range sc.items {
			if oldest == nil || it.lastUsed < oldest.lastUsed {
				oldest = it
			}
		}
		if oldest == nil {
			break
		}
		sc.curBytes -= oldest.size
		_ = os.Remove(filepath.Join(sc.dir, oldest.fileName))
		delete(sc.items, oldest.key)
	}
}

// Close removes the temporary spill directory and wipes the ephemeral encryption key from memory.
func (sc *SpillCache) Close() {
	if sc == nil {
		return
	}
	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		return
	}
	sc.closed = true
	dir := sc.dir
	if len(sc.key) > 0 {
		clear(sc.key)
		sc.key = nil
	}
	sc.gcm = nil
	sc.items = nil
	sc.curBytes = 0
	sc.mu.Unlock()

	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// parseSpillDirOwner extracts the PID and optional process creation timestamp token from
// a spill directory name:
//   - new format:    "aicsiy-arc-<pid>-<createTS>-<rnd>"
//   - legacy format: "aicsiy-arc-<pid>-<rnd>"
func parseSpillDirOwner(name string) (pid int, startToken int64, ok bool) {
	if !strings.HasPrefix(name, tempDirPrefix) {
		return 0, 0, false
	}
	rest := strings.TrimPrefix(name, tempDirPrefix)
	parts := strings.Split(rest, "-")
	switch len(parts) {
	case 2:
		if parts[0] == "" || parts[1] == "" {
			return 0, 0, false
		}
		p, err := strconv.Atoi(parts[0])
		if err != nil || p <= 0 {
			return 0, 0, false
		}
		return p, 0, true
	case 3:
		if parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return 0, 0, false
		}
		p, err := strconv.Atoi(parts[0])
		if err != nil || p <= 0 {
			return 0, 0, false
		}
		ts, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || ts <= 0 {
			return 0, 0, false
		}
		return p, ts, true
	default:
		return 0, 0, false
	}
}

// CleanupStaleTempDirs removes leftover aicsiy-arc-* temp directories belonging to dead processes
// (or recycled PIDs whose creation timestamp no longer matches) so unexpected crashes never leave
// orphaned cache files behind while never touching live instances.
func CleanupStaleTempDirs() {
	cleanupStaleTempDirsIn(os.TempDir())
}

func cleanupStaleTempDirsIn(tmpRoot string) {
	entries, err := os.ReadDir(tmpRoot)
	if err != nil {
		return
	}
	myPID := os.Getpid()
	myStart := currentProcessStartToken()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		pid, startTok, ok := parseSpillDirOwner(name)
		if !ok {
			continue
		}
		if pid == myPID {
			// Legacy format or matching creation timestamp belongs to this running process.
			if startTok <= 0 || myStart <= 0 || startTok == myStart {
				continue
			}
			// Same PID but different creation timestamp: our process recycled a crashed instance's PID.
			_ = os.RemoveAll(filepath.Join(tmpRoot, name))
			continue
		}
		if !isSpillOwnerAlive(pid, startTok) {
			_ = os.RemoveAll(filepath.Join(tmpRoot, name))
		}
	}
}
