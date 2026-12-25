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

func hasArchiveExtRaw(p string) bool {
	if p == "" {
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

func tarCompressionRaw(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	low := strings.ToLower(p)
	switch {
	case strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		return "gzip", true
	case strings.HasSuffix(low, ".tar.bz2"), strings.HasSuffix(low, ".tbz2"):
		return "bzip2", true
	case strings.HasSuffix(low, ".tar.xz"), strings.HasSuffix(low, ".txz"):
		return "xz", true
	case strings.HasSuffix(low, ".tar.zst"), strings.HasSuffix(low, ".tzst"):
		return "zstd", true
	case strings.HasSuffix(low, ".tar"):
		return "none", true
	default:
		return "", false
	}
}

// TarCompression reports whether p is a plain or compressed tar archive and returns
// its outer compression layer ("none", "gzip", "bzip2", "xz", "zstd").
func TarCompression(p string) (string, bool) {
	if p == "" || IsVirtualPath(p) {
		return "", false
	}
	return tarCompressionRaw(p)
}

// IsNestedArchiveExt reports whether an internal archive entry name uses a container
// format supported for pure-Go in-memory / zero-plaintext-on-disk nested expansion.
func IsNestedArchiveExt(p string) bool {
	if p == "" {
		return false
	}
	if IsZipExt(p) {
		return true
	}
	comp, ok := tarCompressionRaw(p)
	return ok && (comp == "none" || comp == "gzip" || comp == "bzip2")
}

// IsArchiveExt reports whether p has a supported archive extension.
func IsArchiveExt(p string) bool {
	if p == "" || IsVirtualPath(p) {
		return false
	}
	return hasArchiveExtRaw(p)
}

// IsZipExt reports whether p is a ZIP/CBZ archive that can be tried by the built-in Go backend.
func IsZipExt(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".zip" || ext == ".cbz"
}

// IsVirtualPath reports whether p is an archive virtual path ("archive.zip|inner/01.jpg").
func IsVirtualPath(p string) bool {
	_, _, ok := SplitVirtualPath(p)
	return ok
}

// JoinVirtualPath builds a canonical virtual path for an archive entry (preserving
// multi-level nested separators when archivePath is already a virtual path).
func JoinVirtualPath(archivePath, innerPath string) string {
	if IsVirtualPath(archivePath) {
		return archivePath + VirtualSep + innerPath
	}
	return filepath.Clean(archivePath) + VirtualSep + innerPath
}

// SplitVirtualPath splits a virtual path into its outermost physical container archive path
// and normalized internal entry path (which itself may contain VirtualSep for nested archives,
// e.g. "outer.zip|vol1.cbz|ch1/01.jpg" -> ("outer.zip", "vol1.cbz|ch1/01.jpg", true)).
// Scanning left-to-right for the first '|' whose prefix has a supported archive extension
// preserves Unix filenames/directories containing '|' (e.g. "/home/user/a|b/photo.jpg").
func SplitVirtualPath(p string) (archivePath, innerPath string, ok bool) {
	offset := 0
	for {
		rel := strings.Index(p[offset:], VirtualSep)
		if rel < 0 {
			return "", "", false
		}
		idx := offset + rel
		if idx > 0 && idx < len(p)-1 {
			container := p[:idx]
			if hasArchiveExtRaw(container) {
				return container, p[idx+1:], true
			}
		}
		offset = idx + len(VirtualSep)
		if offset >= len(p) {
			return "", "", false
		}
	}
}

// SplitVirtualChain splits a single- or multi-level virtual path into its outermost physical
// archive path and each internal path segment (e.g. ["vol1.cbz", "ch1/01.jpg"]).
func SplitVirtualChain(p string) (archivePath string, segments []string, ok bool) {
	arc, inner, ok := SplitVirtualPath(p)
	if !ok {
		return "", nil, false
	}
	parts := strings.Split(inner, VirtualSep)
	for i, seg := range parts {
		if seg == "" {
			return "", nil, false
		}
		if i < len(parts)-1 && !hasArchiveExtRaw(seg) {
			return "", nil, false
		}
	}
	return arc, parts, true
}

// NestDepth returns the archive nesting depth of p (0 for physical or top-level archive entries,
// 1 for outer.zip|vol1.cbz|01.jpg, 2 for outer.zip|part1.zip|vol1.cbz|01.jpg).
func NestDepth(p string) int {
	_, segs, ok := SplitVirtualChain(p)
	if !ok || len(segs) <= 1 {
		return 0
	}
	return len(segs) - 1
}

func leafInnerSegment(inner string) string {
	if idx := strings.LastIndex(inner, VirtualSep); idx >= 0 && idx < len(inner)-1 {
		return inner[idx+1:]
	}
	return inner
}

// DisplayName returns the filename portion suitable for UI display (works for local, virtual, and nested paths).
func DisplayName(p string) string {
	if _, inner, ok := SplitVirtualPath(p); ok {
		return path.Base(leafInnerSegment(inner))
	}
	return filepath.Base(p)
}

// ContainerPath returns the outermost physical archive file path for a virtual path, or p itself for local paths.
func ContainerPath(p string) string {
	if arc, _, ok := SplitVirtualPath(p); ok {
		return arc
	}
	return p
}

// InnerExt returns the extension of a local, virtual, or nested image path.
func InnerExt(p string) string {
	if _, inner, ok := SplitVirtualPath(p); ok {
		return path.Ext(leafInnerSegment(inner))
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
