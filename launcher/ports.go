package main

import (
	"context"
	"errors"
	"fmt"
	"launcher/pkg/config"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type portService int

const (
	roomPort portService = iota
	neteasePort
)

func (s portService) recovery(port string) string {
	field, example, next := "服务端口", "8081", "，再点主界面的「启动本机听歌房」"
	if s == neteasePort {
		field, example, next = "网易云接口端口", "3001", "后重试"
		if port == example {
			example = "3002"
		}
	} else if port == example {
		example = "18080"
	}
	return fmt.Sprintf("点击右上角「高级设置」，修改「%s」（例如 %s），点击弹窗底部的「保存配置」%s。", field, example, next)
}

type systemProcess struct {
	pid   uint32
	name  string // snapshot name can be available even when the image path is not
	image string
}

type portListener struct {
	systemProcess
	addresses   []netip.Addr
	parent      uint32
	parentAlive bool
	usesRoomJar bool                        // bundled JRE alone is not proof of which Java program is running
	stopTree    func(context.Context) error // bound to a pinned process handle
}

func (p systemProcess) label() string {
	name := p.name
	if p.image != "" {
		name = filepath.Base(p.image)
	}
	if name == "" {
		name = "本机其他程序"
	}
	return fmt.Sprintf("%s (PID %d)", name, p.pid)
}

type portSnapshot struct {
	listeners   []portListener // sorted, one per PID across both TCP tables
	launchers   []systemProcess
	inventoryOK bool // complete Toolhelp inventory, including every launcher's image
	release     func()
}

func (s portSnapshot) close() {
	if s.release != nil {
		s.release()
	}
}

type portGuard struct {
	bind    func(string, string) error
	inspect func(uint16) (portSnapshot, error)
	owned   func(uint32) bool
	home    string
	report  func(string)
}

func bindPort(host, port string) error {
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	return l.Close()
}

func (a *App) checkServicePort(s portService, host, port string) error {
	g := portGuard{
		bind: bindPort, inspect: inspectPort, home: config.GetBaseDir(),
		owned: func(pid uint32) bool { return a.manager != nil && a.manager.OwnsPID(pid) },
		report: func(message string) {
			a.recordLifecycle(message)
			a.logToTerminal("[SYSTEM] " + message)
		},
	}
	return g.check(s, host, port)
}

func regularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

const launcherExecutable = "ListenTogether.exe"
const legacyLauncherExecutable = "MusicParty.exe"

func isLauncherExecutable(name string) bool {
	return strings.EqualFold(name, launcherExecutable) || strings.EqualFold(name, legacyLauncherExecutable)
}

func bundleFor(image string) (root string, service portService) {
	if !filepath.IsAbs(image) {
		return "", 0
	}
	dir := filepath.Dir(image)
	switch strings.ToLower(filepath.Base(image)) {
	case "java.exe":
		root = filepath.Dir(filepath.Dir(filepath.Dir(dir)))
		if strings.EqualFold(image, filepath.Join(root, "bin", "jre", "bin", "java.exe")) && regularFile(filepath.Join(root, "bin", "server.jar")) {
			return root, roomPort
		}
	case "netease-api.exe":
		root = filepath.Dir(dir)
		if strings.EqualFold(image, filepath.Join(root, "bin", "netease-api.exe")) &&
			(regularFile(filepath.Join(root, launcherExecutable)) || regularFile(filepath.Join(root, legacyLauncherExecutable)) || regularFile(filepath.Join(dir, "server.jar"))) {
			return root, neteasePort
		}
	}
	return "", 0
}

// Equal strings are sufficient for protection, not for declaring two folders
// different. A junction or short path can refer to the same installation.
func compareDirs(a, b string) (same, known bool) {
	if a == "" || b == "" {
		return false, false
	}
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true, true
	}
	ai, ae := os.Stat(a)
	bi, be := os.Stat(b)
	if ae != nil || be != nil {
		return false, false
	}
	return os.SameFile(ai, bi), true
}

func overlapsBind(host netip.Addr, addrs []netip.Addr) bool {
	for _, addr := range addrs {
		// A wildcard tcp bind can be dual-stack. An IPv4-only listener
		// cannot conflict with a specific IPv6 address (or vice versa).
		if host.IsUnspecified() || addr == host || (addr.IsUnspecified() && (addr.Is6() || host.Is4())) {
			return true
		}
	}
	return false
}

