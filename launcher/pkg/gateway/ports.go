package gateway

import (
	"encoding/json"
	"fmt"
	"launcher/pkg/profile"
	"os"
	"strconv"
	"sync"
)

const portBookVersion = 1

// PortBook maps a normalized room target to a stable loopback port. Keeping the
// origin stable per room is what isolates localStorage (room identity, room
// password) and admin state between different rooms.
//
// The file contains no credentials. Retired ports use keys that cannot match
// a room URL, so older launchers also treat those origins as reserved.
type PortBook struct {
	mu    sync.Mutex
	path  string
	ports map[string]int
}

type portBookFile struct {
	Version int            `json:"version"`
	Ports   map[string]int `json:"ports"`
}

// NewPortBook returns an in-memory book. An empty path disables persistence.
func NewPortBook(path string) *PortBook {
	return &PortBook{path: path, ports: map[string]int{}}
}

// OpenPortBook loads the persisted mapping. A missing file is normal; an
// unreadable or corrupt file is reported so the caller can avoid overwriting it.
func OpenPortBook(path string) (*PortBook, error) {
	book := NewPortBook(path)
	if path == "" {
		return book, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return book, nil
	}
	if err != nil {
		return nil, fmt.Errorf("无法读取本机页面端口记录")
	}
	book.ports, err = decodePorts(data, false)
	if err != nil {
		return nil, err
	}
	return book, nil
}

func DecodeImportedPorts(data []byte) (map[string]int, error) { return decodePorts(data, true) }

func decodePorts(data []byte, strict bool) (map[string]int, error) {
	var file *portBookFile
	if json.Unmarshal(data, &file) != nil || file == nil {
		return nil, fmt.Errorf("本机页面端口记录损坏")
	}
	if file.Version > portBookVersion {
		return nil, fmt.Errorf("本机页面端口记录来自更新版本")
	}
	ports := make(map[string]int, len(file.Ports))
	owners := make(map[int]bool)
	for key, port := range file.Ports {
		if strict && (owners[port] || key == "" || len(key) > 2048 || port < 1 || port > 65535) {
			return nil, fmt.Errorf("旧版端口记录含无效或重复的本机端口")
		}
		if key == "" || len(key) > 2048 || port < 1 || port > 65535 {
			continue
		}
		ports[key] = port
		owners[port] = true
	}
	return ports, nil
}

// MergePorts preserves every existing room and retired browser origin.
// Importing an older book must never hand one room another room's localStorage.
func MergePorts(current, legacy map[string]int) ([]byte, error) {
	reserved := make(map[int]bool)
	for _, port := range current {
		reserved[port] = true
	}
	for key, port := range legacy {
		if reserved[port] {
			continue
		}
		if _, exists := current[key]; exists {
			// Keep this room's current origin, but its earlier origin still
			// contains its browser state and must not go to another room.
			key = "retired:" + strconv.Itoa(port)
		}
		current[key] = port
		reserved[port] = true
	}
	return json.MarshalIndent(portBookFile{Version: portBookVersion, Ports: current}, "", "  ")
}

// Port returns the saved port for a normalized room target.
func (b *PortBook) Port(key string) (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	port, ok := b.ports[key]
	return port, ok
}

// PortOwner reports the saved room key or the reservation for a retired port.
func (b *PortBook) PortOwner(port int) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, saved := range b.ports {
		if saved == port {
			return key, true
		}
	}
	return "", false
}

// Remember stores a room -> port mapping. The in-memory map is only updated
// after a successful write (or immediately for an in-memory book).
func (b *PortBook) Remember(key string, port int) error {
	if key == "" || len(key) > 2048 || port < 1 || port > 65535 {
		return fmt.Errorf("本机页面端口记录无效")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if existing, ok := b.ports[key]; ok && existing == port {
		return nil
	}
	next := make(map[string]int, len(b.ports)+1)
	for savedKey, savedPort := range b.ports {
		next[savedKey] = savedPort
	}
	if previous, ok := b.ports[key]; ok {
		next["retired:"+strconv.Itoa(previous)] = previous
	}
	next[key] = port
	if b.path != "" {
		if err := writePortBook(b.path, next); err != nil {
			return err
		}
	}
	b.ports = next
	return nil
}

// Snapshot copies the mapping (used by tests and diagnostics).
func (b *PortBook) Snapshot() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	clone := make(map[string]int, len(b.ports))
	for key, port := range b.ports {
		clone[key] = port
	}
	return clone
}

func writePortBook(path string, ports map[string]int) error {
	file := portBookFile{Version: portBookVersion, Ports: ports}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err = profile.Replace(path, data); err != nil {
		return fmt.Errorf("无法保存本机页面端口记录")
	}
	return nil
}
