package tunnel

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

const InviteService = "https://api.trycloudflare.com"

// Only the one empty provisioning POST follows the user's Windows proxy.
// cloudflared continues to own the credentials, edge connections and retries.
func inviteTransport(proxy *url.URL) *http.Transport {
	return &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, DisableCompression: true,
		DialContext: (&net.Dialer{Timeout: 6 * time.Second}).DialContext, TLSHandshakeTimeout: 6 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second}
}

func serveInvite(transport http.RoundTripper) (string, func(), error) {
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	host := ln.Addr().String()
	path := "/" + hex.EncodeToString(nonce[:])
	var used atomic.Bool
	srv := &http.Server{ReadTimeout: 3 * time.Second, WriteTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.RequestURI != path+"/tunnel" || r.Method != http.MethodPost || r.ContentLength != 0 || r.Header.Get("Origin") != "" || !used.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		defer ln.Close()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, InviteService+"/tunnel", nil)
		req.Header.Set("User-Agent", r.UserAgent())
		req.Header.Set("Content-Type", "application/json")
		// No redirects or reflected upstream messages. Preserve the HTTP status.
		resp, err := transport.RoundTrip(req)
		if err != nil {
			// This status exists only on the loopback hop and is never sent
			// upstream. Keep a proxy failure distinct from an API 502.
			w.WriteHeader(599)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			if resp.StatusCode >= 400 && resp.StatusCode <= 599 {
				w.WriteHeader(resp.StatusCode)
			} else {
				w.WriteHeader(http.StatusBadGateway)
			}
			return
		}
		const max = 1 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
		if err != nil || len(data) > max {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write(data)
	})
	srv.SetKeepAlivesEnabled(false)
	go srv.Serve(ln)
	timer := time.AfterFunc(20*time.Second, func() { srv.Close() })
	return fmt.Sprintf("http://%s%s", host, path), func() { timer.Stop(); srv.Close() }, nil
}
