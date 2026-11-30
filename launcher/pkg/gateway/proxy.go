package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	errRemoteRedirect = errors.New("room response redirect blocked")
	errRemoteDocument = errors.New("room response document blocked")
)

// sandboxPolicy is attached to every non-101 proxied HTTP response. Even a
// response with a missing or overlooked document MIME type cannot become an
// active document at the local 127.0.0.1 origin.
const sandboxPolicy = "sandbox; default-src 'none'; base-uri 'none'; form-action 'none'"

// strippedResponseHeaders are response headers a remote room must never be
// able to attach to the local trusted origin. In particular:
//   - Location/Content-Location/Refresh: redirects would otherwise be resolved
//     against 127.0.0.1 and could move the trusted page;
//   - CORS/reporting/Clear-Site-Data/Alt-Svc: remote-supplied browser policy
//     that could weaken or clear the local origin;
//   - Set-Cookie: local authentication must never be overwritten by the room.
var strippedResponseHeaders = []string{
	"Set-Cookie",
	"Set-Cookie2",
	"Location",
	"Content-Location",
	"Refresh",
	"Access-Control-Allow-Origin",
	"Access-Control-Allow-Credentials",
	"Access-Control-Allow-Methods",
	"Access-Control-Allow-Headers",
	"Access-Control-Expose-Headers",
	"Access-Control-Max-Age",
	"Access-Control-Request-Method",
	"Access-Control-Request-Headers",
	"Timing-Allow-Origin",
	"Clear-Site-Data",
	"Alt-Svc",
	"Report-To",
	"Reporting-Endpoints",
	"NEL",
	"Content-Security-Policy-Report-Only",
}

// hopByHopSafeHeader lists request headers that carry the local page's
// identity or proxy chain details. They are never forwarded to the room.
var strippedRequestHeaders = []string{
	"Cookie",
	"Cookie2",
	"Origin",
	"Referer",
	"Authorization",
	"Proxy-Authorization",
	"Forwarded",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Real-Ip",
	"Sec-Fetch-Site",
	"Sec-Fetch-Mode",
	"Sec-Fetch-Dest",
	"Sec-Fetch-User",
	"Sec-WebSocket-Origin",
}

// roomTransport talks to exactly one explicitly chosen room. HTTP/1.1 is
// forced so the WebSocket upgrade works through proxies and Cloudflare.
func roomTransport(proxyURL *url.URL) *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		ForceAttemptHTTP2:     false,
		// An empty TLSNextProto disables HTTP/2 negotiation, which cannot carry
		// a 101 Switching Protocols upgrade for the STOMP WebSocket.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}
}

func joinTargetPath(base, requestPath string) string {
	base = strings.TrimRight(base, "/")
	if requestPath == "" {
		requestPath = "/"
	}
	if !strings.HasPrefix(requestPath, "/") {
		requestPath = "/" + requestPath
	}
	if base == "" {
		return requestPath
	}
	return base + requestPath
}

// Describe the affected route, never the path, query, target or upstream text.
func routeKind(path string) string {
	switch strings.SplitN(strings.TrimPrefix(path, "/"), "/", 2)[0] {
	case "ws":
		return "实时连接"
	case "media", "radio":
		return "媒体"
	default:
		return "接口"
	}
}

func proxyFailure(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var timeout net.Error
	switch {
	case errors.Is(err, errRemoteRedirect):
		return "上游重定向被拦截"
	case errors.Is(err, errRemoteDocument):
		return "上游内容类型被拦截"
	case errors.As(err, &dns):
		return "DNS 解析失败"
	case errors.As(err, &cert):
		return "TLS 证书校验失败"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "请求超时"
	// Winsock returns WSA codes rather than the POSIX errno aliases.
	case errors.Is(err, syscall.ECONNREFUSED) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10061)):
		return "连接被拒绝"
	case errors.Is(err, syscall.ECONNRESET) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10054)):
		return "连接被重置"
	default:
		return "上游连接失败"
	}
}