// Decide on the WHOLE listener set before exposing any destructive action.
func (g portGuard) classify(s portService, host netip.Addr, v portSnapshot) (description string, orphan bool) {
	orphan = len(v.listeners) != 0 && v.inventoryOK
	var labels []string
	var otherInstance, currentInstance, matchingAddress bool
	for _, p := range v.listeners {
		root, kind := bundleFor(p.image)
		label := p.label()
		mine := g.owned(p.pid)
		sameHome, homeKnown := compareDirs(root, g.home)
		live := mine || sameHome
		current := live
		if mine || sameHome {
			label += fmt.Sprintf("（当前启动器目录 %s，启动器 PID %d）", filepath.Base(g.home), os.Getpid())
		}
		for _, l := range v.launchers {
			same, known := false, true
			if root != "" {
				if l.image == "" {
					known = false
				} else {
					same, known = compareDirs(root, filepath.Dir(l.image))
				}
			}
			if !known {
				orphan = false
			}
			if l.image != "" && (same || p.pid == l.pid || (p.parentAlive && p.parent == l.pid)) {
				if !live {
					label += fmt.Sprintf("（目录 %s，启动器 PID %d）", filepath.Base(filepath.Dir(l.image)), l.pid)
				}
				current = current || l.pid == uint32(os.Getpid())
				live = true
			}
		}
		overlap := overlapsBind(host, p.addresses)
		if overlap {
			matchingAddress = true
			currentInstance = currentInstance || current
			otherInstance = otherInstance || (live && !current)
		} else {
			label += "（同端口的其他地址）"
		}
		if live || !homeKnown || root == "" || kind != s || (s == roomPort && !p.usesRoomJar) ||
			p.pid == uint32(os.Getpid()) || p.parentAlive || p.stopTree == nil || !overlap {
			orphan = false
		}
		labels = append(labels, label)
	}
	owners := strings.Join(labels, "、")
	if otherInstance {
		return "另一个 ListenTogether 实例正在运行。监听进程：" + owners + "。请先退出对应的启动器窗口；要保留它，请改用不同端口。", false
	}
	if currentInstance {
		return "监听进程：" + owners + "。当前 ListenTogether 实例仍在运行，请先停止相应服务或改用不同端口。", false
	}
	if len(labels) != 0 {
		if !matchingAddress {
			return "仅在其他地址发现监听进程：" + owners + "；无法确认是谁阻止了本次绑定。", false
		}
		return "此端口正被 " + owners + " 占用。", orphan
	}
	return "", false
}

func sameListeners(a, b portSnapshot) bool {
	if len(a.listeners) != len(b.listeners) {
		return false
	}
	for i, p := range a.listeners {
		if p.pid != b.listeners[i].pid {
			return false
		}
	}
	return true
}

func (g portGuard) check(s portService, host, port string) error {
	bindErr := g.bind(host, port)
	if bindErr == nil {
		return nil // no system inventory on the normal startup path
	}
	title := "听歌服务无法启动"
	if s == neteasePort {
		title = "网易云服务（netease-api.exe）无法启动"
	}
	problem := func(detail string) error {
		return fmt.Errorf("%s，端口 %s 无法使用。%s\n%s", title, port, detail, s.recovery(port))
	}
	inUse, denied := portBindErrors(bindErr)
	n, parseErr := strconv.ParseUint(port, 10, 16)
	addr, addrErr := netip.ParseAddr(host)
	if (!inUse && !denied) || parseErr != nil || addrErr != nil {
		// An invalid/non-local bind address isn't a reason to kill a listener.
		return problem(fmt.Sprintf("无法监听 %s：%v。", host, bindErr))
	}
	describe := func(v portSnapshot, err error) (string, bool) {
		msg, orphan := g.classify(s, addr.Unmap(), v)
		switch {
		case msg != "":
			return msg, orphan && err == nil
		case denied && err == nil:
			return "未发现监听进程。Windows 拒绝绑定，该端口可能位于系统保留端口段（如 Hyper-V / WinNAT）。", false
		case denied:
			return "系统拒绝绑定，无法确认监听进程。", false
		default:
			return "端口已被占用，未能确认监听进程。", false
		}
	}
	first, err := g.inspect(uint16(n))
	defer first.close()
	msg, orphan := describe(first, err)
	if !orphan {
		return problem(msg)
	}
	if bindErr = g.bind(host, port); bindErr == nil {
		return nil // the original conflict is gone; do not terminate anyone
	}
	inUse, denied = portBindErrors(bindErr)
	if !inUse && !denied {
		return problem(fmt.Sprintf("无法监听 %s：%v。", host, bindErr))
	}
	// Keep the first handles pinned across a second complete snapshot. Never
	// chase a replacement PID or kill half of a mixed/partially visible set.
	fresh, err := g.inspect(uint16(n))
	defer fresh.close()
	msg, orphan = describe(fresh, err)
	if !orphan || !sameListeners(first, fresh) {
		if g.bind(host, port) == nil {
			return nil
		}
		return problem(msg)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	var stopped []string
	for _, p := range fresh.listeners {
		if err := p.stopTree(ctx); err != nil {
			if len(stopped) != 0 {
				g.report(fmt.Sprintf("已请求清理残留的后台服务进程 %s（端口 %s）", strings.Join(stopped, "、"), port))
			}
			if g.bind(host, port) == nil {
				return nil // e.g. the last owner exited while taskkill was starting
			}
			return problem("未能清理残留的后台服务进程 " + p.label() + "。" + msg)
		}
		stopped = append(stopped, p.label())
	}
	for deadline := time.Now().Add(1500 * time.Millisecond); ; {
		if bindErr = g.bind(host, port); bindErr == nil {
			g.report(fmt.Sprintf("已自动清理残留的后台服务进程 %s（端口 %s）", strings.Join(stopped, "、"), port))
			return nil
		}
		if !time.Now().Before(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A different application may have acquired the released port. Only
	// diagnose this time: a second cleanup needs a new explicit startup.
	g.report(fmt.Sprintf("已请求清理残留的后台服务进程 %s，但端口 %s 仍无法使用", strings.Join(stopped, "、"), port))
	inUse, denied = portBindErrors(bindErr)
	if !inUse && !denied {
		return problem(fmt.Sprintf("清理后仍无法监听 %s：%v。", host, bindErr))
	}
	last, err := g.inspect(uint16(n))
	defer last.close()
	msg, _ = describe(last, err)
	return problem("清理后仍无法绑定。" + msg)
}

var errNoTCPTable = errors.New("native TCP owner table unavailable")
