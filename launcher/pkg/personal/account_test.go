package personal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"launcher/pkg/login"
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
	var st state
	if err = json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	return st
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

func TestFailedPersonalSaveKeepsPreviousAccount(t *testing.T) {
	cfgCookie := "MUSIC_U=playback-one"
	api := &fakeAPI{
		qr:    login.QR{Key: "qr-key", Image: "data:image/png;base64,AA=="},
		check: login.Check{Code: 803, Cookie: "MUSIC_U=personal", Message: "ok"},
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
	if _, err := store.PollQR(context.Background()); err == nil {
		t.Fatal("unwritable personal store reported login success")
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
	if _, err = store.PollQR(context.Background()); err == nil {
		t.Fatal("invalid cookie accepted")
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
	done := make(chan error, 1)
	go func() {
		_, err := store.StartQR(context.Background())
		done <- err
	}()
	<-api.started
	store.CancelQR()
	api.finish()
	if err := <-done; err == nil {
		t.Fatal("cancelled QR start still reported success")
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
