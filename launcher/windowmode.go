package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"launcher/pkg/config"
)

const (
	// playerWindowFlag switches the same executable into the isolated desktop
	// player window. That process never loads launcher configuration, never
	// registers the launcher single-instance lock and never starts services.
	playerWindowFlag = "--player-window"
	// The launcher passes its loopback control channel and bearer token through
	// the child environment, not through command-line arguments, so nothing
	// sensitive shows up in a process listing by accident.
	playerControlEnvVar = "MUSICPARTY_PLAYER_CONTROL"
	playerTokenEnvVar   = "MUSICPARTY_PLAYER_TOKEN"
	minPlayerTokenBytes = 32
)

type launchMode int

const (
	launchModeLauncher launchMode = iota
	launchModePlayerWindow
)

// playerWindowSpec is the only thing the player process receives from the
// launcher: a loopback control endpoint guarded by a random bearer token.
type playerWindowSpec struct {
	Control string
	Token   string
}

// parseLaunchMode decides whether this process is the launcher or the player
// window. A player invocation without a valid control channel is rejected
// before any window or service could be created.
func parseLaunchMode(args []string, getenv func(string) string) (launchMode, playerWindowSpec, error) {
	wantsPlayer := false
	for _, arg := range args {
		if arg == playerWindowFlag {
			wantsPlayer = true
			break
		}
	}
	if !wantsPlayer {
		return launchModeLauncher, playerWindowSpec{}, nil
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	control := strings.TrimSpace(getenv(playerControlEnvVar))
	token := strings.TrimSpace(getenv(playerTokenEnvVar))
	if control == "" || token == "" {
		return launchModePlayerWindow, playerWindowSpec{}, fmt.Errorf("播放窗口缺少启动器控制通道")
	}
	host, port, err := net.SplitHostPort(control)
	if err != nil || host != "127.0.0.1" {
		return launchModePlayerWindow, playerWindowSpec{}, fmt.Errorf("播放窗口控制通道无效")
	}
	if number, convErr := strconv.Atoi(port); convErr != nil || number < 1 || number > 65535 {
		return launchModePlayerWindow, playerWindowSpec{}, fmt.Errorf("播放窗口控制通道无效")
	}
	if len(token) < minPlayerTokenBytes {
		return launchModePlayerWindow, playerWindowSpec{}, fmt.Errorf("播放窗口控制通道无效")
	}
	return launchModePlayerWindow, playerWindowSpec{Control: control, Token: token}, nil
}

// defaultPlayerWebviewUserDataPath keeps the desktop player's WebView2 profile
// separate from the launcher UI. Room identity and admin state live in this
// profile per loopback origin; the launcher shell never shares it.
func defaultPlayerWebviewUserDataPath() string {
	if biliLoginQA {
		return filepath.Join(config.GetBaseDir(), "qa-player-profile")
	}
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		if dir, err := os.UserCacheDir(); err == nil {
			base = dir
		}
	}
	return playerWebviewUserDataPath(base)
}

func playerWebviewUserDataPath(base string) string {
	if strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "MusicParty", "player-window")
}

// servePlayerShell serves the tiny loading document the player window shows
// until the launcher hands it the room URL. It has no capabilities of its own.
func servePlayerShell(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/", "/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write([]byte(playerShellHTML))
	case "/favicon.ico":
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

const playerShellHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>MusicParty 一起听</title>
<style>
html, body { height: 100%; margin: 0; background: #f9fafb; color: #111827;
  font-family: system-ui, "Microsoft YaHei", "Noto Sans SC", sans-serif; }
body { display: flex; align-items: center; justify-content: center; }
main { display: flex; flex-direction: column; align-items: center; gap: 14px; }
.dot { width: 34px; height: 34px; border-radius: 999px; border: 3px solid #e5e7eb;
  border-top-color: #f97316; animation: spin .9s linear infinite; }
p { margin: 0; font-size: 14px; font-weight: 700; letter-spacing: .02em; }
small { font-size: 11px; color: #9ca3af; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
</head>
<body>
<main>
  <div class="dot"></div>
  <p>正在打开播放页面…</p>
  <small>如果窗口长时间空白，请关闭后从启动器重新打开。</small>
</main>
</body>
</html>`
