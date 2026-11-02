package login

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	for _, body := range []string{`{"code":803,"cookie":"untrusted-secret"}`, `{"code":502,"message":"untrusted-secret"}`, `untrusted-secret`} {
		c := fakeClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
		_, err := c.Check(context.Background(), "key")
		if err == nil || strings.Contains(err.Error(), "untrusted-secret") {
			t.Fatalf("unsafe error: %v", err)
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
