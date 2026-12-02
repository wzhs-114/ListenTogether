//go:build !windows

package secretbox

import "errors"

// No portable key and no plaintext fallback. Empty settings remain writable.
func protect([]byte) ([]byte, error) {
	return nil, errors.New("保存账号凭证需要 Windows DPAPI，未写入明文")
}

func unprotect([]byte) (string, error) { return "", ErrUnseal }
