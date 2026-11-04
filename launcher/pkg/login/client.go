// Package login talks to the launcher-owned loopback API. Cookies never appear in URLs.
package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors let callers tell a terminal QR outcome from a transient
// network problem. A scan that the upstream confirms without a usable
// credential, or an answer this client cannot interpret, must end the QR flow
// (and offer a refresh) instead of being retried forever as a "network" error.
var (
	// ErrNoCredential means 803 was reported without a usable MUSIC_U cookie.
	ErrNoCredential = errors.New("网易云未返回有效登录凭证，请重新扫码")
	// ErrBadResponse means the upstream returned an unknown QR state.
	ErrBadResponse = errors.New("扫码状态异常，请刷新二维码重试")
	// ErrMalformed means the upstream body was not the expected JSON.
	ErrMalformed = errors.New("网易云接口返回格式异常")
)

type Client struct {
	BaseURL string
	HTTP    *http.Client
}
type QR struct {
	Key   string `json:"key"`
	Image string `json:"image"`
}
type Check struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Cookie  string `json:"-"`
}
type Account struct {
	LoggedIn bool   `json:"loggedIn"`
	Nickname string `json:"nickname"`
	UserID   int64  `json:"userId"`
}

func New(port string) *Client {
	return &Client{BaseURL: "http://127.0.0.1:" + port, HTTP: &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *Client) request(ctx context.Context, path string, form url.Values, out any) error {
	if form == nil {
		form = url.Values{}
	}
	form.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	r, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("无法创建登录请求")
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// The bundled Netease API wraps every route in a 2-minute apicache whose
	// key is hostname + path + cookies and ignores the POST body. Without the
	// bypass, QR polling replays the first 801 forever (the user scans but the
	// page never advances) and /login/qr/key returns the same unikey, so a
	// "refresh" shows the old code. Account/like calls can also answer with
	// another cookie's cached response. Every call here carries per-request
	// state, so it must never be served from that cache.
	r.Header.Set("X-Apicache-Bypass", "true")
	r.Header.Set("Cache-Control", "no-store")
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return fmt.Errorf("网易云接口暂时无响应，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("网易云接口返回状态 %d，可能是网络或接口异常，请稍后重试", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out) != nil {
		return ErrMalformed
	}
	return nil
}
func (c *Client) Create(ctx context.Context) (QR, error) {
	var key struct {
		Code int `json:"code"`
		Data struct {
			Key string `json:"unikey"`
		} `json:"data"`
	}
	if err := c.request(ctx, "/login/qr/key", nil, &key); err != nil {
		return QR{}, err
	}
	if key.Code != 200 || key.Data.Key == "" {
		return QR{}, fmt.Errorf("暂时无法获取登录二维码，请稍后重试")
	}
	var image struct {
		Code int `json:"code"`
		Data struct {
			Image string `json:"qrimg"`
		} `json:"data"`
	}
	if err := c.request(ctx, "/login/qr/create", url.Values{"key": {key.Data.Key}, "qrimg": {"true"}}, &image); err != nil {
		return QR{}, err
	}
	if image.Code != 200 || !strings.HasPrefix(image.Data.Image, "data:image/png;base64,") {
		return QR{}, fmt.Errorf("二维码生成失败")
	}
	return QR{Key: key.Data.Key, Image: image.Data.Image}, nil
}
func (c *Client) Check(ctx context.Context, key string) (Check, error) {
	var r struct {
		Code   int    `json:"code"`
		Cookie string `json:"cookie"`
	}
	if err := c.request(ctx, "/login/qr/check", url.Values{"key": {key}, "noCookie": {"true"}}, &r); err != nil {
		return Check{}, err
	}
	messages := map[int]string{800: "二维码已过期，请刷新后重试", 801: "等待扫码：请用手机网易云音乐扫描二维码", 802: "已扫码，请在手机上确认登录", 803: "登录成功"}
	m, ok := messages[r.Code]
	if !ok {
		return Check{}, ErrBadResponse
	}
	if r.Code == 803 && !strings.Contains(r.Cookie, "MUSIC_U=") {
		return Check{}, ErrNoCredential
	}
	return Check{Code: r.Code, Message: m, Cookie: r.Cookie}, nil
}

// acceptedStatus treats either the modern (code) or legacy (status) success
// marker as success; anything else is an upstream failure.
func acceptedStatus(code, status int) bool { return code == 200 || status == 200 }

// LikeList asks the loopback API for the account's liked song ids. Like every
// other call here, the cookie travels only in the POST form, never in the URL.
func (c *Client) LikeList(ctx context.Context, cookie string, uid int64) ([]int64, error) {
	if !strings.Contains(cookie, "MUSIC_U=") {
		return nil, fmt.Errorf("请先登录个人账号")
	}
	if uid <= 0 {
		return nil, fmt.Errorf("个人账号信息尚未就绪")
	}
	var r struct {
		Code   int     `json:"code"`
		Status int     `json:"status"`
		IDs    []int64 `json:"ids"`
	}
	form := url.Values{"uid": {strconv.FormatInt(uid, 10)}, "cookie": {cookie}}
	if err := c.request(ctx, "/likelist", form, &r); err != nil {
		return nil, err
	}
	if !acceptedStatus(r.Code, r.Status) {
		return nil, fmt.Errorf("网易云未返回收藏列表，请稍后重试")
	}
	return r.IDs, nil
}

// Like marks or unmarks one song for the personal account.
func (c *Client) Like(ctx context.Context, cookie, id string, like bool) error {
	if !strings.Contains(cookie, "MUSIC_U=") {
		return fmt.Errorf("请先登录个人账号")
	}
	if _, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64); err != nil {
		return fmt.Errorf("歌曲编号无效")
	}
	var r struct {
		Code   int `json:"code"`
		Status int `json:"status"`
	}
	form := url.Values{"id": {id}, "like": {strconv.FormatBool(like)}, "cookie": {cookie}}
	if err := c.request(ctx, "/like", form, &r); err != nil {
		return err
	}
	if !acceptedStatus(r.Code, r.Status) {
		return fmt.Errorf("网易云收藏操作未成功，请稍后重试")
	}
	return nil
}

func (c *Client) Account(ctx context.Context, cookie string) (Account, error) {
	if cookie == "" {
		return Account{}, nil
	}
	var r struct {
		Data struct {
			Code    int `json:"code"`
			Profile *struct {
				Nickname string `json:"nickname"`
				UserID   int64  `json:"userId"`
			} `json:"profile"`
		} `json:"data"`
	}
	if err := c.request(ctx, "/login/status", url.Values{"cookie": {cookie}}, &r); err != nil {
		return Account{}, err
	}
	if r.Data.Code != 200 || r.Data.Profile == nil {
		return Account{}, nil
	}
	return Account{LoggedIn: true, Nickname: r.Data.Profile.Nickname, UserID: r.Data.Profile.UserID}, nil
}
