package archive

import (
	"path"
	"path/filepath"
	"strings"
)

// VirtualSep separates the container archive path from the internal entry path.
// '|' is illegal in Windows filenames and unambiguous across platforms.
const VirtualSep = "|"

var archiveExts = map[string]bool{
	".zip":  true,
	".cbz":  true,
	".7z":   true,
	".cb7":  true,
	".rar":  true,
	".cbr":  true,
	".tar":  true,
	".tgz":  true,
	".tbz2": true,
	".txz":  true,
	".tzst": true,
}

var compoundArchiveSuffixes = []string{
	".tar.gz",
	".tar.bz2",
	".tar.xz",
	".tar.zst",
}

// ArchiveExtensions returns supported archive extensions without leading dots (for file dialogs).
func ArchiveExtensions() []string {
	return []string{"zip", "cbz", "7z", "cb7", "rar", "cbr", "tar", "tgz", "tbz2", "txz", "tzst"}
}

// IsArchiveExt reports whether p has a supported archive extension.
func IsArchiveExt(p string) bool {
	if p == "" || IsVirtualPath(p) {
		return false
	}
	low := strings.ToLower(p)
	for _, suf := range compoundArchiveSuffixes {
		if strings.HasSuffix(low, suf) {
			return true
		}
	}
	ext := strings.ToLower(filepath.Ext(p))
	return archiveExts[ext]
}

// IsZipExt reports whether p is a ZIP/CBZ archive that can be tried by the built-in Go backend.
func IsZipExt(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".zip" || ext == ".cbz"
}

// IsVirtualPath reports whether p is an archive virtual path ("archive.zip|inner/01.jpg").
func IsVirtualPath(p string) bool {
	return strings.Contains(p, VirtualSep)
}

// JoinVirtualPath builds a canonical virtual path for an archive entry.
func JoinVirtualPath(archivePath, innerPath string) string {
	return filepath.Clean(archivePath) + VirtualSep + innerPath
}

// SplitVirtualPath splits a virtual path into its container archive path and normalized entry path.
func SplitVirtualPath(p string) (archivePath, innerPath string, ok bool) {
	idx := strings.Index(p, VirtualSep)
	if idx <= 0 || idx >= len(p)-1 {
		return "", "", false
	}
	return p[:idx], p[idx+1:], true
}

// DisplayName returns the filename portion suitable for UI display (works for both local and virtual paths).
func DisplayName(p string) string {
	if _, inner, ok := SplitVirtualPath(p); ok {
		return path.Base(inner)
	}
	return filepath.Base(p)
}

// ContainerPath returns the underlying archive file path for a virtual path, or p itself for local paths.
func ContainerPath(p string) string {
	if arc, _, ok := SplitVirtualPath(p); ok {
		return arc
	}
	return p
}

// InnerExt returns the extension of a local or virtual image path.
func InnerExt(p string) string {
	if _, inner, ok := SplitVirtualPath(p); ok {
		return path.Ext(inner)
	}
	return filepath.Ext(p)
}

// SanitizeInnerPath normalizes an archive entry path to forward slashes and rejects
// directory traversal, empty names, and OS metadata junk (__MACOSX, .DS_Store, Thumbs.db).
func SanitizeInnerPath(raw string) (string, bool) {
	s := strings.ReplaceAll(raw, "\\", "/")
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "/")
	if s == "" || strings.HasSuffix(s, "/") {
		return "", false
	}
	if strings.ContainsRune(s, 0) || strings.Contains(s, VirtualSep) {
		return "", false
	}
	parts := strings.Split(s, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
		if strings.EqualFold(seg, "__MACOSX") {
			return "", false
		}
		cleanParts = append(cleanParts, seg)
	}
	if len(cleanParts) == 0 {
		return "", false
	}
	base := cleanParts[len(cleanParts)-1]
	if strings.HasPrefix(base, "._") || strings.EqualFold(base, ".DS_Store") || strings.EqualFold(base, "Thumbs.db") || strings.EqualFold(base, "desktop.ini") {
		return "", false
	}
	return strings.Join(cleanParts, "/"), true
}
