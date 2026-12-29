package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/fnv"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"aicsiy/internal/archive"
	"aicsiy/internal/imgmeta"
	"aicsiy/internal/platform"
)

var supportedExts = map[string]bool{
	// L1 Standard & Animated
	".png":  true,
	".apng": true,
	".jpg":  true,
	".jpeg": true,
	".jpe":  true,
	".jfif": true,
	".webp": true,
	".bmp":  true,
	".dib":  true,
	".tif":  true,
	".tiff": true,
	".gif":  true,
	".svg":  true,

	// L2 Next-Gen Pure Go SIMD
	".avif": true,
	".heic": true,
	".heif": true,
	".jxl":  true,

	// L3 Professional Graphics Assets
	".exr": true,
	".psd": true,
	".dds": true,
	".tga": true,
	".ico": true,
	".cur": true,
	".qoi": true,
	".kra": true,
	".jxr": true,
	".wdp": true,
	".hdp": true,

	// L4 Camera RAW Previews
	".cr2": true,
	".cr3": true,
	".nef": true,
	".arw": true,
	".dng": true,
	".raf": true,
	".orf": true,
	".rw2": true,
	".pef": true,
}

// IsSupportedExt reports whether a file path has a recognized image extension.
func IsSupportedExt(path string) bool {
	dot := -1
	for i := len(path) - 1; i >= 0 && i >= len(path)-8; i-- {
		c := path[i]
		if c == '/' || c == '\\' {
			return false
		}
		if c == '.' {
			dot = i
			break
		}
	}
	if dot < 0 || len(path)-dot > 6 {
		return false
	}
	var buf [6]byte
	n := len(path) - dot
	for i := 0; i < n; i++ {
		c := path[dot+i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	return supportedExts[string(buf[:n])]
}

// FormatGroup describes a categorized group of supported image extensions (with leading dots).
type FormatGroup struct {
	ID   string
	Exts []string
}

// SupportedFormatGroups returns the complete, categorized list of all 37 supported viewing extensions.
func SupportedFormatGroups() []FormatGroup {
	return []FormatGroup{
		{
			ID:   "common",
			Exts: []string{".png", ".apng", ".jpg", ".jpeg", ".jpe", ".jfif", ".webp", ".gif", ".bmp", ".dib", ".tif", ".tiff", ".svg"},
		},
		{
			ID:   "nextgen",
			Exts: []string{".avif", ".heic", ".heif", ".jxl"},
		},
		{
			ID:   "pro",
			Exts: []string{".exr", ".psd", ".dds", ".tga", ".ico", ".cur", ".qoi", ".kra", ".jxr", ".wdp", ".hdp"},
		},
		{
			ID:   "raw",
			Exts: []string{".cr2", ".cr3", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2", ".pef"},
		},
	}
}

// SupportedExportExts returns the complete list of supported image export extensions.
func SupportedExportExts() []string {
	return []string{".png", ".jpg", ".jpeg", ".webp", ".avif", ".jxl", ".heic", ".heif", ".tif", ".tiff", ".bmp"}
}

// SupportedExtensions returns a sorted list of supported file extensions without leading dots.
func SupportedExtensions() []string {
	out := make([]string, 0, len(supportedExts))
	for ext := range supportedExts {
		out = append(out, strings.TrimPrefix(ext, "."))
	}
	sort.Strings(out)
	return out
}

// SortMode selects how images in a folder playlist are ordered.
type SortMode uint8

const (
	SortByName      SortMode = iota // Natural filename order (default)
	SortByModTime                   // File modification timestamp
	SortBySize                      // File byte size
	SortByType                      // File extension, then natural name
	SortByDateTaken                 // EXIF DateTimeOriginal (falls back to ModTime; populated asynchronously)
	SortByShuffle                   // Deterministic seeded shuffle order (call Reshuffle() to re-roll)
)

// FilterKind categorizes images by media class for Gallery / Playlist filtering.
type FilterKind uint8

const (
	FilterAll      FilterKind = iota // Show all supported images
	FilterRAW                        // Camera RAW formats (.cr2/.cr3/.nef/.arw/.dng/.raf/.orf/.rw2/.pef)
	FilterAnimated                   // Animated formats (.gif/.apng, plus decoded multi-frame .webp/.avif)
	FilterStatic                     // Static non-RAW images
)

var rawExts = map[string]bool{
	".cr2": true,
	".cr3": true,
	".nef": true,
	".arw": true,
	".dng": true,
	".raf": true,
	".orf": true,
	".rw2": true,
	".pef": true,
}

var animatedExts = map[string]bool{
	".gif":  true,
	".apng": true,
}

// IsRAWExt reports whether path has a camera RAW file extension.
func IsRAWExt(path string) bool {
	return rawExts[strings.ToLower(archive.InnerExt(path))]
}

// IsAnimatedExt reports whether path has a natively animated extension (.gif, .apng).
func IsAnimatedExt(path string) bool {
	return animatedExts[strings.ToLower(archive.InnerExt(path))]
}

// MatchesFilterKind reports whether path matches the requested FilterKind based on extension.
func MatchesFilterKind(path string, kind FilterKind) bool {
	switch kind {
	case FilterRAW:
		return IsRAWExt(path)
	case FilterAnimated:
		return IsAnimatedExt(path)
	case FilterStatic:
		return !IsRAWExt(path) && !IsAnimatedExt(path)
	default:
		return true
	}
}

var shuffleSeedCounter atomic.Uint64

func nextShuffleSeed(prev uint64) uint64 {
	for {
		c := shuffleSeedCounter.Add(1)
		s := uint64(time.Now().UnixNano()) ^ (c * 0x9E3779B97F4A7C15)
		s ^= s >> 30
		s *= 0xBF58476D1CE4E5B9
		s ^= s >> 27
		s *= 0x94D049BB133111EB
		s ^= s >> 31
		if s != 0 && s != prev {
			return s
		}
	}
}

func shuffleRank(seed uint64, fullPath string) uint64 {
	h := fnv.New64a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], seed)
	_, _ = h.Write(buf[:])
	_, _ = h.Write([]byte(platform.PathKey(fullPath)))
	x := h.Sum64()
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

type fileMeta struct {
	modUnix    int64
	size       int64
	takenUnix  int64
	takenKnown bool
}

type fileSortEntry struct {
	full       string
	base       string
	ext        string
	modUnix    int64
	size       int64
	takenUnix  int64
	shuffleKey uint64
	sortKey    []byte
	hasKey     bool
}

// SupportedOpenExtensions returns all supported image extensions plus archive container extensions
// for the Open File dialog filter.
func SupportedOpenExtensions() []string {
	imgs := SupportedExtensions()
	arcs := archive.ArchiveExtensions()
	out := make([]string, 0, len(imgs)+len(arcs))
	out = append(out, imgs...)
	out = append(out, arcs...)
	return out
}

// Playlist tracks the ordered list of images in the active directory, archive container, or explicit user selection.
type Playlist struct {
	dir              string
	archivePath      string
	archiveEncrypted bool
	archiveSolid     bool
	files            []string
	meta             map[string]fileMeta
	index            int
	sortMode         SortMode
	sortDesc         bool
	shuffleSeed      uint64
	explicitList     bool
	gen              uint64

	pathIndexGen uint64
	pathIndex    map[string]int

	filterKind      FilterKind
	animatedPaths   map[string]bool
	dimsMu          sync.RWMutex
	dims            map[string][2]int
	dimsGen         atomic.Uint64
	DimsLookup      func(path string) (w, h int, ok bool)
	DimsGen         func() uint64
	animationLookup func(string) (bool, bool)
	invalidateInfo  func(string)
	filterPending   []string
	filterRevision  uint64
	filterInvalid   string
	filterGen       uint64
	filterDimsGen   uint64
	filterExtDimsGen uint64
	filterCacheKind FilterKind
	filterQuery     string
	filterCache     []FilterMatch
}

// PlaylistSnapshot carries a pre-scanned file list and cached file metadata from a background scan.
type PlaylistSnapshot struct {
	Files []string
	Meta  map[string]fileMeta
}

// PlaylistScanConfig is an immutable snapshot used to scan/refresh a playlist off the UI thread.
type PlaylistScanConfig struct {
	Dir          string
	SortMode     SortMode
	SortDesc     bool
	ShuffleSeed  uint64
	ExplicitList bool
	Files        []string
}

// ScanConfig captures an immutable scan specification for background directory refreshing.
func (p *Playlist) ScanConfig() PlaylistScanConfig {
	var filesCopy []string
	if p.explicitList && len(p.files) > 0 {
		filesCopy = append([]string(nil), p.files...)
	}
	return PlaylistScanConfig{
		Dir:          p.dir,
		SortMode:     p.sortMode,
		SortDesc:     p.sortDesc,
		ShuffleSeed:  p.shuffleSeed,
		ExplicitList: p.explicitList,
		Files:        filesCopy,
	}
}

// IsExplicitList reports whether the playlist was created from an explicit multi-file selection
// rather than scanning an entire folder.
func (p *Playlist) IsExplicitList() bool { return p.explicitList }

// IsArchive reports whether the playlist is currently browsing an archive container.
func (p *Playlist) IsArchive() bool { return p.archivePath != "" }

// ArchivePath returns the container archive file path when browsing an archive, or empty string.
func (p *Playlist) ArchivePath() string { return p.archivePath }

// IsArchiveEncrypted reports whether the active archive container is encrypted.
func (p *Playlist) IsArchiveEncrypted() bool { return p.archivePath != "" && p.archiveEncrypted }

// IsArchiveSolid reports whether the active archive container uses solid compression.
func (p *Playlist) IsArchiveSolid() bool { return p.archivePath != "" && p.archiveSolid }

// IsReadOnly reports whether the active playlist source is read-only (e.g. an archive container).
func (p *Playlist) IsReadOnly() bool { return p.archivePath != "" }

// NewPlaylist creates an empty playlist.
func NewPlaylist() *Playlist {
	return &Playlist{index: -1}
}

// SortMode returns the active folder sort criterion.
func (p *Playlist) SortMode() SortMode { return p.sortMode }

// SortDesc reports whether folder sorting is descending (e.g. newest first).
func (p *Playlist) SortDesc() bool { return p.sortDesc }

// ShuffleSeed returns the active deterministic shuffle seed (0 if never shuffled).
func (p *Playlist) ShuffleSeed() uint64 { return p.shuffleSeed }

// Reshuffle generates a fresh shuffle seed, enables SortByShuffle, and re-orders the playlist
// while keeping the currently active file selected.
func (p *Playlist) Reshuffle() {
	prevOrder := append([]string(nil), p.files...)
	for attempt := 0; attempt < 4; attempt++ {
		p.shuffleSeed = nextShuffleSeed(p.shuffleSeed)
		p.SetSort(SortByShuffle, p.sortDesc)
		if len(p.files) <= 1 || !equalStringSlice(prevOrder, p.files) {
			break
		}
	}
}

func equalStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SetSort updates the sort order and re-sorts the current playlist while keeping the active image selected.
// Uses cached fileMeta populated during directory scans so sorting 10k+ images never blocks the UI thread on os.Stat
// or synchronous EXIF reads (SortByDateTaken falls back to ModTime until background EXIF dates arrive).
func (p *Playlist) SetSort(mode SortMode, desc bool) {
	if mode > SortByShuffle {
		mode = SortByName
	}
	p.sortMode = mode
	p.sortDesc = desc
	if mode == SortByShuffle && p.shuffleSeed == 0 {
		p.shuffleSeed = nextShuffleSeed(0)
	}
	if len(p.files) <= 1 {
		return
	}
	cur := p.Current()
	items := make([]fileSortEntry, len(p.files))
	needStat := mode == SortByModTime || mode == SortBySize || mode == SortByDateTaken
	for i, full := range p.files {
		base := archive.DisplayName(full)
		if _, inner, ok := archive.SplitVirtualPath(full); ok {
			base = inner
		}
		it := fileSortEntry{
			full: full,
			base: base,
			ext:  strings.ToLower(archive.InnerExt(full)),
		}
		if needStat {
			if fm, ok := p.meta[full]; ok {
				it.modUnix = fm.modUnix
				it.size = fm.size
				it.takenUnix = fm.takenUnix
			} else if !archive.IsVirtualPath(full) {
				if info, err := os.Stat(full); err == nil {
					it.modUnix = info.ModTime().UnixNano()
					it.size = info.Size()
					if p.meta == nil {
						p.meta = make(map[string]fileMeta, len(p.files))
					}
					p.meta[full] = fileMeta{modUnix: it.modUnix, size: it.size}
				}
			}
			if it.takenUnix == 0 {
				it.takenUnix = it.modUnix
			}
		}
		if mode == SortByShuffle {
			it.shuffleKey = shuffleRank(p.shuffleSeed, full)
		}
		items[i] = it
	}
	sortPlaylistEntries(items, mode, desc)
	for i, it := range items {
		p.files[i] = it.full
		if cur != "" && platform.EqualPath(it.full, cur) {
			p.index = i
		}
	}
	p.gen++
}

// ReadDateTakenUnix reads the EXIF DateTimeOriginal timestamp for path (header-only for archives).
// Returns (unixNano, true) when a valid EXIF capture date is present, or (0, false) otherwise.
func ReadDateTakenUnix(ctx context.Context, path string) (int64, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || path == "" {
		return 0, false
	}
	var (
		ex imgmeta.Fields
		ok bool
	)
	if archive.IsVirtualPath(path) {
		data, err := archive.ReadEntryHeader(ctx, path, 256<<10)
		if err != nil || len(data) == 0 {
			return 0, false
		}
		ex, ok = imgmeta.ReadBytes(data)
	} else {
		f, err := os.Open(path)
		if err != nil {
			return 0, false
		}
		defer f.Close()
		var sz int64
		if info, err := f.Stat(); err == nil {
			sz = info.Size()
		}
		ex, ok = imgmeta.Read(f, sz)
	}
	if !ok || ex.DateTime.IsZero() {
		return 0, false
	}
	return ex.DateTime.UnixNano(), true
}

// PendingDateTakenPaths returns paths in the playlist whose EXIF DateTimeOriginal has not been probed yet.
func (p *Playlist) PendingDateTakenPaths() []string {
	if len(p.files) == 0 {
		return nil
	}
	var pending []string
	for _, full := range p.files {
		if fm, ok := p.meta[full]; ok && fm.takenKnown {
			continue
		}
		pending = append(pending, full)
	}
	return pending
}

// ApplyDateTaken merges incrementally resolved EXIF DateTimeOriginal timestamps (0 = no EXIF, fall back to ModTime)
// into cached metadata and re-sorts in memory if SortByDateTaken is currently active.
// Returns true if the playlist order changed.
func (p *Playlist) ApplyDateTaken(updates map[string]int64) bool {
	if len(updates) == 0 {
		return false
	}
	if p.meta == nil {
		p.meta = make(map[string]fileMeta, len(p.files))
	}
	anyNewTime := false
	for full, ts := range updates {
		fm := p.meta[full]
		if !fm.takenKnown || fm.takenUnix != ts {
			if ts != 0 && fm.takenUnix != ts {
				anyNewTime = true
			}
			fm.takenUnix = ts
			fm.takenKnown = true
			p.meta[full] = fm
		}
	}
	if p.sortMode != SortByDateTaken || !anyNewTime || len(p.files) <= 1 {
		return false
	}
	prev := append([]string(nil), p.files...)
	p.SetSort(SortByDateTaken, p.sortDesc)
	return !equalStringSlice(prev, p.files)
}

// ScanDateTaken resolves EXIF DateTimeOriginal for all pending playlist entries synchronously (honoring ctx)
// and applies the results to the playlist. Intended for background goroutines and headless tests.
func (p *Playlist) ScanDateTaken(ctx context.Context) int {
	pending := p.PendingDateTakenPaths()
	if len(pending) == 0 {
		return 0
	}
	updates := make(map[string]int64, len(pending))
	found := 0
	for _, path := range pending {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		if skipCloudFile(path) {
			continue
		}
		if ts, ok := ReadDateTakenUnix(ctx, path); ok {
			updates[path] = ts
			found++
		} else {
			updates[path] = 0
		}
	}
	p.ApplyDateTaken(updates)
	return found
}

func sortPlaylistEntries(items []fileSortEntry, mode SortMode, desc bool) {
	// Precompute Windows LCMapStringEx(LCMAP_SORTKEY | SORT_DIGITSASNUMBERS) binary sort keys
	// once per item in O(N) instead of O(N log N) Win32 StrCmpLogicalW syscalls during sort.Slice.
	if len(items) > 1 && mode != SortByShuffle {
		for i := range items {
			if strings.IndexByte(items[i].base, '/') < 0 {
				if key, ok := platform.LogicalSortKey(items[i].base); ok {
					items[i].sortKey = key
					items[i].hasKey = true
				}
			}
		}
	}
	compareBase := func(a, b *fileSortEntry) bool {
		if a.hasKey && b.hasKey {
			if c := bytes.Compare(a.sortKey, b.sortKey); c != 0 {
				return c < 0
			}
			// Tie-break equal collation keys (e.g. "001" vs "1" or case differences) via NaturalLess.
			return NaturalLess(a.base, b.base)
		}
		return naturalLessPath(a.base, b.base)
	}
	sort.Slice(items, func(i, j int) bool {
		switch mode {
		case SortByModTime:
			if items[i].modUnix != items[j].modUnix {
				if desc {
					return items[i].modUnix > items[j].modUnix
				}
				return items[i].modUnix < items[j].modUnix
			}
		case SortBySize:
			if items[i].size != items[j].size {
				if desc {
					return items[i].size > items[j].size
				}
				return items[i].size < items[j].size
			}
		case SortByType:
			if items[i].ext != items[j].ext {
				if desc {
					return items[i].ext > items[j].ext
				}
				return items[i].ext < items[j].ext
			}
		case SortByDateTaken:
			ti, tj := items[i].takenUnix, items[j].takenUnix
			if ti == 0 {
				ti = items[i].modUnix
			}
			if tj == 0 {
				tj = items[j].modUnix
			}
			if ti != tj {
				if desc {
					return ti > tj
				}
				return ti < tj
			}
		case SortByShuffle:
			if items[i].shuffleKey != items[j].shuffleKey {
				if desc {
					return items[i].shuffleKey > items[j].shuffleKey
				}
				return items[i].shuffleKey < items[j].shuffleKey
			}
		}
		if items[i].base != items[j].base {
			if desc {
				return compareBase(&items[j], &items[i])
			}
			return compareBase(&items[i], &items[j])
		}
		if desc {
			return naturalLessPath(items[j].full, items[i].full)
		}
		return naturalLessPath(items[i].full, items[j].full)
	})
}

// naturalLessPath compares slash-separated paths segment-by-segment using NaturalLess
// so multi-chapter archive folders (e.g. "Ch2/001.jpg" vs "Ch10/001.jpg") stay grouped in reading order.
func naturalLessPath(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		na := strings.IndexByte(a[ia:], '/')
		nb := strings.IndexByte(b[ib:], '/')
		var sa, sb string
		if na < 0 {
			sa = a[ia:]
			ia = len(a)
		} else {
			sa = a[ia : ia+na]
			ia += na + 1
		}
		if nb < 0 {
			sb = b[ib:]
			ib = len(b)
		} else {
			sb = b[ib : ib+nb]
			ib += nb + 1
		}
		if sa != sb {
			return NaturalLess(sa, sb)
		}
	}
	return ia == len(a) && ib < len(b)
}

// OpenArchive opens an archive container (zip, cbz, 7z, cb7, rar, cbr, tar*) using the built-in
// Go zip/tar backends or external NanaZipC/7z CLI, populating the playlist with sorted virtual entry paths.
func (p *Playlist) OpenArchive(archivePath, password string) (string, error) {
	if archivePath == "" {
		return "", nil
	}
	abs, err := filepath.Abs(archivePath)
	if err != nil {
		return "", err
	}
	prev := p.archivePath
	sess, err := p.prepareArchive(context.Background(), abs, password)
	if err != nil {
		return "", err
	}
	if prev != "" && !platform.EqualPath(prev, sess.ArchivePath) {
		archive.CloseSession(prev)
	}
	archive.DefaultManager.Activate(sess)
	return p.Current(), nil
}

func (p *Playlist) prepareArchive(ctx context.Context, abs, password string) (*archive.Session, error) {
	sess, err := archive.DefaultManager.Prepare(ctx, abs, password, IsSupportedExt)
	if err != nil {
		return nil, err
	}
	entries := sess.Entries()

	items := make([]fileSortEntry, 0, len(entries))
	meta := make(map[string]fileMeta, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			_ = sess.Close()
			return nil, err
		}
		vp := archive.JoinVirtualPath(sess.ArchivePath, e.Path)
		modUnix := int64(0)
		if !e.ModTime.IsZero() {
			modUnix = e.ModTime.UnixNano()
		}
		items = append(items, fileSortEntry{
			full:    vp,
			base:    e.Path,
			ext:     strings.ToLower(archive.InnerExt(vp)),
			modUnix: modUnix,
			size:    e.Size,
		})
		meta[vp] = fileMeta{modUnix: modUnix, size: e.Size}
	}

	if p.sortMode == SortByShuffle {
		if p.shuffleSeed == 0 {
			p.shuffleSeed = nextShuffleSeed(0)
		}
		for i := range items {
			items[i].shuffleKey = shuffleRank(p.shuffleSeed, items[i].full)
		}
	}
	sortPlaylistEntries(items, p.sortMode, p.sortDesc)
	files := make([]string, len(items))
	for i, it := range items {
		files[i] = it.full
	}

	p.dir = sess.ArchivePath
	p.archivePath = sess.ArchivePath
	p.archiveEncrypted = sess.IsEncrypted()
	p.archiveSolid = sess.IsSolid()
	p.files = files
	p.meta = meta
	p.index = 0
	p.explicitList = false
	p.gen++
	return sess, nil
}

