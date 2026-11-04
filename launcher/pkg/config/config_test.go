package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	if string(backup) != string(old) {
		t.Fatal("backup was not preserved")
	}
	c, err = Read(p)
	if err != nil || c.NeteaseCookie != "MUSIC_U=updated" {
		t.Fatal("new config not persisted")
	}
}
func TestMalformedConfigNeverOverwritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "launcher_config.json")
	os.WriteFile(p, []byte(`{"broken"`), 0600)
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
