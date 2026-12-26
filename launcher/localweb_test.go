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
	"sync"
	"testing"
	"time"

	"launcher/pkg/gateway"
)

// fakeWindowHost records how the App drives the single desktop player window.
// Like the real host, it only asks for a ticket when it navigates.
type fakeWindowHost struct {
	mu      sync.Mutex
	keys    []string
	urls    []string
	shows   int
	closes  int
	lastKey string
}

func (f *fakeWindowHost) Show(key string, newURL func() string) error {
	f.mu.Lock()
	f.keys = append(f.keys, key)
	f.shows++
	focus := f.lastKey == key
	if !focus {
		f.lastKey = key
	}
	f.mu.Unlock()
	if focus {
		return nil
	}
	raw := ""
	if newURL != nil {
		raw = newURL()
	}
	f.mu.Lock()
	f.urls = append(f.urls, raw)
	f.mu.Unlock()
	return nil
}

func (f *fakeWindowHost) Close() {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
}

func (f *fakeWindowHost) shown() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.shows
}

// minted counts navigation tickets. Focusing the same room must not mint one.
func (f *fakeWindowHost) minted() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.urls)
}

func (f *fakeWindowHost) lastURL() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.urls) == 0 {
		return ""
	}
	return f.urls[len(f.urls)-1]
}

func (f *fakeWindowHost) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closes
}

func (f *fakeWindowHost) hostKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.keys...)
}

func localTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	a := NewApp()
	a.personalPath = filepath.Join(dir, "personal_account.json")
	a.portsPath = filepath.Join(dir, "localweb_ports.json")
	a.nicknamePath = filepath.Join(dir, "player_nickname.json")
	a.ctx = nil
	a.loadAssets = func(string) (*gateway.Assets, error) {
		return gateway.NewAssets(map[string][]byte{"index.html": []byte("<html>local-launcher-page</html>")}), nil
	}
	a.newGateway = gateway.Start
	fake := &fakeWindowHost{}
	a.newWindowHost = func() (playerWindowHost, error) { return fake, nil }
	return a
}

