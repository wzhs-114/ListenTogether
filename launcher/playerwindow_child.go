package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	wails_runtime "github.com/wailsapp/wails/v2/pkg/runtime"

	"launcher/pkg/gateway"
)

// runPlayerWindow is the isolated desktop player process. It loads no launcher
// configuration, registers no single-instance lock and owns no service
// manager: its only job is to display the trusted loopback page the launcher
// points it at, and to close cleanly when that launcher goes away.
func runPlayerWindow(spec playerWindowSpec) error {
	dataPath, err := defaultPlayerWebviewUserDataPath()
	if err != nil {
		return fmt.Errorf("无法继承播放窗口数据：%w", err)
	}
	if err := os.MkdirAll(dataPath, 0700); err != nil {
		return fmt.Errorf("无法创建播放窗口数据目录")
	}
	app := &playerWindowApp{
		client:     newPlayerControlClient(spec),
		newRuntime: newWailsPlayerWindowRuntime,
	}
	opts := buildPlayerWindowOptions(dataPath)
	if overlay := newDesktopLyricsOverlay(); overlay != nil {
		defer overlay.Close()
		app.lyrics = &desktopLyricsRelay{
			overlay: overlay,
			publishResult: func(script string) {
				if runtime := app.windowRuntime(); runtime != nil {
					runtime.ExecJS(script)
				}
			},
		}
		opts.OnStartup = func(ctx context.Context) {
			wails_runtime.EventsOn(ctx, desktopLyricsEvent, app.lyrics.receive)
		}
	}
	opts.OnDomReady = func(ctx context.Context) {
		watchWebViewMemory(ctx)
		app.onDomReady(ctx)
	}
	opts.OnBeforeClose = func(context.Context) bool { return false }
	opts.OnShutdown = app.stop
	stopBranding := watchPlayerAudioSessions()
	defer stopBranding()
	stopRestoreWatcher := watchPlayerWindowRestore()
	defer stopRestoreWatcher()
	return wails.Run(opts)
}

// buildPlayerWindowOptions is separate from execution so the window contract
// (frameless, maximised, resizable native frame, dedicated WebView2 profile,
// no bound Go methods, no single-instance lock) can be verified without
// opening a window.
//
// Frameless hides the black Windows caption. Wails keeps WS_OVERLAPPEDWINDOW
// plus the work-area client rect when maximised, so the taskbar stays visible
// and the window remains resizable; the in-page chrome replaces min/max/close.
func buildPlayerWindowOptions(dataPath string) *options.App {
	return &options.App{
		Title:            "ListenTogether · 一起听 · 播放窗口",
		Width:            1280,
		Height:           860,
		MinWidth:         900,
		MinHeight:        560,
		WindowStartState: options.Maximised,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 249, G: 250, B: 251, A: 1},
		// Wails injects its JS runtime only into AssetServer pages; the room
		// page is served by the loopback gateway, so the injected chrome falls
		// back to Wails' own fixed window messages. Only that loopback origin is
		// allowed, and this window still has no Go bindings.
		BindingsAllowedOrigins: playerChromeAllowedOrigin,
		AssetServer: &assetserver.Options{
			Handler: http.HandlerFunc(servePlayerShell),
		},
		Windows: &winoptions.Options{
			Messages:            crashMessages("播放窗口", rtssRunning()),
			WebviewUserDataPath: dataPath,
			Theme:               winoptions.SystemDefault,
		},
	}
}

// playerWindowRuntime is the only surface the control loop has on the real
// window. Keeping it behind this interface lets lifecycle behavior be verified
// with a fake runtime instead of opening a visible WebView2 window.
type playerWindowRuntime interface {
	ExecJS(js string)
	SetTitle(title string)
	Focus()
	Quit()
}

type wailsPlayerWindowRuntime struct{ ctx context.Context }

func newWailsPlayerWindowRuntime(ctx context.Context) playerWindowRuntime {
	return wailsPlayerWindowRuntime{ctx: ctx}
}

