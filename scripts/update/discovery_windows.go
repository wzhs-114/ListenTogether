//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"launcher/pkg/profile"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

type install struct {
	root, version string
	current       bool
}

type searchRoot struct {
	path  string
	depth int
}

func chooseInstall(beside string, manifest release) (string, error) {
	// Keeping the updater beside the old executable is also an explicit choice.
	if here := findInstalls([]string{filepath.Join(beside, manifest.ExeName)}, nil, manifest); len(here) == 1 {
		return here[0].root, nil
	}

	// A running copy is a stronger signal than yesterday's path. Verify the
	// image against this update's bases, including on a renamed/moved folder.
	hints, err := runningLaunchers()
	if err == nil {
		if active := findInstalls(hints, nil, manifest); len(active) == 1 && !active[0].current {
			return active[0].root, nil
		}
	}
	recent := profile.LastLauncher()
	if recent != "" {
		hints = append(hints, recent)
	}

	desktop, downloads := knownFolder(windows.FOLDERID_Desktop), knownFolder(windows.FOLDERID_Downloads)
	programs := knownFolder(windows.FOLDERID_Programs)
	commonPrograms := knownFolder(windows.FOLDERID_CommonPrograms)
	roots := []searchRoot{
		{beside, 2}, {desktop, 4}, {downloads, 4},
		{knownFolder(windows.FOLDERID_Documents), 4},
	}
	if programsRoot := knownFolder(windows.FOLDERID_ProgramFiles); programsRoot != "" {
		roots = append(roots, searchRoot{filepath.Join(programsRoot, "ListenTogether"), 1}, searchRoot{filepath.Join(programsRoot, "MusicParty"), 1})
	}
	roots = append(roots, driveRoots()...)

	hints = append(hints, shortcutTargets([]searchRoot{
		{desktop, 0}, {knownFolder(windows.FOLDERID_PublicDesktop), 0},
		{programs, 2}, {commonPrograms, 2},
	})...)
	matches := findInstalls(hints, roots, manifest)
	if len(matches) == 1 {
		return matches[0].root, nil
	}
	for _, match := range matches {
		title := "要更新这一份一起听吗？"
		if recent != "" && profile.SamePath(match.root, filepath.Dir(recent)) {
			title = "这是你上次打开的一起听"
		}
		switch showPanel(panel{title: title, line: "找到了多份程序，确认一下平时用的是哪一份。", detail: match.root, primary: "选这一份", secondary: "其他位置"}, nil) {
		case dialogYes:
			return match.root, nil
		case dialogNo:
			continue
		default:
			return "", nil
		}
	}
	root, err := guideInstall("", manifest)
	if err == errChooseAnother {
		return pickInstall(downloads)
	}
	return root, err
}

func runningLaunchers() ([]string, error) {
	var paths []string
	err := visitProcesses(func(pid uint32, name string) error {
		if isLauncherName(name) {
			if path, err := processPath(pid); err == nil {
				paths = append(paths, path)
			}
		}
		return nil
	})
	return paths, err
}

func knownFolder(id *windows.KNOWNFOLDERID) string {
	path, _ := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY)
	return path
}

func localPath(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || volume[1] != ':' {
		return false
	}
	switch windows.GetDriveType(windows.StringToUTF16Ptr(volume + "\\")) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
		return true
	default:
		return false
	}
}

func driveRoots() []searchRoot {
	mask, _ := windows.GetLogicalDrives()
	var roots []searchRoot
	for i := 0; i < 26; i++ {
		path := string(rune('A'+i)) + ":\\"
		if mask&(1<<i) != 0 && windows.GetDriveType(windows.StringToUTF16Ptr(path)) == windows.DRIVE_FIXED {
			roots = append(roots, searchRoot{path, 3})
		}
	}
	return roots
}