func windowHost(t *testing.T, a *App) *fakeWindowHost {
	t.Helper()
	host, ok := a.windowHost.(*fakeWindowHost)
	if !ok {
		t.Fatalf("window host = %T", a.windowHost)
	}
	return host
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
	host := windowHost(t, a)
	if host.shown() != 1 {
		t.Fatalf("player window shown %d times", host.shown())
	}
	bootstrap := host.lastURL()
	if bootstrap == "" || !strings.Contains(bootstrap, "window=1") {
		t.Fatalf("player window did not receive a window bootstrap URL: %q", bootstrap)
	}
	resp, err := client.Get(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	hop, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	// The window bootstrap answers with a same-origin hop page: a redirect from
	// the Wails shell origin would not carry the Strict session cookie.
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(hop), `location.replace("/")`) {
		t.Fatalf("window bootstrap = %d %s", resp.StatusCode, hop)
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

func TestRoomEntryFollowsLauncherEvenWhenAddressIsReused(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	index, err := os.ReadFile("../music-party-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	assets := gateway.NewAssets(map[string][]byte{"index.html": index})
	a.loadAssets = func(string) (*gateway.Assets, error) { return assets, nil }
	target, _ := url.Parse("http://127.0.0.1:28765")
	var first *gateway.Gateway
	for i, mode := range []string{"local", "remote", "local"} {
		a.mu.Lock()
		err = a.openLocalWebLocked(target, mode)
		a.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = a.gateway
		}
		if a.gateway != first || windowHost(t, a).minted() != i+1 {
			t.Fatal("a change of entry must navigate without replacing the room gateway")
		}
		client := pairTestGateway(t, a.gateway)
		for _, path := range []string{"/", "/index.html", "/room/deep"} {
			resp, err := client.Get(a.gateway.Origin() + path)
			if err != nil {
				t.Fatal(err)
			}
			page, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || !strings.Contains(string(page), `data-room-entry="`+mode+`"`) {
				t.Fatalf("%s entry missing on %s (status %d)", mode, path, resp.StatusCode)
			}
		}
	}
}

func TestSameRoomReusesGatewayAndSingleWindow(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	target, err := url.Parse("https://same-room.example")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	if err = a.openLocalWebLocked(target, "remote"); err != nil {
		a.mu.Unlock()
		t.Fatal(err)
	}
	a.mu.Unlock()
	firstGateway := a.gateway
	firstStore := a.personalAccount
	firstPort := a.gateway.Port()
	host := windowHost(t, a)

	a.mu.Lock()
	err = a.openLocalWebLocked(target, "remote")
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if a.gateway != firstGateway || a.personalAccount != firstStore {
		t.Fatal("reopening the same room rebuilt the gateway or personal store")
	}
	if a.gateway.Port() != firstPort {
		t.Fatalf("reopened room changed port: %d -> %d", firstPort, a.gateway.Port())
	}
	if a.windowHost != host {
		t.Fatal("reopening the same room recreated the player window host")
	}
	if host.shown() != 2 {
		t.Fatalf("same room show calls = %d", host.shown())
	}
	if host.minted() != 1 {
		t.Fatalf("focusing the same room minted %d tickets", host.minted())
	}
	keys := host.hostKeys()
	if len(keys) != 2 || keys[0] != keys[1] {
		t.Fatalf("same room keys = %v", keys)
	}
}

func TestDifferentRoomRebuildsGatewayAndNavigatesSameWindow(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	first, err := url.Parse("https://room-one.example")
	if err != nil {
		t.Fatal(err)
	}
	second, err := url.Parse("https://room-two.example")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	if err = a.openLocalWebLocked(first, "remote"); err != nil {
		a.mu.Unlock()
		t.Fatal(err)
	}
	a.mu.Unlock()
	oldGateway := a.gateway
	oldPort := a.gateway.Port()
	host := windowHost(t, a)
	firstKey := host.hostKeys()[0]

	a.mu.Lock()
	err = a.openLocalWebLocked(second, "remote")
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if a.gateway == oldGateway {
		t.Fatal("different room reused the old gateway")
	}
	if a.windowHost != host {
		t.Fatal("different room created a second player window")
	}
	if host.shown() != 2 {
		t.Fatalf("different room show calls = %d", host.shown())
	}
	keys := host.hostKeys()
	if keys[1] == firstKey {
		t.Fatalf("new room key did not change: %v", keys)
	}
	// The old gateway listener is gone, so a stale page cannot keep the room.
	if _, err := http.Get("http://127.0.0.1:" + strconv.Itoa(oldPort) + "/"); err == nil {
		t.Fatal("old gateway listener survived the room switch")
	}
	if !strings.Contains(host.lastURL(), "window=1") || host.lastURL() == "" {
		t.Fatalf("new room did not navigate the window: %q", host.lastURL())
	}
	if host.minted() != 2 {
		t.Fatalf("room switch minted %d tickets", host.minted())
	}
}

func TestRebuiltGatewayForSameRoomNavigatesWindowAgain(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	target, err := url.Parse("https://rebuilt-room.example")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	if err = a.openLocalWebLocked(target, "remote"); err != nil {
		a.mu.Unlock()
		t.Fatal(err)
	}
	a.mu.Unlock()
	host := windowHost(t, a)
	firstKey := host.hostKeys()[0]
	// Simulate a gateway rebuild for the same room (port retry/restart): the
	// previous listener is gone, so focusing without navigating would leave a
	// dead page in the window.
	a.mu.Lock()
	a.stopGatewayLocked()
	err = a.openLocalWebLocked(target, "remote")
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	keys := host.hostKeys()
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("rebuilt gateway reused the window identity: %v", keys)
	}
	if firstKey != keys[0] {
		t.Fatalf("unexpected first key %q", firstKey)
	}
	if host.minted() != 2 {
		t.Fatalf("rebuilt gateway minted %d tickets", host.minted())
	}
}

func TestStopServicesClosesPlayerWindow(t *testing.T) {
	a := localTestApp(t)
	target, err := url.Parse("https://close-window.example")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	if err = a.openLocalWebLocked(target, "remote"); err != nil {
		a.mu.Unlock()
		t.Fatal(err)
	}
	a.mu.Unlock()
	host := windowHost(t, a)
	a.StopServices()
	if host.closeCount() != 1 {
		t.Fatalf("window close calls = %d", host.closeCount())
	}
	if a.windowHost != nil || a.gateway != nil || a.personalAccount != nil {
		t.Fatal("services did not release window/gateway state")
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

func TestOccupiedSavedRoomPortOpensWindowAndReservesOldOrigin(t *testing.T) {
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
	defer app.StopServices()
	app.portsPath = portsPath
	app.mu.Lock()
	err = app.openLocalWebLocked(target, "remote")
	app.mu.Unlock()
	if err != nil {
		t.Fatalf("opening with an occupied port failed: %v", err)
	}
	newPort := app.gateway.Port()
	windowURL, err := url.Parse(windowHost(t, app).lastURL())
	if err != nil || newPort == port || windowURL.Port() != strconv.Itoa(newPort) || windowURL.Query().Get("window") != "1" {
		t.Fatal("independent window was not sent to the replacement port")
	}
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal("the existing listener was disturbed:", err)
	}
	conn.Close()
	reloaded, err := gateway.OpenPortBook(portsPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved, ok := reloaded.Port(gateway.TargetKey(target)); !ok || saved != newPort {
		t.Fatalf("replacement mapping was lost: %d %v", saved, ok)
	}
	if owner, ok := reloaded.PortOwner(port); !ok || owner == gateway.TargetKey(target) {
		t.Fatal("old origin is no longer reserved across restarts")
	}
}
