package platform

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// RepoURL is the canonical GitHub repository homepage.
	RepoURL = "https://github.com/KHWLGH/aicsiy"
	// LatestReleaseAPIURL is queried ONLY on explicit user check or opt-in auto check.
	LatestReleaseAPIURL = "https://api.github.com/repos/KHWLGH/aicsiy/releases/latest"
	// ReleasesListAPIURL is queried when the user enables the beta/prerelease channel.
	ReleasesListAPIURL = "https://api.github.com/repos/KHWLGH/aicsiy/releases?per_page=10"
	ReleasesPageURL    = "https://github.com/KHWLGH/aicsiy/releases"

	releaseCheckTimeout      = 8 * time.Second
	assetDownloadTimeout     = 10 * time.Minute
	maxReleaseResponseBytes  = 512 * 1024
	maxChecksumResponseBytes = 64 * 1024
	maxDownloadAssetBytes    = 128 * 1024 * 1024
)

// UpdateInfo describes the result of a release check against GitHub Releases.
type UpdateInfo struct {
	CurrentVersion    string
	LatestVersion     string
	LatestTag         string
	ReleaseName       string
	ReleaseNotes      string
	PublishedAt       string // YYYY-MM-DD when available
	ReleaseURL        string
	Prerelease        bool
	HasUpdate         bool
	AssetName         string
	AssetURL          string
	AssetSize         int64
	AssetIsPortable   bool   // true when the matched asset is a direct portable executable replacement
	ChecksumAssetName string // matched SHA256SUMS.txt or <asset>.sha256 filename
	ChecksumURL       string // verified https:// URL for SHA-256 verification
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubReleasePayload struct {
	TagName     string               `json:"tag_name"`
	HTMLURL     string               `json:"html_url"`
	Name        string               `json:"name"`
	Body        string               `json:"body"`
	Draft       bool                 `json:"draft"`
	Prerelease  bool                 `json:"prerelease"`
	PublishedAt string               `json:"published_at"`
	Assets      []githubReleaseAsset `json:"assets"`
}

// CheckLatestRelease performs a single release check against stable GitHub Releases.
func CheckLatestRelease(ctx context.Context, currentVersion string) (UpdateInfo, error) {
	return CheckForUpdates(ctx, currentVersion, false)
}

// CheckForUpdates queries GitHub Releases (stable only, or including prereleases when enabled).
func CheckForUpdates(ctx context.Context, currentVersion string, includePrereleases bool) (UpdateInfo, error) {
	if includePrereleases {
		return checkReleasesListAt(ctx, ReleasesListAPIURL, currentVersion)
	}
	return checkLatestReleaseAt(ctx, LatestReleaseAPIURL, currentVersion)
}

func checkLatestReleaseAt(ctx context.Context, endpoint, currentVersion string) (UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()

	userAgent := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	statusCode, body, err := httpGetUpdate(reqCtx, endpoint, userAgent, "application/vnd.github+json", maxReleaseResponseBytes)
	if err != nil {
		return UpdateInfo{}, err
	}

	// HTTP 404 on /releases/latest means no formal release has been published yet -> treat cleanly as up to date.
	if statusCode == 404 {
		return upToDateFallbackInfo(currentVersion), nil
	}
	if statusCode != 200 {
		return UpdateInfo{}, fmt.Errorf("HTTP %d", statusCode)
	}

	return parseLatestReleaseJSON(body, currentVersion)
}

func checkReleasesListAt(ctx context.Context, endpoint, currentVersion string) (UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()

	userAgent := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	statusCode, body, err := httpGetUpdate(reqCtx, endpoint, userAgent, "application/vnd.github+json", maxReleaseResponseBytes)
	if err != nil {
		return UpdateInfo{}, err
	}
	if statusCode == 404 {
		return upToDateFallbackInfo(currentVersion), nil
	}
	if statusCode != 200 {
		return UpdateInfo{}, fmt.Errorf("HTTP %d", statusCode)
	}
	return parseReleasesListJSON(body, currentVersion)
}

func upToDateFallbackInfo(currentVersion string) UpdateInfo {
	cur := normalizeSemverString(currentVersion)
	return UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  cur,
		LatestTag:      "v" + cur,
		ReleaseURL:     ReleasesPageURL,
		HasUpdate:      false,
	}
}

