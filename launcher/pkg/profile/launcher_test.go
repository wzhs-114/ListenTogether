package profile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLastLauncher(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUSICPARTY_PROFILE_DIR", dir)
	for _, folder := range []string{"一起听 1", "移动后"} {
		exe := filepath.Join(dir, folder, "ListenTogether.exe")
		if err := RememberLauncher(exe); err != nil || LastLauncher() != exe {
			t.Fatalf("location not refreshed: %v", err)
		}
		if err := RememberLauncher(filepath.Join(dir, "Other.exe")); err != nil || LastLauncher() != exe {
			t.Fatal("unrelated program replaced launcher")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, StateFile)); !os.IsNotExist(err) {
		t.Fatal("recording a location affected credential migration")
	}
	for _, data := range []string{"ListenTogether.exe", filepath.Join(dir, "bad\x00", "ListenTogether.exe"), filepath.Join(dir, "unrelated.exe")} {
		if err := os.WriteFile(filepath.Join(dir, launcherHint), []byte(data), 0600); err != nil || LastLauncher() != "" {
			t.Fatal("invalid path was accepted")
		}
	}
}
