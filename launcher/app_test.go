package main

import (
	"encoding/json"
	"fmt"
	"launcher/pkg/config"
	"launcher/pkg/login"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loginTestApp(t *testing.T, code int, cookie string) *App {
	t.Helper()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	a.cfg = config.Defaults()
	a.cfg.NeteaseCookie = "MUSIC_U=previous-test"
	a.setSecrets()
	a.qrKey = "synthetic-qr"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/status" {
			fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"合成账号","userId":42}}}`)
			return
		}
		fmt.Fprintf(w, `{"code":%d,"cookie":%q}`, code, cookie)
	}))
	t.Cleanup(s.Close)
	a.newLoginClient = func(string) *login.Client { return &login.Client{BaseURL: s.URL, HTTP: s.Client()} }
	return a
}
func TestSuccessfulLoginPersistsAndBacksUp(t *testing.T) {
	a := loginTestApp(t, 803, "MUSIC_U=new-synthetic")
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	result, err := a.PollNeteaseLogin()
	if err != nil || result.Code != 803 {
		t.Fatalf("login failed: %v", err)
	}
	c, err := config.Read(a.configPath)
	if err != nil || c.NeteaseCookie != "MUSIC_U=new-synthetic" || a.qrKey != "" {
		t.Fatal("login was not persisted")
	}
	b, err := os.ReadFile(a.configPath + ".bak")
	previous, decodeErr := config.Decode(b)
	if err != nil || decodeErr != nil || previous.NeteaseCookie != "MUSIC_U=previous-test" || strings.Contains(string(b), "previous-test") {
		t.Fatal("previous login not backed up securely")
	}
	b, _ = json.Marshal(result)
	if strings.Contains(string(b), "new-synthetic") {
		t.Fatal("cookie exposed to frontend")
	}
	if strings.Contains(a.redactLog("unlabelled MUSIC_U=new-synthetic"), "new-synthetic") {
		t.Fatal("credential leaked to log")
	}
}
func TestFailedSaveKeepsPreviousAccountAndAllowsRetry(t *testing.T) {
	a := loginTestApp(t, 803, "MUSIC_U=new-synthetic")
	os.Mkdir(a.configPath, 0700)
	if _, err := a.PollNeteaseLogin(); err == nil {
		t.Fatal("unwritable config reported success")
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" || a.qrKey == "" {
		t.Fatal("failed save changed account")
	}
}
func TestExpiredOrCancelledQRDoesNotChangeAccount(t *testing.T) {
	a := loginTestApp(t, 800, "")
	r, err := a.PollNeteaseLogin()
	if err != nil || r.Code != 800 || a.qrKey != "" || a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("expired QR changed account")
	}
	if _, err = a.PollNeteaseLogin(); err == nil {
		t.Fatal("expired login can still be polled")
	}
	a.qrKey = "new-qr"
	a.CancelNeteaseLogin()
	if _, err = a.PollNeteaseLogin(); err == nil {
		t.Fatal("cancelled login can still be polled")
	}
}
func TestSecretsAreRedacted(t *testing.T) {
	a := NewApp()
	a.cfg.AdminPassword = "test-secret-unique"
	a.setSecrets()
	for _, line := range []string{"cookie: synthetic-cookie", "password test-secret-unique", "MUSIC_U=synthetic", "SESSDATA=synthetic", "admin-password=synthetic", "adminPassword=synthetic", "dpapi:v1:synthetic"} {
		redacted := a.redactLog(line)
		if strings.Contains(redacted, "synthetic") || strings.Contains(redacted, "test-secret-unique") {
			t.Fatalf("unsafe log: %s", redacted)
		}
	}
}
