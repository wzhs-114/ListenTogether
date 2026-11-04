package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const playerControlPath = "/player/window/next"

var errPlayerWindowClosed = errors.New("播放窗口已关闭")

// playerWindowHost is the App's seam for the single desktop player window.
// Tests provide a fake; production uses *playerWindow.
type playerWindowHost interface {
	// Show focuses the existing window when targetKey is already displayed;
	// otherwise it navigates the one window to a freshly minted one-time URL.
	// The URL factory is only called when a navigation is actually needed, so
	// focusing can never invalidate a navigation that is still in flight.
	// It only starts a new process when no live window exists.
	Show(targetKey string, newBootstrapURL func() string) error
	// Close stops the window process (never the room services).
	Close()
}

// windowCommand is the small trusted protocol between the launcher and the
// player window process. It deliberately carries no filesystem or Go access.
type windowCommand struct {
	Type string `json:"type"`
	URL  string `json:"url,omitempty"`
}

// playerChild abstracts the spawned window process for tests.
type playerChild interface {
	Done() <-chan struct{}
	Kill()
}

type execPlayerChild struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (c *execPlayerChild) Done() <-chan struct{} { return c.done }
func (c *execPlayerChild) Kill() {
	if c != nil && c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

// playerWindow owns at most one player process, one loopback control server
// and one pending command queue. All window lifecycle decisions happen under
// mu so two rapid "open" clicks cannot create a second window.
type playerWindow struct {
	exe   string
	log   func(string)
	spawn func(control, token string) (playerChild, error)

	// Test seams; zero values use the production defaults.
	readyTimeout time.Duration
	closeGrace   time.Duration

	mu        sync.Mutex
	listener  net.Listener
	server    *http.Server
	token     string
	child     playerChild
	lastKey   string
	connected bool
	started   time.Time
	closed    bool
	queue     []windowCommand
	wake      chan struct{}
	ready     chan struct{}
}

func newPlayerWindow(exe string, log func(string)) *playerWindow {
	if log == nil {
		log = func(string) {}
	}
	w := &playerWindow{
		exe:          exe,
		log:          log,
		wake:         make(chan struct{}, 1),
		readyTimeout: 4 * time.Second,
		closeGrace:   2 * time.Second,
	}
	w.spawn = func(control, token string) (playerChild, error) {
		return w.spawnProcess(control, token)
	}
	return w
}

// Show displays one room in the single player window.
func (w *playerWindow) Show(targetKey string, newBootstrapURL func() string) error {
	if targetKey == "" || newBootstrapURL == nil {
		return fmt.Errorf("播放窗口地址无效")
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return errPlayerWindowClosed
	}
	if err := w.ensureServerLocked(); err != nil {
		w.mu.Unlock()
		return err
	}
	stale := w.child == nil
	if !stale {
		select {
		case <-w.child.Done():
			stale = true
		default:
		}
	}
	if !stale && !w.connected && time.Since(w.started) > 15*time.Second {
		// The process is alive but never reached the control channel: treat it
		// as a broken launch instead of leaving an empty window behind.
		stale = true
	}
	if !stale {
		if w.lastKey == targetKey {
			// Focusing must not rotate the one-time ticket: a navigation from
			// the previous Show may still be in flight.
			w.enqueueLocked(windowCommand{Type: "focus"})
			w.mu.Unlock()
			return nil
		}
		raw := newBootstrapURL()
		if raw == "" {
			w.mu.Unlock()
			return fmt.Errorf("播放窗口地址无效")
		}
		w.enqueueLocked(windowCommand{Type: "navigate", URL: raw})
		w.lastKey = targetKey
		w.mu.Unlock()
		return nil
	}
	raw := newBootstrapURL()
	if raw == "" {
		w.mu.Unlock()
		return fmt.Errorf("播放窗口地址无效")
	}
	if w.child != nil {
		select {
		case <-w.child.Done():
		default:
			w.child.Kill()
		}
		w.child = nil
	}
	ready := make(chan struct{})
	child, err := w.spawn(w.listener.Addr().String(), w.token)
	if err != nil {
		w.mu.Unlock()
		return fmt.Errorf("无法启动播放窗口：%w", err)
	}
	w.child = child
	w.ready = ready
	w.connected = false
	w.started = time.Now()
	w.lastKey = targetKey
	w.enqueueLocked(windowCommand{Type: "navigate", URL: raw})
	wait := w.readyTimeout
	w.mu.Unlock()

	if wait <= 0 {
		wait = 4 * time.Second
	}
	select {
	case <-ready:
		return nil
	case <-child.Done():
		return fmt.Errorf("播放窗口启动失败")
	case <-time.After(wait):
		// The process is starting; the loading shell stays visible until the
		// window connects. A hung launch is replaced on the next Show.
		return nil
	}
}

// Close stops the window process and its control channel. It is called when
// the launcher exits or the user stops the services; it never stops a room
// just because the window was closed by the user.
func (w *playerWindow) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.queue = []windowCommand{{Type: "close"}}
	w.signalLocked()
	child := w.child
	server := w.server
	listener := w.listener
	grace := w.closeGrace
	w.mu.Unlock()

	if grace <= 0 {
		grace = 2 * time.Second
	}
	if child != nil {
		select {
		case <-child.Done():
		case <-time.After(grace):
			child.Kill()
			select {
			case <-child.Done():
			case <-time.After(time.Second):
			}
		}
	}
	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = server.Shutdown(ctx)
		cancel()
	}
	if listener != nil {
		_ = listener.Close()
	}
	w.mu.Lock()
	w.child = nil
	w.server = nil
	w.listener = nil
	w.mu.Unlock()
}

