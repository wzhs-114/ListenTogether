package main

import (
	"fmt"
	"launcher/pkg/config"
	"launcher/pkg/tunnel"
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
	return a.remote.Start(filepath.Join(a.getBinDir(), "cloudflared.exe"), a.localURL(), config.GetBaseDir())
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
