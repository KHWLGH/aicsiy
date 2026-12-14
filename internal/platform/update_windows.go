//go:build windows

package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"aicsiy/internal/wincom"
)

var (
	winhttpDLL              = wincom.DLL("winhttp.dll")
	procWinHttpOpen         = winhttpDLL.NewProc("WinHttpOpen")
	procWinHttpSetTimeouts  = winhttpDLL.NewProc("WinHttpSetTimeouts")
	procWinHttpConnect      = winhttpDLL.NewProc("WinHttpConnect")
	procWinHttpOpenRequest  = winhttpDLL.NewProc("WinHttpOpenRequest")
	procWinHttpAddHeaders   = winhttpDLL.NewProc("WinHttpAddRequestHeaders")
	procWinHttpSendRequest  = winhttpDLL.NewProc("WinHttpSendRequest")
	procWinHttpRecvResponse = winhttpDLL.NewProc("WinHttpReceiveResponse")
	procWinHttpQueryHeaders = winhttpDLL.NewProc("WinHttpQueryHeaders")
	procWinHttpReadData     = winhttpDLL.NewProc("WinHttpReadData")
	procWinHttpCloseHandle  = winhttpDLL.NewProc("WinHttpCloseHandle")
)

const (
	winhttpAccessTypeDefaultProxy   = 0
	winhttpAccessTypeAutomaticProxy = 4

	winhttpFlagSecure = 0x00800000

	winhttpAddReqFlagAdd     = 0x20000000
	winhttpAddReqFlagReplace = 0x80000000

	winhttpQueryContentLength = 5
	winhttpQueryStatusCode    = 19
	winhttpQueryFlagNumber    = 0x20000000
)

type parsedHTTPURL struct {
	host         string
	port         uint16
	pathAndQuery string
	secure       bool
}

// parseHTTPURL parses an http:// or https:// endpoint without pulling net/url or net/http.
func parseHTTPURL(raw string) (parsedHTTPURL, error) {
	if raw == "" || strings.ContainsAny(raw, "\r\n\x00 \t") {
		return parsedHTTPURL{}, fmt.Errorf("invalid URL %q", raw)
	}
	var rest string
	var secure bool
	var defaultPort uint16
	switch {
	case len(raw) >= 8 && strings.EqualFold(raw[:8], "https://"):
		secure = true
		defaultPort = 443
		rest = raw[8:]
	case len(raw) >= 7 && strings.EqualFold(raw[:7], "http://"):
		secure = false
		defaultPort = 80
		rest = raw[7:]
	default:
		return parsedHTTPURL{}, fmt.Errorf("unsupported URL scheme in %q", raw)
	}

	if frag := strings.IndexByte(rest, '#'); frag >= 0 {
		rest = rest[:frag]
	}

	authority := rest
	pathAndQuery := "/"
	if sep := strings.IndexAny(rest, "/?"); sep >= 0 {
		authority = rest[:sep]
		if rest[sep] == '?' {
			pathAndQuery = "/" + rest[sep:]
		} else {
			pathAndQuery = rest[sep:]
		}
	}
	if authority == "" || strings.Contains(authority, "@") {
		return parsedHTTPURL{}, fmt.Errorf("invalid URL authority in %q", raw)
	}

	var host string
	port := defaultPort
	if strings.HasPrefix(authority, "[") {
		closeIdx := strings.IndexByte(authority, ']')
		if closeIdx <= 1 {
			return parsedHTTPURL{}, fmt.Errorf("invalid IPv6 host in %q", raw)
		}
		host = authority[1:closeIdx]
		tail := authority[closeIdx+1:]
		if tail != "" {
			if !strings.HasPrefix(tail, ":") {
				return parsedHTTPURL{}, fmt.Errorf("invalid host port in %q", raw)
			}
			p, err := parsePort16(tail[1:])
			if err != nil {
				return parsedHTTPURL{}, fmt.Errorf("invalid port in %q: %w", raw, err)
			}
			port = p
		}
	} else if colon := strings.LastIndexByte(authority, ':'); colon >= 0 {
		host = authority[:colon]
		if strings.Contains(host, ":") {
			return parsedHTTPURL{}, fmt.Errorf("unbracketed IPv6 host in %q", raw)
		}
		p, err := parsePort16(authority[colon+1:])
		if err != nil {
			return parsedHTTPURL{}, fmt.Errorf("invalid port in %q: %w", raw, err)
		}
		port = p
	} else {
		host = authority
	}

	if host == "" {
		return parsedHTTPURL{}, fmt.Errorf("empty host in %q", raw)
	}
	return parsedHTTPURL{
		host:         host,
		port:         port,
		pathAndQuery: pathAndQuery,
		secure:       secure,
	}, nil
}

