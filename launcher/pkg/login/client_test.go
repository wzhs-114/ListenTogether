package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func fakeClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return &Client{BaseURL: s.URL, HTTP: s.Client()}
}
func TestQRLoginSequence(t *testing.T) {
	codes := []int{801, 802, 803, 800}
	i := 0
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RawQuery != "" {
			t.Error("login data must be POSTed, not included in URL")
		}
		if r.Header.Get("X-Apicache-Bypass") != "true" {
			t.Error("login request must bypass the bundled API response cache")
		}
		r.ParseForm()
		switch r.URL.Path {
		case "/login/qr/key":
			fmt.Fprint(w, `{"code":200,"data":{"unikey":"test-key"}}`)
		case "/login/qr/create":
			if r.Form.Get("key") != "test-key" {
				t.Error("missing QR key")
			}
			fmt.Fprint(w, `{"code":200,"data":{"qrimg":"data:image/png;base64,aGVsbG8="}}`)
		case "/login/qr/check":
			if r.Form.Get("noCookie") != "true" {
				t.Error("missing noCookie flag")
			}
			fmt.Fprintf(w, `{"code":%d,"cookie":"MUSIC_U=synthetic-test"}`, codes[i])
			i++
		}
	})
	qr, err := c.Create(context.Background())
	if err != nil || qr.Key != "test-key" {
		t.Fatalf("QR create: %v", err)
	}
	for _, code := range codes {
		result, err := c.Check(context.Background(), qr.Key)
		if err != nil || result.Code != code {
			t.Fatalf("check %d: %v", code, err)
		}
		b, _ := json.Marshal(result)
		if strings.Contains(string(b), "synthetic-test") {
			t.Fatal("cookie exposed through UI result")
		}
	}
}
func TestLoginRejectsInvalidResponseWithoutLeaking(t *testing.T) {
	cases := []struct {
		body string
		want error
	}{
		{`{"code":803,"cookie":"untrusted-secret"}`, ErrNoCredential},
		{`{"code":502,"message":"untrusted-secret"}`, ErrBadResponse},
		{`untrusted-secret`, ErrMalformed},
	}
	for _, tc := range cases {
		c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) })
		_, err := c.Check(context.Background(), "key")
		if err == nil || !errors.Is(err, tc.want) || strings.Contains(err.Error(), "untrusted-secret") {
			t.Fatalf("%s: unsafe or unclassified error: %v", tc.body, err)
		}
	}
}
func TestAccountUsesBodyAndRecognizesExpiry(t *testing.T) {
	for _, loggedIn := range []bool{true, false} {
		c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			if r.URL.RawQuery != "" || r.Form.Get("cookie") != "MUSIC_U=synthetic" {
				t.Error("cookie must be in body")
			}
			if loggedIn {
				fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"测试账号","userId":42}}}`)
			} else {
				fmt.Fprint(w, `{"data":{"code":200,"profile":null}}`)
			}
		})
		a, err := c.Account(context.Background(), "MUSIC_U=synthetic")
		if err != nil || a.LoggedIn != loggedIn {
			t.Fatalf("account: %+v, %v", a, err)
		}
	}
}

func TestLikeCallsKeepCookieOutOfURLAndErrorsOpaque(t *testing.T) {
	var paths []string
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RawQuery != "" {
			t.Error("like data must be POSTed, not included in URL")
		}
		r.ParseForm()
		if r.Form.Get("cookie") != "MUSIC_U=synthetic" {
			t.Error("missing personal cookie in form")
		}
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/likelist":
			if r.Form.Get("uid") != "42" {
				t.Errorf("uid = %q", r.Form.Get("uid"))
			}
			fmt.Fprint(w, `{"code":200,"ids":[1,2,3]}`)
		case "/like":
			if r.Form.Get("id") != "3" || r.Form.Get("like") != "true" {
				t.Errorf("like form = %v", r.Form)
			}
			fmt.Fprint(w, `{"code":200}`)
		}
	})
	ids, err := c.LikeList(context.Background(), "MUSIC_U=synthetic", 42)
	if err != nil || len(ids) != 3 || ids[0] != 1 || ids[2] != 3 {
		t.Fatalf("likelist = %v, %v", ids, err)
	}
	if err = c.Like(context.Background(), "MUSIC_U=synthetic", "3", true); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0] != "/likelist" || paths[1] != "/like" {
		t.Fatalf("paths = %v", paths)
	}

	for _, body := range []string{`{"code":400,"message":"untrusted-secret"}`, `{"status":401,"message":"untrusted-secret"}`, `untrusted-secret`} {
		failing := fakeClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
		if err := failing.Like(context.Background(), "MUSIC_U=synthetic", "1", false); err == nil || strings.Contains(err.Error(), "untrusted-secret") {
			t.Fatalf("unsafe like error: %v", err)
		}
		if _, err := failing.LikeList(context.Background(), "MUSIC_U=synthetic", 42); err == nil || strings.Contains(err.Error(), "untrusted-secret") {
			t.Fatalf("unsafe likelist error: %v", err)
		}
	}
}

func TestLikeRejectsMissingCredentialWithoutCallingUpstream(t *testing.T) {
	called := false
	c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	if _, err := c.LikeList(context.Background(), "", 42); err == nil {
		t.Fatal("likelist accepted empty cookie")
	}
	if err := c.Like(context.Background(), "other=1", "1", true); err == nil {
		t.Fatal("like accepted non-personal cookie")
	}
	if called {
		t.Fatal("invalid credential reached upstream")
	}
}

// apicacheStats records how the simulated upstream cache answered.
type apicacheStats struct {
	mu     sync.Mutex
	bypass int
	cached int
}

// cachedUpstream mimics the bundled API's apicache: unless the request carries
// the documented bypass header, the first response for a path is replayed for
// every later request, ignoring the POST body. That behavior kept QR polling
// stuck at the first 801 and returned the same unikey when the user refreshed.
func cachedUpstream(t *testing.T, handler http.HandlerFunc) (*Client, *apicacheStats) {
	t.Helper()
	stats := &apicacheStats{}
	var mu sync.Mutex
	cached := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Apicache-Bypass") == "true" {
			stats.mu.Lock()
			stats.bypass++
			stats.mu.Unlock()
			handler(w, r)
			return
		}
		key := r.URL.Path
		mu.Lock()
		body, ok := cached[key]
		mu.Unlock()
		if ok {
			stats.mu.Lock()
			stats.cached++
			stats.mu.Unlock()
			_, _ = w.Write(body)
			return
		}
		rec := httptest.NewRecorder()
		handler(rec, r)
		body = rec.Body.Bytes()
		mu.Lock()
		cached[key] = body
		mu.Unlock()
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return &Client{BaseURL: server.URL, HTTP: server.Client()}, stats
}

func TestLoginClientBypassesTheUpstreamResponseCache(t *testing.T) {
	keys := 0
	c, stats := cachedUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/login/qr/key":
			keys++
			fmt.Fprintf(w, `{"code":200,"data":{"unikey":"key-%d"}}`, keys)
		case "/login/qr/create":
			fmt.Fprint(w, `{"code":200,"data":{"qrimg":"data:image/png;base64,AA=="}}`)
		case "/login/qr/check":
			if r.Form.Get("key") == "bogus" {
				fmt.Fprint(w, `{"code":800,"message":"expired"}`)
				return
			}
			fmt.Fprint(w, `{"code":801,"message":"waiting"}`)
		default:
			http.NotFound(w, r)
		}
	})
	first, err := c.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Key == second.Key {
		t.Fatal("refreshing reused a cached QR key instead of a fresh one")
	}
	waiting, err := c.Check(context.Background(), first.Key)
	if err != nil || waiting.Code != 801 {
		t.Fatalf("valid key = %+v, %v", waiting, err)
	}
	expired, err := c.Check(context.Background(), "bogus")
	if err != nil || expired.Code != 800 {
		t.Fatalf("bogus key must reach upstream = %+v, %v", expired, err)
	}
	stats.mu.Lock()
	bypass, cached := stats.bypass, stats.cached
	stats.mu.Unlock()
	if cached != 0 {
		t.Fatalf("shared client was served from the upstream cache %d times", cached)
	}
	if bypass != 6 {
		t.Fatalf("bypass header reached upstream %d times, want 6", bypass)
	}
}
