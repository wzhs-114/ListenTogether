package tunnel

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

// A real HTTP CONNECT proxy with only a loopback destination. Never contact
// Cloudflare or mint a token, even when testing with the shipping executable.
func fixtureTransport(t *testing.T, status int) (*http.Transport, *atomic.Int32) {
	t.Helper()
	var posted atomic.Int32
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Host != "api.trycloudflare.com" || r.RequestURI != "/tunnel" || r.ContentLength != 0 || r.Header.Get("Cookie") != "" {
			t.Error("invalid upstream request")
			w.WriteHeader(400)
			return
		}
		posted.Add(1)
		w.WriteHeader(status)
		fmt.Fprint(w, "fixture-body")
	}))
	t.Cleanup(api.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "api.trycloudflare.com:443" {
			t.Error("unexpected proxy destination")
			w.WriteHeader(400)
			return
		}
		dst, err := net.Dial("tcp", api.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer dst.Close()
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		go io.Copy(dst, conn)
		io.Copy(conn, dst)
	}))
	t.Cleanup(proxy.Close)
	u, _ := url.Parse(proxy.URL)
	tr := inviteTransport(u)
	tr.TLSClientConfig = api.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "example.com"
	return tr, &posted
}

func TestInviteLoopback(t *testing.T) {
	for _, status := range []int{200, 429, 302} {
		tr, count := fixtureTransport(t, status)
		endpoint, stop, err := serveInvite(tr)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		for i, suffix := range []string{"/other", "/tunnel?extra=1", "/tunnel", "/tunnel"} {
			resp, err := http.Post(endpoint+suffix, "application/json", nil)
			if err != nil {
				if i == 3 && count.Load() == 1 {
					continue
				}
				t.Fatal(err)
			}
			data, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if suffix != "/tunnel" || i == 3 {
				if resp.StatusCode != 403 {
					t.Fatal("accepted another action")
				}
				continue
			}
			want := status
			if want == 302 {
				want = 502
			}
			if resp.StatusCode != want || (status == 200) != (string(data) == "fixture-body") {
				t.Fatalf("response %d", resp.StatusCode)
			}
		}
		if count.Load() != 1 {
			t.Fatalf("provisioned %d times", count.Load())
		}
	}
}
