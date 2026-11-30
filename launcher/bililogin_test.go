package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"launcher/pkg/bililogin"
	"launcher/pkg/config"
	"launcher/pkg/process"
)

const previousBili = "SESSDATA=previous-fixture"
const scannedBili = "SESSDATA=scanned-fixture; buvid3=fixture-device"

func biliTestApp(t *testing.T) *App {
	t.Helper()
	a := NewApp()
	a.configErr = nil
	a.cfg = config.Defaults()
	a.cfg.BiliCookie = previousBili
	a.cfg.AuthorName = "Existing room setting"
	a.configPath = filepath.Join(t.TempDir(), "launcher_config.json")
	if err := a.cfg.SaveTo(a.configPath); err != nil {
		t.Fatal(err)
	}
	return a
}

func biliTestSession(a *App) (context.Context, *biliLoginSession) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &biliLoginSession{phase: "opening", cancel: cancel}
	a.biliLogin = s
	return ctx, s
}

func TestBilibiliLoginPersistsOnlyVerifiedCredential(t *testing.T) {
	for _, name := range []string{"success", "denied", "window closed", "save failed"} {
		t.Run(name, func(t *testing.T) {
			a := biliTestApp(t)
			ctx, session := biliTestSession(a)
			if name == "save failed" {
				if err := os.Mkdir(a.configPath+".tmp", 0700); err != nil {
					t.Fatal(err)
				}
			}
			a.runBiliLogin(ctx, session, func(_ context.Context, ready func()) (string, error) {
				ready()
				if name == "window closed" {
					return "", nil
				}
				return scannedBili, nil
			}, func(_ context.Context, received string) error {
				if a.GetBilibiliLoginState().Phase != "verifying" || received != scannedBili {
					t.Error("verification did not receive the new credential")
				}
				if name == "denied" {
					return bililogin.ErrUnauthorized
				}
				return nil
			})
			state := a.GetBilibiliLoginState()
			phase, credential := "failed", previousBili
			if name == "success" {
				phase, credential = "success", scannedBili
			}
			if name == "window closed" {
				phase = "cancelled"
			}
			if state.Phase != phase || !state.Configured || state.RestartRequired {
				t.Errorf("unexpected state: %+v", state)
			}
			persisted, err := config.Read(a.configPath)
			if err != nil || persisted.BiliCookie != credential || persisted.AuthorName != "Existing room setting" || a.cfg.BiliCookie != credential {
				t.Fatal("wrong persisted config or unrelated changes")
			}
			if name == "success" {
				before, err := config.Read(a.configPath + ".bak")
				if err != nil || before.BiliCookie != previousBili {
					t.Fatal("previous config backup not preserved")
				}
			}
			ui, err := a.LoadConfig()
			if err != nil || ui.BiliCookie != "" {
				t.Fatal("saved credential reached launcher page")
			}
		})
	}
}

func TestBilibiliLateVerificationCannotOverrideCancellationOrManualSave(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprint(manual), func(t *testing.T) {
			a := biliTestApp(t)
			ctx, session := biliTestSession(a)
			checking, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				a.runBiliLogin(ctx, session, func(context.Context, func()) (string, error) {
					return scannedBili, nil
				}, func(context.Context, string) error {
					close(checking)
					<-release
					return nil
				})
			}()
			<-checking
			expected := previousBili
			if manual {
				ui, _ := a.LoadConfig()
				ui.BiliCookie = "SESSDATA=manual-fixture"
				expected = ui.BiliCookie
				if err := a.SaveConfig(*ui, true); err != nil {
					t.Error(err)
				}
			} else {
				a.CancelBilibiliLogin()
			}
			close(release)
			<-done
			c, err := config.Read(a.configPath)
			if err != nil || c.BiliCookie != expected {
				t.Fatal("late scan replaced the intended credential")
			}
		})
	}
}

func TestSaveSettingsPreservesHiddenBilibiliCookieAndAllowsExplicitClear(t *testing.T) {
	a := biliTestApp(t)
	c, _ := a.LoadConfig()
	c.AuthorName = "New setting"
	if err := a.SaveConfig(*c, false); err != nil || a.cfg.BiliCookie != previousBili {
		t.Fatal("normal save overwrote hidden cookie")
	}
	if err := a.SaveConfig(*c, true); err != nil || a.cfg.BiliCookie != "" || a.GetBilibiliLoginState().Configured {
		t.Fatal("manual clear did not clear the cookie")
	}
}

