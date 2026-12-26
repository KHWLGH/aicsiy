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
	procWinHttpSetOption    = winhttpDLL.NewProc("WinHttpSetOption")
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
	winhttpAccessTypeNamedProxy     = 3
	winhttpAccessTypeAutomaticProxy = 4

	winhttpFlagSecure = 0x00800000

	winhttpAddReqFlagAdd     = 0x20000000
	winhttpAddReqFlagReplace = 0x80000000

	winhttpQueryContentLength = 5
	winhttpQueryLastModified  = 11
	winhttpQueryStatusCode    = 19
	winhttpQueryContentRange  = 53
	winhttpQueryETag          = 54
	winhttpQueryFlagNumber    = 0x20000000

	winhttpOptionRedirectPolicy                = 88
	winhttpRedirectPolicyDisallowHTTPSToHTTP   = 1

	aicsiyUninstallSubKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{8F6B2D59-4C7A-4A9E-9D1C-5E7A8F2A1C01}_is1`
)

func setWinHTTPRedirectPolicy(hSess uintptr) {
	if hSess == 0 || procWinHttpSetOption.Find() != nil {
		return
	}
	policy := uint32(winhttpRedirectPolicyDisallowHTTPSToHTTP)
	_, _, _ = procWinHttpSetOption.Call(
		hSess,
		winhttpOptionRedirectPolicy,
		uintptr(unsafe.Pointer(&policy)),
		uintptr(unsafe.Sizeof(policy)),
	)
}

func resolveInnoScopeFromState(exeDir string, hasMachine bool, machineLoc string, hasUser bool, userLoc string) string {
	cleanExe := filepath.Clean(strings.TrimSpace(exeDir))
	normLoc := func(s string) string {
		s = strings.Trim(strings.TrimSpace(s), `"`)
		if s == "" {
			return ""
		}
		return filepath.Clean(s)
	}
	if cleanExe != "" && cleanExe != "." {
		if hasMachine {
			if loc := normLoc(machineLoc); loc != "" && strings.EqualFold(loc, cleanExe) {
				return "/ALLUSERS"
			}
		}
		if hasUser {
			if loc := normLoc(userLoc); loc != "" && strings.EqualFold(loc, cleanExe) {
				return "/CURRENTUSER"
			}
		}
	}
	if hasMachine && !hasUser {
		return "/ALLUSERS"
	}
	if hasUser && !hasMachine {
		return "/CURRENTUSER"
	}
	return ""
}

func isAicsiyUpdateInstallerPath(absPath, updateDir string) bool {
	if absPath == "" || updateDir == "" {
		return false
	}
	if !sameCleanPath(filepath.Dir(absPath), updateDir) {
		return false
	}
	low := strings.ToLower(filepath.Base(absPath))
	return strings.HasPrefix(low, "aicsiy-") && strings.HasSuffix(low, "-setup.exe")
}

// innoInstallerScopeArgsForFile preserves the active Inno Setup install scope (/ALLUSERS vs
// /CURRENTUSER) when relaunching a downloaded aicsiy setup package from UpdateDownloadDir(),
// including in-place upgrades from an emulated x64 install to a native ARM64 install.
func innoInstallerScopeArgsForFile(absPath string) string {
	if !isAicsiyUpdateInstallerPath(absPath, UpdateDownloadDir()) {
		return ""
	}
	var exeDir string
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir = filepath.Dir(exe)
	}
	hasMachine := regKeyExists(hkeyLocalMachine, aicsiyUninstallSubKey)
	machineLoc, _ := regQueryString(hkeyLocalMachine, aicsiyUninstallSubKey, "InstallLocation")
	hasUser := regKeyExists(hkeyCurrentUser, aicsiyUninstallSubKey)
	userLoc, _ := regQueryString(hkeyCurrentUser, aicsiyUninstallSubKey, "InstallLocation")
	return resolveInnoScopeFromState(exeDir, hasMachine, machineLoc, hasUser, userLoc)
}

// resolveEnvProxy inspects HTTPS_PROXY/HTTP_PROXY (and NO_PROXY) environment variables so users
// running behind corporate/dev CLI proxies work seamlessly alongside Windows system proxy.
func resolveEnvProxy(parsed parsedHTTPURL) (proxyHostPort string, ok bool) {
	if envProxyBypassed(parsed.host) {
		return "", false
	}
	var raw string
	if parsed.secure {
		raw = firstNonEmptyEnv("HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy")
	} else {
		raw = firstNonEmptyEnv("HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	// Strip optional http:// or https:// scheme; WinHTTP named proxy accepts "host:port".
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "http://"):
		raw = raw[7:]
	case strings.HasPrefix(low, "https://"):
		raw = raw[8:]
	case strings.Contains(raw, "://"):
		// Unsupported proxy scheme for WinHTTP (e.g. socks5://) -> fall back to OS proxy.
		return "", false
	}
	if slash := strings.IndexAny(raw, "/?#"); slash >= 0 {
		raw = raw[:slash]
	}
	// Reject embedded credentials or whitespace.
	if raw == "" || strings.ContainsAny(raw, "@ \t\r\n") {
		return "", false
	}
	return raw, true
}

