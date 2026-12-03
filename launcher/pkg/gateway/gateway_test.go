package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"launcher/pkg/personal"
)

type fakeAccount struct {
	mu          sync.Mutex
	status      personal.Status
	qr          personal.QR
	check       personal.Check
	err         error
	qrStarts    int
	qrPolls     int
	qrCancels   int
	logouts     int
	statusCalls int
	liked       map[int64]bool
	setLikeLog  []string
}

func (f *fakeAccount) Status(context.Context) (personal.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	return f.status, f.err
}
func (f *fakeAccount) StartQR(context.Context) (personal.QR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.qrStarts++
	return f.qr, f.err
}
func (f *fakeAccount) PollQR(context.Context) (personal.Check, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.qrPolls++
	return f.check, f.err
}
func (f *fakeAccount) CancelQR() {
	f.mu.Lock()
	f.qrCancels++
	f.mu.Unlock()
}
func (f *fakeAccount) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logouts++
	return f.err
}
func (f *fakeAccount) Liked(_ context.Context, id int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	return f.liked[id], nil
}
func (f *fakeAccount) SetLike(_ context.Context, id string, liked bool) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setLikeLog = append(f.setLikeLog, id+":"+strconv.FormatBool(liked))
	if f.err != nil {
		return false, f.err
	}
	parsed, _ := strconv.ParseInt(id, 10, 64)
	if f.liked == nil {
		f.liked = map[int64]bool{}
	}
	f.liked[parsed] = liked
	return liked, nil
}

func testAssets() *Assets {
	return NewAssets(map[string][]byte{
		"index.html":    []byte("<!doctype html><title>local-trusted</title>"),
		"assets/app.js": []byte("console.log('local-trusted')"),
		"icons/app.png": {0x89, 'P', 'N', 'G'},
	})
}

func startTestGateway(t *testing.T, target string, account Account, mutate func(*Options)) *Gateway {
	t.Helper()
	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	options := Options{Target: parsed, Assets: testAssets(), Account: account, Log: func(string) {}}
	if mutate != nil {
		mutate(&options)
	}
	instance, err := Start(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = instance.Stop() })
	return instance
}

func newPairClient(noRedirect bool) *http.Client {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	if noRedirect {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return client
}

func pair(t *testing.T, g *Gateway) *http.Client {
	t.Helper()
	client := newPairClient(true)
	resp, err := client.Get(g.BootstrapURL())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("bootstrap status = %d", resp.StatusCode)
	}
	return client
}

