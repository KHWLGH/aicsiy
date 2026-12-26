package platform

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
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

// UpdateInfo describes the result of a release check against official GitHub Releases.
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
	AssetIsPortable   bool   // true when the matched asset supports in-place portable update (.zip or standalone .exe)
	AssetSHA256       string // optional 64-hex SHA-256 digest directly from GitHub Release asset metadata
	TrustedDigest     bool   // true when AssetSHA256 came directly from official api.github.com
	ChecksumAssetName string // matched SHA256SUMS.txt or <asset>.sha256 filename
	ChecksumURL       string // verified https:// URL for SHA-256 verification
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest,omitempty"`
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
	assetSHA256 := selectAssetDigest(payload.Assets, assetName)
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
		AssetSHA256:       assetSHA256,
		TrustedDigest:     assetSHA256 != "",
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
				case isWinZip:
					// Prefer portable ZIP so aicsiy.exe and companion DLLs (aicsiy-raw.dll, aicsiy-thumb.dll)
					// update atomically together on both Windows amd64 and arm64.
					score = 130
					portable = true
				case isStandaloneExe:
					score = 100
					if isAmd || isArm || low == "aicsiy.exe" {
						score = 120
					}
					portable = true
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
			if strings.Contains(low, "windows") || strings.Contains(low, "linux") {
				continue
			}
			if !strings.Contains(low, "darwin") && !strings.Contains(low, "mac") && !strings.HasSuffix(low, ".dmg") {
				continue
			}
			isUni := strings.Contains(low, "universal")
			isArm := strings.Contains(low, "arm64") || strings.Contains(low, "aarch64")
			isAmd := strings.Contains(low, "amd64") || strings.Contains(low, "x64") || strings.Contains(low, "x86_64")
			if goarch == "arm64" && isAmd && !isUni {
				continue
			}
			if goarch == "amd64" && isArm && !isUni {
				continue
			}
			if strings.HasSuffix(low, ".dmg") {
				score = 100
				if (goarch == "arm64" && isArm) || (goarch == "amd64" && isAmd) {
					score = 110
				}
			} else if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".zip") {
				score = 80
				if (goarch == "arm64" && isArm) || (goarch == "amd64" && isAmd) {
					score = 90
				}
			}
		default:
			if strings.Contains(low, "windows") || strings.Contains(low, "darwin") || strings.Contains(low, "macos") {
				continue
			}
			if !strings.Contains(low, "linux") && !strings.HasSuffix(low, ".appimage") {
				continue
			}
			isArm := strings.Contains(low, "arm64") || strings.Contains(low, "aarch64")
			if goarch == "arm64" && !isArm {
				continue
			}
			if goarch == "amd64" && isArm {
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

func parseGitHubAssetDigest(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 7 && strings.EqualFold(s[:7], "sha256:") {
		h := strings.TrimSpace(s[7:])
		if isValidSHA256Hex(h) {
			return strings.ToLower(h)
		}
	}
	return ""
}

func selectAssetDigest(assets []githubReleaseAsset, assetName string) string {
	want := strings.TrimSpace(assetName)
	if want == "" {
		return ""
	}
	for _, a := range assets {
		if strings.EqualFold(strings.TrimSpace(a.Name), want) {
			if h := parseGitHubAssetDigest(a.Digest); h != "" {
				return h
			}
		}
	}
	return ""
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

type downloadResumeState struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	TotalSize    int64  `json:"total_size,omitempty"`
}

func downloadPartPath(destPath string) string {
	return destPath + ".part"
}

func downloadResumeMetaPath(destPath string) string {
	return destPath + ".resume.json"
}

func readDownloadResumeState(destPath string) (downloadResumeState, bool) {
	raw, err := os.ReadFile(downloadResumeMetaPath(destPath))
	if err != nil || len(raw) == 0 {
		return downloadResumeState{}, false
	}
	var st downloadResumeState
	if err := json.Unmarshal(raw, &st); err != nil || st.URL == "" {
		return downloadResumeState{}, false
	}
	return st, true
}

func writeDownloadResumeState(destPath string, st downloadResumeState) {
	if st.URL == "" {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.WriteFile(downloadResumeMetaPath(destPath), raw, 0o600)
}

func clearDownloadResumeArtifacts(destPath string) {
	_ = os.Remove(downloadPartPath(destPath))
	_ = os.Remove(downloadResumeMetaPath(destPath))
}

func parseContentRangeHeader(hdr string) (start, end, total int64, ok bool) {
	// Expected format: "bytes <start>-<end>/<total>" (or "bytes <start>-<end>/*")
	s := strings.TrimSpace(hdr)
	if len(s) < 6 || !strings.EqualFold(s[:6], "bytes ") {
		return 0, 0, 0, false
	}
	rest := strings.TrimSpace(s[6:])
	rangePart, totalPart, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	startStr, endStr, found := strings.Cut(strings.TrimSpace(rangePart), "-")
	if !found {
		return 0, 0, 0, false
	}
	st, err1 := strconv.ParseInt(strings.TrimSpace(startStr), 10, 64)
	en, err2 := strconv.ParseInt(strings.TrimSpace(endStr), 10, 64)
	if err1 != nil || err2 != nil || st < 0 || en < st {
		return 0, 0, 0, false
	}
	totalPart = strings.TrimSpace(totalPart)
	if totalPart == "*" {
		return st, en, 0, true
	}
	tot, err3 := strconv.ParseInt(totalPart, 10, 64)
	if err3 != nil || tot <= en {
		return 0, 0, 0, false
	}
	return st, en, tot, true
}

// UpdateDownloadDir returns the local directory used to store downloaded release assets.
func UpdateDownloadDir() string {
	return filepath.Join(AppDataDir(), "updates")
}

// DownloadReleaseAsset streams the matched release asset directly from official GitHub Releases
// over HTTPS into UpdateDownloadDir() with live progress callbacks, HTTP Range resume, and
// mandatory fail-closed SHA-256 verification against the official API digest or SHA256SUMS.txt.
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
	expectedHex := strings.TrimSpace(info.AssetSHA256)
	// Hard fail-closed integrity gate: refuse to download/stage if no SHA-256 source exists.
	if !isValidSHA256Hex(expectedHex) && checksumURL == "" {
		return "", fmt.Errorf("refusing unverified update: release provides neither SHA-256 digest nor checksums file")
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
	// Deterministic stage path enables HTTP Range resume across retries while keeping final
	// destPath untouched until SHA-256 verification succeeds.
	stagePath := filepath.Join(dir, ".aicsiy-stage-"+baseName)
	defer func() { _ = os.Remove(stagePath) }()

	dlCtx, cancel := context.WithTimeout(ctx, assetDownloadTimeout)
	defer cancel()

	ua := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	if err := httpDownloadFile(dlCtx, assetURL, ua, stagePath, info.AssetSize, maxDownloadAssetBytes, onProgress); err != nil {
		return "", err
	}

	// Mandatory fail-closed SHA-256 verification directly from official GitHub Releases:
	// prefer official api.github.com asset digest, otherwise fetch official SHA256SUMS.txt.
	if isValidSHA256Hex(expectedHex) {
		if err := verifyFileSHA256(stagePath, expectedHex); err != nil {
			clearDownloadResumeArtifacts(stagePath)
			return "", err
		}
	} else if checksumURL != "" {
		sumCtx, sumCancel := context.WithTimeout(dlCtx, releaseCheckTimeout)
		status, sumBody, err := httpGetUpdate(sumCtx, checksumURL, ua, "text/plain", maxChecksumResponseBytes)
		sumCancel()
		if err != nil {
			return "", fmt.Errorf("fetch SHA-256 checksums: %w", err)
		}
		if status != 200 {
			return "", fmt.Errorf("fetch SHA-256 checksums: HTTP %d", status)
		}
		gotHex, ok := parseSHA256Checksum(sumBody, info.AssetName)
		if !ok {
			return "", fmt.Errorf("SHA-256 checksum entry missing for %s", info.AssetName)
		}
		if err := verifyFileSHA256(stagePath, gotHex); err != nil {
			clearDownloadResumeArtifacts(stagePath)
			return "", err
		}
	} else {
		clearDownloadResumeArtifacts(stagePath)
		return "", fmt.Errorf("refusing unverified update: no valid SHA-256 checksum available")
	}

	_ = os.Remove(destPath)
	if err := os.Rename(stagePath, destPath); err != nil {
		return "", err
	}
	clearDownloadResumeArtifacts(stagePath)
	pruneOtherUpdatePackages(dir, baseName)
	writeUpdateDownloadState(dir, updateDownloadState{
		FileName:      baseName,
		TargetVersion: normalizeSemverString(info.LatestVersion),
	})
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

// ReplaceSelfExecutable atomically swaps the running Windows portable executable (and companion
// DLLs when downloadedPath is a portable .zip) after verifying PE headers & CPU architecture,
// then runs a post-update --health-check probe and automatically rolls back on failure.
func ReplaceSelfExecutable(downloadedPath string) error {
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
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(downloadedPath)), ".zip") {
		if err := replacePortableZipAt(curExe, downloadedPath, true, defaultHealthCheck); err != nil {
			return err
		}
	} else {
		if err := replaceExecutableWithHealthAt(curExe, downloadedPath, true, defaultHealthCheck); err != nil {
			return err
		}
	}
	cleanupAfterPortableReplace(downloadedPath)
	return nil
}

func defaultHealthCheck(exePath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exePath, "--health-check")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("post-update health check failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func replaceExecutableAt(curExe, newExe string, verifyPE bool) error {
	return replaceExecutableWithHealthAt(curExe, newExe, verifyPE, nil)
}

func replaceExecutableWithHealthAt(curExe, newExe string, verifyPE bool, healthCheck func(exePath string) error) error {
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
	if healthCheck != nil {
		if herr := healthCheck(curExe); herr != nil {
			// Automatic rollback: remove unhealthy binary and restore backed-up executable.
			_ = os.Remove(curExe)
			_ = os.Rename(oldPath, curExe)
			return fmt.Errorf("rolled back portable update: %w", herr)
		}
	}
	return nil
}

var portableCompanionDLLNames = []string{"aicsiy-raw.dll", "aicsiy-thumb.dll"}

// replacePortableZipAt extracts aicsiy.exe and any companion DLLs (aicsiy-raw.dll, aicsiy-thumb.dll)
// from zipPath, verifies every PE binary's architecture, atomically swaps all files with *.old backups,
// and rolls back the entire set if installation or the optional healthCheck fails.
func replacePortableZipAt(curExe, zipPath string, verifyPE bool, healthCheck func(exePath string) error) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open portable update zip: %w", err)
	}
	defer zr.Close()

	exeDir := filepath.Dir(curExe)
	stageDir, err := os.MkdirTemp(exeDir, ".aicsiy-zip-stage-*")
	if err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	type stagedPair struct {
		staged string
		target string
	}
	allowedDLL := make(map[string]string, len(portableCompanionDLLNames))
	for _, dll := range portableCompanionDLLNames {
		allowedDLL[strings.ToLower(dll)] = dll
	}
	var pairs []stagedPair
	hasExe := false

	extractFile := func(zf *zip.File, dst string, maxBytes int64) error {
		if zf.UncompressedSize64 > uint64(maxBytes) {
			return fmt.Errorf("zip entry %s exceeds limit", zf.Name)
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, maxBytes+1))
		closeErr := out.Close()
		if cerr != nil {
			_ = os.Remove(dst)
			return cerr
		}
		if closeErr != nil {
			_ = os.Remove(dst)
			return closeErr
		}
		if n > maxBytes {
			_ = os.Remove(dst)
			return fmt.Errorf("zip entry %s exceeds limit", zf.Name)
		}
		return nil
	}

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.Contains(clean, "..") || strings.HasPrefix(clean, "/") {
			continue
		}
		base := strings.ToLower(filepath.Base(clean))
		if base == "aicsiy.exe" && !hasExe {
			staged := filepath.Join(stageDir, "aicsiy.exe")
			if err := extractFile(f, staged, maxDownloadAssetBytes); err != nil {
				return err
			}
			if verifyPE {
				if err := verifyWindowsPEHeaderForArch(staged, runtime.GOARCH); err != nil {
					return fmt.Errorf("verify aicsiy.exe: %w", err)
				}
			}
			pairs = append(pairs, stagedPair{staged: staged, target: curExe})
			hasExe = true
		} else if canonDLL, ok := allowedDLL[base]; ok {
			delete(allowedDLL, base)
			staged := filepath.Join(stageDir, canonDLL)
			if err := extractFile(f, staged, 32<<20); err != nil {
				return err
			}
			if verifyPE {
				if err := verifyWindowsPEHeaderForArch(staged, runtime.GOARCH); err != nil {
					return fmt.Errorf("verify %s: %w", canonDLL, err)
				}
			}
			pairs = append(pairs, stagedPair{staged: staged, target: filepath.Join(exeDir, canonDLL)})
		}
	}
	if !hasExe {
		return fmt.Errorf("portable update zip does not contain aicsiy.exe")
	}

	type swappedItem struct {
		target    string
		backup    string
		hadBackup bool
	}
	var swapped []swappedItem
	rollbackAll := func() {
		for i := len(swapped) - 1; i >= 0; i-- {
			it := swapped[i]
			_ = os.Remove(it.target)
			if it.hadBackup {
				_ = os.Rename(it.backup, it.target)
			}
		}
	}

	for _, p := range pairs {
		backup := p.target + ".old"
		_ = os.Remove(backup)
		hadBackup := false
		if _, err := os.Stat(p.target); err == nil {
			if err := os.Rename(p.target, backup); err != nil {
				rollbackAll()
				return fmt.Errorf("backup %s: %w", filepath.Base(p.target), err)
			}
			hadBackup = true
		}
		if err := moveOrCopyFile(p.staged, p.target); err != nil {
			if hadBackup {
				_ = os.Rename(backup, p.target)
			}
			rollbackAll()
			return fmt.Errorf("install %s: %w", filepath.Base(p.target), err)
		}
		swapped = append(swapped, swappedItem{target: p.target, backup: backup, hadBackup: hadBackup})
	}

	if healthCheck != nil {
		if herr := healthCheck(curExe); herr != nil {
			rollbackAll()
			return fmt.Errorf("rolled back portable zip update: %w", herr)
		}
	}
	_ = os.Remove(zipPath)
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