func (w *playerWindow) ensureServerLocked() error {
	if w.listener != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("无法创建播放窗口控制通道")
	}
	token, err := newPlayerToken()
	if err != nil {
		_ = listener.Close()
		return fmt.Errorf("无法创建播放窗口控制通道")
	}
	mux := http.NewServeMux()
	mux.HandleFunc(playerControlPath, w.handleNext)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() { _ = server.Serve(listener) }()
	w.listener = listener
	w.token = token
	w.server = server
	return nil
}

func (w *playerWindow) handleNext(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		rw.Header().Set("Allow", "GET")
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.mu.Lock()
	expected := w.token
	w.mu.Unlock()
	presented := r.Header.Get("X-MusicParty-Token")
	if expected == "" || subtle.ConstantTimeCompare([]byte(presented), []byte(expected)) != 1 {
		http.Error(rw, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.markConnected()
	wait := 20 * time.Second
	if raw := r.URL.Query().Get("wait"); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 && seconds <= 30 {
			wait = time.Duration(seconds) * time.Second
		}
	}
	command, ok := w.next(r.Context(), wait)
	if !ok {
		rw.WriteHeader(http.StatusNoContent)
		return
	}
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(rw).Encode(command)
}

func (w *playerWindow) markConnected() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.connected {
		w.connected = true
		if w.ready != nil {
			close(w.ready)
			w.ready = nil
		}
	}
}

// next waits for the next command. The long poll keeps navigation immediate
// without busy polling, and is interrupted by Close through the wake channel.
func (w *playerWindow) next(ctx context.Context, wait time.Duration) (windowCommand, bool) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		w.mu.Lock()
		if len(w.queue) > 0 {
			command := w.queue[0]
			w.queue = w.queue[1:]
			w.mu.Unlock()
			return command, true
		}
		w.mu.Unlock()
		select {
		case <-w.wake:
		case <-timer.C:
			return windowCommand{}, false
		case <-ctx.Done():
			return windowCommand{}, false
		}
	}
}

// enqueueLocked appends a command. Only the newest navigation is kept, so a
// slow window cannot replay an obsolete room after a quick room switch.
func (w *playerWindow) enqueueLocked(command windowCommand) {
	if command.Type == "navigate" {
		filtered := w.queue[:0]
		for _, queued := range w.queue {
			if queued.Type != "navigate" {
				filtered = append(filtered, queued)
			}
		}
		w.queue = append(filtered, command)
	} else {
		w.queue = append(w.queue, command)
	}
	w.signalLocked()
}

func (w *playerWindow) signalLocked() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *playerWindow) spawnProcess(control, token string) (playerChild, error) {
	if w.exe == "" {
		return nil, fmt.Errorf("启动器路径不可用")
	}
	cmd := exec.Command(w.exe, playerWindowFlag)
	cmd.Dir = filepath.Dir(w.exe)
	cmd.Env = append(os.Environ(),
		playerControlEnvVar+"="+control,
		playerTokenEnvVar+"="+token,
	)
	preparePlayerProcess(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	child := &execPlayerChild{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(child.done)
		if !w.isClosed() {
			w.log("[SYSTEM] 独立播放窗口已关闭，一起听房间与后台服务继续运行")
		}
	}()
	return child, nil
}

func (w *playerWindow) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func newPlayerToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
