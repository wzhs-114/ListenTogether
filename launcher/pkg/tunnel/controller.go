// Package tunnel owns an opt-in Cloudflare Quick Tunnel and its lifecycle.
package tunnel

import (
	"fmt"
	"launcher/pkg/process"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type State struct {
	Proxy   bool   `json:"proxy"`
	Stage   string `json:"stage"`
	Phase   string `json:"phase"`
	URL     string `json:"url"`
	Message string `json:"message"`
	Running bool   `json:"running"`
}

type Controller struct {
	op               sync.Mutex
	mu               sync.Mutex
	runner           *process.ServiceManager
	state            State
	candidate        string
	connected        bool
	diagnostic       string
	ready            chan struct{}
	readyOnce        *sync.Once
	log              func(string)
	startTimeout     time.Duration
	interruptionFile string
}

// The room reads only the modification time. No URLs, user data or public control endpoint.
const InterruptionFile = "bin/remote-interrupted"

func New(log func(string)) *Controller {
	return &Controller{state: State{Phase: "off", Message: "远程房间未开启"}, log: log, startTimeout: 90 * time.Second}
}
func (c *Controller) State() State { c.mu.Lock(); defer c.mu.Unlock(); return c.state }
func (c *Controller) emit(s string) {
	if c.log != nil {
		c.log(s)
	}
}

var addressRE = regexp.MustCompile(`(?:^|[\s|])(https://[a-z0-9]+(?:-[a-z0-9]+)*\.trycloudflare\.com)(?:[\s|/]|$)`)

func ExtractURL(line string) string {
	m := addressRE.FindStringSubmatch(line)
	if len(m) == 0 {
		return ""
	}
	return m[1]
}
func validateOrigin(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("远程房间只能转发本机听歌页面")
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("远程房间需要有效的本机地址")
	}
	if ip.IsLoopback() {
		return nil
	}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		n, ok := addr.(*net.IPNet)
		if ok && n.IP.Equal(ip) {
			return nil
		}
	}
	return fmt.Errorf("远程房间只能转发本机听歌页面")
}
func (c *Controller) Start(executable, origin, dir string) error {
	return c.StartWithProxy(executable, origin, dir, nil)
}

func (c *Controller) StartWithProxy(executable, origin, dir string, proxy *url.URL) error {
	if proxy == nil {
		return c.start(executable, origin, dir, nil)
	}
	return c.start(executable, origin, dir, inviteTransport(proxy))
}

