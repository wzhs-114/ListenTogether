package main

import (
	"fmt"
	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/tunnel"
	"net/url"
	"path/filepath"
)

func (a *App) StartRemoteRoom() error {
	if biliLoginQA {
		return fmt.Errorf("验收版只允许本机房间")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.manager == nil || !a.manager.GetStatuses()["JAVA_SERVER"] || !a.javaReady {
		return fmt.Errorf("请先启动本机听歌房，再开启远程房间")
	}
	proxy, err := invitationProxy()
	if err != nil {
		return err
	}
	return a.remote.StartWithProxy(filepath.Join(a.getBinDir(), "cloudflared.exe"), a.localURL(), config.GetBaseDir(), proxy)
}

func invitationProxy() (*url.URL, error) {
	target, _ := url.Parse(tunnel.InviteService)
	proxy, err := gateway.FriendProxy(target)
	if err != nil {
		return nil, fmt.Errorf("无法读取邀请服务的 Windows 手动代理，请检查代理设置")
	}
	return proxy, nil
}

func (a *App) CheckRemoteNetwork() (tunnel.NetworkReport, error) {
	if biliLoginQA {
		return tunnel.NetworkReport{}, fmt.Errorf("验收版仅支持本机网络")
	}
	proxy, err := invitationProxy()
	if err != nil {
		return tunnel.NetworkReport{}, err
	}
	return tunnel.CheckNetwork(proxy), nil
}

func (a *App) StopRemoteRoom() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.remote.Stop()
}

func (a *App) GetRemoteRoomState() tunnel.State {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.remote.State()
	if s.Running && (a.manager == nil || !a.manager.GetStatuses()["JAVA_SERVER"]) {
		a.remote.Stop()
		s = a.remote.State()
	}
	return s
}
