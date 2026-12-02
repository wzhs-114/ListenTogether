// Package personal owns the per-computer Netease account used for personal likes.
//
// The credential lives in its own local profile file and is never read
// by, or written to, the room/player configuration. The package performs no
// logging of cookies and never returns a cookie to the caller's UI.
package personal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"launcher/pkg/login"
	"launcher/pkg/profile"
	"launcher/pkg/secretbox"
)

const (
	stateVersion  = 1
	maxStateBytes = 256 << 10
	// A legal legacy cookie grows when its DPAPI blob is base64-encoded.
	maxSealedStateBytes = 2 * maxStateBytes

	// identityTTL limits how often a cached nickname is revalidated upstream.
	identityTTL = 10 * time.Minute
	// likeCacheTTL keeps the liked-song set usable without hammering the API.
	likeCacheTTL = 30 * time.Second
)

var (
	// ErrNotLoggedIn means no personal credential is available.
	ErrNotLoggedIn = errors.New("请先登录个人账号")
	// ErrUnavailable hides upstream details from the browser.
	ErrUnavailable = errors.New("个人账号服务暂时不可用，请稍后重试")
)

// API is the subset of the loopback Netease client this package needs.
// *login.Client implements it; tests provide a fake.
type API interface {
	Create(context.Context) (login.QR, error)
	Check(context.Context, string) (login.Check, error)
	Account(context.Context, string) (login.Account, error)
	LikeList(context.Context, string, int64) ([]int64, error)
	Like(context.Context, string, string, bool) error
}

// Options configures a Store.
type Options struct {
	// Path is personal_account.json (ignored by Git and never packaged).
	Path string
	// Inherit returns the current player (cfg.NeteaseCookie) credential.
	// It must not block or call back into the Store.
	Inherit func() string
	// InheritUnavailable distinguishes a locked host credential from logout.
	InheritUnavailable func() bool
	// Client returns a client for the loopback Netease API, starting it if needed.
	Client func() (API, error)
	// Now and Log are optional test seams.
	Now func() time.Time
	Log func(string)
	// Test seams; zero means the package defaults.
	IdentityTTL  time.Duration
	LikeCacheTTL time.Duration
}

// Status is the exact shape the local web UI expects.
type Status struct {
	Available bool   `json:"available"`
	LoggedIn  bool   `json:"loggedIn"`
	Nickname  string `json:"nickname"`
	UserID    int64  `json:"userId"`
}

// QR is the exact shape POST /local-account/qr/start returns.
type QR struct {
	Image   string `json:"image"`
	Kind    string `json:"kind,omitempty"`
	Message string `json:"message"`
}

// Check is the exact shape POST /local-account/qr/poll returns.
type Check struct {
	Code    int     `json:"code"`
	Kind    string  `json:"kind,omitempty"`
	Message string  `json:"message"`
	Account *Status `json:"account,omitempty"`
}

// Kinds reported to the local page. They let the UI tell a normal wait from a
// network failure, an expired code or a credential that was rejected, without
// exposing any upstream payload. A zero code with kindNetwork means "keep
// polling"; every other failure kind ends the QR flow and needs a refresh.
const (
	kindWaiting      = "waiting"
	kindScanned      = "scanned"
	kindSuccess      = "success"
	kindExpired      = "expired"
	kindClosed       = "closed"
	kindStale        = "stale"
	kindNetwork      = "network"
	kindNoCredential = "no_credential"
	kindBadResponse  = "bad_response"
	kindVerifyFailed = "verify_failed"
	kindSaveFailed   = "save_failed"
)

// Cookie is clear in a live state and sealed in the serialized copy.
type state struct {
	Version     int       `json:"version"`
	Initialized bool      `json:"initialized"`
	Cookie      string    `json:"cookie,omitempty"`
	UserID      int64     `json:"userId,omitempty"`
	Nickname    string    `json:"nickname,omitempty"`
	Inherited   bool      `json:"inherited"`
	LoggedOut   bool      `json:"loggedOut"`
	CheckedAt   time.Time `json:"checkedAt,omitempty"`
}

