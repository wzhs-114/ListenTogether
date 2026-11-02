package main

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"launcher/pkg/gateway"
)

func localTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	a := NewApp()
	a.personalPath = filepath.Join(dir, "personal_account.json")
	a.portsPath = filepath.Join(dir, "localweb_ports.json")
	a.ctx = nil
	a.loadAssets = func(string) (*gateway.Assets, error) {
		return gateway.NewAssets(map[string][]byte{"index.html": []byte("<html>local-launcher-page</html>")}), nil
	}
	a.newGateway = gateway.Start
	return a
}

func TestOpenLocalWebServesTrustedPageAndStopClosesEverything(t *testing.T) {
	var remoteHits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteHits++
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html>remote-room-should-not-render</html>")
	}))
	defer target.Close()

	a := localTestApp(t)
	defer a.StopServices()
	parsed, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	err = a.openLocalWebLocked(parsed, "remote")
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if a.gateway == nil {
		t.Fatal("gateway not started")
	}
	if a.personalAccount == nil {
		t.Fatal("personal account store not owned by the app")
	}
	port := a.gateway.Port()
	if _, err := os.Stat(a.personalPath); err != nil {
		t.Fatalf("personal account file not initialized: %v", err)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar:     jar,
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	bootstrap := a.gateway.BootstrapURL()
	if bootstrap == "" {
		t.Fatal("no bootstrap URL")
	}
	resp, err := client.Get(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("bootstrap = %d", resp.StatusCode)
	}
	page, err := client.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if page.StatusCode != http.StatusOK || !strings.Contains(string(body), "local-launcher-page") {
		t.Fatalf("local page = %d %s", page.StatusCode, body)
	}
	if remoteHits != 0 {
		t.Fatalf("trusted page was fetched from the remote room (%d hits)", remoteHits)
	}

	a.StopServices()
	if a.gateway != nil {
		t.Fatal("gateway survived StopServices")
	}
	if a.personalAccount != nil {
		t.Fatal("personal account store survived StopServices")
	}
	if resp, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("gateway listener survived StopServices")
	}
}

func TestJoinRemoteRoomRejectsUnsafeLinksWithoutStartingGateway(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	for _, raw := range []string{
		"",
		"file:///C:/secret.html",
		"ftp://example.com/room",
		"https://user:pass@example.com/room",
		"https://example.com/room#fragment",
		"https://example.com/room?token=public",
		"http://",
		"not a url",
	} {
		if err := a.JoinRemoteRoom(raw); err == nil {
			t.Fatalf("accepted unsafe room link %q", raw)
		}
	}
	if a.gateway != nil {
		t.Fatal("gateway started for an invalid link")
	}
}

func openRoomPort(t *testing.T, portsPath, raw string) int {
	t.Helper()
	app := localTestApp(t)
	app.portsPath = portsPath
	target, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	err = app.openLocalWebLocked(target, "remote")
	app.mu.Unlock()
	if err != nil {
		t.Fatalf("open %s: %v", raw, err)
	}
	port := app.gateway.Port()
	app.StopServices()
	if app.gateway != nil {
		t.Fatal("gateway survived stop")
	}
	return port
}

func TestSameRoomReusesPortAndDifferentRoomsAreIsolated(t *testing.T) {
	portsPath := filepath.Join(t.TempDir(), "localweb_ports.json")
	first := openRoomPort(t, portsPath, "https://room-one.example")
	again := openRoomPort(t, portsPath, "https://room-one.example")
	if first != again {
		t.Fatalf("same room changed port: %d -> %d", first, again)
	}
	other := openRoomPort(t, portsPath, "https://room-two.example")
	if other == first {
		t.Fatalf("different rooms share port %d", first)
	}
	// The mapping survives StopServices and is reloadable from disk.
	book, err := gateway.OpenPortBook(portsPath)
	if err != nil {
		t.Fatal(err)
	}
	key, err := url.Parse("https://room-one.example")
	if err != nil {
		t.Fatal(err)
	}
	if port, ok := book.Port(gateway.TargetKey(key)); !ok || port != first {
		t.Fatalf("mapping not persisted: %d %v", port, ok)
	}
}

func TestInProcessReopenKeepsRoomPort(t *testing.T) {
	app := localTestApp(t)
	target, err := url.Parse("https://room-in-process.example")
	if err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	if err = app.openLocalWebLocked(target, "remote"); err != nil {
		app.mu.Unlock()
		t.Fatal(err)
	}
	app.mu.Unlock()
	first := app.gateway.Port()
	app.StopServices()
	app.mu.Lock()
	if err = app.openLocalWebLocked(target, "remote"); err != nil {
		app.mu.Unlock()
		t.Fatal(err)
	}
	second := app.gateway.Port()
	app.mu.Unlock()
	defer app.StopServices()
	if first != second {
		t.Fatalf("reopen changed port: %d -> %d", first, second)
	}
}

func TestOccupiedSavedRoomPortReportsClearError(t *testing.T) {
	portsPath := filepath.Join(t.TempDir(), "localweb_ports.json")
	target, err := url.Parse("https://occupied.example")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	book, err := gateway.OpenPortBook(portsPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = book.Remember(gateway.TargetKey(target), port); err != nil {
		t.Fatal(err)
	}
	app := localTestApp(t)
	app.portsPath = portsPath
	app.mu.Lock()
	err = app.openLocalWebLocked(target, "remote")
	app.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "已被其他程序占用") {
		t.Fatalf("occupied port error = %v", err)
	}
	if app.gateway != nil {
		t.Fatal("gateway started on an occupied saved port")
	}
	// The mapping is kept so the user can retry after freeing the port.
	reloaded, err := gateway.OpenPortBook(portsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved, ok := reloaded.Port(gateway.TargetKey(target)); !ok || saved != port {
		t.Fatalf("occupied mapping was lost: %d %v", saved, ok)
	}
}