func TestBilibiliRunningRoomAppliesOnlyWhenNeeded(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enabled  bool
		same     bool
		httpCode int
		requests int32
		restart  bool
	}{
		{"hot update", true, false, 200, 1, false},
		{"same credential", true, true, 200, 0, false},
		{"source disabled", false, false, 200, 0, false},
		{"old room cannot update", true, false, 404, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := biliTestApp(t)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				var request map[string]string
				if json.NewDecoder(r.Body).Decode(&request) != nil || request["platform"] != "bilibili" ||
					request["value"] != scannedBili || r.URL.Path != "/api/admin/config/cookie" ||
					r.Method != http.MethodPost || r.Header.Get("X-Admin-Password") != "runtime-fixture" {
					t.Error("wrong local admin update")
				}
				w.WriteHeader(tc.httpCode)
			}))
			defer server.Close()
			a.manager = process.NewServiceManager()
			t.Cleanup(a.manager.StopAll)
			// Use the test binary as the process marker instead of a real Java
			// room; the localhost HTTP fixture represents its admin endpoint.
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			if err := a.manager.StartProcess("JAVA_SERVER", exe, "", nil, "-test.run=^TestBiliRoomProcessHelper$"); err != nil {
				t.Fatal(err)
			}
			cookie := previousBili
			if tc.same {
				cookie = scannedBili
			}
			a.biliRuntime = &biliRoomCredential{url: server.URL, enabled: tc.enabled, password: "runtime-fixture", cookie: cookie}
			ctx, session := biliTestSession(a)
			a.runBiliLogin(ctx, session, func(context.Context, func()) (string, error) {
				return scannedBili, nil
			}, func(context.Context, string) error { return nil })
			state := a.GetBilibiliLoginState()
			if state.Phase != "success" || state.RestartRequired != tc.restart || requests.Load() != tc.requests {
				t.Errorf("state=%+v, local requests=%d", state, requests.Load())
			}
		})
	}
}

func TestBiliRoomProcessHelper(t *testing.T) {
	// Only the subprocess with an exact -test.run gets used as a live marker.
	for _, arg := range os.Args {
		if arg == "-test.run=^TestBiliRoomProcessHelper$" {
			time.Sleep(10 * time.Second)
			return
		}
	}
}

func TestBilibiliRoomApplyRejectsNonLoopbackAndRedirect(t *testing.T) {
	for _, unsafeURL := range []string{"https://127.0.0.1:99", "http://192.168.1.1:99", "http://not-local.invalid:99"} {
		if applyBiliRoomCredential(&biliRoomCredential{url: unsafeURL}, scannedBili) {
			t.Fatal("accepted a non-local update target")
		}
	}
	var forwarded atomic.Bool
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forwarded.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()
	room := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL, http.StatusTemporaryRedirect)
	}))
	defer room.Close()
	if applyBiliRoomCredential(&biliRoomCredential{url: room.URL}, scannedBili) || forwarded.Load() {
		t.Fatal("local room credential was forwarded to a redirect")
	}
}

func TestBilibiliWindowErrorsReturnSafeStatus(t *testing.T) {
	a := biliTestApp(t)
	a.lifecyclePath = filepath.Join(t.TempDir(), "service-lifecycle.log")
	ctx, session := biliTestSession(a)
	a.runBiliLogin(ctx, session, func(context.Context, func()) (string, error) {
		return "", errors.New("SESSDATA=never-return")
	}, nil)
	state := a.GetBilibiliLoginState()
	if state.Phase != "failed" || state.Message == "" || !state.Configured {
		t.Fatalf("unexpected status: %+v", state)
	}
	b, err := os.ReadFile(a.lifecyclePath)
	if err != nil || !strings.Contains(string(b), "B 站官方登录页") || strings.Contains(string(b), "never-return") {
		t.Fatal("missing or unsafe login window diagnosis")
	}

}