// CleanupStaleOldExecutable removes any leftover *.exe.old and companion *.dll.old backups left
// from a prior portable self-update, retrying briefly while the exiting previous process releases handles.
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
	delays := []time.Duration{
		0,
		150 * time.Millisecond,
		250 * time.Millisecond,
		400 * time.Millisecond,
		600 * time.Millisecond,
		800 * time.Millisecond,
		1 * time.Second,
		1 * time.Second,
	}
	cleanupStaleFileWithRetry(curExe+".old", delays)
	dir := filepath.Dir(curExe)
	for _, dll := range portableCompanionDLLNames {
		cleanupStaleFileWithRetry(filepath.Join(dir, dll+".old"), delays)
	}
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

const updateStateFilename = ".aicsiy-update-state.json"

type updateDownloadState struct {
	FileName      string `json:"file_name"`
	TargetVersion string `json:"target_version,omitempty"`
	LaunchedAt    int64  `json:"launched_at,omitempty"`
}

var updateCleanupRetryDelays = []time.Duration{
	0,
	200 * time.Millisecond,
	300 * time.Millisecond,
	500 * time.Millisecond,
	800 * time.Millisecond,
	1 * time.Second,
	1500 * time.Millisecond,
	2 * time.Second,
	2 * time.Second,
	3 * time.Second,
	4 * time.Second,
}

