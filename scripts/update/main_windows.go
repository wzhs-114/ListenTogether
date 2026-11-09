//go:build windows

// Built by package-update.py with the release-specific payload embedded.
package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed payload/*
var payload embed.FS

type release struct {
	Version, ExeHash, JarHash string
	JarOffset, JarSize        int64
	Bases                     map[string]string // old EXE SHA-256 -> version
}

func main() {
	quiet := len(os.Args) == 2 && os.Args[1] == "--quiet"
	path, err := os.Executable()
	var message string
	if err == nil {
		message, err = update(filepath.Dir(path), quiet)
	}
	if err != nil {
		if quiet {
			fmt.Fprintln(os.Stderr, err)
		} else {
			dialog(err.Error(), windows.MB_OK|windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
	if message != "" {
		if quiet {
			fmt.Println(message)
		} else {
			dialog(message, windows.MB_OK|windows.MB_ICONINFORMATION)
		}
	}
}

func dialog(message string, flags uint32) int32 {
	// Keep a useful message even if a file name contains a NUL.
	text := windows.StringToUTF16Ptr(strings.ReplaceAll(message, "\x00", ""))
	result, _ := windows.MessageBox(0, text, windows.StringToUTF16Ptr("MusicParty 更新"), flags)
	return result
}

func update(root string, quiet bool) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	raw, err := payload.ReadFile("payload/release.json")
	if err != nil {
		return "", err
	}
	var manifest release
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}

	exe := filepath.Join(root, "MusicParty.exe")
	oldHash, err := fileHash(exe)
	if err != nil {
		return "", fmt.Errorf("请把更新程序放在旧版 MusicParty.exe 的同一目录：%w", err)
	}
	oldVersion, supported := manifest.Bases[oldHash]
	replaceExe := oldHash != manifest.ExeHash
	if replaceExe && !supported {
		return "", errors.New("当前 MusicParty.exe 与更新包支持的旧版不匹配，请使用完整包")
	}
	bin := filepath.Join(root, "bin")
	jar := filepath.Join(bin, "server.jar")
	if err := checkOrdinary(bin); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	oldJarHash, err := fileHash(jar)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	replaceJar := oldJarHash != "" && oldJarHash != manifest.JarHash
	if !replaceExe && !replaceJar {
		return "已经是 " + manifest.Version + "。", nil
	}
	if !replaceExe {
		oldVersion = "当前启动器"
	}
	if !quiet && dialog(fmt.Sprintf("从 %s 更新到 %s？请先退出一起听。\n\n目录：%s",
		oldVersion, manifest.Version, root), windows.MB_OKCANCEL|windows.MB_ICONQUESTION) != 1 {
		return "", nil
	}

	mutexKey := sha256.Sum256([]byte(strings.ToLower(root)))
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(fmt.Sprintf("Local\\MusicPartyUpdate-%x", mutexKey[:12])))
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}
	if err != nil {
		return "", fmt.Errorf("无法独占更新目录，请关闭其他更新窗口：%w", err)
	}
	if err := requireStopped(root); err != nil {
		return "", err
	}

	stage, err := os.MkdirTemp(root, ".musicparty-update-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	type change struct{ target, staged, backup, oldHash string }
	var changes []change
	targetExe := exe
	if replaceExe {
		targetExe = filepath.Join(stage, "MusicParty.exe")
		if err := decodeLauncher(stage, oldHash, exe, targetExe); err != nil {
			return "", err
		}
		if err := verifyHash(targetExe, manifest.ExeHash); err != nil {
			return "", err
		}
		changes = append(changes, change{exe, targetExe, "MusicParty.exe", oldHash})
	}
	if replaceJar {
		stagedJar := filepath.Join(stage, "server.jar")
		if err := copyRange(targetExe, stagedJar, manifest.JarOffset, manifest.JarSize); err != nil {
			return "", err
		}
		if err := verifyHash(stagedJar, manifest.JarHash); err != nil {
			return "", err
		}
		// Apply the JAR first, keeping the old EXE until the second swap.
		changes = append([]change{{jar, stagedJar, "server.jar", oldJarHash}}, changes...)
	}

	backup, err := os.MkdirTemp(root, "MusicParty-backup-")
	if err != nil {
		return "", err
	}
	for _, file := range changes {
		if err := copyRange(file.target, filepath.Join(backup, file.backup), 0, -1); err != nil {
			return "", err
		}
		if err := verifyHash(filepath.Join(backup, file.backup), file.oldHash); err != nil {
			return "", err
		}
	}
	if err := requireStopped(root); err != nil {
		return "", err
	}
	for _, file := range changes {
		if err := verifyHash(file.target, file.oldHash); err != nil {
			return "", err
		}
	}
	for i, file := range changes {
		if err := os.Rename(file.staged, file.target); err != nil {
			for j := i - 1; j >= 0; j-- {
				previous := changes[j]
				if rollbackErr := os.Rename(filepath.Join(backup, previous.backup), previous.target); rollbackErr != nil {
					return "", fmt.Errorf("更新失败且自动回退未完成。请从备份目录恢复：%s\n%w", backup, rollbackErr)
				}
			}
			return "", fmt.Errorf("更新失败，原版已保留。请退出一起听后重试：%w", err)
		}
	}
	return fmt.Sprintf("已更新到 %s，可以重新打开 MusicParty.exe。\n旧版备份：%s", manifest.Version, backup), nil
}

func checkOrdinary(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	flags, err := windows.GetFileAttributes(p)
	if err != nil {
		return &os.PathError{Op: "检查", Path: path, Err: err}
	}
	if flags&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("更新目录中的程序文件或 bin 不能是链接：%s", path)
	}
	return nil
}

func fileHash(path string) (string, error) {
	if err := checkOrdinary(path); err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyHash(path, expected string) error {
	actual, err := fileHash(path)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("文件校验失败：%s", filepath.Base(path))
	}
	return nil
}

func copyRange(source, destination string, offset, size int64) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	if size < 0 {
		_, err = io.Copy(out, in)
	} else {
		_, err = io.CopyN(out, io.NewSectionReader(in, offset, size), size)
	}
	if err != nil {
		return err
	}
	return out.Sync()
}

func decodeLauncher(stage, baseHash, oldExe, output string) error {
	decoder := filepath.Join(stage, "xdelta3decode.exe")
	patch := filepath.Join(stage, "update.vcdiff")
	for name, destination := range map[string]string{"xdelta3decode.exe": decoder, baseHash + ".vcdiff": patch} {
		data, err := payload.ReadFile("payload/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(destination, data, 0600); err != nil {
			return err
		}
	}
	cmd := exec.Command(decoder, "-D", "-R", "-d", "-s", oldExe, patch, output)
	cmd.Env = append(os.Environ(), "XDELTA=")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("还原新版启动器失败：%w\n%s", err, output)
	}
	return nil
}

func requireStopped(root string) error {
	handle, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(handle, &entry); ; err = windows.Process32Next(handle, &entry) {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
		switch name {
		case "musicparty.exe", "java.exe", "cloudflared.exe", "netease-api.exe":
			if processInFolder(entry.ProcessID, root, name) {
				return errors.New("一起听还在运行，请退出启动器和播放窗口后再更新")
			}
		}
	}
}

func processInFolder(pid uint32, root, name string) bool {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return name == "musicparty.exe" && errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(process)
	var buf [32768]uint16
	length := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(process, 0, &buf[0], &length); err != nil {
		return name == "musicparty.exe" && errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	path := windows.UTF16ToString(buf[:length])
	return strings.HasPrefix(strings.ToLower(path), strings.ToLower(root)+string(filepath.Separator))
}