// Store serializes access to one computer's personal account.
type Store struct {
	mu  sync.Mutex
	opt Options

	state  state
	locked bool // No automatic inheritance or writes until the user replaces this login.

	// closed marks the owning gateway as gone. Close() invalidates the current
	// QR transaction; late API responses must never write account state.
	closed bool

	qrKey string
	qrGen uint64

	likesLoaded bool
	likesAt     time.Time
	likes       map[int64]bool
}

// New loads (or initializes) the personal account file.
//
// First run inherits the player credential exactly once per file lifetime:
// while the account is still "inherited" and was not logged out, later player
// account changes are followed. An explicit personal QR login or logout stops
// that inheritance permanently, so changing the player account can never
// silently switch the personal identity afterwards.
func New(opt Options) (*Store, error) {
	if strings.TrimSpace(opt.Path) == "" {
		return nil, fmt.Errorf("个人账号存储路径无效")
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = func(string) {}
	}
	if opt.IdentityTTL <= 0 {
		opt.IdentityTTL = identityTTL
	}
	if opt.LikeCacheTTL <= 0 {
		opt.LikeCacheTTL = likeCacheTTL
	}
	s := &Store{opt: opt}
	var err error
	s.state, err = loadRecord(opt.Path)
	switch {
	case err == nil:
		s.syncInherited()
	case errors.Is(err, secretbox.ErrUnseal):
		s.locked = true
		s.opt.Log("[WARN] 个人红心账号：" + err.Error())
	case os.IsNotExist(err):
		s.state = state{Version: stateVersion, Initialized: true, Inherited: true, Cookie: s.inheritedCookie()}
		if err := s.save(s.state); err != nil {
			return nil, fmt.Errorf("无法创建个人账号配置，请检查目录权限")
		}
	default:
		return nil, err
	}
	return s, nil
}

func decodeRecord(data []byte) (state, error) {
	var st *state
	if len(data) > maxSealedStateBytes || json.Unmarshal(data, &st) != nil || st == nil ||
		(len(data) > maxStateBytes && !strings.HasPrefix(st.Cookie, secretbox.Prefix)) {
		return state{}, fmt.Errorf("个人账号配置文件损坏，请检查文件后重新扫码")
	}
	if st.Version > stateVersion {
		return state{}, fmt.Errorf("个人账号配置来自更新版本，无法读取")
	}
	if st.LoggedOut && st.Cookie != "" {
		return state{}, fmt.Errorf("个人账号退出记录与凭证不一致")
	}
	if !st.Initialized {
		st.Initialized = true
		// A pre-existing cookie is treated as an explicitly personal account;
		// only a blank file follows the player account.
		st.Inherited = st.Cookie == "" && !st.LoggedOut
	}
	plain, err := secretbox.Unseal(st.Cookie)
	st.Cookie = plain
	return *st, err
}

var cookieField = secretbox.Fields{"cookie"}

// ProtectRecord prepares a validated snapshot for import without mutating
// the legacy source or exposing the cookie to the gateway.
func ProtectRecord(data []byte) ([]byte, bool, error) {
	safe, changed, err := cookieField.Protect(data, "")
	if len(safe) > maxSealedStateBytes {
		return nil, false, errors.New("加密后的个人账号记录过大，已保留原文件")
	}
	return safe, changed, err
}

func loadRecord(path string) (state, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return state{}, err
		}
		return state{}, errors.New("无法读取个人账号配置")
	}
	st, err := decodeRecord(data)
	if err != nil {
		return st, err
	}
	safe, changed, err := ProtectRecord(data)
	if err != nil {
		return st, err
	}
	if changed && profile.Replace(path, safe) != nil {
		return st, errors.New("无法加密个人账号配置，已保留原文件，请检查目录权限")
	}
	return st, nil
}

