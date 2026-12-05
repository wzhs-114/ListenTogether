package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"launcher/pkg/secretbox"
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
	vaultFile(t, chosen, profile.Volume, `{"version":1,"volume":0,"lastVolume":0.27}`)
	vaultFile(t, chosen, profile.Config+".bak", "must-not-travel")
	for _, name := range []string{"qa-login", "musicparty-BACKUP-17", "listentogether-backup-18", "pre-upgrade", ".musicparty-update-old", ".listentogether-update-old", ".hidden", "test-smoke", "build", "target", "node_modules", "Windows", "AppData", "ProgramData"} {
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
		stored, source := readVaultFile(t, vault, name), readVaultFile(t, chosen, name)
		switch name {
		case profile.Config:
			requireVaultSecrets(t, stored, map[string]string{"neteaseCookie": "host-fixture", "biliCookie": "bili-fixture", "adminPassword": "admin-fixture"})
			if string(source) != syntheticHost {
				t.Fatal("changed the source config")
			}
		case profile.Personal:
			requireVaultSecrets(t, stored, map[string]string{"cookie": "personal-fixture"})
			if string(source) != syntheticPersonal {
				t.Fatal("changed the source personal account")
			}
		default:
			if !bytes.Equal(stored, source) {
				t.Errorf("changed or missing record: %s", name)
			}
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

func previousVaultFixture(t *testing.T) (dir, previous, roots string) {
	t.Helper()
	root := t.TempDir()
	local := filepath.Join(root, "Local")
	t.Setenv("LOCALAPPDATA", local)
	dir = filepath.Join(local, "ListenTogether", "profile")
	previous = filepath.Join(local, "MusicParty", "profile")
	roots = filepath.Join(root, "delivery")
	t.Setenv("MUSICPARTY_PROFILE_DIR", dir)
	t.Setenv("MUSICPARTY_LEGACY_SCAN_ROOTS", roots)
	return
}

func TestPreviousSharedVaultWinsAndPreservesDPAPI(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows DPAPI")
	}
	dir, previous, roots := previousVaultFixture(t)
	hostFixture(t, filepath.Join(roots, "MusicParty-webui.17"), `{"authorName":"stale package"}`, time.Now())
	configRecord, _, err := config.ProtectRecord([]byte(syntheticHost))
	if err != nil {
		t.Fatal(err)
	}
	source := map[string]string{
		profile.Config:          string(configRecord),
		profile.Config + ".bak": string(configRecord),
		profile.Personal:        syntheticPersonal,
		profile.Nickname:        syntheticNick,
		profile.Ports:           syntheticPorts,
		profile.StateFile:       `{"initialized":true,"autoImportedFrom":"prior import"}`,
	}
	for name, contents := range source {
		vaultFile(t, previous, name, contents)
	}
	a := newLauncherShell()
	if err := a.migrateOnFirstUse(roots, previous); err != nil {
		t.Fatal(err)
	}
	a.loadVaultConfig()
	s := a.GetVaultStatus()
	if a.configErr != nil || a.cfg.NeteaseCookie != "host-fixture" || !s.HasPersonalAccount ||
		s.PreferredNickname != "海盐" || s.AutoImportedFrom != "" {
		t.Fatalf("wrong migrated vault: %+v, %v", s, a.configErr)
	}
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Config), map[string]string{
		"neteaseCookie": "host-fixture", "biliCookie": "bili-fixture", "adminPassword": "admin-fixture",
	})
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Personal), map[string]string{"cookie": "personal-fixture"})
	for name, contents := range source {
		if got := readVaultFile(t, previous, name); string(got) != contents {
			t.Errorf("changed old %s", name)
		}
		if name != profile.Personal && string(readVaultFile(t, dir, name)) != contents {
			t.Errorf("did not preserve %s verbatim", name)
		}
	}
}

