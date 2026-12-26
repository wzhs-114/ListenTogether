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
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed payload/*
var payload embed.FS

var errChooseAnother = errors.New("choose another installation")
var errRunning = errors.New("一起听还在运行，请退出启动器和播放窗口后再更新")

const (
	dialogYes          = 6 // IDYES
	dialogNo           = 7 // IDNO
	launcherName       = "ListenTogether.exe"
	legacyLauncherName = "MusicParty.exe"
)

type release struct {
	Version, ExeHash, ExeName, JarHash string
	JarOffset, JarSize                 int64
	Bases                              map[string]string // old EXE SHA-256 -> version
	ExeSizes                           []int64
	Public                             map[string]string
	SplitManifest                      string
	Runtime                            map[string]string // split release: unchanged files under bin, excluding server.jar
}

func isLauncherName(name string) bool {
	return strings.EqualFold(name, launcherName) || strings.EqualFold(name, legacyLauncherName)
}

func otherLauncherName(name string) string {
	if name == launcherName {
		return legacyLauncherName
	}
	return launcherName
}

func main() {
	quiet := len(os.Args) == 2 && os.Args[1] == "--quiet"
	if len(os.Args) > 1 && os.Args[1] == "--after-exit" {
		if len(os.Args) != 3 || !waitForLauncher(os.Args[2]) {
			os.Exit(1)
		}
		quiet = true
	}
	message, err := run(quiet)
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

func waitForLauncher(value string) bool {
	pid, err := strconv.ParseUint(value, 10, 32)
	if err != nil || pid == 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return true
	} // already exited
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	state, err := windows.WaitForSingleObject(h, 30000)
	return err == nil && state == windows.WAIT_OBJECT_0
}

func run(quiet bool) (string, error) {
	raw, err := payload.ReadFile("payload/release.json")
	if err != nil {
		return "", err
	}
	var manifest release
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}
	if manifest.ExeName != launcherName && manifest.ExeName != legacyLauncherName {
		return "", errors.New("更新包的启动器文件名无效")
	}
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	root := filepath.Dir(path)
	if !quiet {
		root, err = chooseInstall(root, manifest)
		if err != nil || root == "" {
			return "", err
		}
	}
	for {
		message, err := update(root, manifest, quiet)
		if !errors.Is(err, errChooseAnother) {
			return message, err
		}
		root, err = pickInstall(root)
		if err != nil || root == "" {
			return "", err
		}
	}
}

func dialog(message string, flags uint32) int32 {
	// Keep a useful message even if a file name contains a NUL.
	text := windows.StringToUTF16Ptr(strings.ReplaceAll(message, "\x00", ""))
	result, _ := windows.MessageBox(0, text, windows.StringToUTF16Ptr("ListenTogether 更新"), flags)
	return result
}

func update(root string, manifest release, quiet bool) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	destination := filepath.Join(root, manifest.ExeName)
	exe := destination
	oldHash, err := fileHash(exe)
	if errors.Is(err, os.ErrNotExist) {
		exe = filepath.Join(root, otherLauncherName(manifest.ExeName))
		oldHash, err = fileHash(exe)
	}
	if err != nil {
		return "", fmt.Errorf("无法读取所选目录的启动器：%w", err)
	}
	_, supported := manifest.Bases[oldHash]
	replaceExe := oldHash != manifest.ExeHash || exe != destination
	if oldHash != manifest.ExeHash && !supported {
		return "", errors.New("当前启动器与更新包支持的旧版不匹配，请使用完整包")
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
	if manifest.Runtime != nil && oldJarHash == "" {
		return "", errors.New("原安装缺少 bin/server.jar，请完整解压新版 ZIP")
	}
	replaceJar := oldJarHash != "" && oldJarHash != manifest.JarHash
	if !replaceExe && !replaceJar {
		if !quiet {
			showPanel(panel{title: "已经是这个版本了", line: "无需重复更新，可以直接打开一起听。", primary: "完成"}, nil)
			return "", nil
		}
		return "已经是 " + manifest.Version + "。", nil
	}
	if !quiet {
		if err := requireStopped(root); errors.Is(err, errRunning) {
			if selected, err := guideInstall(root, manifest); err != nil || selected == "" {
				return "", err
			}
		} else if err != nil {
			return "", err
		}
		title := "准备更新一起听"
		if strings.HasPrefix(manifest.Version, "v") {
			title = "更新到 " + manifest.Version
		}
		switch showPanel(panel{title: title, line: "更新前会自动备份旧版，保留你的设置和房间数据。", detail: root, primary: "开始更新", secondary: "更换位置"}, nil) {
		case dialogYes:
		case dialogNo:
			return "", errChooseAnother
		default:
			return "", nil
		}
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
	for name, hash := range manifest.Runtime {
		relative := filepath.FromSlash(name)
		if !filepath.IsLocal(relative) {
			return "", errors.New("更新包包含无效的运行组件路径")
		}
		if err := verifyHash(filepath.Join(bin, relative), hash); err != nil {
			return "", fmt.Errorf("配套组件缺失或与新版不匹配：bin/%s。请使用完整包", name)
		}
	}

	stage, err := os.MkdirTemp(root, ".listentogether-update-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	type change struct{ target, staged, backup, oldHash string }
	var changes []change
	targetExe := exe
	if replaceExe {
		targetExe = filepath.Join(stage, manifest.ExeName)
		build := func() error { return decodeLauncher(stage, oldHash, exe, targetExe) }
		if oldHash == manifest.ExeHash {
			build = func() error { return copyRange(exe, targetExe, 0, -1) }
		}
		if err := build(); err != nil {
			return "", err
		}
		if err := verifyHash(targetExe, manifest.ExeHash); err != nil {
			return "", err
		}
		changes = append(changes, change{exe, targetExe, filepath.Base(exe), oldHash})
	}
	if replaceJar {
		stagedJar := filepath.Join(stage, "server.jar")
		if err := stageBackend(manifest, targetExe, stagedJar); err != nil {
			return "", err
		}
		if err := verifyHash(stagedJar, manifest.JarHash); err != nil {
			return "", err
		}
		// Apply the JAR first, keeping the old EXE until the second swap.
		changes = append([]change{{jar, stagedJar, "server.jar", oldJarHash}}, changes...)
	}

	// Public copies need a matching first-run verifier. A full offline copy
	// retains its own manifest layout and must never acquire that helper.
	stageMetadata := func(name, source, hash string) error {
		target := filepath.Join(root, name)
		before, err := fileHash(target)
		if err != nil {
			return err
		}
		data, err := payload.ReadFile("payload/" + source)
		if err != nil {
			return err
		}
		next := filepath.Join(stage, name)
		if err = os.WriteFile(next, data, 0600); err != nil {
			return err
		}
		if err = verifyHash(next, hash); err != nil {
			return err
		}
		changes = append([]change{{target, next, name, before}}, changes...)
		return nil
	}
	if _, err := os.Lstat(filepath.Join(root, "首次使用.exe")); err == nil {
		if len(manifest.Public) == 0 {
			return "", errors.New("此更新包未包含首次使用工具，请下载适用于公开版的更新包")
		}
		for _, name := range []string{"首次使用.exe", "build-manifest.json"} {
			if err := stageMetadata(name, name, manifest.Public[name]); err != nil {
				return "", err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	} else if manifest.SplitManifest != "" {
		if err := stageMetadata("build-manifest.json", "split-manifest.json", manifest.SplitManifest); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	backup, err := os.MkdirTemp(root, "ListenTogether-backup-")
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
		apply := func() error { return replaceFile(file.staged, file.target) }
		if file.target == exe && exe != destination {
			apply = func() error { return replaceRenamedLauncher(exe, file.staged, destination, backup) }
		}
		if err := apply(); err != nil {
			for j := i - 1; j >= 0; j-- {
				previous := changes[j]
				if rollbackErr := replaceFile(filepath.Join(backup, previous.backup), previous.target); rollbackErr != nil {
					return "", fmt.Errorf("更新失败且自动回退未完成。请从备份目录恢复：%s\n%w", backup, rollbackErr)
				}
			}
			return "", fmt.Errorf("更新失败。请退出一起听后重试：%w", err)
		}
	}
	if !quiet {
		if showPanel(panel{title: "更新完成", line: "旧版已备份。像往常一样打开一起听，就能使用新版了。", primary: "完成", secondary: "查看备份"}, nil) == dialogNo {
			if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(backup), nil, nil, windows.SW_SHOWNORMAL); err != nil {
				dialog("旧版备份已保存到\n"+backup, windows.MB_OK|windows.MB_ICONINFORMATION)
			}
		}
		return "", nil
	}
	return fmt.Sprintf("已更新到 %s，可以打开目录中的新版启动器。\n旧版备份：%s", manifest.Version, backup), nil
}

// Windows file scanners and hash readers can briefly block replacement.
// Retry only the atomic rename, never the whole install or the download.
func replaceFile(source, target string) error {
	for attempt := 0; ; attempt++ {
		err := os.Rename(source, target)
		if attempt == 8 || !(errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func replaceRenamedLauncher(old, staged, destination, backup string) error {
	retired := staged + ".previous"
	if err := replaceFile(old, retired); err != nil {
		return err
	}
	// MoveFile refuses to overwrite a new-name executable added during the update.
	err := windows.MoveFile(windows.StringToUTF16Ptr(staged), windows.StringToUTF16Ptr(destination))
	if err != nil {
		if rollbackErr := replaceFile(retired, old); rollbackErr != nil {
			return fmt.Errorf("启动器回退未完成，请从备份目录恢复：%s：%w", backup, errors.Join(err, rollbackErr))
		}
	}
	return err
}

func stageBackend(manifest release, targetExe, stagedJar string) error {
	if manifest.Runtime == nil {
		return copyRange(targetExe, stagedJar, manifest.JarOffset, manifest.JarSize)
	}
	data, err := payload.ReadFile("payload/server.jar")
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("原版后台与更新包不匹配，请使用完整包")
	}
	if err != nil {
		return err
	}
	return os.WriteFile(stagedJar, data, 0600)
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
	return visitProcesses(func(pid uint32, name string) error {
		switch name {
		case "listentogether.exe", "musicparty.exe", "java.exe", "cloudflared.exe", "netease-api.exe":
			path, err := processPath(pid)
			if isLauncherName(name) && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				return errors.New("无法确认另一份一起听的位置，请先正常退出它再试")
			}
			if strings.HasPrefix(strings.ToLower(path), strings.ToLower(root)+string(filepath.Separator)) {
				return errRunning
			}
		}
		return nil
	})
}

func visitProcesses(visit func(uint32, string) error) error {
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
		if err := visit(entry.ProcessID, name); err != nil {
			return err
		}
	}
}

func processPath(pid uint32) (string, error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(process)
	var buf [32768]uint16
	length := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(process, 0, &buf[0], &length); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:length]), nil
}