// UpgradeExisting runs at launcher startup, even if the player is never
// opened. A missing file is not an invitation to initialize or inherit.
func UpgradeExisting(path string) error {
	_, err := loadRecord(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// HasCredential inspects a saved record without creating a store, inheriting
// a host login, contacting the API, or exposing the credential.
func HasCredential(data []byte) (bool, error) {
	st, err := decodeRecord(data)
	return strings.TrimSpace(st.Cookie) != "" && !st.LoggedOut, err
}

// ImportRecord keeps the active gateway on the same store. Late QR results
// and cached likes from the previous account cannot overwrite the import.
func (s *Store) ImportRecord(data []byte, commit func() error) error {
	st, err := decodeRecord(data)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := commit(); err != nil {
		return err
	}
	s.qrKey = ""
	s.qrGen++
	s.resetIdentity()
	s.state = st
	s.locked = false
	return nil
}

// Path reports where the personal credential is stored (no contents).
func (s *Store) Path() string { return s.opt.Path }

func (s *Store) inheritedCookie() string {
	if s.opt.Inherit == nil {
		return ""
	}
	return strings.TrimSpace(s.opt.Inherit())
}

func (s *Store) now() time.Time { return s.opt.Now() }

func (s *Store) client() (API, error) {
	if s.opt.Client == nil {
		return nil, ErrUnavailable
	}
	api, err := s.opt.Client()
	if err != nil || api == nil {
		return nil, ErrUnavailable
	}
	return api, nil
}

// syncInherited follows the player cookie while the account is still inherited.
// Callers must hold s.mu (or have exclusive access during New).
func (s *Store) syncInherited() {
	if s.closed || s.locked || (s.opt.InheritUnavailable != nil && s.opt.InheritUnavailable()) {
		return
	}
	if !s.state.Initialized {
		s.state.Initialized = true
		if s.state.Cookie == "" {
			s.state.Inherited = true
		}
	}
	if !s.state.Inherited || s.state.LoggedOut {
		return
	}
	cookie := s.inheritedCookie()
	if cookie == s.state.Cookie {
		return
	}
	s.state.Cookie = cookie
	s.resetIdentity()
	if err := s.save(s.state); err != nil {
		s.opt.Log("[ERROR] 个人账号状态保存失败，请检查目录权限")
	}
}

// resetIdentity forgets cached profile data and the liked-song snapshot.
// Callers must hold s.mu.
func (s *Store) resetIdentity() {
	s.state.UserID = 0
	s.state.Nickname = ""
	s.state.CheckedAt = time.Time{}
	s.likes = nil
	s.likesAt = time.Time{}
	s.likesLoaded = false
}

func (s *Store) save(st state) error {
	st.Version = stateVersion
	cookie, err := secretbox.Seal(st.Cookie)
	if err != nil {
		return err
	}
	st.Cookie = cookie
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxSealedStateBytes {
		return errors.New("个人账号记录过大，未保存")
	}
	return profile.Replace(s.opt.Path, data)
}

func (s *Store) snapshot() (cookie string, uid int64, nick string, checkedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncInherited()
	return s.state.Cookie, s.state.UserID, s.state.Nickname, s.state.CheckedAt
}

// isCurrent reports whether cookie is still the active account of an open
// store. All late responses must use this check before returning identity or
// updating caches.
func (s *Store) isCurrent(cookie string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.state.Cookie == cookie
}

// currentIdentity re-reads the identity only if cookie is still current.
func (s *Store) currentIdentity(cookie string) (int64, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.state.Cookie != cookie || s.state.UserID == 0 {
		return 0, "", false
	}
	return s.state.UserID, s.state.Nickname, true
}

// commitIdentity stores the profile at most once per account. It returns false
// when the account was logged out or replaced while the HTTP call was in
// flight, so callers never report a stale identity as the current login.
func (s *Store) commitIdentity(cookie string, account login.Account) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.state.Cookie != cookie {
		return false
	}
	s.state.UserID = account.UserID
	s.state.Nickname = account.Nickname
	s.state.CheckedAt = s.now()
	if err := s.save(s.state); err != nil {
		s.opt.Log("[ERROR] 个人账号状态保存失败，请检查目录权限")
	}
	return true
}

// markUnverified keeps the cookie (a transient outage must not discard it) but
// records that the profile could not be confirmed right now.
func (s *Store) markUnverified(cookie string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.state.Cookie != cookie {
		return
	}
	s.state.UserID = 0
	s.state.Nickname = ""
	s.state.CheckedAt = s.now()
	if err := s.save(s.state); err != nil {
		s.opt.Log("[ERROR] 个人账号状态保存失败，请检查目录权限")
	}
}

// Status is safe to poll: it revalidates at most once per IdentityTTL. Every
// branch re-reads the current account under the lock, so a logout or a new
// login that happens while the HTTP call is in flight is never reported as the
// old identity.
func (s *Store) Status(ctx context.Context) (Status, error) {
	cookie, uid, _, checkedAt := s.snapshot()
	if strings.TrimSpace(cookie) == "" {
		return Status{Available: true}, nil
	}
	if !checkedAt.IsZero() && s.now().Sub(checkedAt) < s.opt.IdentityTTL {
		// Recently confirmed. An expired/unverified cookie is not re-checked on
		// every UI poll; the user can re-scan or the TTL can expire.
		if uid != 0 {
			if currentUID, currentNick, ok := s.currentIdentity(cookie); ok {
				return Status{Available: true, LoggedIn: true, Nickname: currentNick, UserID: currentUID}, nil
			}
		}
		return Status{Available: true}, nil
	}
	api, err := s.client()
	if err != nil {
		if currentUID, currentNick, ok := s.currentIdentity(cookie); ok {
			return Status{Available: true, LoggedIn: true, Nickname: currentNick, UserID: currentUID}, nil
		}
		return Status{Available: true}, nil
	}
	account, err := api.Account(ctx, cookie)
	if err != nil {
		// Do not swallow a logout/new-login that happened during the call.
		if currentUID, currentNick, ok := s.currentIdentity(cookie); ok {
			return Status{Available: true, LoggedIn: true, Nickname: currentNick, UserID: currentUID}, nil
		}
		s.markUnverified(cookie)
		return Status{Available: true}, nil
	}
	if !account.LoggedIn {
		s.markUnverified(cookie)
		return Status{Available: true}, nil
	}
	if !s.commitIdentity(cookie, account) {
		// The account was logged out or replaced while Account was in flight.
		return Status{Available: true}, nil
	}
	if currentUID, currentNick, ok := s.currentIdentity(cookie); ok {
		return Status{Available: true, LoggedIn: true, Nickname: currentNick, UserID: currentUID}, nil
	}
	return Status{Available: true}, nil
}

// Close invalidates the pending QR transaction and prevents any late operation
// from writing account state after the owning page/gateway is gone.
func (s *Store) Close() {
	s.mu.Lock()
	s.closed = true
	s.qrKey = ""
	s.qrGen++
	s.likes = nil
	s.likesAt = time.Time{}
	s.likesLoaded = false
	s.mu.Unlock()
}

// StartQR obtains a fresh login QR from the loopback Netease API.
//
// The pending key is dropped and the generation bumped before the upstream
// call, so a refresh always invalidates the previous code even if the new one
// cannot be created. A cancel or a second refresh while this call is in flight
// turns the late result into a stale outcome instead of the pending login.
func (s *Store) StartQR(ctx context.Context) (QR, error) {
	s.mu.Lock()
	s.syncInherited()
	if s.closed {
		s.mu.Unlock()
		return QR{}, fmt.Errorf("本机页面已关闭，请重新打开")
	}
	s.qrKey = ""
	s.qrGen++
	generation := s.qrGen
	s.mu.Unlock()
	api, err := s.client()
	if err != nil {
		return QR{Kind: kindNetwork, Message: "个人账号服务暂时不可用，请稍后重试"}, nil
	}
	qr, err := api.Create(ctx)
	if err != nil {
		if isTerminalLoginError(err) {
			return QR{Kind: kindBadResponse, Message: err.Error()}, nil
		}
		return QR{Kind: kindNetwork, Message: err.Error() + "；请检查网络后重试"}, nil
	}
	if strings.TrimSpace(qr.Key) == "" || !strings.HasPrefix(qr.Image, "data:image/png;base64,") {
		return QR{Kind: kindNetwork, Message: "二维码生成失败，请稍后重试"}, nil
	}
	s.mu.Lock()
	if s.closed || s.qrGen != generation {
		s.mu.Unlock()
		return QR{Kind: kindStale, Message: "登录已取消，请重新获取二维码"}, nil
	}
	s.qrKey = qr.Key
	s.mu.Unlock()
	return QR{Image: qr.Image, Kind: kindWaiting, Message: "打开手机网易云音乐，扫一扫并确认登录"}, nil
}

// PollQR advances the pending personal login. The credential is verified with
// the loopback API before it is persisted: a scan that the upstream cannot
// confirm must never replace a working personal account, and a save failure is
// reported instead of a fake success. A result from a cancelled, refreshed or
// logged-out generation is discarded.
func (s *Store) PollQR(ctx context.Context) (Check, error) {
	s.mu.Lock()
	key, generation, closed := s.qrKey, s.qrGen, s.closed
	s.mu.Unlock()
	if closed {
		return Check{Code: 800, Kind: kindClosed, Message: "本机页面已关闭，请重新打开"}, nil
	}
	if key == "" {
		return Check{Code: 800, Kind: kindExpired, Message: "二维码已过期，请刷新"}, nil
	}
	api, err := s.client()
	if err != nil {
		return Check{Code: 0, Kind: kindNetwork, Message: "个人账号服务暂时不可用，正在重试；也可刷新二维码"}, nil
	}
	result, err := api.Check(ctx, key)
	if err != nil {
		// A transient upstream failure keeps the pending key so the page can
		// retry. A terminal answer (no credential / unreadable response) must
		// end the flow instead of being retried forever as a network error.
		if errors.Is(err, login.ErrNoCredential) {
			s.expireQR(key, generation)
			return Check{Code: 800, Kind: kindNoCredential, Message: err.Error()}, nil
		}
		if isTerminalLoginError(err) {
			s.expireQR(key, generation)
			return Check{Code: 800, Kind: kindBadResponse, Message: err.Error() + "；请刷新二维码重试"}, nil
		}
		return Check{Code: 0, Kind: kindNetwork, Message: err.Error() + "；正在重试，也可刷新二维码"}, nil
	}
	switch result.Code {
	case 803:
		cookie := strings.TrimSpace(result.Cookie)
		if !strings.Contains(cookie, "MUSIC_U=") {
			s.expireQR(key, generation)
			return Check{Code: 800, Kind: kindNoCredential, Message: "已扫码授权，但网易云未返回有效登录凭证，未保存，请重新扫码"}, nil
		}
		if !s.pending(key, generation) {
			return Check{Code: 800, Kind: kindStale, Message: "登录状态已更新，请重新获取二维码"}, nil
		}
		account, verifyErr := api.Account(ctx, cookie)
		if verifyErr != nil {
			s.expireQR(key, generation)
			return Check{Code: 800, Kind: kindVerifyFailed, Message: "已扫码授权，但账号核验未完成（网络或接口异常），未保存，原账号保持不变；请检查网络后刷新重试"}, nil
		}
		if !account.LoggedIn || account.UserID == 0 {
			s.expireQR(key, generation)
			return Check{Code: 800, Kind: kindVerifyFailed, Message: "已扫码授权，但账号核验失败，未保存，原账号保持不变；请重新扫码"}, nil
		}
		committed, saveErr := s.commitLogin(key, generation, cookie, account)
		if saveErr != nil {
			s.opt.Log("[ERROR] 个人账号保存失败，原账号保持不变")
			return Check{Code: 800, Kind: kindSaveFailed, Message: saveErr.Error() + "；原账号保持不变，请检查目录权限后刷新重试"}, nil
		}
		if !committed {
			return Check{Code: 800, Kind: kindStale, Message: "登录状态已更新，请重新获取二维码"}, nil
		}
		return Check{Code: 803, Kind: kindSuccess, Message: "登录成功，个人账号已保存", Account: &Status{Available: true, LoggedIn: true, Nickname: account.Nickname, UserID: account.UserID}}, nil
	case 800:
		s.expireQR(key, generation)
		return Check{Code: 800, Kind: kindExpired, Message: result.Message}, nil
	default:
		kind := kindWaiting
		if result.Code == 802 {
			kind = kindScanned
		}
		return Check{Code: result.Code, Kind: kind, Message: result.Message}, nil
	}
}

// pending reports whether key/generation still describe the current QR flow.
func (s *Store) pending(key string, generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.qrKey == key && s.qrGen == generation
}

// isTerminalLoginError reports whether err describes an answer that will not
// change by retrying the same pending key: an unreadable response or an
// unknown QR state. Network and HTTP-level failures stay retryable.
func isTerminalLoginError(err error) bool {
	return errors.Is(err, login.ErrBadResponse) || errors.Is(err, login.ErrMalformed)
}

// expireQR clears the pending key only if it is still the same generation.
func (s *Store) expireQR(key string, generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qrKey == key && s.qrGen == generation {
		s.qrKey = ""
		s.qrGen++
	}
}

// commitLogin replaces the personal credential without touching playback
// config. It is atomic with the QR generation check, so a stale poll can never
// overwrite a newer login/cancel, and the verified identity is stored in the
// same write as the credential.
func (s *Store) commitLogin(key string, generation uint64, cookie string, account login.Account) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.qrKey != key || s.qrGen != generation {
		return false, nil
	}
	next := s.state
	next.Cookie = cookie
	next.Inherited = false
	next.LoggedOut = false
	next.UserID = account.UserID
	next.Nickname = account.Nickname
	next.CheckedAt = s.now()
	if err := s.save(next); err != nil {
		return false, fmt.Errorf("无法保存个人账号，请检查目录权限")
	}
	s.state, s.locked = next, false
	s.qrKey = ""
	s.qrGen++
	s.likes = nil
	s.likesAt = time.Time{}
	s.likesLoaded = false
	return true, nil
}