func identifyInstall(root string, manifest release) (install, bool) {
	if !localPath(root) {
		return install{}, false
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil || !localPath(root) {
		return install{}, false
	}
	for _, name := range []string{manifest.ExeName, otherLauncherName(manifest.ExeName)} {
		executable := filepath.Join(root, name)
		if match, ok := identifyLauncher(executable, manifest); ok {
			return match, true
		}
		if _, err := os.Lstat(executable); name == manifest.ExeName && !os.IsNotExist(err) {
			break // The expected filename is already occupied by another file.
		}
	}
	return install{}, false
}

func identifyLauncher(executable string, manifest release) (install, bool) {
	info, err := os.Stat(executable)
	if err != nil || !info.Mode().IsRegular() || !acceptedSize(info.Size(), manifest.ExeSizes) {
		return install{}, false
	}
	sum, err := fileHash(executable)
	if err != nil {
		return install{}, false
	}
	if sum == manifest.ExeHash {
		return install{root: filepath.Dir(executable), version: manifest.Version, current: true}, true
	}
	if version, ok := manifest.Bases[sum]; ok {
		return install{root: filepath.Dir(executable), version: version}, true
	}
	return install{}, false
}

func acceptedSize(size int64, sizes []int64) bool {
	for _, allowed := range sizes {
		if size == allowed {
			return true
		}
	}
	return false
}

func findInstalls(hints []string, roots []searchRoot, manifest release) []install {
	var old, current []install
	seen := make(map[string]bool)
	add := func(path string) {
		folder := filepath.Dir(path)
		if !localPath(folder) {
			return
		}
		canonical, err := filepath.EvalSymlinks(folder)
		if err != nil || !localPath(canonical) || isBackupPath(canonical) {
			return
		}
		key := strings.ToLower(canonical)
		if seen[key] {
			return
		}
		seen[key] = true
		match, ok := identifyInstall(canonical, manifest)
		if !ok {
			return
		}
		// A loose copy of the EXE in Downloads is not a split installation.
		if manifest.Runtime != nil {
			jar := filepath.Join(canonical, "bin", "server.jar")
			if st, err := os.Lstat(jar); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
				return
			}
		}
		if match.current {
			current = append(current, match)
		} else {
			old = append(old, match)
		}
	}
	for _, hint := range hints {
		add(hint)
	}
	walkFolders(roots, 1400, 2*time.Second, func(folder string, entries []os.DirEntry) {
		for _, entry := range entries {
			if !entry.IsDir() && isLauncherName(entry.Name()) {
				add(filepath.Join(folder, entry.Name()))
				break
			}
		}
	})
	// Avoid offering an already updated copy ahead of a copy that can be updated.
	if len(old) != 0 {
		return old
	}
	return current
}

func isBackupPath(path string) bool {
	for _, part := range strings.Split(strings.ToLower(path), string(filepath.Separator)) {
		if strings.HasPrefix(part, "musicparty-backup-") || strings.HasPrefix(part, ".musicparty-update-") ||
			strings.HasPrefix(part, "listentogether-backup-") || strings.HasPrefix(part, ".listentogether-update-") ||
			strings.HasPrefix(part, "pre-webui") {
			return true
		}
	}
	return false
}

