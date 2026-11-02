package main

import (
	"context"
	"embed"
	"fmt"
	wails_runtime "github.com/wailsapp/wails/v2/pkg/runtime"
	"io/fs"
	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/login"
	"launcher/pkg/personal"
	"launcher/pkg/process"
	"launcher/pkg/tunnel"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed all:bin
var embeddedBin embed.FS

type App struct {
	ctx            context.Context
	mu             sync.Mutex
	cfg            *config.AppConfig
	configErr      error
	manager        *process.ServiceManager
	remote         *tunnel.Controller
	assetsReady    chan struct{}
	assetErr       error
	apiReady       bool
	javaReady      bool
	qrKey          string
	configPath     string
	newLoginClient func(string) *login.Client
	playerURL      string
	secretsMu      sync.RWMutex
	secrets        []string

	// Local companion page. The loopback gateway serves the trusted JAR UI and
	// proxies one explicitly chosen room; the personal account stays local.
	playbackCookie  atomic.Pointer[string]
	personalPath    string
	portsPath       string
	portBook        *gateway.PortBook
	gateway         *gateway.Gateway
	personalAccount *personal.Store
	gatewayMode     string
	newGateway      func(gateway.Options) (*gateway.Gateway, error)
	loadAssets      func(string) (*gateway.Assets, error)
}

func NewApp() *App {
	cfg, err := config.Read(config.GetConfigPath())
	if cfg == nil {
		cfg = config.Defaults()
	}
	a := &App{cfg: cfg, configErr: err, assetsReady: make(chan struct{}), configPath: config.GetConfigPath(), newLoginClient: login.New}
	a.setSecrets()
	a.setPlaybackCookie(cfg.NeteaseCookie)
	a.personalPath = filepath.Join(config.GetBaseDir(), "personal_account.json")
	a.portsPath = filepath.Join(config.GetBaseDir(), "localweb_ports.json")
	a.newGateway = gateway.Start
	a.loadAssets = gateway.LoadJar
	a.remote = tunnel.New(a.logToTerminal)
	return a
}
func (a *App) LoadConfig() (*config.AppConfig, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configErr != nil {
		return nil, a.configErr
	}
	c := *a.cfg
	return &c, nil
}
func (a *App) SaveConfig(c config.AppConfig) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configErr != nil {
		return a.configErr
	}
	if a.manager != nil && a.manager.GetStatuses()["NETEASE_API"] && c.NeteaseAPIPort != a.cfg.NeteaseAPIPort {
		return fmt.Errorf("请先停止服务，再修改接口端口")
	}
	if err := c.SaveTo(a.configPath); err != nil {
		return err
	}
	a.cfg = &c
	a.setSecrets()
	a.setPlaybackCookie(c.NeteaseCookie)
	return nil
}
func (a *App) setPlaybackCookie(cookie string) {
	value := cookie
	a.playbackCookie.Store(&value)
}
func (a *App) getPlaybackCookie() string {
	if value := a.playbackCookie.Load(); value != nil {
		return *value
	}
	return ""
}
func (a *App) setSecrets() {
	a.secretsMu.Lock()
	defer a.secretsMu.Unlock()
	a.secrets = []string{a.cfg.NeteaseCookie, a.cfg.BiliCookie, a.cfg.AdminPassword}
}
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go func() {
		a.extractAssets()
		if a.configErr != nil {
			a.logToTerminal("[ERROR] " + a.configErr.Error())
			return
		}
		a.mu.Lock()
		autoStart := a.cfg.AutoStart
		a.mu.Unlock()
		if autoStart {
			if err := a.StartServices(); err != nil {
				a.logToTerminal("[ERROR] " + err.Error())
			}
		}
	}()
}
func (a *App) redactLog(msg string) string {
	lower := strings.ToLower(msg)
	for _, word := range []string{"cookie", "music_u", "sessdata", "authorization", "admin-password", "admin_password"} {
		if strings.Contains(lower, word) {
			msg = "[SYSTEM] 已隐藏包含登录凭证的日志"
			break
		}
	}
	a.secretsMu.RLock()
	for _, s := range a.secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[已隐藏]")
		}
	}
	a.secretsMu.RUnlock()
	return msg
}
func (a *App) logToTerminal(msg string) {
	msg = a.redactLog(msg)
	if a.ctx != nil {
		wails_runtime.EventsEmit(a.ctx, "log", msg)
	}
}
func (a *App) waitAssets() error {
	if a.configErr != nil {
		return a.configErr
	}
	select {
	case <-a.assetsReady:
		return a.assetErr
	case <-time.After(90 * time.Second):
		return fmt.Errorf("配套组件仍在准备，请稍后重试")
	}
}
func checkPort(host, port string) error {
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return fmt.Errorf("端口 %s 无法使用，请关闭占用它的程序或修改端口", port)
	}
	return l.Close()
}
func (a *App) ensureManager() {
	if a.manager != nil {
		return
	}
	m := process.NewServiceManager()
	m.OnExit = func(name string) {
		if name == "JAVA_SERVER" {
			go func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				if a.manager == m && !m.GetStatuses()["JAVA_SERVER"] {
					a.javaReady = false
					a.playerURL = ""
					a.remote.Stop()
				}
			}()
		}
	}
	a.manager = m
	go func() {
		for msg := range m.LogChannel {
			a.logToTerminal(msg)
		}
	}()
}
func waitHTTP(m *process.ServiceManager, name, url string, timeout time.Duration) error {
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !m.GetStatuses()[name] {
			return fmt.Errorf("%s 启动失败，请查看日志", name)
		}
		r, err := client.Get(url)
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("%s 启动超时，请查看日志后重试", name)
}
func (a *App) ensureAPI() error {
	if err := a.waitAssets(); err != nil {
		return err
	}
	if err := a.cfg.Validate(); err != nil {
		return err
	}
	a.ensureManager()
	if a.manager.GetStatuses()["NETEASE_API"] && a.apiReady {
		return nil
	}
	if err := checkPort("127.0.0.1", a.cfg.NeteaseAPIPort); err != nil {
		return err
	}
	exe := filepath.Join(a.getBinDir(), "netease-api.exe")
	if err := a.manager.StartProcess("NETEASE_API", exe, config.GetBaseDir(), []string{"HOST=127.0.0.1", "PORT=" + a.cfg.NeteaseAPIPort}); err != nil {
		return err
	}
	if err := waitHTTP(a.manager, "NETEASE_API", "http://127.0.0.1:"+a.cfg.NeteaseAPIPort+"/", 35*time.Second); err != nil {
		a.stopLocked()
		return err
	}
	a.apiReady = true
	return nil
}
func (a *App) GetServiceStatuses() map[string]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := map[string]bool{"NETEASE_API": false, "JAVA_SERVER": false}
	if a.manager != nil {
		s = a.manager.GetStatuses()
	}
	s["API_READY"] = s["NETEASE_API"] && a.apiReady
	s["JAVA_READY"] = s["JAVA_SERVER"] && a.javaReady
	return s
}
func (a *App) getBinDir() string { return filepath.Join(config.GetBaseDir(), "bin") }
func (a *App) extractAssets() {
	defer close(a.assetsReady)
	baseDir := config.GetBaseDir()

	a.logToTerminal("[SYSTEM] Preparing environment assets...")

	// 递归提取嵌入的 bin 目录及其所有内容
	err := fs.WalkDir(embeddedBin, "bin", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		dest := filepath.Join(baseDir, path)

		if d.IsDir() {
			return os.MkdirAll(dest, 0755)
		}

		// 读取文件内容
		data, err := embeddedBin.ReadFile(path)
		if err != nil {
			a.logToTerminal(fmt.Sprintf("[ERROR] Failed to read embedded %s: %v", path, err))
			return err
		}

		// 保留现有组件，仅补齐缺失文件
		info, err := os.Stat(dest)
		if err == nil && info.Size() > 0 {
			return nil
		}

		err = os.WriteFile(dest, data, 0755)
		if err == nil {
			a.logToTerminal(fmt.Sprintf("[SYSTEM] Extracted %s", path))
		} else {
			a.logToTerminal(fmt.Sprintf("[ERROR] Failed to write %s: %v", path, err))
		}
		return err
	})

	if err != nil {
		a.assetErr = fmt.Errorf("配套组件准备失败，请检查目录是否可写")
		a.logToTerminal("[ERROR] 配套组件准备失败")
	} else {
		a.logToTerminal("[SYSTEM] Environment ready.")
	}
}

