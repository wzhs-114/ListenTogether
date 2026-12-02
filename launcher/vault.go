package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"launcher/pkg/config"
	"launcher/pkg/gateway"
	"launcher/pkg/personal"
	"launcher/pkg/profile"
)

// Only these fields cross the Wails boundary; saved does not mean verified online.
type VaultStatus struct {
	Shared             bool   `json:"shared"`
	VaultDir           string `json:"vaultDir"`
	AutoImportedFrom   string `json:"autoImportedFrom"`
	HasPersonalAccount bool   `json:"hasPersonalAccount"`
	PreferredNickname  string `json:"preferredNickname"`
}

type VaultImportResult struct {
	ConfigImported  bool   `json:"configImported"`
	Cancelled       bool   `json:"cancelled"`
	Summary         string `json:"summary"`
	RestartRequired bool   `json:"restartRequired"`
}

func (a *App) GetVaultStatus() VaultStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := VaultStatus{Shared: a.sharedProfile, VaultDir: filepath.Dir(a.configPath), AutoImportedFrom: a.autoImportedFrom}
	if data, st := readRecord(a.personalPath); st != nil {
		s.HasPersonalAccount, _ = personal.HasCredential(data)
	}
	if data, st := readRecord(a.nicknamePath); st != nil {
		s.PreferredNickname, _ = gateway.DecodeNickname(data)
	}
	return s
}

// Fail closed on an unreadable or malformed existing identity. In particular
// an empty cookie after logout is not permission to look for another copy.
func unusedVault(dir string) (bool, error) {
	for _, name := range []string{profile.StateFile, profile.Config, profile.Personal, profile.Nickname} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			if name != profile.StateFile {
				// Seal a pre-populated profile too: removing the last identity
				// file later must not make the old package eligible again.
				if err := profile.MarkInitialized(dir); err != nil {
					return false, errors.New("无法保存口令仓初始化记录，请检查目录权限")
				}
			}
			return false, nil
		} else if !os.IsNotExist(err) {
			return false, errors.New("无法检查本机口令仓，请检查目录权限")
		}
	}
	return true, nil
}

func (a *App) migrateOnFirstUse(base string) error {
	if !a.sharedProfile {
		return nil
	}
	dir := filepath.Dir(a.configPath)
	if unused, err := unusedVault(dir); err != nil || !unused {
		return err
	}
	b := discoverLegacy(base, dir)
	if b == nil {
		return nil
	}
	if unused, err := unusedVault(dir); err != nil || !unused {
		return err
	}
	_, err := a.applyLegacyLocked(b, true)
	return err
}

func (a *App) ImportLegacyCredentials() (VaultImportResult, error) {
	// Never hold the application lock across a native dialog.
	a.mu.Lock()
	pick := a.pickLegacyDirectory
	a.mu.Unlock()
	selected, err := pick()
	if err != nil {
		return VaultImportResult{}, errors.New("无法打开旧版文件夹选择窗口")
	}
	if selected == "" {
		return VaultImportResult{Cancelled: true}, nil
	}
	dir := filepath.Clean(selected)
	if !safeDirectory(dir) {
		return VaultImportResult{}, errors.New("请选择实际的旧版文件夹，不要选择链接或联接目录")
	}
	if strings.EqualFold(filepath.Base(dir), "bin") {
		dir = filepath.Dir(dir)
	}
	if profile.SamePath(dir, filepath.Dir(a.configPath)) {
		return VaultImportResult{}, errors.New("所选目录就是当前口令仓，请选择旧版解压目录")
	}
	b := readLegacy(dir)
	if b == nil {
		return VaultImportResult{}, errors.New("未找到可读取的房主配置、个人红心账号或常用称呼；请选择旧版解压目录")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.applyLegacyLocked(b, false)
}

func (a *App) openLegacyDirectory() (string, error) {
	if a.ctx == nil {
		return "", errors.New("启动器窗口尚未就绪")
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "选择旧版 MusicParty 解压文件夹"})
}