// resolveDirEntryFileInfo returns target os.FileInfo for a directory entry.
// For regular files it uses e.Info() (zero extra syscalls on Windows via WIN32_FIND_DATA).
// For symbolic links it resolves the target via os.Stat so symlinked images sort by true
// target size/mtime and broken symlinks or directory junctions are filtered out cleanly.
func resolveDirEntryFileInfo(e os.DirEntry, fullPath string) (os.FileInfo, bool) {
	if e.IsDir() {
		return nil, false
	}
	if e.Type()&os.ModeSymlink != 0 {
		fi, err := os.Stat(fullPath)
		if err != nil || fi.IsDir() {
			return nil, false
		}
		return fi, true
	}
	fi, err := e.Info()
	if err != nil {
		return nil, true
	}
	return fi, true
}
// Open loads either a single image file (scanning its parent directory), an archive container, or a directory.
// Returns the resolved active file path, or empty string if no images were found.
func (p *Playlist) Open(target string) (string, error) {
	return p.openWithContext(context.Background(), target)
}

func (p *Playlist) openWithContext(ctx context.Context, target string) (string, error) {
	if target == "" {
		return "", nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() && archive.IsArchiveExt(abs) {
		return p.OpenArchive(abs, "")
	}

	var dir, selected string
	if info.IsDir() {
		dir = abs
	} else {
		dir = filepath.Dir(abs)
		selected = abs
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	items := make([]fileSortEntry, 0, len(entries))
	// Always populate fileMeta from e.Info() (zero extra syscalls on Windows since os.ReadDir
	// reads WIN32_FIND_DATA directly), resolving symlink targets via os.Stat so later
	// SetSort(SortByModTime/SortBySize) on the UI thread never triggers N synchronous os.Stat calls.
	meta := make(map[string]fileMeta, len(entries))
	selectedBase := filepath.Base(selected)
	selectedFound := false
	dirPrefix := dir
	if !strings.HasSuffix(dirPrefix, string(os.PathSeparator)) {
		dirPrefix += string(os.PathSeparator)
	}

	for idx, e := range entries {
		if idx&0x3FF == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		if e.IsDir() {
			continue
		}
		name := e.Name()
		isSelected := selected != "" && platform.EqualPath(name, selectedBase)
		if IsSupportedExt(name) || isSelected {
			full := dirPrefix + name
			if isSelected && !platform.EqualPath(full, selected) {
				isSelected = false
			}
			fi, valid := resolveDirEntryFileInfo(e, full)
			if !valid {
				continue
			}
			it := fileSortEntry{
				full: full,
				base: name,
				ext:  strings.ToLower(filepath.Ext(name)),
			}
			if fi != nil {
				it.modUnix = fi.ModTime().UnixNano()
				it.size = fi.Size()
				meta[full] = fileMeta{modUnix: it.modUnix, size: it.size}
			}
			items = append(items, it)
			if isSelected {
				selectedFound = true
			}
		}
	}

	if selected != "" && !selectedFound {
		// A case-insensitive volume can return a different spelling from the
		// caller's. Prefer its directory entry after checking for an exact match.
		for _, it := range items {
			if strings.EqualFold(it.base, selectedBase) {
				if entry, err := os.Stat(it.full); err == nil && os.SameFile(info, entry) {
					selected, selectedFound = it.full, true
					break
				}
			}
		}
	}
	if selected != "" && !selectedFound {
		it := fileSortEntry{
			full:    selected,
			base:    selectedBase,
			ext:     strings.ToLower(filepath.Ext(selectedBase)),
			modUnix: info.ModTime().UnixNano(),
			size:    info.Size(),
		}
		meta[selected] = fileMeta{modUnix: it.modUnix, size: it.size}
		items = append(items, it)
	}

	if len(items) == 0 {
		return "", nil
	}

	if p.sortMode == SortByShuffle {
		if p.shuffleSeed == 0 {
			p.shuffleSeed = nextShuffleSeed(0)
		}
		for i := range items {
			items[i].shuffleKey = shuffleRank(p.shuffleSeed, items[i].full)
		}
	}
	sortPlaylistEntries(items, p.sortMode, p.sortDesc)

	files := make([]string, len(items))
	p.index = 0
	for i, it := range items {
		files[i] = it.full
		if selected != "" && platform.EqualPath(it.full, selected) {
			p.index = i
		}
	}
	sameSource := p.archivePath == "" && platform.EqualPath(p.dir, dir)
	p.dir = dir
	p.archivePath = ""
	p.archiveEncrypted = false
	p.archiveSolid = false
	p.files = files
	p.meta = meta
	p.explicitList = false
	p.resetDerivedCaches(sameSource)
	p.gen++
	return p.files[p.index], nil
}

func (p *Playlist) resetDerivedCaches(sameSource bool) {
	p.filterCache = nil
	p.pathIndex = nil
	p.pathIndexGen = 0
	if !sameSource {
		p.filterKind = FilterAll
		p.animatedPaths = nil
		p.dimsMu.Lock()
		if len(p.dims) > 0 {
			p.dims = nil
			p.dimsGen.Add(1)
		}
		p.dimsMu.Unlock()
	}
}

// OpenSingle primes the playlist with a single known absolute file path immediately (zero directory scan),
// allowing full-resolution decoding to start in parallel while sibling files are discovered asynchronously.
func (p *Playlist) OpenSingle(abs string) {
	if abs == "" {
		return
	}
	dir := filepath.Dir(abs)
	sameSource := p.archivePath == "" && platform.EqualPath(p.dir, dir)
	p.dir = dir
	p.archivePath = ""
	p.archiveEncrypted = false
	p.archiveSolid = false
	p.files = []string{abs}
	p.meta = nil
	p.index = 0
	p.explicitList = false
	p.resetDerivedCaches(sameSource)
	p.gen++
}

// Adopt replaces the playlist contents with scanned while preserving the active file selection.
func (p *Playlist) Adopt(scanned *Playlist) {
	if scanned == nil || len(scanned.files) == 0 {
		return
	}
	sameSource := p.archivePath == scanned.archivePath && platform.EqualPath(p.dir, scanned.dir)
	p.dir = scanned.dir
	p.archivePath = scanned.archivePath
	p.archiveEncrypted = scanned.archiveEncrypted
	p.archiveSolid = scanned.archiveSolid
	p.files = scanned.files
	p.meta = scanned.meta
	p.index = scanned.index
	p.sortMode = scanned.sortMode
	p.sortDesc = scanned.sortDesc
	if scanned.shuffleSeed != 0 {
		p.shuffleSeed = scanned.shuffleSeed
	}
	p.explicitList = scanned.explicitList
	p.resetDerivedCaches(sameSource)
	p.gen++
}

// ScanDirectorySnapshot scans disk completely off the UI thread using cfg and returns the refreshed file list.
// When cfg.ExplicitList is true (e.g. multi-selected dropped files), it only prunes deleted files instead
// of overwriting the user's curated selection with the entire parent folder.
func ScanDirectorySnapshot(cfg PlaylistScanConfig) (PlaylistSnapshot, bool) {
	if cfg.ExplicitList {
		kept := make([]string, 0, len(cfg.Files))
		meta := make(map[string]fileMeta, len(cfg.Files))
		for _, f := range cfg.Files {
			if info, err := os.Stat(f); err == nil {
				kept = append(kept, f)
				meta[f] = fileMeta{modUnix: info.ModTime().UnixNano(), size: info.Size()}
			}
		}
		refreshed := Playlist{files: kept, meta: meta, shuffleSeed: cfg.ShuffleSeed}
		refreshed.SetSort(cfg.SortMode, cfg.SortDesc)
		return PlaylistSnapshot{Files: kept, Meta: meta}, true
	}
	if cfg.Dir == "" {
		return PlaylistSnapshot{}, false
	}
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return PlaylistSnapshot{}, false
	}
	dirPrefix := cfg.Dir
	if !strings.HasSuffix(dirPrefix, string(os.PathSeparator)) {
		dirPrefix += string(os.PathSeparator)
	}
	items := make([]fileSortEntry, 0, len(entries))
	meta := make(map[string]fileMeta, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !IsSupportedExt(name) {
			continue
		}
		full := dirPrefix + name
		fi, valid := resolveDirEntryFileInfo(e, full)
		if !valid {
			continue
		}
		it := fileSortEntry{
			full: full,
			base: name,
			ext:  strings.ToLower(filepath.Ext(name)),
		}
		if fi != nil {
			it.modUnix = fi.ModTime().UnixNano()
			it.size = fi.Size()
			meta[full] = fileMeta{modUnix: it.modUnix, size: it.size}
		}
		items = append(items, it)
	}
	if cfg.SortMode == SortByShuffle {
		seed := cfg.ShuffleSeed
		if seed == 0 {
			seed = nextShuffleSeed(0)
		}
		for i := range items {
			items[i].shuffleKey = shuffleRank(seed, items[i].full)
		}
	}
	sortPlaylistEntries(items, cfg.SortMode, cfg.SortDesc)
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.full
	}
	return PlaylistSnapshot{Files: out, Meta: meta}, true
}

