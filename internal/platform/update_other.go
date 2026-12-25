//go:build !windows

package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func newUpdateHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if !strings.EqualFold(req.URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "http") {
				return fmt.Errorf("refusing redirect to unsupported scheme %q", req.URL.Scheme)
			}
			// Strictly forbid https:// -> http:// downgrade redirects on non-Windows platforms.
			for _, prev := range via {
				if strings.EqualFold(prev.URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
					return fmt.Errorf("refusing HTTPS-to-HTTP redirect downgrade to %q", req.URL.Redacted())
				}
			}
			return nil
		},
	}
}

func httpGetUpdate(ctx context.Context, endpoint, userAgent, accept string, maxBytes int64) (int, []byte, error) {
	if endpoint == "" || strings.ContainsAny(endpoint, "\r\n\x00 \t") {
		return 0, nil, fmt.Errorf("invalid URL %q", endpoint)
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return 0, nil, err
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return 0, nil, fmt.Errorf("unsupported URL scheme in %q", endpoint)
	}
	if u.User != nil || u.Hostname() == "" {
		return 0, nil, fmt.Errorf("invalid URL authority in %q", endpoint)
	}
	if portStr := u.Port(); portStr != "" {
		if p, perr := strconv.Atoi(portStr); perr != nil || p < 1 || p > 65535 {
			return 0, nil, fmt.Errorf("invalid port in %q", endpoint)
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	client := newUpdateHTTPClient(releaseCheckTimeout)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, nil
	}

	if maxBytes <= 0 {
		return resp.StatusCode, nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if int64(len(body)) > maxBytes {
		return resp.StatusCode, nil, fmt.Errorf("response body exceeds %d byte limit", maxBytes)
	}
	return resp.StatusCode, body, nil
}

func httpDownloadFile(ctx context.Context, endpoint, userAgent, destPath string, expectedSize, maxBytes int64, onProgress func(downloaded, total int64)) error {
	partPath := downloadPartPath(destPath)
	var resumeOffset int64
	var resumeIfRange string
	if st, ok := readDownloadResumeState(destPath); ok && st.URL == endpoint {
		if fi, serr := os.Stat(partPath); serr == nil && fi.Size() > 0 && fi.Size() < maxBytes {
			if expectedSize <= 0 || fi.Size() < expectedSize {
				resumeOffset = fi.Size()
				if st.ETag != "" {
					resumeIfRange = st.ETag
				} else if st.LastModified != "" {
					resumeIfRange = st.LastModified
				}
			}
		}
	}

	client := newUpdateHTTPClient(assetDownloadTimeout)
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		if userAgent != "" {
			req.Header.Set("User-Agent", userAgent)
		}
		if resumeOffset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeOffset))
			if resumeIfRange != "" {
				req.Header.Set("If-Range", resumeIfRange)
			}
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && resumeOffset > 0 && attempt == 0 {
			_ = resp.Body.Close()
			resumeOffset = 0
			resumeIfRange = ""
			clearDownloadResumeArtifacts(destPath)
			continue
		}

		resuming := false
		total := expectedSize
		var downloaded int64
		if resp.StatusCode == http.StatusPartialContent && resumeOffset > 0 {
			start, _, rangeTotal, crOK := parseContentRangeHeader(resp.Header.Get("Content-Range"))
			if !crOK || start != resumeOffset {
				_ = resp.Body.Close()
				resumeOffset = 0
				resumeIfRange = ""
				clearDownloadResumeArtifacts(destPath)
				continue
			}
			resuming = true
			downloaded = resumeOffset
			if rangeTotal > 0 {
				total = rangeTotal
			}
		} else if resp.StatusCode != http.StatusOK {
			code := resp.StatusCode
			_ = resp.Body.Close()
			return fmt.Errorf("HTTP %d", code)
		}
		if !resuming && resp.ContentLength > 0 {
			total = resp.ContentLength
		}
		if total > maxBytes {
			_ = resp.Body.Close()
			clearDownloadResumeArtifacts(destPath)
			return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
		}

		etag := strings.TrimSpace(resp.Header.Get("ETag"))
		lastMod := strings.TrimSpace(resp.Header.Get("Last-Modified"))
		if resuming && etag == "" && lastMod == "" {
			if prev, ok := readDownloadResumeState(destPath); ok {
				etag = prev.ETag
				lastMod = prev.LastModified
			}
		}
		writeDownloadResumeState(destPath, downloadResumeState{
			URL:          endpoint,
			ETag:         etag,
			LastModified: lastMod,
			TotalSize:    total,
		})

		openFlags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if resuming {
			openFlags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		out, err := os.OpenFile(partPath, openFlags, 0o644)
		if err != nil {
			_ = resp.Body.Close()
			return err
		}
		if resuming && onProgress != nil {
			onProgress(downloaded, total)
		}

		var buf [32768]byte
		var lastNotify time.Time
		var loopErr error
		for {
			if cerr := ctx.Err(); cerr != nil {
				loopErr = cerr
				break
			}
			n, rerr := resp.Body.Read(buf[:])
			if n > 0 {
				downloaded += int64(n)
				if downloaded > maxBytes {
					loopErr = fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
					clearDownloadResumeArtifacts(destPath)
					break
				}
				if _, werr := out.Write(buf[:n]); werr != nil {
					loopErr = werr
					break
				}
				if onProgress != nil && time.Since(lastNotify) >= 60*time.Millisecond {
					lastNotify = time.Now()
					onProgress(downloaded, total)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				loopErr = rerr
				break
			}
		}
		closeErr := out.Close()
		_ = resp.Body.Close()
		if loopErr != nil {
			return loopErr
		}
		if closeErr != nil {
			return closeErr
		}
		if downloaded <= 0 {
			return fmt.Errorf("downloaded file is empty")
		}
		if total > 0 && downloaded != total {
			return fmt.Errorf("incomplete download: received %d of %d bytes", downloaded, total)
		}
		if expectedSize > 0 && downloaded != expectedSize {
			return fmt.Errorf("download size mismatch: received %d bytes, expected %d", downloaded, expectedSize)
		}
		_ = os.Remove(destPath)
		if err := os.Rename(partPath, destPath); err != nil {
			return err
		}
		_ = os.Remove(downloadResumeMetaPath(destPath))
		if onProgress != nil {
			if total <= 0 {
				total = downloaded
			}
			onProgress(downloaded, total)
		}
		return nil
	}
	return fmt.Errorf("failed to resume download")
}
