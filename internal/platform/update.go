package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// LatestReleaseAPIURL is queried ONLY when the user explicitly clicks "Check for Updates"
	// in Settings -> About. aicsiy never performs automatic background update telemetry.
	LatestReleaseAPIURL = "https://api.github.com/repos/KHWLGH/aicsiy/releases/latest"
	ReleasesPageURL     = "https://github.com/KHWLGH/aicsiy/releases"
)

// UpdateInfo describes the result of a manual release check against GitHub Releases.
type UpdateInfo struct {
	CurrentVersion string
	LatestVersion  string
	LatestTag      string
	ReleaseURL     string
	HasUpdate      bool
}

type githubReleasePayload struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Name    string `json:"name"`
}

// CheckLatestRelease performs a single manual HTTP check against GitHub Releases with a bounded timeout.
func CheckLatestRelease(ctx context.Context, currentVersion string) (UpdateInfo, error) {
	return checkLatestReleaseAt(ctx, LatestReleaseAPIURL, currentVersion)
}

func checkLatestReleaseAt(ctx context.Context, endpoint, currentVersion string) (UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "aicsiy/"+strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"))

	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return UpdateInfo{}, err
	}
	defer resp.Body.Close()

	// HTTP 404 on /releases/latest means no formal release has been published yet -> treat cleanly as up to date.
	if resp.StatusCode == http.StatusNotFound {
		cur := normalizeSemverString(currentVersion)
		return UpdateInfo{
			CurrentVersion: cur,
			LatestVersion:  cur,
			LatestTag:      "v" + cur,
			ReleaseURL:     ReleasesPageURL,
			HasUpdate:      false,
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return UpdateInfo{}, err
	}
	return parseLatestReleaseJSON(body, currentVersion)
}

func parseLatestReleaseJSON(body []byte, currentVersion string) (UpdateInfo, error) {
	var payload githubReleasePayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return UpdateInfo{}, err
	}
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
	return UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  latest,
		LatestTag:      tag,
		ReleaseURL:     releaseURL,
		HasUpdate:      CompareSemver(latest, cur) > 0,
	}, nil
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
