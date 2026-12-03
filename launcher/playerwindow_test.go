package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
)

type fakeChild struct {
	done chan struct{}
	once sync.Once
	mu   sync.Mutex
	kill int
}

func newFakeChild() *fakeChild { return &fakeChild{done: make(chan struct{})} }

func (c *fakeChild) Done() <-chan struct{} { return c.done }

func (c *fakeChild) Kill() {
	c.mu.Lock()
	c.kill++
	c.mu.Unlock()
	c.once.Do(func() { close(c.done) })
}

func (c *fakeChild) exit() { c.once.Do(func() { close(c.done) }) }

func (c *fakeChild) killCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kill
}

func TestParseLaunchMode(t *testing.T) {
	goodEnv := map[string]string{
		playerControlEnvVar: "127.0.0.1:52341",
		playerTokenEnvVar:   strings.Repeat("a", 43),
	}
	lookup := func(env map[string]string) func(string) string {
		return func(key string) string { return env[key] }
	}
	if mode, _, err := parseLaunchMode(nil, lookup(goodEnv)); err != nil || mode != launchModeLauncher {
		t.Fatalf("plain args = %v, %v", mode, err)
	}
	if mode, _, err := parseLaunchMode([]string{"-loglevel", "debug"}, lookup(goodEnv)); err != nil || mode != launchModeLauncher {
		t.Fatalf("unrelated args = %v, %v", mode, err)
	}
	mode, spec, err := parseLaunchMode([]string{"--player-window"}, lookup(goodEnv))
	if err != nil || mode != launchModePlayerWindow {
		t.Fatalf("player mode = %v, %v", mode, err)
	}
	if spec.Control != "127.0.0.1:52341" || spec.Token != goodEnv[playerTokenEnvVar] {
		t.Fatalf("player spec = %+v", spec)
	}
	if _, _, err := parseLaunchMode([]string{"--player-window"}, lookup(nil)); err == nil {
		t.Fatal("player mode accepted a missing control channel")
	}
	for _, bad := range []map[string]string{
		{playerControlEnvVar: "10.0.0.5:1234", playerTokenEnvVar: strings.Repeat("a", 43)},
		{playerControlEnvVar: "127.0.0.1:0", playerTokenEnvVar: strings.Repeat("a", 43)},
		{playerControlEnvVar: "127.0.0.1:52341", playerTokenEnvVar: "short"},
		{playerControlEnvVar: "not-a-host", playerTokenEnvVar: strings.Repeat("a", 43)},
	} {
		if _, _, err := parseLaunchMode([]string{"--player-window"}, lookup(bad)); err == nil {
			t.Fatalf("player mode accepted invalid channel %+v", bad)
		}
	}
}

