package tunnel

import (
	"context"
	"launcher/pkg/gateway"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBundledProxyOffline(t *testing.T) {
	exe := os.Getenv("LT_CF_FIXTURE")
	if exe == "" {
		t.Skip("LT_CF_FIXTURE optional")
	}
	tr, count := fixtureTransport(t, 429)
	checkBundled(t, exe, tr)
	if count.Load() != 1 {
		t.Fatalf("provisioned %d times", count.Load())
	}
	t.Log("cloudflared -> loopback -> CONNECT -> TLS fixture: one POST, HTTP 429 recognized")
}

type headOnly struct {
	tr    *http.Transport
	calls atomic.Int32
}

func (p *headOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	// Never request an invite. Confirm that cloudflared's request goes through
	// the system proxy, substitute HEAD /, and return a synthetic terminal status.
	p.calls.Add(1)
	err := inviteCheck(r.Context(), p.tr)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 429, Body: http.NoBody}, nil
}
func TestBundledSystemProxyHead(t *testing.T) {
	exe := os.Getenv("LT_CF_FIXTURE")
	if exe == "" || os.Getenv("LT_VERIFY_NETWORK") != "1" {
		t.Skip("opt in to HTTPS HEAD")
	}
	u, _ := url.Parse(InviteService)
	proxy, err := gateway.FriendProxy(u)
	if err != nil || proxy == nil {
		t.Fatal("no usable manual proxy")
	}
	p := &headOnly{tr: inviteTransport(proxy)}
	var reachedProxy, loopback atomic.Bool
	dial := p.tr.DialContext
	p.tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, proxy.Hostname()) {
			return nil, net.ErrClosed
		}
		conn, err := dial(ctx, network, address)
		if err == nil {
			reachedProxy.Store(true)
			if dst, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
				loopback.Store(dst.IP.IsLoopback())
			}
		}
		return conn, err
	}
	checkBundled(t, exe, p)
	if p.calls.Load() != 1 || !reachedProxy.Load() {
		t.Fatal("expected a single request through the configured proxy")
	}
	t.Logf("first hop matched Windows proxy, loopback=%t", loopback.Load())
	t.Log("real cloudflared -> loopback -> Windows proxy -> verified HEAD /, synthetic 429, zero external POST")
}

func checkBundled(t *testing.T, exe string, tr http.RoundTripper) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(k, dir)
	}
	for _, pair := range os.Environ() {
		k, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(strings.ToUpper(k), "TUNNEL_") {
			t.Setenv(k, "")
		}
	}
	c := New(nil)
	defer c.Stop()
	c.startTimeout = 6 * time.Second
	if err := c.start(exe, "http://127.0.0.1:1", dir, tr); err != nil {
		t.Fatal(err)
	}
	s := waitPhase(t, c, "error")
	if !s.Proxy || s.Stage != "invite" || s.URL != "" || !strings.Contains(s.Message, "HTTP 429") || strings.Contains(s.Message, "fixture-body") {
		t.Fatalf("unexpected state: %+v", s)
	}
}
