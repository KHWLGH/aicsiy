package platform

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// validateExternalHTTPSURL validates that raw is a clean https:// URL without control characters.
func validateExternalHTTPSURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("refusing to open non-HTTPS URL")
	}
	if strings.ContainsAny(u, "\x00\r\n\t ") {
		return "", fmt.Errorf("invalid characters in URL")
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Scheme, "https") {
		return "", fmt.Errorf("invalid HTTPS URL")
	}
	return u, nil
}

// validatePrinterName rejects flag-injection prefixes and control characters in CUPS printer names.
func validatePrinterName(name string) (string, error) {
	p := strings.TrimSpace(name)
	if p == "" {
		return "", nil
	}
	if strings.HasPrefix(p, "-") {
		return "", fmt.Errorf("invalid printer name %q", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("invalid control character in printer name")
		}
	}
	return p, nil
}

// filePathToURI converts an absolute POSIX path into a properly percent-encoded file:// URI.
// Backslashes are preserved as literal filename bytes (%5C) per POSIX semantics.
func filePathToURI(absPath string) string {
	slashPath := absPath
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	return (&url.URL{Scheme: "file", Path: slashPath}).String()
}

var xrandrOutputRe = regexp.MustCompile(`^(\S+)\s+connected\s+(primary\s+)?(\d+)x(\d+)\+(-?\d+)\+(-?\d+)`)

// parseXRandrMonitors extracts connected display geometries from `xrandr --query` output.
func parseXRandrMonitors(output string) []DisplayMonitor {
	var mons []DisplayMonitor
	for _, rawLine := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		m := xrandrOutputRe.FindStringSubmatch(line)
		if len(m) != 7 {
			continue
		}
		w, errW := strconv.Atoi(m[3])
		h, errH := strconv.Atoi(m[4])
		x, errX := strconv.Atoi(m[5])
		y, errY := strconv.Atoi(m[6])
		if errW != nil || errH != nil || errX != nil || errY != nil || w <= 0 || h <= 0 {
			continue
		}
		primary := strings.TrimSpace(m[2]) == "primary"
		mons = append(mons, DisplayMonitor{
			ID:         m[1],
			DeviceName: m[1],
			Left:       x,
			Top:        y,
			Width:      w,
			Height:     h,
			WorkLeft:   0,
			WorkTop:    0,
			WorkRight:  w,
			WorkBottom: h,
			Primary:    primary,
			Current:    primary,
		})
	}
	if len(mons) == 0 {
		return nil
	}
	return sortAndIndexMonitors(mons)
}

func sortAndIndexMonitors(mons []DisplayMonitor) []DisplayMonitor {
	if len(mons) == 0 {
		return nil
	}
	sort.SliceStable(mons, func(i, j int) bool {
		if mons[i].Primary != mons[j].Primary {
			return mons[i].Primary
		}
		if mons[i].Left != mons[j].Left {
			return mons[i].Left < mons[j].Left
		}
		return mons[i].Top < mons[j].Top
	})
	hasCurrent := false
	for i := range mons {
		mons[i].Index = i + 1
		if mons[i].Current {
			hasCurrent = true
		}
	}
	if !hasCurrent {
		mons[0].Current = true
	}
	return mons
}

// parseXFCEWallpaperProps selects xfce4-desktop `last-image` properties from `xfconf-query -l`.
func parseXFCEWallpaperProps(listOut, monitorID string) []string {
	var allProps []string
	var matched []string
	want := strings.ToLower(strings.TrimSpace(monitorID))
	for _, rawLine := range strings.Split(strings.ReplaceAll(listOut, "\r\n", "\n"), "\n") {
		prop := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(prop, "/backdrop/") || !strings.HasSuffix(prop, "/last-image") {
			continue
		}
		allProps = append(allProps, prop)
		if want != "" && strings.Contains(strings.ToLower(prop), "/monitor"+want+"/") {
			matched = append(matched, prop)
		}
	}
	if want != "" && len(matched) > 0 {
		return matched
	}
	return allProps
}