func do(t *testing.T, client *http.Client, method, rawURL, origin string, body io.Reader, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		t.Fatal(err)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readJSON(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}

func sessionCookie(t *testing.T, client *http.Client, g *Gateway) *http.Cookie {
	t.Helper()
	base, _ := url.Parse(g.Origin() + "/")
	for _, cookie := range client.Jar.Cookies(base) {
		if cookie.Name == g.cookieName {
			return cookie
		}
	}
	t.Fatal("gateway session cookie not found")
	return nil
}

func TestBootstrapIsPrivateSingleUseAndExpires(t *testing.T) {
	account := &fakeAccount{}
	g := startTestGateway(t, "http://127.0.0.1:1", account, nil)
	client := newPairClient(true)
	bootstrapURL := g.BootstrapURL()

	resp, err := client.Get(bootstrapURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if location := resp.Header.Get("Location"); location != "/" || strings.Contains(location, "t=") {
		t.Fatalf("unsafe redirect location %q", location)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Value == "" {
		t.Fatalf("unsafe session cookie: %+v", cookies)
	}
	if cookies[0].Name != g.cookieName || !strings.HasPrefix(g.cookieName, "mp_gw_") {
		t.Fatalf("cookie name not instance-unique: %q", cookies[0].Name)
	}
	if strings.Contains(resp.Header.Get("Location"), cookies[0].Value) {
		t.Fatal("session value leaked into the URL")
	}
	if g.BootstrapURL() != "" || strings.Contains(g.Origin(), cookies[0].Value) {
		t.Fatal("consumed ticket still offered")
	}
	// Reusing the bootstrap URL must fail: the ticket was consumed.
	reused, err := client.Get(bootstrapURL)
	if err != nil {
		t.Fatal(err)
	}
	reused.Body.Close()
	if reused.StatusCode != http.StatusForbidden {
		t.Fatalf("reused ticket status = %d", reused.StatusCode)
	}

	now := time.Unix(1_700_000_000, 0)
	expiring := startTestGateway(t, "http://127.0.0.1:1", account, func(o *Options) {
		o.Now = func() time.Time { return now }
		o.TicketTTL = time.Minute
	})
	bootstrap := expiring.BootstrapURL()
	now = now.Add(2 * time.Minute)
	expiredClient := newPairClient(true)
	expired, err := expiredClient.Get(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	expired.Body.Close()
	if expired.StatusCode != http.StatusForbidden {
		t.Fatalf("expired ticket status = %d", expired.StatusCode)
	}
}

func TestWindowBootstrapHopsSameOriginAndIsSingleUse(t *testing.T) {
	account := &fakeAccount{}
	g := startTestGateway(t, "http://127.0.0.1:1", account, nil)
	raw := g.NewWindowBootstrapURL()
	if raw == "" {
		t.Fatal("no window bootstrap URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != BootstrapPath || parsed.Query().Get("window") != "1" || parsed.Query().Get("t") == "" {
		t.Fatalf("unexpected window bootstrap URL: %s", raw)
	}

	client := newPairClient(true)
	resp, err := client.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `location.replace("/")`) {
		t.Fatalf("window bootstrap = %d %s", resp.StatusCode, body)
	}
	if contentType := resp.Header.Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("window bootstrap content type = %q", contentType)
	}
	if !strings.Contains(string(body), `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml;base64,`) ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "img-src data:;") {
		t.Fatal("window bootstrap did not serve an allowed inline SVG favicon")
	}
	if location := resp.Header.Get("Location"); location != "" {
		t.Fatalf("window bootstrap used a redirect: %q", location)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Value == "" {
		t.Fatalf("unsafe window session cookie: %+v", cookies)
	}
	if strings.Contains(raw, cookies[0].Value) {
		t.Fatal("session value leaked into the bootstrap URL")
	}

	// The hop continues inside the local origin, so the Strict cookie is sent.
	page, err := client.Get(g.Origin() + "/")
	if err != nil {
		t.Fatal(err)
	}
	pageBody, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(pageBody), "local-trusted") {
		t.Fatalf("hop page = %d %s", page.StatusCode, pageBody)
	}

	reused, err := client.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	reused.Body.Close()
	if reused.StatusCode != http.StatusForbidden {
		t.Fatalf("reused window ticket status = %d", reused.StatusCode)
	}
	// Reopening the same room mints a new one-time ticket on the same gateway.
	again := g.NewWindowBootstrapURL()
	if again == "" || again == raw {
		t.Fatal("window ticket was not rotated")
	}
}

func TestWindowBootstrapRejectsExtraParametersBeforeConsuming(t *testing.T) {
	g := startTestGateway(t, "http://127.0.0.1:1", &fakeAccount{}, nil)
	raw := g.NewWindowBootstrapURL()
	client := newPairClient(true)
	bad, err := client.Get(raw + "&extra=1")
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusForbidden {
		t.Fatalf("extra parameter status = %d", bad.StatusCode)
	}
	// The rejected request must not have consumed the ticket.
	ok, err := client.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	ok.Body.Close()
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("ticket consumed by invalid request: %d", ok.StatusCode)
	}
}

func TestRejectsForeignHostAndOrigin(t *testing.T) {
	account := &fakeAccount{qr: personal.QR{Image: "data:image/png;base64,AA==", Message: "ok"}}
	g := startTestGateway(t, "http://127.0.0.1:1", account, nil)
	client := pair(t, g)
	base := g.Origin()

	// Host validation defeats DNS rebinding: a foreign Host is rejected even
	// with a valid session cookie.
	req, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	req.Host = "evil.example:" + strconv.Itoa(g.Port())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host status = %d", resp.StatusCode)
	}

	// Cross-origin reads are rejected.
	resp = do(t, client, http.MethodGet, base+"/local-account/status", "http://evil.example", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin GET status = %d", resp.StatusCode)
	}

	// Account POSTs must be same-origin and carry the cookie.
	resp = do(t, client, http.MethodPost, base+"/local-account/qr/start", "http://127.0.0.1:"+strconv.Itoa(g.Port()+1), strings.NewReader("{}"), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPost, base+"/local-account/qr/start", "", strings.NewReader("{}"), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing Origin POST status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodGet, base+"/", base, nil, map[string]string{"Sec-Fetch-Site": "cross-site"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site fetch status = %d", resp.StatusCode)
	}
	account.mu.Lock()
	starts := account.qrStarts
	account.mu.Unlock()
	if starts != 0 {
		t.Fatalf("cross-origin request reached account API %d times", starts)
	}
	resp = do(t, client, http.MethodPost, base+"/local-account/qr/start", base, strings.NewReader("{}"), map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin POST status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	account.mu.Lock()
	starts = account.qrStarts
	account.mu.Unlock()
	if starts != 1 {
		t.Fatalf("same-origin POST did not reach account API")
	}
}

func TestLocalAccountRequiresSessionAndIsNotCors(t *testing.T) {
	account := &fakeAccount{status: personal.Status{Available: true, LoggedIn: true, Nickname: "测试账号", UserID: 42}}
	g := startTestGateway(t, "http://127.0.0.1:1", account, nil)
	base := g.Origin()

	anonymous := newPairClient(true)
	resp, err := anonymous.Get(base + "/local-account/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("open CORS header %q", got)
	}

	client := pair(t, g)
	resp = do(t, client, http.MethodGet, base+"/local-account/status", "", nil, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("paired status = %d", resp.StatusCode)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("missing no-store: %q", cache)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("open CORS header %q", got)
	}
	var status personal.Status
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if !status.Available || !status.LoggedIn || status.UserID != 42 || status.Nickname != "测试账号" {
		t.Fatalf("unexpected status: %+v", status)
	}

	resp = do(t, client, http.MethodOptions, base+"/local-account/status", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("OPTIONS status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("OPTIONS advertised CORS %q", got)
	}

	resp = do(t, client, http.MethodPost, base+"/local-account/qr/cancel", base, nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel status = %d", resp.StatusCode)
	}
	account.mu.Lock()
	cancels := account.qrCancels
	account.mu.Unlock()
	if cancels != 1 {
		t.Fatalf("cancel calls = %d", cancels)
	}
}

func TestAccountErrorsAndLikeShape(t *testing.T) {
	account := &fakeAccount{
		status: personal.Status{Available: true},
		qr:     personal.QR{Image: "data:image/png;base64,AA==", Message: "扫码"},
		check:  personal.Check{Code: 803, Message: "ok", Account: &personal.Status{Available: true, LoggedIn: true}},
		liked:  map[int64]bool{7: true},
	}
	g := startTestGateway(t, "http://127.0.0.1:1", account, nil)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodGet, base+"/local-account/like?id=7", "", nil, nil)
	var liked struct {
		Liked bool `json:"liked"`
	}
	readJSON(t, resp, &liked)
	if resp.StatusCode != http.StatusOK || !liked.Liked {
		t.Fatalf("GET like = %d %+v", resp.StatusCode, liked)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("like missing no-store: %q", cache)
	}

	// Bad ids never reach the account implementation.
	resp = do(t, client, http.MethodGet, base+"/local-account/like?id=abc", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad id status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPost, base+"/local-account/like", base, strings.NewReader(`{"id":"7"}`), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing liked status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPost, base+"/local-account/like", base, strings.NewReader(`{"id":"7","liked":false}`), map[string]string{"Content-Type": "text/plain"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON like status = %d", resp.StatusCode)
	}

	// Upstream failures stay opaque and keep the previous state.
	account.mu.Lock()
	account.err = fmt.Errorf("upstream secret body")
	account.mu.Unlock()
	resp = do(t, client, http.MethodGet, base+"/local-account/status", "", nil, nil)
	readJSON(t, resp, &liked)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("failed status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPost, base+"/local-account/like", base, strings.NewReader(`{"id":"7","liked":false}`), map[string]string{"Content-Type": "application/json"})
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || strings.Contains(string(body), "upstream secret") {
		t.Fatalf("unsafe failure response: %d %s", resp.StatusCode, body)
	}
	account.mu.Lock()
	stillLiked := account.liked[7]
	account.mu.Unlock()
	if !stillLiked {
		t.Fatal("failed like changed state")
	}
}

func TestTrustedStaticIsLocalAndRoomRoutesAreAllowlisted(t *testing.T) {
	var hits int32
	var mu sync.Mutex
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		mu.Lock()
		seen = append(seen, r.URL.Path)
		mu.Unlock()
		if r.URL.Path == "/api/config" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"authorName":"remote-room"}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>remote-malicious-html</html>")
	}))
	defer upstream.Close()
	account := &fakeAccount{status: personal.Status{Available: true}}
	g := startTestGateway(t, upstream.URL, account, nil)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodGet, base+"/", "", nil, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "local-trusted") || strings.Contains(string(body), "remote-malicious-html") {
		t.Fatalf("root not served from local assets: %d %s", resp.StatusCode, body)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("static request reached the remote room (%d hits)", hits)
	}

	resp = do(t, client, http.MethodGet, base+"/assets/app.js", "", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "local-trusted") {
		t.Fatalf("asset not local: %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("asset content type = %q", ct)
	}

	resp = do(t, client, http.MethodGet, base+"/room/deep/link", "", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "local-trusted") {
		t.Fatalf("SPA fallback not local: %d", resp.StatusCode)
	}

	resp = do(t, client, http.MethodGet, base+"/unknown.js", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown asset status = %d", resp.StatusCode)
	}

	resp = do(t, client, http.MethodGet, base+"/api/config?x=1", "", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "remote-room") {
		t.Fatalf("room API not proxied: %d %s", resp.StatusCode, body)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("room hits = %d", hits)
	}

	for _, path := range []string{"/cached_media/x", "/admin", "/wsfoo", "/apiary"} {
		resp = do(t, client, http.MethodGet, base+path, "", nil, nil)
		resp.Body.Close()
	}
	mu.Lock()
	calls := len(seen)
	paths := append([]string(nil), seen...)
	mu.Unlock()
	if calls != 1 || len(paths) != 1 || paths[0] != "/api/config" {
		t.Fatalf("unexpected proxied paths: %v", paths)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("non-allowlisted paths reached the room")
	}
}