// ApplySnapshot updates the playlist in memory from a pre-scanned snapshot (zero disk I/O on UI thread).
// Returns (changed, activeRemoved).
func (p *Playlist) ApplySnapshot(snap PlaylistSnapshot) (changed bool, activeRemoved bool) {
	freshFiles := snap.Files
	prevCur := p.Current()
	prevIdx := p.index
	prevFiles := p.files
	if snap.Meta != nil || len(freshFiles) == 0 {
		// Preserve previously resolved EXIF takenUnix timestamps across folder refreshes when mtime/size are unchanged.
		if len(p.meta) > 0 && len(snap.Meta) > 0 {
			for k, nm := range snap.Meta {
				if om, ok := p.meta[k]; ok && om.takenKnown && om.modUnix == nm.modUnix && om.size == nm.size {
					nm.takenUnix = om.takenUnix
					nm.takenKnown = true
					snap.Meta[k] = nm
				}
			}
		}
		for path, old := range p.meta {
			current, ok := snap.Meta[path]
			if !ok || old.modUnix != current.modUnix || old.size != current.size {
				changed = true
				key := platform.PathKey(path)
				delete(p.animatedPaths, key)
				p.dimsMu.Lock()
				delete(p.dims, key)
				p.dimsMu.Unlock()
				p.dimsGen.Add(1)
				if p.invalidateInfo != nil {
					p.invalidateInfo(path)
				}
			}
		}
		p.meta = snap.Meta
		// DateTaken was not available to the directory scanner until the merge above.
		if p.sortMode == SortByDateTaken {
			refreshed := Playlist{files: freshFiles, meta: p.meta}
			refreshed.SetSort(p.sortMode, p.sortDesc)
		}
	}

	foundIdx := -1
	for i, f := range freshFiles {
		if prevCur != "" && platform.EqualPath(f, prevCur) {
			foundIdx = i
			break
		}
	}

	if len(freshFiles) == len(prevFiles) {
		same := true
		for i := range freshFiles {
			if freshFiles[i] != prevFiles[i] {
				same = false
				break
			}
		}
		if same {
			// Refill any invalidated prefetch slots even when paths did not move.
			return changed, false
		}
	}

	p.files = freshFiles
	p.gen++
	if len(p.files) == 0 {
		p.index = -1
		return true, prevCur != ""
	}
	if foundIdx >= 0 {
		p.index = foundIdx
		return true, false
	}
	if prevIdx >= len(p.files) {
		prevIdx = len(p.files) - 1
	}
	if prevIdx < 0 {
		prevIdx = 0
	}
	p.index = prevIdx
	return true, prevCur != ""
}

