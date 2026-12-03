// Package profile owns user-level storage, not the executable's runtime directory.
package profile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	Config    = "launcher_config.json"
	Personal  = "personal_account.json"
	Nickname  = "player_nickname.json"
	Ports     = "localweb_ports.json"
	StateFile = "vault_state.json"
)

type State struct {
	Initialized      bool   `json:"initialized"`
	AutoImportedFrom string `json:"autoImportedFrom,omitempty"`
	ImportedAt       string `json:"importedAt,omitempty"`
}

func Isolated() bool {
	return BiliLoginQA || testing.Testing() || os.Getenv("MUSICPARTY_RUNTIME_SMOKE") == "1"
}

func SharedDir() string {
	if dir := os.Getenv("MUSICPARTY_PROFILE_DIR"); dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			return abs
		}
		return filepath.Clean(dir)
	}
	if Isolated() {
		return ""
	}
	return userProfileDir()
}

func userProfileDir() string {
	return profileDir("ListenTogether", ".listentogether")
}

// PreviousSharedDir is only a migration source for the default live profile.
func PreviousSharedDir() string {
	if Isolated() || os.Getenv("MUSICPARTY_PROFILE_DIR") != "" {
		return ""
	}
	return profileDir("MusicParty", ".musicparty")
}

func profileDir(name, homeName string) string {
	if dir := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && dir != "" {
		return filepath.Join(dir, name, "profile")
	}
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, name, "profile")
	}
	if dir, err := os.UserHomeDir(); err == nil {
		return filepath.Join(dir, homeName, "profile")
	}
	return ""
}

func SamePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Replace writes one of the four live records. All writers, including the web
// player's first personal login/nickname, establish the same no-reimport marker.
// Explicit paths outside the shared profile keep their original local behavior.
func Replace(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if shared := SharedDir(); shared != "" && SamePath(shared, dir) {
		if err := MarkInitialized(dir); err != nil {
			return err
		}
	}
	return os.Rename(tmp, path)
}

// Any existing marker is a tombstone, even if damaged. Never overwrite its
// provenance on an ordinary save, or read old credentials to "repair" it.
func MarkInitialized(dir string) error {
	path := filepath.Join(dir, StateFile)
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("口令仓初始化记录不可写")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	data, _ := json.Marshal(State{Initialized: true})
	tmp, err := os.CreateTemp(dir, ".vault-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
