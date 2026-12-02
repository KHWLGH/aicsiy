package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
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
	".dds": true,
	".tga": true,
	".ico": true,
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

// SupportedExtensions returns a sorted list of supported file extensions without leading dots.
func SupportedExtensions() []string {
	out := make([]string, 0, len(supportedExts))
	for ext := range supportedExts {
		out = append(out, strings.TrimPrefix(ext, "."))
	}
	sort.Strings(out)
	return out
}

// Playlist tracks the ordered list of images in the active directory.
type Playlist struct {
	dir   string
	files []string
	index int
}

// NewPlaylist creates an empty playlist.
func NewPlaylist() *Playlist {
	return &Playlist{index: -1}
}

// Open loads either a single image file (scanning its parent directory) or a directory.
// Returns the resolved active file path, or empty string if no images were found.
func (p *Playlist) Open(target string) (string, error) {
	if target == "" {
		return "", nil
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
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

	type fileItem struct {
		full string
		base string
	}
	items := make([]fileItem, 0, len(entries))
	selectedBase := filepath.Base(selected)
	selectedFound := false
	dirPrefix := dir
	if !strings.HasSuffix(dirPrefix, string(os.PathSeparator)) {
		dirPrefix += string(os.PathSeparator)
	}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		isSelected := selected != "" && strings.EqualFold(name, selectedBase)
		if IsSupportedExt(name) || isSelected {
			full := dirPrefix + name
			if isSelected && !strings.EqualFold(full, selected) {
				isSelected = false
			}
			items = append(items, fileItem{full: full, base: name})
			if isSelected {
				selectedFound = true
			}
		}
	}

	if selected != "" && !selectedFound {
		items = append(items, fileItem{full: selected, base: selectedBase})
	}

	if len(items) == 0 {
		return "", nil
	}

	sort.Slice(items, func(i, j int) bool {
		return NaturalLess(items[i].base, items[j].base)
	})

	files := make([]string, len(items))
	p.index = 0
	for i, it := range items {
		files[i] = it.full
		if selected != "" && strings.EqualFold(it.full, selected) {
			p.index = i
		}
	}
	p.dir = dir
	p.files = files
	return p.files[p.index], nil
}

// OpenSingle primes the playlist with a single known absolute file path immediately (zero directory scan),
// allowing full-resolution decoding to start in parallel while sibling files are discovered asynchronously.
func (p *Playlist) OpenSingle(abs string) {
	if abs == "" {
		return
	}
	p.dir = filepath.Dir(abs)
	p.files = []string{abs}
	p.index = 0
}

// Adopt replaces the playlist contents with scanned while preserving the active file selection.
func (p *Playlist) Adopt(scanned *Playlist) {
	if scanned == nil || len(scanned.files) == 0 {
		return
	}
	p.dir = scanned.dir
	p.files = scanned.files
	p.index = scanned.index
}

// OpenList replaces the playlist with an explicit list of image paths.
func (p *Playlist) OpenList(paths []string) string {
	cleaned := make([]string, 0, len(paths))
	for _, raw := range paths {
		if raw == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			continue
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			continue
		}
		cleaned = append(cleaned, abs)
	}
	if len(cleaned) == 0 {
		return ""
	}
	sort.Slice(cleaned, func(i, j int) bool {
		return NaturalLess(filepath.Base(cleaned[i]), filepath.Base(cleaned[j]))
	})
	p.dir = filepath.Dir(cleaned[0])
	p.files = cleaned
	p.index = 0
	return p.files[0]
}

// Dir returns the directory of the current playlist.
func (p *Playlist) Dir() string { return p.dir }

// RemoveCurrent removes the active file from the playlist in memory without re-scanning disk.
// Returns the new current file path and true, or ("", false) if the playlist is now empty.
func (p *Playlist) RemoveCurrent() (string, bool) {
	if len(p.files) == 0 || p.index < 0 || p.index >= len(p.files) {
		return "", false
	}
	p.files = append(p.files[:p.index], p.files[p.index+1:]...)
	if len(p.files) == 0 {
		p.index = -1
		return "", false
	}
	if p.index >= len(p.files) {
		p.index = len(p.files) - 1
	}
	return p.files[p.index], true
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

// Files returns a copy of all paths in the playlist.
func (p *Playlist) Files() []string {
	out := make([]string, len(p.files))
	copy(out, p.files)
	return out
}

// Next advances to the next image (wrapping around to start when at the end).
func (p *Playlist) Next() (string, bool) {
	if len(p.files) <= 1 {
		return p.Current(), false
	}
	p.index = (p.index + 1) % len(p.files)
	return p.files[p.index], true
}

// Prev moves to the previous image (wrapping around to end when at index 0).
func (p *Playlist) Prev() (string, bool) {
	if len(p.files) <= 1 {
		return p.Current(), false
	}
	p.index = (p.index - 1 + len(p.files)) % len(p.files)
	return p.files[p.index], true
}

// Jump moves directly to index idx if valid.
func (p *Playlist) Jump(idx int) (string, bool) {
	if idx < 0 || idx >= len(p.files) || idx == p.index {
		return p.Current(), false
	}
	p.index = idx
	return p.files[p.index], true
}

// WindowIndicesDir returns unique valid indices ordered by browsing momentum:
// ahead slots in the active travel direction (dir >= 0 forward, dir < 0 backward) are prioritized
// first alongside the immediate opposite neighbor so rapid scrubbing stays 100% cache-resident.
func (p *Playlist) WindowIndicesDir(ahead, behind, dir int) []int {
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
		idx = ((idx % n) + n) % n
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

// Filter returns playlist items whose base filename matches query (case-insensitive substring or subsequence).
func (p *Playlist) Filter(query string) []FilterMatch {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]FilterMatch, 0, min(len(p.files), 64))
	for i, path := range p.files {
		name := filepath.Base(path)
		if q == "" || fuzzyMatch(strings.ToLower(name), q) {
			out = append(out, FilterMatch{Index: i, Path: path, Name: name})
		}
	}
	return out
}

func fuzzyMatch(text, pattern string) bool {
	if strings.Contains(text, pattern) {
		return true
	}
	pr := []rune(pattern)
	pi := 0
	for _, r := range text {
		if r == pr[pi] {
			pi++
			if pi == len(pr) {
				return true
			}
		}
	}
	return false
}

// NaturalLess compares strings like modern file explorers: case-insensitive
// with embedded multi-digit numbers compared by numeric value.
func NaturalLess(a, b string) bool {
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
				return (ia - za) < (ib - zb)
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
			// Equal numeric value: tie-break by total digit length (fewer leading zeros first).
			if (ia - za) != (ib - zb) {
				return (ia - za) < (ib - zb)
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
