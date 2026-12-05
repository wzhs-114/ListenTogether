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
	"launcher/pkg/secretbox"
)

// Only these fields cross the Wails boundary; saved does not mean verified online.
type VaultStatus struct {
	Shared             bool   `json:"shared"`
	VaultDir           string `json:"vaultDir"`
	AutoImportedFrom   string `json:"autoImportedFrom"`
	HasPersonalAccount bool   `json:"hasPersonalAccount"`
	PreferredNickname  string `json:"preferredNickname"`
	CredentialWarning  string `json:"credentialWarning"`
}

type VaultImportResult struct {
	ConfigImported  bool   `json:"configImported"`
	Cancelled       bool   `json:"cancelled"`
	Summary         string `json:"summary"`
	RestartRequired bool   `json:"restartRequired"`
}

var vaultFiles = [...]string{profile.StateFile, profile.Config, profile.Personal, profile.Nickname, profile.Ports, profile.Volume, profile.Config + ".bak"}

func (a *App) GetVaultStatus() VaultStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := VaultStatus{Shared: a.sharedProfile, VaultDir: filepath.Dir(a.configPath), AutoImportedFrom: a.autoImportedFrom}
	var warnings []string
	if a.cfg != nil && a.cfg.HasLockedCredentials() {
		warnings = append(warnings, secretbox.ErrUnseal.Error())
	}
	if a.personalUpgradeErr != nil {
		warnings = append(warnings, a.personalUpgradeErr.Error())
	}
	if data, st := readRecord(a.personalPath); st != nil {
		var err error
		s.HasPersonalAccount, err = personal.HasCredential(data)
		if errors.Is(err, secretbox.ErrUnseal) {
			warnings = append(warnings, "本机无法解密个人红心账号凭证，请在播放窗口重新扫码登录")
		}
	}
	s.CredentialWarning = strings.Join(warnings, "；")
	if data, st := readRecord(a.nicknamePath); st != nil {
		s.PreferredNickname, _ = gateway.DecodeNickname(data)
	}
	return s
}

