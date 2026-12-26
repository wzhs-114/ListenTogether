package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"launcher/pkg/gateway"
	"launcher/pkg/profile"
	"launcher/pkg/updates"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Unsigned development builds and isolated test installs never poll GitHub.
var releaseVersion, updatePublicKey string

func releaseUpdater() *updates.Manager {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "ListenTogether.exe") || profile.Isolated() || releaseVersion == "" {
		return nil
	}
	key, err := hex.DecodeString(updatePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	transport := &http.Transport{Proxy: func(req *http.Request) (*url.URL, error) { return gateway.FriendProxy(req.URL) }, DisableCompression: true}
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := strings.ToLower(req.URL.Hostname())
		if len(via) > 5 || req.URL.Scheme != "https" || req.URL.User != nil || (host != "github.com" && !strings.HasSuffix(host, ".githubusercontent.com")) {
			return errors.New("无效的更新地址")
		}
		return nil
	}}
	return &updates.Manager{Key: key, Version: releaseVersion, Exe: exe, Client: client}
}
func (a *App) GetUpdateVersion() string {
	if a.updater == nil {
		return ""
	}
	return a.updater.Version
}
func (a *App) CheckForUpdate(download bool) (updates.Result, error) {
	if a.updater == nil {
		return updates.Result{}, errors.New("此构建未启用在线更新")
	}
	return a.updater.Check(download)
}
func (a *App) CancelUpdate() {
	if a.updater != nil {
		a.updater.Cancel()
	}
}
