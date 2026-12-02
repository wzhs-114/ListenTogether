package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise both real startup paths without a bundle, fixed ports or a network login.
func TestOccupiedPortIdentifiesListenerAndCurrentControls(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	a := localTestApp(t)
	defer a.StopServices()
	close(a.assetsReady)
	port := portString(l)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantOwner := fmt.Sprintf("%s (PID %d)", filepath.Base(exe), os.Getpid())
	a.cfg.ServerIP, a.cfg.AdminPassword = "127.0.0.1", "synthetic"
	for _, api := range []bool{false, true} {
		field, last := "服务端口", "「启动本机听歌房」"
		if api {
			a.cfg.NeteaseAPIPort, a.cfg.ServerPort = port, "1"
			_, err = a.BeginNeteaseLogin()
			field, last = "网易云接口端口", "netease-api.exe"
		} else {
			a.cfg.ServerPort, a.cfg.NeteaseAPIPort = port, "1"
			err = a.StartServices()
		}
		for _, want := range []string{wantOwner, port, "右上角「高级设置」", "「" + field + "」", "「保存配置」", last} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("missing %s in %v", want, err)
			}
		}
	}
}

func BenchmarkOccupiedRoomPort(b *testing.B) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	a := newLauncherShell()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if a.checkServicePort(roomPort, "127.0.0.1", port) == nil {
			b.Fatal("occupied port allowed")
		}
	}
}
