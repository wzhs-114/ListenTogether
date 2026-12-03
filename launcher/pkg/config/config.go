package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"launcher/pkg/profile"
)

type AppConfig struct {
	// Server Settings
	ServerIP   string `json:"serverIp"`
	ServerPort string `json:"serverPort"`
	BaseURL    string `json:"baseUrl"`

	// App General
	AdminPassword string `json:"adminPassword"`
	AuthorName    string `json:"authorName"`
	BackWords     string `json:"backWords"`

	// Netease
	NeteaseCookie  string `json:"neteaseCookie"`
	NeteaseQuality string `json:"neteaseQuality"`
	NeteaseEnabled bool   `json:"neteaseEnabled"`
	NeteaseAPIPort string `json:"neteaseApiPort"`

	// Bilibili
	BiliCookie      string `json:"biliCookie"`
	BilibiliEnabled bool   `json:"bilibiliEnabled"`

	// Queue Settings
	QueueMaxSize      int `json:"queueMaxSize"`
	QueueHistorySize  int `json:"queueHistorySize"`
	QueueMaxUserSongs int `json:"queueMaxUserSongs"`

	// Player Settings
	MaxPlaylistImportSize int `json:"maxPlaylistImportSize"`

	// Chat Settings
	ChatMaxHistorySize   int `json:"chatMaxHistorySize"`
	ChatMinIntervalMs    int `json:"chatMinIntervalMs"`
	ChatMaxMessageLength int `json:"chatMaxMessageLength"`

	// Cache Settings
	CacheMaxSize string `json:"cacheMaxSize"`

	// Auth Settings
	AuthRateLimitEnabled bool `json:"authRateLimitEnabled"`
	AuthMaxAttempts      int  `json:"authMaxAttempts"`
	AuthWindowSeconds    int  `json:"authWindowSeconds"`
	AuthBlockDuration    int  `json:"authBlockDuration"`

	// Launcher Settings
	AutoStart   bool `json:"autoStart"`
	OpenOnStart bool `json:"openOnStart"`

	// Unreadable envelopes stay out of the runtime fields and the Wails response.
	locked [3]string
}

func GetBaseDir() string {
	exePath, err := os.Executable()
	if err == nil {
		return filepath.Dir(exePath)
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".listentogether")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		previous := filepath.Join(home, ".musicparty")
		if info, err := os.Stat(previous); err == nil && info.IsDir() {
			return previous // Retain the existing fallback if the executable cannot be located.
		}
	}
	return dir
}

func GetConfigPath() string {
	dir := profile.SharedDir()
	if dir == "" {
		dir = GetBaseDir()
	}
	return filepath.Join(dir, profile.Config)
}

func Defaults() *AppConfig {
	return &AppConfig{
		ServerIP:              "0.0.0.0",
		ServerPort:            "8080",
		BaseURL:               "http://localhost:8080",
		AdminPassword:         "",
		AuthorName:            "ThorNex",
		BackWords:             "THORNEX",
		NeteaseQuality:        "exhigh",
		NeteaseEnabled:        true,
		NeteaseAPIPort:        "3000",
		BilibiliEnabled:       true,
		QueueMaxSize:          1000,
		QueueHistorySize:      50,
		QueueMaxUserSongs:     100,
		MaxPlaylistImportSize: 100,
		ChatMaxHistorySize:    1000,
		ChatMinIntervalMs:     1000,
		ChatMaxMessageLength:  200,
		CacheMaxSize:          "1GB",
		AuthRateLimitEnabled:  true,
		AuthMaxAttempts:       5,
		AuthWindowSeconds:     60,
		AuthBlockDuration:     300,
		AutoStart:             false,
		OpenOnStart:           true,
	}
}

func (c *AppConfig) Validate() error {
	for _, p := range []string{c.ServerPort, c.NeteaseAPIPort} {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("端口必须是 1–65535 的整数")
		}
	}
	if c.ServerPort == c.NeteaseAPIPort {
		return fmt.Errorf("听歌页面与网易云接口需要使用不同端口")
	}
	if net.ParseIP(c.ServerIP) == nil {
		return fmt.Errorf("监听地址需要填写有效 IP，例如 0.0.0.0")
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("访问地址需要是完整的 http 或 https 地址")
	}
	return nil
}