// IsInstallerPackage reports whether path refers to a Windows installer package
// (such as Inno Setup *-setup.exe, *installer*.exe, or *.msi) that overwrites the
// installed application and therefore requires running instances to close cleanly.
func IsInstallerPackage(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(strings.ReplaceAll(path, "\\", "/"))))
	if base == "" {
		return false
	}
	if strings.HasSuffix(base, ".msi") {
		return true
	}
	return strings.HasSuffix(base, ".exe") && (strings.Contains(base, "setup") || strings.Contains(base, "installer"))
}

// MarkUpdatePackageLaunched records that a downloaded update package inside UpdateDownloadDir()
// was launched so subsequent startups can remove it even if its filename does not embed a version.
func MarkUpdatePackageLaunched(path, targetVersion string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return
	}
	absDir, err := filepath.Abs(UpdateDownloadDir())
	if err != nil {
		return
	}
	if !sameCleanPath(filepath.Dir(absPath), absDir) {
		return
	}
	markUpdatePackageLaunchedInDir(absDir, filepath.Base(absPath), targetVersion, time.Now())
}

func markUpdatePackageLaunchedInDir(dir, fileName, targetVersion string, now time.Time) {
	if dir == "" || fileName == "" {
		return
	}
	st, ok := readUpdateDownloadState(dir)
	ver := normalizeSemverString(targetVersion)
	if ver == "" && ok && sameFilename(st.FileName, fileName) {
		ver = normalizeSemverString(st.TargetVersion)
	}
	writeUpdateDownloadState(dir, updateDownloadState{
		FileName:      fileName,
		TargetVersion: ver,
		LaunchedAt:    now.Unix(),
	})
}

