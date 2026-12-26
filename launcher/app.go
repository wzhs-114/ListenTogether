package main

import (
	"context"
	"errors"
	"fmt"
	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/login"
	"launcher/pkg/personal"
	"launcher/pkg/process"
	"launcher/pkg/profile"
	"launcher/pkg/secretbox"
	"launcher/pkg/tunnel"
	"launcher/pkg/updates"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wails_runtime "github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx                 context.Context
	mu                  sync.Mutex
	cfg                 *config.AppConfig
	configErr           error
	personalUpgradeErr  error
	manager             *process.ServiceManager
	remote              *tunnel.Controller
	updater             *updates.Manager
	lifecycleMu         sync.Mutex
	lifecyclePath       string
	assetsReady         chan struct{}
	assetErr            error
	lazyProvider        *lazyAPI
	apiReady            bool
	apiPort             string // port actually owned by the running provider, not a pending imported setting
	javaReady           bool
	qrKey               string
	configPath          string
	sharedProfile       bool
	autoImportedFrom    string
	pickLegacyDirectory func() (string, error)
	newLoginClient      func(string) *login.Client
	playerURL           string
	secretsMu           sync.RWMutex
	secrets             []string

	// Local companion page. The loopback gateway serves the trusted JAR UI and
	// proxies one explicitly chosen room; the personal account stays local.
	playbackCookie  atomic.Pointer[string]
	personalPath    string
	portsPath       string
	nicknamePath    string
	portBook        *gateway.PortBook
	nicknameStore   *gateway.NicknameStore
	volumeStore     *profile.VolumeStore
	gateway         *gateway.Gateway
	gatewayKey      string
	gatewayGen      uint64
	personalAccount *personal.Store
	gatewayMode     string
	newGateway      func(gateway.Options) (*gateway.Gateway, error)
	loadAssets      func(string) (*gateway.Assets, error)

	// The desktop player window is a separate process with no Go bindings.
	// The launcher only decides which one-time URL it shows, so the window can
	// be reused (same room) or navigated (new room) without a second window.
	windowHost    playerWindowHost
	newWindowHost func() (playerWindowHost, error)

	// qrGen invalidates a login poll that was already in flight when the user
	// cancelled, restarted or finished another QR flow.
	qrGen uint64

	biliLogin   *biliLoginSession
	biliRuntime *biliRoomCredential
}

func NewApp() *App {
	a := newLauncherShell()
	a.loadVaultConfig()
	return a
}

func newLauncherShell() *App {
	path := config.GetConfigPath()
	dir := filepath.Dir(path)
	a := &App{assetsReady: make(chan struct{}), configPath: path, sharedProfile: profile.SharedDir() != "", newLoginClient: login.New}
	a.personalPath = filepath.Join(dir, profile.Personal)
	a.portsPath = filepath.Join(dir, profile.Ports)
	a.nicknamePath = filepath.Join(dir, profile.Nickname)
	a.pickLegacyDirectory = a.openLegacyDirectory
	a.newGateway = gateway.Start
	a.loadAssets = gateway.LoadJar
	a.remote = tunnel.New(func(message string) {
		// The controller emits only fixed, sanitized lifecycle diagnostics.
		a.recordLifecycle(message)
		a.logToTerminal(message)
	})
	a.updater = releaseUpdater()
	a.newWindowHost = func() (playerWindowHost, error) {
		exe, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("无法定位启动器程序")
		}
		return newPlayerWindow(exe, a.logToTerminal), nil
	}
	return a
}

