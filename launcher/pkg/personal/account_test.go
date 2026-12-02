package personal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"launcher/pkg/login"
	"launcher/pkg/secretbox"
)

type fakeAPI struct {
	mu       sync.Mutex
	qr       login.QR
	check    login.Check
	qrErr    error
	checkErr error
	account  login.Account
	acctErr  error
	acctFn   func(string) (login.Account, error)

	likeList     []int64
	likeListErr  error
	likeErr      error
	likeCalls    []string
	likeListCall int
	lastCookie   string
	lastUID      int64
	createCalls  int
}

func (f *fakeAPI) Create(context.Context) (login.QR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	return f.qr, f.qrErr
}
func (f *fakeAPI) Check(context.Context, string) (login.Check, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.checkErr != nil {
		return login.Check{}, f.checkErr
	}
	return f.check, nil
}
func (f *fakeAPI) Account(_ context.Context, cookie string) (login.Account, error) {
	f.mu.Lock()
	f.lastCookie = cookie
	fn := f.acctFn
	account, err := f.account, f.acctErr
	f.mu.Unlock()
	if fn != nil {
		return fn(cookie)
	}
	return account, err
}
func (f *fakeAPI) LikeList(_ context.Context, cookie string, uid int64) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCookie = cookie
	f.lastUID = uid
	f.likeListCall++
	if f.likeListErr != nil {
		return nil, f.likeListErr
	}
	return append([]int64(nil), f.likeList...), nil
}
func (f *fakeAPI) Like(_ context.Context, cookie, id string, liked bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCookie = cookie
	f.likeCalls = append(f.likeCalls, id+"="+strconv.FormatBool(liked))
	if f.likeErr != nil {
		return f.likeErr
	}
	parsed, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return err
	}
	filtered := f.likeList[:0]
	for _, value := range f.likeList {
		if value != parsed {
			filtered = append(filtered, value)
		}
	}
	if liked {
		filtered = append(filtered, parsed)
	}
	f.likeList = filtered
	return nil
}

func newStoreWithAPI(t *testing.T, cfgCookie *string, api API, now *time.Time) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "personal_account.json")
	options := Options{
		Path:    path,
		Inherit: func() string { return *cfgCookie },
		Client:  func() (API, error) { return api, nil },
		Log:     func(string) {},
	}
	if now != nil {
		options.Now = func() time.Time { return *now }
		options.IdentityTTL = time.Minute
		options.LikeCacheTTL = 5 * time.Second
	}
	store, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

func newTestStore(t *testing.T, cfgCookie *string, api *fakeAPI, now *time.Time) (*Store, string) {
	t.Helper()
	return newStoreWithAPI(t, cfgCookie, api, now)
}

func readState(t *testing.T, path string) state {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := decodeRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestLegacyCookieIsProtectedBeforeAccountUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal_account.json")
	const record = `{"version":1,"initialized":true,"cookie":"MUSIC_U=old-personal","nickname":"海盐","userId":42,"inherited":false,"newMetadata":"keep"}`
	if err := os.WriteFile(path, []byte(record), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "MUSIC_U=old-personal") || !strings.Contains(string(raw), secretbox.Prefix) ||
		!strings.Contains(string(raw), "newMetadata") {
		t.Fatal("unsafe or lossy personal migration")
	}
	st, err := decodeRecord(raw)
	if err != nil || st.Cookie != "MUSIC_U=old-personal" || st.UserID != 42 || st.Nickname != "海盐" {
		t.Fatal("personal identity changed")
	}
	if has, err := HasCredential(raw); err != nil || !has {
		t.Fatal("upgraded login is not recognized")
	}
	if err := UpgradeExisting(path); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(path)
	if err != nil || string(second) != string(raw) {
		t.Fatal("startup rewrote an already encrypted record")
	}
}

func TestLargestLegacyCookieCanStillBeOpenedAfterUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal_account.json")
	cookie := "MUSIC_U=" + strings.Repeat("x", maxStateBytes-200)
	data, err := json.Marshal(map[string]string{"cookie": cookie})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := UpgradeExisting(path); err != nil {
		t.Fatal(err)
	}
	safe, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := decodeRecord(safe)
	if err != nil || st.Cookie != cookie || strings.Contains(string(safe), "MUSIC_U=") {
		t.Fatal("base64 expansion made a previously valid cookie unusable")
	}
}

