package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

type guardFixture struct {
	portGuard
	view                portSnapshot
	root                string
	stops, scans, binds int
	logs                []string
}

func legacyPort(t *testing.T, kind portService) *guardFixture {
	t.Helper()
	return bundledPort(t, kind, legacyLauncherExecutable)
}

func bundledPort(t *testing.T, kind portService, executable string) *guardFixture {
	t.Helper()
	f := &guardFixture{root: filepath.Join(t.TempDir(), "MusicParty-webui.17-friend-proxy-Windows-x64")}
	bin := filepath.Join(f.root, "bin")
	if err := os.MkdirAll(filepath.Join(bin, "jre", "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	image, marker := filepath.Join(bin, "netease-api.exe"), filepath.Join(f.root, executable)
	if kind == roomPort {
		image, marker = filepath.Join(bin, "jre", "bin", "java.exe"), filepath.Join(bin, "server.jar")
	}
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := portListener{systemProcess: systemProcess{pid: 401, image: image},
		addresses: []netip.Addr{netip.IPv4Unspecified()}, usesRoomJar: kind == roomPort,
		stopTree: func(context.Context) error { f.stops++; return nil },
	}
	f.view = portSnapshot{listeners: []portListener{p}, inventoryOK: true}
	f.portGuard = portGuard{
		bind: func(_, _ string) error {
			f.binds++
			if f.stops == len(f.view.listeners) {
				return nil
			}
			return &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", windows.WSAEADDRINUSE)}
		},
		inspect: func(uint16) (portSnapshot, error) { f.scans++; return f.view, nil },
		owned:   func(uint32) bool { return false }, home: t.TempDir(),
		report: func(msg string) { f.logs = append(f.logs, msg) },
	}
	return f
}

func TestLauncherNamesProtectActiveBundlesAndRecognizeOrphans(t *testing.T) {
	for _, marker := range []string{launcherExecutable, legacyLauncherExecutable} {
		for _, process := range []string{launcherExecutable, legacyLauncherExecutable} {
			t.Run(marker+"/"+process, func(t *testing.T) {
				f := bundledPort(t, neteasePort, marker)
				if !isLauncherExecutable(strings.ToUpper(process)) {
					t.Fatal("launcher is invisible to process inventory")
				}
				f.view.launchers = []systemProcess{{pid: 702, name: process, image: filepath.Join(f.root, process)}}
				if err := f.check(neteasePort, "127.0.0.1", "3000"); err == nil ||
					!strings.Contains(err.Error(), "另一个 ListenTogether 实例正在运行") || f.stops != 0 {
					t.Fatalf("running launcher was not protected: %v, stops=%d", err, f.stops)
				}
				f.view.launchers = nil
				if err := f.check(neteasePort, "127.0.0.1", "3000"); err != nil || f.stops != 1 {
					t.Fatalf("orphan was not recovered: %v, stops=%d", err, f.stops)
				}
			})
		}
	}
}

func TestOrphanRecoveryRechecksAllPIDsAndRebinds(t *testing.T) {
	for _, s := range []portService{roomPort, neteasePort} {
		f := legacyPort(t, s)
		second := f.view.listeners[0]
		second.pid++
		second.addresses = []netip.Addr{netip.IPv6Unspecified()}
		f.view.listeners = append(f.view.listeners, second)
		if err := f.check(s, "0.0.0.0", "8080"); err != nil || f.stops != 2 || f.binds != 3 || f.scans != 2 {
			t.Fatalf("recovery %d: %v, stops=%d binds=%d scans=%d", s, err, f.stops, f.binds, f.scans)
		}
		log := strings.Join(f.logs, " ")
		for _, want := range []string{"已自动清理残留的后台服务进程", "PID 401", "PID 402", "8080"} {
			if !strings.Contains(log, want) {
				t.Errorf("recovery log missing %s: %s", want, log)
			}
		}
	}
}

func TestNeverReapAmbiguousOrActiveListeners(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*guardFixture)
		want   []string
	}{
		{"active launcher", func(f *guardFixture) {
			f.view.launchers = []systemProcess{{pid: 702, image: filepath.Join(f.root, "MusicParty.exe")}}
		}, []string{"另一个 ListenTogether 实例", "MusicParty-webui.17-friend-proxy-Windows-x64", "PID 702", "PID 401", "退出"}},
		{"current installation", func(f *guardFixture) { f.home = f.root }, []string{"当前启动器", "PID 401"}},
		{"managed by this launcher", func(f *guardFixture) { f.owned = func(pid uint32) bool { return pid == 401 } }, []string{"当前启动器"}},
		{"mixed owners", func(f *guardFixture) {
			f.view.listeners = append(f.view.listeners, portListener{systemProcess: systemProcess{pid: 4320, image: filepath.Join(f.home, "nginx.exe")}, addresses: f.view.listeners[0].addresses})
		}, []string{"nginx.exe (PID 4320)", "java.exe (PID 401)"}},
		{"unreadable listener", func(f *guardFixture) { f.view.listeners[0].image = "" }, []string{"本机其他程序 (PID 401)"}},
		{"third party java", func(f *guardFixture) { f.view.listeners[0].image = filepath.Join(f.home, "jre", "bin", "java.exe") }, []string{"java.exe (PID 401)"}},
		{"different Java main", func(f *guardFixture) { f.view.listeners[0].usesRoomJar = false }, []string{"java.exe (PID 401)"}},
		{"unreadable launcher path", func(f *guardFixture) { f.view.launchers = []systemProcess{{pid: 501, name: "MusicParty.exe"}} }, []string{"PID 401"}},
		{"incomplete process snapshot", func(f *guardFixture) { f.view.inventoryOK = false }, []string{"PID 401"}},
		{"incomplete TCP snapshot", func(f *guardFixture) {
			f.inspect = func(uint16) (portSnapshot, error) { return f.view, errors.New("IPv6 unavailable") }
		}, []string{"PID 401"}},
		{"living non-launcher parent", func(f *guardFixture) { f.view.listeners[0].parentAlive = true }, []string{"PID 401"}},
		{"different interface", func(f *guardFixture) { f.view.listeners[0].addresses = []netip.Addr{netip.MustParseAddr("192.0.2.1")} }, []string{"PID 401"}},
		{"read-only inspection", func(f *guardFixture) { f.view.listeners[0].stopTree = nil }, []string{"PID 401"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := legacyPort(t, roomPort)
			tc.change(f)
			err := f.check(roomPort, "127.0.0.1", "8080")
			if err == nil || f.stops != 0 || len(f.logs) != 0 {
				t.Fatalf("unsafe recovery: %v, stopped %d", err, f.stops)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("missing %q: %v", w, err)
				}
			}
		})
	}
}

