package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"launcher/pkg/config"
	"launcher/pkg/personal"
	"launcher/pkg/secretbox"
)

type personalFileState struct {
	Version     int    `json:"version"`
	Initialized bool   `json:"initialized"`
	Cookie      string `json:"cookie"`
	Inherited   bool   `json:"inherited"`
	LoggedOut   bool   `json:"loggedOut"`
}

func logoutTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	a := NewApp()
	a.configPath = filepath.Join(dir, "launcher_config.json")
	a.personalPath = filepath.Join(dir, "personal_account.json")
	a.portsPath = filepath.Join(dir, "localweb_ports.json")
	a.cfg = config.Defaults()
	a.cfg.AdminPassword = "synthetic-admin"
	a.cfg.AuthorName = "author-kept"
	a.cfg.ChatMaxHistorySize = 77
	a.cfg.QueueMaxSize = 88
	a.setSecrets()
	return a
}

func readPersonalState(t *testing.T, path string) personalFileState {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state personalFileState
	if err = json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Cookie != "" && !strings.HasPrefix(state.Cookie, secretbox.Prefix) {
		t.Fatal("personal cookie was stored in plaintext")
	}
	if state.Cookie, err = secretbox.Unseal(state.Cookie); err != nil {
		t.Fatal(err)
	}
	return state
}

func assertNoNeteaseCredential(t *testing.T, file string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"MUSIC_U", "oldest-synthetic", "current-synthetic"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("%s still contains %q", file, secret)
		}
	}
	var cfg config.AppConfig
	if err = json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("%s unreadable: %v", file, err)
	}
	if cfg.NeteaseCookie != "" || !strings.HasPrefix(cfg.AdminPassword, secretbox.Prefix) ||
		cfg.AuthorName != "author-kept" || cfg.ChatMaxHistorySize != 77 || cfg.QueueMaxSize != 88 {
		t.Fatalf("%s lost unrelated settings: %+v", file, cfg)
	}
}