func firstNonEmptyEnv(names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v
		}
	}
	return ""
}

func envProxyBypassed(host string) bool {
	noProxy := strings.TrimSpace(firstNonEmptyEnv("NO_PROXY", "no_proxy"))
	if noProxy == "" {
		return false
	}
	h := strings.ToLower(strings.Trim(host, "[]"))
	for _, tok := range strings.Split(noProxy, ",") {
		p := strings.ToLower(strings.TrimSpace(tok))
		if p == "" {
			continue
		}
		if p == "*" {
			return true
		}
		if colon := strings.LastIndexByte(p, ':'); colon > 0 && !strings.Contains(p[:colon], ":") {
			p = p[:colon]
		}
		p = strings.Trim(p, "[]")
		if p == h {
			return true
		}
		trimmed := strings.TrimPrefix(p, ".")
		if trimmed != "" && (h == trimmed || strings.HasSuffix(h, "."+trimmed)) {
			return true
		}
	}
	return false
}

func openWinHTTPSession(uaPtr *uint16, parsed parsedHTTPURL) (uintptr, error) {
	if proxy, ok := resolveEnvProxy(parsed); ok {
		if proxyPtr, err := syscall.UTF16PtrFromString(proxy); err == nil {
			bypassPtr, _ := syscall.UTF16PtrFromString("<local>")
			hSess, _, _ := procWinHttpOpen.Call(
				uintptr(unsafe.Pointer(uaPtr)),
				winhttpAccessTypeNamedProxy,
				uintptr(unsafe.Pointer(proxyPtr)),
				uintptr(unsafe.Pointer(bypassPtr)),
				0,
			)
			if hSess != 0 {
				return hSess, nil
			}
		}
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
		return 0, fmt.Errorf("WinHttpOpen: %w", lastErr)
	}
	return hSess, nil
}

func winhttpQueryStringHeader(hReq uintptr, infoLevel uint32) string {
	var buf [256]uint16
	cb := uint32(len(buf) * 2)
	ok, _, _ := procWinHttpQueryHeaders.Call(
		hReq,
		uintptr(infoLevel),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&cb)),
		0,
	)
	if ok == 0 || cb < 2 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:cb/2]))
}