func TestReclaimRequiresMarkerAndCorrectService(t *testing.T) {
	for _, s := range []portService{roomPort, neteasePort} {
		f := legacyPort(t, s)
		if err := f.check(1-s, "127.0.0.1", "3000"); err == nil || f.stops != 0 {
			t.Fatalf("reaped wrong component: %v", err)
		}
		p := filepath.Join(f.root, "bin", "server.jar")
		if s == neteasePort {
			p = filepath.Join(f.root, "MusicParty.exe")
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := f.check(s, "127.0.0.1", "3000"); err == nil || f.stops != 0 {
			t.Fatalf("reaped without package marker: %v", err)
		}
		if s == neteasePort {
			if err := os.WriteFile(filepath.Join(f.root, "bin", "server.jar"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := f.check(s, "127.0.0.1", "3000"); err != nil || f.stops != 1 {
				t.Fatalf("valid alternate API marker: %v", err)
			}
		}
	}
}

func TestNoCleanupAfterOwnerChanges(t *testing.T) {
	for _, replacement := range []string{"pid", "launcher"} {
		f := legacyPort(t, roomPort)
		f.inspect = func(uint16) (portSnapshot, error) {
			f.scans++
			v := f.view
			v.listeners = append([]portListener(nil), v.listeners...)
			if f.scans == 2 {
				if replacement == "pid" {
					v.listeners[0].pid++
				} else {
					v.launchers = []systemProcess{{pid: 513, image: filepath.Join(f.root, "MusicParty.exe")}}
				}
			}
			return v, nil
		}
		if err := f.check(roomPort, "127.0.0.1", "8080"); err == nil || f.stops != 0 || f.scans != 2 {
			t.Fatalf("%s: %v (stops %d, scans %d)", replacement, err, f.stops, f.scans)
		}
	}
}

func TestPortFreedDuringInspectionNeedsNoReap(t *testing.T) {
	f := legacyPort(t, roomPort)
	f.bind = func(string, string) error {
		if f.scans == 0 {
			return windows.WSAEADDRINUSE
		}
		return nil
	}
	if err := f.check(roomPort, "127.0.0.1", "8080"); err != nil || f.stops != 0 || len(f.logs) != 0 {
		t.Fatalf("conflict disappeared: %v, stops=%d", err, f.stops)
	}
}

func TestRecoveryWaitsForReleaseAndDoesNotChaseANewOwner(t *testing.T) {
	for _, released := range []bool{true, false} {
		f := legacyPort(t, roomPort)
		f.bind = func(string, string) error {
			f.binds++
			if released && f.binds >= 4 {
				return nil
			}
			return windows.WSAEADDRINUSE
		}
		f.inspect = func(uint16) (portSnapshot, error) {
			if f.stops == 0 {
				return f.view, nil
			}
			newOwner := portListener{systemProcess: systemProcess{pid: 889, name: "new.exe"}, addresses: f.view.listeners[0].addresses}
			return portSnapshot{listeners: []portListener{newOwner}, inventoryOK: true}, nil
		}
		err := f.check(roomPort, "127.0.0.1", "8080")
		if (err == nil) != released || f.stops != 1 {
			t.Fatalf("released=%t, err=%v, stops=%d", released, err, f.stops)
		}
		if !released && !strings.Contains(err.Error(), "new.exe (PID 889)") {
			t.Fatalf("timeout did not identify replacement listener: %v", err)
		}
	}
}

func TestFailedReapDoesNotApproveStartup(t *testing.T) {
	f := legacyPort(t, neteasePort)
	f.view.listeners[0].stopTree = func(context.Context) error { return windows.ERROR_ACCESS_DENIED }
	if err := f.check(neteasePort, "127.0.0.1", "3000"); err == nil || !strings.Contains(err.Error(), "未能清理") || len(f.logs) != 0 {
		t.Fatalf("failed termination reported as success: %v, %v", err, f.logs)
	}
}

func TestWindowsDeniedBindReportsReservationOnlyForEmptyTables(t *testing.T) {
	f := legacyPort(t, neteasePort)
	f.bind = func(string, string) error { return &net.OpError{Err: os.NewSyscallError("bind", windows.WSAEACCES)} }
	f.view.listeners[0].systemProcess = systemProcess{pid: 8812, name: "clash-verge.exe"}
	if err := f.check(neteasePort, "127.0.0.1", "3000"); err == nil || !strings.Contains(err.Error(), "clash-verge.exe (PID 8812)") || strings.Contains(err.Error(), "保留端口") {
		t.Fatalf("visible owner ignored: %v", err)
	}
	f.view.listeners = nil
	err := f.check(neteasePort, "127.0.0.1", "3000")
	for _, want := range []string{"Windows", "保留端口段", "Hyper-V / WinNAT", "「高级设置」", "「网易云接口端口」", "3001", "「保存配置」"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %s: %v", want, err)
		}
	}
	f.inspect = func(uint16) (portSnapshot, error) { return f.view, errors.New("unavailable") }
	if err := f.check(neteasePort, "127.0.0.1", "3000"); err == nil || strings.Contains(err.Error(), "保留端口") || f.stops != 0 {
		t.Fatalf("reservation guessed from unreadable tables: %v", err)
	}
}

func TestNonLocalBindDoesNotTouchListeners(t *testing.T) {
	f := legacyPort(t, roomPort)
	f.bind = func(string, string) error { return windows.WSAEADDRNOTAVAIL }
	if err := f.check(roomPort, "192.0.2.1", "8080"); err == nil || f.scans != 0 || f.stops != 0 {
		t.Fatal("unrelated binding failure inspected as a conflict", err)
	}
}

func TestNativeTCPTableIncludesIPv6Listener(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		if errors.Is(err, windows.WSAEAFNOSUPPORT) || errors.Is(err, windows.WSAEADDRNOTAVAIL) {
			t.Skipf("IPv6 loopback unavailable: %v", err)
		}
		t.Fatal(err)
	}
	defer l.Close()
	v, err := inspectPort(uint16(l.Addr().(*net.TCPAddr).Port))
	defer v.close()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.listeners {
		if p.pid == uint32(os.Getpid()) && strings.Contains(p.label(), fmt.Sprintf("(PID %d)", os.Getpid())) {
			for _, addr := range p.addresses {
				if addr == netip.IPv6Loopback() {
					return
				}
			}
		}
	}
	t.Fatal("missing native IPv6 loopback owner", v.listeners)
}
