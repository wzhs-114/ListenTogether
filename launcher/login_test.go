package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"launcher/pkg/config"
	"launcher/pkg/login"
)

func TestRescanSameCookieReportsSameAccount(t *testing.T) {
	a := loginTestApp(t, 803, "MUSIC_U=previous-test")
	result, err := a.PollNeteaseLogin()
	if err != nil {
		t.Fatal(err)
	}
	if result.Code != 803 {
		t.Fatalf("code = %d", result.Code)
	}
	if !strings.Contains(result.Message, "同一网易云账号") {
		t.Fatalf("same-account message = %q", result.Message)
	}
	if a.qrKey != "" {
		t.Fatal("QR key survived a successful rescan")
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("same cookie was not kept")
	}
}

func TestRescanSameAccountDifferentCookieReportsSameAccount(t *testing.T) {
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	a.cfg = config.Defaults()
	a.cfg.NeteaseCookie = "MUSIC_U=old-synthetic"
	a.setSecrets()
	a.qrKey = "synthetic-qr"
	a.qrGen = 1

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/check":
			fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=new-synthetic"}`)
		case "/login/status":
			_ = r.ParseForm()
			if r.Form.Get("cookie") == "" {
				t.Error("account check received no cookie")
			}
			// Both the old and the new cookie belong to the same account.
			fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"本机账号","userId":42}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a.newLoginClient = func(string) *login.Client { return &login.Client{BaseURL: server.URL, HTTP: server.Client()} }

	result, err := a.PollNeteaseLogin()
	if err != nil {
		t.Fatal(err)
	}
	if result.Code != 803 || !strings.Contains(result.Message, "同一网易云账号") {
		t.Fatalf("rescan = %+v", result)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=new-synthetic" {
		t.Fatal("new credential was not saved")
	}
	persisted, err := config.Read(a.configPath)
	if err != nil || persisted.NeteaseCookie != "MUSIC_U=new-synthetic" {
		t.Fatalf("persisted = %+v, %v", persisted, err)
	}
}

func TestStaleLoginPollCannotOverwriteNewQR(t *testing.T) {
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	a.cfg = config.Defaults()
	a.cfg.NeteaseCookie = "MUSIC_U=start-synthetic"
	a.setSecrets()
	a.qrKey = "old-key"
	a.qrGen = 1

	checkStarted := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/check":
			once.Do(func() { close(checkStarted) })
			<-release
			fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=stale-synthetic"}`)
		case "/login/status":
			fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"账号","userId":42}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a.newLoginClient = func(string) *login.Client { return &login.Client{BaseURL: server.URL, HTTP: server.Client()} }

	type result struct {
		check login.Check
		err   error
	}
	done := make(chan result, 1)
	go func() {
		check, err := a.PollNeteaseLogin()
		done <- result{check, err}
	}()
	<-checkStarted
	// The user obtains a newer QR while the old poll is still in flight.
	a.mu.Lock()
	a.qrKey = "new-key"
	a.qrGen++
	a.mu.Unlock()
	close(release)
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.check.Code != 800 || got.check.Message != staleLoginMessage {
		t.Fatalf("stale poll = %+v", got.check)
	}
	a.mu.Lock()
	cookie := a.cfg.NeteaseCookie
	key := a.qrKey
	a.mu.Unlock()
	if cookie != "MUSIC_U=start-synthetic" {
		t.Fatalf("stale poll replaced the account: %q", cookie)
	}
	if key != "new-key" {
		t.Fatalf("stale poll cleared the newer QR: %q", key)
	}
	if _, err := os.Stat(a.configPath); !os.IsNotExist(err) {
		t.Fatal("stale poll wrote the configuration")
	}
}

func TestCancelLoginReportsCancellation(t *testing.T) {
	a := loginTestApp(t, 801, "")
	a.CancelNeteaseLogin()
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("cancelled poll error = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("cancelled poll changed the account")
	}
}

func loginServerApp(t *testing.T, handler http.HandlerFunc, previous string) *App {
	t.Helper()
	a := NewApp()
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	a.cfg = config.Defaults()
	a.cfg.NeteaseCookie = previous
	a.setSecrets()
	a.qrKey = "synthetic-qr"
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	a.newLoginClient = func(string) *login.Client { return &login.Client{BaseURL: server.URL, HTTP: server.Client()} }
	return a
}

