// Package gateway runs a private loopback companion page for the launcher.
//
// It serves the trusted web UI from the local server.jar and proxies only the
// room's real routes (/api, /ws, /radio, /media) to exactly one explicitly
// chosen room. Personal-account endpoints are always handled locally, and the
// personal credential never leaves the computer.
package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"launcher/pkg/branding"
	"launcher/pkg/personal"
	"launcher/pkg/profile"
)

const (
	// BootstrapPath is the one-time entry point. It is the only path the
	// launcher ever hands to a browser or to the desktop player window.
	BootstrapPath     = "/__mp/bootstrap"
	defaultTicketTTL  = 2 * time.Minute
	sessionTTL        = 12 * time.Hour
	maxAccountBody    = 64 << 10
	accountCallLimit  = 30 * time.Second
	defaultListenHost = "127.0.0.1"
)

// Account is the local personal-account service. *personal.Store implements it.
type Account interface {
	Status(context.Context) (personal.Status, error)
	StartQR(context.Context) (personal.QR, error)
	PollQR(context.Context) (personal.Check, error)
	CancelQR()
	Logout(context.Context) error
	Liked(context.Context, int64) (bool, error)
	SetLike(context.Context, string, bool) (bool, error)
}

// Options configures a gateway instance.
type Options struct {
	// Target is the already-parsed room base (local Java or a remote room).
	Target *url.URL
	// Assets is the trusted local web UI.
	Assets *Assets
	// Account may be nil when the personal store is unavailable.
	Account Account
	// Nickname holds the host's shared preferred player nickname. It is
	// independent from Account and every room's localStorage. Nil makes the
	// endpoint read empty and reject writes without affecting room access.
	Nickname *NicknameStore
	Volume   *profile.VolumeStore
	// RoomProxy is the OS-selected forward proxy for this friend room only.
	RoomProxy *url.URL
	// Log receives sanitized messages only (never tickets or cookies).
	Log func(string)
	// Now and TicketTTL are optional determinism seams for tests.
	Now       func() time.Time
	TicketTTL time.Duration
	// Port is the saved stable loopback port for this room. Zero picks an
	// ephemeral port (first visit); a non-zero port that cannot be bound is
	// reported as ErrPortInUse instead of silently changing origin.
	Port int
}

// ErrPortInUse means the requested port could not be bound. The launcher can
// recover by allocating a new origin and reserving the previous one.
var ErrPortInUse = errors.New("本机页面端口被占用")

// Gateway is one loopback listener bound to one room target.
type Gateway struct {
	target   *url.URL
	assets   *Assets
	account  Account
	nickname *NicknameStore
	volume   *profile.VolumeStore
	proxy    http.Handler
	log      func(string)
	now      func() time.Time
	ttl      time.Duration

	srv *http.Server
	ln  net.Listener
	// origin is the exact allowed browser origin, e.g. http://127.0.0.1:52341.
	origin string
	port   int

	// cookieName is unique per gateway instance and per port. Because browsers
	// share cookies across ports on 127.0.0.1, sharing a fixed name would let
	// another local room gateway receive this page's session cookie.
	cookieName string

	mu       sync.Mutex
	entry    string
	ticket   string
	expires  time.Time
	sessions map[string]time.Time
	conns    map[net.Conn]struct{}
	stopped  bool
}

// Start binds the gateway to the requested loopback port or a free one.
func Start(opts Options) (*Gateway, error) {
	if err := ValidateTarget(opts.Target); err != nil {
		return nil, err
	}
	if opts.Assets.Empty() {
		return nil, fmt.Errorf("本机网页组件不可用")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.TicketTTL
	if ttl <= 0 {
		ttl = defaultTicketTTL
	}
	logf := opts.Log
	if logf == nil {
		logf = func(string) {}
	}
	ticket, err := randomToken()
	if err != nil {
		return nil, fmt.Errorf("无法生成访问凭证")
	}
	cookieSuffix, err := randomHex(6)
	if err != nil {
		return nil, fmt.Errorf("无法生成访问凭证")
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("本机页面端口无效")
	}
	listenAddress := net.JoinHostPort(defaultListenHost, "0")
	if opts.Port > 0 {
		listenAddress = net.JoinHostPort(defaultListenHost, strconv.Itoa(opts.Port))
	}
	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		if opts.Port > 0 {
			return nil, fmt.Errorf("%w：端口 %d", ErrPortInUse, opts.Port)
		}
		return nil, fmt.Errorf("无法打开本机网页端口")
	}
	port := listener.Addr().(*net.TCPAddr).Port
	g := &Gateway{
		target:     opts.Target,
		assets:     opts.Assets,
		account:    opts.Account,
		nickname:   opts.Nickname,
		volume:     opts.Volume,
		log:        logf,
		now:        now,
		ttl:        ttl,
		ln:         listener,
		port:       port,
		origin:     "http://" + net.JoinHostPort(defaultListenHost, strconv.Itoa(port)),
		cookieName: "mp_gw_" + cookieSuffix,
		ticket:     ticket,
		expires:    now().Add(ttl),
		sessions:   make(map[string]time.Time),
		conns:      make(map[net.Conn]struct{}),
	}
	g.proxy = newRoomProxy(opts.Target, opts.RoomProxy, logf)
	g.srv = &http.Server{
		Handler:           http.HandlerFunc(g.handle),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnContext:       g.trackConn,
		ConnState:         g.connState,
	}
	go func() {
		if err := g.srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			g.log("[ERROR] 本机页面服务已停止")
		}
	}()
	return g, nil
}

