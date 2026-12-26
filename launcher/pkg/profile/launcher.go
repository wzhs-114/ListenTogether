package profile

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

const launcherHint = "last-launcher.txt"

// This advisory path is separate from credentials. Recording a launch must
// never mark a new vault as initialized or prevent a later account import.
func RememberLauncher(exe string) error {
	dir := SharedDir()
	if dir == "" || !filepath.IsAbs(exe) || !strings.EqualFold(filepath.Base(exe), "ListenTogether.exe") {
		return nil
	}
	if LastLauncher() == exe {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".launcher-location-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(exe)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, launcherHint))
}

// LastLauncher is a hint only. The updater verifies the local volume, file
// type, directory and release hash again before offering it as a destination.
func LastLauncher() string {
	dir := SharedDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, launcherHint)
	const limit = 128 << 10
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	exe := string(raw)
	if err != nil || len(raw) > limit || strings.ContainsAny(exe, "\x00\r\n") ||
		!filepath.IsAbs(exe) || !strings.EqualFold(filepath.Base(exe), "ListenTogether.exe") {
		return ""
	}
	return exe
}
