package main

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"launcher/pkg/gateway"
)

func pairTestGateway(t *testing.T, instance *gateway.Gateway) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar:     jar,
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(instance.BootstrapURL())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("bootstrap status = %d", resp.StatusCode)
	}
	return client
}

func openTestRoom(t *testing.T, app *App, raw string) {
	t.Helper()
	target, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	err = app.openLocalWebLocked(target, "remote")
	app.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if app.gateway == nil {
		t.Fatal("gateway not started")
	}
}

func readNickname(t *testing.T, client *http.Client, instance *gateway.Gateway) string {
	t.Helper()
	resp, err := client.Get(instance.Origin() + gateway.NicknamePath)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("nickname GET status = %d %s", resp.StatusCode, body)
	}
	const prefix = `"nickname":"`
	index := strings.Index(string(body), prefix)
	if index < 0 {
		t.Fatalf("nickname GET body = %s", body)
	}
	rest := string(body)[index+len(prefix):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		t.Fatalf("nickname GET body = %s", body)
	}
	return rest[:end]
}

func putNickname(t *testing.T, client *http.Client, instance *gateway.Gateway, body string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, instance.Origin()+gateway.NicknamePath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", instance.Origin())
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("nickname PUT status = %d", resp.StatusCode)
	}
}

func TestAppSharesPreferredNicknameAcrossRoomGateways(t *testing.T) {
	var remoteHits int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&remoteHits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"nickname":"remote"}`)
	}))
	defer remote.Close()

	nicknamePath := filepath.Join(t.TempDir(), "player_nickname.json")
	portsPath := filepath.Join(t.TempDir(), "localweb_ports.json")

	// Room A: an explicit successful rename stores the shared preferred name.
	first := localTestApp(t)
	first.nicknamePath = nicknamePath
	first.portsPath = portsPath
	openTestRoom(t, first, "https://room-one.example")
	firstPort := first.gateway.Port()
	firstClient := pairTestGateway(t, first.gateway)
	putNickname(t, firstClient, first.gateway, `{"nickname":"Alice"}`)
	first.StopServices()

	// Room B uses a different loopback origin/port but sees the same name.
	second := localTestApp(t)
	second.nicknamePath = nicknamePath
	second.portsPath = portsPath
	openTestRoom(t, second, "https://room-two.example")
	secondPort := second.gateway.Port()
	secondClient := pairTestGateway(t, second.gateway)
	if got := readNickname(t, secondClient, second.gateway); got != "Alice" {
		t.Fatalf("room B preferred nickname = %q", got)
	}
	second.StopServices()

	// Room C does the same after B closed; the value survives gateway restarts.
	third := localTestApp(t)
	third.nicknamePath = nicknamePath
	third.portsPath = portsPath
	openTestRoom(t, third, "https://room-three.example")
	defer third.StopServices()
	if third.gateway.Port() == firstPort || third.gateway.Port() == secondPort {
		t.Fatalf("rooms shared a loopback port: %d %d %d", firstPort, secondPort, third.gateway.Port())
	}
	thirdClient := pairTestGateway(t, third.gateway)
	if got := readNickname(t, thirdClient, third.gateway); got != "Alice" {
		t.Fatalf("room C preferred nickname = %q", got)
	}

	// The shared nickname never depends on the remote room.
	if hits := atomic.LoadInt32(&remoteHits); hits != 0 {
		t.Fatalf("nickname feature contacted the room %d time(s)", hits)
	}
	if data, err := os.ReadFile(nicknamePath); err != nil || !strings.Contains(string(data), "Alice") {
		t.Fatalf("nickname file = %q, %v", data, err)
	}
}

func TestCorruptNicknameFileStillOpensRoom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "player_nickname.json")
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	app := localTestApp(t)
	app.nicknamePath = path
	defer app.StopServices()
	openTestRoom(t, app, "https://corrupt-nickname.example")
	client := pairTestGateway(t, app.gateway)
	resp, err := client.Get(app.gateway.Origin() + gateway.NicknamePath)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"nickname":""`) {
		t.Fatalf("corrupt nickname response = %d %s", resp.StatusCode, body)
	}
}