func (a *App) StartServices() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.manager != nil && a.manager.GetStatuses()["JAVA_SERVER"] {
		return nil
	}
	a.javaReady = false
	a.playerURL = ""
	if strings.TrimSpace(a.cfg.AdminPassword) == "" {
		return fmt.Errorf("请先设置管理员密码，再启动一起听")
	}
	if err := a.ensureAPI(); err != nil {
		return err
	}
	if err := checkPort(a.cfg.ServerIP, a.cfg.ServerPort); err != nil {
		return err
	}
	binDir := a.getBinDir()
	javaExe := filepath.Join(binDir, "jre", "bin", "java.exe")
	jarPath := filepath.Join(binDir, "server.jar")
	for _, p := range []string{javaExe, jarPath, filepath.Join(binDir, "ffmpeg.exe")} {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("配套组件不完整，请重新解压整合包")
		}
	}
	env := []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"), "NETEASE_COOKIE=" + a.cfg.NeteaseCookie, "BILIBILI_COOKIE=" + a.cfg.BiliCookie, "ADMIN_PASSWORD=" + a.cfg.AdminPassword}

	args := []string{
		"-jar", jarPath,
		fmt.Sprintf("--server.address=%s", a.cfg.ServerIP),
		fmt.Sprintf("--server.port=%s", a.cfg.ServerPort),
		fmt.Sprintf("--app.music-api.base-url=%s", a.cfg.BaseURL),
		fmt.Sprintf("--app.music-api.author-name=%s", a.cfg.AuthorName),
		fmt.Sprintf("--app.music-api.back-words=%s", a.cfg.BackWords),
		fmt.Sprintf("--app.music-api.netease.base-url=http://127.0.0.1:%s", a.cfg.NeteaseAPIPort),
		fmt.Sprintf("--app.music-api.netease.quality=%s", a.cfg.NeteaseQuality),
		fmt.Sprintf("--app.music-api.netease.enabled=%v", a.cfg.NeteaseEnabled),
		fmt.Sprintf("--app.music-api.bilibili.enabled=%v", a.cfg.BilibiliEnabled),
		fmt.Sprintf("--app.music-api.queue.max-size=%d", a.cfg.QueueMaxSize),
		fmt.Sprintf("--app.music-api.queue.history-size=%d", a.cfg.QueueHistorySize),
		fmt.Sprintf("--app.music-api.queue.max-user-songs=%d", a.cfg.QueueMaxUserSongs),
		fmt.Sprintf("--app.music-api.player.max-playlist-import-size=%d", a.cfg.MaxPlaylistImportSize),
		fmt.Sprintf("--app.music-api.chat.max-history-size=%d", a.cfg.ChatMaxHistorySize),
		fmt.Sprintf("--app.music-api.chat.min-interval-ms=%d", a.cfg.ChatMinIntervalMs),
		fmt.Sprintf("--app.music-api.chat.max-message-length=%d", a.cfg.ChatMaxMessageLength),
		fmt.Sprintf("--app.music-api.cache.max-size=%s", a.cfg.CacheMaxSize),
		fmt.Sprintf("--app.music-api.auth.rate-limit.enabled=%v", a.cfg.AuthRateLimitEnabled),
		fmt.Sprintf("--app.music-api.auth.rate-limit.max-attempts=%d", a.cfg.AuthMaxAttempts),
		fmt.Sprintf("--app.music-api.auth.rate-limit.window-seconds=%d", a.cfg.AuthWindowSeconds),
		fmt.Sprintf("--app.music-api.auth.rate-limit.block-duration-seconds=%d", a.cfg.AuthBlockDuration),
		"--logging.level.root=INFO",
		"--logging.level.org.thornex.musicparty=INFO",
	}
	if err := a.manager.StartProcess("JAVA_SERVER", javaExe, config.GetBaseDir(), env, args...); err != nil {
		return err
	}
	if err := waitHTTP(a.manager, "JAVA_SERVER", a.localURL(), 50*time.Second); err != nil {
		a.stopLocked()
		return err
	}
	a.javaReady = true
	a.playerURL = a.localURL()
	a.logToTerminal("[SYSTEM] 听歌页面已就绪")
	if a.cfg.OpenOnStart && a.ctx != nil {
		// Open the trusted loopback page, never the raw Java page: only the
		// gateway can attach the host's own personal account.
		if err := a.openLocalWebLocked(a.localRoomTarget(), "local"); err != nil {
			a.logToTerminal("[ERROR] " + err.Error())
		}
	}
	return nil
}
func (a *App) localURL() string {
	if a.javaReady && a.playerURL != "" {
		return a.playerURL
	}
	host := a.cfg.ServerIP
	if host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, a.cfg.ServerPort)
}

