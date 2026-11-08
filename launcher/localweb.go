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
)

// localRoomTarget is the host's own Java room, reached directly on loopback.
// Public sharing still uses that Java address; the gateway is never shared.
func (a *App) localRoomTarget() *url.URL {
	if parsed, err := url.Parse(a.localURL()); err == nil && parsed.Host != "" {
		return parsed
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", a.cfg.ServerPort)}
}

// JoinRemoteRoom validates the friend's invite link, ensures the local QR/like
// API is running, and opens the trusted local page in remote-room mode.
// The remote room never receives the personal credential.
func (a *App) JoinRemoteRoom(invite string) error {
	target, err := gateway.ParseRoomBase(invite)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ensureAPI(); err != nil {
		return fmt.Errorf("网易云接口未能启动：%w", err)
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
		if err := a.startGatewayLocked(target, key); err != nil {
			return err
		}
	}
	a.gatewayMode = mode
	// The display identity includes the gateway generation: rebuilding the
	// gateway for the same room (for example after a port retry) must navigate
	// the window again instead of only focusing a page whose listener is gone.
	return a.presentLocalWebLocked(fmt.Sprintf("%s#%d", key, a.gatewayGen))
}

// startGatewayLocked creates the private gateway that serves the trusted JAR
// UI and proxies exactly one room. The caller must hold a.mu.
//
// Each normalized room target owns a stable loopback port (persisted in
// localweb_ports.json), so reopening the same room keeps its origin while a
// different room gets its own origin and therefore cannot see the previous
// room's localStorage (identity, password, admin state).
func (a *App) startGatewayLocked(target *url.URL, key string) error {
	assets, err := a.loadAssets(filepath.Join(a.getBinDir(), "server.jar"))
	if err != nil {
		return fmt.Errorf("本机网页组件不完整，请重新解压整合包")
	}
	var account gateway.Account
	var store *personal.Store
	store, storeErr := personal.New(personal.Options{
		Path:    a.personalPath,
		Inherit: a.getPlaybackCookie,
		Client:  a.personalAPI,
		Log:     a.logToTerminal,
	})
	if storeErr != nil {
		// The room still opens; only personal likes/QR are unavailable.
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
	options := gateway.Options{
		Target:   target,
		Assets:   assets,
		Account:  account,
		Nickname: a.nicknameStoreLocked(),
		Log:      a.logToTerminal,
	}
	// Free the previous room's port before binding the new one (the same room
	// reuses its port). The port book is deliberately not cleared.
	a.stopGatewayLocked()
	var instance *gateway.Gateway
	if saved, ok := book.Port(key); ok {
		options.Port = saved
		instance, err = a.newGateway(options)
		if err != nil {
			closeStore()
			if errors.Is(err, gateway.ErrPortInUse) {
				return fmt.Errorf("本机页面端口 %d 已被其他程序占用，请关闭占用它的程序后重试", saved)
			}
			return fmt.Errorf("无法打开本机网页，请稍后重试")
		}
	} else {
		// First visit: take an ephemeral port, but never one already reserved
		// for a different room, then remember it for this room.
		for attempt := 0; attempt < 5 && instance == nil; attempt++ {
			candidate, startErr := a.newGateway(options)
			if startErr != nil {
				closeStore()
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
			return fmt.Errorf("无法分配独立的本机页面端口，请稍后重试")
		}
		if err := book.Remember(key, instance.Port()); err != nil {
			a.logToTerminal("[ERROR] 本机页面端口记录保存失败，重启后可能更换端口")
		}
	}
	a.gateway = instance
	a.gatewayKey = key
	a.gatewayGen++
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

// personalAPI hands the personal account store a loopback Netease client.
// The API process itself was ensured before the gateway was opened.
func (a *App) personalAPI() (personal.API, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg == nil {
		return nil, fmt.Errorf("配置不可用")
	}
	return a.newLoginClient(a.cfg.NeteaseAPIPort), nil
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
	a.gatewayMode = ""
}