func winhttpAddHeaderLine(hReq uintptr, line string) error {
	hdrUTF16, err := syscall.UTF16FromString(line + "\r\n")
	if err != nil {
		return err
	}
	if len(hdrUTF16) <= 1 {
		return nil
	}
	ok, _, lastErr := procWinHttpAddHeaders.Call(
		hReq,
		uintptr(unsafe.Pointer(&hdrUTF16[0])),
		uintptr(len(hdrUTF16)-1),
		winhttpAddReqFlagAdd|winhttpAddReqFlagReplace,
	)
	if ok == 0 {
		return fmt.Errorf("WinHttpAddRequestHeaders: %w", lastErr)
	}
	return nil
}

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

	hSess, err := openWinHTTPSession(uaPtr, parsed)
	if err != nil {
		return 0, nil, err
	}
	defer procWinHttpCloseHandle.Call(hSess)

	setWinHTTPRedirectPolicy(hSess)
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
	// Read up to maxBytes+1 so responses exceeding maxBytes return an explicit error
	// instead of silently truncating.
	limit := maxBytes + 1
	for int64(len(body)) < limit {
		if cerr := ctx.Err(); cerr != nil {
			return int(statusCode), nil, cerr
		}
		rem := limit - int64(len(body))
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
	if int64(len(body)) > maxBytes {
		return int(statusCode), nil, fmt.Errorf("response body exceeds %d byte limit", maxBytes)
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

	// Prefer deterministic .part file so HTTP Range resume works across retries; if an earlier
	// canceled WinHTTP goroutine still holds the file handle on Windows, fall back cleanly to
	// a unique temp .part file from byte 0.
	partPath := downloadPartPath(destPath)
	resumable := true
	if f, oerr := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY, 0o644); oerr != nil {
		tmp, terr := os.CreateTemp(filepath.Dir(destPath), ".aicsiy-dl-*.part")
		if terr != nil {
			return terr
		}
		partPath = tmp.Name()
		_ = tmp.Close()
		resumable = false
	} else {
		_ = f.Close()
	}

	var mu sync.Mutex
	abandoned := false
	errCh := make(chan error, 1)
	go func() {
		dlErr := winhttpDownloadSync(ctx, endpoint, parsed, userAgent, destPath, partPath, resumable, expectedSize, maxBytes, onProgress)
		mu.Lock()
		if abandoned || dlErr != nil || ctx.Err() != nil {
			mu.Unlock()
			if !resumable {
				_ = os.Remove(partPath)
			}
			if dlErr == nil {
				dlErr = ctx.Err()
			}
			errCh <- dlErr
			return
		}
		_ = os.Remove(destPath)
		renErr := os.Rename(partPath, destPath)
		if renErr != nil {
			if !resumable {
				_ = os.Remove(partPath)
			}
		} else if resumable {
			_ = os.Remove(downloadResumeMetaPath(destPath))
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

func winhttpDownloadSync(ctx context.Context, endpoint string, parsed parsedHTTPURL, userAgent, destPath, partPath string, resumable bool, expectedSize, maxBytes int64, onProgress func(downloaded, total int64)) error {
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

	hSess, err := openWinHTTPSession(uaPtr, parsed)
	if err != nil {
		return err
	}
	defer procWinHttpCloseHandle.Call(hSess)

	setWinHTTPRedirectPolicy(hSess)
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

	// Determine whether we can send an HTTP Range resume request for an existing .part file.
	var resumeOffset int64
	var resumeIfRange string
	if resumable {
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
	}

	for attempt := 0; attempt < 2; attempt++ {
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

		if resumeOffset > 0 {
			if err := winhttpAddHeaderLine(hReq, fmt.Sprintf("Range: bytes=%d-", resumeOffset)); err != nil {
				procWinHttpCloseHandle.Call(hReq)
				return err
			}
			if resumeIfRange != "" {
				_ = winhttpAddHeaderLine(hReq, "If-Range: "+resumeIfRange)
			}
		}

		if err := ctx.Err(); err != nil {
			procWinHttpCloseHandle.Call(hReq)
			return err
		}
		ok, _, lastErr := procWinHttpSendRequest.Call(hReq, 0, 0, 0, 0, 0, 0)
		if ok == 0 {
			procWinHttpCloseHandle.Call(hReq)
			return fmt.Errorf("WinHttpSendRequest: %w", lastErr)
		}
		if err := ctx.Err(); err != nil {
			procWinHttpCloseHandle.Call(hReq)
			return err
		}
		ok, _, lastErr = procWinHttpRecvResponse.Call(hReq, 0)
		if ok == 0 {
			procWinHttpCloseHandle.Call(hReq)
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
			procWinHttpCloseHandle.Call(hReq)
			return fmt.Errorf("WinHttpQueryHeaders: %w", lastErr)
		}

		if statusCode == 416 && resumeOffset > 0 && attempt == 0 {
			// Stale/oversized .part -> discard and retry from byte 0.
			procWinHttpCloseHandle.Call(hReq)
			resumeOffset = 0
			resumeIfRange = ""
			clearDownloadResumeArtifacts(destPath)
			continue
		}

		resuming := false
		total := expectedSize
		var downloaded int64
		if statusCode == 206 && resumeOffset > 0 {
			cr := winhttpQueryStringHeader(hReq, winhttpQueryContentRange)
			start, _, rangeTotal, crOK := parseContentRangeHeader(cr)
			if !crOK || start != resumeOffset {
				procWinHttpCloseHandle.Call(hReq)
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
		} else if statusCode != 200 {
			procWinHttpCloseHandle.Call(hReq)
			return fmt.Errorf("HTTP %d", statusCode)
		}

		if !resuming {
			if clStr := winhttpQueryStringHeader(hReq, winhttpQueryContentLength); clStr != "" {
				if parsedLen, perr := strconv.ParseInt(clStr, 10, 64); perr == nil && parsedLen > 0 {
					total = parsedLen
				}
			}
		}
		if total > maxBytes {
			procWinHttpCloseHandle.Call(hReq)
			clearDownloadResumeArtifacts(destPath)
			return fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
		}

		if resumable {
			etag := winhttpQueryStringHeader(hReq, winhttpQueryETag)
			lastMod := winhttpQueryStringHeader(hReq, winhttpQueryLastModified)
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
		}

		openFlags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if resuming {
			openFlags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		out, err := os.OpenFile(partPath, openFlags, 0o644)
		if err != nil {
			procWinHttpCloseHandle.Call(hReq)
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
			var nRead uint32
			ok, _, lastErr = procWinHttpReadData.Call(
				hReq,
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(len(buf)),
				uintptr(unsafe.Pointer(&nRead)),
			)
			if ok == 0 {
				loopErr = fmt.Errorf("WinHttpReadData: %w", lastErr)
				break
			}
			if nRead == 0 {
				break
			}
			downloaded += int64(nRead)
			if downloaded > maxBytes {
				loopErr = fmt.Errorf("release asset exceeds %d MiB limit", maxBytes/(1024*1024))
				clearDownloadResumeArtifacts(destPath)
				break
			}
			if _, err := out.Write(buf[:nRead]); err != nil {
				loopErr = err
				break
			}
			if onProgress != nil && time.Since(lastNotify) >= 60*time.Millisecond {
				lastNotify = time.Now()
				onProgress(downloaded, total)
			}
		}
		closeErr := out.Close()
		procWinHttpCloseHandle.Call(hReq)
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