func parsePort16(s string) (uint16, error) {
	if s == "" {
		return 0, fmt.Errorf("empty port")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("port out of range")
	}
	return uint16(n), nil
}

func winhttpTimeoutMs(ctx context.Context) int32 {
	ms := int64(releaseCheckTimeout / time.Millisecond)
	if deadline, ok := ctx.Deadline(); ok {
		rem := time.Until(deadline)
		if rem <= 0 {
			return 1
		}
		remMs := rem.Milliseconds()
		if remMs < 1 {
			remMs = 1
		}
		if remMs < ms {
			ms = remMs
		}
	}
	return int32(ms)
}

type winhttpResult struct {
	statusCode int
	body       []byte
	err        error
}

func httpGetUpdate(ctx context.Context, endpoint, userAgent, accept string, maxBytes int64) (int, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	parsed, err := parseHTTPURL(endpoint)
	if err != nil {
		return 0, nil, err
	}

	userAgent = strings.NewReplacer("\r", "", "\n", "").Replace(userAgent)
	accept = strings.NewReplacer("\r", "", "\n", "").Replace(accept)
	timeoutMs := uint32(winhttpTimeoutMs(ctx))

	// Run the entire synchronous WinHTTP handle lifecycle inside a single goroutine that
	// exclusively owns and closes hSess/hConn/hReq (WinHTTP forbids closing a synchronous
	// HINTERNET from another thread while a WinHTTP call may be in progress).
	// WinHttpSetTimeouts bounds the goroutine lifetime to <= timeoutMs even if ctx is canceled.
	resCh := make(chan winhttpResult, 1)
	go func() {
		status, body, reqErr := winhttpGetSync(ctx, parsed, userAgent, accept, maxBytes, timeoutMs)
		resCh <- winhttpResult{statusCode: status, body: body, err: reqErr}
	}()

	select {
	case res := <-resCh:
		if res.err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return 0, nil, cerr
			}
			return 0, nil, res.err
		}
		return res.statusCode, res.body, nil
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func winhttpGetSync(ctx context.Context, parsed parsedHTTPURL, userAgent, accept string, maxBytes int64, timeoutMs uint32) (int, []byte, error) {
	uaPtr, err := syscall.UTF16PtrFromString(userAgent)
	if err != nil {
		return 0, nil, err
	}
	hostPtr, err := syscall.UTF16PtrFromString(parsed.host)
	if err != nil {
		return 0, nil, err
	}
	verbPtr, err := syscall.UTF16PtrFromString("GET")
	if err != nil {
		return 0, nil, err
	}
	pathPtr, err := syscall.UTF16PtrFromString(parsed.pathAndQuery)
	if err != nil {
		return 0, nil, err
	}

	hSess, _, lastErr := procWinHttpOpen.Call(
		uintptr(unsafe.Pointer(uaPtr)),
		winhttpAccessTypeAutomaticProxy,
		0, 0, 0,
	)
	if hSess == 0 {
		hSess, _, lastErr = procWinHttpOpen.Call(
			uintptr(unsafe.Pointer(uaPtr)),
			winhttpAccessTypeDefaultProxy,
			0, 0, 0,
		)
	}
	if hSess == 0 {
		return 0, nil, fmt.Errorf("WinHttpOpen: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hSess)

	t := uintptr(timeoutMs)
	_, _, _ = procWinHttpSetTimeouts.Call(hSess, t, t, t, t)

	hConn, _, lastErr := procWinHttpConnect.Call(
		hSess,
		uintptr(unsafe.Pointer(hostPtr)),
		uintptr(parsed.port),
		0,
	)
	if hConn == 0 {
		return 0, nil, fmt.Errorf("WinHttpConnect: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hConn)

	var reqFlags uintptr
	if parsed.secure {
		reqFlags = winhttpFlagSecure
	}
	hReq, _, lastErr := procWinHttpOpenRequest.Call(
		hConn,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(pathPtr)),
		0, 0, 0,
		reqFlags,
	)
	if hReq == 0 {
		return 0, nil, fmt.Errorf("WinHttpOpenRequest: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hReq)

	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}

	if accept != "" {
		hdr := "Accept: " + accept + "\r\n"
		hdrUTF16, err := syscall.UTF16FromString(hdr)
		if err != nil {
			return 0, nil, err
		}
		if len(hdrUTF16) > 1 {
			ok, _, lastErr := procWinHttpAddHeaders.Call(
				hReq,
				uintptr(unsafe.Pointer(&hdrUTF16[0])),
				uintptr(len(hdrUTF16)-1),
				winhttpAddReqFlagAdd|winhttpAddReqFlagReplace,
			)
			if ok == 0 {
				return 0, nil, fmt.Errorf("WinHttpAddRequestHeaders: %w", lastErr)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	ok, _, lastErr := procWinHttpSendRequest.Call(hReq, 0, 0, 0, 0, 0, 0)
	if ok == 0 {
		return 0, nil, fmt.Errorf("WinHttpSendRequest: %w", lastErr)
	}

	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	ok, _, lastErr = procWinHttpRecvResponse.Call(hReq, 0)
	if ok == 0 {
		return 0, nil, fmt.Errorf("WinHttpReceiveResponse: %w", lastErr)
	}

	var statusCode uint32
	statusSize := uint32(unsafe.Sizeof(statusCode))
	ok, _, lastErr = procWinHttpQueryHeaders.Call(
		hReq,
		winhttpQueryStatusCode|winhttpQueryFlagNumber,
		0,
		uintptr(unsafe.Pointer(&statusCode)),
		uintptr(unsafe.Pointer(&statusSize)),
		0,
	)
	if ok == 0 {
		return 0, nil, fmt.Errorf("WinHttpQueryHeaders: %w", lastErr)
	}

	if statusCode != 200 {
		return int(statusCode), nil, nil
	}

	if maxBytes <= 0 {
		return int(statusCode), nil, nil
	}
	var body []byte
	var chunk [8192]byte
	for int64(len(body)) < maxBytes {
		if cerr := ctx.Err(); cerr != nil {
			return int(statusCode), nil, cerr
		}
		rem := maxBytes - int64(len(body))
		toRead := len(chunk)
		if rem < int64(toRead) {
			toRead = int(rem)
		}
		var nRead uint32
		ok, _, lastErr = procWinHttpReadData.Call(
			hReq,
			uintptr(unsafe.Pointer(&chunk[0])),
			uintptr(toRead),
			uintptr(unsafe.Pointer(&nRead)),
		)
		if ok == 0 {
			return int(statusCode), nil, fmt.Errorf("WinHttpReadData: %w", lastErr)
		}
		if nRead == 0 {
			break
		}
		body = append(body, chunk[:nRead]...)
	}

	return int(statusCode), body, nil
}

func httpDownloadFile(ctx context.Context, endpoint, userAgent, destPath string, expectedSize, maxBytes int64, onProgress func(downloaded, total int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	parsed, err := parseHTTPURL(endpoint)
	if err != nil {
		return err
	}
	userAgent = strings.NewReplacer("\r", "", "\n", "").Replace(userAgent)

	// Use a unique temporary file per attempt so a canceled WinHTTP goroutine still draining
	// WinHttpReadData can never collide with an immediate retry on Windows.
	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".aicsiy-dl-*.part")
	if err != nil {
		return err
	}
	partPath := tmp.Name()
	_ = tmp.Close()

	var mu sync.Mutex
	abandoned := false
	errCh := make(chan error, 1)
	go func() {
		dlErr := winhttpDownloadSync(ctx, parsed, userAgent, partPath, expectedSize, maxBytes, onProgress)
		mu.Lock()
		if abandoned || dlErr != nil || ctx.Err() != nil {
			mu.Unlock()
			_ = os.Remove(partPath)
			if dlErr == nil {
				dlErr = ctx.Err()
			}
			errCh <- dlErr
			return
		}
		_ = os.Remove(destPath)
		renErr := os.Rename(partPath, destPath)
		if renErr != nil {
			_ = os.Remove(partPath)
		}
		mu.Unlock()
		errCh <- renErr
	}()

	select {
	case dlErr := <-errCh:
		if dlErr != nil {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return dlErr
		}
		return nil
	case <-ctx.Done():
		mu.Lock()
		abandoned = true
		mu.Unlock()
		return ctx.Err()
	}
}

func winhttpDownloadSync(ctx context.Context, parsed parsedHTTPURL, userAgent, partPath string, expectedSize, maxBytes int64, onProgress func(downloaded, total int64)) error {
	uaPtr, err := syscall.UTF16PtrFromString(userAgent)
	if err != nil {
		return err
	}
	hostPtr, err := syscall.UTF16PtrFromString(parsed.host)
	if err != nil {
		return err
	}
	verbPtr, err := syscall.UTF16PtrFromString("GET")
	if err != nil {
		return err
	}
	pathPtr, err := syscall.UTF16PtrFromString(parsed.pathAndQuery)
	if err != nil {
		return err
	}

	hSess, _, lastErr := procWinHttpOpen.Call(
		uintptr(unsafe.Pointer(uaPtr)),
		winhttpAccessTypeAutomaticProxy,
		0, 0, 0,
	)
	if hSess == 0 {
		hSess, _, lastErr = procWinHttpOpen.Call(
			uintptr(unsafe.Pointer(uaPtr)),
			winhttpAccessTypeDefaultProxy,
			0, 0, 0,
		)
	}
	if hSess == 0 {
		return fmt.Errorf("WinHttpOpen: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hSess)

	// Connect/resolve/send timeout 15s, per-read timeout 30s so large downloads stay responsive and cancellable.
	_, _, _ = procWinHttpSetTimeouts.Call(hSess, 15000, 15000, 15000, 30000)

	hConn, _, lastErr := procWinHttpConnect.Call(
		hSess,
		uintptr(unsafe.Pointer(hostPtr)),
		uintptr(parsed.port),
		0,
	)
	if hConn == 0 {
		return fmt.Errorf("WinHttpConnect: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hConn)

	var reqFlags uintptr
	if parsed.secure {
		reqFlags = winhttpFlagSecure
	}
	hReq, _, lastErr := procWinHttpOpenRequest.Call(
		hConn,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(pathPtr)),
		0, 0, 0,
		reqFlags,
	)
	if hReq == 0 {
		return fmt.Errorf("WinHttpOpenRequest: %w", lastErr)
	}
	defer procWinHttpCloseHandle.Call(hReq)

	if err := ctx.Err(); err != nil {
		return err
	}
	ok, _, lastErr := procWinHttpSendRequest.Call(hReq, 0, 0, 0, 0, 0, 0)
	if ok == 0 {
		return fmt.Errorf("WinHttpSendRequest: %w", lastErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ok, _, lastErr = procWinHttpRecvResponse.Call(hReq, 0)
	if ok == 0 {
		return fmt.Errorf("WinHttpReceiveResponse: %w", lastErr)
	}

	var statusCode uint32
	statusSize := uint32(unsafe.Sizeof(statusCode))
	ok, _, lastErr = procWinHttpQueryHeaders.Call(
		hReq,
		winhttpQueryStatusCode|winhttpQueryFlagNumber,
		0,
		uintptr(unsafe.Pointer(&statusCode)),
		uintptr(unsafe.Pointer(&statusSize)),
		0,
	)
	if ok == 0 {
		return fmt.Errorf("WinHttpQueryHeaders: %w", lastErr)
	}
	if statusCode != 200 {
		return fmt.Errorf("HTTP %d", statusCode)
	}

	total := expectedSize
	var clBuf [32]uint16
	clBytes := uint32(len(clBuf) * 2)
	ok, _, _ = procWinHttpQueryHeaders.Call(
		hReq,
		winhttpQueryContentLength,
		0,
		uintptr(unsafe.Pointer(&clBuf[0])),
		uintptr(unsafe.Pointer(&clBytes)),
		0,
	)
	if ok != 0 && clBytes > 0 {
		if parsedLen, perr := strconv.ParseInt(strings.TrimSpace(syscall.UTF16ToString(clBuf[:])), 10, 64); perr == nil && parsedLen > 0 {
			total = parsedLen
		}
	}
	if total > maxBytes {
		return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
	}

	out, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = out.Close()
		}
	}()

	var downloaded int64
	var buf [32768]byte
	var lastNotify time.Time
	for {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		var nRead uint32
		ok, _, lastErr = procWinHttpReadData.Call(
			hReq,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&nRead)),
		)
		if ok == 0 {
			return fmt.Errorf("WinHttpReadData: %w", lastErr)
		}
		if nRead == 0 {
			break
		}
		downloaded += int64(nRead)
		if downloaded > maxBytes {
			return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
		}
		if _, err := out.Write(buf[:nRead]); err != nil {
			return err
		}
		if onProgress != nil && time.Since(lastNotify) >= 60*time.Millisecond {
			lastNotify = time.Now()
			onProgress(downloaded, total)
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	closed = true
	if downloaded <= 0 {
		return fmt.Errorf("downloaded file is empty")
	}
	if total > 0 && downloaded != total {
		return fmt.Errorf("incomplete download: received %d of %d bytes", downloaded, total)
	}
	if expectedSize > 0 && downloaded != expectedSize {
		return fmt.Errorf("download size mismatch: received %d bytes, expected %d", downloaded, expectedSize)
	}
	if onProgress != nil {
		if total <= 0 {
			total = downloaded
		}
		onProgress(downloaded, total)
	}
	return nil
}
