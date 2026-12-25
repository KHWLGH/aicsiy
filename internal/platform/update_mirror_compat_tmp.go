package platform

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// TEMPORARY CROSS-WORKTREE COMPATIBILITY STUB (DELETE AFTER MERGING w1-ui-bugs).
// Mirror updates have been removed per user request (#20). These minimal forwarding
// stubs exist solely so internal/app and internal/ui in this isolated worktree compile
// and pass tests until w1-ui-bugs's UI/settings cleanup is merged by integrator.

type MirrorTestKind uint8

const (
	MirrorTestNone MirrorTestKind = iota
	MirrorTestDirect
	MirrorTestMirror
)

type MirrorTestResult struct {
	OK      bool
	Kind    MirrorTestKind
	Latency time.Duration
	Mirror  string
	Err     string
}

func NormalizeGitHubMirrorURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, "\r\n\t \x00") {
		return "", fmt.Errorf("invalid mirror URL")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if len(s) < 8 || !strings.EqualFold(s[:8], "https://") {
		return "", fmt.Errorf("mirror URL must use https://")
	}
	return "https://" + strings.TrimRight(s[8:], "/") + "/", nil
}

func CheckForUpdatesWithMirror(ctx context.Context, currentVersion string, includePrereleases bool, _ string) (UpdateInfo, error) {
	return CheckForUpdates(ctx, currentVersion, includePrereleases)
}

func DownloadReleaseAssetWithMirror(ctx context.Context, info UpdateInfo, currentVersion, _ string, onProgress func(downloaded, total int64)) (string, error) {
	return DownloadReleaseAsset(ctx, info, currentVersion, onProgress)
}

func TestGitHubMirror(_ context.Context, _, _ string) MirrorTestResult {
	return MirrorTestResult{OK: false, Kind: MirrorTestDirect, Err: "custom mirror support removed"}
}
