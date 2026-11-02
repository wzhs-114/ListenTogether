// Package login talks to the launcher-owned loopback API. Cookies never appear in URLs.
package login

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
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
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return fmt.Errorf("网易云接口暂时无响应，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("网易云接口返回状态 %d，请稍后重试", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out) != nil {
		return fmt.Errorf("网易云接口返回格式异常")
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
	messages := map[int]string{800: "二维码已过期，请刷新", 801: "请用手机网易云音乐扫码", 802: "已扫码，请在手机上确认", 803: "登录成功，Cookie 已保存"}
	m, ok := messages[r.Code]
	if !ok {
		return Check{}, fmt.Errorf("扫码状态异常，请刷新二维码重试")
	}
	if r.Code == 803 && !strings.Contains(r.Cookie, "MUSIC_U=") {
		return Check{}, fmt.Errorf("网易云未返回有效登录凭证，请重新扫码")
	}
	return Check{Code: r.Code, Message: m, Cookie: r.Cookie}, nil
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
