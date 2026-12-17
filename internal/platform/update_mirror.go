package platform

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// ReleasesAtomURL is the official GitHub Releases Atom feed on github.com, used as a
	// rate-limit-free fallback when api.github.com is unreachable through a github.com-only mirror.
	ReleasesAtomURL = "https://github.com/KHWLGH/aicsiy/releases.atom"

	directAPIProbeTimeout  = 4 * time.Second
	mirrorTestProbeTimeout = 6 * time.Second
)

// MirrorTestKind identifies which route succeeded during a connectivity test.
type MirrorTestKind uint8

const (
	MirrorTestNone MirrorTestKind = iota
	MirrorTestDirect
	MirrorTestMirror
)

// MirrorTestResult reports the outcome and latency of TestGitHubMirror.
type MirrorTestResult struct {
	OK      bool
	Kind    MirrorTestKind
	Latency time.Duration
	Mirror  string
	Err     string
}

// NormalizeGitHubMirrorURL validates and canonicalizes a user-supplied custom GitHub
// acceleration mirror prefix or {url} template. Empty input means direct official GitHub.
// Strictly enforces HTTPS (auto-prepending https:// when no scheme is provided, while
// explicitly rejecting http://, ftp://, credentials, spaces, or malformed hosts).
func NormalizeGitHubMirrorURL(raw string) (string, error) {
	return normalizeGitHubMirrorURL(raw, false)
}

func normalizeGitHubMirrorURL(raw string, allowInsecureHTTP bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, "\r\n\t \x00") {
		return "", fmt.Errorf("invalid mirror URL: contains whitespace")
	}

	if !strings.Contains(s, "://") {
		s = "https://" + s
	}

	switch {
	case len(s) >= 8 && strings.EqualFold(s[:8], "https://"):
		s = "https://" + s[8:]
	case allowInsecureHTTP && len(s) >= 7 && strings.EqualFold(s[:7], "http://"):
		s = "http://" + s[7:]
	case len(s) >= 7 && strings.EqualFold(s[:7], "http://"):
		return "", fmt.Errorf("mirror URL must use https://")
	default:
		return "", fmt.Errorf("mirror URL must use https://")
	}

	if frag := strings.IndexByte(s, '#'); frag >= 0 {
		s = s[:frag]
	}

	hasTemplate := strings.Contains(s, "{url}")
	probe := s
	if hasTemplate {
		probe = strings.ReplaceAll(s, "{url}", RepoURL)
	}
	if err := validateMirrorTargetURL(probe, allowInsecureHTTP); err != nil {
		return "", err
	}

	if hasTemplate || strings.Contains(s, "?") {
		return s, nil
	}
	return strings.TrimRight(s, "/") + "/", nil
}

func validateMirrorTargetURL(raw string, allowInsecureHTTP bool) error {
	var rest string
	switch {
	case len(raw) >= 8 && strings.EqualFold(raw[:8], "https://"):
		rest = raw[8:]
	case allowInsecureHTTP && len(raw) >= 7 && strings.EqualFold(raw[:7], "http://"):
		rest = raw[7:]
	default:
		return fmt.Errorf("mirror URL must use https://")
	}
	authority := rest
	if sep := strings.IndexAny(rest, "/?"); sep >= 0 {
		authority = rest[:sep]
	}
	if authority == "" || strings.Contains(authority, "@") {
		return fmt.Errorf("invalid mirror host")
	}

	var host string
	if strings.HasPrefix(authority, "[") {
		closeIdx := strings.IndexByte(authority, ']')
		if closeIdx <= 1 {
			return fmt.Errorf("invalid IPv6 mirror host")
		}
		host = authority[1:closeIdx]
		tail := authority[closeIdx+1:]
		if tail != "" {
			if !strings.HasPrefix(tail, ":") {
				return fmt.Errorf("invalid mirror port")
			}
			if _, err := parseMirrorPort(tail[1:]); err != nil {
				return err
			}
		}
	} else if colon := strings.LastIndexByte(authority, ':'); colon >= 0 {
		host = authority[:colon]
		if strings.Contains(host, ":") {
			return fmt.Errorf("unbracketed IPv6 mirror host")
		}
		if _, err := parseMirrorPort(authority[colon+1:]); err != nil {
			return err
		}
	} else {
		host = authority
	}

	if host == "" || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.Contains(host, "..") {
		return fmt.Errorf("invalid mirror host")
	}
	if !allowInsecureHTTP && !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return fmt.Errorf("invalid mirror host %q", host)
	}
	return nil
}

