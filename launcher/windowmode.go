package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"launcher/pkg/branding"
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
func defaultPlayerWebviewUserDataPath() (string, error) {
	if biliLoginQA {
		return filepath.Join(config.GetBaseDir(), "qa-player-profile"), nil
	}
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		if dir, err := os.UserCacheDir(); err == nil {
			base = dir
		}
	}
	return migratePlayerWebviewData(base)
}

func playerWebviewUserDataPath(base string) string {
	if strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "ListenTogether", "player-window")
}

// WebView2 owns the files underneath player-window, including origin-scoped
// room identity and preferences. Copy its data before WebView2 opens the path.
func migratePlayerWebviewData(base string) (string, error) {
	if strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := playerWebviewUserDataPath(base)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if len(entries) != 0 {
		return dir, nil
	}
	emptyDirExists := err == nil
	previous := filepath.Join(base, "MusicParty", "player-window")
	if _, err := os.Lstat(previous); os.IsNotExist(err) {
		return dir, nil
	} else if err != nil || !safeDirectory(previous) {
		return "", errors.New("无法读取旧版播放窗口数据目录")
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(parent, ".listentogether-player-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err := filepath.WalkDir(previous, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == previous {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !ordinary(info) {
			return fmt.Errorf("旧版播放窗口数据包含链接：%s", entry.Name())
		}
		relative, err := filepath.Rel(previous, path)
		if err != nil {
			return err
		}
		target := filepath.Join(stage, relative)
		if entry.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("旧版播放窗口数据包含非普通文件：%s", entry.Name())
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	}); err != nil {
		return "", err
	}
	if emptyDirExists {
		// Windows cannot rename over a directory, even an empty one. Remove
		// only an empty destination. A concurrent player's data wins.
		if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
			if entries, readErr := os.ReadDir(dir); readErr == nil && len(entries) != 0 {
				return dir, nil
			}
			return "", err
		}
	}
	if err := os.Rename(stage, dir); err != nil {
		// A concurrent player may have published the same profile first.
		if st, statErr := os.Lstat(dir); statErr != nil || !st.IsDir() || !ordinary(st) {
			return "", err
		}
	}
	return dir, nil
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
<title>ListenTogether · 一起听</title>
<link rel="icon" type="image/svg+xml" href="` + branding.Favicon + `">
<style>
html, body { height: 100%; margin: 0; background: #f9fafb; color: #111827;
  font-family: system-ui, "Microsoft YaHei", "Noto Sans SC", sans-serif; }
body { display: flex; align-items: center; justify-content: center; }
main { display: flex; flex-direction: column; align-items: center; gap: 14px; }
.dot { width: 34px; height: 34px; border-radius: 999px; border: 3px solid #e5e7eb;
  border-top-color: #e8654a; animation: spin .9s linear infinite; }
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