// Refresh re-scans the current directory (or validates an explicit selection) with the active sort mode,
// preserving selection when the active image still exists. Returns (changed, activeRemoved).
func (p *Playlist) Refresh() (changed bool, activeRemoved bool) {
	fresh, ok := ScanDirectorySnapshot(p.ScanConfig())
	if !ok {
		return false, false
	}
	return p.ApplySnapshot(fresh)
}

// RenamePath updates an entry in-place after renaming a file on disk.
func (p *Playlist) RenamePath(oldPath, newPath string) bool {
	return p.RenamePaths(map[string]string{platform.PathKey(oldPath): newPath})
}

// RenamePaths applies a simultaneous mapping by normalized source path. Read
// every old key before populating destinations so swaps and chains are safe.
func (p *Playlist) RenamePaths(mapping map[string]string) bool {
	movedMeta := make(map[string]fileMeta)
	movedDims := make(map[string][2]int)
	movedAnim := make(map[string]bool)
	found := false
	p.dimsMu.Lock()
	for i, src := range p.files {
		key := platform.PathKey(src)
		dst, ok := mapping[key]
		if !ok {
			continue
		}
		found = true
		p.files[i] = dst
		newKey := platform.PathKey(dst)
		if value, ok := p.meta[src]; ok {
			movedMeta[dst] = value
			delete(p.meta, src)
		}
		if value, ok := p.dims[key]; ok {
			movedDims[newKey] = value
			delete(p.dims, key)
		}
		if value, ok := p.animatedPaths[key]; ok {
			movedAnim[newKey] = value
			delete(p.animatedPaths, key)
		}
	}
	maps.Copy(p.dims, movedDims)
	p.dimsMu.Unlock()
	if !found {
		return false
	}
	maps.Copy(p.meta, movedMeta)
	maps.Copy(p.animatedPaths, movedAnim)
	p.filterCache = nil
	p.gen++
	p.SetSort(p.sortMode, p.sortDesc)
	return true
}