func parseLatestReleaseJSON(body []byte, currentVersion string) (UpdateInfo, error) {
	var payload githubReleasePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return UpdateInfo{}, err
	}
	return buildUpdateInfoFromPayload(payload, currentVersion, runtime.GOOS, runtime.GOARCH)
}

func parseReleasesListJSON(body []byte, currentVersion string) (UpdateInfo, error) {
	var payloads []githubReleasePayload
	if err := json.Unmarshal(body, &payloads); err != nil {
		return UpdateInfo{}, err
	}
	var best *githubReleasePayload
	for i := range payloads {
		p := &payloads[i]
		if p.Draft || strings.TrimSpace(p.TagName) == "" {
			continue
		}
		if best == nil || CompareSemver(p.TagName, best.TagName) > 0 {
			best = p
		}
	}
	if best == nil {
		return upToDateFallbackInfo(currentVersion), nil
	}
	return buildUpdateInfoFromPayload(*best, currentVersion, runtime.GOOS, runtime.GOARCH)
}

func buildUpdateInfoFromPayload(payload githubReleasePayload, currentVersion, goos, goarch string) (UpdateInfo, error) {
	tag := strings.TrimSpace(payload.TagName)
	if tag == "" {
		return UpdateInfo{}, fmt.Errorf("missing tag_name in release response")
	}
	cur := normalizeSemverString(currentVersion)
	latest := normalizeSemverString(tag)
	releaseURL := strings.TrimSpace(payload.HTMLURL)
	if !strings.HasPrefix(releaseURL, "https://") {
		releaseURL = ReleasesPageURL
	}
	pub := strings.TrimSpace(payload.PublishedAt)
	if len(pub) >= 10 {
		pub = pub[:10]
	}
	notes := strings.TrimSpace(strings.ReplaceAll(payload.Body, "\r\n", "\n"))
	portableMode := preferPortableReleaseAsset()
	assetName, assetURL, assetSize, isPortable := selectReleaseAssetForMode(payload.Assets, goos, goarch, portableMode)
	checksumName, checksumURL := selectChecksumAsset(payload.Assets, assetName)
	return UpdateInfo{
		CurrentVersion:    cur,
		LatestVersion:     latest,
		LatestTag:         tag,
		ReleaseName:       strings.TrimSpace(payload.Name),
		ReleaseNotes:      notes,
		PublishedAt:       pub,
		ReleaseURL:        releaseURL,
		Prerelease:        payload.Prerelease,
		HasUpdate:         CompareSemver(latest, cur) > 0,
		AssetName:         assetName,
		AssetURL:          assetURL,
		AssetSize:         assetSize,
		AssetIsPortable:   isPortable,
		ChecksumAssetName: checksumName,
		ChecksumURL:       checksumURL,
	}, nil
}

func hasInnoUninstaller(dir string) bool {
	if dir == "" {
		return false
	}
	return isRegularFile(filepath.Join(dir, "unins000.exe")) || isRegularFile(filepath.Join(dir, "unins000.dat"))
}

// preferPortableReleaseAsset reports whether this Windows process should prefer a standalone
// portable executable over the Inno Setup installer (true for portable.txt / standalone portable
// folders; false for Inno Setup installs or non-writable directories).
func preferPortableReleaseAsset() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	if IsPortableMode() {
		return true
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return false
	}
	dir := filepath.Dir(exe)
	if hasInnoUninstaller(dir) {
		return false
	}
	return isDirWritable(dir)
}

func selectReleaseAsset(assets []githubReleaseAsset, goos, goarch string) (name, url string, size int64, isPortable bool) {
	return selectReleaseAssetForMode(assets, goos, goarch, true)
}

