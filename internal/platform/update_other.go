//go:build !windows

package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