func parseMirrorPort(s string) (uint16, error) {
	if s == "" {
		return 0, fmt.Errorf("empty mirror port")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("invalid mirror port %q", s)
	}
	return uint16(n), nil
}

// ApplyGitHubMirror rewrites a GitHub target URL through a validated custom mirror prefix or {url} template.
// Returns targetURL unchanged when mirrorURL is empty or invalid.
func ApplyGitHubMirror(mirrorURL, targetURL string) string {
	return applyGitHubMirror(mirrorURL, targetURL, false)
}

func applyGitHubMirror(mirrorURL, targetURL string, allowInsecureHTTP bool) string {
	targetURL = strings.TrimSpace(targetURL)
	if targetURL == "" {
		return ""
	}
	norm, err := normalizeGitHubMirrorURL(mirrorURL, allowInsecureHTTP)
	if err != nil || norm == "" {
		return targetURL
	}
	if strings.Contains(norm, "{url}") {
		return strings.ReplaceAll(norm, "{url}", targetURL)
	}
	if strings.HasPrefix(targetURL, norm) {
		return targetURL
	}
	if strings.Contains(norm, "?") {
		return norm + targetURL
	}
	return strings.TrimRight(norm, "/") + "/" + targetURL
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

// CheckForUpdatesWithMirror checks GitHub Releases using official api.github.com first (preserving
// cryptographically trusted asset digests), and when a custom mirror is configured and direct API
// is unreachable, falls back cleanly to mirrored API and then mirrored releases.atom + SHA256SUMS.txt.
func CheckForUpdatesWithMirror(ctx context.Context, currentVersion string, includePrereleases bool, mirrorURL string) (UpdateInfo, error) {
	normMirror, err := NormalizeGitHubMirrorURL(mirrorURL)
	if err != nil {
		return UpdateInfo{}, err
	}
	apiURL := LatestReleaseAPIURL
	if includePrereleases {
		apiURL = ReleasesListAPIURL
	}
	return checkForUpdatesWithMirrorAt(ctx, apiURL, ReleasesAtomURL, RepoURL, currentVersion, includePrereleases, normMirror, false)
}

func checkForUpdatesWithMirrorAt(
	ctx context.Context,
	apiEndpoint, atomEndpoint, repoBaseURL, currentVersion string,
	includePrereleases bool,
	mirrorURL string,
	allowInsecureHTTP bool,
) (UpdateInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	normMirror, err := normalizeGitHubMirrorURL(mirrorURL, allowInsecureHTTP)
	if err != nil {
		return UpdateInfo{}, err
	}

	checkAPI := func(reqCtx context.Context, endpoint string, trusted bool) (UpdateInfo, error) {
		var info UpdateInfo
		var cerr error
		if includePrereleases {
			info, cerr = checkReleasesListAt(reqCtx, endpoint, currentVersion)
		} else {
			info, cerr = checkLatestReleaseAt(reqCtx, endpoint, currentVersion)
		}
		if cerr != nil {
			return UpdateInfo{}, cerr
		}
		if trusted && info.AssetSHA256 != "" {
			info.TrustedDigest = true
		}
		return info, nil
	}

	if normMirror == "" {
		return checkAPI(ctx, apiEndpoint, true)
	}

	// 1. Prefer direct official api.github.com with a brisk timeout so trusted official digests are used whenever API is reachable.
	directCtx, directCancel := context.WithTimeout(ctx, directAPIProbeTimeout)
	info, directErr := checkAPI(directCtx, apiEndpoint, true)
	directCancel()
	if directErr == nil {
		return info, nil
	}
	if ctx.Err() != nil {
		return UpdateInfo{}, ctx.Err()
	}

	// 2. Try mirrored api.github.com (works seamlessly with self-hosted full-proxy Cloudflare Workers).
	mirroredAPI := applyGitHubMirror(normMirror, apiEndpoint, allowInsecureHTTP)
	if info, err := checkAPI(ctx, mirroredAPI, false); err == nil {
		return info, nil
	}
	if ctx.Err() != nil {
		return UpdateInfo{}, ctx.Err()
	}

	// 3. Fall back to mirrored github.com releases.atom + SHA256SUMS.txt (works on github.com-only proxy mirrors).
	if atomEndpoint != "" {
		mirroredAtom := applyGitHubMirror(normMirror, atomEndpoint, allowInsecureHTTP)
		if info, err := checkReleasesAtomAt(ctx, mirroredAtom, repoBaseURL, normMirror, currentVersion, includePrereleases, allowInsecureHTTP); err == nil {
			return info, nil
		}
	}

	return UpdateInfo{}, directErr
}

type githubAtomFeed struct {
	Entries []githubAtomEntry `xml:"entry"`
}

type githubAtomEntry struct {
	ID      string           `xml:"id"`
	Title   string           `xml:"title"`
	Updated string           `xml:"updated"`
	Links   []githubAtomLink `xml:"link"`
	Content string           `xml:"content"`
}

type githubAtomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

func checkReleasesAtomAt(
	ctx context.Context,
	atomEndpoint, repoBaseURL, mirrorURL, currentVersion string,
	includePrereleases bool,
	allowInsecureHTTP bool,
) (UpdateInfo, error) {
	reqCtx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()

	ua := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	status, body, err := httpGetUpdate(reqCtx, atomEndpoint, ua, "application/atom+xml, application/xml, text/xml", maxReleaseResponseBytes)
	if err != nil {
		return UpdateInfo{}, err
	}
	if status == 404 {
		return upToDateFallbackInfo(currentVersion), nil
	}
	if status != 200 {
		return UpdateInfo{}, fmt.Errorf("HTTP %d", status)
	}
	entry, tag, ok, err := parseBestAtomRelease(body, includePrereleases)
	if err != nil {
		return UpdateInfo{}, err
	}
	if !ok {
		return upToDateFallbackInfo(currentVersion), nil
	}

	cur := normalizeSemverString(currentVersion)
	latest := normalizeSemverString(tag)
	_, pre := splitSemver(latest)
	pub := strings.TrimSpace(entry.Updated)
	if len(pub) >= 10 {
		pub = pub[:10]
	}
	relURL := strings.TrimRight(repoBaseURL, "/") + "/releases/tag/" + tag
	for _, lk := range entry.Links {
		href := strings.TrimSpace(lk.Href)
		if strings.HasPrefix(href, "https://") && strings.Contains(href, "/releases/tag/") {
			relURL = href
			break
		}
	}
	notes := stripSimpleHTMLToText(entry.Content)
	payload := githubReleasePayload{
		TagName:     tag,
		HTMLURL:     relURL,
		Name:        strings.TrimSpace(entry.Title),
		Body:        notes,
		Prerelease:  pre != "",
		PublishedAt: pub,
	}

	// When a newer release is found via Atom, fetch SHA256SUMS.txt through the mirror to discover
	// exact asset filenames and SHA-256 digests without needing api.github.com.
	if CompareSemver(latest, cur) > 0 && repoBaseURL != "" {
		sumDirectURL := strings.TrimRight(repoBaseURL, "/") + "/releases/download/" + tag + "/SHA256SUMS.txt"
		sumReqURL := applyGitHubMirror(mirrorURL, sumDirectURL, allowInsecureHTTP)
		sumCtx, sumCancel := context.WithTimeout(ctx, releaseCheckTimeout)
		sumStatus, sumBody, sumErr := httpGetUpdate(sumCtx, sumReqURL, ua, "text/plain", maxChecksumResponseBytes)
		sumCancel()
		if sumErr == nil && sumStatus == 200 {
			payload.Assets = buildAssetsFromSHA256Sums(sumBody, repoBaseURL, tag, sumDirectURL)
		}
	}

	return buildUpdateInfoFromPayload(payload, currentVersion, runtime.GOOS, runtime.GOARCH)
}

func parseBestAtomRelease(body []byte, includePrereleases bool) (best githubAtomEntry, bestTag string, found bool, err error) {
	var feed githubAtomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return githubAtomEntry{}, "", false, err
	}
	for _, e := range feed.Entries {
		tag := extractTagFromAtomEntry(e)
		if tag == "" || !isValidCoreSemver(tag) {
			continue
		}
		_, pre := splitSemver(normalizeSemverString(tag))
		if pre != "" && !includePrereleases {
			continue
		}
		if !found || CompareSemver(tag, bestTag) > 0 {
			best = e
			bestTag = tag
			found = true
		}
	}
	return best, bestTag, found, nil
}