// kdeWallpaperScript builds a safe PlasmaShell evaluateScript payload with JSON-escaped URI.
func kdeWallpaperScript(absPath string) string {
	uri := filePathToURI(absPath)
	quotedURI := strconv.Quote(uri)
	return "var allDesktops = desktops(); " +
		"for (var i = 0; i < allDesktops.length; i++) { " +
		"var d = allDesktops[i]; " +
		"d.wallpaperPlugin = \"org.kde.image\"; " +
		"d.currentConfigGroup = Array(\"Wallpaper\", \"org.kde.image\", \"General\"); " +
		"d.writeConfig(\"Image\", " + quotedURI + "); " +
		"}"
}

// parseMacOSInterfaceStyle parses `defaults read -g AppleInterfaceStyle` output.
// macOS omits the key (non-zero exit) when Light mode is active, and outputs "Dark" in Dark mode.
func parseMacOSInterfaceStyle(out string) bool {
	return strings.EqualFold(strings.TrimSpace(out), "Dark")
}

// parsePortalColorScheme parses `gdbus` or `dbus-send` output for org.freedesktop.appearance color-scheme.
// Spec values: 0 = no preference, 1 = prefer dark, 2 = prefer light.
func parsePortalColorScheme(out string) (dark bool, ok bool) {
	low := strings.ToLower(out)
	idx := strings.Index(low, "uint32")
	if idx < 0 {
		return false, false
	}
	rest := strings.TrimSpace(low[idx+len("uint32"):])
	if rest == "" {
		return false, false
	}
	switch rest[0] {
	case '1':
		return true, true
	case '2':
		return false, true
	default:
		return false, false
	}
}

// parseGnomeColorScheme parses `gsettings get org.gnome.desktop.interface color-scheme`.
func parseGnomeColorScheme(out string) (dark bool, ok bool) {
	low := strings.Trim(strings.TrimSpace(strings.ToLower(out)), "'\"")
	switch low {
	case "prefer-dark":
		return true, true
	case "prefer-light":
		return false, true
	default:
		return false, false
	}
}

// parseGTKThemeDark inspects GTK_THEME (e.g. "Adwaita:dark", "Yaru-dark") for dark hints.
func parseGTKThemeDark(val string) (dark bool, ok bool) {
	low := strings.ToLower(strings.TrimSpace(val))
	if low == "" {
		return false, false
	}
	if strings.HasSuffix(low, ":dark") || strings.HasSuffix(low, "-dark") || strings.Contains(low, ":dark:") {
		return true, true
	}
	if strings.HasSuffix(low, ":light") || strings.HasSuffix(low, "-light") {
		return false, true
	}
	return false, false
}

// pickTesseractLangs selects the best installed language pack combination from `tesseract --list-langs`.
func pickTesseractLangs(listLangsOutput string) string {
	installed := make(map[string]bool)
	for _, rawLine := range strings.Split(strings.ReplaceAll(listLangsOutput, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "list of available") || strings.ContainsAny(line, " \t") {
			continue
		}
		if line == "osd" {
			continue
		}
		installed[line] = true
	}
	if len(installed) == 0 {
		return ""
	}
	switch {
	case installed["chi_sim"] && installed["eng"]:
		return "chi_sim+eng"
	case installed["chi_tra"] && installed["eng"]:
		return "chi_tra+eng"
	case installed["chi_sim"]:
		return "chi_sim"
	case installed["chi_tra"]:
		return "chi_tra"
	case installed["eng"]:
		return "eng"
	}
	// Deterministic fallback: first installed non-osd language alphabetically.
	langs := make([]string, 0, len(installed))
	for l := range installed {
		langs = append(langs, l)
	}
	sort.Strings(langs)
	return langs[0]
}

// splitOCRLines normalizes OCR stdout/lines into trimmed non-empty lines and joined text.
func splitOCRLines(raw string) (string, []string) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, rl := range rawLines {
		s := strings.TrimSpace(rl)
		if s != "" {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, "\n"), lines
}