// Port is the ephemeral loopback port.
func (g *Gateway) Port() int { return g.port }

// Origin is the exact browser origin this instance accepts.
func (g *Gateway) Origin() string { return g.origin }

// SetRoomEntry controls the trusted page's wording only. Both kinds of room
// use a loopback gateway. Neither this hint nor the URL grants admin rights.
func (g *Gateway) SetRoomEntry(mode string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entry = mode
}

// BootstrapURL is the current one-time URL. It is never logged.
func (g *Gateway) BootstrapURL() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.ticket == "" {
		return ""
	}
	return g.origin + BootstrapPath + "?t=" + g.ticket
}

// NewBootstrapURL rotates a fresh single-use browser ticket. Reopening the
// page reuses the same gateway (and therefore the same origin and room
// storage) without restarting it.
func (g *Gateway) NewBootstrapURL() string { return g.newTicketURL(false) }

// NewWindowBootstrapURL rotates a fresh single-use ticket for the desktop
// player window. The extra marker makes the bootstrap answer with a
// same-origin hop page instead of a redirect: the window starts on the Wails
// shell origin, so a follow-up navigation initiated by the bootstrap page
// itself is same-site and carries the Strict session cookie.
func (g *Gateway) NewWindowBootstrapURL() string { return g.newTicketURL(true) }

func (g *Gateway) newTicketURL(window bool) string {
	ticket, err := randomToken()
	if err != nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return ""
	}
	g.ticket = ticket
	g.expires = g.now().Add(g.ttl)
	raw := g.origin + BootstrapPath + "?t=" + ticket
	if window {
		raw += "&window=1"
	}
	return raw
}

// Stop closes the listener, every accepted connection (including hijacked
// WebSocket connections), and forgets all tickets and sessions.
func (g *Gateway) Stop() error {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return nil
	}
	g.stopped = true
	g.ticket = ""
	g.expires = time.Time{}
	g.sessions = nil
	conns := make([]net.Conn, 0, len(g.conns))
	for conn := range g.conns {
		conns = append(conns, conn)
	}
	g.conns = make(map[net.Conn]struct{})
	g.mu.Unlock()
	err := g.srv.Close()
	for _, conn := range conns {
		_ = conn.Close()
	}
	return err
}

func (g *Gateway) trackConn(ctx context.Context, conn net.Conn) context.Context {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		_ = conn.Close()
		return ctx
	}
	g.conns[conn] = struct{}{}
	g.mu.Unlock()
	return ctx
}

func (g *Gateway) connState(conn net.Conn, state http.ConnState) {
	if state != http.StateClosed {
		return
	}
	g.mu.Lock()
	delete(g.conns, conn)
	g.mu.Unlock()
}

