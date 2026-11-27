// Package bililogin handles the small part of a user-confirmed Bilibili
// browser session that the room's Bilibili music source needs.
package bililogin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	LoginURL = "https://passport.bilibili.com/login?gourl=https%3A%2F%2Fwww.bilibili.com%2F"
	NavURL   = "https://api.bilibili.com/x/web-interface/nav"
)

var cookieNames = [...]string{"SESSDATA", "bili_jct", "DedeUserID", "DedeUserID__ckMd5", "buvid3", "buvid4", "b_nut", "_uuid"}

func WantedCookie(name string) bool {
	for _, candidate := range cookieNames {
		if candidate == name {
			return true
		}
	}
	return false
}

func Header(cookies map[string]string) string {
	// SESSDATA proves the login; the room's existing Bilibili search
	// also needs the device cookie issued by the official page.
	if !validValue(cookies["SESSDATA"]) || !validValue(cookies["buvid3"]) {
		return ""
	}
	var parts []string
	for _, name := range cookieNames {
		value := cookies[name]
		if validValue(value) {
			parts = append(parts, name+"="+value)
		}
	}
	return strings.Join(parts, "; ")
}

func validValue(value string) bool {
	if len(value) == 0 || len(value) > 4096 {
		return false
	}
	for i := range value {
		b := value[i]
		if b < 0x21 || b >= 0x7f || b == '"' || b == ';' || b == '\\' {
			return false
		}
	}
	return true
}

var ErrUnauthorized = errors.New("B 站没有确认登录，请重新扫码")

func Verify(ctx context.Context, cookie string) error {
	client := &http.Client{
		Timeout: 10 * time.Second,
		// Never send a session credential to a redirect target.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return verify(ctx, client, NavURL, cookie)
}

func verify(ctx context.Context, client *http.Client, endpoint, cookie string) error {
	if cookie == "" {
		return ErrUnauthorized
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Cookie", cookie)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Referer", "https://www.bilibili.com/")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("B 站账号核验接口暂不可用")
	}
	var result struct {
		Code int `json:"code"`
		Data struct {
			IsLogin bool  `json:"isLogin"`
			MID     int64 `json:"mid"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 128<<10)).Decode(&result); err != nil {
		return err
	}
	if result.Code == -101 || (result.Code == 0 && (!result.Data.IsLogin || result.Data.MID <= 0)) {
		return ErrUnauthorized
	}
	if result.Code != 0 {
		return errors.New("B 站账号核验接口暂不可用")
	}
	return nil
}
