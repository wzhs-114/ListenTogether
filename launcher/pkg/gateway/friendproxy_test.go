package gateway

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// All sockets are on loopback. The direct route deliberately fails without DNS.
func TestFriendHTTPSAndRealtimeThroughProxy(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Proxy-Authorization") != "" {
			t.Error("local credentials reached upstream")
		}
		switch r.URL.Path {
		case "/ws":
			c, e := upgrader.Upgrade(w, r, nil)
			if e != nil {
				return
			}
			defer c.Close()
			typ, b, e := c.ReadMessage()
			if e == nil {
				_ = c.WriteMessage(typ, b)
			}
		case "/media/track":
			http.ServeContent(w, r, "track.mp3", time.Time{}, bytes.NewReader([]byte("abcdef")))
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, "{}")
		}
	}))
	defer up.Close()
	var connects atomic.Int32
	fwd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "example.com:443" {
			http.Error(w, "unexpected target", 400)
			return
		}
		dst, err := net.Dial("tcp", up.Listener.Addr().String())
		if err != nil {
			http.Error(w, "unavailable", 502)
			return
		}
		defer dst.Close()
		c, b, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		connects.Add(1)
		b.WriteString("HTTP/1.1 200 Connection established\r\n\r\n")
		b.Flush()
		go func() { _, _ = io.Copy(dst, b); dst.Close() }()
		_, _ = io.Copy(c, dst)
	}))
	defer fwd.Close()
	proxyURL, _ := url.Parse(fwd.URL)
	g := startTestGateway(t, "https://example.com", nil, func(o *Options) { o.RoomProxy = proxyURL })
	tr := g.proxy.(*httputil.ReverseProxy).Transport.(*http.Transport)
	pool := x509.NewCertPool()
	pool.AddCert(up.Certificate())
	tr.TLSClientConfig = &tls.Config{RootCAs: pool}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != proxyURL.Host {
			return nil, errors.New("direct path unavailable")
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	defer tr.CloseIdleConnections()
	cl := pair(t, g)
	r := do(t, cl, "GET", g.Origin()+"/api/status", "", nil, nil)
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("friend API status %d", r.StatusCode)
	}
	r = do(t, cl, "GET", g.Origin()+"/media/track", "", nil, map[string]string{"Range": "bytes=1-2"})
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 206 || string(body) != "bc" {
		t.Fatal("media range unavailable")
	}
	h := http.Header{}
	h.Set("Origin", g.Origin())
	h.Set("Cookie", sessionCookie(t, cl, g).String())
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(g.Origin(), "http")+"/ws", h)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err = ws.WriteMessage(websocket.TextMessage, []byte("sync")); err != nil {
		t.Fatal(err)
	}
	_, echo, err := ws.ReadMessage()
	if err != nil || string(echo) != "sync" || connects.Load() == 0 {
		t.Fatal("friend realtime did not traverse the proxy")
	}
}