func readUpdateDownloadState(dir string) (updateDownloadState, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, updateStateFilename))
	if err != nil || len(raw) == 0 {
		return updateDownloadState{}, false
	}
	var st updateDownloadState
	if err := json.Unmarshal(raw, &st); err != nil {
		return updateDownloadState{}, false
	}
	return st, true
}

func writeUpdateDownloadState(dir string, st updateDownloadState) {
	if dir == "" || st.FileName == "" {
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, updateStateFilename), raw, 0o644)
}

func isUpdateTempName(name string) bool {
	return strings.HasPrefix(name, ".aicsiy-dl-") ||
		strings.HasPrefix(name, ".aicsiy-stage-") ||
		strings.HasSuffix(name, ".part") ||
		strings.HasSuffix(name, ".resume.json")
}

func pruneOtherUpdatePackages(dir, keepName string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == updateStateFilename || isUpdateTempName(name) || sameFilename(name, keepName) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func cleanupAfterPortableReplace(downloadedExePath string) {
	downloadedExePath = strings.TrimSpace(downloadedExePath)
	if downloadedExePath == "" {
		return
	}
	absPath, err := filepath.Abs(downloadedExePath)
	if err != nil {
		return
	}
	absDir, err := filepath.Abs(UpdateDownloadDir())
	if err != nil {
		return
	}
	if !sameCleanPath(filepath.Dir(absPath), absDir) {
		return
	}
	if st, ok := readUpdateDownloadState(absDir); !ok || sameFilename(st.FileName, filepath.Base(absPath)) {
		_ = os.Remove(filepath.Join(absDir, updateStateFilename))
	}
	removeDirIfEmpty(absDir)
}

// CleanupUpdateDownloads removes stale temporary transfer files (>1h), downloaded update
// packages whose version is already installed (<= currentVersion, retrying briefly while an
// exiting installer releases its file handle), expired packages (>maxAge), and an empty updates dir.
func CleanupUpdateDownloads(currentVersion string, maxAge time.Duration) {
	cleanupUpdateDir(UpdateDownloadDir(), currentVersion, maxAge, time.Hour, time.Now(), updateCleanupRetryDelays)
}

// CleanupStaleUpdateDownloads prunes stale temporary transfer files (>1h) and expired downloaded
// update packages (>maxAge) from UpdateDownloadDir().
func CleanupStaleUpdateDownloads(maxAge time.Duration) {
	cleanupUpdateDir(UpdateDownloadDir(), "", maxAge, time.Hour, time.Now(), updateCleanupRetryDelays)
}

func cleanupStaleUpdateDir(dir string, maxAge, tempMaxAge time.Duration, now time.Time) {
	cleanupUpdateDir(dir, "", maxAge, tempMaxAge, now, []time.Duration{0})
}

func cleanupUpdateDir(dir, currentVersion string, maxAge, tempMaxAge time.Duration, now time.Time, retryDelays []time.Duration) {
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	if len(retryDelays) == 0 {
		retryDelays = []time.Duration{0}
	}
	curVer := normalizeSemverString(currentVersion)
	hasCurVer := isValidCoreSemver(curVer)
	st, hasState := readUpdateDownloadState(dir)
	stateEntryPresent := false
	var stateAge time.Duration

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
		if name == updateStateFilename {
			stateEntryPresent = true
			stateAge = age
			continue
		}
		if isUpdateTempName(name) {
			if tempMaxAge > 0 && age >= tempMaxAge {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		shouldRemove := false
		if hasCurVer {
			if pkgVer, ok := parseUpdatePackageVersion(name); ok && CompareSemver(pkgVer, curVer) <= 0 {
				shouldRemove = true
			} else if hasState && sameFilename(name, st.FileName) && isValidCoreSemver(st.TargetVersion) && CompareSemver(st.TargetVersion, curVer) <= 0 {
				shouldRemove = true
			}
		}
		if !shouldRemove && maxAge > 0 && age >= maxAge {
			shouldRemove = true
		}
		if shouldRemove {
			cleanupStaleFileWithRetry(filepath.Join(dir, name), retryDelays)
		}
	}

	if stateEntryPresent {
		removeState := !hasState || st.FileName == ""
		if !removeState {
			if _, statErr := os.Stat(filepath.Join(dir, st.FileName)); os.IsNotExist(statErr) {
				removeState = true
			}
		}
		if !removeState && hasCurVer && isValidCoreSemver(st.TargetVersion) && CompareSemver(st.TargetVersion, curVer) <= 0 {
			removeState = true
		}
		if !removeState && maxAge > 0 && stateAge >= maxAge {
			removeState = true
		}
		if removeState {
			_ = os.Remove(filepath.Join(dir, updateStateFilename))
		}
	}

	removeDirIfEmpty(dir)
}

func removeDirIfEmpty(dir string) {
	entries, err := os.ReadDir(dir)
	if err == nil && len(entries) == 0 {
		_ = os.Remove(dir)
	}
}

func sameCleanPath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func sameFilename(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isValidCoreSemver(v string) bool {
	v = normalizeSemverString(v)
	if v == "" {
		return false
	}
	core, _ := splitSemverCoreAndTail(v)
	return core != ""
}

func splitSemverCoreAndTail(s string) (core, tail string) {
	pos := 0
	for part := 0; part < 3; part++ {
		if part > 0 {
			if pos >= len(s) || s[pos] != '.' {
				return "", ""
			}
			pos++
		}
		start := pos
		for pos < len(s) && s[pos] >= '0' && s[pos] <= '9' {
			pos++
		}
		if pos == start {
			return "", ""
		}
	}
	if pos < len(s) && s[pos] != '-' && s[pos] != '+' {
		return "", ""
	}
	return s[:pos], s[pos:]
}

func stripUpdateAssetExt(name string) string {
	low := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tar.bz2", ".tar.zst", ".exe", ".msi", ".zip", ".dmg", ".appimage", ".pkg", ".deb", ".rpm"} {
		if strings.HasSuffix(low, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

func isUpdateAssetPlatformToken(tok string) bool {
	switch strings.ToLower(tok) {
	case "windows", "win", "win64", "win32",
		"darwin", "macos", "mac", "osx",
		"linux",
		"amd64", "arm64", "aarch64", "x64", "x86_64", "386", "universal",
		"setup", "installer", "portable", "update":
		return true
	default:
		return false
	}
}

func isValidPrereleaseToken(tok string) bool {
	if tok == "" {
		return false
	}
	for i := 0; i < len(tok); i++ {
		c := tok[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '.') {
			return false
		}
	}
	return !strings.HasPrefix(tok, ".") && !strings.HasSuffix(tok, ".") && !strings.Contains(tok, "..")
}

// parseUpdatePackageVersion extracts a semantic version (including optional prerelease labels)
// from a release package filename such as "aicsiy-v1.1.2-windows-amd64-setup.exe" or
// "aicsiy-v1.2.0-beta.2-windows-amd64-portable.zip".
func parseUpdatePackageVersion(filename string) (string, bool) {
	base := strings.TrimSpace(filepath.Base(strings.ReplaceAll(filename, "\\", "/")))
	if base == "" {
		return "", false
	}
	stem := stripUpdateAssetExt(base)
	for i := 0; i < len(stem); i++ {
		if stem[i] != 'v' && stem[i] != 'V' {
			continue
		}
		if i > 0 && stem[i-1] != '-' && stem[i-1] != '_' {
			continue
		}
		core, tail := splitSemverCoreAndTail(stem[i+1:])
		if core == "" {
			continue
		}
		if tail == "" {
			return core, true
		}
		if !strings.HasPrefix(tail, "-") {
			return core, true
		}
		parts := strings.Split(tail[1:], "-")
		var pre []string
		for _, tok := range parts {
			if tok == "" || isUpdateAssetPlatformToken(tok) || !isValidPrereleaseToken(tok) {
				break
			}
			pre = append(pre, tok)
		}
		if len(pre) > 0 {
			return core + "-" + strings.Join(pre, "-"), true
		}
		return core, true
	}
	return "", false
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
