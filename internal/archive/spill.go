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
	"time"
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
	mu        sync.Mutex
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
	dirName := fmt.Sprintf("%s%d-%s", tempDirPrefix, os.Getpid(), hex.EncodeToString(rnd[:]))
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

// UsedBytes returns the current on-disk byte usage of this spill cache.
func (sc *SpillCache) UsedBytes() int64 {
	if sc == nil {
		return 0
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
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
// Entries larger than maxBytes are skipped without error.
func (sc *SpillCache) Put(entryKey string, plain []byte) error {
	if sc == nil || entryKey == "" || len(plain) == 0 {
		return nil
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.closed {
		return nil
	}
	var payload []byte
	if sc.encrypted {
		nonce := make([]byte, sc.gcm.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		payload = sc.gcm.Seal(nonce, nonce, plain, []byte(entryKey))
	} else {
		payload = plain
	}
	size := int64(len(payload))
	if size > sc.maxBytes {
		return nil
	}
	if old, ok := sc.items[entryKey]; ok {
		sc.curBytes -= old.size
		_ = os.Remove(filepath.Join(sc.dir, old.fileName))
		delete(sc.items, entryKey)
	}
	sc.evictLocked(sc.maxBytes - size)
	fn := spillFileName(entryKey, sc.encrypted)
	dst := filepath.Join(sc.dir, fn)
	if err := os.WriteFile(dst, payload, 0o600); err != nil {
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
	return nil
}

// Get retrieves and (when encrypted) decrypts entryKey from the spill cache.
func (sc *SpillCache) Get(entryKey string) ([]byte, bool) {
	if sc == nil || entryKey == "" {
		return nil, false
	}
	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		return nil, false
	}
	it, ok := sc.items[entryKey]
	if !ok {
		sc.mu.Unlock()
		return nil, false
	}
	sc.clock++
	it.lastUsed = sc.clock
	fullPath := filepath.Join(sc.dir, it.fileName)
	encrypted := sc.encrypted
	gcm := sc.gcm
	sc.mu.Unlock()

	raw, err := os.ReadFile(fullPath)
	if err != nil {
		sc.removeKey(entryKey)
		return nil, false
	}
	if !encrypted {
		return raw, true
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		sc.removeKey(entryKey)
		return nil, false
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], []byte(entryKey))
	if err != nil {
		sc.removeKey(entryKey)
		return nil, false
	}
	return plain, true
}

func (sc *SpillCache) removeKey(entryKey string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if it, ok := sc.items[entryKey]; ok {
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

// CleanupStaleTempDirs removes leftover aicsiy-arc-* temp directories belonging to dead processes
// (or older than 24h) so unexpected crashes never leave orphaned cache files behind.
func CleanupStaleTempDirs() {
	tmpRoot := os.TempDir()
	entries, err := os.ReadDir(tmpRoot)
	if err != nil {
		return
	}
	myPID := os.Getpid()
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, tempDirPrefix) {
			continue
		}
		rest := strings.TrimPrefix(name, tempDirPrefix)
		dash := strings.IndexByte(rest, '-')
		if dash <= 0 {
			continue
		}
		pid, err := strconv.Atoi(rest[:dash])
		if err != nil || pid == myPID {
			continue
		}
		full := filepath.Join(tmpRoot, name)
		if !isProcessAlive(pid) {
			_ = os.RemoveAll(full)
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(full)
		}
	}
}
