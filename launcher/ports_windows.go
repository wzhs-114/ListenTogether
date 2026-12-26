package main

import (
	"context"
	"encoding/binary"
	"errors"
	"launcher/pkg/process"
	"launcher/pkg/profile"
	"net/netip"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func portBindErrors(err error) (inUse, denied bool) {
	return errors.Is(err, windows.WSAEADDRINUSE), errors.Is(err, windows.WSAEACCES)
}

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// MIB_TCP{,6}TABLE_OWNER_PID: DWORD row count, then fixed-width rows.
// The port occupies the first two bytes of its DWORD in network order.
func readTCPListeners(family int, port uint16, byPID map[uint32][]netip.Addr) error {
	const ownerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	const listen = 2           // MIB_TCP_STATE_LISTEN
	size := uint32(8192)
	for {
		buf := make([]byte, size)
		ret, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), ownerPIDListener, 0)
		if windows.Errno(ret) == windows.ERROR_INSUFFICIENT_BUFFER && size > uint32(len(buf)) {
			continue
		}
		if ret != 0 {
			return windows.Errno(ret)
		}
		stride, portAt, stateAt := 24, 8, 0 // MIB_TCPROW_OWNER_PID
		if family == windows.AF_INET6 {
			stride, portAt, stateAt = 56, 20, 48 // MIB_TCP6ROW_OWNER_PID
		}
		count := binary.LittleEndian.Uint32(buf)
		if count > uint32((len(buf)-4)/stride) {
			return errNoTCPTable
		}
		rows := buf[4:]
		for i := uint32(0); i < count; i++ {
			row := rows[:stride]
			rows = rows[stride:]
			if binary.BigEndian.Uint16(row[portAt:]) != port || binary.LittleEndian.Uint32(row[stateAt:]) != listen {
				continue
			}
			addr := netip.AddrFrom4([4]byte(row[4:8]))
			if family == windows.AF_INET6 {
				addr = netip.AddrFrom16([16]byte(row[:16])).Unmap()
			}
			pid := binary.LittleEndian.Uint32(row[stride-4:])
			byPID[pid] = append(byPID[pid], addr)
		}
		return nil
	}
}

type processEntry struct {
	parent uint32
	name   string
}

func rtssRunning() bool {
	entries, _ := processEntries()
	for _, p := range entries {
		if strings.EqualFold(p.name, "RTSS.exe") {
			return true
		}
	}
	return false
}

func processEntries() (map[uint32]processEntry, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	list := make(map[uint32]processEntry)
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		list[e.ProcessID] = processEntry{e.ParentProcessID, windows.UTF16ToString(e.ExeFile[:])}
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return list, err
	}
	return list, nil
}

func processImage(h windows.Handle) string {
	for size := uint32(windows.MAX_PATH); size <= 32768; size = 32768 {
		buf := make([]uint16, size)
		n := size
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		if err == nil {
			return windows.UTF16ToString(buf[:n])
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER || size == 32768 {
			break
		}
	}
	return ""
}

// Look only at a candidate bundled JRE. The launcher passes an absolute
// "-jar <bin/server.jar>" first; never log the command line or its arguments.
func runsRoomJar(h windows.Handle, root string) bool {
	var size uint32
	_ = windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, nil, 0, &size)
	if size < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) || size > 128*1024 {
		return false
	}
	buf := make([]byte, size)
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), size, nil) != nil {
		return false
	}
	s := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	base, start := uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(s.Buffer))
	if start < base || start-base > uintptr(len(buf)) || uintptr(s.Length) > uintptr(len(buf))-(start-base) || s.Length%2 != 0 {
		return false
	}
	args, err := windows.DecomposeCommandLine(windows.UTF16ToString(unsafe.Slice(s.Buffer, s.Length/2)))
	return err == nil && len(args) >= 3 && args[1] == "-jar" && strings.EqualFold(filepath.Clean(args[2]), filepath.Join(root, "bin", "server.jar"))
}

func createdAt(h windows.Handle) (uint64, error) {
	var created, exit, kernel, user windows.Filetime
	err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user)
	return uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime), err
}

// A stale parent PID may already identify a completely different process.
// Unreadable timestamps are not evidence of an orphan.
func stillParent(parent uint32, child windows.Handle) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, parent)
	if err != nil {
		return true
	}
	defer windows.CloseHandle(h)
	p, pe := createdAt(h)
	c, ce := createdAt(child)
	return pe != nil || ce != nil || p <= c
}

func (v *portSnapshot) loadProcessInventory() map[uint32]processEntry {
	entries, err := processEntries()
	v.inventoryOK = err == nil
	for pid, e := range entries {
		if !isLauncherExecutable(e.name) {
			continue
		}
		p := systemProcess{pid: pid, name: e.name}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
			p.image = processImage(h)
			windows.CloseHandle(h)
		}
		if p.image == "" {
			v.inventoryOK = false // a protected launcher could belong to the suspect package
		}
		v.launchers = append(v.launchers, p)
	}
	return entries
}

func inspectPort(port uint16) (portSnapshot, error) {
	byPID := make(map[uint32][]netip.Addr)
	ip4 := readTCPListeners(windows.AF_INET, port, byPID)
	ip6 := readTCPListeners(windows.AF_INET6, port, byPID)
	tableErr := errors.Join(ip4, ip6) // never reclaim from just one readable family
	var v portSnapshot
	var entries map[uint32]processEntry
	scanned := false
	var pins []windows.Handle
	// Real inspections in tests, runtime smoke and login QA are read-only.
	// Unit tests exercise recovery by injecting their own harmless stopTree.
	canReap := !profile.Isolated()
	v.release = func() {
		for _, h := range pins {
			windows.CloseHandle(h)
		}
	}
	for pid, addresses := range byPID {
		p := portListener{systemProcess: systemProcess{pid: pid}, addresses: addresses}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
		if err == nil {
			pins = append(pins, h)
			p.image = processImage(h)
			if p.image != "" {
				p.name = filepath.Base(p.image)
			}
		}
		// A known unrelated executable needs only image + PID. Reserve the
		// system-wide snapshot for package/parent checks or unreadable names.
		switch strings.ToLower(p.name) {
		case "", "java.exe", "netease-api.exe", "listentogether.exe", "musicparty.exe", "ffmpeg.exe", "cloudflared.exe":
			if !scanned {
				entries = v.loadProcessInventory()
				scanned = true
			}
			e, found := entries[pid]
			p.name, p.parent = e.name, e.parent
			if !found || e.parent == 0 {
				v.inventoryOK = false
			}
			if _, present := entries[e.parent]; present {
				p.parentAlive = err != nil || stillParent(e.parent, h)
			}
			if root, kind := bundleFor(p.image); root != "" {
				if kind == roomPort {
					p.usesRoomJar = runsRoomJar(h, root)
				}
				if canReap {
					p.stopTree = func(ctx context.Context) error { return process.TerminateTree(ctx, h) }
				}
			}
		}
		v.listeners = append(v.listeners, p)
	}
	sort.Slice(v.listeners, func(i, j int) bool { return v.listeners[i].pid < v.listeners[j].pid })
	return v, tableErr
}
