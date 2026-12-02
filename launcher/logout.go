package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"launcher/pkg/personal"
)

// LogoutNetease clears the host playback account ("房主播放账号") stored in the
// launcher configuration: the cookie, the copies kept in launcher_config.json
// and its backup, the displayed account and any in-flight QR login.
//
// Order matters: the host configuration is persisted and the in-memory
// credential is dropped first. Only then is an inherited personal account
// logged out, so a failed host save cannot silently clear the other account.
// A personal logout failure is reported as a partial failure while the host
// logout stays done.
//
// It never stops a running room on its own: the Java service keeps the
// credential it was started with until the user applies a restart. The
// personal likes account keeps its own storage; only a personal account that
// is still inherited from the host account is logged out and tombstoned so it
// cannot be revived by inheritance.
func (a *App) LogoutNetease() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg == nil {
		return "", fmt.Errorf("配置不可用")
	}
	a.qrKey = ""
	a.qrGen++
	hadCookie := strings.TrimSpace(a.cfg.NeteaseCookie) != "" || a.cfg.NeteaseLocked()
	running := a.manager != nil && a.manager.GetStatuses()["JAVA_SERVER"]
	next := *a.cfg
	next.NeteaseCookie = ""
	if err := next.SaveWithoutNetease(a.configPath); err != nil {
		// Nothing changed: the host credential is still usable and the
		// personal account was not touched.
		return "", fmt.Errorf("退出失败，房主播放账号与本机个人账号均未更改（%v）", err)
	}
	a.cfg = &next
	a.setSecrets()
	a.setPlaybackCookie("")

	personalCleared := false
	var personalErr error
	if hadCookie {
		personalCleared, personalErr = a.logoutInheritedPersonalLocked()
	}
	a.logToTerminal("[SYSTEM] 已退出房主播放账号，未中断一起听服务")

	parts := []string{}
	if hadCookie {
		parts = append(parts, "已退出房主播放账号，本机保存的网易云登录凭证及配置备份中的旧凭证已清除")
	} else {
		parts = append(parts, "当前没有保存的房主播放账号凭证，已确认本机配置与备份中不含该凭证")
	}
	if personalCleared {
		parts = append(parts, "本机个人收藏账号继承自该账号，已一并退出且不会自动重新继承")
	}
	if personalErr != nil {
		parts = append(parts, "房主播放账号已退出，但本机个人收藏账号状态未能更新（请稍后在听歌页面单独退出）")
	}
	if running {
		parts = append(parts, "一起听仍在运行，应用并重启后播放凭证才会更新，房间不会被打断")
	}
	return strings.Join(parts, "；") + "。", nil
}

// logoutInheritedPersonalLocked logs out the personal likes account only when
// it is still inherited from the host playback account. An explicitly personal
// login is left untouched, preserving the two account namespaces.
//
// The caller must hold a.mu.
func (a *App) logoutInheritedPersonalLocked() (bool, error) {
	if a.personalAccount != nil {
		cleared, err := a.personalAccount.LogoutInherited(context.Background())
		if err != nil {
			return false, err
		}
		return cleared, nil
	}
	// No player page is open. Update the persisted inheritance flag without
	// creating a new personal account file (a missing file has nothing to
	// clear and would initialize itself as logged out later anyway).
	if _, err := os.Stat(a.personalPath); err != nil {
		return false, nil
	}
	store, err := personal.New(personal.Options{
		Path:               a.personalPath,
		Inherit:            a.getPlaybackCookie,
		InheritUnavailable: a.playbackUnavailable,
		Log:                a.logToTerminal,
	})
	if err != nil {
		return false, err
	}
	defer store.Close()
	cleared, err := store.LogoutInherited(context.Background())
	if err != nil {
		return false, err
	}
	return cleared, nil
}