// Fail closed on an unreadable or malformed existing identity. In particular
// an empty cookie after logout is not permission to look for another copy.
func unusedVault(dir string) (bool, error) {
	for _, name := range vaultFiles {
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

func (a *App) migrateOnFirstUse(base, previousProfile string) error {
	if !a.sharedProfile {
		return nil
	}
	dir := filepath.Dir(a.configPath)
	if unused, err := unusedVault(dir); err != nil || !unused {
		return err
	}
	if previousProfile != "" && !profile.SamePath(previousProfile, dir) {
		found, err := migratePreviousVault(dir, previousProfile)
		if found || err != nil {
			return err
		}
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

func migratePreviousVault(dir, previous string) (bool, error) {
	if _, err := os.Lstat(previous); os.IsNotExist(err) {
		return false, nil
	} else if err != nil || !safeDirectory(previous) {
		return false, errors.New("无法读取旧版本机口令仓，请检查目录权限")
	}
	records := make(map[string]os.FileInfo, len(vaultFiles))
	for _, name := range vaultFiles {
		if st, err := os.Lstat(filepath.Join(previous, name)); err == nil {
			records[name] = st
		} else if !os.IsNotExist(err) {
			return false, errors.New("无法检查旧版本机口令仓，请检查目录权限")
		}
	}
	if len(records) == 0 {
		return false, nil
	}

	var readErr error
	read := func(path string) ([]byte, os.FileInfo) {
		original := records[filepath.Base(path)]
		if original == nil || !original.Mode().IsRegular() || !ordinary(original) || original.Size() > maxRecordBytes {
			return nil, nil
		}
		data, st := readRecord(path)
		if st == nil || !os.SameFile(original, st) {
			readErr = errors.New("旧版本机口令仓正在使用或无法读取，请退出旧版后重试")
			return nil, nil
		}
		return data, st
	}
	changes := readVaultRecords(previous, read).files
	var state profile.State
	data, st := read(filepath.Join(previous, profile.StateFile))
	if st != nil && json.Unmarshal(data, &state) == nil && state.Initialized {
		changes[profile.StateFile] = data
	} else {
		// Even a damaged marker on its own must suppress package discovery.
		changes[profile.StateFile], _ = json.Marshal(profile.State{Initialized: true})
	}
	backupName := profile.Config + ".bak"
	if data, st := read(filepath.Join(previous, backupName)); st != nil {
		if _, err := config.Decode(data); err == nil || errors.Is(err, secretbox.ErrUnseal) {
			changes[backupName] = data // Keep it as a restore point only.
		}
	}
	if readErr != nil {
		return true, readErr
	}
	if unused, err := unusedVault(dir); err != nil || !unused {
		return true, err
	}
	return true, publishPreviousVault(dir, changes)
}

func publishPreviousVault(dir string, changes map[string][]byte) error {
	var emptyDirExists bool
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || !ordinary(info) {
			return errors.New("本机口令仓不是普通目录，未导入")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return errors.New("无法检查本机口令仓，请检查目录权限")
		}
		if len(entries) != 0 {
			// Preserve unrelated files using the same rollback-protected
			// writer as manual imports.
			if unused, err := unusedVault(dir); err != nil || !unused {
				return err
			}
			return replaceVaultFiles(dir, changes)
		}
		emptyDirExists = true
	} else if !os.IsNotExist(err) {
		return errors.New("无法检查本机口令仓，请检查目录权限")
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return errors.New("无法创建本机口令仓")
	}
	stage, err := os.MkdirTemp(parent, ".listentogether-import-*")
	if err != nil {
		return errors.New("无法暂存导入文件，请检查口令仓权限")
	}
	defer os.RemoveAll(stage)
	for name, data := range changes {
		if err := stageVaultRecord(filepath.Join(stage, name), name, data); err != nil {
			return err
		}
	}
	if emptyDirExists {
		if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
			return errors.New("无法更新空口令仓，请检查目录权限或文件占用")
		}
	}
	// Publish the new directory and its tombstone in a single rename.
	if err := os.Rename(stage, dir); err != nil {
		return errors.New("无法迁入旧版本机口令仓，请检查目录权限或文件占用")
	}
	return nil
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
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "选择旧版解压文件夹"})
}