func TestPollReportsScannedButUnconfirmed(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":802}`)
	}, "MUSIC_U=previous-test")
	result, err := a.PollNeteaseLogin()
	if err != nil || result.Code != 802 || !strings.Contains(result.Message, "确认") {
		t.Fatalf("802 = %+v, %v", result, err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("pending confirmation changed the account")
	}
}

func TestPollNetworkFailureKeepsPendingAndAccount(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "synthetic outage", http.StatusBadGateway)
	}, "MUSIC_U=previous-test")
	a.lifecyclePath = filepath.Join(t.TempDir(), "service-lifecycle.log")
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "网络") {
		t.Fatalf("network error = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" || a.qrKey == "" {
		t.Fatal("network failure changed the account or discarded the QR")
	}
	if strings.Contains(a.redactLog("MUSIC_U=previous-test"), "previous-test") {
		t.Fatal("credential reachable through logs")
	}
	b, err := os.ReadFile(a.lifecyclePath)
	if err != nil || !strings.Contains(string(b), "扫码状态查询失败") || strings.Contains(string(b), "previous-test") || strings.Contains(string(b), "synthetic outage") {
		t.Fatal("missing or unsafe scan diagnosis")
	}

}

func TestPollRejectsCredentialWithoutMusicU(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":803,"cookie":"other=1"}`)
	}, "MUSIC_U=previous-test")
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "有效登录凭证") {
		t.Fatalf("missing credential error = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("credential without MUSIC_U replaced the account")
	}
}

func TestUnverifiedAccountIsNotSaved(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/status" {
			fmt.Fprint(w, `{"data":{"code":200,"profile":null}}`)
			return
		}
		fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=unverified-synthetic"}`)
	}, "MUSIC_U=previous-test")
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "账号核验失败") {
		t.Fatalf("verification error = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" || a.qrKey != "" {
		t.Fatalf("unverified credential was kept: %q %q", a.cfg.NeteaseCookie, a.qrKey)
	}
	if _, err := os.Stat(a.configPath); !os.IsNotExist(err) {
		t.Fatal("unverified credential wrote the configuration")
	}
}

func TestAccountVerificationNetworkFailureIsReported(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/status" {
			http.Error(w, "synthetic outage", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=unverified-synthetic"}`)
	}, "MUSIC_U=previous-test")
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "无法核验账号") {
		t.Fatalf("verification network error = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" || a.qrKey != "" {
		t.Fatal("failed verification changed the account or left the QR pending")
	}
	if _, err := os.Stat(a.configPath); !os.IsNotExist(err) {
		t.Fatal("failed verification wrote the configuration")
	}
}

func TestSwitchAccountIsReported(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login/status" {
			_ = r.ParseForm()
			if r.Form.Get("cookie") == "MUSIC_U=old-synthetic" {
				fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"旧账号","userId":11}}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"code":200,"profile":{"nickname":"新账号","userId":22}}}`)
			return
		}
		fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=new-synthetic"}`)
	}, "MUSIC_U=old-synthetic")
	result, err := a.PollNeteaseLogin()
	if err != nil || result.Code != 803 {
		t.Fatalf("switch = %+v, %v", result, err)
	}
	if !strings.Contains(result.Message, "新账号") || strings.Contains(result.Message, "同一网易云账号") {
		t.Fatalf("switch message = %q", result.Message)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=new-synthetic" {
		t.Fatal("switched account was not saved")
	}
}

func TestPollAbnormalResponseIsTerminal(t *testing.T) {
	a := loginServerApp(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":999}`)
	}, "MUSIC_U=previous-test")
	if _, err := a.PollNeteaseLogin(); err == nil || !strings.Contains(err.Error(), "扫码状态异常") {
		t.Fatalf("abnormal response = %v", err)
	}
	if a.cfg.NeteaseCookie != "MUSIC_U=previous-test" {
		t.Fatal("abnormal response changed the account")
	}
}