func TestPlayerShellUsesInlineFavicon(t *testing.T) {
	response := httptest.NewRecorder()
	servePlayerShell(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml;base64,`) {
		t.Fatal("player shell did not serve its inline SVG favicon")
	}
}

func TestBuildPlayerWindowOptionsUsesIsolatedNativeWindow(t *testing.T) {
	dataPath := `C:\Temp\ListenTogether\player-window`
	opts := buildPlayerWindowOptions(dataPath)
	if opts.WindowStartState != options.Maximised {
		t.Fatalf("start state = %v", opts.WindowStartState)
	}
	if !opts.Frameless {
		t.Fatal("player window must hide the native caption so the in-page chrome is the only title bar")
	}
	if opts.DisableResize {
		t.Fatal("frameless player window must stay resizable")
	}
	if opts.Width <= 0 || opts.Height <= 0 || opts.MinWidth <= 0 || opts.MinHeight <= 0 {
		t.Fatalf("invalid window size: %dx%d min %dx%d", opts.Width, opts.Height, opts.MinWidth, opts.MinHeight)
	}
	if opts.SingleInstanceLock != nil {
		t.Fatal("player window must not join the launcher single-instance lock")
	}
	if len(opts.Bind) != 0 {
		t.Fatal("player window must not expose Go bindings")
	}
	if opts.BindingsAllowedOrigins != playerChromeAllowedOrigin {
		t.Fatalf("runtime message origins = %q, want the player's loopback origin only", opts.BindingsAllowedOrigins)
	}
	if opts.Windows == nil || opts.Windows.WebviewUserDataPath != dataPath {
		t.Fatalf("player window profile = %+v", opts.Windows)
	}
	if opts.AssetServer == nil || opts.AssetServer.Handler == nil {
		t.Fatal("player window shell handler missing")
	}
	if opts.Title != "ListenTogether · 一起听 · 播放窗口" {
		t.Fatalf("title = %q", opts.Title)
	}
}

func TestDispatchPlayerModeNeverBuildsLauncherApp(t *testing.T) {
	oldLauncher := runLauncherWindowFunc
	oldPlayer := runPlayerWindowFunc
	t.Cleanup(func() {
		runLauncherWindowFunc = oldLauncher
		runPlayerWindowFunc = oldPlayer
	})
	launcherCalls, playerCalls := 0, 0
	runLauncherWindowFunc = func() error { launcherCalls++; return nil }
	runPlayerWindowFunc = func(playerWindowSpec) error { playerCalls++; return nil }

	env := map[string]string{
		playerControlEnvVar: "127.0.0.1:52341",
		playerTokenEnvVar:   strings.Repeat("a", 43),
	}
	if err := dispatch([]string{"--player-window"}, func(key string) string { return env[key] }); err != nil {
		t.Fatal(err)
	}
	if playerCalls != 1 || launcherCalls != 0 {
		t.Fatalf("player dispatch: launcher=%d player=%d", launcherCalls, playerCalls)
	}
	// A player flag without the launcher-provided channel must fail before any
	// window (or App) is created.
	playerCalls, launcherCalls = 0, 0
	if err := dispatch([]string{"--player-window"}, func(string) string { return "" }); err == nil {
		t.Fatal("player mode without a channel was accepted")
	}
	if playerCalls != 0 || launcherCalls != 0 {
		t.Fatalf("failed player dispatch ran a window: launcher=%d player=%d", launcherCalls, playerCalls)
	}
	// Normal launch still goes through the launcher path.
	playerCalls, launcherCalls = 0, 0
	if err := dispatch(nil, func(string) string { return "" }); err != nil {
		t.Fatal(err)
	}
	if launcherCalls != 1 || playerCalls != 0 {
		t.Fatalf("normal dispatch: launcher=%d player=%d", launcherCalls, playerCalls)
	}
}

func TestPlayerWebviewDataPathIsSeparateFromLauncher(t *testing.T) {
	base := `C:\Users\synthetic\AppData\Local`
	got := playerWebviewUserDataPath(base)
	if got != filepath.Join(base, "ListenTogether", "player-window") {
		t.Fatalf("player profile path = %q", got)
	}
	if !strings.HasPrefix(got, base) {
		t.Fatalf("player profile escaped base: %q", got)
	}
	if playerWebviewUserDataPath("") == got {
		t.Fatal("empty base did not fall back")
	}
}

func TestPlayerWebviewMigrationKeepsExistingState(t *testing.T) {
	base := t.TempDir()
	previous := filepath.Join(base, "MusicParty", "player-window")
	path := filepath.Join("EBWebView", "Default", "Local Storage", "leveldb")
	vaultFile(t, filepath.Join(previous, path), "000003.log", "old room preferences")
	if err := os.MkdirAll(playerWebviewUserDataPath(base), 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := migratePlayerWebviewData(base)
	if err != nil || dir != filepath.Join(base, "ListenTogether", "player-window") {
		t.Fatalf("player data path: %s, %v", dir, err)
	}
	if string(readVaultFile(t, filepath.Join(dir, path), "000003.log")) != "old room preferences" {
		t.Fatal("did not inherit WebView2 data")
	}
	file := vaultFile(t, filepath.Join(dir, path), "000003.log", "new room preferences")
	if _, err := migratePlayerWebviewData(base); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "new room preferences" {
		t.Fatal("overwrote the new profile")
	}
	if string(readVaultFile(t, filepath.Join(previous, path), "000003.log")) != "old room preferences" {
		t.Fatal("changed the old profile")
	}
}

func TestValidatePlayerBootstrapURL(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:52341/__mp/bootstrap?t=abc&window=1",
		"http://localhost:8080/__mp/bootstrap?t=abc&window=1",
	}
	for _, raw := range valid {
		if err := validatePlayerBootstrapURL(raw); err != nil {
			t.Fatalf("rejected %q: %v", raw, err)
		}
	}
	invalid := []string{
		"",
		"https://127.0.0.1:52341/__mp/bootstrap?t=abc&window=1",
		"http://10.0.0.5:52341/__mp/bootstrap?t=abc&window=1",
		"http://evil.example/__mp/bootstrap?t=abc&window=1",
		"file:///C:/secret.html",
		"http://127.0.0.1:52341/__mp/bootstrap?window=1",
		"http://127.0.0.1:52341/__mp/bootstrap?t=abc",
		"http://127.0.0.1:52341/__mp/bootstrap?t=abc&window=2",
		"http://127.0.0.1:52341/__mp/bootstrap?t=abc&window=1&extra=1",
		"http://127.0.0.1:52341/other?t=abc&window=1",
		"http://user:pass@127.0.0.1:52341/__mp/bootstrap?t=abc&window=1",
		"http://127.0.0.1:52341/__mp/bootstrap?t=abc&window=1#fragment",
	}
	for _, raw := range invalid {
		if err := validatePlayerBootstrapURL(raw); err == nil {
			t.Fatalf("accepted unsafe player URL %q", raw)
		}
	}
}

func TestPlayerWindowReusesOneProcessAndCoalescesNavigation(t *testing.T) {
	w := newPlayerWindow("", func(string) {})
	w.readyTimeout = 10 * time.Millisecond
	w.closeGrace = 50 * time.Millisecond
	t.Cleanup(w.Close)

	var spawned []*fakeChild
	var mu sync.Mutex
	w.spawn = func(control, token string) (playerChild, error) {
		if !strings.HasPrefix(control, "127.0.0.1:") {
			t.Errorf("control address = %q", control)
		}
		if len(token) < minPlayerTokenBytes {
			t.Errorf("token too short: %d", len(token))
		}
		child := newFakeChild()
		mu.Lock()
		spawned = append(spawned, child)
		mu.Unlock()
		return child, nil
	}
	urlA := "http://127.0.0.1:52341/__mp/bootstrap?t=a&window=1"
	urlB := "http://127.0.0.1:52341/__mp/bootstrap?t=b&window=1"
	urlC := "http://127.0.0.1:52341/__mp/bootstrap?t=c&window=1"
	minted := 0
	ticket := func(raw string) func() string {
		return func() string {
			minted++
			return raw
		}
	}

	if err := w.Show("key-a", ticket(urlA)); err != nil {
		t.Fatal(err)
	}
	w.markConnected()
	if err := w.Show("key-a", ticket(urlB)); err != nil {
		t.Fatal(err)
	}
	if minted != 1 {
		t.Fatalf("focusing the same room minted %d tickets", minted)
	}
	if err := w.Show("key-b", ticket(urlC)); err != nil {
		t.Fatal(err)
	}
	if minted != 2 {
		t.Fatalf("navigation minted %d tickets", minted)
	}
	mu.Lock()
	spawns := len(spawned)
	mu.Unlock()
	if spawns != 1 {
		t.Fatalf("player window spawned %d times for one window", spawns)
	}

	// The queued focus then the newest navigation are delivered over the
	// authenticated control channel.
	first := controlPoll(t, w)
	if first.Type != "focus" {
		t.Fatalf("first command = %+v", first)
	}
	second := controlPoll(t, w)
	if second.Type != "navigate" || second.URL != urlC {
		t.Fatalf("navigation command = %+v", second)
	}
	if third := controlPoll(t, w); third.Type != "" {
		t.Fatalf("obsolete navigation replayed: %+v", third)
	}

	// A personal close of the window must not be treated as a room stop: the
	// next open reuses the same host and starts exactly one new process.
	mu.Lock()
	spawned[0].exit()
	mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	if err := w.Show("key-b", ticket(urlC)); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	spawns = len(spawned)
	dead := spawned[0]
	mu.Unlock()
	if spawns != 2 {
		t.Fatalf("closed window was not replaced: spawns=%d", spawns)
	}
	if dead.killCount() != 0 {
		t.Fatalf("already-exited window was killed again: %d", dead.killCount())
	}
}

func controlPoll(t *testing.T, w *playerWindow) windowCommand {
	t.Helper()
	w.mu.Lock()
	token := w.token
	handler := w.server.Handler
	w.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	request := httptest.NewRequest(http.MethodGet, playerControlPath+"?wait=1", nil).WithContext(ctx)
	request.Header.Set("X-MusicParty-Token", token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code == http.StatusNoContent {
		return windowCommand{}
	}
	if recorder.Code != http.StatusOK {
		t.Fatalf("control status = %d", recorder.Code)
	}
	var command windowCommand
	if err := json.NewDecoder(recorder.Body).Decode(&command); err != nil {
		t.Fatal(err)
	}
	return command
}

func TestPlayerWindowControlChannelRequiresToken(t *testing.T) {
	w := newPlayerWindow("", func(string) {})
	w.closeGrace = 50 * time.Millisecond
	t.Cleanup(w.Close)
	// The control server is created by the first Show; fake the spawn so no
	// process is started.
	w.spawn = func(string, string) (playerChild, error) { return newFakeChild(), nil }
	w.readyTimeout = 5 * time.Millisecond
	if err := w.Show("key", func() string { return "http://127.0.0.1:1/__mp/bootstrap?t=x&window=1" }); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	handler := w.server.Handler
	w.mu.Unlock()
	request := httptest.NewRequest(http.MethodGet, playerControlPath+"?wait=1", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated control request = %d", recorder.Code)
	}
	// Wrong token is also rejected.
	request = httptest.NewRequest(http.MethodGet, playerControlPath+"?wait=1", nil)
	request.Header.Set("X-MusicParty-Token", strings.Repeat("b", 43))
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-token control request = %d", recorder.Code)
	}
}

func TestPlayerWindowCloseSendsCloseAndReleasesServer(t *testing.T) {
	w := newPlayerWindow("", func(string) {})
	w.readyTimeout = 5 * time.Millisecond
	w.closeGrace = 20 * time.Millisecond
	child := newFakeChild()
	w.spawn = func(string, string) (playerChild, error) { return child, nil }
	if err := w.Show("key", func() string { return "http://127.0.0.1:1/__mp/bootstrap?t=x&window=1" }); err != nil {
		t.Fatal(err)
	}
	// Consume the initial navigation so the close command is next.
	command := controlPoll(t, w)
	if command.Type != "navigate" {
		t.Fatalf("initial command = %+v", command)
	}
	w.Close()
	if child.killCount() == 0 {
		// The fake child does not consume the close command; Close kills it
		// after the grace period, which is the required safety net.
		t.Fatal("unresponsive window was not killed")
	}
	w.mu.Lock()
	listener := w.listener
	closed := w.closed
	w.mu.Unlock()
	if !closed || listener != nil {
		t.Fatalf("closed=%v listener=%v", closed, listener)
	}
	// Any further Show is refused rather than silently spawning a new window.
	if err := w.Show("key", func() string { return "http://127.0.0.1:1/__mp/bootstrap?t=x&window=1" }); err == nil {
		t.Fatal("closed host accepted another window")
	}
}