func selectReleaseAssetForMode(assets []githubReleaseAsset, goos, goarch string, portableMode bool) (name, url string, size int64, isPortable bool) {
	bestScore := -1
	for _, a := range assets {
		n := strings.TrimSpace(a.Name)
		u := strings.TrimSpace(a.BrowserDownloadURL)
		// Strictly require HTTPS for all release downloads.
		if n == "" || !strings.HasPrefix(u, "https://") {
			continue
		}
		low := strings.ToLower(n)
		if strings.HasSuffix(low, ".sha256") || strings.HasSuffix(low, ".sig") ||
			strings.HasSuffix(low, ".json") || strings.HasSuffix(low, ".delta") ||
			strings.HasSuffix(low, ".txt") || strings.HasSuffix(low, ".md") {
			continue
		}

		score := -1
		portable := false
		switch goos {
		case "windows":
			if strings.Contains(low, "linux") || strings.Contains(low, "darwin") || strings.Contains(low, "macos") {
				continue
			}
			isArm := strings.Contains(low, "arm64") || strings.Contains(low, "aarch64")
			isAmd := strings.Contains(low, "amd64") || strings.Contains(low, "x64") || strings.Contains(low, "x86_64")
			if goarch == "arm64" && !isArm {
				continue
			}
			if goarch == "amd64" && isArm {
				continue
			}
			isInstaller := strings.Contains(low, "setup") || strings.Contains(low, "installer") || strings.HasSuffix(low, ".msi")
			isStandaloneExe := strings.HasSuffix(low, ".exe") && !isInstaller
			isWinZip := strings.HasSuffix(low, ".zip") && (strings.Contains(low, "win") || isAmd || isArm)
			if portableMode {
				switch {
				case isStandaloneExe:
					score = 100
					if isAmd || isArm || low == "aicsiy.exe" {
						score = 120
					}
					portable = true
				case isWinZip:
					score = 90
				case isInstaller:
					score = 60
				}
			} else {
				// Installed app (Inno Setup or read-only directory): prefer the proper installer so
				// Windows Uninstall metadata, notices, and file associations stay synchronized.
				switch {
				case isInstaller:
					score = 120
				case isWinZip:
					score = 80
				case isStandaloneExe:
					score = 60
				}
			}
		case "darwin":
			if !strings.Contains(low, "darwin") && !strings.Contains(low, "mac") && !strings.HasSuffix(low, ".dmg") {
				continue
			}
			if goarch == "arm64" && (strings.Contains(low, "amd64") || strings.Contains(low, "x64")) && !strings.Contains(low, "universal") {
				continue
			}
			if goarch == "amd64" && strings.Contains(low, "arm64") && !strings.Contains(low, "universal") {
				continue
			}
			if strings.HasSuffix(low, ".dmg") {
				score = 100
			} else if strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".tar.gz") {
				score = 80
			}
		default:
			if !strings.Contains(low, "linux") && !strings.HasSuffix(low, ".appimage") {
				continue
			}
			if goarch == "arm64" && !strings.Contains(low, "arm64") && !strings.Contains(low, "aarch64") {
				continue
			}
			if goarch == "amd64" && (strings.Contains(low, "arm64") || strings.Contains(low, "aarch64")) {
				continue
			}
			if strings.HasSuffix(low, ".appimage") {
				score = 100
			} else if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".zip") {
				score = 80
			}
		}

		if score > bestScore {
			bestScore = score
			name = n
			url = u
			size = a.Size
			isPortable = portable
		}
	}
	return name, url, size, isPortable
}

func selectChecksumAsset(assets []githubReleaseAsset, assetName string) (name, url string) {
	if strings.TrimSpace(assetName) == "" {
		return "", ""
	}
	exactWant := strings.ToLower(strings.TrimSpace(assetName)) + ".sha256"
	var fallbackName, fallbackURL string
	for _, a := range assets {
		n := strings.TrimSpace(a.Name)
		u := strings.TrimSpace(a.BrowserDownloadURL)
		if n == "" || !strings.HasPrefix(u, "https://") {
			continue
		}
		low := strings.ToLower(n)
		if low == exactWant {
			return n, u
		}
		if low == "sha256sums.txt" || low == "sha256sums" || low == "checksums.txt" {
			if fallbackURL == "" || low == "sha256sums.txt" {
				fallbackName = n
				fallbackURL = u
			}
		}
	}
	return fallbackName, fallbackURL
}