// newRoomProxy forwards only the explicitly allowlisted room routes to the
// already-validated target. The local private session never leaves this
// computer and remote cookies never reach the local page.
func newRoomProxy(target, proxyURL *url.URL, log func(string)) *httputil.ReverseProxy {
	// Polling and automatic reconnects must not rotate away the first evidence.
	// Both key components come from bounded categories, never user input.
	var mu sync.Mutex
	seen := make(map[string]time.Time)
	report := func(r *http.Request, reason string) {
		if log == nil {
			return
		}
		path := r.URL.Path
		if r.URL.Host == target.Host {
			path = strings.TrimPrefix(path, strings.TrimRight(target.Path, "/"))
		}
		key := routeKind(path) + "：" + reason
		mu.Lock()
		now := time.Now()
		if now.Sub(seen[key]) < time.Minute {
			mu.Unlock()
			return
		}
		seen[key] = now
		mu.Unlock()
		log(key)
	}
	return &httputil.ReverseProxy{
		Transport: roomTransport(proxyURL),
		Rewrite: func(pr *httputil.ProxyRequest) {
			out := pr.Out
			out.URL.Scheme = target.Scheme
			out.URL.Host = target.Host
			out.URL.Path = joinTargetPath(target.Path, pr.In.URL.Path)
			out.URL.RawPath = ""
			out.URL.RawQuery = pr.In.URL.RawQuery
			out.Host = target.Host
			for _, header := range strippedRequestHeaders {
				out.Header.Del(header)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.Request != nil && (resp.StatusCode == 429 || (resp.StatusCode >= 500 && resp.StatusCode <= 599)) {
				report(resp.Request, "HTTP "+strconv.Itoa(resp.StatusCode))
			}
			for _, header := range strippedResponseHeaders {
				resp.Header.Del(header)
			}
			// The page is always served from the local JAR; proxied responses
			// must never be interpreted as a local document or script.
			resp.Header.Set("X-Content-Type-Options", "nosniff")
			if resp.StatusCode == http.StatusSwitchingProtocols {
				// The STOMP WebSocket upgrade has no document body. Leaving its
				// handshake response untouched keeps WS101 working.
				return nil
			}
			resp.Header.Set("Content-Security-Policy", sandboxPolicy)
			switch {
			case resp.StatusCode == http.StatusNotModified:
				// 304 has no body or Location and is a valid cache
				// revalidation; it must keep working.
				return nil
			case resp.StatusCode >= 300 && resp.StatusCode < 400:
				// Never hand a remote redirect back to the browser: a relative
				// Location would resolve against 127.0.0.1 and could invoke
				// local /local-account endpoints.
				return errRemoteRedirect
			case resp.Request != nil && resp.Request.Method == http.MethodHead:
				return nil
			case resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusResetContent:
				return nil
			case resp.ContentLength == 0:
				return nil
			}
			if strings.TrimSpace(resp.Header.Get("Content-Type")) == "" {
				// A body with no MIME type is never rendered as a document;
				// treat it as opaque bytes instead of rejecting the response.
				resp.Header.Set("Content-Type", "application/octet-stream")
				return nil
			}
			if !allowedProxyContentType(resp.Header.Get("Content-Type")) {
				return errRemoteDocument
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) && r.Context().Err() == nil {
				report(r, proxyFailure(err))
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", sandboxPolicy)
			message := "房间暂时无法连接，请检查网络或邀请链接"
			if errors.Is(err, errRemoteRedirect) || errors.Is(err, errRemoteDocument) {
				message = "房间返回了不受信任的内容，已阻止"
			}
			writeJSONError(w, http.StatusBadGateway, message)
		},
		// Streaming audio and WebSocket traffic must not be buffered.
		FlushInterval: -1,
	}
}

// allowedProxyContentType is a positive whitelist for room responses. The API
// contract only needs JSON (+json), plain-text lyrics, binary audio/video,
// bitmap images (SVG can run script and is explicitly excluded) and byte
// ranges. Anything else (HTML, JS, SVG, XML, CSS, malformed types) is treated
// as an executable document and blocked, even if the user navigates to it
// directly at the local trusted origin. A body with no Content-Type is handled
// separately as application/octet-stream.
func allowedProxyContentType(contentType string) bool {
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch mediaType {
	case "application/json", "text/json", "text/plain", "application/octet-stream",
		"multipart/byteranges":
		return true
	}
	if strings.HasSuffix(mediaType, "+json") {
		return true
	}
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") {
		return true
	}
	if strings.HasPrefix(mediaType, "image/") {
		// Bitmap covers are fine; any SVG variant is an active document.
		return !strings.Contains(mediaType, "svg")
	}
	return false
}

// proxyPath reports whether path belongs to the room's actual routes. The
// allowlist mirrors the Java controllers: /api/** (including /api/auth and
// /api/admin), the STOMP endpoint /ws, the live audio /radio/stream and the
// local cache handler /media/** (cached_media on disk). HTML, JavaScript and
// everything else always come from the local JAR.
func proxyPath(path string) bool {
	switch {
	case path == "/api" || strings.HasPrefix(path, "/api/"):
		return true
	case path == "/ws" || strings.HasPrefix(path, "/ws/"):
		return true
	case path == "/radio" || strings.HasPrefix(path, "/radio/"):
		return true
	case path == "/media" || strings.HasPrefix(path, "/media/"):
		return true
	default:
		return false
	}
}