func skipSearchFolder(name string) bool {
	switch strings.ToLower(name) {
	case "windows", "program files", "program files (x86)", "programdata", "users",
		"appdata", "node_modules", "system volume information", "recovery":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") || isBackupPath(name)
}

// Breadth-first and bounded, so a busy drive doesn't delay the file picker.
func walkFolders(roots []searchRoot, maxDirs int, budget time.Duration, visit func(string, []os.DirEntry)) {
	deadline := time.Now().Add(budget)
	seenDepth := make(map[string]int)
	queue := append([]searchRoot(nil), roots...)
	for i := 0; i < len(queue) && i < maxDirs && time.Now().Before(deadline); i++ {
		next := queue[i]
		key := strings.ToLower(filepath.Clean(next.path))
		if !localPath(next.path) || isBackupPath(next.path) || checkOrdinary(next.path) != nil {
			continue
		}
		if depth, seen := seenDepth[key]; seen && depth >= next.depth {
			continue
		}
		seenDepth[key] = next.depth
		entries, err := os.ReadDir(next.path)
		if err != nil {
			continue
		}
		visit(next.path, entries)
		if next.depth <= 0 {
			continue
		}
		for _, entry := range entries {
			if len(queue) >= maxDirs {
				break
			}
			if entry.IsDir() && !skipSearchFolder(entry.Name()) {
				queue = append(queue, searchRoot{filepath.Join(next.path, entry.Name()), next.depth - 1})
			}
		}
	}
}

// WScript.Shell reads the link's recorded target without launching it.
func shortcutTargets(roots []searchRoot) []string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		if e, ok := err.(*ole.OleError); !ok || e.Code() != 1 { // S_FALSE also needs CoUninitialize.
			return nil
		}
	}
	defer ole.CoUninitialize()
	object, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return nil
	}
	defer object.Release()
	shell, err := object.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil
	}
	defer shell.Release()
	var matches []string
	checked := 0
	walkFolders(roots, 160, 450*time.Millisecond, func(folder string, entries []os.DirEntry) {
		for _, entry := range entries {
			if checked >= 128 {
				return
			}
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".lnk") {
				continue
			}
			link := filepath.Join(folder, entry.Name())
			if checkOrdinary(link) != nil {
				continue
			}
			checked++
			if target := shortcutTarget(shell, link); isLauncherName(filepath.Base(target)) {
				matches = append(matches, target)
			}
		}
	})
	return matches
}

func shortcutTarget(shell *ole.IDispatch, link string) string {
	value, err := oleutil.CallMethod(shell, "CreateShortcut", link)
	if err != nil {
		return ""
	}
	defer value.Clear()
	shortcut := value.ToIDispatch()
	if shortcut == nil {
		return ""
	}
	target, err := oleutil.GetProperty(shortcut, "TargetPath")
	if err != nil {
		return ""
	}
	defer target.Clear()
	return target.ToString()
}

type openFileName struct {
	size                   uint32
	owner, instance        uintptr
	filter, customFilter   *uint16
	maxCustomFilter, index uint32
	file                   *uint16
	maxFile                uint32
	fileTitle              *uint16
	maxFileTitle           uint32
	initialDir, title      *uint16
	flags                  uint32
	fileOffset, fileExt    uint16
	defaultExt             *uint16
	data, hook, template   uintptr
	reserved               uintptr
	reservedCount, flagsEx uint32
}

func pickInstall(initialDir string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dll := windows.NewLazySystemDLL("comdlg32.dll")
	filter := utf16.Encode([]rune("ListenTogether 启动器\x00" + launcherName + ";" + legacyLauncherName + "\x00\x00"))
	var filename [32768]uint16
	options := openFileName{
		size: uint32(unsafe.Sizeof(openFileName{})), filter: &filter[0], index: 1,
		file: &filename[0], maxFile: uint32(len(filename)),
		initialDir: windows.StringToUTF16Ptr(initialDir),
		title:      windows.StringToUTF16Ptr("选择旧版启动器"),
		// Explorer dialog, existing path/file, no working-directory or Recent change.
		flags: 0x00080000 | 0x00001800 | 0x00000008 | 0x02000000,
	}
	success, _, _ := dll.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&options)))
	runtime.KeepAlive(options)
	if success == 0 {
		code, _, _ := dll.NewProc("CommDlgExtendedError").Call()
		if code == 0 {
			return "", nil
		}
		return "", fmt.Errorf("无法打开文件选择窗口（0x%x）", code)
	}
	path := windows.UTF16ToString(filename[:])
	if !localPath(path) || !isLauncherName(filepath.Base(path)) {
		return "", fmt.Errorf("请选择本机的旧版启动器")
	}
	return filepath.Dir(path), nil
}