func (a *App) applyLegacyLocked(b *legacyBundle, auto bool) (VaultImportResult, error) {
	dir := filepath.Dir(a.configPath)
	// An empty vault can retain foreign settings for recovery. A manual
	// import must never replace a working account with an unreadable one;
	// independent readable records remain eligible as in earlier versions.
	var skipped []string
	if !auto {
		if b.cfg != nil && b.cfg.HasLockedCredentials() {
			skipped = append(skipped, "房主配置")
			b.cfg = nil
			delete(b.files, profile.Config)
		}
		if b.personalLocked {
			skipped = append(skipped, "个人红心账号")
			delete(b.files, profile.Personal)
		}
		if b.cfg == nil && b.files[profile.Personal] == nil && b.files[profile.Nickname] == nil && b.files[profile.Volume] == nil {
			return VaultImportResult{}, secretbox.ErrUnseal
		}
	}
	changes := make(map[string][]byte)
	var labels []string
	for i, name := range recordNames {
		if data, ok := b.files[name]; ok {
			changes[name] = data
			labels = append(labels, [...]string{"房主配置", "个人红心账号记录", "常用称呼", "房间端口记录", "播放音量"}[i])
		}
	}
	if b.cfg != nil && !auto {
		// Only back up this vault's valid previous config, never the source .bak.
		if old, st := readRecord(a.configPath); st != nil {
			if _, err := config.Decode(old); err == nil || errors.Is(err, secretbox.ErrUnseal) {
				changes[profile.Config+".bak"] = old
			}
		}
		if name := profile.Config + ".bak"; changes[name] == nil {
			// A damaged/missing main file can have an independent restore
			// point. Upgrade that in place rather than importing a source .bak.
			if backup, st := readRecord(a.configPath + ".bak"); st != nil {
				safe, changed, err := config.ProtectRecord(backup)
				switch {
				case errors.Is(err, secretbox.ErrRecord):
					changes[name] = b.files[profile.Config]
				case err != nil:
					return VaultImportResult{}, err
				case changed:
					changes[name] = safe
				}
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
		if changes[profile.Personal] != nil {
			a.personalUpgradeErr = nil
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
	if s := a.volumeStore; s != nil && changes[profile.Volume] != nil {
		next := commit
		commit = func() error { return s.ImportRecord(changes[profile.Volume], next) }
	}
	if err := commit(); err != nil {
		return VaultImportResult{}, err
	}
	if auto {
		a.autoImportedFrom = source
	} else {
		a.autoImportedFrom = ""
	}
	result := VaultImportResult{ConfigImported: b.cfg != nil, Summary: fmt.Sprintf("已从旧版文件夹导入%s。", strings.Join(labels, "、")), RestartRequired: running}
	if len(skipped) > 0 {
		result.Summary += "已跳过本机无法解密的" + strings.Join(skipped, "、") + "，对应的本机记录未更改。"
	}
	if running {
		result.Summary += "当前房间仍在运行，点击「应用并重启」后生效。"
	}
	return result, nil
}

// This is the only import staging writer, including rollback snapshots.
// A legacy source is never copied as plaintext even temporarily.
func stageVaultRecord(path, name string, data []byte) error {
	var err error
	switch name {
	case profile.Config, profile.Config + ".bak":
		data, _, err = config.ProtectRecord(data)
	case profile.Personal:
		data, _, err = personal.ProtectRecord(data)
	}
	if err != nil {
		return fmt.Errorf("无法安全暂存 %s：%w", name, err)
	}
	return os.WriteFile(path, data, 0600)
}

// Stage every validated file privately on the destination volume. Each rename
// replaces a whole file. On failure restore any earlier replacements, so a
// partially imported identity is never reported as initialized.
func replaceVaultFiles(dir string, changes map[string][]byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建本机口令仓")
	}
	stage, err := os.MkdirTemp(dir, ".listentogether-import-*")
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
	var repairLast string
	previous := map[string]bool{}
	for _, name := range []string{profile.Config + ".bak", profile.Config, profile.Personal, profile.Nickname, profile.Ports, profile.Volume, profile.StateFile} {
		data, ok := changes[name]
		if !ok {
			continue
		}
		path := filepath.Join(dir, name)
		if st, err := os.Lstat(path); err == nil {
			if !st.Mode().IsRegular() || !ordinary(st) {
				return fmt.Errorf("口令仓中的 %s 不是普通文件，未导入", name)
			}
			old, err := os.ReadFile(path)
			if err != nil {
				return errors.New("无法保存导入前的口令仓，未导入")
			}
			err = stageVaultRecord(filepath.Join(stage, name+".previous"), name, old)
			if errors.Is(err, secretbox.ErrRecord) {
				// Manual import can repair a damaged live file. Replace it
				// last: atomic rename either succeeds or leaves the original
				// in place, so no plaintext rollback copy is needed.
				if repairLast != "" {
					return errors.New("多份口令仓原文件损坏，无法安全备份；请先移走损坏文件后再导入")
				}
				repairLast = name
			} else if err != nil {
				return fmt.Errorf("无法安全备份原有 %s，已保留原文件，未导入：%w", name, err)
			} else {
				previous[name] = true
			}
		} else if !os.IsNotExist(err) {
			return errors.New("无法检查原有口令仓，未导入")
		}
		if err := stageVaultRecord(filepath.Join(stage, name), name, data); err != nil {
			return fmt.Errorf("无法暂存导入文件，未更改口令仓：%w", err)
		}
		if name != repairLast {
			names = append(names, name)
		}
	}
	if repairLast != "" {
		names = append(names, repairLast)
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