// OpenList replaces the playlist with an explicit list of image paths and/or dropped folders,
// filtering to supported image formats, deduplicating, and honoring the active sort mode.
func (p *Playlist) OpenList(paths []string) string {
	return p.openListWithContext(context.Background(), paths)
}

func (p *Playlist) openListWithContext(ctx context.Context, paths []string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	items := make([]fileSortEntry, 0, len(paths))
	meta := make(map[string]fileMeta, len(paths))
	seen := make(map[string]struct{}, len(paths))
	addEntry := func(abs string, fi os.FileInfo) {
		key := platform.PathKey(abs)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		base := filepath.Base(abs)
		it := fileSortEntry{
			full: abs,
			base: base,
			ext:  strings.ToLower(filepath.Ext(base)),
		}
		if fi != nil {
			it.modUnix = fi.ModTime().UnixNano()
			it.size = fi.Size()
			meta[abs] = fileMeta{modUnix: it.modUnix, size: it.size}
		}
		items = append(items, it)
	}

	var fallbackFile string
	var fallbackInfo os.FileInfo
	for _, raw := range paths {
		if ctx.Err() != nil {
			return ""
		}
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil {
			continue
		}
		if info.IsDir() {
			entries, err := os.ReadDir(abs)
			if err != nil {
				continue
			}
			dirPrefix := abs
			if !strings.HasSuffix(dirPrefix, string(os.PathSeparator)) {
				dirPrefix += string(os.PathSeparator)
			}
			for idx, e := range entries {
				if idx&0x3FF == 0 && ctx.Err() != nil {
					return ""
				}
				if e.IsDir() || !IsSupportedExt(e.Name()) {
					continue
				}
				full := dirPrefix + e.Name()
				fi, valid := resolveDirEntryFileInfo(e, full)
				if !valid {
					continue
				}
				addEntry(full, fi)
			}
			continue
		}
		if IsSupportedExt(abs) {
			addEntry(abs, info)
		} else if fallbackFile == "" && len(paths) == 1 {
			fallbackFile = abs
			fallbackInfo = info
		}
	}
	if ctx.Err() != nil {
		return ""
	}
	if len(items) == 0 && fallbackFile != "" {
		addEntry(fallbackFile, fallbackInfo)
	}
	if len(items) == 0 {
		return ""
	}
	if p.sortMode == SortByShuffle {
		if p.shuffleSeed == 0 {
			p.shuffleSeed = nextShuffleSeed(0)
		}
		for i := range items {
			items[i].shuffleKey = shuffleRank(p.shuffleSeed, items[i].full)
		}
	}
	sortPlaylistEntries(items, p.sortMode, p.sortDesc)
	cleaned := make([]string, len(items))
	for i, it := range items {
		cleaned[i] = it.full
	}
	dir := filepath.Dir(cleaned[0])
	sameSource := p.archivePath == "" && platform.EqualPath(p.dir, dir)
	p.dir = dir
	p.archivePath = ""
	p.archiveEncrypted = false
	p.archiveSolid = false
	p.files = cleaned
	p.meta = meta
	p.index = 0
	p.explicitList = true
	p.resetDerivedCaches(sameSource)
	p.gen++
	return p.files[0]
}

// OpenAsync scans a directory or single target file completely off the UI thread and returns
// a ready-to-Adopt Playlist so large folders (10k–100k files) and SMB/NAS shares never stall UI frames.
func OpenAsync(ctx context.Context, target string, mode SortMode, desc bool) (*Playlist, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	pl := NewPlaylist()
	pl.sortMode = mode
	pl.sortDesc = desc
	if mode == SortByShuffle {
		pl.shuffleSeed = nextShuffleSeed(0)
	}
	cur, err := pl.openWithContext(ctx, target)
	if err != nil {
		return nil, "", err
	}
	return pl, cur, nil
}

// OpenListAsync builds an explicit multi-file/dropped-folder Playlist off the UI thread,
// checking ctx cancellation between dropped targets so callers can discard stale scans.
func OpenListAsync(ctx context.Context, paths []string, mode SortMode, desc bool) (*Playlist, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, ""
	}
	pl := NewPlaylist()
	pl.sortMode = mode
	pl.sortDesc = desc
	if mode == SortByShuffle {
		pl.shuffleSeed = nextShuffleSeed(0)
	}
	cur := pl.openListWithContext(ctx, paths)
	if ctx.Err() != nil {
		return nil, ""
	}
	return pl, cur
}

// SortSnapshotAsync re-sorts an existing file list off the UI thread (using cached metadata when
// available), returning a pre-sorted PlaylistSnapshot ready for ApplySnapshot without blocking 120Hz frames.
func SortSnapshotAsync(ctx context.Context, files []string, cachedMeta map[string]fileMeta, mode SortMode, desc bool) (PlaylistSnapshot, bool) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return PlaylistSnapshot{}, false
	}
	if mode > SortByShuffle {
		mode = SortByName
	}
	n := len(files)
	if n == 0 {
		return PlaylistSnapshot{}, true
	}
	items := make([]fileSortEntry, n)
	meta := make(map[string]fileMeta, len(cachedMeta))
	for k, v := range cachedMeta {
		meta[k] = v
	}
	var seed uint64
	if mode == SortByShuffle {
		seed = nextShuffleSeed(0)
	}
	needStat := mode == SortByModTime || mode == SortBySize || mode == SortByDateTaken
	for i, full := range files {
		if i&0x3FF == 0 && ctx.Err() != nil {
			return PlaylistSnapshot{}, false
		}
		base := archive.DisplayName(full)
		if _, inner, ok := archive.SplitVirtualPath(full); ok {
			base = inner
		}
		it := fileSortEntry{
			full: full,
			base: base,
			ext:  strings.ToLower(archive.InnerExt(full)),
		}
		if needStat {
			if fm, ok := meta[full]; ok {
				it.modUnix = fm.modUnix
				it.size = fm.size
				it.takenUnix = fm.takenUnix
			} else if !archive.IsVirtualPath(full) {
				if info, err := os.Stat(full); err == nil {
					it.modUnix = info.ModTime().UnixNano()
					it.size = info.Size()
					meta[full] = fileMeta{modUnix: it.modUnix, size: it.size}
				}
			}
			if it.takenUnix == 0 {
				it.takenUnix = it.modUnix
			}
		}
		if mode == SortByShuffle {
			it.shuffleKey = shuffleRank(seed, full)
		}
		items[i] = it
	}
	if ctx.Err() != nil {
		return PlaylistSnapshot{}, false
	}
	sortPlaylistEntries(items, mode, desc)
	out := make([]string, n)
	for i, it := range items {
		out[i] = it.full
	}
	return PlaylistSnapshot{Files: out, Meta: meta}, true
}

// Dir returns the directory of the current playlist.
func (p *Playlist) Dir() string { return p.dir }

