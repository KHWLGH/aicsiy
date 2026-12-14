package platform

import (
	"context"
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

	releaseCheckTimeout     = 8 * time.Second
	assetDownloadTimeout    = 10 * time.Minute
	maxReleaseResponseBytes = 512 * 1024
	maxDownloadAssetBytes   = 128 * 1024 * 1024
)

// UpdateInfo describes the result of a release check against GitHub Releases.
type UpdateInfo struct {
	CurrentVersion  string
	LatestVersion   string
	LatestTag       string
	ReleaseName     string
	ReleaseNotes    string
	PublishedAt     string // YYYY-MM-DD when available
	ReleaseURL      string
	Prerelease      bool
	HasUpdate       bool
	AssetName       string
	AssetURL        string
	AssetSize       int64
	AssetIsPortable bool // true when the matched asset is a direct portable executable replacement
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
	assetName, assetURL, assetSize, isPortable := selectReleaseAsset(payload.Assets, goos, goarch)
	return UpdateInfo{
		CurrentVersion:  cur,
		LatestVersion:   latest,
		LatestTag:       tag,
		ReleaseName:     strings.TrimSpace(payload.Name),
		ReleaseNotes:    notes,
		PublishedAt:     pub,
		ReleaseURL:      releaseURL,
		Prerelease:      payload.Prerelease,
		HasUpdate:       CompareSemver(latest, cur) > 0,
		AssetName:       assetName,
		AssetURL:        assetURL,
		AssetSize:       assetSize,
		AssetIsPortable: isPortable,
	}, nil
}

func selectReleaseAsset(assets []githubReleaseAsset, goos, goarch string) (name, url string, size int64, isPortable bool) {
	bestScore := -1
	for _, a := range assets {
		n := strings.TrimSpace(a.Name)
		u := strings.TrimSpace(a.BrowserDownloadURL)
		if n == "" || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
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
			isArm := strings.Contains(low, "arm64") || strings.Contains(low, "aarch64")
			isAmd := strings.Contains(low, "amd64") || strings.Contains(low, "x64") || strings.Contains(low, "x86_64")
			if goarch == "arm64" && !isArm {
				continue
			}
			if goarch == "amd64" && isArm {
				continue
			}
			isInstaller := strings.Contains(low, "setup") || strings.Contains(low, "installer")
			switch {
			case strings.HasSuffix(low, ".exe") && !isInstaller:
				score = 100
				if isAmd || isArm || low == "aicsiy.exe" {
					score = 120
				}
				portable = true
			case strings.HasSuffix(low, ".msi") || (strings.HasSuffix(low, ".exe") && isInstaller):
				score = 80
			case strings.HasSuffix(low, ".zip") && (strings.Contains(low, "win") || isAmd || isArm):
				score = 60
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

// UpdateDownloadDir returns the local directory used to store downloaded release assets.
func UpdateDownloadDir() string {
	return filepath.Join(AppDataDir(), "updates")
}

// DownloadReleaseAsset streams the matched release asset to UpdateDownloadDir() with live progress callbacks.
func DownloadReleaseAsset(ctx context.Context, info UpdateInfo, currentVersion string, onProgress func(downloaded, total int64)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(info.AssetURL) == "" {
		return "", fmt.Errorf("no downloadable asset URL")
	}
	baseName := sanitizeDownloadFilename(info.AssetName)
	if baseName == "" {
		baseName = "aicsiy-update"
		if runtime.GOOS == "windows" {
			baseName += ".exe"
		}
	}
	dir := UpdateDownloadDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(dir, baseName)
	dlCtx, cancel := context.WithTimeout(ctx, assetDownloadTimeout)
	defer cancel()

	ua := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	if err := httpDownloadFile(dlCtx, info.AssetURL, ua, destPath, info.AssetSize, maxDownloadAssetBytes, onProgress); err != nil {
		return "", err
	}
	return destPath, nil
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
// (portable Windows .exe inside a writable directory).
func CanReplaceSelfExecutable() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || !strings.HasSuffix(strings.ToLower(exe), ".exe") {
		return false
	}
	return isDirWritable(filepath.Dir(exe))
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
// after verifying the PE header, rolling back cleanly if any step fails.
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
	return replaceExecutableAt(curExe, downloadedExePath, true)
}

func replaceExecutableAt(curExe, newExe string, verifyPE bool) error {
	if verifyPE {
		if err := verifyWindowsPEHeader(newExe); err != nil {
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
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return fmt.Errorf("read executable header: %w", err)
	}
	if hdr[0] != 'M' || hdr[1] != 'Z' {
		return fmt.Errorf("downloaded file is not a valid Windows executable")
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

// CleanupStaleOldExecutable removes any leftover *.exe.old backup left from a prior portable self-update.
func CleanupStaleOldExecutable() {
	if runtime.GOOS != "windows" {
		return
	}
	curExe, err := os.Executable()
	if err != nil || curExe == "" {
		return
	}
	_ = os.Remove(curExe + ".old")
}

func normalizeSemverString(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

// CompareSemver compares two semantic version strings (accepting optional "v" prefix and "-prerelease" suffixes).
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
	case aPre == "" && bPre != "":
		return 1
	case aPre != "" && bPre == "":
		return -1
	case aPre < bPre:
		return -1
	case aPre > bPre:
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
