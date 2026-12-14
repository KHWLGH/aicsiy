//go:build !windows

package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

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

	client := &http.Client{Timeout: releaseCheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil, nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func httpDownloadFile(ctx context.Context, endpoint, userAgent, destPath string, expectedSize, maxBytes int64, onProgress func(downloaded, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	client := &http.Client{Timeout: assetDownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	total := expectedSize
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if total > maxBytes {
		return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
	}

	out, err := os.CreateTemp(filepath.Dir(destPath), ".aicsiy-dl-*.part")
	if err != nil {
		return err
	}
	partPath := out.Name()
	var downloaded int64
	var buf [32768]byte
	var lastNotify time.Time
	for {
		if cerr := ctx.Err(); cerr != nil {
			_ = out.Close()
			_ = os.Remove(partPath)
			return cerr
		}
		n, rerr := resp.Body.Read(buf[:])
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxBytes {
				_ = out.Close()
				_ = os.Remove(partPath)
				return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
			}
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
				_ = os.Remove(partPath)
				return werr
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
			_ = out.Close()
			_ = os.Remove(partPath)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	if downloaded <= 0 {
		_ = os.Remove(partPath)
		return fmt.Errorf("downloaded file is empty")
	}
	if total > 0 && downloaded != total {
		_ = os.Remove(partPath)
		return fmt.Errorf("incomplete download: received %d of %d bytes", downloaded, total)
	}
	if expectedSize > 0 && downloaded != expectedSize {
		_ = os.Remove(partPath)
		return fmt.Errorf("download size mismatch: received %d bytes, expected %d", downloaded, expectedSize)
	}
	_ = os.Remove(destPath)
	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return err
	}
	if onProgress != nil {
		if total <= 0 {
			total = downloaded
		}
		onProgress(downloaded, total)
	}
	return nil
}