func (r wailsPlayerWindowRuntime) ExecJS(js string) { wails_runtime.WindowExecJS(r.ctx, js) }

func (r wailsPlayerWindowRuntime) SetTitle(title string) {
	wails_runtime.WindowSetTitle(r.ctx, title)
}

func (r wailsPlayerWindowRuntime) Focus() {
	wails_runtime.WindowUnminimise(r.ctx)
	wails_runtime.WindowShow(r.ctx)
}

func (r wailsPlayerWindowRuntime) Quit() { wails_runtime.Quit(r.ctx) }

// Lifecycle defaults. They are fields on playerWindowApp so tests can exercise
// the same code paths without waiting for real timeouts.
const (
	playerLoopPollWait     = 20 * time.Second
	playerLoopIdleNoNav    = 2 * time.Minute
	playerLoopShutdownWait = 2 * time.Second
)

// playerWindowApp owns exactly one control loop for the whole window process.
//
// Wails v2.12.0 calls OnDomReady from navigationCompleted, which fires for
// every navigation (initial shell, bootstrap hop, room page, room switch) and
// runs before its own hasStarted guard (internal/frontend/desktop/windows/
// frontend.go:903). onDomReady must therefore be idempotent: a second loop
// would overwrite the first cancel function, race for control commands and,
// because its own navigated flag stays false, close a healthy playing window
// after the no-navigation timeout.
type playerWindowApp struct {
	client *playerControlClient

	// newRuntime builds the window actions for the Wails context. Production
	// uses Wails; tests substitute a fake so no window is opened.
	newRuntime func(context.Context) playerWindowRuntime

	// Test seams; zero values use the lifecycle defaults.
	pollWait         time.Duration
	idleNoNavigation time.Duration

	mu       sync.Mutex
	runtime  playerWindowRuntime
	started  bool
	stopped  bool
	lyrics   *desktopLyricsRelay
	cancel   context.CancelFunc
	loopDone chan struct{}
}

func (p *playerWindowApp) onDomReady(ctx context.Context) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if p.newRuntime == nil {
		p.newRuntime = newWailsPlayerWindowRuntime
	}
	runtime := p.runtime
	if runtime == nil {
		runtime = p.newRuntime(ctx)
		p.runtime = runtime
	}
	startLoop := !p.started
	var loopCtx context.Context
	var cancel context.CancelFunc
	var done chan struct{}
	if startLoop {
		// Repeated DOM-ready/navigation callbacks must not start a second
		// consumer loop or replace the live cancel function.
		loopCtx, cancel = context.WithCancel(context.Background())
		p.cancel = cancel
		p.started = true
		done = make(chan struct{})
		p.loopDone = done
	}
	p.mu.Unlock()

	// Every navigation produces a fresh document, so the chrome is installed
	// once per document. The script itself is idempotent within a document.
	runtime.ExecJS(playerChromeScript)
	if p.lyrics != nil {
		if script := p.lyrics.script(); script != "" {
			runtime.ExecJS(script)
		}
	}

	if startLoop {
		go func() {
			defer close(done)
			p.loop(loopCtx)
		}()
	}
}

// stop ends the control loop and waits for it to return, so shutdown never
// leaves a consumer (or its long-poll request) behind. It is idempotent.
func (p *playerWindowApp) stop(context.Context) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	p.stopped = true
	cancel := p.cancel
	done := p.loopDone
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(playerLoopShutdownWait):
		}
	}
}

func (p *playerWindowApp) windowRuntime() playerWindowRuntime {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runtime
}

