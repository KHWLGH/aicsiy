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
	return supportedExts[strings.ToLower(filepath.Ext(path))]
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

	files := make([]string, 0, len(entries))
	selectedLower := strings.ToLower(selected)
	selectedFound := false

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		full := filepath.Join(dir, name)
		isSelected := selected != "" && strings.ToLower(full) == selectedLower
		if IsSupportedExt(name) || isSelected {
			files = append(files, full)
			if isSelected {
				selectedFound = true
			}
		}
	}

	if selected != "" && !selectedFound {
		files = append(files, selected)
	}

	sort.Slice(files, func(i, j int) bool {
		return NaturalLess(filepath.Base(files[i]), filepath.Base(files[j]))
	})

	if len(files) == 0 {
		return "", nil
	}

	p.dir = dir
	p.files = files
	p.index = 0
	if selected != "" {
		for i, f := range files {
			if strings.ToLower(f) == selectedLower {
				p.index = i
				break
			}
		}
	}
	return p.files[p.index], nil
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