// isLocalLinuxFSTypeMagic checks Linux statfs f_type magic numbers, returning false for known network/remote filesystems.
func isLocalLinuxFSTypeMagic(fsType int64) bool {
	switch uint64(fsType) {
	case 0x6969,     // NFS_SUPER_MAGIC
		0xff534d42,  // CIFS_MAGIC_NUMBER
		0xfe534d42,  // SMB2_MAGIC_NUMBER
		0x517b,      // SMB_SUPER_MAGIC
		0x01021997,  // V9FS_MAGIC (9P)
		0x5346414f,  // AFS_SUPER_MAGIC
		0x564c,      // NCP_SUPER_MAGIC
		0x73757245,  // CODA_SUPER_MAGIC
		0x6e667364,  // NFSD_MAGIC
		0x65735546,  // FUSE_SUPER_MAGIC (check mountinfo first when available to allow local fuseblk/ntfs-3g)
		0x00c36400,  // CEPH_SUPER_MAGIC
		0x6b414653,  // AFS_FS_MAGIC
		0x187:       // AUTOFS_SUPER_MAGIC
		return false
	default:
		return true
	}
}

// isLocalLinuxMountFSType classifies a Linux filesystem type string from /proc/self/mountinfo.
func isLocalLinuxMountFSType(fsType string) bool {
	ft := strings.ToLower(strings.TrimSpace(fsType))
	if ft == "" {
		return true
	}
	switch ft {
	case "nfs", "nfs4", "cifs", "smb", "smb3", "smbfs", "ncpfs", "afs", "coda", "ceph",
		"9p", "davfs", "davfs2", "autofs", "fuse.sshfs", "fuse.rclone", "fuse.gvfsd-fuse",
		"fuse.s3fs", "fuse.curlftpfs", "fuse.davfs", "fuse.kio-fuse":
		return false
	}
	if strings.HasPrefix(ft, "fuse.sshfs") || strings.HasPrefix(ft, "fuse.rclone") || strings.HasPrefix(ft, "fuse.gvfs") {
		return false
	}
	return true
}