func TestProxyNeverLeaksSessionAndDropsRemoteCookies(t *testing.T) {
	var mu sync.Mutex
	var upstreamCookie string
	var upstreamPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		upstreamCookie = r.Header.Get("Cookie")
		upstreamPath = r.URL.RequestURI()
		mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "mp_gw_evil", Value: "override", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	account := &fakeAccount{}
	g := startTestGateway(t, upstream.URL, account, nil)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodGet, base+"/api/config?x=1", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy status = %d", resp.StatusCode)
	}
	mu.Lock()
	sentCookie, sentPath := upstreamCookie, upstreamPath
	mu.Unlock()
	if sentCookie != "" {
		t.Fatalf("local session cookie leaked upstream: %q", sentCookie)
	}
	if len(resp.Cookies()) != 0 || resp.Header.Get("Set-Cookie") != "" {
		t.Fatalf("remote cookie reached the local page: %v", resp.Header.Values("Set-Cookie"))
	}
	if sentPath != "/api/config?x=1" {
		t.Fatalf("upstream path = %q", sentPath)
	}

	// Local authentication is untouched by the remote response.
	resp = do(t, client, http.MethodGet, base+"/local-account/status", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("local session damaged by remote cookie: %d", resp.StatusCode)
	}
}

func TestWebSocketAndAudioRangeAreProxied(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789"), 100)
	var sawCookie atomic.Value
	var sawRange atomic.Value
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			sawCookie.Store(r.Header.Get("Cookie"))
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				kind, data, err := conn.ReadMessage()
				if err != nil {
					return
				}
				if err := conn.WriteMessage(kind, data); err != nil {
					return
				}
			}
		case "/radio/stream":
			sawRange.Store(r.Header.Get("Range"))
			http.ServeContent(w, r, "stream.mp3", time.Time{}, bytes.NewReader(payload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	g := startTestGateway(t, upstream.URL, &fakeAccount{}, nil)
	client := pair(t, g)
	cookie := sessionCookie(t, client, g)
	wsURL := "ws://127.0.0.1:" + strconv.Itoa(g.Port()) + "/ws"
	header := http.Header{}
	header.Set("Origin", g.Origin())
	header.Set("Cookie", g.cookieName+"="+cookie.Value)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, handshake, err := dialer.Dial(wsURL, header)
	if err != nil {
		if handshake != nil {
			handshake.Body.Close()
		}
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteMessage(websocket.TextMessage, []byte("hello-room")); err != nil {
		t.Fatal(err)
	}
	_, message, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if string(message) != "hello-room" {
		t.Fatalf("echo = %q", message)
	}
	if value, _ := sawCookie.Load().(string); value != "" {
		t.Fatalf("session cookie leaked over WebSocket: %q", value)
	}

	req, _ := http.NewRequest(http.MethodGet, g.Origin()+"/radio/stream?key=synthetic", nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Range"); got != "bytes 10-19/1000" {
		t.Fatalf("content range = %q", got)
	}
	if !bytes.Equal(body, payload[10:20]) {
		t.Fatalf("range body = %v", body)
	}
	if value, _ := sawRange.Load().(string); value != "bytes=10-19" {
		t.Fatalf("range not forwarded: %q", value)
	}
}

func TestBasePathPreserved(t *testing.T) {
	var seen atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{}`)
	}))
	defer upstream.Close()
	g := startTestGateway(t, upstream.URL+"/room/", &fakeAccount{}, nil)
	client := pair(t, g)
	resp := do(t, client, http.MethodGet, g.Origin()+"/api/config?y=2", "", nil, nil)
	resp.Body.Close()
	if value, _ := seen.Load().(string); value != "/room/api/config?y=2" {
		t.Fatalf("base path not preserved: %q", value)
	}
}

func TestSessionsAreIsolatedPerInstance(t *testing.T) {
	g1 := startTestGateway(t, "http://127.0.0.1:1", &fakeAccount{}, nil)
	g2 := startTestGateway(t, "http://127.0.0.1:1", &fakeAccount{}, nil)
	client := pair(t, g1)
	cookie := sessionCookie(t, client, g1)
	if g1.cookieName == g2.cookieName {
		t.Fatal("cookie name is not unique per gateway instance")
	}
	req, _ := http.NewRequest(http.MethodGet, g2.Origin()+"/local-account/status", nil)
	req.AddCookie(&http.Cookie{Name: g2.cookieName, Value: cookie.Value})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("foreign session accepted: %d", resp.StatusCode)
	}
}

func TestStopClosesHTTPAndWebSockets(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	g := startTestGateway(t, upstream.URL, &fakeAccount{}, nil)
	client := pair(t, g)
	cookie := sessionCookie(t, client, g)
	header := http.Header{}
	header.Set("Origin", g.Origin())
	header.Set("Cookie", g.cookieName+"="+cookie.Value)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial("ws://127.0.0.1:"+strconv.Itoa(g.Port())+"/ws", header)
	if err != nil {
		t.Fatal(err)
	}
	port := g.Port()
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	if g.BootstrapURL() != "" {
		t.Fatal("stopped gateway still offers a bootstrap URL")
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("WebSocket survived gateway stop")
	}
	conn.Close()
	anon := newPairClient(true)
	if resp, err := anon.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("HTTP listener survived gateway stop")
	}
	if err := g.Stop(); err != nil {
		t.Fatalf("second stop: %v", err)
	}
}

func TestParseRoomBase(t *testing.T) {
	invalid := []string{
		"",
		"file:///C:/secret.html",
		"ftp://example.com/room",
		"https://user:pass@example.com/room",
		"https://example.com/room#token",
		"https://example.com/room?userToken=public",
		"http://",
		"//example.com/room",
		"https://example.com/a/../b",
		"not a url",
	}
	for _, raw := range invalid {
		if _, err := ParseRoomBase(raw); err == nil {
			t.Fatalf("accepted invalid room URL %q", raw)
		}
	}
	valid := map[string]string{
		// A standard root invite has an empty URL path and is accepted as "/".
		"https://abc.trycloudflare.com":    "",
		"https://abc.trycloudflare.com/":   "",
		"http://127.0.0.1:8080":            "",
		"http://127.0.0.1:8080/":           "",
		"https://friend.trycloudflare.com": "",
		"https://example.com/room/":        "/room",
		"http://127.0.0.1:8080/prefix":     "/prefix",
		"  https://example.com/base  ":     "/base",
	}
	for raw, wantPath := range valid {
		parsed, err := ParseRoomBase(raw)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if parsed.Path != wantPath {
			t.Fatalf("%q path = %q, want %q", raw, parsed.Path, wantPath)
		}
	}
}

func TestNilAccountStillAllowsRoomButNotPersonalAPI(t *testing.T) {
	g := startTestGateway(t, "http://127.0.0.1:1", nil, nil)
	client := pair(t, g)
	resp := do(t, client, http.MethodGet, g.Origin()+"/local-account/status", "", nil, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("nil account status = %d", resp.StatusCode)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("nil account missing no-store: %q", cache)
	}
	if !strings.Contains(string(body), "个人账号") {
		t.Fatalf("unexpected body %s", body)
	}
	if g.Origin() == "" {
		t.Fatal("gateway not running")
	}
}

func TestBootstrapTicketNeverAppearsInLogs(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	g := startTestGateway(t, "http://127.0.0.1:1", &fakeAccount{}, func(o *Options) {
		o.Log = func(line string) {
			mu.Lock()
			lines = append(lines, line)
			mu.Unlock()
		}
	})
	bootstrap := g.BootstrapURL()
	ticket := bootstrap[strings.LastIndex(bootstrap, "=")+1:]
	client := newPairClient(true)
	resp, err := client.Get(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ticket == "" {
		t.Fatal("missing ticket")
	}
	mu.Lock()
	joined := strings.Join(lines, "\n")
	mu.Unlock()
	if strings.Contains(joined, ticket) {
		t.Fatal("bootstrap ticket was logged")
	}
}

func TestProxyBlocksRemoteRedirectsAndDocuments(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/redirect":
			http.Redirect(w, r, "https://evil.example/phish", http.StatusFound)
		case "/api/relative":
			w.Header().Set("Location", "/local-account/status")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/api/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<html><script>alert('remote-html')</script></html>")
		case "/api/svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, `<svg onload="alert('remote-svg')"></svg>`)
		case "/api/js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, "alert('remote-js')")
		case "/api/lyric":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprint(w, "[00:01.00]歌词")
		case "/api/cover":
			w.Header().Set("Content-Type", "image/png")
			fmt.Fprint(w, "\x89PNG\r\n\x1a\nremote-cover")
		case "/api/nomime":
			// Force an explicitly empty Content-Type so net/http does not sniff
			// a text/html type from the script body.
			w.Header()["Content-Type"] = []string{""}
			fmt.Fprint(w, `<script>alert('no-mime')</script>`)
		case "/api/config":
			header := w.Header()
			header.Set("Content-Type", "application/json")
			header.Set("Access-Control-Allow-Origin", "*")
			header.Set("Access-Control-Allow-Credentials", "true")
			header.Set("Clear-Site-Data", `"storage"`)
			header.Set("Alt-Svc", `h3="evil.example:443"`)
			header.Set("Refresh", "0;url=https://evil.example")
			header.Set("Location", "https://evil.example")
			header.Set("Content-Location", "https://evil.example")
			header.Set("Report-To", `{"group":"evil"}`)
			header.Set("NEL", `{"report_to":"evil"}`)
			header.Set("Set-Cookie", "evil=1; Path=/")
			fmt.Fprint(w, `{"authorName":"remote-room"}`)
		case "/api/cache":
			w.WriteHeader(http.StatusNotModified)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	account := &fakeAccount{}
	g := startTestGateway(t, upstream.URL, account, nil)
	client := pair(t, g)
	base := g.Origin()

	for _, path := range []string{"/api/redirect", "/api/relative", "/api/html", "/api/svg", "/api/js"} {
		resp := do(t, client, http.MethodGet, base+path, "", nil, nil)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("%s status = %d", path, resp.StatusCode)
		}
		if location := resp.Header.Get("Location"); location != "" {
			t.Fatalf("%s leaked Location %q", path, location)
		}
		if strings.Contains(string(body), "remote-html") || strings.Contains(string(body), "remote-svg") || strings.Contains(string(body), "evil.example") {
			t.Fatalf("%s leaked remote content: %s", path, body)
		}
		if contentType := resp.Header.Get("Content-Type"); !strings.Contains(contentType, "application/json") {
			t.Fatalf("%s content type = %q", path, contentType)
		}
	}

	resp := do(t, client, http.MethodGet, base+"/api/config", "", nil, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "remote-room") {
		t.Fatalf("json proxy = %d %s", resp.StatusCode, body)
	}
	for _, header := range []string{
		"Set-Cookie", "Location", "Content-Location", "Refresh",
		"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials",
		"Clear-Site-Data", "Alt-Svc", "Report-To", "NEL",
	} {
		if value := resp.Header.Get(header); value != "" {
			t.Fatalf("/api/config leaked response header %s=%q", header, value)
		}
	}
	if nosniff := resp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("missing nosniff: %q", nosniff)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("missing sandbox CSP: %q", csp)
	}

	// A body with no Content-Type must be opaque bytes, not a local document;
	// CSP sandbox additionally prevents script execution if navigated.
	resp = do(t, client, http.MethodGet, base+"/api/nomime", "", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "no-mime") {
		t.Fatalf("no-MIME body = %d %s", resp.StatusCode, body)
	}
	if contentType := resp.Header.Get("Content-Type"); contentType != "application/octet-stream" {
		t.Fatalf("no-MIME content type = %q", contentType)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("no-MIME missing sandbox CSP: %q", csp)
	}
	if nosniff := resp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("no-MIME missing nosniff: %q", nosniff)
	}

	// Allowed non-JSON types survive: plain-text lyrics and bitmap covers.
	resp = do(t, client, http.MethodGet, base+"/api/lyric", "", nil, nil)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "歌词") {
		t.Fatalf("lyrics = %d %s", resp.StatusCode, body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") {
		t.Fatalf("lyrics missing sandbox CSP: %q", csp)
	}
	resp = do(t, client, http.MethodGet, base+"/api/cover", "", nil, nil)
	cover, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(cover), "\x89PNG") {
		t.Fatalf("cover = %d %q", resp.StatusCode, cover)
	}

	// A browser that follows redirects must never follow the remote 307 to
	// /local-account: no local request is produced and the status endpoint is
	// not called.
	following := &http.Client{Jar: client.Jar, Timeout: 10 * time.Second}
	followResp, err := following.Get(base + "/api/relative")
	if err != nil {
		t.Fatal(err)
	}
	followBody, _ := io.ReadAll(followResp.Body)
	followResp.Body.Close()
	if followResp.StatusCode != http.StatusBadGateway || followResp.Request.URL.Path != "/api/relative" {
		t.Fatalf("redirect was followed: status=%d url=%s", followResp.StatusCode, followResp.Request.URL)
	}
	if strings.Contains(string(followBody), "local-account") || followResp.Header.Get("Location") != "" {
		t.Fatalf("redirect leaked to the local endpoint: %q %q", followBody, followResp.Header.Get("Location"))
	}
	account.mu.Lock()
	statusCalls := account.statusCalls
	account.mu.Unlock()
	if statusCalls != 0 {
		t.Fatalf("remote redirect caused %d local /local-account request(s)", statusCalls)
	}

	// 304 is a valid cache revalidation, not a redirect.
	resp = do(t, client, http.MethodGet, base+"/api/cache", "", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("304 status = %d", resp.StatusCode)
	}

	// The trusted page is still the local JAR after remote document attempts.
	resp = do(t, client, http.MethodGet, base+"/", "", nil, nil)
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), "local-trusted") || strings.Contains(string(page), "remote-html") {
		t.Fatalf("static no longer local: %d %s", resp.StatusCode, page)
	}
}
