package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests exercise the window lifecycle through the real control-channel
// HTTP path, but with a fake window runtime: no WebView2 window, audio device
// or visible desktop is involved. They encode the Wails v2.12.0 behavior that
// OnDomReady runs on every navigationCompleted (before Wails' own hasStarted
// guard), so repeated DOM-ready callbacks must never start a second consumer.

type fakePlayerWindowRuntime struct {
	mu      sync.Mutex
	scripts []string
	titles  int
	focuses int
	quits   int
	quitCh  chan struct{}
	quitOne sync.Once
}

func newFakePlayerWindowRuntime() *fakePlayerWindowRuntime {
	return &fakePlayerWindowRuntime{quitCh: make(chan struct{})}
}

func (f *fakePlayerWindowRuntime) ExecJS(js string) {
	f.mu.Lock()
	f.scripts = append(f.scripts, js)
	f.mu.Unlock()
}

func (f *fakePlayerWindowRuntime) SetTitle(string) {
	f.mu.Lock()
	f.titles++
	f.mu.Unlock()
}

func (f *fakePlayerWindowRuntime) Focus() {
	f.mu.Lock()
	f.focuses++
	f.mu.Unlock()
}

func (f *fakePlayerWindowRuntime) Quit() {
	f.mu.Lock()
	f.quits++
	f.mu.Unlock()
	f.quitOne.Do(func() { close(f.quitCh) })
}

// navigationScripts returns only the location.replace scripts produced by the
// control loop; the per-document chrome installation is counted separately.
func (f *fakePlayerWindowRuntime) navigationScripts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var scripts []string
	for _, script := range f.scripts {
		if strings.Contains(script, "window.location.replace(") {
			scripts = append(scripts, script)
		}
	}
	return scripts
}

func (f *fakePlayerWindowRuntime) navigationCount() int {
	return len(f.navigationScripts())
}

func (f *fakePlayerWindowRuntime) chromeInstallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, script := range f.scripts {
		if strings.Contains(script, "mp-window-chrome") {
			count++
		}
	}
	return count
}

func (f *fakePlayerWindowRuntime) quitCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quits
}

func (f *fakePlayerWindowRuntime) focusCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.focuses
}

// fakeControlChannel mirrors the launcher's authenticated long poll. With
// holdOpen it keeps each request pending like the production channel; without
// it each empty poll answers 204 immediately so timeout behavior is reachable
// in milliseconds.
type fakeControlChannel struct {
	server   *httptest.Server
	token    string
	commands chan windowCommand

	mu          sync.Mutex
	requests    int
	inFlight    int
	maxInFlight int
	cancelled   int
	holdOpen    bool
}

func newFakeControlChannel(t *testing.T) *fakeControlChannel {
	t.Helper()
	channel := &fakeControlChannel{
		token:    strings.Repeat("k", 43),
		commands: make(chan windowCommand, 8),
		holdOpen: true,
	}
	channel.server = httptest.NewServer(http.HandlerFunc(channel.handle))
	t.Cleanup(func() {
		channel.server.CloseClientConnections()
		channel.server.Close()
	})
	return channel
}

func (c *fakeControlChannel) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != playerControlPath || r.Header.Get("X-MusicParty-Token") != c.token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	c.mu.Lock()
	c.requests++
	c.inFlight++
	if c.inFlight > c.maxInFlight {
		c.maxInFlight = c.inFlight
	}
	holdOpen := c.holdOpen
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.inFlight--
		c.mu.Unlock()
	}()

	select {
	case command := <-c.commands:
		writeControlCommand(w, command)
		return
	default:
	}
	if !holdOpen {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	select {
	case command := <-c.commands:
		writeControlCommand(w, command)
	case <-r.Context().Done():
		c.mu.Lock()
		c.cancelled++
		c.mu.Unlock()
	}
}

func writeControlCommand(w http.ResponseWriter, command windowCommand) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(command)
}

func (c *fakeControlChannel) host() string { return c.server.Listener.Addr().String() }

