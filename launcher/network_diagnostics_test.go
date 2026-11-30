package main

import (
	"io"
	"launcher/pkg/gateway"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoomNetworkFailuresReachDisk(t *testing.T) {
	a := localTestApp(t)
	a.lifecyclePath = filepath.Join(t.TempDir(), "service-lifecycle.log")
	defer a.StopServices()
	close(a.assetsReady)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		io.WriteString(w, "private-fixture")
	}))
	defer upstream.Close()
	if err := a.JoinRemoteRoom(upstream.URL + "/private-fixture"); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	cl := http.Client{Jar: jar}
	get := func(raw string) int {
		t.Helper()
		r, err := cl.Get(raw)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	get(windowHost(t, a).lastURL())
	addr := a.gateway.Origin() + "/media/private-fixture?secret=private-fixture"
	for i := 0; i < 3; i++ {
		if s := get(addr); s != 503 {
			t.Fatalf("forwarded status %d", s)
		}
	}
	upstream.Close()
	if s := get(addr); s != 502 {
		t.Fatalf("unavailable room: %d", s)
	}
	li, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer li.Close()
	a.cfg.ServerIP = "127.0.0.1"
	a.cfg.ServerPort = portString(li)
	a.cfg.AdminPassword = "private-fixture"
	a.cfg.NeteaseAPIPort = "1"
	if err := a.StartServices(); err == nil {
		t.Fatal("occupied room port accepted")
	}
	a.cfg.ServerPort = "1"
	a.cfg.NeteaseAPIPort = portString(li)
	if err := a.ensureAPI(); err == nil {
		t.Fatal("occupied API port accepted")
	}
	b, err := os.ReadFile(a.lifecyclePath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, w := range []string{"朋友房间：媒体：HTTP 503", "朋友房间：媒体：连接被拒绝", "房间启动：服务端口不可用", "网易云启动：接口端口不可用"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q: %s", w, s)
		}
	}
	if strings.Count(s, "HTTP 503") != 1 || strings.Contains(s, "private-fixture") || strings.Contains(s, upstream.URL) {
		t.Fatal("duplicate or private diagnostic", s)
	}
}

func portString(l net.Listener) string { _, p, _ := net.SplitHostPort(l.Addr().String()); return p }

// Opt-in offline check for a Windows desktop with an enabled manual HTTPS proxy.
// Inspect only gateway options; no room, origin, PAC or proxy request is made.
func TestFriendJoinUsesConfiguredManualProxy(t *testing.T) {
	if os.Getenv("MUSICPARTY_TEST_MANUAL_PROXY") != "1" {
		t.Skip("requires a configured Windows manual proxy")
	}
	a := localTestApp(t)
	close(a.assetsReady)
	defer a.StopServices()
	var throughProxy bool
	a.newGateway = func(o gateway.Options) (*gateway.Gateway, error) {
		throughProxy = o.RoomProxy != nil
		return gateway.Start(o)
	}
	if err := a.JoinRemoteRoom("https://musicparty-fixture.invalid"); err != nil || !throughProxy {
		t.Fatal("public friend origin did not select system proxy", err)
	}
	if err := a.JoinRemoteRoom("http://127.0.0.1:31415"); err != nil || throughProxy {
		t.Fatal("loopback must be direct", err)
	}
}