// CancelQR abandons the pending QR without touching any credential.
func (s *Store) CancelQR() {
	s.mu.Lock()
	s.qrKey = ""
	s.qrGen++
	s.mu.Unlock()
}

// Logout clears only the personal credential and records the choice so a
// restart never re-inherits the player account automatically.
func (s *Store) Logout(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncInherited()
	// Invalidate the pending QR before any persistence attempt: a logout that
	// cannot be saved must still stop an in-flight scan from writing a login.
	s.qrKey = ""
	s.qrGen++
	next := s.state
	next.Cookie = ""
	next.UserID = 0
	next.Nickname = ""
	next.CheckedAt = time.Time{}
	next.Inherited = false
	next.LoggedOut = true
	if err := s.save(next); err != nil {
		return fmt.Errorf("无法保存退出状态，请稍后重试")
	}
	s.state, s.locked = next, false
	s.likes = nil
	s.likesAt = time.Time{}
	s.likesLoaded = false
	return nil
}

// LogoutInherited clears a personal credential that is still inherited from
// the host playback account and records a tombstone so a later host login
// cannot silently revive the old identity. An explicitly logged-in personal
// account is never touched: the two accounts keep their separation.
//
// It is used when the user explicitly logs out the host playback account. A
// closed store is left as-is.
func (s *Store) LogoutInherited(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, nil
	}
	s.syncInherited()
	// Even when the tombstone cannot be written, the pending QR must not be
	// able to log the inherited identity back in.
	s.qrKey = ""
	s.qrGen++
	if !s.state.Inherited {
		return false, nil
	}
	next := s.state
	next.Cookie = ""
	next.UserID = 0
	next.Nickname = ""
	next.CheckedAt = time.Time{}
	next.Inherited = false
	next.LoggedOut = true
	if err := s.save(next); err != nil {
		return false, fmt.Errorf("无法保存退出状态，请稍后重试")
	}
	s.state, s.locked = next, false
	s.likes = nil
	s.likesAt = time.Time{}
	s.likesLoaded = false
	return true, nil
}