// RemovePath removes a specific file path from the playlist in memory, adjusting the active index safely.
func (p *Playlist) RemovePath(target string) (cur string, hasMore bool, activeRemoved bool) {
	if target == "" || len(p.files) == 0 {
		return p.Current(), len(p.files) > 0, false
	}
	idx := -1
	for i, f := range p.files {
		if platform.EqualPath(f, target) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return p.Current(), len(p.files) > 0, false
	}
	removed := p.files[idx]
	removedKey := platform.PathKey(removed)
	delete(p.meta, removed)
	p.dimsMu.Lock()
	if p.dims != nil {
		if _, ok := p.dims[removedKey]; ok {
			delete(p.dims, removedKey)
			p.dimsGen.Add(1)
		}
	}
	p.dimsMu.Unlock()
	if p.animatedPaths != nil {
		delete(p.animatedPaths, removedKey)
	}
	p.filterCache = nil
	copy(p.files[idx:], p.files[idx+1:])
	p.files[len(p.files)-1] = ""
	p.files = p.files[:len(p.files)-1]
	p.gen++
	if len(p.files) == 0 {
		p.index = -1
		return "", false, true
	}
	if idx == p.index {
		if p.index >= len(p.files) {
			p.index = len(p.files) - 1
		}
		return p.files[p.index], true, true
	}
	if idx < p.index {
		p.index--
	}
	return p.files[p.index], true, false
}

// Len returns the number of images in the playlist.
func (p *Playlist) Len() int { return len(p.files) }

// Index returns the 0-based index of the current image, or -1 if empty.
func (p *Playlist) Index() int { return p.index }

// Current returns the currently active file path, or "".
func (p *Playlist) Current() string {
	if p.index < 0 || p.index >= len(p.files) {
		return ""
	}
	return p.files[p.index]
}

// At returns the file path at index i, or "" if out of range.
func (p *Playlist) At(i int) string {
	if i < 0 || i >= len(p.files) {
		return ""
	}
	return p.files[i]
}

// Gen returns the playlist mutation generation counter for cache invalidation.
func (p *Playlist) Gen() uint64 { return p.gen }

// FilterGeneration also tracks rows added by background metadata probes.
func (p *Playlist) FilterGeneration() uint64 { return p.filterRevision }

// IndexOf returns the 0-based index of target in the playlist (using platform path comparison), or -1 if absent.
func (p *Playlist) IndexOf(target string) int {
	if target == "" || len(p.files) == 0 {
		return -1
	}
	if p.pathIndex == nil || p.pathIndexGen != p.gen {
		idx := make(map[string]int, len(p.files))
		for i, f := range p.files {
			k := platform.PathKey(f)
			if _, exists := idx[k]; !exists {
				idx[k] = i
			}
		}
		p.pathIndex = idx
		p.pathIndexGen = p.gen
	}
	if i, ok := p.pathIndex[platform.PathKey(target)]; ok {
		return i
	}
	return -1
}

// Files returns a copy of all paths in the playlist.
func (p *Playlist) Files() []string {
	out := make([]string, len(p.files))
	copy(out, p.files)
	return out
}

// Next advances to the next image (wrapping around to start when at the end).
func (p *Playlist) Next() (string, bool) {
	cur, ok, _ := p.NextWithLoop(true)
	return cur, ok
}

// NextWithLoop advances to the next image. When loop is true, wraps from last to first (wrapped=true);
// when loop is false, stops cleanly at the last image (ok=false).
func (p *Playlist) NextWithLoop(loop bool) (path string, ok bool, wrapped bool) {
	if len(p.files) <= 1 {
		return p.Current(), false, false
	}
	if p.index+1 >= len(p.files) {
		if !loop {
			return p.Current(), false, false
		}
		p.index = 0
		return p.files[p.index], true, true
	}
	p.index++
	return p.files[p.index], true, false
}

// Prev moves to the previous image (wrapping around to end when at index 0).
func (p *Playlist) Prev() (string, bool) {
	cur, ok, _ := p.PrevWithLoop(true)
	return cur, ok
}

// PrevWithLoop moves to the previous image. When loop is true, wraps from first to last (wrapped=true);
// when loop is false, stops cleanly at the first image (ok=false).
func (p *Playlist) PrevWithLoop(loop bool) (path string, ok bool, wrapped bool) {
	if len(p.files) <= 1 {
		return p.Current(), false, false
	}
	if p.index <= 0 {
		if !loop {
			return p.Current(), false, false
		}
		p.index = len(p.files) - 1
		return p.files[p.index], true, true
	}
	p.index--
	return p.files[p.index], true, false
}

// Jump moves directly to index idx if valid.
func (p *Playlist) Jump(idx int) (string, bool) {
	if idx < 0 || idx >= len(p.files) || idx == p.index {
		return p.Current(), false
	}
	p.index = idx
	return p.files[p.index], true
}

// WindowIndicesDir returns unique valid indices ordered by browsing momentum with wrap-around enabled:
// ahead slots in the active travel direction (dir >= 0 forward, dir < 0 backward) are prioritized
// first alongside the immediate opposite neighbor so rapid scrubbing stays cache-resident.
func (p *Playlist) WindowIndicesDir(ahead, behind, dir int) []int {
	return p.WindowIndicesDirLoop(ahead, behind, dir, true)
}

// WindowIndicesDirLoop returns unique valid indices ordered by browsing momentum.
// When loop is false, out-of-range neighbor offsets are dropped instead of wrapping modulo len(files).
func (p *Playlist) WindowIndicesDirLoop(ahead, behind, dir int, loop bool) []int {
	if ahead < 0 {
		ahead = 0
	}
	if behind < 0 {
		behind = 0
	}
	n := len(p.files)
	if n == 0 || p.index < 0 {
		return nil
	}
	step := 1
	if dir < 0 {
		step = -1
	}
	capN := ahead + behind + 1
	seen := make(map[int]bool, capN)
	out := make([]int, 0, capN)
	add := func(idx int) {
		if loop {
			idx = ((idx % n) + n) % n
		} else if idx < 0 || idx >= n {
			return
		}
		if !seen[idx] {
			seen[idx] = true
			out = append(out, idx)
		}
	}
	add(p.index)
	// Prioritize +1, +2 in travel direction, then -1 (instant bounce-back), then +3..+ahead and -2..-behind.
	if ahead >= 1 {
		add(p.index + step)
	}
	if ahead >= 2 {
		add(p.index + 2*step)
	}
	if behind >= 1 {
		add(p.index - step)
	}
	for d := 3; d <= ahead; d++ {
		add(p.index + d*step)
	}
	for d := 2; d <= behind; d++ {
		add(p.index - d*step)
	}
	return out
}

// WindowIndices returns unique valid indices within [index-radius, index+radius]
// ordered by proximity: 0, +1, -1, +2, -2, ...
func (p *Playlist) WindowIndices(radius int) []int {
	if radius < 0 {
		radius = 0
	}
	n := len(p.files)
	if n == 0 || p.index < 0 {
		return nil
	}
	seen := make(map[int]bool, 2*radius+1)
	out := make([]int, 0, 2*radius+1)
	add := func(idx int) {
		idx = ((idx % n) + n) % n
		if !seen[idx] {
			seen[idx] = true
			out = append(out, idx)
		}
	}
	add(p.index)
	for d := 1; d <= radius; d++ {
		add(p.index + d)
		add(p.index - d)
	}
	return out
}

// FilterMatch represents a fuzzy/substring match for the command palette.
type FilterMatch struct {
	Index int
	Path  string
	Name  string
}

// FilterKind returns the active media type filter for Playlist.Filter.
func (p *Playlist) FilterKind() FilterKind { return p.filterKind }

// SetFilterKind updates the active media type filter and invalidates the cached filter slice.
func (p *Playlist) SetFilterKind(kind FilterKind) {
	if kind > FilterStatic {
		kind = FilterAll
	}
	if p.filterKind == kind {
		return
	}
	p.filterKind = kind
	p.filterCache = nil
}

// SetDimensions records cached natural pixel dimensions (w, h) for path so resolution queries
// (>4k, >2k, <1080p, w>2000, h>1000) evaluate in-memory with zero disk blocking.
func (p *Playlist) SetDimensions(path string, w, h int) {
	if p == nil || path == "" || w <= 0 || h <= 0 {
		return
	}
	key := platform.PathKey(path)
	want := [2]int{w, h}
	p.dimsMu.Lock()
	if p.dims == nil {
		p.dims = make(map[string][2]int)
	}
	if prev, ok := p.dims[key]; !ok || prev != want {
		p.dims[key] = want
		p.dimsGen.Add(1)
	}
	p.dimsMu.Unlock()
}

func (p *Playlist) lookupDimensions(path string) (w, h int, ok bool) {
	if p == nil || path == "" {
		return 0, 0, false
	}
	if p.DimsLookup != nil {
		if lw, lh, lok := p.DimsLookup(path); lok && lw > 0 && lh > 0 {
			return lw, lh, true
		}
	}
	p.dimsMu.RLock()
	d, found := p.dims[platform.PathKey(path)]
	p.dimsMu.RUnlock()
	if found && d[0] > 0 && d[1] > 0 {
		return d[0], d[1], true
	}
	return 0, 0, false
}