func (c *Controller) start(executable, origin, dir string, proxy http.RoundTripper) error {
	c.op.Lock()
	defer c.op.Unlock()
	if err := validateOrigin(origin); err != nil {
		c.emit("[ERROR] 开启远程邀请失败：转发目标不是有效本机房间")
		return err
	}
	c.mu.Lock()
	already := c.state.Running
	c.mu.Unlock()
	if already {
		return nil
	}
	c.stop(false)
	if _, err := os.Stat(executable); err != nil {
		c.emit("[ERROR] 开启远程邀请失败：缺少远程连接组件或组件不可访问")
		return fmt.Errorf("缺少远程连接组件，请重新解压整合包")
	}
	// Use our own empty configuration, never consume or change the user's named-tunnel config.
	cfg := filepath.Join(dir, "bin", "quick-tunnel.yml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0600); err != nil {
		c.emit("[ERROR] 开启远程邀请失败：远程连接配置无法写入")
		return fmt.Errorf("无法准备远程连接配置，请检查目录是否可写")
	}
	args := []string{"tunnel", "--config", cfg, "--no-autoupdate", "--url", origin, "--protocol", "http2", "--metrics", "127.0.0.1:0", "--loglevel", "info"}
	closeInvite := func() {}
	if proxy != nil {
		service, closeServer, err := serveInvite(proxy)
		if err != nil {
			return fmt.Errorf("无法启动本机邀请服务，请检查系统代理后重试")
		}
		args = append(args, "--quick-service", service)
		closeInvite = closeServer
	}
	m := process.NewServiceManager()
	c.mu.Lock()
	c.runner = m
	c.interruptionFile = filepath.Join(dir, InterruptionFile)
	c.candidate = ""
	c.connected = false
	c.ready = make(chan struct{})
	c.readyOnce = &sync.Once{}
	c.diagnostic = ""
	c.state = State{Phase: "starting", Message: "正在申请远程邀请链接…", Running: true}
	c.state.Proxy = proxy != nil
	if c.state.Proxy {
		c.state.Message = "正在通过系统代理申请邀请链接…"
	}
	ready := c.ready
	c.mu.Unlock()
	m.OnLifecycle = func(event string) { c.emit("[SYSTEM] " + event) }
	m.OnOutput = func(_ string, line string) { c.observe(line) }
	m.OnExit = func(_ string) { closeInvite(); c.exited() }
	go func() {
		for range m.LogChannel { /* State changes provide useful messages without raw tunnel diagnostics. */
		}
	}()
	if err := m.StartProcess("CLOUDFLARED", executable, dir, nil, args...); err != nil {
		closeInvite()
		c.mu.Lock()
		c.state = State{Phase: "error", Message: "远程连接组件启动失败，请重试"}
		c.mu.Unlock()
		m.StopAll()
		c.emit("[ERROR] 远程连接组件启动失败")
		return fmt.Errorf("远程连接组件启动失败，请重试")
	}
	c.emit("[SYSTEM] 正在开启远程房间")
	go func() {
		select {
		case <-ready:
			return
		case <-time.After(c.startTimeout):
		}
		c.op.Lock()
		defer c.op.Unlock()
		c.mu.Lock()
		if c.runner != m || !c.state.Running || c.state.Phase == "ready" {
			c.mu.Unlock()
			return
		}
		msg := c.failureMessage("等待超时")
		c.fail(msg)
		c.candidate = ""
		c.mu.Unlock()
		m.StopAll()
		c.emit("[ERROR] " + msg)
	}()
	return nil
}
func (c *Controller) observe(line string) {
	c.mu.Lock()
	event := ""
	marker := ""
	defer func() {
		c.mu.Unlock()
		if marker != "" {
			if err := os.WriteFile(marker, []byte("1\n"), 0600); err != nil {
				c.emit("[WARN] 无法通知本机房间延长成员重连等待时间")
			}
		}
		if event != "" {
			c.emit(event)
		}
	}()
	before := c.state.Phase
	if !c.state.Running {
		return
	}
	if address := ExtractURL(line); address != "" {
		c.diagnostic = ""
		c.candidate = address
		c.state.Phase = "connecting"
		c.state.Message = "邀请链接已分配，正在连接 Cloudflare…"
	}
	lower := strings.ToLower(line)
	if hint := failureHint(lower); hint != "" {
		c.diagnostic = hint
	}
	if strings.Contains(lower, "registered tunnel connection") && !strings.Contains(lower, "unregistered tunnel connection") {
		c.connected = true
		c.diagnostic = ""
	}
	if strings.Contains(lower, "unregistered tunnel connection") || strings.Contains(lower, "failed to serve tunnel connection") || strings.Contains(lower, "connection terminated") {
		if before == "ready" {
			marker = c.interruptionFile
		}
		if before != "reconnecting" {
			event = "[WARN] 远程连接中断，正在重连"
			if c.diagnostic != "" {
				event += "：" + c.diagnostic
			}
		}
		c.connected = false
		c.state.Phase = "reconnecting"
		c.state.URL = ""
		c.state.Message = "远程连接中断，正在重连…"
	}
	if c.connected && c.candidate != "" {
		if before == "reconnecting" {
			event = "[SYSTEM] 远程连接已恢复"
		}
		c.state.Phase = "ready"
		c.state.URL = c.candidate
		c.state.Message = "远程房间已开启，把邀请链接和房间密码发给朋友"
		c.readyOnce.Do(func() { close(c.ready) })
	}
}

