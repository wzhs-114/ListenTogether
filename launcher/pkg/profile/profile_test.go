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
		if userProfileDir() != filepath.Join(base, "ListenTogether", "profile") ||
			profileDir("MusicParty", ".musicparty") != filepath.Join(base, "MusicParty", "profile") {
			t.Fatal("wrong user config directory")
		}
		return
	}
	root := t.TempDir()
	local, roaming, home := filepath.Join(root, "Local"), filepath.Join(root, "Roaming"), filepath.Join(root, "home")
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("APPDATA", roaming)
	t.Setenv("USERPROFILE", home)
	for i, dirs := range [][2]string{
		{filepath.Join(local, "ListenTogether", "profile"), filepath.Join(local, "MusicParty", "profile")},
		{filepath.Join(roaming, "ListenTogether", "profile"), filepath.Join(roaming, "MusicParty", "profile")},
		{filepath.Join(home, ".listentogether", "profile"), filepath.Join(home, ".musicparty", "profile")},
	} {
		if userProfileDir() != dirs[0] || profileDir("MusicParty", ".musicparty") != dirs[1] {
			t.Fatalf("wrong user vault at fallback step %d", i)
		}
		if i == 0 {
			t.Setenv("LOCALAPPDATA", "")
		} else {
			t.Setenv("APPDATA", "")
		}
	}
}

func TestPreviousSharedDirIsDisabledForTestsAndOverrides(t *testing.T) {
	t.Setenv("MUSICPARTY_PROFILE_DIR", "")
	if dir := PreviousSharedDir(); dir != "" {
		t.Fatalf("isolated test used default source: %s", dir)
	}
	t.Setenv("MUSICPARTY_PROFILE_DIR", t.TempDir())
	if dir := PreviousSharedDir(); dir != "" {
		t.Fatalf("explicit profile used default source: %s", dir)
	}
}