func (a *App) loadVaultConfig() {
	migrationErr := a.migrateOnFirstUse(config.GetBaseDir(), profile.PreviousSharedDir())
	a.cfg, a.configErr = config.Read(a.configPath)
	if errors.Is(a.configErr, secretbox.ErrUnseal) {
		// The usable fields are present; keep the form and QR recovery open.
		// GetVaultStatus reports which credentials still need attention.
		a.configErr = nil
	}
	a.personalUpgradeErr = personal.UpgradeExisting(a.personalPath)
	if errors.Is(a.personalUpgradeErr, secretbox.ErrUnseal) {
		a.personalUpgradeErr = nil // Report from the live record until a successful personal login.
	}
	if a.cfg == nil {
		a.cfg = config.Defaults()
	}
	if migrationErr != nil {
		a.configErr = migrationErr
	}
	a.setSecrets()
	a.setPlaybackCookie(a.cfg.NeteaseCookie)
}
func (a *App) LoadConfig() (*config.AppConfig, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configErr != nil {
		return nil, a.configErr
	}
	c := *a.cfg
	// B station login material is not needed by the launcher page. The
	// manual editor accepts a replacement, not a copy of the saved value.
	c.BiliCookie = ""
	return &c, nil
}
func (a *App) SaveConfig(c config.AppConfig, replaceBiliCookie bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configErr != nil {
		return a.configErr
	}
	if a.manager != nil && a.manager.GetStatuses()["NETEASE_API"] && c.NeteaseAPIPort != a.cfg.NeteaseAPIPort {
		return fmt.Errorf("网易云接口仍在运行。请先点击「停止一起听」（仅接口运行时点击「停止后台服务」），再修改「网易云接口端口」")
	}
	c = a.cfg.WithEdits(c, replaceBiliCookie)
	if a.cfg.HasLockedCredentials() && c == *a.cfg {
		// The UI saves before checking an account or opening a QR. Neither
		// action should rotate a foreign file/backup before a verified login.
		return nil
	}
	if err := c.SaveTo(a.configPath); err != nil {
		return err
	}
	if a.cfg.BiliCookie != c.BiliCookie {
		a.cancelBiliLoginLocked()
		a.biliLogin = nil
	}
	a.cfg = &c
	a.setSecrets()
	a.setPlaybackCookie(c.NeteaseCookie)
	return nil
}
func (a *App) setPlaybackCookie(cookie string) {
	if a.cfg != nil && a.cfg.NeteaseLocked() {
		a.playbackCookie.Store(nil)
	} else {
		a.playbackCookie.Store(&cookie)
	}
}
func (a *App) playbackUnavailable() bool { return a.playbackCookie.Load() == nil }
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
	a.lifecyclePath = filepath.Join(config.GetBaseDir(), "service-lifecycle.log")
	go func() {
		a.prepareAssets()
		a.mu.Lock()
		configErr, autoStart := a.configErr, a.cfg.AutoStart && !a.cfg.HasLockedCredentials()
		a.mu.Unlock()
		if configErr != nil {
			a.recordLifecycle("启动器配置无法读取")
			a.logToTerminal("[ERROR] " + configErr.Error())
			return
		}
		// Only the primary launcher reaches this point, after asset preparation.
		if a.assetErr == nil && !profile.Isolated() {
			if exe, err := os.Executable(); err == nil {
				_ = profile.RememberLauncher(exe)
			}
		}
		if autoStart {
			if err := a.StartServices(); err != nil {
				a.logToTerminal("[ERROR] " + err.Error())
			}
		}
	}()
}
func (a *App) redactLog(msg string) string {
	lower := strings.ToLower(msg)
	for _, word := range []string{"cookie", "music_u", "sessdata", "authorization", "admin-password", "admin_password", "adminpassword", secretbox.Prefix} {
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
func (a *App) ensureManager() {
	if a.manager != nil {
		return
	}
	m := process.NewServiceManager()
	m.OnLifecycle = a.recordLifecycle
	m.OnExit = func(name string) {
		if name == "JAVA_SERVER" {
			go func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				if a.manager == m && !m.GetStatuses()["JAVA_SERVER"] {
					a.closeLazyProviderLocked()
					a.javaReady = false
					a.biliRuntime = nil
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
	if err := a.checkServicePort(neteasePort, "127.0.0.1", a.cfg.NeteaseAPIPort); err != nil {
		a.recordLifecycle("网易云启动：接口端口不可用")
		return err
	}
	exe := filepath.Join(a.getBinDir(), "netease-api.exe")
	if err := a.manager.StartProcess("NETEASE_API", exe, config.GetBaseDir(), []string{"HOST=127.0.0.1", "PORT=" + a.cfg.NeteaseAPIPort, "NPM_CONFIG_OFFLINE=true"}); err != nil {
		a.recordLifecycle("网易云启动：接口进程无法启动")
		return err
	}
	if err := waitHTTP(a.manager, "NETEASE_API", "http://127.0.0.1:"+a.cfg.NeteaseAPIPort+"/", 35*time.Second); err != nil {
		a.recordLifecycle("仅停止网易云：接口就绪检查失败")
		a.logToTerminal("[SYSTEM] 网易云接口未就绪，仅停止本次接口进程")
		a.manager.StopProcess("NETEASE_API")
		a.apiReady = false
		return err
	}
	a.apiReady = true
	a.apiPort = a.cfg.NeteaseAPIPort
	return nil
}

func (a *App) providerPortLocked() string {
	if a.apiReady && a.apiPort != "" {
		return a.apiPort
	}
	return a.cfg.NeteaseAPIPort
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
func (a *App) prepareAssets() {
	defer close(a.assetsReady)
	if err := prepareRuntime(a.getBinDir(), a.logToTerminal); err != nil {
		a.recordLifecycle("启动器：配套组件准备失败")
		a.assetErr = err
		a.logToTerminal("[ERROR] " + err.Error())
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
		return fmt.Errorf("请先设置管理员密码，再启动本机听歌房")
	}
	if biliLoginQA && !net.ParseIP(a.cfg.ServerIP).IsLoopback() {
		return fmt.Errorf("验收版只能在 127.0.0.1 或 ::1 启动房间")
	}
	if err := a.waitAssets(); err != nil {
		return err
	}
	if err := a.cfg.Validate(); err != nil {
		return err
	}
	if err := a.checkServicePort(roomPort, a.cfg.ServerIP, a.cfg.ServerPort); err != nil {
		a.recordLifecycle("房间启动：服务端口不可用")
		return err
	}
	binDir := a.getBinDir()
	javaExe := filepath.Join(binDir, "jre", "bin", "java.exe")
	jarPath := filepath.Join(binDir, "server.jar")
	for _, p := range []string{javaExe, jarPath, filepath.Join(binDir, "ffmpeg.exe")} {
		if _, err := os.Stat(p); err != nil {
			a.recordLifecycle("房间启动：配套组件不可访问")
			return fmt.Errorf("配套组件不完整，请重新解压整合包")
		}
	}
	lazy := !a.cfg.NeteaseEnabled
	if !lazy {
		if err := a.ensureAPI(); err != nil {
			if !a.cfg.BilibiliEnabled {
				return err
			}
			a.recordLifecycle("房间启动：网易云未就绪，继续使用 B 站音源")
			a.logToTerminal("[WARN] 网易云接口未就绪，继续启动 B 站房间：" + err.Error())
			lazy = true
		}
	}
	a.ensureManager()
	a.closeLazyProviderLocked()
	providerURL, err := a.roomAPIBaseLocked(lazy)
	if err != nil {
		return err
	}
	env := []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"), "NETEASE_COOKIE=" + a.cfg.NeteaseCookie, "BILIBILI_COOKIE=" + a.cfg.BiliCookie, "ADMIN_PASSWORD=" + a.cfg.AdminPassword}

	args := []string{
		"-jar", jarPath,
		"--app.tunnel-interruption-file=" + tunnel.InterruptionFile,
		fmt.Sprintf("--server.address=%s", a.cfg.ServerIP),
		fmt.Sprintf("--server.port=%s", a.cfg.ServerPort),
		fmt.Sprintf("--app.music-api.base-url=%s", a.cfg.BaseURL),
		fmt.Sprintf("--app.music-api.author-name=%s", a.cfg.AuthorName),
		fmt.Sprintf("--app.music-api.back-words=%s", a.cfg.BackWords),
		"--app.music-api.netease.base-url=" + providerURL,
		fmt.Sprintf("--app.music-api.netease.quality=%s", a.cfg.NeteaseQuality),
		fmt.Sprintf("--app.music-api.netease.enabled=%v", a.cfg.NeteaseEnabled),
		fmt.Sprintf("--app.music-api.bilibili.enabled=%v", a.cfg.BilibiliEnabled),
		fmt.Sprintf("--app.music-api.queue.max-size=%d", a.cfg.QueueMaxSize),
		fmt.Sprintf("--app.music-api.queue.history-size=%d", a.cfg.QueueHistorySize),
		fmt.Sprintf("--app.music-api.queue.max-user-songs=%d", a.cfg.QueueMaxUserSongs),
		"--app.music-api.queue.persist-pending=false",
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
		a.recordLifecycle("房间启动：Java 进程无法启动")
		a.closeLazyProviderLocked()
		return err
	}
	if err := waitHTTP(a.manager, "JAVA_SERVER", a.localURL(), 50*time.Second); err != nil {
		a.stopLocked("Java 房间就绪检查失败")
		return err
	}
	a.javaReady = true
	a.playerURL = a.localURL()
	a.biliRuntime = &biliRoomCredential{
		url: a.playerURL, password: a.cfg.AdminPassword,
		enabled: a.cfg.BilibiliEnabled, cookie: a.cfg.BiliCookie,
	}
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
func (a *App) stopLocked(reason string) {
	a.recordLifecycle("停止全部：" + reason)
	a.logToTerminal("[SYSTEM] 正在停止服务：" + reason)
	a.closeLazyProviderLocked()
	// Closing the services also closes the player window; closing the window
	// by itself never reaches this function.
	if a.windowHost != nil {
		a.windowHost.Close()
		a.windowHost = nil
	}
	a.remote.Stop()
	a.stopGatewayLocked()
	if a.manager != nil {
		a.manager.StopAll()
		a.manager = nil
	}
	a.apiReady = false
	a.javaReady = false
	a.biliRuntime = nil
	a.playerURL = ""
	a.qrKey = ""
	a.qrGen++
}
func (a *App) StopServices() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked("点击停止")
}
func (a *App) RestartServices() error {
	a.mu.Lock()
	a.stopLocked("应用配置并重启")
	a.mu.Unlock()
	return a.StartServices()
}
func (a *App) beforeClose(context.Context) bool {
	a.CancelBilibiliLogin()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked("主启动器关闭")
	if a.updater != nil {
		if err := a.updater.Finish(true); err != nil {
			a.recordLifecycle("未能启动更新程序，已保留当前版本")
		}
	}
	return false
}

// staleLoginMessage is returned when an already-running poll belongs to a QR
// that was cancelled or replaced. It is a normal 800-style result, not an
// error, so the UI can refresh the code without showing a scary failure.
const staleLoginMessage = "登录状态已更新，请重新获取二维码"

func (a *App) BeginNeteaseLogin() (login.QR, error) {
	a.mu.Lock()
	a.qrKey = ""
	a.qrGen++
	if err := a.ensureAPI(); err != nil {
		a.mu.Unlock()
		return login.QR{}, err
	}
	if a.cfg == nil {
		a.mu.Unlock()
		return login.QR{}, fmt.Errorf("配置不可用")
	}
	port, generation := a.providerPortLocked(), a.qrGen
	api := a.newLoginClient(port)
	// The upstream call runs without the App lock so the user can cancel or
	// refresh while a QR is being prepared. A late result is discarded below.
	a.mu.Unlock()

	qr, err := api.Create(context.Background())
	if err != nil {
		a.recordLifecycle("网易云扫码：二维码获取失败")
		return login.QR{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.qrGen != generation || a.cfg == nil {
		return login.QR{}, fmt.Errorf("登录已取消，请重新获取二维码")
	}
	a.qrKey = qr.Key
	a.qrGen++
	return qr, nil
}

func (a *App) CancelNeteaseLogin() {
	a.mu.Lock()
	a.qrKey = ""
	a.qrGen++
	a.mu.Unlock()
}

// clearPendingQR invalidates one QR flow if it is still current. It is used
// after a consumed 803 result that could not be verified or saved.
func (a *App) clearPendingQR(key string, generation uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.qrKey == key && a.qrGen == generation {
		a.qrKey = ""
		a.qrGen++
	}
}

// PollNeteaseLogin advances the pending host-account QR login.
//
// The upstream call runs without the App lock. A poll that finishes after a
// cancel, a fresh QR or a logout can never write the old credential back, and
// a credential is verified with the loopback API *before* it is persisted: a
// scan that cannot be confirmed leaves the previous working account untouched.
func (a *App) PollNeteaseLogin() (login.Check, error) {
	a.mu.Lock()
	key, generation := a.qrKey, a.qrGen
	if key == "" {
		a.mu.Unlock()
		return login.Check{}, fmt.Errorf("登录已取消，请重新获取二维码")
	}
	port, previous := "", ""
	if a.cfg != nil {
		port, previous = a.providerPortLocked(), a.cfg.NeteaseCookie
	}
	api := a.newLoginClient(port)
	a.mu.Unlock()

	r, err := api.Check(context.Background(), key)
	if err != nil {
		a.recordLifecycle("网易云扫码：扫码状态查询失败")
		return r, err
	}
	a.mu.Lock()
	if a.qrKey != key || a.qrGen != generation || a.cfg == nil {
		a.mu.Unlock()
		return login.Check{Code: 800, Message: staleLoginMessage}, nil
	}
	a.mu.Unlock()

	switch r.Code {
	case 800:
		a.clearPendingQR(key, generation)
		return r, nil
	case 803:
		verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 8*time.Second)
		account, verifyErr := api.Account(verifyCtx, r.Cookie)
		verifyCancel()
		if verifyErr != nil {
			a.recordLifecycle("网易云扫码：账号核验请求失败")
			a.clearPendingQR(key, generation)
			return login.Check{}, fmt.Errorf("已扫码授权，但暂时无法核验账号（网络或接口异常），未保存登录凭证，原账号保持不变；请检查网络后重新扫码")
		}
		if !account.LoggedIn || account.UserID == 0 {
			a.recordLifecycle("网易云扫码：未核验到有效账号")
			a.clearPendingQR(key, generation)
			return login.Check{}, fmt.Errorf("已扫码授权，但账号核验失败，未保存登录凭证，原账号保持不变；请重新扫码")
		}
		same := previous != "" && previous == r.Cookie
		if !same && previous != "" {
			oldCtx, oldCancel := context.WithTimeout(context.Background(), 3*time.Second)
			oldAccount, oldErr := api.Account(oldCtx, previous)
			oldCancel()
			same = oldErr == nil && oldAccount.LoggedIn && oldAccount.UserID == account.UserID
		}
		a.mu.Lock()
		if a.qrKey != key || a.qrGen != generation || a.cfg == nil {
			a.mu.Unlock()
			return login.Check{Code: 800, Message: staleLoginMessage}, nil
		}
		next := *a.cfg
		next.NeteaseCookie = r.Cookie
		next.NeteaseEnabled = true
		if err := next.SaveTo(a.configPath); err != nil {
			a.recordLifecycle("网易云扫码：本机凭证保存失败")
			// Keep the pending key so the user can retry; the old account and
			// the QR flow stay untouched.
			a.mu.Unlock()
			return login.Check{}, fmt.Errorf("登录凭证保存失败，原账号保持不变；请检查目录权限后重试（%v）", err)
		}
		a.cfg = &next
		a.setSecrets()
		a.setPlaybackCookie(r.Cookie)
		a.qrKey = ""
		a.qrGen++
		a.mu.Unlock()

		name := strings.TrimSpace(account.Nickname)
		switch {
		case same && name != "":
			r.Message = "登录成功：当前仍是同一网易云账号（" + name + "），登录凭证已刷新"
		case same:
			r.Message = "登录成功：当前仍是同一网易云账号，登录凭证已刷新"
		case name != "":
			r.Message = "登录成功：房主播放账号已登录 " + name
		default:
			r.Message = "登录成功：房主播放账号凭证已保存"
		}
		a.logToTerminal("[SYSTEM] 网易云扫码登录完成，房主播放账号凭证已保存")
		return r, nil
	default:
		return r, nil
	}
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
	return a.newLoginClient(a.providerPortLocked()).Account(context.Background(), a.cfg.NeteaseCookie)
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
