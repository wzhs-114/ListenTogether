package config

import (
	"os"
	"path/filepath"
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
