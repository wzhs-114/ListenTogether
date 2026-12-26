package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"launcher/pkg/secretbox"
)

func TestRoomCreditMigration(t *testing.T) {
	for _, tc := range []struct{ json, name, words string }{
		{`{}`, "Vzhs", "Vzhs"},
		{`{"authorName":"ThorNex","backWords":"THORNEX"}`, "Vzhs", "Vzhs"},
		{`{"authorName":"PluvIIter","backWords":"海岸"}`, "Vzhs", "海岸"},
		{`{"authorName":"自定义","backWords":""}`, "自定义", ""},
	} {
		cfg, err := Decode([]byte(tc.json))
		if err != nil || cfg.AuthorName != tc.name || cfg.BackWords != tc.words {
			t.Fatalf("unexpected room credits for %s", tc.json)
		}
	}
}

func TestMigrationPreservesSettingsAndAddsDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "launcher_config.json")
	old := []byte(`{"serverPort":"8123","neteaseCookie":"MUSIC_U=synthetic","neteaseEnabled":false,"autoStart":false}`)
	if err := os.WriteFile(p, old, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.NeteaseAPIPort != "3000" || c.ServerPort != "8123" || c.NeteaseEnabled || c.AutoStart || !c.OpenOnStart {
		t.Fatalf("migration lost values: %+v", c)
	}
	c.NeteaseCookie = "MUSIC_U=updated"
	if err = c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	backup, _ := os.ReadFile(p + ".bak")
	previous, err := Decode(backup)
	if err != nil || previous.ServerPort != "8123" || previous.NeteaseCookie != "MUSIC_U=synthetic" ||
		strings.Contains(string(backup), "MUSIC_U=synthetic") || !strings.Contains(string(backup), secretbox.Prefix) {
		t.Fatal("backup did not preserve the previous encrypted login and port")
	}
	c, err = Read(p)
	if err != nil || c.NeteaseCookie != "MUSIC_U=updated" {
		t.Fatal("new config not persisted")
	}
}

