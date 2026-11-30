package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestLazyAPIRequiresPrivateRouteAndResolvesProviderOnDemand(t *testing.T) {
	var calls atomic.Int32
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.URL.RequestURI()) }))
	defer dst.Close()
	u, _ := url.Parse(dst.URL)
	route, err := newLazyAPI(func(context.Context) (string, error) { calls.Add(1); return u.Port(), nil })
	if err != nil {
		t.Fatal(err)
	}
	defer route.server.Close()
	read := func(raw string) (int, string) {
		t.Helper()
		r, e := http.Get(raw)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	origin, _ := url.Parse(route.base)
	origin.Path = "/search"
	if code, _ := read(origin.String()); code != 404 || calls.Load() != 0 {
		t.Fatal("uninvited request reached provider")
	}
	if code, body := read(route.base + "/search?k=42"); code != 200 || body != "/search?k=42" || calls.Load() != 1 {
		t.Fatalf("forward %d %s", code, body)
	}
}

func TestJoinOpensCompanionWithoutLocalProvider(t *testing.T) {
	app := localTestApp(t)
	close(app.assetsReady)
	defer app.StopServices()
	if err := app.JoinRemoteRoom("https://room.example"); err != nil {
		t.Fatal(err)
	}
	if app.gateway == nil || windowHost(t, app).lastURL() == "" || app.manager != nil {
		t.Fatal("join should open only the private companion page")
	}
}
