// Package tunnel owns an opt-in Cloudflare Quick Tunnel and its lifecycle.
package tunnel

import (
	"fmt"
	"launcher/pkg/process"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type State struct {
	Phase   string `json:"phase"`
	URL     string `json:"url"`
	Message string `json:"message"`
	Running bool   `json:"running"`
}

type Controller struct {
	op           sync.Mutex
	mu           sync.Mutex
	runner       *process.ServiceManager
	state        State
	candidate    string
	connected    bool
	ready        chan struct{}
	readyOnce    *sync.Once
	log          func(string)
	startTimeout time.Duration
}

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
	c.op.Lock()
	defer c.op.Unlock()
	if err := validateOrigin(origin); err != nil {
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
		return fmt.Errorf("缺少远程连接组件，请重新解压整合包")
	}
	// Use our own empty configuration, never consume or change the user's named-tunnel config.
	cfg := filepath.Join(dir, "bin", "quick-tunnel.yml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0600); err != nil {
		return fmt.Errorf("无法准备远程连接配置，请检查目录是否可写")
	}
	m := process.NewServiceManager()
	c.mu.Lock()
	c.runner = m
	c.candidate = ""
	c.connected = false
	c.ready = make(chan struct{})
	c.readyOnce = &sync.Once{}
	c.state = State{Phase: "starting", Message: "正在申请远程邀请链接…", Running: true}
	ready := c.ready
	c.mu.Unlock()
	m.OnOutput = func(_ string, line string) { c.observe(line) }
	m.OnExit = func(_ string) { c.exited() }
	go func() {
		for range m.LogChannel { /* State changes provide useful messages without raw tunnel diagnostics. */
		}
	}()
	if err := m.StartProcess("CLOUDFLARED", executable, dir, nil, "tunnel", "--config", cfg, "--no-autoupdate", "--url", origin, "--protocol", "http2", "--metrics", "127.0.0.1:0", "--loglevel", "info"); err != nil {
		c.mu.Lock()
		c.state = State{Phase: "error", Message: "远程连接组件启动失败，请重试"}
		c.mu.Unlock()
		m.StopAll()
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
		c.state = State{Phase: "error", Message: "远程连接超时，请检查网络后重试"}
		c.candidate = ""
		c.mu.Unlock()
		m.StopAll()
		c.emit("[ERROR] 远程连接超时，已关闭本次隧道")
	}()
	return nil
}
func (c *Controller) observe(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.state.Running {
		return
	}
	if address := ExtractURL(line); address != "" {
		c.candidate = address
		c.state.Phase = "connecting"
		c.state.Message = "邀请链接已分配，正在连接 Cloudflare…"
	}
	lower := strings.ToLower(line)
	if strings.Contains(lower, "registered tunnel connection") {
		c.connected = true
	}
	if strings.Contains(lower, "unregistered tunnel connection") || strings.Contains(lower, "failed to serve tunnel connection") || strings.Contains(lower, "connection terminated") {
		c.connected = false
		c.state.Phase = "reconnecting"
		c.state.URL = ""
		c.state.Message = "远程连接中断，正在重连…"
	}
	if c.connected && c.candidate != "" {
		c.state.Phase = "ready"
		c.state.URL = c.candidate
		c.state.Message = "远程房间已开启，把邀请链接和房间密码发给朋友"
		c.readyOnce.Do(func() { close(c.ready) })
	}
}
func (c *Controller) exited() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Running {
		c.state = State{Phase: "error", Message: "远程连接已退出，请检查网络后重新开启"}
		c.candidate = ""
	}
	if c.readyOnce != nil {
		c.readyOnce.Do(func() { close(c.ready) })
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