func TestReadUpgradesOldBackupIndependently(t *testing.T) {
	for _, main := range []string{"absent", "already encrypted", "old plaintext"} {
		t.Run(main, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "launcher_config.json")
			if main == "already encrypted" {
				c := Defaults()
				c.AdminPassword = "current-password"
				if err := c.SaveTo(p); err != nil {
					t.Fatal(err)
				}
			} else if main == "old plaintext" {
				if err := os.WriteFile(p, []byte(`{"adminPassword":"current-password"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const old = `{"serverPort":"8991","adminPassword":"old-password","theme":"midnight","NeteaseCookie":"MUSIC_U=older","biliCookie":""}`
			if err := os.WriteFile(p+".bak", []byte(old), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Read(p); err != nil {
				t.Fatal(err)
			}
			safe, err := os.ReadFile(p + ".bak")
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(safe, &doc); err != nil {
				t.Fatal(err)
			}
			c, err := Decode(safe)
			if err != nil || c.AdminPassword != "old-password" || c.NeteaseCookie != "MUSIC_U=older" || c.ServerPort != "8991" ||
				strings.Contains(string(safe), "old-password") || strings.Contains(string(safe), "MUSIC_U=older") ||
				strings.Count(string(safe), secretbox.Prefix) != 2 || doc["biliCookie"] != "" || doc["theme"] != "midnight" {
				t.Fatal("lost backup data or left an unprotected field")
			}
			if main == "absent" {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatal("invented a new primary config")
				}
			}
			if _, err := Read(p); err != nil {
				t.Fatal(err)
			}
			again, err := os.ReadFile(p + ".bak")
			if err != nil || string(again) != string(safe) {
				t.Fatal("re-encrypted an already upgraded backup")
			}
		})
	}
}

func TestMigrationProtectsRepeatedCaseVariantsWithoutChangingLogin(t *testing.T) {
	data := []byte(`{"adminPassword":"stale-cleartext","AdminPassword":"effective-password","adminPassword":null,"theme":"kept"}`)
	legacy, err := Decode(data)
	if err != nil || legacy.AdminPassword != "effective-password" {
		t.Fatal("invalid legacy fixture")
	}
	protected, changed, err := ProtectRecord(data)
	if err != nil || !changed || strings.Contains(string(protected), "stale-cleartext") || strings.Contains(string(protected), "effective-password") {
		t.Fatal("left a plaintext field behind")
	}
	again, err := Decode(protected)
	if err != nil || *again != *legacy {
		t.Fatal("changed the effective account during migration")
	}
}
func TestMalformedConfigNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "launcher_config.json")
	os.WriteFile(p, []byte(`{"broken"`), 0600)
	if err := os.WriteFile(p+".bak", []byte(`{"adminPassword":"recoverable-old-password","serverPort":"8193"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(p); err == nil {
		t.Fatal("malformed config accepted")
	}
	if err := Defaults().SaveTo(p); err == nil {
		t.Fatal("malformed original overwritten")
	}
	b, _ := os.ReadFile(p)
	if string(b) != `{"broken"` {
		t.Fatal("original changed")
	}
	backup, err := os.ReadFile(p + ".bak")
	recovery, decodeErr := Decode(backup)
	if err != nil || decodeErr != nil || strings.Contains(string(backup), "recoverable-old-password") ||
		recovery.AdminPassword != "recoverable-old-password" || recovery.ServerPort != "8193" {
		t.Fatal("did not secure the usable restore point")
	}
}
func TestSaveWithoutNeteaseScrubsConfigAndBothBackups(t *testing.T) {
	p := filepath.Join(t.TempDir(), "launcher_config.json")
	c := Defaults()
	c.NeteaseCookie = "MUSIC_U=oldest-synthetic"
	c.ChatMaxHistorySize = 111
	c.QueueMaxSize = 222
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	c.AuthorName = "kept-author"
	c.NeteaseCookie = "MUSIC_U=older-synthetic"
	if err := c.SaveTo(p); err != nil {
		t.Fatal(err)
	}
	// Current file: older-synthetic; backup: oldest-synthetic; both keep the
	// unrelated settings.
	c.NeteaseCookie = "MUSIC_U=current-synthetic"
	if err := c.SaveWithoutNetease(p); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{p, p + ".bak"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		for _, secret := range []string{"MUSIC_U", "oldest-synthetic", "older-synthetic", "current-synthetic"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s still contains %q: %s", file, secret, text)
			}
		}
		var got AppConfig
		if err = json.Unmarshal(data, &got); err != nil {
			t.Fatalf("%s is not readable config: %v", file, err)
		}
		if got.ChatMaxHistorySize != 111 || got.QueueMaxSize != 222 || got.AuthorName != "kept-author" {
			t.Fatalf("%s lost unrelated settings: %+v", file, got)
		}
	}
	reloaded, err := Read(p)
	if err != nil || reloaded.NeteaseCookie != "" || reloaded.ChatMaxHistorySize != 111 {
		t.Fatalf("cleared config = %+v, %v", reloaded, err)
	}
}

func TestSaveWithoutNeteaseKeepsMalformedOriginal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "launcher_config.json")
	if err := os.WriteFile(p, []byte(`{"broken"`), 0600); err != nil {
		t.Fatal(err)
	}
	c := Defaults()
	if err := c.SaveWithoutNetease(p); err == nil {
		t.Fatal("malformed config was overwritten")
	}
	data, _ := os.ReadFile(p)
	if string(data) != `{"broken"` {
		t.Fatal("malformed original changed")
	}
}

func TestPortConflictValidation(t *testing.T) {
	c := Defaults()
	c.NeteaseAPIPort = c.ServerPort
	if c.Validate() == nil {
		t.Fatal("conflicting ports accepted")
	}
	c = Defaults()
	c.ServerPort = "invalid"
	if c.Validate() == nil {
		t.Fatal("invalid port accepted")
	}
}