func extractTagFromAtomEntry(e githubAtomEntry) string {
	for _, lk := range e.Links {
		if idx := strings.LastIndex(lk.Href, "/releases/tag/"); idx >= 0 {
			tag := strings.TrimSpace(lk.Href[idx+len("/releases/tag/"):])
			if q := strings.IndexAny(tag, "?#"); q >= 0 {
				tag = tag[:q]
			}
			if tag != "" {
				return tag
			}
		}
	}
	if idx := strings.LastIndexByte(e.ID, '/'); idx >= 0 && idx+1 < len(e.ID) {
		return strings.TrimSpace(e.ID[idx+1:])
	}
	return strings.TrimSpace(e.Title)
}

func buildAssetsFromSHA256Sums(body []byte, repoBaseURL, tag, checksumDirectURL string) []githubReleaseAsset {
	base := strings.TrimRight(repoBaseURL, "/") + "/releases/download/" + tag + "/"
	var assets []githubReleaseAsset
	seen := make(map[string]bool)
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !isValidSHA256Hex(fields[0]) {
			continue
		}
		hash := strings.ToLower(fields[0])
		fileToken := strings.TrimSpace(strings.TrimPrefix(line[len(fields[0]):], " "))
		fileToken = strings.TrimPrefix(fileToken, "*")
		name := sanitizeDownloadFilename(fileToken)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		assets = append(assets, githubReleaseAsset{
			Name:               name,
			Digest:             "sha256:" + hash,
			BrowserDownloadURL: base + name,
		})
	}
	if len(assets) > 0 && checksumDirectURL != "" {
		assets = append(assets, githubReleaseAsset{
			Name:               "SHA256SUMS.txt",
			BrowserDownloadURL: checksumDirectURL,
		})
	}
	return assets
}

