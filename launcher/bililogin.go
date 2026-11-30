package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"launcher/pkg/bililogin"
)

const (
	biliLoginTimeout    = 6 * time.Minute
	biliLoginWindowFlag = "--bilibili-login-window"
)

// BilibiliLoginState crosses the local launcher UI boundary; the credential
// stays in Go, the host config, and the host's own playback process.
type BilibiliLoginState struct {
	Phase           string `json:"phase"`
	Message         string `json:"message"`
	Configured      bool   `json:"configured"`
	RestartRequired bool   `json:"restartRequired"`
}

type biliLoginSession struct {
	cancel context.CancelFunc
	phase  string
	msg    string
}

type biliRoomCredential struct {
	url, password, cookie string
	enabled               bool
}

func (a *App) BeginBilibiliLogin() (BilibiliLoginState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.configErr != nil {
		return BilibiliLoginState{}, a.configErr
	}
	if a.biliLogin != nil && a.biliLogin.cancel != nil {
		return a.biliLoginStateLocked(), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), biliLoginTimeout)
	session := &biliLoginSession{cancel: cancel, phase: "opening", msg: "正在打开 B 站官方登录窗口…"}
	a.biliLogin = session
	go a.runBiliLogin(ctx, session, openBiliLogin, bililogin.Verify)
	return a.biliLoginStateLocked(), nil
}

func (a *App) GetBilibiliLoginState() BilibiliLoginState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.biliLoginStateLocked()
}

func (a *App) CancelBilibiliLogin() BilibiliLoginState {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cancelBiliLoginLocked()
	return a.biliLoginStateLocked()
}

func (a *App) cancelBiliLoginLocked() {
	if s := a.biliLogin; s != nil && s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.phase, s.msg = "cancelled", "已取消 B 站登录，原有登录保持不变。"
	}
}

func (a *App) biliLoginStateLocked() BilibiliLoginState {
	r := BilibiliLoginState{Phase: "idle", Configured: a.cfg != nil && a.cfg.BiliCookie != ""}
	if s := a.biliLogin; s != nil {
		r.Phase, r.Message = s.phase, s.msg
	}
	if room := a.runningBiliRoomLocked(); room != nil && room.enabled {
		r.RestartRequired = room.cookie != a.cfg.BiliCookie
	}
	return r
}

func (a *App) runningBiliRoomLocked() *biliRoomCredential {
	if a.manager == nil || !a.manager.GetStatuses()["JAVA_SERVER"] {
		return nil
	}
	return a.biliRuntime
}

func (a *App) runBiliLogin(ctx context.Context, session *biliLoginSession, open func(context.Context, func()) (string, error), verify func(context.Context, string) error) {
	cookie, err := open(ctx, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.biliLogin == session && session.cancel != nil {
			session.phase, session.msg = "waiting", "请用手机哔哩哔哩扫一扫，并在手机上确认。"
		}
	})
	if ctx.Err() == context.DeadlineExceeded {
		a.endBiliLogin(session, "failed", "B 站登录已超时。请重新扫码；原有登录保持不变。")
		return
	}
	if err != nil {
		a.endBiliLogin(session, "failed", "无法打开或连接 B 站官方登录页。请检查网络和 WebView2 后重试，或使用手动填写。")
		return
	}
	if cookie == "" {
		a.endBiliLogin(session, "cancelled", "已取消 B 站登录，原有登录保持不变。")
		return
	}

	a.mu.Lock()
	if a.biliLogin != session || session.cancel == nil {
		a.mu.Unlock()
		return
	}
	session.phase, session.msg = "verifying", "正在向 B 站核验登录…"
	a.mu.Unlock()
	if err := verify(ctx, cookie); err != nil {
		msg := "暂时无法向 B 站核验登录。请检查网络后重试；原有登录保持不变。"
		if errors.Is(err, bililogin.ErrUnauthorized) {
			msg = "B 站没有确认这次登录。请重新扫码；原有登录保持不变。"
		}
		a.endBiliLogin(session, "failed", msg)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.biliLogin != session || session.cancel == nil {
		return
	}
	if ctx.Err() != nil {
		a.endBiliLoginLocked(session, "failed", "B 站登录已超时。请重新扫码；原有登录保持不变。")
		return
	}
	if a.cfg.BiliCookie != cookie {
		next := *a.cfg
		next.BiliCookie = cookie
		if err := next.SaveTo(a.configPath); err != nil {
			a.endBiliLoginLocked(session, "failed", "账号已核验，但本机配置未能保存。请检查配置文件和目录权限；原有登录保持不变。")
			return
		}
		a.cfg = &next
		a.setSecrets()
	}
	msg := "B 站登录成功，已保存到本机。"
	if room := a.runningBiliRoomLocked(); room != nil && room.enabled {
		if room.cookie != cookie && applyBiliRoomCredential(room, cookie) {
			room.cookie = cookie
		}
		if room.cookie == cookie {
			msg = "B 站登录成功，本机房间可直接使用。"
		} else {
			a.recordLifecycle("B 站扫码：凭证已保存，当前房间未能直接应用")
			msg = "B 站登录成功，已保存到本机。当前房间未能直接应用，请方便时再重启。"
		}
	}
	a.endBiliLoginLocked(session, "success", msg)
}

func (a *App) endBiliLogin(session *biliLoginSession, phase, msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.endBiliLoginLocked(session, phase, msg)
}

func (a *App) endBiliLoginLocked(session *biliLoginSession, phase, msg string) {
	if a.biliLogin == session && session.cancel != nil {
		session.cancel()
		session.cancel = nil
		// Failure messages here are authored locally; never pass upstream text.
		if phase == "failed" {
			a.recordLifecycle("B 站扫码：" + msg)
		}
		session.phase, session.msg = phase, msg
	}
}

func applyBiliRoomCredential(room *biliRoomCredential, cookie string) bool {
	target, err := url.Parse(room.url)
	if err != nil || target.Scheme != "http" || target.User != nil || target.Port() == "" {
		return false
	}
	ip := net.ParseIP(target.Hostname())
	if ip == nil || !ip.IsLoopback() {
		return false
	}
	target = target.ResolveReference(&url.URL{Path: "/api/admin/config/cookie"})
	body, err := json.Marshal(map[string]string{"platform": "bilibili", "value": cookie})
	if err != nil {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("X-Admin-Password", room.password)
	req.Header.Set("Content-Type", "application/json")
	// The configured server address may be a LAN address. Never route the
	// credential through a system proxy, gateway, tunnel, or redirect.
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport, Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

var errBiliWindow = fmt.Errorf("B 站登录窗口不可用")
