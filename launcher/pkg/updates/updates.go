// Package updates stages signed, release-specific Windows delta installers.
// The download URL and installation directory never come from the webview.
package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const releases = "https://github.com/wzhs-114/ListenTogether/releases/"
const pendingName = ".listentogether-next.exe"
const maxSize = 256 << 20
const feedLimit = 64 << 10

var invalid = errors.New("更新签名或文件校验失败，已保留当前版本")
var offline = errors.New("暂时无法获取更新，可稍后重试")
var versionPattern = regexp.MustCompile("^(0|[1-9][0-9]{0,6})[.](0|[1-9][0-9]{0,6})[.](0|[1-9][0-9]{0,6})$")

type Manifest struct {
	Version string
	SHA256  string
	Size    int64
	Bases   []string
}
type Signed struct{ Body, Signature []byte }

type Result struct {
	Version string `json:"version"`
	Status  string `json:"status"`
}

func newer(v, current string) bool {
	a, b := strings.Split(v, "."), strings.Split(current, ".")
	for i, k := range a {
		x, _ := strconv.Atoi(k)
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func verify(raw []byte, key ed25519.PublicKey) (Manifest, error) {
	var m Manifest
	var s Signed
	if len(key) != ed25519.PublicKeySize || json.Unmarshal(raw, &s) != nil || !ed25519.Verify(key, s.Body, s.Signature) || json.Unmarshal(s.Body, &m) != nil {
		return m, invalid
	}
	if !versionPattern.MatchString(m.Version) || len(m.SHA256) != 64 || m.Size < 1 || m.Size > maxSize || len(m.Bases) == 0 {
		return m, invalid
	}
	return m, nil
}

func digest(in io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, in); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s, _ := digest(f)
	return s
}

type Manager struct {
	Key     ed25519.PublicKey
	Version string
	Exe     string
	Client  *http.Client
	mu      sync.Mutex
	cancel  context.CancelFunc
	closed  bool
	pending string
}

func (m *Manager) fetch(ctx context.Context, suffix string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+suffix, nil)
	if err != nil {
		return nil, invalid
	}
	res, err := m.Client.Do(req)
	if err != nil {
		return nil, offline
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, offline
	}
	return res.Body, nil
}

func (m *Manager) Check(download bool) (Result, error) {
	m.mu.Lock()
	if m.closed || m.cancel != nil || len(m.Key) != ed25519.PublicKeySize || !versionPattern.MatchString(m.Version) {
		m.mu.Unlock()
		return Result{}, errors.New("当前无法检查更新")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	m.cancel = cancel
	m.mu.Unlock()
	defer func() { cancel(); m.mu.Lock(); m.cancel = nil; m.mu.Unlock() }()
	lookup, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	feed, err := m.fetch(lookup, "latest/download/listentogether-update.json")
	if err != nil {
		return Result{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(feed, feedLimit+1))
	feed.Close()
	if err != nil || len(raw) > feedLimit {
		return Result{}, invalid
	}
	info, err := verify(raw, m.Key)
	if err != nil {
		return Result{}, err
	}
	if !newer(info.Version, m.Version) {
		return Result{m.Version, "current"}, nil
	}
	if hash := fileHash(m.Exe); hash == "" || !slices.Contains(info.Bases, hash) {
		return Result{info.Version, "full"}, nil
	}
	if !download {
		return Result{info.Version, "available"}, nil
	}
	root := filepath.Dir(m.Exe)
	pending := filepath.Join(root, pendingName)
	if fileHash(pending) != info.SHA256 {
		if err = m.download(ctx, root, info); err != nil {
			return Result{}, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.closed {
		return Result{}, offline
	}
	m.pending = info.SHA256
	return Result{info.Version, "ready"}, nil
}

func (m *Manager) download(ctx context.Context, dir string, info Manifest) error {
	body, err := m.fetch(ctx, "download/listentogether-v"+info.Version+"/ListenTogether-Update.exe")
	if err != nil {
		return err
	}
	defer body.Close()
	file, err := os.CreateTemp(dir, ".lt-download-*")
	if err != nil {
		return errors.New("无法写入更新，请检查程序目录权限")
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(hash, file), io.LimitReader(body, info.Size+1))
	closeErr := file.Close()
	if err != nil || closeErr != nil || count != info.Size || fmt.Sprintf("%x", hash.Sum(nil)) != info.SHA256 {
		return invalid
	}
	if ctx.Err() != nil || os.Rename(file.Name(), filepath.Join(dir, pendingName)) != nil {
		return errors.New("暂时无法保存更新")
	}
	return nil
}

func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
	m.pending = ""
}

// Finish never waits for a download during shutdown. Installation is strictly
// deferred to the helper after the launcher and its services have exited.
func (m *Manager) Finish(install bool) error {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	hash := m.pending
	m.mu.Unlock()
	if !install || hash == "" {
		return nil
	}
	return startVerified(filepath.Join(filepath.Dir(m.Exe), pendingName), hash)
}