// loop follows the launcher's command channel. A window whose launcher has
// disappeared closes itself, so a launcher crash can never leave an orphan
// player window behind.
func (p *playerWindowApp) loop(ctx context.Context) {
	pollWait := p.pollWait
	if pollWait <= 0 {
		pollWait = playerLoopPollWait
	}
	idleNoNavigation := p.idleNoNavigation
	if idleNoNavigation <= 0 {
		idleNoNavigation = playerLoopIdleNoNav
	}
	started := time.Now()
	navigated := false
	failures := 0
	for {
		if ctx.Err() != nil {
			return
		}
		command, ok, err := p.client.next(ctx, pollWait)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			failures++
			delay := time.Duration(failures) * 500 * time.Millisecond
			if delay > 5*time.Second {
				delay = 5 * time.Second
			}
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}
			if navigated && failures >= 5 {
				p.closeWindow()
				return
			}
			if !navigated && failures >= 10 {
				p.closeWindow()
				return
			}
			continue
		}
		failures = 0
		if !ok {
			if !navigated && time.Since(started) > idleNoNavigation {
				p.closeWindow()
				return
			}
			continue
		}
		switch command.Type {
		case "navigate":
			if err := validatePlayerBootstrapURL(command.URL); err != nil {
				continue
			}
			quoted, err := json.Marshal(command.URL)
			if err != nil {
				continue
			}
			runtime := p.windowRuntime()
			if runtime == nil {
				return
			}
			if p.lyrics != nil {
				page, _ := url.Parse(command.URL) // validated above
				p.lyrics.navigate(page.Scheme + "://" + page.Host)
			}
			runtime.ExecJS("window.location.replace(" + string(quoted) + ");")
			runtime.SetTitle("ListenTogether · 一起听 · 播放窗口")
			navigated = true
		case "focus":
			if runtime := p.windowRuntime(); runtime != nil {
				runtime.Focus()
			}
		case "close":
			p.closeWindow()
			return
		}
	}
}

func (p *playerWindowApp) closeWindow() {
	// Quit ends this window process only; the launcher and the room keep
	// running. Wails runs OnBeforeClose (which deliberately allows closing).
	if runtime := p.windowRuntime(); runtime != nil {
		runtime.Quit()
	}
}

// playerControlClient talks to the launcher's loopback control channel. The
// bearer token travels in a header, never in a URL that could be logged.
type playerControlClient struct {
	base  string
	token string
	http  *http.Client
}

func newPlayerControlClient(spec playerWindowSpec) *playerControlClient {
	return &playerControlClient{
		base:  "http://" + spec.Control,
		token: spec.Token,
		http: &http.Client{
			Timeout:   35 * time.Second,
			Transport: &http.Transport{Proxy: nil},
		},
	}
}

func (c *playerControlClient) next(ctx context.Context, wait time.Duration) (windowCommand, bool, error) {
	seconds := int(wait / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	endpoint := c.base + playerControlPath + "?wait=" + strconv.Itoa(seconds)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return windowCommand{}, false, err
	}
	request.Header.Set("X-MusicParty-Token", c.token)
	response, err := c.http.Do(request)
	if err != nil {
		return windowCommand{}, false, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNoContent:
		return windowCommand{}, false, nil
	case http.StatusOK:
		var command windowCommand
		if err := json.NewDecoder(io.LimitReader(response.Body, 8<<10)).Decode(&command); err != nil {
			return windowCommand{}, false, fmt.Errorf("播放窗口控制消息无效")
		}
		return command, true, nil
	default:
		return windowCommand{}, false, fmt.Errorf("播放窗口控制通道返回状态 %d", response.StatusCode)
	}
}

// validatePlayerBootstrapURL limits the window to the one capability it is
// meant to have: the launcher's own one-time gateway entry point on loopback.
// Even a compromised control channel cannot point the window at a remote page.
func validatePlayerBootstrapURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return fmt.Errorf("播放窗口地址无效")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("播放窗口地址无效")
	}
	if parsed.Scheme != "http" || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" {
		return fmt.Errorf("播放窗口地址无效")
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return fmt.Errorf("播放窗口地址无效")
	}
	if parsed.Port() == "" || parsed.Path != gateway.BootstrapPath {
		return fmt.Errorf("播放窗口地址无效")
	}
	values := parsed.Query()
	if len(values) != 2 || len(values["t"]) != 1 || values.Get("t") == "" || len(values["window"]) != 1 || values.Get("window") != "1" {
		return fmt.Errorf("播放窗口地址无效")
	}
	return nil
}
