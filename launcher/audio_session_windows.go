package main

import (
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Only the player process starts this worker. WebView2 opens its render session
// lazily, and may recreate it on a different device while the room is open.
// Do not hold COM references across scans or block playback on an audio driver.
func watchPlayerAudioSessions() func() {
	stop := make(chan struct{})
	go func() {
		path, err := os.Executable()
		if err != nil {
			return
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, 0); err != nil {
			return
		}
		defer windows.CoUninitialize()
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				visitPlayerSessions(func(s *audioCOM) {
					s.setMetadata(4, playerAudioName)
					s.setMetadata(6, path)
				})
			}
		}
	}()
	return func() { close(stop) }
}

const playerAudioName = "ListenTogether · 一起听"

type audioParent struct {
	parent  uint32
	webview bool
}

func audioProcessTree() map[uint32]audioParent {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	tree := make(map[uint32]audioParent)
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "msedgewebview2.exe") {
			tree[entry.ProcessID] = audioParent{entry.ParentProcessID, true}
		}
	}
	return tree
}

func audioStartTime(pid uint32) (int64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	err = windows.GetProcessTimes(h, &created, &exited, &kernel, &user)
	return created.Nanoseconds(), err == nil && exited == (windows.Filetime{})
}

// Require an uninterrupted chain of live WebView2 children up to THIS player.
// Fail closed on inaccessible processes, cycles and recycled parent PIDs.
func ownsPlayerAudio(root, pid uint32, tree map[uint32]audioParent, start func(uint32) (int64, bool)) bool {
	var child int64
	for depth := 0; depth < 12 && pid != 0; depth++ {
		node := tree[pid]
		if pid != root && !node.webview {
			return false
		}
		born, ok := start(pid)
		if !ok || (depth > 0 && born > child) {
			return false
		}
		if pid == root {
			return true
		}
		child, pid = born, node.parent
	}
	return false
}

// Core Audio's COM interfaces all begin with IUnknown. Method numbers below
// are vtable slots from mmdeviceapi.h and audiopolicy.h including IUnknown.
type audioCOM struct{ table *[16]uintptr }

func (c *audioCOM) release() { syscall.SyscallN(c.table[2], uintptr(unsafe.Pointer(c))) }

var (
	createAudioObject   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	deviceClass, _      = windows.GUIDFromString("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	deviceEnumID, _     = windows.GUIDFromString("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	sessionManagerID, _ = windows.GUIDFromString("{77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F}")
	sessionControlID, _ = windows.GUIDFromString("{BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D}")
)

// IMMDeviceCollection and IAudioSessionEnumerator both have Count at 3 and Item at 4.
func (c *audioCOM) each(visit func(*audioCOM)) {
	var count uint32
	hr, _, _ := syscall.SyscallN(c.table[3], uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&count)))
	if hr != 0 {
		return
	}
	for i := uint32(0); i < count; i++ {
		var item *audioCOM
		hr, _, _ = syscall.SyscallN(c.table[4], uintptr(unsafe.Pointer(c)), uintptr(i), uintptr(unsafe.Pointer(&item)))
		if hr == 0 && item != nil {
			visit(item)
			item.release()
		}
	}
}

func visitPlayerSessions(visit func(*audioCOM)) {
	const clsctxAll = 23
	var enumerator, devices *audioCOM
	hr, _, _ := createAudioObject.Call(uintptr(unsafe.Pointer(&deviceClass)), 0, clsctxAll, uintptr(unsafe.Pointer(&deviceEnumID)), uintptr(unsafe.Pointer(&enumerator)))
	if hr != 0 || enumerator == nil {
		return
	}
	defer enumerator.release()
	// EnumAudioEndpoints(eRender, DEVICE_STATE_ACTIVE)
	hr, _, _ = syscall.SyscallN(enumerator.table[3], uintptr(unsafe.Pointer(enumerator)), 0, 1, uintptr(unsafe.Pointer(&devices)))
	if hr != 0 || devices == nil {
		return
	}
	defer devices.release()
	var tree map[uint32]audioParent
	root := uint32(os.Getpid())
	devices.each(func(device *audioCOM) {
		var manager, sessions *audioCOM
		hr, _, _ := syscall.SyscallN(device.table[3], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&sessionManagerID)), clsctxAll, 0, uintptr(unsafe.Pointer(&manager)))
		if hr != 0 || manager == nil {
			return
		}
		defer manager.release()
		hr, _, _ = syscall.SyscallN(manager.table[5], uintptr(unsafe.Pointer(manager)), uintptr(unsafe.Pointer(&sessions)))
		if hr != 0 || sessions == nil {
			return
		}
		defer sessions.release()
		sessions.each(func(session *audioCOM) {
			var control *audioCOM
			hr, _, _ := syscall.SyscallN(session.table[0], uintptr(unsafe.Pointer(session)), uintptr(unsafe.Pointer(&sessionControlID)), uintptr(unsafe.Pointer(&control)))
			if hr != 0 || control == nil {
				return
			}
			defer control.release()
			var pid uint32
			hr, _, _ = syscall.SyscallN(control.table[14], uintptr(unsafe.Pointer(control)), uintptr(unsafe.Pointer(&pid)))
			// AUDCLNT_S_NO_SINGLE_PROCESS also returns a PID. Never edit shared sessions.
			if hr != 0 || pid == 0 {
				return
			}
			if tree == nil {
				tree = audioProcessTree()
			}
			if ownsPlayerAudio(root, pid, tree, audioStartTime) {
				visit(control)
			}
		})
	})
}

// IAudioSessionControl: Get/SetDisplayName (4/5), Get/SetIconPath (6/7).
func (c *audioCOM) metadata(slot int) string {
	var raw *uint16
	hr, _, _ := syscall.SyscallN(c.table[slot], uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(&raw)))
	if hr != 0 || raw == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(raw))
	return windows.UTF16PtrToString(raw)
}
func (c *audioCOM) setMetadata(slot int, value string) {
	if c.metadata(slot) == value {
		return
	}
	raw, err := windows.UTF16PtrFromString(value)
	if err == nil {
		syscall.SyscallN(c.table[slot+1], uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(raw)), 0)
	}
}
