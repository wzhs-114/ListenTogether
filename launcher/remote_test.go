package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "tunnel" {
		fmt.Println("https://synthetic-app-test.trycloudflare.com")
		fmt.Println("Registered tunnel connection")
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func TestRemoteRoomIsOffByDefaultAndNeedsReadyPlayer(t *testing.T) {
	a := NewApp()
	defer a.StopServices()
	if a.GetRemoteRoomState().Running {
		t.Fatal("remote access enabled by default")
	}
	if err := a.StartRemoteRoom(); err == nil {
		t.Fatal("remote room started without player")
	}
}
func TestServiceStopAndBackendFailureCloseRemoteRoom(t *testing.T) {
	for _, action := range []string{"stop", "backend-gone"} {
		t.Run(action, func(t *testing.T) {
			a := NewApp()
			defer a.StopServices()
			exe, _ := os.Executable()
			dir := t.TempDir()
			os.Mkdir(filepath.Join(dir, "bin"), 0700)
			if err := a.remote.Start(exe, "http://127.0.0.1:8080", dir); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(8 * time.Second)
			for a.remote.State().Phase != "ready" && time.Now().Before(deadline) {
				time.Sleep(15 * time.Millisecond)
			}
			if a.remote.State().Phase != "ready" {
				t.Fatal("helper tunnel not ready")
			}
			if action == "stop" {
				a.StopServices()
			} else {
				a.GetRemoteRoomState()
			}
			s := a.GetRemoteRoomState()
			if s.Running || s.URL != "" {
				t.Fatalf("remote link survived %s", action)
			}
		})
	}
}
