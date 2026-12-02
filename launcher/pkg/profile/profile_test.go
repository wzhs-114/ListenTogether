package profile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestUserProfileLocation(t *testing.T) {
	if runtime.GOOS != "windows" {
		base, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		if userProfileDir() != filepath.Join(base, "MusicParty", "profile") {
			t.Fatal("wrong user config directory")
		}
		return
	}
	root := t.TempDir()
	local, roaming, home := filepath.Join(root, "Local"), filepath.Join(root, "Roaming"), filepath.Join(root, "home")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", roaming)
	t.Setenv("USERPROFILE", home)
	for i, want := range []string{filepath.Join(local, "MusicParty", "profile"), filepath.Join(roaming, "MusicParty", "profile"), filepath.Join(home, ".musicparty", "profile")} {
		if userProfileDir() != want {
			t.Fatalf("wrong user vault at fallback step %d", i)
		}
		if i == 0 {
			t.Setenv("LOCALAPPDATA", "")
		} else {
			t.Setenv("APPDATA", "")
		}
	}
}
