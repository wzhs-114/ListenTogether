package secretbox

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestCurrentUserDPAPI(t *testing.T) {
	if string(entropy) != "ListenTogether.MusicParty.v1" {
		t.Fatal("the original DPAPI entropy bytes are required to open older vaults")
	}
	for _, plain := range []string{"", "MUSIC_U=test-only", "管理密码 🌙", Prefix + "literal-password"} {
		sealed, err := Seal(plain)
		if err != nil {
			t.Fatal(err)
		}
		if plain == "" && sealed != "" || plain != "" && (!strings.HasPrefix(sealed, Prefix) || strings.Contains(sealed, plain)) {
			t.Fatal("wrong envelope")
		}
		if got, err := Unseal(sealed); err != nil || got != plain {
			t.Fatal("DPAPI round trip failed:", err)
		}
	}
	sealed, err := Seal("test-password")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, Prefix))
	if err != nil {
		t.Fatal(err)
	}
	cipher[len(cipher)-1] ^= 1
	for _, bad := range []string{Prefix, Prefix + "!", Prefix + base64.RawStdEncoding.EncodeToString(cipher)} {
		if got, err := Unseal(bad); got != "" || !errors.Is(err, ErrUnseal) {
			t.Fatal("damaged envelope accepted")
		}
	}
}

// A valid DPAPI blob protected in a different protection context exercises
// the native error path without needing a second PC or another user's keys.
func TestDifferentProtectionContext(t *testing.T) {
	buf := []byte("synthetic-foreign-cookie")
	defer clear(buf)
	in, other := blob(buf), blob([]byte("MusicParty.test.other-context"))
	var protected windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, &other, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &protected); err != nil {
		t.Fatal(err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(protected.Data)))
	foreign := Prefix + base64.RawStdEncoding.EncodeToString(unsafe.Slice(protected.Data, protected.Size))
	if got, err := Unseal(foreign); got != "" || !errors.Is(err, ErrUnseal) || !strings.Contains(err.Error(), "请重新扫码") {
		t.Fatal("foreign DPAPI context was not reported safely")
	}
}