func (a *App) applyLegacyLocked(b *legacyBundle, auto bool) (VaultImportResult, error) {
	dir := filepath.Dir(a.configPath)
	changes := make(map[string][]byte)
	var labels []string
	for i, name := range recordNames {
		if data, ok := b.files[name]; ok {
			changes[name] = data
			labels = append(labels, [...]string{"房主配置", "个人红心账号记录", "常用称呼", "房间端口记录"}[i])
		}
	}
	if b.cfg != nil && !auto {
		// Only back up this vault's valid previous config, never the source .bak.
		if old, st := readRecord(a.configPath); st != nil {
			if _, err := config.Decode(old); err == nil {
				changes[profile.Config+".bak"] = old
			}
		}
	}
	if b.ports != nil {
		if st, err := os.Lstat(a.portsPath); err == nil {
			if !st.Mode().IsRegular() || !ordinary(st) {
				return VaultImportResult{}, errors.New("本机端口记录不是普通文件，未导入")
			}
			book, err := gateway.OpenPortBook(a.portsPath)
			if err != nil {
				return VaultImportResult{}, errors.New("本机端口记录损坏，请先恢复原文件；未导入")
			}
			changes[profile.Ports], err = gateway.MergePorts(book.Snapshot(), b.ports)
			if err != nil {
				return VaultImportResult{}, err
			}
		} else if !os.IsNotExist(err) {
			return VaultImportResult{}, errors.New("无法读取本机端口记录；未导入")
		}
	}
	source := filepath.Base(b.dir)
	if a.sharedProfile {
		state := profile.State{Initialized: true}
		_, err := os.Lstat(filepath.Join(dir, profile.StateFile))
		if auto || os.IsNotExist(err) {
			if auto {
				state.AutoImportedFrom = source
				state.ImportedAt = time.Now().UTC().Format(time.RFC3339)
			}
			changes[profile.StateFile], _ = json.Marshal(state)
		} else if err != nil {
			return VaultImportResult{}, errors.New("无法读取本机口令仓初始化记录")
		}
	}
	running := a.manager != nil && a.manager.GetStatuses()["JAVA_SERVER"]
	commit := func() error {
		if err := replaceVaultFiles(dir, changes); err != nil {
			return err
		}
		if b.cfg != nil {
			a.qrKey = ""
			a.qrGen++
			a.cancelBiliLoginLocked()
			a.biliLogin = nil
			// With no room to protect, a provider bound to an old port can
			// be reacquired on demand. Never stop the running Java room.
			if !running && a.apiReady && a.apiPort != "" && a.apiPort != b.cfg.NeteaseAPIPort {
				a.manager.StopProcess("NETEASE_API")
				a.apiReady = false
			}
			a.cfg = b.cfg
			a.configErr = nil
			a.setSecrets()
			a.setPlaybackCookie(b.cfg.NeteaseCookie)
		}
		if changes[profile.Ports] != nil {
			a.portBook = nil
		}
		return nil
	}
	// In-flight writes by an open player must finish before disk and its
	// in-memory stores switch together. No gateway, room or window is closed.
	if s := a.personalAccount; s != nil && changes[profile.Personal] != nil {
		next := commit
		commit = func() error { return s.ImportRecord(changes[profile.Personal], next) }
	}
	if s := a.nicknameStore; s != nil && changes[profile.Nickname] != nil {
		next := commit
		commit = func() error { return s.ImportRecord(changes[profile.Nickname], next) }
	}
	if err := commit(); err != nil {
		return VaultImportResult{}, err
	}
	if auto {
		a.autoImportedFrom = source
	} else {
		a.autoImportedFrom = ""
	}
	result := VaultImportResult{ConfigImported: b.cfg != nil, Summary: fmt.Sprintf("已从「%s」导入%s。", source, strings.Join(labels, "、")), RestartRequired: running}
	if running {
		result.Summary += "当前房间仍在运行，点击「应用并重启」后生效。"
	}
	return result, nil
}

// Stage every validated file privately on the destination volume. Each rename
// replaces a whole file. On failure restore any earlier replacements, so a
// partially imported identity is never reported as initialized.
func replaceVaultFiles(dir string, changes map[string][]byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建本机口令仓")
	}
	stage, err := os.MkdirTemp(dir, ".musicparty-import-*")
	if err != nil {
		return errors.New("无法暂存导入文件，请检查口令仓权限")
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	var names []string
	previous := map[string]bool{}
	for _, name := range []string{profile.Config + ".bak", profile.Config, profile.Personal, profile.Nickname, profile.Ports, profile.StateFile} {
		data, ok := changes[name]
		if !ok {
			continue
		}
		names = append(names, name)
		path := filepath.Join(dir, name)
		if st, err := os.Lstat(path); err == nil {
			if !st.Mode().IsRegular() || !ordinary(st) {
				return fmt.Errorf("口令仓中的 %s 不是普通文件，未导入", name)
			}
			old, err := os.ReadFile(path)
			if err != nil || os.WriteFile(filepath.Join(stage, name+".previous"), old, 0600) != nil {
				return errors.New("无法保存导入前的口令仓，未导入")
			}
			previous[name] = true
		} else if !os.IsNotExist(err) {
			return errors.New("无法检查原有口令仓，未导入")
		}
		if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
			return errors.New("无法暂存导入文件，未更改口令仓")
		}
	}
	for i, name := range names {
		if err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name)); err != nil {
			for j := i - 1; j >= 0; j-- {
				old := names[j]
				path := filepath.Join(dir, old)
				if previous[old] {
					err = os.Rename(filepath.Join(stage, old+".previous"), path)
				} else {
					err = os.Remove(path)
				}
				if err != nil {
					cleanup = false
				}
			}
			if !cleanup {
				return fmt.Errorf("导入中断，未能完全恢复；请退出启动器并从 %s 恢复原文件", stage)
			}
			return errors.New("无法替换口令仓文件，未导入；请检查目录权限或文件占用")
		}
	}
	return nil
}
