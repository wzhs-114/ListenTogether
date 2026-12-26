package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"

	wails_runtime "github.com/wailsapp/wails/v2/pkg/runtime"

	"launcher/pkg/gateway"
	"launcher/pkg/personal"
	"launcher/pkg/profile"
)

// localRoomTarget is the host's own Java room, reached directly on loopback.
// Public sharing still uses that Java address; the gateway is never shared.
func (a *App) localRoomTarget() *url.URL {
	if parsed, err := url.Parse(a.localURL()); err == nil && parsed.Host != "" {
		return parsed
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", a.cfg.ServerPort)}
}

// Joining only needs the trusted companion page. Personal QR/likes start
// the local API on demand; the friend's room owns playback.
// The remote room never receives the personal credential.
func (a *App) JoinRemoteRoom(invite string) error {
	target, err := gateway.ParseRoomBase(invite)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.waitAssets(); err != nil {
		return err
	}
	return a.openLocalWebLocked(target, "remote")
}

// openLocalWebLocked makes sure the private gateway for this room is running
// and displays it in the one player window. The caller must hold a.mu.
//
// Reopening the same room reuses the existing gateway (same loopback origin,
// same personal store and same room localStorage) and only focuses or
// re-navigates the window. A different room is the only reason to rebuild the
// gateway, and even then the unique window is navigated instead of duplicated.
func (a *App) openLocalWebLocked(target *url.URL, mode string) error {
	key := gateway.TargetKey(target)
	if key == "" {
		return fmt.Errorf("房间地址无效")
	}
	if a.gateway == nil || a.gatewayKey != key {
		if err := a.startGatewayLocked(target, key, mode); err != nil {
			return err
		}
	}
	a.gateway.SetRoomEntry(mode)
	// The display identity includes the gateway generation: rebuilding the
	// gateway for the same room (for example after a port retry) must navigate
	// the window again. Changing entry on the same address also needs a new
	// document, but must keep this room's origin and stored preferences.
	return a.presentLocalWebLocked(fmt.Sprintf("%s#%d:%s", key, a.gatewayGen, mode))
}

// startGatewayLocked creates the private gateway that serves the trusted JAR
// UI and proxies exactly one room. The caller must hold a.mu.
//
// Each normalized room target keeps its loopback origin across visits unless
// its port becomes unavailable. Previously used origins stay reserved so a
// different room cannot see their localStorage (identity, password, admin state).
func (a *App) startGatewayLocked(target *url.URL, key, mode string) error {
	var roomProxy *url.URL
	if mode == "remote" {
		var err error
		roomProxy, err = gateway.FriendProxy(target)
		if err != nil {
			a.recordLifecycle("朋友房间：无法使用 Windows 系统代理配置")
			return err
		}
	}
	assets, err := a.loadAssets(filepath.Join(a.getBinDir(), "server.jar"))
	if err != nil {
		a.recordLifecycle("播放页面启动：本机网页组件不完整")
		return fmt.Errorf("本机网页组件不完整，请重新解压整合包")
	}
	var account gateway.Account
	var store *personal.Store
	store, storeErr := personal.New(personal.Options{
		Path:               a.personalPath,
		Inherit:            a.getPlaybackCookie,
		InheritUnavailable: a.playbackUnavailable,
		Client:             a.personalAPI,
		Log:                a.logToTerminal,
	})
	if storeErr != nil {
		// The room still opens; only personal likes/QR are unavailable.
		a.recordLifecycle("播放页面：本机个人账号存储不可用")
		a.logToTerminal("[ERROR] 个人账号暂不可用：" + storeErr.Error())
	} else {
		account = store
	}
	closeStore := func() {
		if store != nil {
			store.Close()
		}
	}
	book := a.portBookLocked()
	source := "本机房间"
	if mode == "remote" {
		source = "朋友房间"
	}
	options := gateway.Options{
		Target:    target,
		RoomProxy: roomProxy,
		Assets:    assets,
		Account:   account,
		Nickname:  a.nicknameStoreLocked(),
		Volume:    a.volumeStoreLocked(),
		Log: func(summary string) {
			a.recordLifecycle(source + "：" + summary)
			a.logToTerminal(source + "：" + summary)
		},
	}
	saved, hasSaved := book.Port(key)
	var instance *gateway.Gateway
	if hasSaved {
		options.Port = saved
		instance, err = a.newGateway(options)
		if err != nil && !errors.Is(err, gateway.ErrPortInUse) {
			closeStore()
			a.recordLifecycle("播放页面：无法绑定本机端口")
			return fmt.Errorf("无法打开本机网页，请稍后重试")
		}
	}
	if instance == nil {
		options.Port = 0
		// The OS picks an available port. Skip ports reserved by another room
		// or retired after a previous collision.
		for attempt := 0; attempt < 5 && instance == nil; attempt++ {
			candidate, startErr := a.newGateway(options)
			if startErr != nil {
				closeStore()
				a.recordLifecycle("播放页面：无法绑定本机端口")
				return fmt.Errorf("无法打开本机网页，请稍后重试")
			}
			if owner, taken := book.PortOwner(candidate.Port()); taken && owner != key {
				_ = candidate.Stop()
				continue
			}
			instance = candidate
		}
		if instance == nil {
			closeStore()
			a.recordLifecycle("播放页面：不能分配独立端口")
			return fmt.Errorf("无法分配独立的本机页面端口，请稍后重试")
		}
		if err := book.Remember(key, instance.Port()); err != nil {
			_ = instance.Stop()
			closeStore()
			a.recordLifecycle("播放页面：端口记录写入失败")
			return fmt.Errorf("无法保存本机播放窗口的端口，请检查本机口令仓目录是否可写")
		}
		if hasSaved && instance.Port() != saved {
			a.logToTerminal(fmt.Sprintf("[SYSTEM] 本机播放窗口端口 %d 无法使用，已切换到 %d", saved, instance.Port()))
		}
	}
	// Keep the previous room running until its replacement is ready.
	a.stopGatewayLocked()
	a.gateway = instance
	a.gatewayKey = key
	a.gatewayGen++
	if mode == "remote" {
		route := "直连"
		if roomProxy != nil {
			route = "通过系统代理"
		}
		a.recordLifecycle("朋友房间：连接方式：" + route)
	}
	a.personalAccount = store
	return nil
}

// presentLocalWebLocked hands the room to the desktop player window. Only if
// that window cannot be created at all does it fall back to the system
// browser, so a missing WebView2 cannot leave the user with no page. The
// caller must hold a.mu and a.gateway must be running.
func (a *App) presentLocalWebLocked(key string) error {
	if a.gateway == nil {
		return fmt.Errorf("本机页面尚未就绪")
	}
	if a.newWindowHost != nil {
		if a.windowHost == nil {
			host, err := a.newWindowHost()
			if err != nil {
				a.recordLifecycle("播放页面：无法创建独立播放窗口")
				a.logToTerminal("[ERROR] 无法创建独立播放窗口：" + err.Error())
			} else {
				a.windowHost = host
			}
		}
		if a.windowHost != nil {
			// The window mints a ticket only when it actually navigates.
			if err := a.windowHost.Show(key, a.gateway.NewWindowBootstrapURL); err == nil {
				a.logToTerminal("[SYSTEM] 已在独立播放窗口打开本机听歌页面")
				return nil
			} else {
				a.recordLifecycle("播放页面：独立播放窗口未能打开")
				a.logToTerminal("[ERROR] 独立播放窗口未能打开：" + err.Error())
			}
		}
	}
	if a.ctx != nil {
		if raw := a.gateway.NewBootstrapURL(); raw != "" {
			wails_runtime.BrowserOpenURL(a.ctx, raw)
			a.logToTerminal("[SYSTEM] 已用系统浏览器打开本机听歌页面")
			return nil
		}
	}
	return fmt.Errorf("无法打开本机听歌页面")
}

// portBookLocked loads the room -> port mapping once. A corrupt file is never
// overwritten automatically; the session falls back to ephemeral ports.
func (a *App) portBookLocked() *gateway.PortBook {
	if a.portBook != nil {
		return a.portBook
	}
	book, err := gateway.OpenPortBook(a.portsPath)
	if err != nil {
		a.recordLifecycle("播放页面：端口记录读取失败，使用临时端口")
		a.logToTerminal("[ERROR] 本机页面端口记录无法读取，本次使用临时端口")
		book = gateway.NewPortBook("")
	}
	a.portBook = book
	return book
}

// nicknameStoreLocked returns the one preferred nickname shared by every room.
// It is loaded once per launcher run. A missing or unreadable file is logged
// and treated as empty: it never blocks opening a room.
// The caller must hold a.mu.
func (a *App) nicknameStoreLocked() *gateway.NicknameStore {
	if a.nicknameStore == nil {
		store, err := gateway.OpenNicknameStore(a.nicknamePath)
		if err != nil {
			a.logToTerminal("[ERROR] " + err.Error() + "，本次不自动沿用旧昵称")
		}
		a.nicknameStore = store
	}
	return a.nicknameStore
}

// The caller holds a.mu. Each room gateway shares this store.
func (a *App) volumeStoreLocked() *profile.VolumeStore {
	if a.volumeStore == nil {
		path := ""
		if a.configPath != "" {
			path = filepath.Join(filepath.Dir(a.configPath), profile.Volume)
		}
		store, err := profile.OpenVolumeStore(path)
		if err != nil {
			a.logToTerminal("[ERROR] " + err.Error())
		}
		a.volumeStore = store
	}
	return a.volumeStore
}

// personalAPI hands the personal account store a loopback Netease client.
// The API process itself was ensured before the gateway was opened.
func (a *App) personalAPI() (personal.API, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg == nil {
		return nil, fmt.Errorf("配置不可用")
	}
	if err := a.ensureAPI(); err != nil {
		return nil, err
	}
	return a.newLoginClient(a.providerPortLocked()), nil
}

// stopGatewayLocked closes the companion page and its WebSocket/HTTP conns.
// Closing the personal store invalidates any in-flight QR transaction, so a
// late poll can never persist an account after the page is gone.
// The caller must hold a.mu.
func (a *App) stopGatewayLocked() {
	if a.gateway != nil {
		_ = a.gateway.Stop()
		a.gateway = nil
	}
	a.gatewayKey = ""
	if a.personalAccount != nil {
		a.personalAccount.Close()
		a.personalAccount = nil
	}
}