func TestPreviousSharedVaultTombstonePreventsPackageScan(t *testing.T) {
	for _, tc := range []struct{ name, config, state string }{
		{"logged out", `{"neteaseCookie":"","biliCookie":"","authorName":"logged out"}`, `{"initialized":true}`},
		{"marker alone", "", `{"initialized":true}`},
		{"damaged marker", "", `{"initialized":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, previous, roots := previousVaultFixture(t)
			pkg := filepath.Join(roots, "MusicParty-webui.17")
			vaultFile(t, pkg, legacyLauncherExecutable, "")
			pkgConfig := `{"authorName":"stale package"}`
			if runtime.GOOS == "windows" {
				pkgConfig = syntheticHost
			}
			vaultFile(t, pkg, profile.Config, pkgConfig)
			vaultFile(t, previous, profile.StateFile, tc.state)
			if tc.config != "" {
				vaultFile(t, previous, profile.Config, tc.config)
			}
			a := newLauncherShell()
			for i := 0; i < 2; i++ {
				if err := a.migrateOnFirstUse(roots, previous); err != nil {
					t.Fatal(err)
				}
			}
			var state profile.State
			if err := json.Unmarshal(readVaultFile(t, dir, profile.StateFile), &state); err != nil || !state.Initialized || state.AutoImportedFrom != "" {
				t.Fatalf("lost logout marker: %+v, %v", state, err)
			}
			if tc.config == "" {
				if _, err := os.Lstat(a.configPath); !os.IsNotExist(err) {
					t.Fatalf("found config behind marker-only vault: %v", err)
				}
			} else if string(readVaultFile(t, dir, profile.Config)) != tc.config {
				t.Fatal("did not inherit the logged-out config")
			}
		})
	}
}

func TestPreviousSharedVaultPortsAloneStillPreventPackageScan(t *testing.T) {
	dir, previous, roots := previousVaultFixture(t)
	hostFixture(t, filepath.Join(roots, "stale-package"), `{"authorName":"stale"}`, time.Now())
	vaultFile(t, previous, profile.Ports, syntheticPorts)
	a := newLauncherShell()
	if err := a.migrateOnFirstUse(roots, previous); err != nil {
		t.Fatal(err)
	}
	if string(readVaultFile(t, dir, profile.Ports)) != syntheticPorts {
		t.Fatal("did not inherit ports")
	}
	if _, err := os.Lstat(a.configPath); !os.IsNotExist(err) {
		t.Fatalf("imported the stale package: %v", err)
	}
}

func TestPreviousSharedVaultPublishesNeitherRecordsNorMarkerOnStageFailure(t *testing.T) {
	dir, _, _ := previousVaultFixture(t)
	changes := map[string][]byte{
		profile.Config:    []byte(`{"biliCookie":`),
		profile.Nickname:  []byte(syntheticNick),
		profile.StateFile: []byte(`{"initialized":true}`),
	}
	if err := publishPreviousVault(dir, changes); err == nil {
		t.Fatal("accepted a broken credential snapshot")
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("migration published a partial vault: %v", err)
	}
}

func TestVaultDiscoversBothExecutableNamesWithoutPreviousSharedVault(t *testing.T) {
	for _, marker := range []string{legacyLauncherExecutable, launcherExecutable} {
		t.Run(marker, func(t *testing.T) {
			_, previous, roots := previousVaultFixture(t)
			pkg := filepath.Join(roots, "older-extraction")
			vaultFile(t, pkg, marker, "")
			vaultFile(t, pkg, profile.Config, `{"authorName":"from package"}`)
			a := newLauncherShell()
			if err := a.migrateOnFirstUse(roots, previous); err != nil {
				t.Fatal(err)
			}
			if a.cfg == nil || a.cfg.AuthorName != "from package" {
				t.Fatal("did not discover the package")
			}
		})
	}
}

func requireVaultSecrets(t *testing.T, data []byte, expected map[string]string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for field, want := range expected {
		var stored string
		if err := json.Unmarshal(fields[field], &stored); err != nil {
			t.Fatal("missing credential field:", field)
		}
		if want == "" && stored != "" || want != "" && (!strings.HasPrefix(stored, secretbox.Prefix) || bytes.Contains(data, []byte(want))) {
			t.Fatal("incorrect disk representation:", field)
		}
		if plain, err := secretbox.Unseal(stored); err != nil || plain != want {
			t.Fatal("wrong saved credential:", field)
		}
	}
}

func TestOpeningPreexistingVaultSealsBothAccountsBeforePlayerOpens(t *testing.T) {
	dir, roots := vaultFixture(t)
	hostFixture(t, roots, `{"adminPassword":"must-not-import"}`, time.Now())
	host := vaultFile(t, dir, profile.Config, syntheticHost)
	vaultFile(t, dir, profile.Config+".bak", `{"serverPort":"8124","adminPassword":"older-admin","neteaseCookie":"older-host","biliCookie":"older-bili"}`)
	vaultFile(t, dir, profile.Personal, syntheticPersonal)
	a := NewApp()
	if a.configErr != nil || a.personalAccount != nil {
		t.Fatal("opening vault should not require a player")
	}
	ui, err := a.LoadConfig()
	if err != nil || ui.NeteaseCookie != "host-fixture" || ui.AdminPassword != "admin-fixture" || ui.BiliCookie != "" || !a.GetBilibiliLoginState().Configured {
		t.Fatal("desktop credential contract changed")
	}
	s := a.GetVaultStatus()
	if s.AutoImportedFrom != "" || !s.HasPersonalAccount || s.CredentialWarning != "" {
		t.Fatal("incorrect status after in-place migration")
	}
	// Inspect raw disk bytes first: another config.Read would itself migrate.
	safe := readVaultFile(t, dir, profile.Config)
	requireVaultSecrets(t, safe, map[string]string{"neteaseCookie": "host-fixture", "biliCookie": "bili-fixture", "adminPassword": "admin-fixture"})
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Config+".bak"), map[string]string{"neteaseCookie": "older-host", "biliCookie": "older-bili", "adminPassword": "older-admin"})
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Personal), map[string]string{"cookie": "personal-fixture"})
	if again := NewApp(); again.configErr != nil || !bytes.Equal(safe, readVaultFile(t, dir, profile.Config)) {
		t.Fatal("second startup rewrote valid envelopes")
	}
	// Re-importing an already sealed snapshot on this PC is not a second seal.
	old := filepath.Join(roots, "sealed")
	vaultFile(t, old, profile.Config, string(safe))
	a.pickLegacyDirectory = func() (string, error) { return old, nil }
	if _, err := a.ImportLegacyCredentials(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(host)
	if err != nil || !bytes.Equal(data, safe) || a.getPlaybackCookie() != "host-fixture" {
		t.Fatal("same-user import changed the envelope or runtime value")
	}
}

func TestForeignVaultPreservesFileAndRecoversOneCredentialAtATime(t *testing.T) {
	dir, roots := vaultFixture(t)
	const bad = "dpapi:v1:QUJD"
	const foreign = `{"serverPort":"9357","neteaseQuality":"lossless","theme":"night","neteaseCookie":"dpapi:v1:QUJD","adminPassword":"dpapi:v1:QUJD","biliCookie":"local-bili"}`
	const backup = `{"adminPassword":"dpapi:v1:QUJD","serverPort":"9356"}`
	vaultFile(t, dir, profile.Config, foreign)
	vaultFile(t, dir, profile.Config+".bak", backup)
	if c, err := config.Read(filepath.Join(dir, profile.Config)); !errors.Is(err, secretbox.ErrUnseal) || c.ServerPort != "9357" {
		t.Fatal("config.Read did not distinguish a locked credential")
	}
	a := NewApp()
	ui, err := a.LoadConfig()
	if err != nil || ui.ServerPort != "9357" || ui.NeteaseQuality != "lossless" || ui.NeteaseCookie != "" || ui.AdminPassword != "" ||
		ui.BiliCookie != "" || !a.GetBilibiliLoginState().Configured || !a.playbackUnavailable() {
		t.Fatal("locked credentials blocked settings/recovery or escaped to the UI")
	}
	status := a.GetVaultStatus()
	if !strings.Contains(status.CredentialWarning, "请重新扫码登录或重设管理员密码") || strings.Contains(status.CredentialWarning, bad) {
		t.Fatal("missing or unsafe recovery warning")
	}
	// Mimic the Wails boundary (unexported recovery state is not round-tripped)
	// and the preparatory SaveConfig issued when the user opens the QR dialog.
	formJSON, _ := json.Marshal(ui)
	var form config.AppConfig
	if err := json.Unmarshal(formJSON, &form); err != nil || bytes.Contains(formJSON, []byte(bad)) {
		t.Fatal("envelope crossed Wails")
	}
	if err := a.SaveConfig(form, false); err != nil {
		t.Fatal(err)
	}
	if string(readVaultFile(t, dir, profile.Config)) != foreign || string(readVaultFile(t, dir, profile.Config+".bak")) != backup {
		t.Fatal("startup, status or QR preparation overwrote foreign files")
	}
	form.AdminPassword = "new-local-password"
	if err := a.SaveConfig(form, false); err != nil {
		t.Fatal(err)
	}
	data := readVaultFile(t, dir, profile.Config)
	requireVaultSecrets(t, data, map[string]string{"adminPassword": "new-local-password", "biliCookie": "local-bili"})
	if !bytes.Contains(data, []byte(bad)) || !bytes.Contains(data, []byte("night")) || !a.cfg.NeteaseLocked() {
		t.Fatal("lost another locked credential or setting")
	}
	// Existing success path, with a synthetic upstream returning a verified account.
	qr := loginTestApp(t, 803, "MUSIC_U=recovered-host")
	a.newLoginClient, a.qrKey = qr.newLoginClient, "recovery-qr"
	if result, err := a.PollNeteaseLogin(); err != nil || result.Code != 803 {
		t.Fatal("host QR could not recover the account:", err)
	}
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Config), map[string]string{"neteaseCookie": "MUSIC_U=recovered-host", "adminPassword": "new-local-password", "biliCookie": "local-bili"})
	again := NewApp()
	if again.GetVaultStatus().CredentialWarning != "" || again.cfg.ServerPort != "9357" || again.getPlaybackCookie() != "MUSIC_U=recovered-host" {
		t.Fatal("recovery did not survive restart")
	}
	// Accidentally choosing a foreign legacy package must not replace this now-working vault.
	vaultFile(t, roots, profile.Config, foreign)
	again.pickLegacyDirectory = func() (string, error) { return roots, nil }
	if _, err := again.ImportLegacyCredentials(); !errors.Is(err, secretbox.ErrUnseal) {
		t.Fatal("missing locked legacy import warning")
	}
	vaultFile(t, roots, profile.Nickname, syntheticNick)
	if r, err := again.ImportLegacyCredentials(); err != nil || r.ConfigImported || !strings.Contains(r.Summary, "已跳过本机无法解密的房主配置") || again.GetVaultStatus().PreferredNickname != "海盐" {
		t.Fatal("a foreign host blocked an independent readable record")
	}
	if post := NewApp(); post.getPlaybackCookie() != "MUSIC_U=recovered-host" {
		t.Fatal("foreign import replaced working profile")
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
	for _, name := range []string{profile.Config, profile.Config + ".bak"} {
		requireVaultSecrets(t, readVaultFile(t, vault, name), map[string]string{"neteaseCookie": "", "biliCookie": "bili-fixture", "adminPassword": "admin-fixture"})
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
	if r.Cancelled || !r.ConfigImported || !r.RestartRequired ||
		!strings.Contains(r.Summary, "已从旧版文件夹导入房主配置") || !strings.Contains(r.Summary, "应用并重启") {
		t.Fatalf("wrong result: %+v", r)
	}
	requireVaultSecrets(t, readVaultFile(t, vault, profile.Config), map[string]string{"neteaseCookie": "host-fixture", "biliCookie": "bili-fixture", "adminPassword": "admin-fixture"})
	requireVaultSecrets(t, readVaultFile(t, vault, profile.Personal), map[string]string{"cookie": "personal-fixture"})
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

func TestVaultImportsStandaloneVolumeIntoOpenStore(t *testing.T) {
	vault, roots := vaultFixture(t)
	a := NewApp()
	volume := a.volumeStoreLocked()
	previous := 0.8
	if _, err := volume.Set(&previous, nil, false); err != nil {
		t.Fatal(err)
	}
	nickname := a.nicknameStoreLocked()
	if err := nickname.Set("Before"); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(roots, "volume-only")
	vaultFile(t, old, profile.Volume, `{"version":1,"volume":0,"lastVolume":0.27}`)
	a.pickLegacyDirectory = func() (string, error) { return old, nil }
	result, err := a.ImportLegacyCredentials()
	if err != nil || !strings.Contains(result.Summary, "播放音量") {
		t.Fatalf("volume-only import: %+v %v", result, err)
	}
	want := profile.VolumePreference{Volume: 0, LastVolume: 0.27}
	disk, err := profile.DecodeVolume(readVaultFile(t, vault, profile.Volume))
	if got := volume.Get(); err != nil || disk != want || got == nil || *got != want || nickname.Get() != "Before" {
		t.Fatalf("volume import not applied independently: disk=%+v live=%+v %v", disk, got, err)
	}
	old = filepath.Join(roots, "previous-version")
	vaultFile(t, old, profile.Nickname, syntheticNick)
	a.pickLegacyDirectory = func() (string, error) { return old, nil }
	if _, err := a.ImportLegacyCredentials(); err != nil {
		t.Fatal(err)
	}
	if *volume.Get() != want || nickname.Get() != "海盐" {
		t.Fatal("old nickname import overwrote volume")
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

func TestManualImportRepairsDamagedPrimaryWithoutStagingPlaintext(t *testing.T) {
	dir, roots := vaultFixture(t)
	vaultFile(t, dir, profile.Config, `{"adminPassword":"damaged-old-value"`)
	vaultFile(t, dir, profile.Config+".bak", `{"adminPassword":"restore-value","serverPort":"9123"}`)
	a := NewApp()
	if _, err := a.LoadConfig(); err == nil {
		t.Fatal("damaged primary was silently replaced")
	}
	vaultFile(t, roots, profile.Config, syntheticHost)
	a.pickLegacyDirectory = func() (string, error) { return roots, nil }
	if r, err := a.ImportLegacyCredentials(); err != nil || !r.ConfigImported {
		t.Fatal("cannot repair damaged primary by manual import:", err)
	}
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Config), map[string]string{"adminPassword": "admin-fixture", "neteaseCookie": "host-fixture", "biliCookie": "bili-fixture"})
	requireVaultSecrets(t, readVaultFile(t, dir, profile.Config+".bak"), map[string]string{"adminPassword": "restore-value"})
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
