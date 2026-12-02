package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"launcher/pkg/profile"
	"net/http"
	"os"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// NicknamePath is the loopback-only endpoint for the preferred player
	// nickname. It belongs to the local gateway, never to the room, and is
	// therefore never forwarded by the room proxy.
	NicknamePath = "/__mp/profile/nickname"

	// nicknameFileVersion is the on-disk schema version.
	nicknameFileVersion = 1

	// maxNicknameUnits mirrors the room server's Java rename contract:
	// trim, then keep at most 20 UTF-16 code units.
	maxNicknameUnits = 20

	// maxNicknameInputBytes bounds the raw JSON string before it is trimmed.
	// The endpoint body is already capped by maxAccountBody.
	maxNicknameInputBytes = 512
)

var (
	errNicknameEmpty    = errors.New("昵称不能为空")
	errNicknameTooLong  = errors.New("昵称不能超过20个字符")
	errNicknameControl  = errors.New("昵称不能包含控制字符")
	errNicknameReserved = errors.New("不能使用“游客”作为正式名字")
	errNicknameInvalid  = errors.New("昵称格式不正确")
)

// NormalizeNickname validates a preferred nickname using the same visible
// contract as the room server: surrounding whitespace is removed and names are
// limited to 20 UTF-16 code units. The reserved guest forms are rejected.
// Control characters are rejected because this value is persisted on the
// host and rendered by the shared UI.
func NormalizeNickname(raw string) (string, error) {
	if !utf8.ValidString(raw) || len(raw) > maxNicknameInputBytes {
		return "", errNicknameInvalid
	}
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errNicknameEmpty
	}
	if len(utf16.Encode([]rune(name))) > maxNicknameUnits {
		return "", errNicknameTooLong
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errNicknameControl
		}
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, "guest") || strings.HasPrefix(name, "游客") {
		return "", errNicknameReserved
	}
	return name, nil
}

// NicknameStore keeps the host's one preferred player nickname. It is separate
// from every room's localStorage and from all credentials. A missing, unreadable
// or corrupt file must never stop the user from entering a room, so reads fall
// back to an empty name and only an explicit write reports an error.
type NicknameStore struct {
	mu   sync.Mutex
	path string
	name string
}

type nicknameFile struct {
	Version  int    `json:"version"`
	Nickname string `json:"nickname"`
}

// OpenNicknameStore loads the persisted preferred nickname. The returned store
// is always usable: on a read error it starts empty and the error is for logging
// only. An empty path keeps the value in memory.
func OpenNicknameStore(path string) (*NicknameStore, error) {
	store := &NicknameStore{path: path}
	if path == "" {
		return store, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return store, nil
	}
	if err != nil {
		return store, fmt.Errorf("无法读取本机昵称记忆")
	}
	store.name, err = DecodeNickname(data)
	return store, err
}

func DecodeNickname(data []byte) (string, error) {
	var file *nicknameFile
	if json.Unmarshal(data, &file) != nil || file == nil {
		return "", fmt.Errorf("本机昵称记忆损坏")
	}
	if file.Version > nicknameFileVersion {
		return "", fmt.Errorf("本机昵称记忆来自更新版本")
	}
	if file.Nickname == "" {
		return "", nil
	}
	name, err := NormalizeNickname(file.Nickname)
	if err != nil || name != file.Nickname {
		return "", fmt.Errorf("本机昵称记忆无效")
	}
	return name, nil
}

// ImportRecord serializes a profile import with renames by the open player.
func (s *NicknameStore) ImportRecord(data []byte, commit func() error) error {
	name, err := DecodeNickname(data)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := commit(); err != nil {
		return err
	}
	s.name = name
	return nil
}

// Get returns the current preferred nickname (empty when none is stored).
func (s *NicknameStore) Get() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name
}

// Set stores a new preferred nickname. The in-memory value only changes after
// the file was written, so a failed write keeps the previous nickname.
func (s *NicknameStore) Set(name string) error {
	normalized, err := NormalizeNickname(name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setLocked(normalized)
}

// SetIfEmpty stores name only when no preferred nickname exists yet. It returns
// the current value and whether this call wrote it. The check and the write are
// one locked operation so a legacy-room migration can never overwrite a rename
// that won the race.
func (s *NicknameStore) SetIfEmpty(name string) (string, bool, error) {
	normalized, err := NormalizeNickname(name)
	if err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.name != "" {
		return s.name, false, nil
	}
	if err := s.setLocked(normalized); err != nil {
		return s.name, false, err
	}
	return s.name, true, nil
}

func (s *NicknameStore) setLocked(name string) error {
	if s.path == "" {
		s.name = name
		return nil
	}
	if err := writeNicknameFile(s.path, name); err != nil {
		return err
	}
	s.name = name
	return nil
}

// writeNicknameFile uses the same temp-file + rename strategy as the port book:
// readers never observe a partially written nickname file.
func writeNicknameFile(path, name string) error {
	data, err := json.MarshalIndent(nicknameFile{Version: nicknameFileVersion, Nickname: name}, "", "  ")
	if err != nil {
		return fmt.Errorf("无法保存本机昵称记忆")
	}
	if err := profile.Replace(path, data); err != nil {
		return fmt.Errorf("无法保存本机昵称记忆")
	}
	return nil
}

type nicknameRequest struct {
	Nickname    string `json:"nickname"`
	OnlyIfEmpty bool   `json:"onlyIfEmpty"`
}

type nicknameSaveResult struct {
	Nickname string `json:"nickname"`
	Saved    bool   `json:"saved"`
}

// handleNickname serves the preferred nickname. It is reachable only after the
// gateway's Host, Origin and private session checks; it always answers locally.
func (g *Gateway) handleNickname(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	switch r.Method {
	case http.MethodGet:
		name := ""
		if g.nickname != nil {
			name = g.nickname.Get()
		}
		writeJSON(w, http.StatusOK, map[string]string{"nickname": name})
	case http.MethodPut:
		if g.nickname == nil {
			writeJSONError(w, http.StatusServiceUnavailable, "本机昵称记忆暂不可用")
			return
		}
		var body nicknameRequest
		if !g.accountJSON(w, r, &body) {
			return
		}
		normalized, err := NormalizeNickname(body.Nickname)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if body.OnlyIfEmpty {
			name, saved, err := g.nickname.SetIfEmpty(normalized)
			if err != nil {
				writeJSONError(w, http.StatusServiceUnavailable, "本机昵称记忆暂时无法保存，请稍后重试")
				return
			}
			writeJSON(w, http.StatusOK, nicknameSaveResult{Nickname: name, Saved: saved})
			return
		}
		if err := g.nickname.Set(normalized); err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, "本机昵称记忆暂时无法保存，请稍后重试")
			return
		}
		writeJSON(w, http.StatusOK, nicknameSaveResult{Nickname: normalized, Saved: true})
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}