// SetAnimated records runtime-decoded animation status for container formats such as .webp / .avif
// so FilterAnimated and FilterStatic reflect true multi-frame content when known.
func (p *Playlist) SetAnimated(path string, animated bool) {
	if path == "" {
		return
	}
	key := platform.PathKey(path)
	if p.animatedPaths == nil {
		p.animatedPaths = make(map[string]bool)
	}
	if prev, ok := p.animatedPaths[key]; ok && prev == animated {
		return
	}
	p.animatedPaths[key] = animated
	p.filterCache = nil
}

func (p *Playlist) matchesKind(path string, kind FilterKind) bool {
	if kind == FilterAll {
		return true
	}
	isRaw := IsRAWExt(path)
	isAnim := IsAnimatedExt(path)
	if kind == FilterAnimated || kind == FilterStatic {
		key := platform.PathKey(path)
		if known, ok := p.animatedPaths[key]; ok {
			isAnim = known
		} else if p.animationLookup != nil && mayAnimate(path) {
			value, ok := p.animationLookup(path)
			if !ok {
				p.filterPending = append(p.filterPending, path)
				return false
			}
			isAnim = value
		}
	}
	switch kind {
	case FilterRAW:
		return isRaw
	case FilterAnimated:
		return isAnim
	case FilterStatic:
		return !isRaw && !isAnim
	default:
		return true
	}
}

type cmpOp uint8

const (
	cmpNone cmpOp = iota
	cmpGT
	cmpGTE
	cmpLT
	cmpLTE
	cmpEQ
)

func evalCmpInt(lhs int, op cmpOp, rhs int) bool {
	switch op {
	case cmpGT:
		return lhs > rhs
	case cmpGTE:
		return lhs >= rhs
	case cmpLT:
		return lhs < rhs
	case cmpLTE:
		return lhs <= rhs
	case cmpEQ:
		return lhs == rhs
	default:
		return true
	}
}

func evalCmpFloat(lhs float64, op cmpOp, rhs float64) bool {
	switch op {
	case cmpGT:
		return lhs > rhs
	case cmpGTE:
		return lhs >= rhs
	case cmpLT:
		return lhs < rhs
	case cmpLTE:
		return lhs <= rhs
	case cmpEQ:
		return lhs == rhs
	default:
		return true
	}
}

type resPreset uint8

const (
	resPresetNone resPreset = iota
	resPreset720p
	resPreset1080p
	resPreset2K
	resPreset4K
	resPreset8K
)

type dimPred struct {
	field  uint8 // 0=preset, 1=width, 2=height, 3=mp
	op     cmpOp
	preset resPreset
	val    int
	fval   float64
}

func (dp dimPred) matches(w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	switch dp.field {
	case 1:
		return evalCmpInt(w, dp.op, dp.val)
	case 2:
		return evalCmpInt(h, dp.op, dp.val)
	case 3:
		mp := float64(int64(w)*int64(h)) / 1e6
		return evalCmpFloat(mp, dp.op, dp.fval)
	default:
		longSide := max(w, h)
		pixels := int64(w) * int64(h)
		var minLong int
		var minPixels int64
		switch dp.preset {
		case resPreset720p:
			minLong, minPixels = 1280, 900_000
		case resPreset1080p:
			minLong, minPixels = 1920, 2_000_000
		case resPreset2K:
			minLong, minPixels = 2560, 3_500_000
		case resPreset4K:
			minLong, minPixels = 3840, 8_000_000
		case resPreset8K:
			minLong, minPixels = 7680, 32_000_000
		default:
			return false
		}
		meets := longSide >= minLong || pixels >= minPixels
		switch dp.op {
		case cmpGT, cmpGTE, cmpEQ:
			return meets
		case cmpLT, cmpLTE:
			return !meets
		default:
			return false
		}
	}
}

type parsedFilterQuery struct {
	includeExts map[string]struct{}
	excludeExts map[string]struct{}
	kind        FilterKind
	hasKind     bool
	invalid     string
	dimPreds    []dimPred
	terms       [][]rune
}

func parseLeadingCmpOp(s string) (cmpOp, string) {
	switch {
	case strings.HasPrefix(s, ">="):
		return cmpGTE, s[2:]
	case strings.HasPrefix(s, "<="):
		return cmpLTE, s[2:]
	case strings.HasPrefix(s, ">"):
		return cmpGT, s[1:]
	case strings.HasPrefix(s, "<"):
		return cmpLT, s[1:]
	case strings.HasPrefix(s, "="):
		return cmpEQ, s[1:]
	case strings.HasPrefix(s, ":"):
		return cmpEQ, s[1:]
	default:
		return cmpNone, s
	}
}

func parseResPresetToken(tok string) (dimPred, bool) {
	op, rest := parseLeadingCmpOp(tok)
	if op == cmpNone || rest == "" {
		return dimPred{}, false
	}
	var pr resPreset
	switch rest {
	case "720p", "hd":
		pr = resPreset720p
	case "1080p", "fhd":
		pr = resPreset1080p
	case "2k", "qhd", "1440p":
		pr = resPreset2K
	case "4k", "uhd", "2160p":
		pr = resPreset4K
	case "8k", "4320p":
		pr = resPreset8K
	default:
		return dimPred{}, false
	}
	return dimPred{field: 0, op: op, preset: pr}, true
}

func parseDimCompareToken(tok string) (dimPred, bool) {
	var field uint8
	var rest string
	switch {
	case strings.HasPrefix(tok, "width"):
		field, rest = 1, tok[5:]
	case strings.HasPrefix(tok, "height"):
		field, rest = 2, tok[6:]
	case strings.HasPrefix(tok, "w") && len(tok) > 1 && (tok[1] == '>' || tok[1] == '<' || tok[1] == '=' || tok[1] == ':'):
		field, rest = 1, tok[1:]
	case strings.HasPrefix(tok, "h") && len(tok) > 1 && (tok[1] == '>' || tok[1] == '<' || tok[1] == '=' || tok[1] == ':'):
		field, rest = 2, tok[1:]
	case strings.HasPrefix(tok, "mp") && len(tok) > 2 && (tok[2] == '>' || tok[2] == '<' || tok[2] == '=' || tok[2] == ':'):
		field, rest = 3, tok[2:]
	default:
		return dimPred{}, false
	}
	op, numStr := parseLeadingCmpOp(rest)
	if op == cmpNone || numStr == "" {
		return dimPred{}, false
	}
	if field == 3 {
		fv, err := strconv.ParseFloat(numStr, 64)
		if err != nil || fv < 0 {
			return dimPred{}, false
		}
		return dimPred{field: 3, op: op, fval: fv}, true
	}
	v, err := strconv.Atoi(numStr)
	if err != nil || v < 0 {
		return dimPred{}, false
	}
	return dimPred{field: field, op: op, val: v}, true
}

func parseFilterQuery(q string) parsedFilterQuery {
	var pq parsedFilterQuery
	for _, tok := range strings.Fields(q) {
		switch {
		case tok == "ext:" || tok == "-ext:":
			pq.invalid = tok
		case strings.HasPrefix(tok, "ext:") && len(tok) > 4:
			if pq.includeExts == nil {
				pq.includeExts = make(map[string]struct{})
			}
			for _, rawExt := range strings.Split(tok[4:], ",") {
				e := strings.TrimPrefix(strings.TrimSpace(rawExt), ".")
				if e != "" {
					pq.includeExts["."+e] = struct{}{}
				}
			}
		case strings.HasPrefix(tok, "-ext:") && len(tok) > 5:
			if pq.excludeExts == nil {
				pq.excludeExts = make(map[string]struct{})
			}
			for _, rawExt := range strings.Split(tok[5:], ",") {
				e := strings.TrimPrefix(strings.TrimSpace(rawExt), ".")
				if e != "" {
					pq.excludeExts["."+e] = struct{}{}
				}
			}
		case strings.HasPrefix(tok, "type:") || strings.HasPrefix(tok, "is:"):
			val := tok[strings.IndexByte(tok, ':')+1:]
			switch val {
			case "raw":
				pq.kind, pq.hasKind = FilterRAW, true
			case "animated", "anim", "gif":
				pq.kind, pq.hasKind = FilterAnimated, true
			case "static":
				pq.kind, pq.hasKind = FilterStatic, true
			case "all":
				pq.kind, pq.hasKind = FilterAll, true
			default:
				pq.invalid = tok
			}
		default:
			if dp, ok := parseResPresetToken(tok); ok {
				pq.dimPreds = append(pq.dimPreds, dp)
				continue
			}
			if dp, ok := parseDimCompareToken(tok); ok {
				pq.dimPreds = append(pq.dimPreds, dp)
				continue
			}
			if idx := strings.IndexAny(tok, "<>=:"); idx >= 0 {
				switch tok[:idx] {
				case "", "w", "width", "h", "height", "mp":
					pq.invalid = tok
					continue
				}
			}
			pq.terms = append(pq.terms, []rune(tok))
		}
	}
	return pq
}

