package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNormalizeNickname(t *testing.T) {
	valid := map[string]string{
		"Alice":                 "Alice",
		"  Alice  ":             "Alice",
		"张三":                    "张三",
		strings.Repeat("a", 20): strings.Repeat("a", 20),
		strings.Repeat("😀", 10): strings.Repeat("😀", 10),
	}
	for raw, want := range valid {
		got, err := NormalizeNickname(raw)
		if err != nil || got != want {
			t.Fatalf("NormalizeNickname(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}

	invalid := []string{
		"",
		"   ",
		"游客",
		"游客Alice",
		"guest",
		"Guest123",
		"a\nb",
		"a\rb",
		"a\tb",
		"a\x00b",
		"a\x7fb",
		strings.Repeat("a", 21),
		strings.Repeat("😀", 11),
		strings.Repeat("a", 600),
		"\xff",
	}
	for _, raw := range invalid {
		if got, err := NormalizeNickname(raw); err == nil {
			t.Fatalf("NormalizeNickname(%q) accepted as %q", raw, got)
		}
	}
}

func TestNicknameStorePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player_nickname.json")
	store, err := OpenNicknameStore(path)
	if err != nil || store == nil {
		t.Fatalf("open empty store: %v", err)
	}
	if got := store.Get(); got != "" {
		t.Fatalf("new store nickname = %q", got)
	}
	if err := store.Set("  Alice  "); err != nil {
		t.Fatal(err)
	}
	if got := store.Get(); got != "Alice" {
		t.Fatalf("stored nickname = %q", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"nickname": "Alice"`) {
		t.Fatalf("nickname file = %q, %v", data, err)
	}

	// A launcher restart sees the same preferred nickname.
	reopened, err := OpenNicknameStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Get(); got != "Alice" {
		t.Fatalf("reopened nickname = %q", got)
	}

	// Invalid writes keep the previous good value.
	if err := reopened.Set("游客"); err == nil {
		t.Fatal("reserved guest name was stored")
	}
	if got := reopened.Get(); got != "Alice" {
		t.Fatalf("failed write changed nickname: %q", got)
	}

	// A legacy migration only fills an empty slot.
	if name, saved, err := reopened.SetIfEmpty("Bob"); err != nil || saved || name != "Alice" {
		t.Fatalf("SetIfEmpty on filled store = %q %v %v", name, saved, err)
	}
	emptyPath := filepath.Join(t.TempDir(), "player_nickname.json")
	empty, err := OpenNicknameStore(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	if name, saved, err := empty.SetIfEmpty("Bob"); err != nil || !saved || name != "Bob" {
		t.Fatalf("SetIfEmpty on empty store = %q %v %v", name, saved, err)
	}
}

func TestNicknameStoreCorruptFileDoesNotBlockAndCanRecover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player_nickname.json")
	if err := os.WriteFile(path, []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenNicknameStore(path)
	if store == nil {
		t.Fatal("corrupt file returned nil store")
	}
	if err == nil {
		t.Fatal("corrupt file reported no read error")
	}
	if got := store.Get(); got != "" {
		t.Fatalf("corrupt store nickname = %q", got)
	}
	// An explicit rename recovers the file without blocking room access.
	if err := store.Set("Alice"); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenNicknameStore(path)
	if err != nil || reopened.Get() != "Alice" {
		t.Fatalf("repaired store = %q, %v", reopened.Get(), err)
	}
}

func TestNicknameStoreWriteFailureKeepsPreviousValue(t *testing.T) {
	// A directory cannot be replaced by the atomic temp-file rename.
	path := filepath.Join(t.TempDir(), "player_nickname.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := OpenNicknameStore(path)
	if store == nil {
		t.Fatal("unwritable path returned nil store")
	}
	_ = err
	if err := store.Set("Alice"); err == nil {
		t.Fatal("write to a directory path reported success")
	}
	if got := store.Get(); got != "" {
		t.Fatalf("failed write changed in-memory nickname: %q", got)
	}
}

func newNicknameGateway(t *testing.T, rawTarget string, store *NicknameStore) *Gateway {
	t.Helper()
	return startTestGateway(t, rawTarget, &fakeAccount{}, func(o *Options) {
		o.Nickname = store
	})
}

func TestNicknameEndpointRequiresSessionOriginAndHost(t *testing.T) {
	store, err := OpenNicknameStore(filepath.Join(t.TempDir(), "player_nickname.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := newNicknameGateway(t, "http://127.0.0.1:1", store)
	base := g.Origin()

	anonymous := newPairClient(true)
	resp, err := anonymous.Get(base + NicknamePath)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous nickname status = %d", resp.StatusCode)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("anonymous nickname missing no-store: %q", cache)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("nickname advertised CORS %q", got)
	}

	client := pair(t, g)
	resp = do(t, client, http.MethodGet, base+NicknamePath, "http://evil.example", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin nickname GET status = %d", resp.StatusCode)
	}

	// PUT must carry the exact same-origin Origin.
	resp = do(t, client, http.MethodPut, base+NicknamePath, "", strings.NewReader(`{"nickname":"Alice"}`), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing-origin nickname PUT status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPut, base+NicknamePath, "http://127.0.0.1:"+strconv.Itoa(g.Port()+1), strings.NewReader(`{"nickname":"Alice"}`), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin nickname PUT status = %d", resp.StatusCode)
	}
	if got := store.Get(); got != "" {
		t.Fatalf("rejected PUT wrote nickname %q", got)
	}

	// DNS-rebinding style Host is rejected even with a valid session.
	req, _ := http.NewRequest(http.MethodGet, base+NicknamePath, nil)
	req.Host = "evil.example:" + strconv.Itoa(g.Port())
	dnsResp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	dnsResp.Body.Close()
	if dnsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host nickname status = %d", dnsResp.StatusCode)
	}
	if cache := dnsResp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("foreign Host nickname missing no-store: %q", cache)
	}
}

func TestNicknameEndpointReadsWritesAndNeverProxies(t *testing.T) {
	var hits int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"nickname":"remote-should-not-be-used"}`)
	}))
	defer upstream.Close()

	store, err := OpenNicknameStore(filepath.Join(t.TempDir(), "player_nickname.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := newNicknameGateway(t, upstream.URL, store)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodGet, base+NicknamePath, "", nil, nil)
	var got struct {
		Nickname string `json:"nickname"`
	}
	readJSON(t, resp, &got)
	if resp.StatusCode != http.StatusOK || got.Nickname != "" {
		t.Fatalf("initial nickname = %d %+v", resp.StatusCode, got)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("nickname GET missing no-store: %q", cache)
	}

	resp = do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"  Alice  "}`), map[string]string{"Content-Type": "application/json"})
	var saved nicknameSaveResult
	readJSON(t, resp, &saved)
	if resp.StatusCode != http.StatusOK || saved.Nickname != "Alice" || !saved.Saved {
		t.Fatalf("nickname PUT = %d %+v", resp.StatusCode, saved)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("nickname PUT missing no-store: %q", cache)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("nickname PUT content type = %q", resp.Header.Get("Content-Type"))
	}

	resp = do(t, client, http.MethodGet, base+NicknamePath, "", nil, nil)
	readJSON(t, resp, &got)
	if resp.StatusCode != http.StatusOK || got.Nickname != "Alice" {
		t.Fatalf("stored nickname = %d %+v", resp.StatusCode, got)
	}

	// The legacy migration cannot overwrite a confirmed rename.
	resp = do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"Bob","onlyIfEmpty":true}`), map[string]string{"Content-Type": "application/json"})
	readJSON(t, resp, &saved)
	if resp.StatusCode != http.StatusOK || saved.Nickname != "Alice" || saved.Saved {
		t.Fatalf("conditional nickname PUT = %d %+v", resp.StatusCode, saved)
	}

	// A later explicit rename replaces it.
	resp = do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"Bob"}`), map[string]string{"Content-Type": "application/json"})
	readJSON(t, resp, &saved)
	if resp.StatusCode != http.StatusOK || saved.Nickname != "Bob" || !saved.Saved {
		t.Fatalf("replacement nickname PUT = %d %+v", resp.StatusCode, saved)
	}

	if calls := atomic.LoadInt32(&hits); calls != 0 {
		t.Fatalf("nickname endpoint proxied to the room %d time(s)", calls)
	}
}

func TestNicknameEndpointRejectsInvalidInput(t *testing.T) {
	store, err := OpenNicknameStore(filepath.Join(t.TempDir(), "player_nickname.json"))
	if err != nil {
		t.Fatal(err)
	}
	g := newNicknameGateway(t, "http://127.0.0.1:1", store)
	client := pair(t, g)
	base := g.Origin()

	cases := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"empty name", `{"nickname":""}`},
		{"whitespace", `{"nickname":"   "}`},
		{"reserved guest", `{"nickname":"Guest"}`},
		{"reserved chinese guest", `{"nickname":"游客"}`},
		{"control character", `{"nickname":"a\u0000b"}`},
		{"overlong", `{"nickname":"` + strings.Repeat("a", 21) + `"}`},
		{"malformed json", `{"nickname":`},
	}
	for _, tc := range cases {
		resp := do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(tc.body), map[string]string{"Content-Type": "application/json"})
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status = %d", tc.name, resp.StatusCode)
		}
		if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
			t.Fatalf("%s missing no-store: %q", tc.name, cache)
		}
	}
	if got := store.Get(); got != "" {
		t.Fatalf("invalid input stored nickname %q", got)
	}

	// Non-JSON bodies and unsupported methods are rejected before the store.
	resp := do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"Alice"}`), map[string]string{"Content-Type": "text/plain"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JSON nickname status = %d", resp.StatusCode)
	}
	resp = do(t, client, http.MethodPost, base+NicknamePath, base, strings.NewReader(`{}`), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, PUT" {
		t.Fatalf("nickname POST = %d Allow=%q", resp.StatusCode, resp.Header.Get("Allow"))
	}
}

