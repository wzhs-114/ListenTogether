package bililogin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHeaderUsesOnlyRoomCookies(t *testing.T) {
	cookies := map[string]string{
		"SESSDATA": "session%2Csynthetic", "buvid3": "test-device",
		"bili_jct": "invalid;injected=value", "unrelated": "never-export",
	}
	if got := Header(cookies); got != "SESSDATA=session%2Csynthetic; buvid3=test-device" {
		t.Errorf("unexpected header: %q", got)
	}
	for _, invalid := range []string{"", "x\r\nheader", "x; y", "x y"} {
		cookies["SESSDATA"] = invalid
		if Header(cookies) != "" {
			t.Fatal("missing or invalid login cookie was accepted")
		}
	}
	cookies["SESSDATA"] = "valid-session"
	delete(cookies, "buvid3")
	if Header(cookies) != "" {
		t.Fatal("login without a Bilibili device cookie was accepted for room search")
	}
}

func TestVerifyRequiresAnAuthenticatedAccount(t *testing.T) {
	for _, tt := range []struct {
		body  string
		valid bool
		auth  bool
	}{
		{`{"code":0,"data":{"isLogin":true,"mid":42}}`, true, false},
		{`{"code":-101,"data":{"isLogin":false}}`, false, true},
		{`{"code":0,"data":{"isLogin":true}}`, false, true},
		{`{"code":-412}`, false, false},
		{`invalid response`, false, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "SESSDATA=fixture" {
				t.Error("credential was not sent in an HTTPS-style cookie header only")
			}
			fmt.Fprintln(w, tt.body)
		}))
		err := verify(context.Background(), server.Client(), server.URL, "SESSDATA=fixture")
		server.Close()
		if (err == nil) != tt.valid || errors.Is(err, ErrUnauthorized) != tt.auth {
			t.Fatalf("response %s yielded %v", tt.body, err)
		}
	}
}