// Filter returns playlist items matching the active FilterKind and query.
// Supports lightweight filter syntax such as "ext:cr3", "ext:jpg,png", "-ext:gif",
// "type:raw", "type:animated", "type:static", ">4k", ">2k", "<1080p", "w>2000", "h>1000"
// alongside case-insensitive fuzzy filename matching.
// Results are cached by (playlist generation, dims gen, filter kind, query) so
// 10k-file folders do zero work per frame and zero disk blocking.
func (p *Playlist) Filter(query string) []FilterMatch {
	return p.FilterWithKind(query, p.filterKind)
}

// FilterWithKind filters playlist items by an explicit FilterKind and query.
func (p *Playlist) FilterWithKind(query string, kind FilterKind) []FilterMatch {
	if kind > FilterStatic {
		kind = FilterAll
	}
	q := strings.ToLower(strings.TrimSpace(query))
	curDimsGen := p.dimsGen.Load()
	var curExtDimsGen uint64
	if p.DimsGen != nil {
		curExtDimsGen = p.DimsGen()
	}
	if p.filterCache != nil &&
		p.filterGen == p.gen &&
		p.filterDimsGen == curDimsGen &&
		p.filterExtDimsGen == curExtDimsGen &&
		p.filterCacheKind == kind &&
		p.filterQuery == q {
		return p.filterCache
	}
	p.filterPending = nil
	p.filterInvalid = ""
	capacity := min(len(p.files), 64)
	if q == "" && kind == FilterAll {
		capacity = len(p.files)
	}
	out := make([]FilterMatch, 0, capacity)

	if !strings.ContainsAny(q, ": \t><=") {
		if q == "" {
			if kind == FilterAll {
				for i, path := range p.files {
					out = append(out, FilterMatch{Index: i, Path: path, Name: fastDisplayName(path)})
				}
			} else {
				for i, path := range p.files {
					if !p.matchesKind(path, kind) {
						continue
					}
					out = append(out, FilterMatch{Index: i, Path: path, Name: fastDisplayName(path)})
				}
			}
		} else {
			pattern := []rune(q)
			for i, path := range p.files {
				name := fastDisplayName(path)
				if fuzzyMatch(name, pattern) && p.matchesKind(path, kind) {
					out = append(out, FilterMatch{Index: i, Path: path, Name: name})
				}
			}
		}
	} else {
		pq := parseFilterQuery(q)
		p.filterInvalid = pq.invalid
		effKind := kind
		if pq.hasKind {
			effKind = pq.kind
		}
		for i, path := range p.files {
			if pq.invalid != "" {
				break
			}
			if len(pq.includeExts) > 0 || len(pq.excludeExts) > 0 {
				ext := strings.ToLower(archive.InnerExt(path))
				if len(pq.includeExts) > 0 {
					if _, ok := pq.includeExts[ext]; !ok {
						continue
					}
				}
				if len(pq.excludeExts) > 0 {
					if _, excluded := pq.excludeExts[ext]; excluded {
						continue
					}
				}
			}
			name := fastDisplayName(path)
			matched := true
			for _, term := range pq.terms {
				if !fuzzyMatch(name, term) {
					matched = false
					break
				}
			}
			if !matched || !p.matchesKind(path, effKind) {
				continue
			}
			if len(pq.dimPreds) > 0 {
				w, h, ok := p.lookupDimensions(path)
				if !ok {
					p.filterPending = append(p.filterPending, path)
					continue
				}
				dimsOK := true
				for _, dp := range pq.dimPreds {
					if !dp.matches(w, h) {
						dimsOK = false
						break
					}
				}
				if !dimsOK {
					continue
				}
			}
			out = append(out, FilterMatch{Index: i, Path: path, Name: name})
		}
	}
	p.filterRevision++
	p.filterGen = p.gen
	p.filterDimsGen = curDimsGen
	p.filterExtDimsGen = curExtDimsGen
	p.filterCacheKind = kind
	p.filterQuery = q
	p.filterCache = out
	return out
}

// fastDisplayName avoids archive virtual-path parsing on normal filesystem paths.
func fastDisplayName(path string) string {
	if strings.IndexByte(path, '|') >= 0 {
		return archive.DisplayName(path)
	}
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[i+1:]
		}
	}
	return path
}

func fuzzyMatch(text string, pattern []rune) bool {
	if len(pattern) == 0 {
		return true
	}
	pi := 0
	target := pattern[0]
	for i := 0; i < len(text); {
		b := text[i]
		if b < 0x80 {
			i++
			r := rune(b)
			if target < 0x80 {
				if b >= 'A' && b <= 'Z' {
					r = rune(b + ('a' - 'A'))
				}
				if r != target {
					continue
				}
			} else if r != target && unicode.ToLower(r) != target {
				continue
			}
		} else {
			r, size := utf8.DecodeRuneInString(text[i:])
			i += size
			if r != target && unicode.ToLower(r) != target {
				continue
			}
		}
		pi++
		if pi == len(pattern) {
			return true
		}
		target = pattern[pi]
	}
	return false
}

// NaturalLess compares strings like Windows Explorer: native StrCmpLogicalW (CJK Pinyin,
// locale punctuation & natural numeric order) on Windows with strict weak ordering across
// mixed ASCII/CJK folders, and a consistent pure-Go fallback elsewhere.
func NaturalLess(a, b string) bool {
	if a == b {
		return false
	}
	if cmp, ok := platform.CompareLogicalNames(a, b); ok {
		if cmp != 0 {
			return cmp < 0
		}
		return a < b
	}
	if isASCII(a) && isASCII(b) {
		return naturalLessASCII(a, b)
	}
	return naturalLessRunes(a, b)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func naturalLessASCII(a, b string) bool {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		ca, cb := a[ia], b[ib]
		if ca >= '0' && ca <= '9' && cb >= '0' && cb <= '9' {
			za, zb := ia, ib
			for ia < len(a) && a[ia] == '0' {
				ia++
			}
			for ib < len(b) && b[ib] == '0' {
				ib++
			}
			da, db := ia, ib
			for ia < len(a) && a[ia] >= '0' && a[ia] <= '9' {
				ia++
			}
			for ib < len(b) && b[ib] >= '0' && b[ib] <= '9' {
				ib++
			}
			lenA, lenB := ia-da, ib-db
			if lenA != lenB {
				return lenA < lenB
			}
			for k := 0; k < lenA; k++ {
				if a[da+k] != b[db+k] {
					return a[da+k] < b[db+k]
				}
			}
			if (ia - za) != (ib - zb) {
				// Match Windows StrCmpLogicalW: more leading zeros sorts first ("001" < "1").
				return (ia - za) > (ib - zb)
			}
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return ca < cb
		}
		ia++
		ib++
	}
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func naturalLessRunes(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	ia, ib := 0, 0
	for ia < len(ra) && ib < len(rb) {
		if unicode.IsDigit(ra[ia]) && unicode.IsDigit(rb[ib]) {
			za, zb := ia, ib
			for ia < len(ra) && ra[ia] == '0' {
				ia++
			}
			for ib < len(rb) && rb[ib] == '0' {
				ib++
			}
			da, db := ia, ib
			for ia < len(ra) && unicode.IsDigit(ra[ia]) {
				ia++
			}
			for ib < len(rb) && unicode.IsDigit(rb[ib]) {
				ib++
			}
			lenA, lenB := ia-da, ib-db
			if lenA != lenB {
				return lenA < lenB
			}
			for k := 0; k < lenA; k++ {
				if ra[da+k] != rb[db+k] {
					return ra[da+k] < rb[db+k]
				}
			}
			// Equal numeric value: match Windows StrCmpLogicalW (more leading zeros first: "001" < "1").
			if (ia - za) != (ib - zb) {
				return (ia - za) > (ib - zb)
			}
			continue
		}
		la := unicode.ToLower(ra[ia])
		lb := unicode.ToLower(rb[ib])
		if la != lb {
			return la < lb
		}
		ia++
		ib++
	}
	if len(ra) != len(rb) {
		return len(ra) < len(rb)
	}
	return a < b
}