func TestForeignPersonalAccountAllowsVerifiedRescanOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal_account.json")
	const foreign = `{"version":1,"initialized":true,"cookie":"dpapi:v1:QUJD","inherited":true,"userId":42,"nickname":"旧账户"}`
	if err := os.WriteFile(path, []byte(foreign), 0600); err != nil {
		t.Fatal(err)
	}
	if has, err := HasCredential([]byte(foreign)); has || !errors.Is(err, secretbox.ErrUnseal) {
		t.Fatal("unreadable personal login accepted")
	}
	api := &fakeAPI{qr: login.QR{Key: "key", Image: "data:image/png;base64,AA=="}, check: login.Check{Code: 803, Cookie: "MUSIC_U=replacement"},
		account: login.Account{LoggedIn: true, UserID: 71, Nickname: "新账户"}}
	var logs []string
	s, err := New(Options{Path: path, Inherit: func() string { return "MUSIC_U=unrelated-host" }, Client: func() (API, error) { return api, nil }, Log: func(m string) { logs = append(logs, m) }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	status, err := s.Status(ctx)
	if err != nil || status.LoggedIn || !status.Available || api.lastCookie != "" {
		t.Fatal("used a locked or unrelated credential")
	}
	if _, err := s.StartQR(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil || string(before) != foreign {
		t.Fatal("starting QR overwrote original")
	}
	log := strings.Join(logs, " ")
	if !strings.Contains(log, "无法解密") || strings.Contains(log, secretbox.Prefix) {
		t.Fatal("missing or unsafe personal warning")
	}
	result, err := s.PollQR(ctx)
	if err != nil || result.Code != 803 {
		t.Fatal("personal account recovery failed")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "MUSIC_U=") || !strings.Contains(string(raw), secretbox.Prefix) {
		t.Fatal("personal rescan persisted plaintext")
	}
	st := readState(t, path)
	if st.Cookie != "MUSIC_U=replacement" || st.Inherited || st.UserID != 71 {
		t.Fatal("wrong personal account after recovery")
	}
}

func TestFirstRunInheritsPlaybackCookieOnce(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{account: login.Account{LoggedIn: true, Nickname: "本机账号", UserID: 11}}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	st := readState(t, path)
	if st.Cookie != cfgCookie || !st.Inherited || st.LoggedOut {
		t.Fatalf("unexpected initial state: %+v", st)
	}
	// Reloading must not duplicate or lose the credential.
	reloaded, err := New(Options{Path: path, Inherit: func() string { return cfgCookie }, Client: func() (API, error) { return api, nil }})
	if err != nil {
		t.Fatal(err)
	}
	status, err := reloaded.Status(context.Background())
	if err != nil || !status.LoggedIn || status.UserID != 11 {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if api.lastCookie != cfgCookie {
		t.Fatalf("inherited cookie not used: %q", api.lastCookie)
	}
	_ = store
}

func TestInheritedAccountFollowsPlaybackChanges(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	now := time.Unix(1_700_000_000, 0)
	api := &fakeAPI{acctFn: func(cookie string) (login.Account, error) {
		return login.Account{LoggedIn: true, Nickname: "nick-" + cookie, UserID: int64(len(cookie))}, nil
	}}
	store, path := newTestStore(t, &cfgCookie, api, &now)
	if _, err := store.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfgCookie = "MUSIC_U=playback-two"
	now = now.Add(2 * time.Minute)
	status, err := store.Status(context.Background())
	if err != nil || !status.LoggedIn {
		t.Fatalf("status after playback change: %+v %v", status, err)
	}
	if api.lastCookie != cfgCookie {
		t.Fatalf("inherited account did not refresh: %q", api.lastCookie)
	}
	st := readState(t, path)
	if st.Cookie != cfgCookie || !st.Inherited {
		t.Fatalf("inheritance switched unexpectedly: %+v", st)
	}
}

func TestPersonalLoginStopsInheriting(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:      login.QR{Key: "qr-key", Image: "data:image/png;base64,AA=="},
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=personal", Message: "ok"},
		account: login.Account{LoggedIn: true, Nickname: "个人", UserID: 99},
	}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 803 || check.Account == nil || check.Account.UserID != 99 {
		t.Fatalf("poll = %+v, %v", check, err)
	}
	st := readState(t, path)
	if st.Cookie != "MUSIC_U=personal" || st.Inherited || st.LoggedOut {
		t.Fatalf("personal login not persisted: %+v", st)
	}
	cfgCookie = "MUSIC_U=playback-two"
	status, err := store.Status(context.Background())
	if err != nil || !status.LoggedIn || status.UserID != 99 {
		t.Fatalf("personal status after playback change: %+v %v", status, err)
	}
	st = readState(t, path)
	if st.Cookie != "MUSIC_U=personal" || st.Inherited {
		t.Fatalf("personal account changed with playback account: %+v", st)
	}
}

func TestLogoutPersistsAndNeverClearsPlayback(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{account: login.Account{LoggedIn: true, Nickname: "本机账号", UserID: 11}}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if err := store.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if cfgCookie != "MUSIC_U=playback-one" {
		t.Fatal("logout changed the playback credential")
	}
	st := readState(t, path)
	if st.Cookie != "" || st.Inherited || !st.LoggedOut {
		t.Fatalf("logout state = %+v", st)
	}
	// A restart must respect the logout and not re-inherit automatically.
	restarted, err := New(Options{Path: path, Inherit: func() string { return cfgCookie }, Client: func() (API, error) { return api, nil }})
	if err != nil {
		t.Fatal(err)
	}
	status, err := restarted.Status(context.Background())
	if err != nil || status.LoggedIn {
		t.Fatalf("restarted account re-inherited: %+v %v", status, err)
	}
	api.mu.Lock()
	last := api.lastCookie
	api.mu.Unlock()
	if last != "" {
		t.Fatalf("logout still queried playback credential: %q", last)
	}
	if cfgCookie != "MUSIC_U=playback-one" {
		t.Fatal("restart changed the playback credential")
	}
}

func TestLogoutInheritedClearsInheritedAccountAndKeepsExplicitOne(t *testing.T) {
	// An inherited account is cleared and tombstoned, so the same host cookie
	// cannot revive it after a restart.
	hostCookie := "MUSIC_U=host-playback"
	api := &fakeAPI{account: login.Account{LoggedIn: true, Nickname: "房主", UserID: 7}}
	store, path := newTestStore(t, &hostCookie, api, nil)
	cleared, err := store.LogoutInherited(context.Background())
	if err != nil || !cleared {
		t.Fatalf("inherited logout = %v, %v", cleared, err)
	}
	if hostCookie != "MUSIC_U=host-playback" {
		t.Fatal("playback credential changed")
	}
	st := readState(t, path)
	if st.Cookie != "" || st.Inherited || !st.LoggedOut {
		t.Fatalf("inherited logout state = %+v", st)
	}
	restarted, err := New(Options{Path: path, Inherit: func() string { return hostCookie }, Client: func() (API, error) { return api, nil }})
	if err != nil {
		t.Fatal(err)
	}
	status, err := restarted.Status(context.Background())
	if err != nil || status.LoggedIn {
		t.Fatalf("inherited account revived after logout: %+v %v", status, err)
	}

	// An explicitly logged-in personal account must survive a host logout.
	explicitCookie := "MUSIC_U=explicit-personal"
	api2 := &fakeAPI{
		qr:      login.QR{Key: "qr-key", Image: "data:image/png;base64,AA=="},
		check:   login.Check{Code: 803, Cookie: explicitCookie},
		account: login.Account{LoggedIn: true, Nickname: "个人收藏", UserID: 88},
	}
	hostCookie = "MUSIC_U=host-two"
	store2, path2 := newTestStore(t, &hostCookie, api2, nil)
	if _, err = store2.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err = store2.PollQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleared, err = store2.LogoutInherited(context.Background())
	if err != nil || cleared {
		t.Fatalf("explicit account logout = %v, %v", cleared, err)
	}
	st = readState(t, path2)
	if st.Cookie != explicitCookie || st.Inherited || st.LoggedOut {
		t.Fatalf("explicit account touched by host logout: %+v", st)
	}
	status, err = store2.Status(context.Background())
	if err != nil || !status.LoggedIn || status.UserID != 88 {
		t.Fatalf("explicit account lost after host logout: %+v %v", status, err)
	}
}

func TestLogoutInheritedOnClosedStoreIsNoop(t *testing.T) {
	cfgCookie := "MUSIC_U=host-playback"
	store, path := newTestStore(t, &cfgCookie, &fakeAPI{}, nil)
	before := readState(t, path)
	store.Close()
	cleared, err := store.LogoutInherited(context.Background())
	if err != nil || cleared {
		t.Fatalf("closed store logout = %v, %v", cleared, err)
	}
	after := readState(t, path)
	if before.Cookie != after.Cookie || before.LoggedOut != after.LoggedOut || before.Inherited != after.Inherited {
		t.Fatalf("closed store changed state: %+v -> %+v", before, after)
	}
}

func TestFailedPersonalSaveKeepsPreviousAccount(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:      login.QR{Key: "qr-key", Image: "data:image/png;base64,AA=="},
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=personal", Message: "ok"},
		account: login.Account{LoggedIn: true, Nickname: "个人", UserID: 99},
	}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindSaveFailed {
		t.Fatalf("unwritable personal store = %+v, %v", check, err)
	}
	store.mu.Lock()
	cookie := store.state.Cookie
	qrKey := store.qrKey
	store.mu.Unlock()
	if cookie != cfgCookie || qrKey == "" {
		t.Fatalf("failed save changed the account: %q", cookie)
	}
}

func TestLikeOnlyUpdatesAfterRealSuccess(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	now := time.Unix(1_700_000_000, 0)
	api := &fakeAPI{
		account:  login.Account{LoggedIn: true, Nickname: "账号", UserID: 42},
		likeList: []int64{1, 2},
	}
	store, _ := newTestStore(t, &cfgCookie, api, &now)
	liked, err := store.Liked(context.Background(), 1)
	if err != nil || !liked {
		t.Fatalf("liked 1 = %v, %v", liked, err)
	}
	if api.lastUID != 42 {
		t.Fatalf("uid = %d", api.lastUID)
	}
	if _, err = store.SetLike(context.Background(), "3", true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	liked, err = store.Liked(context.Background(), 3)
	if err != nil || !liked {
		t.Fatalf("liked 3 after success = %v, %v", liked, err)
	}

	api.mu.Lock()
	api.likeErr = errors.New("upstream exploit body")
	api.mu.Unlock()
	if _, err = store.SetLike(context.Background(), "3", false); err == nil {
		t.Fatal("failed like reported success")
	}
	now = now.Add(2 * time.Minute)
	liked, err = store.Liked(context.Background(), 3)
	if err != nil || !liked {
		t.Fatalf("failed like changed real state: %v, %v", liked, err)
	}

	api.mu.Lock()
	api.likeListErr = errors.New("upstream secret")
	api.mu.Unlock()
	now = now.Add(2 * time.Minute)
	if _, err = store.Liked(context.Background(), 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("likelist failure = %v", err)
	}
}

func TestQRFlowCancelExpiryAndInvalidCookie(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:    login.QR{Key: "qr-key", Image: "data:image/png;base64,AA=="},
		check: login.Check{Code: 801, Message: "请扫码"},
	}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.PollQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	// No pending key -> local expired result, no upstream call.
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 {
		t.Fatalf("poll without key = %+v %v", check, err)
	}
	if _, err = store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	store.CancelQR()
	if check, err = store.PollQR(context.Background()); err != nil || check.Code != 800 {
		t.Fatalf("cancelled poll = %+v %v", check, err)
	}

	api.mu.Lock()
	api.check = login.Check{Code: 800, Message: "二维码已过期"}
	api.mu.Unlock()
	if _, err = store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if check, err = store.PollQR(context.Background()); err != nil || check.Code != 800 {
		t.Fatalf("expired poll = %+v %v", check, err)
	}
	if check, err = store.PollQR(context.Background()); err != nil || check.Code != 800 {
		t.Fatalf("expired key not cleared: %+v %v", check, err)
	}

	// An "803" without a valid MUSIC_U cookie must not replace the account.
	api.mu.Lock()
	api.check = login.Check{Code: 803, Cookie: "untrusted", Message: "ok"}
	api.mu.Unlock()
	if _, err = store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err = store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindNoCredential {
		t.Fatalf("invalid cookie = %+v, %v", check, err)
	}
	st := readState(t, path)
	if st.Cookie != cfgCookie {
		t.Fatalf("invalid login changed account: %+v", st)
	}
}

func TestStructuresNeverExposeTheCookie(t *testing.T) {
	cfgCookie := "MUSIC_U=very-secret-personal"
	api := &fakeAPI{
		qr:      login.QR{Key: "qr", Image: "data:image/png;base64,AA=="},
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=very-secret-personal"},
		account: login.Account{LoggedIn: true, Nickname: "昵称", UserID: 7},
	}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	status, _ := store.Status(context.Background())
	check, _ := store.PollQR(context.Background())
	payload, _ := json.Marshal(struct {
		Status Status
		Check  Check
	}{status, check})
	if strings.Contains(string(payload), cfgCookie) || strings.Contains(string(payload), "very-secret") {
		t.Fatalf("cookie leaked to the UI: %s", payload)
	}
}

func TestCorruptPersonalFileIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal_account.json")
	if err := os.WriteFile(path, []byte("not-json-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := New(Options{Path: path, Inherit: func() string { return "MUSIC_U=x" }, Client: func() (API, error) { return &fakeAPI{}, nil }})
	if err == nil {
		t.Fatal("corrupt personal file accepted")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "not-json-secret" {
		t.Fatal("corrupt personal file was overwritten")
	}
}

func TestStatusCachesIdentityWithinTTL(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	now := time.Unix(1_700_000_000, 0)
	var calls int
	api := &fakeAPI{acctFn: func(cookie string) (login.Account, error) {
		calls++
		return login.Account{LoggedIn: true, Nickname: "账号", UserID: 5}, nil
	}}
	store, _ := newTestStore(t, &cfgCookie, api, &now)
	for i := 0; i < 3; i++ {
		if _, err := store.Status(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("identity checked %d times within TTL", calls)
	}
	now = now.Add(2 * time.Minute)
	if _, err := store.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("identity not revalidated after TTL: %d", calls)
	}
}

func TestExpiredAccountDoesNotClearPlayback(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	now := time.Unix(1_700_000_000, 0)
	calls := 0
	api := &fakeAPI{acctFn: func(string) (login.Account, error) {
		calls++
		return login.Account{LoggedIn: false}, nil
	}}
	store, path := newTestStore(t, &cfgCookie, api, &now)
	status, err := store.Status(context.Background())
	if err != nil || status.LoggedIn {
		t.Fatalf("expired status = %+v %v", status, err)
	}
	// A stale cookie is not re-checked on every poll.
	now = now.Add(5 * time.Second)
	if status, err = store.Status(context.Background()); err != nil || status.LoggedIn {
		t.Fatalf("second expired status = %+v %v", status, err)
	}
	if calls != 1 {
		t.Fatalf("expired identity checked %d times", calls)
	}
	if cfgCookie != "MUSIC_U=playback-one" {
		t.Fatal("expired personal account touched playback config")
	}
	st := readState(t, path)
	if st.Inherited != true || st.LoggedOut {
		t.Fatalf("expiry changed inheritance flags: %+v", st)
	}
}

func TestLikeIDValidation(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{account: login.Account{LoggedIn: true, Nickname: "账号", UserID: 42}, likeList: []int64{1}}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	for _, id := range []string{"", "-1", "0", "1.5", " 1", "1 ", "abc"} {
		if _, err := store.SetLike(context.Background(), id, true); err == nil {
			t.Fatalf("accepted invalid id %q", id)
		}
	}
	if len(api.likeCalls) != 0 {
		t.Fatalf("invalid ids reached upstream: %v", api.likeCalls)
	}
	if _, err := store.Liked(context.Background(), 0); err == nil {
		t.Fatal("accepted invalid liked id")
	}
}

func TestNotLoggedInIsTyped(t *testing.T) {
	cfgCookie := ""
	api := &fakeAPI{}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.Liked(context.Background(), 1); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("liked without login = %v", err)
	}
	if _, err := store.SetLike(context.Background(), "1", true); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("setlike without login = %v", err)
	}
}

// gatedCheckAPI blocks inside Check so a QR generation can be cancelled while
// the upstream poll is in flight.
type gatedCheckAPI struct {
	*fakeAPI
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	releaseOnce sync.Once
	check       login.Check
}

func (g *gatedCheckAPI) Check(context.Context, string) (login.Check, error) {
	g.once.Do(func() { close(g.started) })
	<-g.release
	return g.check, nil
}

func (g *gatedCheckAPI) finish() { g.releaseOnce.Do(func() { close(g.release) }) }

// gatedCreateAPI blocks inside Create so a start can be cancelled mid-flight.
type gatedCreateAPI struct {
	*fakeAPI
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	releaseOnce sync.Once
}

func (g *gatedCreateAPI) Create(ctx context.Context) (login.QR, error) {
	g.once.Do(func() { close(g.started) })
	<-g.release
	return g.fakeAPI.Create(ctx)
}

func (g *gatedCreateAPI) finish() { g.releaseOnce.Do(func() { close(g.release) }) }

// gatedAccountAPI blocks inside Account so logout/new-login can happen while a
// profile revalidation is in flight.
type gatedAccountAPI struct {
	*fakeAPI
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	releaseOnce sync.Once
}

func (g *gatedAccountAPI) Account(ctx context.Context, cookie string) (login.Account, error) {
	g.once.Do(func() { close(g.started) })
	<-g.release
	return g.fakeAPI.Account(ctx, cookie)
}

func (g *gatedAccountAPI) finish() { g.releaseOnce.Do(func() { close(g.release) }) }

// gatedLikeAPI blocks the first LikeList so an account switch can happen while
// the old account's liked list is in flight.
type gatedLikeAPI struct {
	*fakeAPI
	started     chan struct{}
	release     chan struct{}
	once        sync.Once
	releaseOnce sync.Once
	first       []int64
}

func (g *gatedLikeAPI) LikeList(ctx context.Context, cookie string, uid int64) ([]int64, error) {
	blocked := false
	g.once.Do(func() {
		blocked = true
		close(g.started)
		<-g.release
	})
	if blocked {
		return append([]int64(nil), g.first...), nil
	}
	return g.fakeAPI.LikeList(ctx, cookie, uid)
}

func (g *gatedLikeAPI) finish() { g.releaseOnce.Do(func() { close(g.release) }) }

func TestStaleQRResultCannotReplaceAccount(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedCheckAPI{
		fakeAPI: &fakeAPI{qr: login.QR{Key: "qr-1", Image: "data:image/png;base64,AA=="}},
		started: make(chan struct{}),
		release: make(chan struct{}),
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=stale-generation"},
	}
	t.Cleanup(api.finish)
	store, path := newStoreWithAPI(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	type pollResult struct {
		check Check
		err   error
	}
	done := make(chan pollResult, 1)
	go func() {
		check, err := store.PollQR(context.Background())
		done <- pollResult{check, err}
	}()
	<-api.started
	store.CancelQR()
	api.finish()
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.check.Code != 800 || result.check.Account != nil {
		t.Fatalf("stale poll returned %+v", result.check)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("stale QR replaced the account: %+v", st)
	}
}

func TestCancelledQRStartIsDiscarded(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedCreateAPI{
		fakeAPI: &fakeAPI{qr: login.QR{Key: "qr-late", Image: "data:image/png;base64,AA=="}},
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	t.Cleanup(api.finish)
	store, _ := newStoreWithAPI(t, &cfgCookie, api, nil)
	type startResult struct {
		qr  QR
		err error
	}
	done := make(chan startResult, 1)
	go func() {
		qr, err := store.StartQR(context.Background())
		done <- startResult{qr, err}
	}()
	<-api.started
	store.CancelQR()
	api.finish()
	late := <-done
	if late.err != nil {
		t.Fatal(late.err)
	}
	if late.qr.Kind != kindStale || late.qr.Image != "" {
		t.Fatalf("cancelled QR start still became pending: %+v", late.qr)
	}
	store.mu.Lock()
	key := store.qrKey
	store.mu.Unlock()
	if key != "" {
		t.Fatalf("cancelled QR start became pending: %q", key)
	}
	// The cancelled flow must not be pollable at all.
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 {
		t.Fatalf("cancelled start left a pending QR: %+v %v", check, err)
	}
}

func TestLogoutNotBlockedByInFlightQRAndDiscardsLateLogin(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedCheckAPI{
		fakeAPI: &fakeAPI{qr: login.QR{Key: "qr-1", Image: "data:image/png;base64,AA=="}},
		started: make(chan struct{}),
		release: make(chan struct{}),
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=stale-after-logout"},
	}
	t.Cleanup(api.finish)
	store, path := newStoreWithAPI(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	type pollResult struct {
		check Check
		err   error
	}
	done := make(chan pollResult, 1)
	go func() {
		check, err := store.PollQR(context.Background())
		done <- pollResult{check, err}
	}()
	<-api.started
	// Logout must not wait for the in-flight Check network call.
	logoutDone := make(chan error, 1)
	go func() { logoutDone <- store.Logout(context.Background()) }()
	select {
	case err := <-logoutDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Logout blocked by an in-flight QR poll")
	}
	api.finish()
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.check.Code != 800 || result.check.Account != nil {
		t.Fatalf("late QR result survived logout: %+v", result.check)
	}
	st := readState(t, path)
	if st.Cookie != "" || !st.LoggedOut {
		t.Fatalf("late QR result rewrote the logged-out account: %+v", st)
	}
}

func TestStatusDoesNotReportIdentityChangedDuringAccountCall(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedAccountAPI{
		fakeAPI: &fakeAPI{account: login.Account{LoggedIn: true, Nickname: "旧账号", UserID: 11}},
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	t.Cleanup(api.finish)
	store, _ := newStoreWithAPI(t, &cfgCookie, api, nil)
	statusDone := make(chan Status, 1)
	go func() {
		status, _ := store.Status(context.Background())
		statusDone <- status
	}()
	<-api.started
	if err := store.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	api.finish()
	status := <-statusDone
	if status.LoggedIn || status.UserID != 0 || status.Nickname != "" {
		t.Fatalf("stale account returned after logout: %+v", status)
	}
}

func TestLikeListInFlightCannotPopulateNewAccountCache(t *testing.T) {
	cfgCookie := "MUSIC_U=account-a"
	api := &gatedLikeAPI{
		fakeAPI: &fakeAPI{
			qr:    login.QR{Key: "qr-b", Image: "data:image/png;base64,AA=="},
			check: login.Check{Code: 803, Cookie: "MUSIC_U=account-b"},
			acctFn: func(cookie string) (login.Account, error) {
				if cookie == "MUSIC_U=account-b" {
					return login.Account{LoggedIn: true, Nickname: "账号B", UserID: 43}, nil
				}
				return login.Account{LoggedIn: true, Nickname: "账号A", UserID: 42}, nil
			},
		},
		started: make(chan struct{}),
		release: make(chan struct{}),
		first:   []int64{1, 2},
	}
	t.Cleanup(api.finish)
	store, _ := newStoreWithAPI(t, &cfgCookie, api, nil)
	if status, err := store.Status(context.Background()); err != nil || !status.LoggedIn {
		t.Fatalf("initial status = %+v %v", status, err)
	}
	type likeResult struct {
		liked bool
		err   error
	}
	oldDone := make(chan likeResult, 1)
	go func() {
		liked, err := store.Liked(context.Background(), 1)
		oldDone <- likeResult{liked, err}
	}()
	<-api.started
	// Switch accounts while the old account's liked list is in flight.
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if check, err := store.PollQR(context.Background()); err != nil || check.Code != 803 {
		t.Fatalf("new login = %+v %v", check, err)
	}
	api.finish()
	old := <-oldDone
	if old.err == nil || old.liked {
		t.Fatalf("stale liked list returned for the new account: %+v", old)
	}
	// The new account's list is empty; the old [1,2] must not be cached.
	liked, err := store.Liked(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if liked {
		t.Fatal("old account's liked cache leaked into the new account")
	}
}

func TestCloseInvalidatesPendingQR(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedCheckAPI{
		fakeAPI: &fakeAPI{qr: login.QR{Key: "qr-close", Image: "data:image/png;base64,AA=="}},
		started: make(chan struct{}),
		release: make(chan struct{}),
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=stale-after-close"},
	}
	t.Cleanup(api.finish)
	store, path := newStoreWithAPI(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	type pollResult struct {
		check Check
		err   error
	}
	done := make(chan pollResult, 1)
	go func() {
		check, err := store.PollQR(context.Background())
		done <- pollResult{check, err}
	}()
	<-api.started
	store.Close()
	api.finish()
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.check.Code != 800 || result.check.Account != nil {
		t.Fatalf("late QR result survived close: %+v", result.check)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("late QR result rewrote the account after close: %+v", st)
	}
	// No new QR may start on a closed store.
	if _, err := store.StartQR(context.Background()); err == nil {
		t.Fatal("closed store accepted a new QR")
	}
}

func TestQREventKindsDistinguishWaitingScannedAndExpired(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{qr: login.QR{Key: "qr-kind", Image: "data:image/png;base64,AA=="}}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		code int
		want string
	}{{801, kindWaiting}, {802, kindScanned}} {
		api.mu.Lock()
		api.check = login.Check{Code: step.code, Message: "上游状态"}
		api.mu.Unlock()
		check, err := store.PollQR(context.Background())
		if err != nil || check.Code != step.code || check.Kind != step.want {
			t.Fatalf("code %d = %+v, %v", step.code, check, err)
		}
	}
	api.mu.Lock()
	api.check = login.Check{Code: 800, Message: "过期"}
	api.mu.Unlock()
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindExpired {
		t.Fatalf("expired = %+v, %v", check, err)
	}
}

func TestUnverifiedCredentialIsNeverPersisted(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:      login.QR{Key: "qr-verify", Image: "data:image/png;base64,AA=="},
		check:   login.Check{Code: 803, Cookie: "MUSIC_U=unverified"},
		account: login.Account{LoggedIn: false},
	}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindVerifyFailed || check.Account != nil {
		t.Fatalf("unverified scan = %+v, %v", check, err)
	}
	st := readState(t, path)
	if st.Cookie != cfgCookie || !st.Inherited {
		t.Fatalf("unverified credential replaced the account: %+v", st)
	}
}

func TestAccountVerificationNetworkFailureIsNotSaved(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:    login.QR{Key: "qr-net", Image: "data:image/png;base64,AA=="},
		check: login.Check{Code: 803, Cookie: "MUSIC_U=network-lost"},
		acctFn: func(string) (login.Account, error) {
			return login.Account{}, errors.New("upstream detail must stay hidden")
		},
	}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Kind != kindVerifyFailed {
		t.Fatalf("verify network failure = %+v, %v", check, err)
	}
	if strings.Contains(check.Message, "upstream detail") {
		t.Fatalf("upstream detail leaked: %q", check.Message)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("failed verification replaced the account: %+v", st)
	}
}

func TestPollNetworkErrorKeepsPendingQR(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:       login.QR{Key: "qr-keep", Image: "data:image/png;base64,AA=="},
		checkErr: errors.New("网易云接口暂时无响应，请检查网络后重试"),
	}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 0 || check.Kind != kindNetwork {
		t.Fatalf("network poll = %+v, %v", check, err)
	}
	store.mu.Lock()
	key := store.qrKey
	store.mu.Unlock()
	if key == "" {
		t.Fatal("transient network failure discarded the QR key")
	}
}

func TestStartQRUpstreamFailureIsReportedByKind(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{qrErr: errors.New("网易云接口暂时无响应，请检查网络后重试")}
	store, _ := newTestStore(t, &cfgCookie, api, nil)
	qr, err := store.StartQR(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if qr.Kind != kindNetwork || qr.Image != "" {
		t.Fatalf("failed QR start = %+v", qr)
	}
	store.mu.Lock()
	key := store.qrKey
	store.mu.Unlock()
	if key != "" {
		t.Fatalf("failed QR start left a pending key: %q", key)
	}
}

func realClientStore(t *testing.T, cfgCookie string, server *httptest.Server) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "personal_account.json")
	client := &login.Client{BaseURL: server.URL, HTTP: server.Client()}
	store, err := New(Options{
		Path:    path,
		Inherit: func() string { return cfgCookie },
		Client:  func() (API, error) { return client, nil },
		Log:     func(string) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

// The real login client classifies 803-without-MUSIC_U itself, before the store
// sees a Check value. This proves the production path now ends as no_credential
// instead of looping as a network error.
func TestRealClientMissingCredentialEndsFlow(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/key":
			fmt.Fprint(w, `{"code":200,"data":{"unikey":"real-key"}}`)
		case "/login/qr/create":
			fmt.Fprint(w, `{"code":200,"data":{"qrimg":"data:image/png;base64,AA=="}}`)
		case "/login/qr/check":
			fmt.Fprint(w, `{"code":803,"cookie":"other=1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	store, path := realClientStore(t, cfgCookie, server)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindNoCredential {
		t.Fatalf("real client no-credential = %+v, %v", check, err)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("no-credential scan replaced the account: %+v", st)
	}
	store.mu.Lock()
	key := store.qrKey
	store.mu.Unlock()
	if key != "" {
		t.Fatal("terminal no-credential outcome left the QR pollable")
	}
}

func TestRealClientVerifiesBeforeSaving(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	var sawBypass, cookieInBody bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/key":
			fmt.Fprint(w, `{"code":200,"data":{"unikey":"real-key"}}`)
		case "/login/qr/create":
			fmt.Fprint(w, `{"code":200,"data":{"qrimg":"data:image/png;base64,AA=="}}`)
		case "/login/qr/check":
			fmt.Fprint(w, `{"code":803,"cookie":"MUSIC_U=real-synthetic"}`)
		case "/login/status":
			_ = r.ParseForm()
			if r.Header.Get("X-Apicache-Bypass") == "true" {
				sawBypass = true
			}
			if r.Form.Get("cookie") == "MUSIC_U=real-synthetic" {
				cookieInBody = true
			}
			fmt.Fprint(w, `{"data":{"code":200,"profile":null}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	store, path := realClientStore(t, cfgCookie, server)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 || check.Kind != kindVerifyFailed {
		t.Fatalf("real client verification = %+v, %v", check, err)
	}
	if !sawBypass || !cookieInBody {
		t.Fatalf("verification call shape: bypass=%v cookieInBody=%v", sawBypass, cookieInBody)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("unverified credential was persisted: %+v", st)
	}
}

func TestRealClientTransientFailureKeepsQR(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/qr/key":
			fmt.Fprint(w, `{"code":200,"data":{"unikey":"real-key"}}`)
		case "/login/qr/create":
			fmt.Fprint(w, `{"code":200,"data":{"qrimg":"data:image/png;base64,AA=="}}`)
		default:
			http.Error(w, "synthetic outage", http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	store, _ := realClientStore(t, cfgCookie, server)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 0 || check.Kind != kindNetwork {
		t.Fatalf("real client outage = %+v, %v", check, err)
	}
	store.mu.Lock()
	key := store.qrKey
	store.mu.Unlock()
	if key == "" {
		t.Fatal("transient failure discarded the pending QR")
	}
}

func TestLogoutSaveFailureStillCancelsPendingQR(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{qr: login.QR{Key: "qr-logout", Image: "data:image/png;base64,AA=="}}
	store, path := newTestStore(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.Logout(context.Background()); err == nil {
		t.Fatal("unwritable store reported logout success")
	}
	check, err := store.PollQR(context.Background())
	if err != nil || check.Code != 800 {
		t.Fatalf("logout failure left the QR pollable: %+v, %v", check, err)
	}
	store.mu.Lock()
	cookie := store.state.Cookie
	store.mu.Unlock()
	if cookie != cfgCookie {
		t.Fatalf("failed logout changed the account: %q", cookie)
	}
}

// gatedStartCheckAPI blocks Check and (once asked) Create independently so a
// refresh can be in flight while an older poll is still waiting for its 803.
type gatedStartCheckAPI struct {
	*fakeAPI
	gateMu        sync.Mutex
	blockCreate   bool
	checkStarted  chan struct{}
	checkRelease  chan struct{}
	createStarted chan struct{}
	createRelease chan struct{}
	checkOnce     sync.Once
	checkRelOnce  sync.Once
	createOnce    sync.Once
	createRelOnce sync.Once
	check         login.Check
}

func (g *gatedStartCheckAPI) Check(context.Context, string) (login.Check, error) {
	g.checkOnce.Do(func() { close(g.checkStarted) })
	<-g.checkRelease
	return g.check, nil
}

func (g *gatedStartCheckAPI) Create(ctx context.Context) (login.QR, error) {
	g.gateMu.Lock()
	block := g.blockCreate
	g.gateMu.Unlock()
	if !block {
		return g.fakeAPI.Create(ctx)
	}
	g.createOnce.Do(func() { close(g.createStarted) })
	<-g.createRelease
	return g.fakeAPI.Create(ctx)
}

func (g *gatedStartCheckAPI) gateCreate() {
	g.gateMu.Lock()
	g.blockCreate = true
	g.gateMu.Unlock()
}

func (g *gatedStartCheckAPI) finishCheck()  { g.checkRelOnce.Do(func() { close(g.checkRelease) }) }
func (g *gatedStartCheckAPI) finishCreate() { g.createRelOnce.Do(func() { close(g.createRelease) }) }

// A refresh must invalidate the old QR before its network call: an old poll
// that resolves with 803 while the new QR is still being created must be
// discarded instead of writing the previous credential.
func TestRefreshDuringInFlightPollCannotSaveOldCredential(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &gatedStartCheckAPI{
		fakeAPI:       &fakeAPI{qr: login.QR{Key: "qr-old", Image: "data:image/png;base64,AA=="}},
		checkStarted:  make(chan struct{}),
		checkRelease:  make(chan struct{}),
		createStarted: make(chan struct{}),
		createRelease: make(chan struct{}),
		check:         login.Check{Code: 803, Cookie: "MUSIC_U=stale-during-refresh"},
	}
	t.Cleanup(api.finishCheck)
	t.Cleanup(api.finishCreate)
	store, path := newStoreWithAPI(t, &cfgCookie, api, nil)
	if _, err := store.StartQR(context.Background()); err != nil {
		t.Fatal(err)
	}

	waitSignal := func(ch <-chan struct{}, label string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %s", label)
		}
	}

	type pollResult struct {
		check Check
		err   error
	}
	pollDone := make(chan pollResult, 1)
	go func() {
		check, err := store.PollQR(context.Background())
		pollDone <- pollResult{check, err}
	}()
	waitSignal(api.checkStarted, "the old poll to start")

	// Only the refresh Create is gated; the first StartQR above passed
	// straight through to the fake API.
	api.gateCreate()
	api.fakeAPI.mu.Lock()
	api.qr = login.QR{Key: "qr-new", Image: "data:image/png;base64,AA=="}
	api.fakeAPI.mu.Unlock()
	type startResult struct {
		qr  QR
		err error
	}
	startDone := make(chan startResult, 1)
	go func() {
		qr, err := store.StartQR(context.Background())
		startDone <- startResult{qr, err}
	}()
	waitSignal(api.createStarted, "the refresh Create")

	store.mu.Lock()
	pendingKey := store.qrKey
	store.mu.Unlock()
	if pendingKey != "" {
		t.Fatalf("refresh left the old key pending during creation: %q", pendingKey)
	}

	api.finishCheck()
	var stale pollResult
	select {
	case stale = <-pollDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the old poll result")
	}
	if stale.err != nil || stale.check.Code != 800 || stale.check.Kind != kindStale {
		t.Fatalf("old poll during refresh = %+v, %v", stale.check, stale.err)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("old poll saved a credential during refresh: %+v", st)
	}

	api.finishCreate()
	var started startResult
	select {
	case started = <-startDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the refresh result")
	}
	if started.err != nil || !strings.HasPrefix(started.qr.Image, "data:image/png;base64,") {
		t.Fatalf("refresh result = %+v, %v", started.qr, started.err)
	}
	store.mu.Lock()
	newKey := store.qrKey
	store.mu.Unlock()
	if newKey != "qr-new" {
		t.Fatalf("new QR not pending after refresh: %q", newKey)
	}
	if st := readState(t, path); st.Cookie != cfgCookie {
		t.Fatalf("refresh changed the account: %+v", st)
	}
}