func (c *fakeControlChannel) setHoldOpen(holdOpen bool) {
	c.mu.Lock()
	c.holdOpen = holdOpen
	c.mu.Unlock()
}

func (c *fakeControlChannel) push(t *testing.T, command windowCommand) {
	t.Helper()
	select {
	case c.commands <- command:
	case <-time.After(2 * time.Second):
		t.Fatalf("控制通道没有接受 %q 命令", command.Type)
	}
}

func (c *fakeControlChannel) snapshot() (requests, inFlight, maxInFlight, cancelled int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requests, c.inFlight, c.maxInFlight, c.cancelled
}

func (c *fakeControlChannel) requestCount() int {
	requests, _, _, _ := c.snapshot()
	return requests
}

func newTestPlayerWindowApp(t *testing.T, channel *fakeControlChannel, runtime *fakePlayerWindowRuntime) *playerWindowApp {
	t.Helper()
	app := &playerWindowApp{
		client: newPlayerControlClient(playerWindowSpec{Control: channel.host(), Token: channel.token}),
		newRuntime: func(context.Context) playerWindowRuntime {
			return runtime
		},
	}
	t.Cleanup(func() { app.stop(context.Background()) })
	return app
}

func waitForPlayerWindowCondition(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", description)
}

func playerWindowLoopFinished(app *playerWindowApp) bool {
	app.mu.Lock()
	done := app.loopDone
	app.mu.Unlock()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func TestPlayerWindowLifecycleRepeatedDomReadyKeepsSingleControlLoop(t *testing.T) {
	runtime := newFakePlayerWindowRuntime()
	channel := newFakeControlChannel(t)
	app := newTestPlayerWindowApp(t, channel, runtime)

	app.onDomReady(context.Background())
	waitForPlayerWindowCondition(t, "首个控制轮询", func() bool { return channel.requestCount() >= 1 })

	// The initial shell, the bootstrap hop, the room page and every room
	// switch each complete a navigation and therefore call OnDomReady again.
	for i := 0; i < 5; i++ {
		app.onDomReady(context.Background())
	}
	time.Sleep(150 * time.Millisecond)
	requests, _, maxConcurrent, _ := channel.snapshot()
	if requests != 1 || maxConcurrent != 1 {
		t.Fatalf("重复 OnDomReady 后请求数=%d 并发=%d，期望恰好一个控制消费者", requests, maxConcurrent)
	}
	if installs := runtime.chromeInstallCount(); installs != 6 {
		t.Fatalf("6 次 DOM ready 只应注入 6 次 chrome（每个 document 一次），实际 %d", installs)
	}

	urlA := "http://127.0.0.1:52341/__mp/bootstrap?t=a&window=1"
	channel.push(t, windowCommand{Type: "navigate", URL: urlA})
	waitForPlayerWindowCondition(t, "首个导航", func() bool { return runtime.navigationCount() == 1 })
	app.onDomReady(context.Background()) // the loaded room page completes

	urlB := "http://127.0.0.1:52341/__mp/bootstrap?t=b&window=1"
	channel.push(t, windowCommand{Type: "navigate", URL: urlB})
	waitForPlayerWindowCondition(t, "切房导航", func() bool { return runtime.navigationCount() == 2 })
	app.onDomReady(context.Background()) // the switched room page completes

	waitForPlayerWindowCondition(t, "导航后的下一次轮询", func() bool { return channel.requestCount() >= 3 })
	time.Sleep(100 * time.Millisecond)
	requests, _, maxConcurrent, _ = channel.snapshot()
	if requests != 3 || maxConcurrent != 1 {
		t.Fatalf("两次导航后请求数=%d 并发=%d，期望单一消费者继续轮询", requests, maxConcurrent)
	}
	if installs := runtime.chromeInstallCount(); installs != 8 {
		t.Fatalf("8 次 DOM ready 应注入 8 次 chrome，实际 %d", installs)
	}
	scripts := runtime.navigationScripts()
	quotedA, _ := json.Marshal(urlA)
	quotedB, _ := json.Marshal(urlB)
	wantA := "window.location.replace(" + string(quotedA) + ");"
	wantB := "window.location.replace(" + string(quotedB) + ");"
	if len(scripts) != 2 || scripts[0] != wantA || scripts[1] != wantB {
		t.Fatalf("导航脚本 = %q", scripts)
	}
	if runtime.quitCount() != 0 {
		t.Fatalf("健康窗口被关闭 %d 次", runtime.quitCount())
	}
}

func TestPlayerWindowLifecycleNavigationPreventsIdleClose(t *testing.T) {
	runtime := newFakePlayerWindowRuntime()
	channel := newFakeControlChannel(t)
	channel.setHoldOpen(false)
	app := newTestPlayerWindowApp(t, channel, runtime)
	app.pollWait = 20 * time.Millisecond
	app.idleNoNavigation = 60 * time.Millisecond

	app.onDomReady(context.Background())
	channel.push(t, windowCommand{
		Type: "navigate",
		URL:  "http://127.0.0.1:52341/__mp/bootstrap?t=room&window=1",
	})
	waitForPlayerWindowCondition(t, "房间导航", func() bool { return runtime.navigationCount() == 1 })

	// The old implementation gave each extra loop its own navigated=false and
	// closed a healthy playing window after the no-navigation timeout.
	for i := 0; i < 4; i++ {
		app.onDomReady(context.Background())
	}
	time.Sleep(300 * time.Millisecond)
	if runtime.quitCount() != 0 {
		t.Fatalf("已导航窗口在 %v 无命令后被误关 %d 次", app.idleNoNavigation, runtime.quitCount())
	}
	if installs := runtime.chromeInstallCount(); installs != 5 {
		t.Fatalf("5 次 DOM ready 应注入 5 次 chrome，实际 %d", installs)
	}
	if _, _, maxConcurrent, _ := channel.snapshot(); maxConcurrent > 1 {
		t.Fatalf("导航后出现 %d 个并发控制消费者", maxConcurrent)
	}
	if channel.requestCount() < 5 {
		t.Fatalf("导航后控制轮询停滞：请求数=%d", channel.requestCount())
	}
	if playerWindowLoopFinished(app) {
		t.Fatal("窗口仍在播放时控制循环提前退出")
	}
}

func TestPlayerWindowLifecycleIdleWithoutNavigationClosesOnce(t *testing.T) {
	runtime := newFakePlayerWindowRuntime()
	channel := newFakeControlChannel(t)
	channel.setHoldOpen(false)
	app := newTestPlayerWindowApp(t, channel, runtime)
	app.pollWait = 20 * time.Millisecond
	app.idleNoNavigation = 60 * time.Millisecond

	app.onDomReady(context.Background())
	select {
	case <-runtime.quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("没有任何导航的窗口未按时自动关闭")
	}
	waitForPlayerWindowCondition(t, "控制循环退出", func() bool { return playerWindowLoopFinished(app) })
	if runtime.quitCount() != 1 {
		t.Fatalf("自动关闭调用了 %d 次 Quit，期望一次", runtime.quitCount())
	}
	before := channel.requestCount()
	app.onDomReady(context.Background()) // a late DOM-ready must not restart the loop
	time.Sleep(100 * time.Millisecond)
	if after := channel.requestCount(); after != before {
		t.Fatalf("循环退出后又被重新启动：%d -> %d", before, after)
	}
}

func TestPlayerWindowLifecycleStopEndsLoopAndPendingRequests(t *testing.T) {
	runtime := newFakePlayerWindowRuntime()
	channel := newFakeControlChannel(t)
	app := newTestPlayerWindowApp(t, channel, runtime)

	app.onDomReady(context.Background())
	waitForPlayerWindowCondition(t, "挂起的控制轮询", func() bool {
		requests, inFlight, _, _ := channel.snapshot()
		return requests >= 1 && inFlight == 1
	})

	stopped := make(chan struct{})
	go func() {
		app.stop(context.Background())
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop 在 2 秒内没有返回")
	}
	waitForPlayerWindowCondition(t, "挂起请求被取消", func() bool {
		_, inFlight, _, cancelled := channel.snapshot()
		return inFlight == 0 && cancelled >= 1
	})
	if !playerWindowLoopFinished(app) {
		t.Fatal("stop 之后控制循环仍在运行")
	}
	before := channel.requestCount()
	time.Sleep(100 * time.Millisecond)
	if after := channel.requestCount(); after != before {
		t.Fatalf("stop 之后仍有新轮询：%d -> %d", before, after)
	}

	app.stop(context.Background())
	app.onDomReady(context.Background())
	time.Sleep(100 * time.Millisecond)
	if after := channel.requestCount(); after != before {
		t.Fatalf("shutdown 之后 OnDomReady 重新启动了循环：%d -> %d", before, after)
	}
	if installs := runtime.chromeInstallCount(); installs != 1 {
		t.Fatalf("shutdown 之后仍尝试注入 chrome：%d 次", installs)
	}
	if runtime.quitCount() != 0 {
		t.Fatalf("stop 不应关闭窗口进程，Quit 调用了 %d 次", runtime.quitCount())
	}
}

func TestPlayerWindowLifecycleCloseCommandQuitsOnceAndEndsPolling(t *testing.T) {
	runtime := newFakePlayerWindowRuntime()
	channel := newFakeControlChannel(t)
	app := newTestPlayerWindowApp(t, channel, runtime)

	app.onDomReady(context.Background())
	waitForPlayerWindowCondition(t, "挂起的控制轮询", func() bool { return channel.requestCount() >= 1 })
	channel.push(t, windowCommand{Type: "close"})
	select {
	case <-runtime.quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("close 命令没有关闭窗口")
	}
	waitForPlayerWindowCondition(t, "控制循环退出", func() bool { return playerWindowLoopFinished(app) })
	if runtime.quitCount() != 1 {
		t.Fatalf("close 命令调用了 %d 次 Quit，期望一次", runtime.quitCount())
	}
	before := channel.requestCount()
	time.Sleep(100 * time.Millisecond)
	if after := channel.requestCount(); after != before {
		t.Fatalf("窗口关闭后仍有新轮询：%d -> %d", before, after)
	}
	// Wails runs OnShutdown after quit; it must stay quick and idempotent.
	app.stop(context.Background())
}

func TestPlayerWindowReopenAfterUserCloseDropsStaleNavigation(t *testing.T) {
	w := newPlayerWindow("", func(string) {})
	w.readyTimeout = 5 * time.Millisecond
	w.closeGrace = 50 * time.Millisecond
	t.Cleanup(w.Close)

	var mu sync.Mutex
	var spawned []*fakeChild
	w.spawn = func(string, string) (playerChild, error) {
		child := newFakeChild()
		mu.Lock()
		spawned = append(spawned, child)
		mu.Unlock()
		return child, nil
	}
	oldURL := "http://127.0.0.1:52341/__mp/bootstrap?t=old&window=1"
	newURL := "http://127.0.0.1:52341/__mp/bootstrap?t=new&window=1"

	if err := w.Show("room", func() string { return oldURL }); err != nil {
		t.Fatal(err)
	}
	// The user closes the window before it consumes the queued navigation.
	mu.Lock()
	spawned[0].exit()
	mu.Unlock()
	time.Sleep(10 * time.Millisecond)

	if err := w.Show("room", func() string { return newURL }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	spawns := len(spawned)
	mu.Unlock()
	if spawns != 2 {
		t.Fatalf("重新打开窗口生成了 %d 个进程，期望 2 个（旧进程已退出）", spawns)
	}
	first := controlPoll(t, w)
	if first.Type != "navigate" || first.URL != newURL {
		t.Fatalf("重新打开后收到排队导航 %+v，期望最新的一次性地址", first)
	}
	if extra := controlPoll(t, w); extra.Type != "" {
		t.Fatalf("过期的一次性导航被重放：%+v", extra)
	}
}