func (g *Gateway) handle(w http.ResponseWriter, r *http.Request) {
	profileRequest := r.URL.Path == NicknamePath || r.URL.Path == VolumePath
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.Path == "/local-account" || strings.HasPrefix(r.URL.Path, "/local-account/") ||
		profileRequest {
		// Local account and profile endpoints are never cacheable, including
		// their errors.
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
	}
	if !g.allowedHost(r.Host) {
		writeJSONError(w, http.StatusForbidden, "只允许在本机打开页面")
		return
	}
	if r.URL.Path == BootstrapPath {
		g.handleBootstrap(w, r)
		return
	}
	if profileRequest {
		// Shared preferences are handled here, never proxied. They still need
		// the same loopback Origin and private session as every other local
		// endpoint; a remote room cannot read or change it.
		if !g.originAllowed(r) {
			writeJSONError(w, http.StatusForbidden, "请求来源不被允许")
			return
		}
		if !g.hasSession(r) {
			writeJSONError(w, http.StatusUnauthorized, "请从启动器重新打开本机页面")
			return
		}
		if r.URL.Path == VolumePath {
			g.handleVolume(w, r)
		} else {
			g.handleNickname(w, r)
		}
		return
	}
	if r.URL.Path == "/__mp" || strings.HasPrefix(r.URL.Path, "/__mp/") {
		http.NotFound(w, r)
		return
	}
	if !g.originAllowed(r) {
		writeJSONError(w, http.StatusForbidden, "请求来源不被允许")
		return
	}
	if !g.hasSession(r) {
		writeJSONError(w, http.StatusUnauthorized, "请从启动器重新打开本机页面")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/local-account/") {
		g.handleAccount(w, r)
		return
	}
	if proxyPath(r.URL.Path) {
		g.proxy.ServeHTTP(w, r)
		return
	}
	g.mu.Lock()
	entry := g.entry
	g.mu.Unlock()
	g.assets.serve(w, r, entry)
}

func (g *Gateway) allowedHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	port := strconv.Itoa(g.port)
	return host == net.JoinHostPort(defaultListenHost, port) || host == "localhost:"+port
}

// originAllowed rejects cross-site and DNS-rebinding style requests. Unsafe
// methods must carry a same-origin Origin; every gateway API is also protected
// by the HttpOnly, SameSite=Strict session cookie.
func (g *Gateway) originAllowed(r *http.Request) bool {
	if site := strings.ToLower(r.Header.Get("Sec-Fetch-Site")); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		return origin == g.origin
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	// Programmatic requests cannot prove same-origin; only the browser UI,
	// which always sends Origin on unsafe methods, may change state.
	return false
}

func (g *Gateway) hasSession(r *http.Request) bool {
	cookie, err := r.Cookie(g.cookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped || g.sessions == nil {
		return false
	}
	created, ok := g.sessions[cookie.Value]
	if !ok {
		return false
	}
	if g.now().Sub(created) > sessionTTL {
		delete(g.sessions, cookie.Value)
		return false
	}
	return true
}

func (g *Gateway) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != g.origin {
		writeJSONError(w, http.StatusForbidden, "请求来源不被允许")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	values := r.URL.Query()
	window := values.Get("window") == "1"
	switch {
	case values.Get("t") == "":
		writeJSONError(w, http.StatusForbidden, "本机页面链接无效")
		return
	case window:
		// The window marker is optional and, when present, must be the only
		// extra parameter. Anything else is rejected before the ticket is used.
		if len(values) != 2 || len(values["t"]) != 1 || len(values["window"]) != 1 {
			writeJSONError(w, http.StatusForbidden, "本机页面链接无效")
			return
		}
	case len(values) != 1 || len(values["t"]) != 1:
		writeJSONError(w, http.StatusForbidden, "本机页面链接无效")
		return
	}
	presented := values.Get("t")
	g.mu.Lock()
	valid := !g.stopped && g.ticket != "" && !g.now().After(g.expires) &&
		subtle.ConstantTimeCompare([]byte(presented), []byte(g.ticket)) == 1
	if valid {
		g.ticket = ""
		g.expires = time.Time{}
	}
	g.mu.Unlock()
	if !valid {
		writeJSONError(w, http.StatusForbidden, "本机页面链接已失效，请从启动器重新打开")
		return
	}
	session, err := randomToken()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "无法打开本机页面")
		return
	}
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		writeJSONError(w, http.StatusForbidden, "本机页面已关闭")
		return
	}
	g.sessions[session] = g.now()
	g.mu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name:     g.cookieName,
		Value:    session,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(sessionTTL / time.Second),
	})
	if window {
		// A window that started on the Wails shell origin cannot send the
		// Strict session cookie on a redirect from that cross-site context.
		// Navigate from this local page instead: the follow-up request is
		// same-origin, so the cookie and Sec-Fetch-Site checks both pass.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, bootstrapHopHTML)
		return
	}
	// The ticket disappears here: the redirect target contains no query.
	w.Header().Set("Location", "/")
	w.WriteHeader(http.StatusSeeOther)
}