func TestLogoutNeteaseClearsHostCredentialAndBackupsWithoutStoppingRoom(t *testing.T) {
	a := logoutTestApp(t)
	a.cfg.NeteaseCookie = "MUSIC_U=oldest-synthetic"
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	a.cfg.NeteaseCookie = "MUSIC_U=current-synthetic"
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	// The first personal page inherited the host credential.
	store, err := personal.New(personal.Options{
		Path:    a.personalPath,
		Inherit: func() string { return "MUSIC_U=current-synthetic" },
		Log:     func(string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	a.mu.Lock()
	a.qrKey = "pending-qr"
	a.qrGen = 3
	a.javaReady = true
	a.playerURL = "http://127.0.0.1:8080"
	a.mu.Unlock()

	message, err := a.LogoutNetease()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message, "已退出房主播放账号") || !strings.Contains(message, "一并退出") {
		t.Fatalf("logout message = %q", message)
	}
	a.mu.Lock()
	cookie := a.cfg.NeteaseCookie
	qr := a.qrKey
	javaReady := a.javaReady
	playerURL := a.playerURL
	a.mu.Unlock()
	if cookie != "" || qr != "" {
		t.Fatalf("host credential/QR survived logout: %q %q", cookie, qr)
	}
	if !javaReady || playerURL == "" {
		t.Fatal("logout stopped the running room")
	}
	assertNoNeteaseCredential(t, a.configPath)
	assertNoNeteaseCredential(t, a.configPath+".bak")
	state := readPersonalState(t, a.personalPath)
	if state.Cookie != "" || state.Inherited || !state.LoggedOut {
		t.Fatalf("inherited personal state = %+v", state)
	}
	if _, err = a.PollNeteaseLogin(); err == nil {
		t.Fatal("logout left a pollable QR")
	}
	// A later host login cannot revive the old inherited identity.
	restarted, err := personal.New(personal.Options{
		Path:    a.personalPath,
		Inherit: func() string { return "MUSIC_U=current-synthetic" },
		Client:  func() (personal.API, error) { return nil, nil },
		Log:     func(string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, err := restarted.Status(context.Background())
	if err != nil || status.LoggedIn {
		t.Fatalf("revived personal account = %+v, %v", status, err)
	}
}

func TestLogoutNeteaseKeepsExplicitPersonalAccount(t *testing.T) {
	a := logoutTestApp(t)
	a.cfg.NeteaseCookie = "MUSIC_U=host-synthetic"
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	explicit := personalFileState{
		Version:     1,
		Initialized: true,
		Cookie:      "MUSIC_U=explicit-personal-synthetic",
		Inherited:   false,
		LoggedOut:   false,
	}
	data, _ := json.Marshal(explicit)
	if err := os.WriteFile(a.personalPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	message, err := a.LogoutNetease()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(message, "一并退出") {
		t.Fatalf("explicit personal account was reported as logged out: %q", message)
	}
	state := readPersonalState(t, a.personalPath)
	if state.Cookie != explicit.Cookie || state.Inherited || state.LoggedOut {
		t.Fatalf("explicit personal account changed: %+v", state)
	}
}

func TestLogoutNeteaseDoesNotStopOpenPlayerGateway(t *testing.T) {
	a := localTestApp(t)
	defer a.StopServices()
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	a.personalPath = filepath.Join(t.TempDir(), "personal_account.json")
	a.cfg.NeteaseCookie = "MUSIC_U=live-host-synthetic"
	a.setSecrets()
	a.setPlaybackCookie(a.cfg.NeteaseCookie)
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse("https://live-room.example")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	err = a.openLocalWebLocked(target, "remote")
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	gateway := a.gateway
	store := a.personalAccount
	if gateway == nil || store == nil {
		t.Fatal("gateway or personal store was not created")
	}
	if state := readPersonalState(t, a.personalPath); state.Cookie != "MUSIC_U=live-host-synthetic" || !state.Inherited {
		t.Fatalf("personal account was not inherited: %+v", state)
	}

	if _, err = a.LogoutNetease(); err != nil {
		t.Fatal(err)
	}
	if a.gateway != gateway || a.personalAccount != store {
		t.Fatal("logout rebuilt or stopped the open room")
	}
	if response, err := http.Get(gateway.Origin() + "/"); err == nil {
		response.Body.Close()
		// Without a session the gateway rejects the request, which still
		// proves the listener stayed up.
		if response.StatusCode != http.StatusUnauthorized && response.StatusCode != http.StatusForbidden {
			t.Fatalf("gateway status after logout = %d", response.StatusCode)
		}
	} else {
		t.Fatalf("gateway listener stopped by logout: %v", err)
	}
	if state := readPersonalState(t, a.personalPath); state.Cookie != "" || !state.LoggedOut {
		t.Fatalf("live inherited account not logged out: %+v", state)
	}
}

func TestLogoutNeteaseSaveFailureLeavesBothAccountsUntouched(t *testing.T) {
	a := logoutTestApp(t)
	a.cfg.NeteaseCookie = "MUSIC_U=host-synthetic"
	a.setPlaybackCookie("MUSIC_U=host-synthetic")
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	store, err := personal.New(personal.Options{
		Path:    a.personalPath,
		Inherit: func() string { return "MUSIC_U=host-synthetic" },
		Client:  func() (personal.API, error) { return nil, nil },
		Log:     func(string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	a.mu.Lock()
	a.qrKey = "pending-qr"
	a.qrGen = 5
	a.mu.Unlock()

	// Make the host configuration unwritable so SaveWithoutNetease fails.
	if err := os.Remove(a.configPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(a.configPath, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.LogoutNetease(); err == nil {
		t.Fatal("failed host save reported logout success")
	}
	a.mu.Lock()
	cookie := a.cfg.NeteaseCookie
	qr := a.qrKey
	playback := a.getPlaybackCookie()
	a.mu.Unlock()
	if cookie != "MUSIC_U=host-synthetic" || playback != "MUSIC_U=host-synthetic" {
		t.Fatal("failed host logout dropped the in-memory credential")
	}
	if qr != "" {
		t.Fatal("failed host logout left the pending QR")
	}
	state := readPersonalState(t, a.personalPath)
	if state.Cookie != "MUSIC_U=host-synthetic" || !state.Inherited || state.LoggedOut {
		t.Fatalf("failed host save changed the inherited personal account: %+v", state)
	}
}