// The provider may include URLs, credentials and reflected response bodies.
// Only fixed categories and a validated HTTP status reach the UI or disk.
var provisionStatus = regexp.MustCompile(`quick tunnel provisioning failed with status ([1-5][0-9]{2})\b`)

func failureHint(line string) string {
	if m := provisionStatus.FindStringSubmatch(line); m != nil {
		switch m[1] {
		case "599":
			return "系统代理未能完成邀请请求，请检测连接"
		case "429":
			return "Cloudflare 暂时限制申请频率（HTTP 429）。建议 15 分钟后再试。本机播放和局域网一起听不受影响。"
		case "401", "403":
			return "Cloudflare 拒绝了邀请链接申请（HTTP " + m[1] + "），请查看服务访问限制"
		}
		if m[1][0] == '5' {
			return "邀请服务返回 HTTP " + m[1] + "，请稍后重试"
		}
		return "邀请服务返回 HTTP " + m[1]
	}
	switch {
	case strings.Contains(line, "no such host"), strings.Contains(line, "server misbehaving"):
		return "DNS 解析失败，请检查本机 DNS"
	case strings.Contains(line, "x509:"), strings.Contains(line, "certificate verify failed"):
		return "TLS 证书验证失败，请检查系统时间和网络证书"
	case strings.Contains(line, "tls handshake timeout"), strings.Contains(line, "tls: handshake timeout"):
		return "TLS 握手超时，请检查网络后重试"
	case strings.Contains(line, "i/o timeout"), strings.Contains(line, "context deadline exceeded"), strings.Contains(line, "client.timeout exceeded"):
		return "网络请求超时，请稍后重试"
	case strings.Contains(line, "connection refused"), strings.Contains(line, "actively refused"):
		return "网络连接被拒绝"
	case strings.Contains(line, "connection reset"), strings.Contains(line, "forcibly closed"):
		return "网络连接被重置"
	case strings.Contains(line, "failed to unmarshal quick tunnel"):
		return "邀请服务返回了无法识别的响应"
	case strings.Contains(line, "quick tunnel provisioning failed"):
		return "邀请服务未能分配临时链接"
	}
	return ""
}
func (c *Controller) failureMessage(fallback string) string {
	stage := "申请邀请链接"
	if c.candidate != "" {
		stage = "连接隧道节点"
		if c.ready != nil {
			select {
			case <-c.ready:
				stage = "维持隧道连接"
			default:
			}
		}
	}
	reason := c.diagnostic
	if reason == "" {
		reason = fallback + "，未收到更具体的错误"
	}
	return stage + "失败：" + reason
}

// Called with mu held, before clearing the allocated (not necessarily usable) URL.
func (c *Controller) fail(msg string) {
	stage := "invite"
	if c.candidate != "" {
		stage = "edge"
		select {
		case <-c.ready:
			stage = "lost"
		default:
		}
	}
	c.state = State{Phase: "error", Message: msg, Stage: stage, Proxy: c.state.Proxy}
}

func (c *Controller) exited() {
	c.mu.Lock()
	msg := ""
	if c.state.Running {
		msg = c.failureMessage("组件已退出")
		c.fail(msg)
		c.candidate = ""
	}
	if c.readyOnce != nil {
		c.readyOnce.Do(func() { close(c.ready) })
	}
	c.mu.Unlock()
	if msg != "" {
		c.emit("[ERROR] " + msg)
	}
}

// stop is called with op held. It must not hold mu while waiting for output observers.
func (c *Controller) stop(reset bool) {
	c.mu.Lock()
	m := c.runner
	c.state.Running = false
	c.state.URL = ""
	c.candidate = ""
	c.connected = false
	if c.readyOnce != nil {
		c.readyOnce.Do(func() { close(c.ready) })
	}
	if reset {
		c.state = State{Phase: "off", Message: "远程房间已关闭，原邀请链接已失效"}
	}
	c.mu.Unlock()
	if m != nil {
		m.StopAll()
	}
	c.mu.Lock()
	c.runner = nil
	c.mu.Unlock()
}
func (c *Controller) Stop() { c.op.Lock(); defer c.op.Unlock(); c.stop(true) }
