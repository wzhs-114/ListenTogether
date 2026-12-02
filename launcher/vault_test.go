package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/personal"
	"launcher/pkg/process"
	"launcher/pkg/profile"
)

func vaultFixture(t *testing.T) (dir, roots string) {
	t.Helper()
	root := t.TempDir()
	dir, roots = filepath.Join(root, "profile"), filepath.Join(root, "delivery")
	t.Setenv("MUSICPARTY_PROFILE_DIR", dir)
	t.Setenv("MUSICPARTY_LEGACY_SCAN_ROOTS", roots)
	return
}

func vaultFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readVaultFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hostFixture(t *testing.T, dir, content string, modified time.Time) {
	t.Helper()
	vaultFile(t, dir, "build-manifest.json", "{}")
	path := vaultFile(t, dir, profile.Config, content)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

const syntheticHost = `{"neteaseCookie":"host-fixture","biliCookie":"bili-fixture","adminPassword":"admin-fixture","authorName":"kept","neteaseApiPort":"3317"}`
const syntheticPersonal = `{"version":1,"initialized":true,"cookie":"personal-fixture","inherited":false}`
const syntheticNick = `{"version":1,"nickname":"海盐"}`
const syntheticPorts = `{"version":1,"ports":{"https://fixture.invalid":48080}}`

func TestVaultAutoImportChoosesLatestRealIdentity(t *testing.T) {
	vault, roots := vaultFixture(t)
	downloads := filepath.Join(t.TempDir(), "Downloads")
	t.Setenv("MUSICPARTY_LEGACY_SCAN_ROOTS", roots+string(os.PathListSeparator)+downloads)
	epoch := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	hostFixture(t, filepath.Join(roots, "older-used"), syntheticHost, epoch.Add(time.Hour))
	// The newest host config is empty. Its auto-created blank personal store
	// is a valid file, but is not a saved account.
	blank := filepath.Join(roots, "fresh-install")
	hostFixture(t, blank, "{}", epoch.Add(8*time.Hour))
	vaultFile(t, blank, profile.Personal, `{"initialized":true,"inherited":true}`)
	chosen := filepath.Join(downloads, "music", "packages", "webui.17")
	hostFixture(t, chosen, syntheticHost, epoch)
	path := vaultFile(t, chosen, profile.Personal, syntheticPersonal)
	if err := os.Chtimes(path, epoch.Add(2*time.Hour), epoch.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	vaultFile(t, chosen, profile.Nickname, syntheticNick)
	vaultFile(t, chosen, profile.Ports, syntheticPorts)
	vaultFile(t, chosen, profile.Config+".bak", "must-not-travel")
	for _, name := range []string{"qa-login", "musicparty-BACKUP-17", "pre-upgrade", ".musicparty-update-old", ".hidden", "test-smoke", "build", "target", "node_modules", "Windows", "AppData", "ProgramData"} {
		hostFixture(t, filepath.Join(roots, name, "nested"), syntheticHost, time.Now())
	}
	hostFixture(t, filepath.Join(chosen, "too-deep"), syntheticHost, time.Now())
	hostFixture(t, filepath.Join(roots, "broken"), `{"adminPassword":`, time.Now())
	vaultFile(t, filepath.Join(roots, "unrelated"), profile.Config, syntheticHost)
	a := NewApp()
	if a.configErr != nil {
		t.Fatal(a.configErr)
	}
	s := a.GetVaultStatus()
	if !s.Shared || s.VaultDir != vault || s.AutoImportedFrom != filepath.Base(chosen) || !s.HasPersonalAccount || s.PreferredNickname != "海盐" {
		t.Fatalf("wrong import status: %+v", s)
	}
	for _, name := range recordNames {
		if !bytes.Equal(readVaultFile(t, vault, name), readVaultFile(t, chosen, name)) {
			t.Errorf("changed or missing record: %s", name)
		}
		if runtime.GOOS != "windows" {
			st, _ := os.Stat(filepath.Join(vault, name))
			if st.Mode().Perm() != 0600 {
				t.Error("non-private record:", name)
			}
		}
	}
	if _, err := os.Stat(a.configPath + ".bak"); !os.IsNotExist(err) {
		t.Fatal("copied a legacy backup")
	}
	if filepath.Dir(a.getBinDir()) != config.GetBaseDir() || a.getPlaybackCookie() != "host-fixture" {
		t.Fatal("runtime path or playback state changed")
	}
	data := readVaultFile(t, vault, profile.StateFile)
	var state profile.State
	if json.Unmarshal(data, &state) != nil || !state.Initialized || state.AutoImportedFrom != filepath.Base(chosen) {
		t.Fatal("incorrect migration marker")
	}
	if _, err := time.Parse(time.RFC3339, state.ImportedAt); err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(s)
	for _, value := range []string{"host-fixture", "personal-fixture", "admin-fixture", "bili-fixture", downloads} {
		if strings.Contains(string(public), value) || strings.Contains(string(data), value) {
			t.Fatal("vault metadata disclosed a secret or a source path")
		}
	}
	if s := NewApp().GetVaultStatus(); s.AutoImportedFrom != "" {
		t.Fatal("repeated the first-run notice")
	}
}

func TestVaultLogoutAndBiliClearSurviveRestart(t *testing.T) {
	vault, roots := vaultFixture(t)
	hostFixture(t, roots, syntheticHost, time.Now())
	a := NewApp()
	if a.getPlaybackCookie() == "" {
		t.Fatal("missing first import")
	}
	if _, err := a.LogoutNetease(); err != nil {
		t.Fatal(err)
	}
	c, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SaveConfig(*c, true); err != nil {
		t.Fatal(err)
	}
	for _, markerOnly := range []bool{false, true} {
		if markerOnly {
			if err := os.Remove(a.configPath); err != nil {
				t.Fatal(err)
			}
		}
		again := NewApp()
		if again.configErr != nil || again.getPlaybackCookie() != "" || again.cfg.BiliCookie != "" || again.GetVaultStatus().AutoImportedFrom != "" {
			t.Fatal("old credential resurrected")
		}
	}
	if !strings.Contains(string(readVaultFile(t, vault, profile.StateFile)), "initialized") || string(readVaultFile(t, roots, profile.Config)) != syntheticHost {
		t.Fatal("source or tombstone changed")
	}
}

func TestVaultManualImportKeepsLiveRoomAndStores(t *testing.T) {
	vault, roots := vaultFixture(t)
	a := NewApp()
	// Keep the actual gateway and its HTTP handlers open across the import.
	a.loadAssets = func(string) (*gateway.Assets, error) {
		return gateway.NewAssets(map[string][]byte{"index.html": []byte("fixture")}), nil
	}
	a.newWindowHost = func() (playerWindowHost, error) { return &fakeWindowHost{}, nil }
	defer a.StopServices()
	openTestRoom(t, a, "https://current.example")
	g := a.gateway
	client := pairTestGateway(t, g)
	putNickname(t, client, g, `{"nickname":"Before"}`)
	before := a.cfg
	if err := a.SaveConfig(*before, false); err != nil {
		t.Fatal(err)
	}
	a.manager = process.NewServiceManager()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = a.manager.StartProcess("JAVA_SERVER", exe, "", nil, "-test.run=^TestBiliRoomProcessHelper$"); err != nil {
		t.Fatal(err)
	}
	a.apiReady = true
	a.apiPort = "3000"
	a.qrKey = "old-qr"
	_, pendingBili := biliTestSession(a)
	old := filepath.Join(roots, "manual")
	vaultFile(t, old, profile.Config, syntheticHost)
	vaultFile(t, old, profile.Config+".bak", "do-not-copy")
	record, _ := json.Marshal(map[string]any{"version": 1, "initialized": true, "cookie": "personal-fixture", "userId": 42, "nickname": "红心账号", "checkedAt": time.Now()})
	vaultFile(t, old, profile.Personal, string(record))
	vaultFile(t, old, profile.Nickname, syntheticNick)
	ports, _ := json.Marshal(map[string]any{"version": 1, "ports": map[string]int{"https://different.example": g.Port()}})
	vaultFile(t, old, profile.Ports, string(ports))
	bin := filepath.Join(old, "bin")
	if err = os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	a.pickLegacyDirectory = func() (string, error) { return bin, nil }
	r, err := a.ImportLegacyCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if r.Cancelled || !r.ConfigImported || !r.RestartRequired || !strings.Contains(r.Summary, "「manual」") || !strings.Contains(r.Summary, "应用并重启") {
		t.Fatalf("wrong result: %+v", r)
	}
	if a.cfg.AuthorName != "kept" || a.getPlaybackCookie() != "host-fixture" || a.qrKey != "" || pendingBili.cancel != nil || a.redactLog("admin-fixture") == "admin-fixture" {
		t.Fatal("in-memory login state was not refreshed")
	}
	if a.cfg.NeteaseAPIPort != "3317" || a.providerPortLocked() != "3000" {
		t.Fatal("running provider was redirected to a pending port")
	}
	if a.gateway != g || !a.manager.GetStatuses()["JAVA_SERVER"] || readNickname(t, client, g) != "海盐" {
		t.Fatal("existing room or nickname store was not preserved")
	}
	status, err := a.personalAccount.Status(context.Background())
	if err != nil || !status.LoggedIn || status.Nickname != "红心账号" {
		t.Fatal("open gateway did not switch personal accounts")
	}
	book := a.portBookLocked()
	if owner, ok := book.PortOwner(g.Port()); !ok || owner != a.gatewayKey {
		t.Fatal("a different room could reuse the current origin")
	}
	if _, ok := book.Port("https://different.example"); ok {
		t.Fatal("imported a conflicting room port")
	}
	back, err := config.Read(a.configPath + ".bak")
	if err != nil || back.AuthorName != before.AuthorName {
		t.Fatal("backup was not the vault's previous configuration")
	}
	if st := a.GetVaultStatus(); !st.HasPersonalAccount || st.AutoImportedFrom != "" || st.VaultDir != vault {
		t.Fatal("manual import masquerades as automatic migration")
	}
}

func TestVaultManualCancelInvalidAndFailedImport(t *testing.T) {
	vault, roots := vaultFixture(t)
	a := NewApp()
	pick := ""
	a.pickLegacyDirectory = func() (string, error) { return pick, nil }
	if r, err := a.ImportLegacyCredentials(); err != nil || !r.Cancelled {
		t.Fatal("cancel is not a clean no-op")
	}
	pick = roots
	vaultFile(t, roots, profile.Config, `{"broken"`)
	vaultFile(t, roots, profile.Personal, "null")
	vaultFile(t, roots, profile.Nickname, `["wrong shape"]`)
	vaultFile(t, roots, profile.Ports, syntheticPorts)
	if _, err := a.ImportLegacyCredentials(); err == nil {
		t.Fatal("accepted broken credentials or ports alone")
	}
	if _, err := os.Stat(vault); !os.IsNotExist(err) {
		t.Fatal("cancel/invalid selection initialized the vault")
	}
	// A valid nickname can be imported on its own. Never copy the corrupt
	// launcher JSON alongside it, or use it to replace an existing account.
	vaultFile(t, roots, profile.Nickname, syntheticNick)
	if r, err := a.ImportLegacyCredentials(); err != nil || r.ConfigImported {
		t.Fatal("nickname-only import failed:", err)
	}
	if _, err := os.Stat(a.configPath); !os.IsNotExist(err) {
		t.Fatal("corrupt host config was copied")
	}
	vaultFile(t, roots, profile.Config, syntheticHost)
	vaultFile(t, roots, profile.Personal, syntheticPersonal)
	if err := os.Mkdir(a.personalPath, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImportLegacyCredentials(); err == nil {
		t.Fatal("reported a partial import as successful")
	}
	if _, err := os.Stat(a.configPath); !os.IsNotExist(err) || a.getPlaybackCookie() != "" {
		t.Fatal("failed import changed disk or memory")
	}
}

func TestVaultFreshUseWritesTombstone(t *testing.T) {
	for _, which := range []string{"launcher", "personal", "nickname", "ports"} {
		t.Run(which, func(t *testing.T) {
			dir, _ := vaultFixture(t)
			a := NewApp()
			_ = a.GetVaultStatus()
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatal("reading status initialized a blank profile")
			}
			var err error
			switch which {
			case "launcher":
				err = a.SaveConfig(*a.cfg, false)
			case "personal":
				_, err = personal.New(personal.Options{Path: a.personalPath})
			case "nickname":
				err = a.nicknameStoreLocked().Set("新称呼")
			case "ports":
				err = a.portBookLocked().Remember("https://fixture.invalid", 49222)
			}
			if err != nil {
				t.Fatal(err)
			}
			var state profile.State
			if json.Unmarshal(readVaultFile(t, dir, profile.StateFile), &state) != nil || !state.Initialized || state.AutoImportedFrom != "" {
				t.Fatal("missing fresh-use marker")
			}
		})
	}
}

func TestVaultExistingIdentityPreventsScanning(t *testing.T) {
	for _, name := range []string{profile.Config, profile.Nickname, profile.Personal, profile.StateFile} {
		t.Run(name, func(t *testing.T) {
			dir, roots := vaultFixture(t)
			vaultFile(t, dir, name, "{}")
			hostFixture(t, roots, syntheticHost, time.Now())
			if a := NewApp(); a.getPlaybackCookie() != "" || a.autoImportedFrom != "" {
				t.Fatal("overwrote an existing profile")
			}
			if name != profile.StateFile {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
				if a := NewApp(); a.getPlaybackCookie() != "" || a.autoImportedFrom != "" {
					t.Fatal("removing a pre-existing identity reopened migration")
				}
			}
		})
	}
}

func TestVaultDefaultIsolationAndExplicitRootsOnly(t *testing.T) {
	mockLocal := t.TempDir()
	t.Setenv("LOCALAPPDATA", mockLocal)
	t.Setenv("MUSICPARTY_PROFILE_DIR", "")
	roots := filepath.Join(t.TempDir(), "candidate")
	hostFixture(t, roots, syntheticHost, time.Now())
	t.Setenv("MUSICPARTY_LEGACY_SCAN_ROOTS", roots)
	a := NewApp()
	if s := a.GetVaultStatus(); s.Shared || s.VaultDir != config.GetBaseDir() || s.AutoImportedFrom != "" || a.getPlaybackCookie() == "host-fixture" {
		t.Fatal("default test mode escaped EXE directory")
	}
	t.Setenv("MUSICPARTY_RUNTIME_SMOKE", "1")
	if NewApp().sharedProfile {
		t.Fatal("smoke mode used shared profile")
	}
	t.Setenv("MUSICPARTY_PROFILE_DIR", filepath.Join(t.TempDir(), "override"))
	t.Setenv("MUSICPARTY_LEGACY_SCAN_ROOTS", "")
	if a = NewApp(); !a.sharedProfile || a.autoImportedFrom != "" || len(legacyRoots(roots)) > 0 {
		t.Fatal("isolated override scanned ambient directories")
	}
	if entries, err := os.ReadDir(mockLocal); err != nil || len(entries) != 0 {
		t.Fatal("touched the real-profile location")
	}
}

func TestVaultInstallRootsAndInPlaceUpgrade(t *testing.T) {
	// Exercise production root selection without consulting any real known folders.
	volume := filepath.VolumeName(t.TempDir()) + string(os.PathSeparator)
	base := filepath.Join(volume, "MusicParty-fixtures", "delivery", "new")
	desktop := filepath.Join(volume, "Users", "fixture", "Desktop")
	roots := installRoots(base, []string{desktop})
	want := []scanRoot{{base, 0}, {filepath.Dir(base), 2}, {filepath.Dir(filepath.Dir(base)), 2}, {desktop, 3}}
	if len(roots) != len(want) {
		t.Fatal("missing install or user search roots")
	}
	for i := range want {
		if roots[i] != want[i] {
			t.Errorf("root %d = %+v", i, roots[i])
		}
	}

	vault, delivery := vaultFixture(t)
	base = filepath.Join(delivery, "in-place")
	vaultFile(t, base, profile.Config, syntheticHost) // no manifest or exe marker here
	vaultFile(t, filepath.Join(delivery, "unrelated"), profile.Config, syntheticHost)
	vaultFile(t, vault, profile.Config, syntheticHost)
	var hits []string
	walkLegacy(context.Background(), []scanRoot{{base, 0}, {delivery, 2}}, base, vault, func(dir string) { hits = append(hits, dir) })
	if len(hits) == 0 {
		t.Fatal("missed old files beside the new executable")
	}
	for _, hit := range hits {
		if hit != base {
			t.Fatal("visited own vault or unrelated package:", hit)
		}
	}
}

func TestVaultDoesNotFollowLinkedLegacyFilesOrFolders(t *testing.T) {
	vault, roots := vaultFixture(t)
	outside := filepath.Join(t.TempDir(), "outside")
	hostFixture(t, outside, syntheticHost, time.Now())
	vaultFile(t, roots, "README-INTEGRATED.md", "fixture")
	if err := os.Symlink(outside, filepath.Join(roots, "link")); err != nil {
		t.Skip("symlink creation unavailable:", err)
	}
	if err := os.Symlink(filepath.Join(outside, profile.Config), filepath.Join(roots, profile.Config)); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	if _, err := os.Stat(vault); !os.IsNotExist(err) || a.getPlaybackCookie() != "" {
		t.Fatal("followed an automatic scan link")
	}
	a.pickLegacyDirectory = func() (string, error) { return filepath.Join(roots, "link"), nil }
	if _, err := a.ImportLegacyCredentials(); err == nil {
		t.Fatal("followed a selected linked directory")
	}
}