func TestNicknameEndpointWithoutStoreStillOpensRoom(t *testing.T) {
	g := startTestGateway(t, "http://127.0.0.1:1", &fakeAccount{}, nil)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodGet, base+NicknamePath, "", nil, nil)
	var got struct {
		Nickname string `json:"nickname"`
	}
	readJSON(t, resp, &got)
	if resp.StatusCode != http.StatusOK || got.Nickname != "" {
		t.Fatalf("nil-store nickname GET = %d %+v", resp.StatusCode, got)
	}
	resp = do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"Alice"}`), map[string]string{"Content-Type": "application/json"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("nil-store nickname PUT = %d", resp.StatusCode)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("nil-store nickname PUT missing no-store: %q", cache)
	}
}

func TestNicknameEndpointWriteFailureIsOpaqueAndKeepsOldValue(t *testing.T) {
	// A directory path can be read (with an error) but never replaced by the
	// atomic nickname write.
	path := filepath.Join(t.TempDir(), "nickname-dir")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := OpenNicknameStore(path)
	if store == nil || err == nil {
		t.Fatalf("unwritable nickname path = %v, %v", store, err)
	}
	g := newNicknameGateway(t, "http://127.0.0.1:1", store)
	client := pair(t, g)
	base := g.Origin()

	resp := do(t, client, http.MethodPut, base+NicknamePath, base, strings.NewReader(`{"nickname":"Alice"}`), map[string]string{"Content-Type": "application/json"})
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("failing nickname PUT = %d", resp.StatusCode)
	}
	if strings.Contains(string(body), path) || strings.Contains(string(body), "nickname-dir") {
		t.Fatalf("write failure leaked a local path: %s", body)
	}
	if cache := resp.Header.Get("Cache-Control"); !strings.Contains(cache, "no-store") {
		t.Fatalf("failing nickname PUT missing no-store: %q", cache)
	}

	resp = do(t, client, http.MethodGet, base+NicknamePath, "", nil, nil)
	var got struct {
		Nickname string `json:"nickname"`
	}
	readJSON(t, resp, &got)
	if resp.StatusCode != http.StatusOK || got.Nickname != "" {
		t.Fatalf("failed write changed nickname = %d %+v", resp.StatusCode, got)
	}
}

func TestNicknameFileHasNoRoomOrCredentialFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player_nickname.json")
	store, err := OpenNicknameStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("Alice"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file) != 2 || file["version"] == nil || file["nickname"] != "Alice" {
		t.Fatalf("unexpected nickname file: %v", file)
	}
}