// credentials resolves the cookie and user id needed by the like APIs.
func (s *Store) credentials(ctx context.Context) (string, int64, error) {
	cookie, uid, _, _ := s.snapshot()
	if strings.TrimSpace(cookie) == "" {
		return "", 0, ErrNotLoggedIn
	}
	if uid != 0 {
		if !s.isCurrent(cookie) {
			return "", 0, ErrUnavailable
		}
		return cookie, uid, nil
	}
	api, err := s.client()
	if err != nil {
		return "", 0, err
	}
	account, err := api.Account(ctx, cookie)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	if !account.LoggedIn || account.UserID == 0 {
		return "", 0, ErrNotLoggedIn
	}
	if !s.commitIdentity(cookie, account) {
		return "", 0, ErrUnavailable
	}
	return cookie, account.UserID, nil
}

// Liked reports the real upstream state, cached briefly.
func (s *Store) Liked(ctx context.Context, id int64) (bool, error) {
	if id <= 0 {
		return false, fmt.Errorf("歌曲编号无效")
	}
	cookie, uid, err := s.credentials(ctx)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	if s.closed || s.state.Cookie != cookie {
		s.mu.Unlock()
		return false, ErrUnavailable
	}
	if s.likesLoaded && s.now().Sub(s.likesAt) < s.opt.LikeCacheTTL {
		liked := s.likes[id]
		s.mu.Unlock()
		return liked, nil
	}
	s.mu.Unlock()
	api, err := s.client()
	if err != nil {
		return false, err
	}
	ids, err := api.LikeList(ctx, cookie, uid)
	if err != nil {
		return false, ErrUnavailable
	}
	set := make(map[int64]bool, len(ids))
	for _, v := range ids {
		set[v] = true
	}
	s.mu.Lock()
	if s.closed || s.state.Cookie != cookie {
		// A login/logout happened while the list was in flight; never let it
		// populate the new account's cache or answer as the new account.
		s.mu.Unlock()
		return false, ErrUnavailable
	}
	s.likes = set
	s.likesAt = s.now()
	s.likesLoaded = true
	s.mu.Unlock()
	return set[id], nil
}

// SetLike changes the real upstream state and only then updates the cache.
func (s *Store) SetLike(ctx context.Context, id string, liked bool) (bool, error) {
	if id == "" || id != strings.TrimSpace(id) {
		return false, fmt.Errorf("歌曲编号无效")
	}
	parsed, err := strconv.ParseInt(id, 10, 64)
	if err != nil || parsed <= 0 || id != strconv.FormatInt(parsed, 10) {
		return false, fmt.Errorf("歌曲编号无效")
	}
	cookie, _, err := s.credentials(ctx)
	if err != nil {
		return false, err
	}
	api, err := s.client()
	if err != nil {
		return false, err
	}
	if err = api.Like(ctx, cookie, id, liked); err != nil {
		return false, ErrUnavailable
	}
	s.mu.Lock()
	if s.closed || s.state.Cookie != cookie {
		s.mu.Unlock()
		return false, ErrUnavailable
	}
	if s.likesLoaded {
		s.likes[parsed] = liked
	}
	s.mu.Unlock()
	return liked, nil
}
