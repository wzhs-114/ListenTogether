// Run only on the Windows release machine. The encrypted private key belongs
// outside the repository and delivery directory. Never print private material.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"launcher/pkg/secretbox"
	"launcher/pkg/updates"
	"os"
	"strings"
)

func main() {
	path := flag.String("key", "", "DPAPI key file")
	create := flag.Bool("init", false, "create a fresh private signing key")
	out := flag.String("out", "", "output feed, signed input from stdin")
	flag.Parse()
	if *path == "" {
		panic("missing -key")
	}
	if *create {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		check(err)
		sealed, err := secretbox.Seal(hex.EncodeToString(key.Seed()))
		check(err)
		f, err := os.OpenFile(*path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		check(err)
		_, err = f.WriteString(sealed)
		check(err)
		check(f.Close())
	}
	raw, err := os.ReadFile(*path)
	check(err)
	if !strings.HasPrefix(string(raw), secretbox.Prefix) {
		panic("expected a sealed key")
	}
	plain, err := secretbox.Unseal(string(raw))
	check(err)
	seed, err := hex.DecodeString(plain)
	check(err)
	key := ed25519.NewKeyFromSeed(seed)
	fmt.Printf("%x\n", key.Public().(ed25519.PublicKey))
	if *out == "" {
		return
	}
	body, err := io.ReadAll(io.LimitReader(os.Stdin, 32001))
	check(err)
	if len(body) > 32000 || !json.Valid(body) {
		panic("invalid update manifest")
	}
	signed, err := json.Marshal(updates.Signed{Body: body, Signature: ed25519.Sign(key, body)})
	check(err)
	check(os.WriteFile(*out, signed, 0644))
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