func stripSimpleHTMLToText(raw string) string {
	s := html.UnescapeString(raw)
	s = strings.NewReplacer(
		"</p>", "\n", "</li>", "\n", "</h1>", "\n", "</h2>", "\n", "</h3>", "\n",
		"<br>", "\n", "<br/>", "\n", "<br />", "\n", "<li>", "- ",
	).Replace(s)
	var b strings.Builder
	b.Grow(len(s))
	inTag := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteByte(s[i])
			}
		}
	}
	return strings.TrimSpace(html.UnescapeString(b.String()))
}

// TestGitHubMirror verifies connectivity and measures latency for either a custom GitHub
// acceleration mirror (probing releases.atom and api.github.com through the mirror) or
// direct official GitHub when mirrorURL is empty.
func TestGitHubMirror(ctx context.Context, mirrorURL, currentVersion string) MirrorTestResult {
	return testGitHubMirrorAt(ctx, mirrorURL, currentVersion, LatestReleaseAPIURL, ReleasesAtomURL, false)
}

func testGitHubMirrorAt(
	ctx context.Context,
	mirrorURL, currentVersion, apiEndpoint, atomEndpoint string,
	allowInsecureHTTP bool,
) MirrorTestResult {
	if ctx == nil {
		ctx = context.Background()
	}
	norm, err := normalizeGitHubMirrorURL(mirrorURL, allowInsecureHTTP)
	if err != nil {
		return MirrorTestResult{OK: false, Err: err.Error()}
	}
	ua := "aicsiy/" + strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")

	if norm == "" {
		start := time.Now()
		reqCtx, cancel := context.WithTimeout(ctx, mirrorTestProbeTimeout)
		status, body, reqErr := httpGetUpdate(reqCtx, apiEndpoint, ua, "application/vnd.github+json", maxReleaseResponseBytes)
		cancel()
		elapsed := time.Since(start)
		if reqErr != nil {
			return MirrorTestResult{OK: false, Kind: MirrorTestDirect, Latency: elapsed, Err: reqErr.Error()}
		}
		if status == 404 || (status == 200 && isValidReleaseJSON(body)) {
			return MirrorTestResult{OK: true, Kind: MirrorTestDirect, Latency: elapsed}
		}
		if status == 200 {
			return MirrorTestResult{OK: false, Kind: MirrorTestDirect, Latency: elapsed, Err: "unexpected response payload"}
		}
		return MirrorTestResult{OK: false, Kind: MirrorTestDirect, Latency: elapsed, Err: fmt.Sprintf("HTTP %d", status)}
	}

	// Custom mirror: probe github.com releases.atom first (broadly supported by GitHub reverse proxies and workers).
	var firstErr string
	start := time.Now()
	if atomEndpoint != "" {
		probeAtom := applyGitHubMirror(norm, atomEndpoint, allowInsecureHTTP)
		reqCtx, cancel := context.WithTimeout(ctx, mirrorTestProbeTimeout)
		status, body, reqErr := httpGetUpdate(reqCtx, probeAtom, ua, "application/atom+xml, application/xml, text/xml", maxReleaseResponseBytes)
		cancel()
		elapsed := time.Since(start)
		if reqErr == nil && status == 200 && isValidGitHubAtomFeed(body) {
			return MirrorTestResult{OK: true, Kind: MirrorTestMirror, Latency: elapsed, Mirror: norm}
		}
		if reqErr != nil {
			firstErr = reqErr.Error()
		} else if status == 200 {
			firstErr = "invalid Atom payload (not a GitHub mirror)"
		} else {
			firstErr = fmt.Sprintf("HTTP %d", status)
		}
	}

	if ctx.Err() != nil {
		return MirrorTestResult{OK: false, Kind: MirrorTestMirror, Mirror: norm, Err: ctx.Err().Error()}
	}

	// Secondary probe: api.github.com through mirror (for API-only custom reverse proxies).
	if apiEndpoint != "" {
		startAPI := time.Now()
		probeAPI := applyGitHubMirror(norm, apiEndpoint, allowInsecureHTTP)
		reqCtx, cancel := context.WithTimeout(ctx, mirrorTestProbeTimeout)
		status, body, reqErr := httpGetUpdate(reqCtx, probeAPI, ua, "application/vnd.github+json", maxReleaseResponseBytes)
		cancel()
		elapsed := time.Since(startAPI)
		if reqErr == nil && (status == 404 || (status == 200 && isValidReleaseJSON(body))) {
			return MirrorTestResult{OK: true, Kind: MirrorTestMirror, Latency: elapsed, Mirror: norm}
		}
		if firstErr == "" {
			if reqErr != nil {
				firstErr = reqErr.Error()
			} else if status == 200 {
				firstErr = "unexpected response payload"
			} else {
				firstErr = fmt.Sprintf("HTTP %d", status)
			}
		}
	}

	if firstErr == "" {
		firstErr = "connection failed"
	}
	return MirrorTestResult{OK: false, Kind: MirrorTestMirror, Latency: time.Since(start), Mirror: norm, Err: firstErr}
}

func isValidGitHubAtomFeed(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	var feed githubAtomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return false
	}
	s := string(body)
	return strings.Contains(s, "<feed") && (len(feed.Entries) > 0 || strings.Contains(strings.ToLower(s), "github"))
}

func isValidReleaseJSON(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	_, err := parseLatestReleaseJSON(body, "0.0.0")
	return err == nil
}
