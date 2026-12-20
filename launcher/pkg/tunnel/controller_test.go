package tunnel

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "tunnel" {
		switch os.Getenv("MUSICPARTY_TUNNEL_HELPER") {
		case "ready":
			fmt.Println("https://synthetic-test.trycloudflare.com")
			fmt.Println("Registered tunnel connection connIndex=0")
		case "limited":
			fmt.Fprintln(os.Stderr, "quick tunnel provisioning failed with status 429: sensitive-fixture")
			os.Exit(1)
		case "exit":
			os.Exit(5)
		}
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func waitPhase(t *testing.T, c *Controller, phase string) State {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		s := c.State()
		if s.Phase == phase {
			return s
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("waiting for %s: %+v", phase, c.State())
	return State{}
}
func helperController(t *testing.T, mode string) (*Controller, string, string) {
	t.Helper()
	t.Setenv("MUSICPARTY_TUNNEL_HELPER", mode)
	exe, _ := os.Executable()
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "bin"), 0700)
	c := New(nil)
	t.Cleanup(c.Stop)
	return c, exe, dir
}
func TestURLParsingRejectsLookalikes(t *testing.T) {
	for _, line := range []string{"https://bad.trycloudflare.com.evil.example", "http://wrong.trycloudflare.com", "https://trycloudflare.com", "https://bad.trycloudflare.com:8080", "https://user@bad.trycloudflare.com"} {
		if ExtractURL(line) != "" {
			t.Fatalf("accepted %s", line)
		}
	}
	if ExtractURL("INF | https://some-test.trycloudflare.com |") != "https://some-test.trycloudflare.com" {
		t.Fatal("valid URL not parsed")
	}
}
func TestAllocatedURLNotReadyUntilConnectedAndClearedOnDisconnect(t *testing.T) {
	c := New(nil)
	c.interruptionFile = filepath.Join(t.TempDir(), "interrupted")
	c.state = State{Phase: "starting", Running: true}
	c.ready = make(chan struct{})
	c.readyOnce = &sync.Once{}
	c.observe("https://synthetic-test.trycloudflare.com")
	if c.State().URL != "" || c.State().Phase != "connecting" {
		t.Fatal("unconnected URL offered for sharing")
	}
	c.observe("Registered tunnel connection")
	if c.State().Phase != "ready" {
		t.Fatal("connection not ready")
	}
	c.observe("Unregistered tunnel connection")
	if b, err := os.ReadFile(c.interruptionFile); err != nil || string(b) != "1\n" {
		t.Fatal("ready tunnel interruption not signalled")
	}
	if err := os.Remove(c.interruptionFile); err != nil {
		t.Fatal(err)
	}
	c.observe("connection terminated")
	if _, err := os.Stat(c.interruptionFile); !os.IsNotExist(err) {
		t.Fatal("repeated diagnostics extended the interruption")
	}
	if c.State().URL != "" || c.State().Phase != "reconnecting" {
		t.Fatal("stale link remained available")
	}
	c.observe("Registered tunnel connection")
	if c.State().Phase != "ready" {
		t.Fatal("reconnect not recognized")
	}
	c.exited()
	if c.State().URL != "" || c.State().Running || c.State().Phase != "error" {
		t.Fatal("exit left live link")
	}
}
func TestStartStopAndRestartClearLink(t *testing.T) {
	c, exe, dir := helperController(t, "ready")
	if err := c.Start(exe, "http://127.0.0.1:8080", dir); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, c, "ready")
	if c.interruptionFile != filepath.Join(dir, InterruptionFile) {
		t.Fatal("interruption signal must use the room working directory")
	}
	if err := c.Start(exe, "http://127.0.0.1:8080", dir); err != nil {
		t.Fatal(err)
	}
	c.Stop()
	if s := c.State(); s.Running || s.URL != "" || s.Phase != "off" {
		t.Fatal("stop left live link")
	}
	if err := c.Start(exe, "http://127.0.0.1:8080", dir); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, c, "ready")
	c.Stop()
}
func TestProcessExitAndTimeoutClearLink(t *testing.T) {
	for _, mode := range []string{"exit", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			c, exe, dir := helperController(t, mode)
			c.startTimeout = 100 * time.Millisecond
			if err := c.Start(exe, "http://127.0.0.1:8080", dir); err != nil {
				t.Fatal(err)
			}
			s := waitPhase(t, c, "error")
			if s.Running || s.URL != "" {
				t.Fatal("failed tunnel offered for sharing")
			}
		})
	}
}
func TestRejectsNonLocalOrigin(t *testing.T) {
	for _, origin := range []string{"http://example.com:80", "http://203.0.113.123:8080", "http://0.0.0.0:8080", "http://user:pass@127.0.0.1:8080", "http://127.0.0.1:8080/private"} {
		if validateOrigin(origin) == nil {
			t.Fatalf("accepted %s", origin)
		}
	}
	if err := validateOrigin("http://127.0.0.1:8080"); err != nil {
		t.Fatal(err)
	}
}
func TestRealQuickTunnel(t *testing.T) {
	exe := os.Getenv("MUSICPARTY_CLOUDFLARED_SMOKE")
	if exe == "" {
		t.Skip("opt-in external tunnel test")
	}
	marker := "musicparty-isolated-tunnel-check"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, marker) }))
	defer server.Close()
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "bin"), 0700)
	c := New(func(s string) { t.Log(s) })
	defer c.Stop()
	if err := c.Start(exe, server.URL, dir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(100 * time.Second)
	for time.Now().Before(deadline) {
		s := c.State()
		if s.Phase == "error" {
			t.Fatal(s.Message)
		}
		if s.Phase == "ready" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	s := c.State()
	if s.Phase != "ready" {
		t.Fatalf("tunnel not ready: %+v", s)
	}
	t.Logf("Registered isolated test URL: %s", s.URL)
	client := &http.Client{Timeout: 8 * time.Second}
	verified := false
	for i := 0; i < 30; i++ {
		resp, err := client.Get(s.URL)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode == 200 && strings.Contains(string(body), marker) {
				verified = true
				break
			}
			if i == 0 {
				t.Logf("Public check status %d, response %.160s", resp.StatusCode, body)
			}
		} else {
			if i == 0 {
				t.Logf("Public check error: %v", err)
			}
		}
		time.Sleep(2 * time.Second)
	}
	if !verified {
		t.Fatal("public HTTPS endpoint did not return isolated origin marker")
	}
	t.Log("Public HTTPS URL returned the isolated origin marker; no music/account data exposed")
	c.Stop()
	if c.State().URL != "" || c.State().Running {
		t.Fatal("stop left tunnel active")
	}
	t.Log("Tunnel stopped and invitation cleared")
}
func TestProvisionRateLimitGivesAdviceAndAllowsManualRetry(t *testing.T) {
	c, exe, dir := helperController(t, "limited")
	const origin = "http://127.0.0.1:8080"
	if err := c.Start(exe, origin, dir); err != nil {
		t.Fatal(err)
	}
	got := waitPhase(t, c, "error")
	if got.Running || got.URL != "" || strings.Contains(got.Message, "sensitive-fixture") {
		t.Fatal("rate limit retained a live link or exposed provider output")
	}
	for _, want := range []string{"HTTP 429", "建议", "15 分钟", "本机播放", "局域网", "不受影响"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("rate limit message missing %q: %s", want, got.Message)
		}
	}

	// The wait is advice, not a lockout. A new link replaces the old error.
	t.Setenv("MUSICPARTY_TUNNEL_HELPER", "ready")
	if err := c.Start(exe, origin, dir); err != nil {
		t.Fatal(err)
	}
	if retry := waitPhase(t, c, "ready"); !retry.Running || retry.URL == "" || strings.Contains(retry.Message, "429") {
		t.Fatal("manual retry did not replace the rate limit message with a live invitation")
	}
}
func TestFailureClassificationAndRecovery(t *testing.T) {
	for _, x := range []struct{ line, want string }{
		{"quick tunnel provisioning failed with status 403: secret", "HTTP 403"},
		{"quick tunnel provisioning failed with status 503: secret", "HTTP 503"},
		{"failed to request quick Tunnel: dial tcp: lookup api.trycloudflare.com: no such host", "DNS"},
		{"failed to request quick Tunnel: tls: handshake timeout", "握手超时"},
		{"failed to dial: connection reset by peer", "被重置"},
		{"error: x509: certificate signed by unknown authority", "证书"},
	} {
		if s := failureHint(strings.ToLower(x.line)); !strings.Contains(s, x.want) || strings.Contains(s, "15 分钟") {
			t.Errorf("hint = %s, want %s", s, x.want)
		}
	}
	if s := failureHint("origin returned http 429"); s != "" {
		t.Errorf("unrelated HTTP response classified as a provisioning error: %s", s)
	}
	c := New(nil)
	c.state = State{Phase: "starting", Running: true}
	c.ready = make(chan struct{})
	c.readyOnce = &sync.Once{}
	c.observe("https://synthetic-test.trycloudflare.com")
	c.observe("failed to dial: i/o timeout")
	c.exited()
	if s := c.State(); !strings.Contains(s.Message, "节点") || !strings.Contains(s.Message, "超时") || s.URL != "" {
		t.Fatal(s)
	}
}

func TestPreparationAndReconnectDiagnostics(t *testing.T) {
	var messages []string
	c := New(func(s string) { messages = append(messages, s) })
	dir := t.TempDir()
	if err := c.Start(filepath.Join(dir, "private-fixture"), "http://127.0.0.1:8080", dir); err == nil {
		t.Fatal("missing executable accepted")
	}
	c.state = State{Phase: "starting", Running: true}
	c.ready = make(chan struct{})
	c.readyOnce = &sync.Once{}
	c.observe("https://private-fixture.trycloudflare.com")
	c.observe("Registered tunnel connection")
	c.observe("connection terminated: connection reset by peer private-fixture")
	c.observe("connection terminated: private-fixture")
	c.observe("Registered tunnel connection")
	s := strings.Join(messages, "\n")
	for _, w := range []string{"缺少远程连接组件", "远程连接中断", "连接被重置", "远程连接已恢复"} {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q: %s", w, s)
		}
	}
	if strings.Count(s, "远程连接中断") != 1 || strings.Contains(s, "private-fixture") {
		t.Fatal("duplicate or private diagnostic", s)
	}
}
