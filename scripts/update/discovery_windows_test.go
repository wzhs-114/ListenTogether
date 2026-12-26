//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"launcher/pkg/profile"
)

func TestUpdateDiscovery(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MUSICPARTY_PROFILE_DIR", filepath.Join(root, "profile"))
	fixture := func(dir string, jar bool) string {
		t.Helper()
		base := filepath.Join(root, dir)
		if err := os.MkdirAll(filepath.Join(base, "bin"), 0700); err != nil {
			t.Fatal(err)
		}
		image := filepath.Join(base, launcherName)
		if err := os.WriteFile(image, []byte("release"), 0600); err != nil {
			t.Fatal(err)
		}
		if jar {
			if err := os.WriteFile(filepath.Join(base, "bin", "server.jar"), []byte("backend"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return image
	}
	recent := fixture("放得很深/文件/程序/一起听", true)
	other := fixture("另一份", true)
	loose := fixture("下载", false)
	backup := fixture("ListenTogether-backup-123", true)
	sum, err := fileHash(recent)
	if err != nil {
		t.Fatal(err)
	}
	manifest := release{ExeName: launcherName, ExeSizes: []int64{7}, Bases: map[string]string{sum: "old"}, Runtime: map[string]string{}}
	if err := profile.RememberLauncher(recent); err != nil {
		t.Fatal(err)
	}
	hints := []string{profile.LastLauncher(), recent, loose, backup, other}
	got := findInstalls(hints, []searchRoot{{root, 1}}, manifest)
	if len(got) != 2 || got[0].root != filepath.Dir(recent) || got[1].root != filepath.Dir(other) {
		t.Fatalf("duplicate, backup or stale candidate: %+v", got)
	}
	if err := os.WriteFile(recent, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := findInstalls(hints, nil, manifest); len(got) != 1 || got[0].root != filepath.Dir(other) {
		t.Fatalf("same-size impostor: %+v", got)
	}
	if err := os.Remove(recent); err != nil {
		t.Fatal(err)
	}
	if found := findInstalls([]string{profile.LastLauncher()}, nil, manifest); len(found) != 0 {
		t.Fatal("accepted moved install")
	}
}

func TestUpdateGuideLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(drawItem{}) != 64 || unsafe.Offsetof(drawItem{}.dc) != 32) {
		t.Fatal("DRAWITEMSTRUCT Win64 layout")
	}
	before := guideState{}.page().controls()
	after := guideState{root: "found"}.page().controls()
	for id, old := range before {
		next := after[id]
		if next.x != old.x || next.y != old.y || next.w != old.w || next.h != old.h {
			t.Fatal("control moved on detection")
		}
	}
	if _, ok := before[dialogYes]; ok {
		t.Fatal("update allowed before confirmation")
	}
}