// OpenPlayer opens the trusted loopback page for the host's own room. Services
// start first (unchanged behavior), then the local gateway is opened so the
// host's page uses the same personal account without exposing the Netease API.
func (a *App) OpenPlayer() error {
	a.mu.Lock()
	ready := a.manager != nil && a.manager.GetStatuses()["JAVA_SERVER"] && a.javaReady
	a.mu.Unlock()
	if !ready {
		if err := a.StartServices(); err != nil {
			return err
		}
		a.mu.Lock()
		alreadyOpened := a.gateway != nil
		a.mu.Unlock()
		if alreadyOpened {
			// StartServices already opened the local page (OpenOnStart).
			return nil
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.javaReady {
		return fmt.Errorf("一起听服务仍在启动，请稍后重试")
	}
	return a.openLocalWebLocked(a.localRoomTarget(), "local")
}
func (a *App) stopLocked() {
	a.remote.Stop()
	a.stopGatewayLocked()
	if a.manager != nil {
		a.manager.StopAll()
		a.manager = nil
	}
	a.apiReady = false
	a.javaReady = false
	a.playerURL = ""
	a.qrKey = ""
}
func (a *App) StopServices()                        { a.mu.Lock(); defer a.mu.Unlock(); a.stopLocked() }
func (a *App) beforeClose(ctx context.Context) bool { a.StopServices(); return false }
func (a *App) BeginNeteaseLogin() (login.QR, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.qrKey = ""
	if err := a.ensureAPI(); err != nil {
		return login.QR{}, err
	}
	qr, err := a.newLoginClient(a.cfg.NeteaseAPIPort).Create(context.Background())
	if err == nil {
		a.qrKey = qr.Key
	}
	return qr, err
}
func (a *App) CancelNeteaseLogin() { a.mu.Lock(); a.qrKey = ""; a.mu.Unlock() }
func (a *App) PollNeteaseLogin() (login.Check, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.qrKey == "" {
		return login.Check{}, fmt.Errorf("登录已取消，请重新获取二维码")
	}
	r, err := a.newLoginClient(a.cfg.NeteaseAPIPort).Check(context.Background(), a.qrKey)
	if err != nil {
		return r, err
	}
	if r.Code == 800 {
		a.qrKey = ""
	}
	if r.Code == 803 {
		c := *a.cfg
		c.NeteaseCookie = r.Cookie
		c.NeteaseEnabled = true
		if err = c.SaveTo(a.configPath); err != nil {
			return login.Check{}, err
		}
		a.cfg = &c
		a.setSecrets()
		a.setPlaybackCookie(r.Cookie)
		a.qrKey = ""
		a.logToTerminal("[SYSTEM] 网易云扫码登录完成，账号配置已保存")
	}
	return r, nil
}
func (a *App) CheckNeteaseAccount() (login.Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.NeteaseCookie == "" {
		return login.Account{}, nil
	}
	if err := a.ensureAPI(); err != nil {
		return login.Account{}, err
	}
	return a.newLoginClient(a.cfg.NeteaseAPIPort).Account(context.Background(), a.cfg.NeteaseCookie)
}
func (a *App) GetShareAddresses() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := []string{}
	if u := a.cfg.BaseURL; u != "" && !strings.Contains(u, "localhost") && !strings.Contains(u, "127.0.0.1") {
		result = append(result, u)
	}
	if a.cfg.ServerIP == "127.0.0.1" || a.cfg.ServerIP == "::1" {
		return result
	}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if !ok || n.IP.IsLoopback() || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		if a.cfg.ServerIP != "0.0.0.0" && a.cfg.ServerIP != n.IP.String() {
			continue
		}
		result = append(result, "http://"+net.JoinHostPort(n.IP.String(), a.cfg.ServerPort))
	}
	return result
}
