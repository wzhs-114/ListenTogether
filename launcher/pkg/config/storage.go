package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"launcher/pkg/profile"
	"launcher/pkg/secretbox"
)

const (
	netease = iota
	bili
	admin
)

var secretFields = secretbox.Fields{netease: "neteaseCookie", bili: "biliCookie", admin: "adminPassword"}

func (c *AppConfig) secrets() [3]*string {
	return [3]*string{netease: &c.NeteaseCookie, bili: &c.BiliCookie, admin: &c.AdminPassword}
}

func (c *AppConfig) HasLockedCredentials() bool { return c.locked != [3]string{} }
func (c *AppConfig) NeteaseLocked() bool        { return c.locked[netease] != "" }

// WithEdits overlays the desktop form without treating an unavailable field
// as a request to delete it. Bilibili's editor is write-only.
func (c *AppConfig) WithEdits(form AppConfig, replaceBili bool) AppConfig {
	form.locked = c.locked
	if replaceBili {
		form.locked[bili] = ""
	} else {
		form.BiliCookie = c.BiliCookie
	}
	return form
}

// Decode is read-only (including for legacy source directories). When a
// credential cannot be opened it returns all other settings and ErrUnseal.
func Decode(data []byte) (*AppConfig, error) {
	cfg := Defaults()
	if json.Unmarshal(data, &cfg) != nil || cfg == nil {
		return nil, errors.New("配置文件损坏，请从 launcher_config.json.bak 恢复")
	}
	// Only migrate the old shipped placeholders. Leave blank and custom
	// room labels alone, including when just one of the two fields was edited.
	for _, label := range []*string{&cfg.AuthorName, &cfg.BackWords} {
		switch strings.ToLower(strings.TrimSpace(*label)) {
		case "thornex", "pluviiter":
			*label = "Vzhs"
		}
	}
	var warning error
	for i, field := range cfg.secrets() {
		stored := *field
		value, err := secretbox.Unseal(stored)
		if err != nil {
			cfg.locked[i], warning = stored, err
		}
		*field = value
	}
	return cfg, warning
}

// ProtectRecord prepares a disk snapshot for import or backup. Unlike a form
// save, this preserves unknown fields and never re-seals existing envelopes.
func ProtectRecord(data []byte) ([]byte, bool, error) { return secretFields.Protect(data, "") }

// Upgrade the existing backup independently: it may hold the only surviving
// previous settings, even when the main file is missing or already encrypted.
func upgradeBackup(path string, current []byte, erase string) error {
	old, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("无法读取配置备份，请检查目录权限")
	}
	safe, changed, err := secretFields.Protect(old, erase)
	if errors.Is(err, secretbox.ErrRecord) {
		if current == nil {
			return errors.New("配置备份损坏，请先移走或恢复 launcher_config.json.bak")
		}
		// A malformed backup may still contain plaintext. Replace it only
		// when we have a valid, protected restore point.
		safe, _, err = secretFields.Protect(current, erase)
		changed = true
	}
	if err != nil {
		return err
	}
	if changed && profile.Replace(path, safe) != nil {
		return errors.New("无法加密配置备份，请检查目录权限")
	}
	return nil
}

func Read(path string) (*AppConfig, error) {
	data, err := os.ReadFile(path)
	var cfg *AppConfig
	switch {
	case err == nil:
		cfg, err = Decode(data)
	case os.IsNotExist(err):
		cfg, err = Defaults(), nil
	default:
		return nil, errors.New("无法读取配置文件")
	}
	if filepath.Ext(path) != ".bak" {
		var restorePoint []byte
		if cfg != nil {
			restorePoint = data
		}
		if backupErr := upgradeBackup(path+".bak", restorePoint, ""); backupErr != nil {
			return cfg, backupErr
		}
	}
	if data == nil || err != nil {
		return cfg, err // Never rewrite a main file with an unreadable credential on load.
	}
	safe, changed, err := ProtectRecord(data)
	if err != nil {
		return cfg, err
	}
	if changed && profile.Replace(path, safe) != nil {
		return cfg, errors.New("无法加密配置，已保留原文件，请检查目录权限")
	}
	return cfg, nil
}

func LoadConfig() *AppConfig {
	cfg, err := Read(GetConfigPath())
	if err != nil && !errors.Is(err, secretbox.ErrUnseal) {
		return Defaults()
	}
	return cfg
}

// Encode only a copy; service configuration and the desktop form stay plaintext
// in memory. Preserve settings from newer versions during recovery and edits.
func (c AppConfig) encode(previous []byte) ([]byte, error) {
	for i, field := range c.secrets() {
		if *field == "" {
			*field = c.locked[i]
			continue
		}
		var err error
		if *field, err = secretbox.Seal(*field); err != nil {
			return nil, err
		}
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil || previous == nil {
		return data, err
	}
	var next, old map[string]json.RawMessage
	if err := json.Unmarshal(previous, &old); err != nil {
		return nil, secretbox.ErrRecord
	}
	if err := json.Unmarshal(data, &next); err != nil {
		return nil, err
	}
	// Discard old known keys, including case variants accepted by Go's
	// decoder, before overlaying the encrypted values on the remaining extras.
	for key := range next {
		for existing := range old {
			if strings.EqualFold(existing, key) {
				delete(old, existing)
			}
		}
	}
	if len(old) == 0 {
		return data, nil
	}
	for key, value := range old {
		next[key] = value
	}
	return json.MarshalIndent(next, "", "  ")
}

func (c *AppConfig) Save() error              { return c.SaveTo(GetConfigPath()) }
func (c *AppConfig) SaveTo(path string) error { return c.saveTo(path, false) }

// SaveWithoutNetease also removes the host credential from the restore point.
func (c *AppConfig) SaveWithoutNetease(path string) error { return c.saveTo(path, true) }

func (c *AppConfig) saveTo(path string, logout bool) error {
	if err := c.Validate(); err != nil {
		return err
	}
	next := *c
	erase := ""
	if logout {
		erase = secretFields[netease]
		next.NeteaseCookie, next.locked[netease] = "", ""
	}
	for i, field := range next.secrets() {
		if *field != "" {
			next.locked[i] = ""
		}
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return errors.New("无法读取原配置，未保存修改")
	}
	var backup []byte
	if old != nil {
		backup, _, err = secretFields.Protect(old, erase)
		if errors.Is(err, secretbox.ErrRecord) {
			return errors.New("原配置损坏，已保留原文件，请先恢复备份")
		}
		if err != nil {
			return err
		}
	}
	data, err := next.encode(old)
	if err != nil {
		return err
	}
	if backup != nil {
		if profile.Replace(path+".bak", backup) != nil {
			return errors.New("无法备份配置，未保存修改")
		}
	} else if err := upgradeBackup(path+".bak", data, erase); err != nil {
		return err
	}
	if err := profile.Replace(path, data); err != nil {
		return errors.New("无法替换配置文件")
	}
	c.locked = next.locked
	return nil
}