func unescapeMountInfoField(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

// longestMountFSType parses /proc/self/mountinfo content and returns the filesystem type for target's mount point.
func longestMountFSType(mountInfo, target string) (string, bool) {
	cleanTarget := path.Clean(filepath.ToSlash(target))
	if !strings.HasPrefix(cleanTarget, "/") {
		return "", false
	}
	bestLen := -1
	bestFS := ""
	for _, line := range strings.Split(mountInfo, "\n") {
		sep := strings.Index(line, " - ")
		if sep < 0 {
			continue
		}
		leftFields := strings.Fields(line[:sep])
		rightFields := strings.Fields(line[sep+3:])
		if len(leftFields) < 5 || len(rightFields) < 1 {
			continue
		}
		mnt := path.Clean(unescapeMountInfoField(leftFields[4]))
		fsType := rightFields[0]
		if mnt == "/" || cleanTarget == mnt || strings.HasPrefix(cleanTarget, mnt+"/") {
			if len(mnt) > bestLen {
				bestLen = len(mnt)
				bestFS = fsType
			}
		}
	}
	if bestLen < 0 {
		return "", false
	}
	return bestFS, true
}

// isLocalDarwinFSType returns false for known macOS network/automount filesystem names.
func isLocalDarwinFSType(fsType string) bool {
	ft := strings.ToLower(strings.TrimSpace(fsType))
	switch ft {
	case "smbfs", "nfs", "afpfs", "webdav", "cifs", "autofs", "ftp", "acfs", "lifs":
		return false
	}
	return true
}

// isICloudPlaceholderPath detects unhydrated macOS iCloud Drive placeholder files (e.g. ".photo.jpg.icloud").
func isICloudPlaceholderPath(p string) bool {
	base := strings.TrimSpace(filepath.Base(strings.ReplaceAll(p, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return false
	}
	low := strings.ToLower(base)
	return strings.HasSuffix(low, ".icloud") && len(low) > len(".icloud")
}

// findMacAppBundle returns the enclosing *.app bundle path when exePath sits at "<Name>.app/Contents/MacOS/<bin>".
func findMacAppBundle(exePath string) (string, bool) {
	if strings.TrimSpace(exePath) == "" {
		return "", false
	}
	clean := path.Clean(filepath.ToSlash(exePath))
	macosDir := path.Dir(clean)
	if path.Base(macosDir) != "MacOS" {
		return "", false
	}
	contentsDir := path.Dir(macosDir)
	if path.Base(contentsDir) != "Contents" {
		return "", false
	}
	appDir := path.Dir(contentsDir)
	if !strings.HasSuffix(strings.ToLower(path.Base(appDir)), ".app") || appDir == "/" || appDir == "." {
		return "", false
	}
	return filepath.FromSlash(appDir), true
}

// resolveLinuxExecutablePath prefers a valid absolute non-directory $APPIMAGE path over os.Executable()
// so Linux AppImage .desktop registrations do not point at ephemeral /tmp/.mount_XXX FUSE mounts.
func resolveLinuxExecutablePath(appImageEnv, exePath string) string {
	if ai := strings.TrimSpace(appImageEnv); ai != "" && filepath.IsAbs(ai) {
		if fi, err := os.Stat(ai); err == nil && !fi.IsDir() {
			return ai
		}
	}
	return strings.TrimSpace(exePath)
}

// quoteDesktopExecArg quotes an executable path per the FreeDesktop Desktop Entry Specification.
func quoteDesktopExecArg(arg string) string {
	needQuote := false
	for _, r := range arg {
		switch r {
		case ' ', '\t', '\n', '"', '\'', '\\', '>', '<', '~', '|', '&', ';', '$', '*', '?', '#', '(', ')', '`':
			needQuote = true
		}
	}
	// Field code escaping per Desktop Entry spec: % -> %%
	escaped := strings.ReplaceAll(arg, "%", "%%")
	if !needQuote {
		return escaped
	}
	// Inside double quotes, escape \, `, $, and ".
	repl := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`)
	return `"` + repl.Replace(escaped) + `"`
}

var linuxImageMIMETypes = []string{
	"image/png",
	"image/jpeg",
	"image/webp",
	"image/bmp",
	"image/tiff",
	"image/gif",
	"image/apng",
	"image/svg+xml",
	"image/avif",
	"image/heic",
	"image/heif",
	"image/jxl",
	"image/vnd.adobe.photoshop",
	"image/x-exr",
	"image/x-tga",
	"image/vnd.microsoft.icon",
	"image/x-dcraw",
	"image/x-canon-cr2",
	"image/x-canon-cr3",
	"image/x-nikon-nef",
	"image/x-sony-arw",
	"image/x-adobe-dng",
	"image/x-fuji-raf",
	"image/x-olympus-orf",
	"image/x-panasonic-rw2",
	"image/x-pentax-pef",
	"application/vnd.comicbook+zip",
	"application/vnd.comicbook-rar",
	"application/x-cb7",
}

// formatLinuxDesktopEntry renders the FreeDesktop .desktop entry for aicsiy.
func formatLinuxDesktopEntry(exePath string) string {
	execLine := quoteDesktopExecArg(exePath) + " %U"
	var b strings.Builder
	b.WriteString("[Desktop Entry]\n")
	b.WriteString("Type=Application\n")
	b.WriteString("Version=1.0\n")
	b.WriteString("Name=aicsiy\n")
	b.WriteString("GenericName=Image Viewer\n")
	b.WriteString("Comment=All I Can See Is You — Native GPU Image Viewer & Quick-Edit Studio\n")
	b.WriteString("Exec=" + execLine + "\n")
	b.WriteString("Icon=aicsiy\n")
	b.WriteString("Terminal=false\n")
	b.WriteString("Categories=Graphics;Viewer;Photography;\n")
	b.WriteString("StartupWMClass=aicsiy\n")
	b.WriteString("MimeType=" + strings.Join(linuxImageMIMETypes, ";") + ";\n")
	return b.String()
}

// parseDesktopExecPath extracts and unquotes the executable path from a .desktop file's Exec= line.
func parseDesktopExecPath(content string) string {
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "Exec=") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "Exec="))
		if rest == "" {
			return ""
		}
		if rest[0] == '"' {
			var b strings.Builder
			escaped := false
			for i := 1; i < len(rest); i++ {
				ch := rest[i]
				if escaped {
					b.WriteByte(ch)
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == '"' {
					return strings.ReplaceAll(b.String(), "%%", "%")
				}
				b.WriteByte(ch)
			}
			return strings.ReplaceAll(b.String(), "%%", "%")
		}
		first := rest
		if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
			first = rest[:sp]
		}
		return strings.ReplaceAll(first, "%%", "%")
	}
	return ""
}
