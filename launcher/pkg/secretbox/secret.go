// Package secretbox protects credentials at the boundary between runtime values
// and the local Windows user's profile files.
package secretbox

import (
	"encoding/base64"
	"errors"
	"strings"
)

const Prefix = "dpapi:v1:"

var ErrUnseal = errors.New("检测到本机无法解密的账号凭证（该配置可能来自其他电脑或 Windows 账户），请重新扫码登录或重设管理员密码")

// Seal takes a runtime value, not a serialized field. Even a password whose
// literal text starts with Prefix is a password and must be protected.
func Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	buf := []byte(plain)
	defer clear(buf)
	cipher, err := protect(buf)
	if err != nil {
		return "", err
	}
	return Prefix + base64.RawStdEncoding.EncodeToString(cipher), nil
}

// Unseal accepts both old plaintext fields and v1 envelopes. A damaged
// envelope must never be mistaken for a usable cookie or password.
func Unseal(stored string) (string, error) {
	body, sealed := strings.CutPrefix(stored, Prefix)
	if !sealed {
		return stored, nil
	}
	cipher, err := base64.RawStdEncoding.Strict().DecodeString(body)
	if err != nil || len(cipher) == 0 || strings.ContainsAny(body, "\r\n") {
		return "", ErrUnseal
	}
	return unprotect(cipher)
}
