package main

import (
	"context"
	"encoding/base64"
	"image/png"
	"launcher/pkg/config"
	"launcher/pkg/login"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt in only in a dedicated directory, with synthetic settings and isolated ports.
func TestRuntimeSmoke(t *testing.T) {
	if os.Getenv("MUSICPARTY_RUNTIME_SMOKE") != "1" {
		t.Skip("requires bundled Windows runtime")
	}
	a := NewApp()
	a.cfg = config.Defaults()
	a.cfg.ServerIP = "127.0.0.1"
	a.cfg.ServerPort = "18780"
	a.cfg.NeteaseAPIPort = "18730"
	a.cfg.OpenOnStart = false
	a.cfg.AdminPassword = "synthetic-smoke-only"
	a.prepareAssets()
	defer a.StopServices()
	// An occupied port must be rejected, never adopted or terminated.
	l, err := net.Listen("tcp", "127.0.0.1:18730")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the disabled provider port occupied throughout a real B-only startup.
	a.cfg.NeteaseEnabled = false
	if err = a.StartServices(); err != nil {
		l.Close()
		t.Fatal(err)
	}
	if st := a.GetServiceStatuses(); !st["JAVA_READY"] || st["NETEASE_API"] {
		l.Close()
		t.Fatalf("B-only: %v", st)
	}
	a.StopServices()
	a.cfg.NeteaseEnabled = true
	if err = a.StartServices(); err != nil {
		l.Close()
		t.Fatal(err)
	}
	if st := a.GetServiceStatuses(); !st["JAVA_READY"] || st["NETEASE_API"] {
		l.Close()
		t.Fatalf("dual-source degraded startup: %v", st)
	}
	t.Log("Dual-source room remained available with unavailable provider")
	t.Log("B-only room ready with occupied unused provider port")
	_, err = a.BeginNeteaseLogin()
	l.Close()
	if err == nil || !strings.Contains(err.Error(), "18730") || !strings.Contains(err.Error(), "netease-api.exe") || !strings.Contains(err.Error(), "「高级」") || !strings.Contains(err.Error(), "「保存配置」") {
		t.Fatalf("missing recovery steps for the login API: %v", err)
	}
	// After releasing the port, the running room recovers on its first provider call.
	client := http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{Proxy: nil}}
	r, err := client.Get(a.lazyProvider.base + "/")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 || !a.GetServiceStatuses()["API_READY"] || !a.GetServiceStatuses()["JAVA_READY"] {
		t.Fatalf("degraded room did not recover: %d", r.StatusCode)
	}
	a.StopServices()
	t.Log("Degraded room reacquired its own API without restarting Java")
	l, err = net.Listen("tcp", "127.0.0.1:18780")
	if err != nil {
		t.Fatal(err)
	}
	err = a.StartServices()
	l.Close()
	if err == nil || !strings.Contains(err.Error(), "18780") || !strings.Contains(err.Error(), "「基础」") || !strings.Contains(err.Error(), "「服务端口」") || !strings.Contains(err.Error(), "「保存配置」") {
		t.Fatalf("missing recovery steps for the room server: %v", err)
	}
	t.Log("Occupied API and room ports returned service-specific recovery steps")
	if err = a.StartServices(); err != nil {
		t.Fatal(err)
	}
	s := a.GetServiceStatuses()
	if !s["API_READY"] || !s["JAVA_READY"] {
		t.Fatalf("not ready: %v", s)
	}
	t.Log("API and Java HTTP readiness passed")
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if !ok || n.IP.To4() == nil || n.IP.IsLoopback() {
			continue
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(n.IP.String(), "18730"), 300*time.Millisecond)
		if err == nil {
			conn.Close()
			t.Fatal("login API exposed beyond loopback")
		}
	}
	t.Log("Login API is restricted to loopback")
	qr, err := a.BeginNeteaseLogin()
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(qr.Image, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	size, err := png.DecodeConfig(strings.NewReader(string(b)))
	if err != nil || size.Width < 100 {
		t.Fatalf("invalid QR image: %v", err)
	}
	state, err := a.PollNeteaseLogin()
	if err != nil {
		t.Fatal(err)
	}
	if state.Code != 801 && state.Code != 802 {
		t.Fatalf("unexpected QR state: %d", state.Code)
	}
	t.Logf("Real QR generated (%dx%d), waiting for scan (no login performed)", size.Width, size.Height)
	account, err := login.New(a.cfg.NeteaseAPIPort).Account(context.Background(), "MUSIC_U=invalid-synthetic-smoke")
	if err != nil {
		t.Log("Account expiry endpoint unavailable:", err)
	} else if account.LoggedIn {
		t.Fatal("invalid credential accepted")
	}
	a.CancelNeteaseLogin()
	if _, err = a.PollNeteaseLogin(); err == nil {
		t.Fatal("cancelled login still active")
	}
	a.StopServices()
	for _, port := range []string{"18780", "18730"} {
		l, err := net.Listen("tcp", "127.0.0.1:"+port)
		if err != nil {
			t.Fatalf("port %s not released", port)
		}
		l.Close()
	}
	t.Log("Cancellation and service cleanup passed")
}