// UpdateDownloadDir returns the local directory used to store downloaded release assets.
func UpdateDownloadDir() string {
	return filepath.Join(AppDataDir(), "updates")
}

// DownloadReleaseAsset streams the matched release asset to UpdateDownloadDir() with live progress callbacks,
// enforcing HTTPS, download completeness, and SHA-256 verification against SHA256SUMS.txt / *.sha256 when published.
func DownloadReleaseAsset(ctx context.Context, info UpdateInfo, currentVersion string, onProgress func(downloaded, total int64)) (string, error) {
	return downloadReleaseAssetToDir(ctx, UpdateDownloadDir(), info, currentVersion, false, onProgress)
}

func downloadReleaseAssetToDir(ctx context.Context, dir string, info UpdateInfo, currentVersion string, allowInsecureTestHTTP bool, onProgress func(downloaded, total int64)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	assetURL := strings.TrimSpace(info.AssetURL)
	if assetURL == "" {
		return "", fmt.Errorf("no downloadable asset URL")
	}
	if !allowInsecureTestHTTP && !strings.HasPrefix(assetURL, "https://") {
		return "", fmt.Errorf("refusing non-HTTPS release asset URL")
	}
	checksumURL := strings.TrimSpace(info.ChecksumURL)
	if checksumURL != "" && !allowInsecureTestHTTP && !strings.HasPrefix(checksumURL, "https://") {
		return "", fmt.Errorf("refusing non-HTTPS checksum URL")
	}
	baseName := sanitizeDownloadFilename(info.AssetName)
	if baseName == "" {
		baseName = "aicsiy-update"
		if runtime.GOOS == "windows" {
			baseName += ".exe"
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(dir, baseName)
	stageFile, err := os.CreateTemp(dir, ".aicsiy-stage-*")
	if err != nil {
		return "", err
	}
	stagePath := stageFile.Name()
	_ = stageFile.Close()
	defer func() { _ = os.Remove(stagePath) }()

	dlCtx, cancel := context.WithTimeout(ctx, assetDownloadTimeout)
	defer cancel()

	ua := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	if err := httpDownloadFile(dlCtx, assetURL, ua, stagePath, info.AssetSize, maxDownloadAssetBytes, onProgress); err != nil {
		return "", err
	}

	if checksumURL != "" {
		sumCtx, sumCancel := context.WithTimeout(dlCtx, releaseCheckTimeout)
		status, sumBody, sumErr := httpGetUpdate(sumCtx, checksumURL, ua, "text/plain", maxChecksumResponseBytes)
		sumCancel()
		if sumErr != nil {
			return "", fmt.Errorf("fetch SHA-256 checksums: %w", sumErr)
		}
		if status != 200 {
			return "", fmt.Errorf("fetch SHA-256 checksums: HTTP %d", status)
		}
		expectedHex, ok := parseSHA256Checksum(sumBody, info.AssetName)
		if !ok {
			return "", fmt.Errorf("SHA-256 checksum entry missing for %s", info.AssetName)
		}
		if err := verifyFileSHA256(stagePath, expectedHex); err != nil {
			return "", err
		}
	}

	_ = os.Remove(destPath)
	if err := os.Rename(stagePath, destPath); err != nil {
		return "", err
	}
	return destPath, nil
}

func parseSHA256Checksum(body []byte, assetName string) (string, bool) {
	want := strings.ToLower(strings.TrimSpace(filepath.Base(strings.ReplaceAll(assetName, "\\", "/"))))
	var singleHash string
	var validLines int
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || !isValidSHA256Hex(fields[0]) {
			continue
		}
		validLines++
		hash := strings.ToLower(fields[0])
		if len(fields) == 1 {
			singleHash = hash
			continue
		}
		fileToken := strings.TrimSpace(strings.TrimPrefix(line[len(fields[0]):], " "))
		fileToken = strings.TrimPrefix(fileToken, "*")
		fileBase := strings.ToLower(filepath.Base(strings.ReplaceAll(fileToken, "\\", "/")))
		if want != "" && fileBase == want {
			return hash, true
		}
	}
	if validLines == 1 && singleHash != "" {
		return singleHash, true
	}
	return "", false
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func verifyFileSHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash downloaded file: %w", err)
	}
	gotHex := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotHex, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("SHA-256 mismatch (got %s, want %s)", gotHex[:12], strings.ToLower(strings.TrimSpace(expectedHex))[:12])
	}
	return nil
}

func sanitizeDownloadFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "" || name == "." || name == ".." {
		return ""
	}
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), ".")
}

// CanReplaceSelfExecutable reports whether the current running binary can be safely replaced in place
// (standalone/portable Windows .exe inside a writable directory without an Inno Setup uninstaller).
func CanReplaceSelfExecutable() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		return false
	}
	dir := filepath.Dir(exe)
	if hasInnoUninstaller(dir) {
		return false
	}
	return isDirWritable(dir)
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".aicsiy-upd-probe-*")
	if err != nil {
		return false
	}
	p := f.Name()
	_ = f.Close()
	_ = os.Remove(p)
	return true
}

// ReplaceSelfExecutable atomically swaps the running Windows portable executable with downloadedExePath
// after verifying the PE header & CPU architecture, rolling back cleanly if any step fails.
func ReplaceSelfExecutable(downloadedExePath string) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("in-place portable replacement is only supported on Windows")
	}
	curExe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, rerr := filepath.EvalSymlinks(curExe); rerr == nil && resolved != "" {
		curExe = resolved
	}
	if hasInnoUninstaller(filepath.Dir(curExe)) {
		return fmt.Errorf("cannot replace an Inno Setup installation in place; run the installer instead")
	}
	return replaceExecutableAt(curExe, downloadedExePath, true)
}

func replaceExecutableAt(curExe, newExe string, verifyPE bool) error {
	if verifyPE {
		if err := verifyWindowsPEHeaderForArch(newExe, runtime.GOARCH); err != nil {
			return err
		}
	}
	oldPath := curExe + ".old"
	_ = os.Remove(oldPath)

	if err := os.Rename(curExe, oldPath); err != nil {
		return fmt.Errorf("backup running executable: %w", err)
	}
	if err := moveOrCopyFile(newExe, curExe); err != nil {
		_ = os.Rename(oldPath, curExe)
		return fmt.Errorf("install new executable: %w", err)
	}
	return nil
}

func verifyWindowsPEHeader(path string) error {
	return verifyWindowsPEHeaderForArch(path, runtime.GOARCH)
}

func verifyWindowsPEHeaderForArch(path, goarch string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() < 1024 {
		return fmt.Errorf("downloaded file too small (%d bytes)", st.Size())
	}
	var dos [0x40]byte
	if _, err := io.ReadFull(f, dos[:]); err != nil {
		return fmt.Errorf("read executable header: %w", err)
	}
	if dos[0] != 'M' || dos[1] != 'Z' {
		return fmt.Errorf("downloaded file is not a valid Windows executable")
	}
	peOff := int64(binary.LittleEndian.Uint32(dos[0x3C:0x40]))
	if peOff < 0x40 || peOff+6 > st.Size() {
		return fmt.Errorf("invalid PE header offset (%d)", peOff)
	}
	var peHdr [6]byte
	if _, err := f.ReadAt(peHdr[:], peOff); err != nil {
		return fmt.Errorf("read PE signature: %w", err)
	}
	if peHdr[0] != 'P' || peHdr[1] != 'E' || peHdr[2] != 0 || peHdr[3] != 0 {
		return fmt.Errorf("missing PE signature in downloaded executable")
	}
	machine := binary.LittleEndian.Uint16(peHdr[4:6])
	var wantMachine uint16
	switch goarch {
	case "amd64":
		wantMachine = 0x8664
	case "arm64":
		wantMachine = 0xAA64
	}
	if wantMachine != 0 && machine != wantMachine {
		return fmt.Errorf("downloaded executable architecture mismatch (got 0x%04x, want 0x%04x for %s)", machine, wantMachine, goarch)
	}
	return nil
}

func moveOrCopyFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	_ = os.Remove(src)
	return nil
}

// CleanupStaleOldExecutable removes any leftover *.exe.old backup left from a prior portable self-update,
// retrying briefly in case the exiting previous process has not yet released its image handle.
func CleanupStaleOldExecutable() {
	if runtime.GOOS != "windows" {
		return
	}
	curExe, err := os.Executable()
	if err != nil || curExe == "" {
		return
	}
	if resolved, rerr := filepath.EvalSymlinks(curExe); rerr == nil && resolved != "" {
		curExe = resolved
	}
	cleanupStaleFileWithRetry(curExe+".old", []time.Duration{
		0,
		150 * time.Millisecond,
		250 * time.Millisecond,
		400 * time.Millisecond,
		600 * time.Millisecond,
		800 * time.Millisecond,
		1 * time.Second,
		1 * time.Second,
	})
}

func cleanupStaleFileWithRetry(path string, delays []time.Duration) bool {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return true
	}
	for _, d := range delays {
		if d > 0 {
			time.Sleep(d)
		}
		err := os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// CleanupStaleUpdateDownloads prunes stale temporary transfer files (>1h) and expired downloaded
// update packages (>maxAge) from UpdateDownloadDir().
func CleanupStaleUpdateDownloads(maxAge time.Duration) {
	cleanupStaleUpdateDir(UpdateDownloadDir(), maxAge, time.Hour, time.Now())
}

func cleanupStaleUpdateDir(dir string, maxAge, tempMaxAge time.Duration, now time.Time) {
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		age := now.Sub(info.ModTime())
		name := e.Name()
		isTemp := strings.HasPrefix(name, ".aicsiy-dl-") || strings.HasPrefix(name, ".aicsiy-stage-") || strings.HasSuffix(name, ".part")
		if isTemp {
			if tempMaxAge > 0 && age >= tempMaxAge {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		if maxAge > 0 && age >= maxAge {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func normalizeSemverString(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

// CompareSemver compares two semantic version strings per SemVer 2.0.0
// (accepting optional "v" prefix and dot-separated "-prerelease" identifiers).
// Returns -1 if a < b, 0 if a == b, and +1 if a > b.
func CompareSemver(a, b string) int {
	aCore, aPre := splitSemver(normalizeSemverString(a))
	bCore, bPre := splitSemver(normalizeSemverString(b))

	for i := 0; i < 3; i++ {
		if aCore[i] < bCore[i] {
			return -1
		}
		if aCore[i] > bCore[i] {
			return 1
		}
	}
	// Release > prerelease when major.minor.patch match (e.g. 1.0.0 > 1.0.0-rc.1)
	switch {
	case aPre == "" && bPre == "":
		return 0
	case aPre == "":
		return 1
	case bPre == "":
		return -1
	default:
		return compareSemverPrerelease(aPre, bPre)
	}
}

func compareSemverPrerelease(aPre, bPre string) int {
	aParts := strings.Split(aPre, ".")
	bParts := strings.Split(bPre, ".")
	n := min(len(aParts), len(bParts))
	for i := 0; i < n; i++ {
		ap, bp := aParts[i], bParts[i]
		if ap == bp {
			continue
		}
		aNum := isASCIIDigits(ap)
		bNum := isASCIIDigits(bp)
		switch {
		case aNum && bNum:
			if cmp := compareUnsignedDecimal(ap, bp); cmp != 0 {
				return cmp
			}
		case aNum && !bNum:
			return -1 // SemVer 2.0.0: numeric identifiers have lower precedence than non-numeric
		case !aNum && bNum:
			return 1
		case ap < bp:
			return -1
		default:
			return 1
		}
	}
	switch {
	case len(aParts) < len(bParts):
		return -1
	case len(aParts) > len(bParts):
		return 1
	default:
		return 0
	}
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func compareUnsignedDecimal(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func splitSemver(v string) (core [3]int, pre string) {
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		pre = v[idx+1:]
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err == nil && n >= 0 {
			core[i] = n
		}
	}
	return core, pre
}