// bootstrapHopHTML is served only for the desktop player window. It has no
// content of its own: it immediately continues to the trusted UI at the same
// origin, which is what makes the Strict session cookie valid there.
const bootstrapHopHTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>ListenTogether · 一起听</title>
<link rel="icon" type="image/svg+xml" href="` + branding.Favicon + `">
<style>html,body{height:100%;margin:0;background:#f9fafb;color:#6b7280;font-family:system-ui,"Microsoft YaHei",sans-serif}body{display:flex;align-items:center;justify-content:center}main{text-align:center}p{margin:0;font-size:14px;font-weight:700}</style>
</head><body><main><p>正在进入房间…</p></main><script>location.replace("/")</script></body></html>`

func (g *Gateway) handleAccount(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	if g.account == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "本机个人账号功能暂不可用")
		return
	}
	path := r.URL.Path
	switch path {
	case "/local-account/status":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		status, err := g.account.Status(ctx)
		if err != nil {
			writeAccountError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, status)
	case "/local-account/qr/start":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !g.accountJSON(w, r, &struct{}{}) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), accountCallLimit)
		defer cancel()
		qr, err := g.account.StartQR(ctx)
		if err != nil {
			writeAccountError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, qr)
	case "/local-account/qr/poll":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !g.accountJSON(w, r, &struct{}{}) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), accountCallLimit)
		defer cancel()
		check, err := g.account.PollQR(ctx)
		if err != nil {
			writeAccountError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, check)
	case "/local-account/qr/cancel":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !g.accountJSON(w, r, &struct{}{}) {
			return
		}
		g.account.CancelQR()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/local-account/logout":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		if !g.accountJSON(w, r, &struct{}{}) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := g.account.Logout(ctx); err != nil {
			writeAccountError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case "/local-account/like":
		switch r.Method {
		case http.MethodGet:
			raw := r.URL.Query().Get("id")
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 || raw != strconv.FormatInt(id, 10) {
				writeJSONError(w, http.StatusBadRequest, "歌曲编号无效")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), accountCallLimit)
			defer cancel()
			liked, err := g.account.Liked(ctx, id)
			if err != nil {
				writeAccountError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"liked": liked})
		case http.MethodPost:
			var body struct {
				ID    string `json:"id"`
				Liked *bool  `json:"liked"`
			}
			if !g.accountJSON(w, r, &body) {
				return
			}
			if body.Liked == nil {
				writeJSONError(w, http.StatusBadRequest, "缺少点赞状态")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), accountCallLimit)
			defer cancel()
			liked, err := g.account.SetLike(ctx, body.ID, *body.Liked)
			if err != nil {
				writeAccountError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"liked": liked})
		default:
			methodNotAllowed(w, "GET, POST")
		}
	default:
		http.NotFound(w, r)
	}
}

// accountJSON enforces a JSON content type when a body is present. Empty-body
// POSTs are accepted so the locked frontend contract keeps working.
func (g *Gateway) accountJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := decodeJSONBody(r, dst)
	switch {
	case err == nil:
		return true
	case errors.Is(err, errJSONRequired):
		writeJSONError(w, http.StatusUnsupportedMediaType, "请求需要使用 JSON 数据")
	case errors.Is(err, errJSONInvalid):
		writeJSONError(w, http.StatusBadRequest, "请求数据格式不正确")
	default:
		writeJSONError(w, http.StatusBadRequest, "请求数据无法读取")
	}
	return false
}

var (
	errJSONRequired = errors.New("json required")
	errJSONInvalid  = errors.New("json invalid")
)

func decodeJSONBody(r *http.Request, dst any) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(r.Header.Get("Content-Type")))
	if err != nil || mediaType != "application/json" {
		return errJSONRequired
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxAccountBody+1))
	if err != nil {
		return errJSONInvalid
	}
	if len(data) > maxAccountBody {
		return errJSONInvalid
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if json.Unmarshal(data, dst) != nil {
		return errJSONInvalid
	}
	return nil
}

func writeAccountError(w http.ResponseWriter, err error) {
	if errors.Is(err, personal.ErrNotLoggedIn) {
		writeJSONError(w, http.StatusConflict, "请先登录个人账号")
		return
	}
	writeJSONError(w, http.StatusBadGateway, "个人账号服务暂时不可用，请稍后重试")
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeJSONError(w, http.StatusMethodNotAllowed, "请求方式不支持")
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message": message})
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
