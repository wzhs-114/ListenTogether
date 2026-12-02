package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// A room started with NetEase off can still enable it from its web admin panel.
// Give Java a private local route, never an unowned or occupied provider port.
type lazyAPI struct {
	server *http.Server
	base   string
}

func newLazyAPI(target func(context.Context) (string, error)) (*lazyAPI, error) {
	var secret [24]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	prefix := "/" + hex.EncodeToString(secret[:]) + "/"
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		port, err := target(r.Context())
		if err != nil {
			http.Error(w, "local music provider unavailable", http.StatusServiceUnavailable)
			return
		}
		upstream := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", port)}
		proxy := httputil.ReverseProxy{Transport: transport, Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Path = strings.TrimPrefix(p.Out.URL.Path, prefix[:len(prefix)-1])
			p.Out.URL.RawPath = ""
			p.SetURL(upstream)
		}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "local music provider unavailable", http.StatusBadGateway)
		}}
		proxy.ServeHTTP(w, r)
	})
	go srv.Serve(ln)
	return &lazyAPI{server: srv, base: "http://" + ln.Addr().String() + strings.TrimSuffix(prefix, "/")}, nil
}

func (a *App) roomAPIBaseLocked(lazy bool) (string, error) {
	if !lazy {
		return "http://127.0.0.1:" + a.providerPortLocked(), nil
	}
	var route *lazyAPI
	var err error
	route, err = newLazyAPI(func(ctx context.Context) (string, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() != nil || a.lazyProvider != route {
			return "", fmt.Errorf("房间已关闭")
		}
		if err := a.ensureAPI(); err != nil {
			return "", err
		}
		return a.providerPortLocked(), nil
	})
	if err != nil {
		return "", fmt.Errorf("无法准备房间音源接口：%w", err)
	}
	a.lazyProvider = route
	return route.base, nil
}
func (a *App) closeLazyProviderLocked() {
	if a.lazyProvider != nil {
		_ = a.lazyProvider.server.Close()
		a.lazyProvider = nil
	}
}
