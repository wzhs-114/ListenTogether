package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
}

func GetBaseDir() string {
	exePath, err := os.Executable()
	if err == nil {
		return filepath.Dir(exePath)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".musicparty")
}

func GetConfigPath() string {
	return filepath.Join(GetBaseDir(), "launcher_config.json")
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

func Read(path string) (*AppConfig, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("无法读取配置文件")
	}
	if json.Unmarshal(data, cfg) != nil {
		return nil, fmt.Errorf("配置文件损坏，请从 launcher_config.json.bak 恢复")
	}
	return cfg, nil
}
func LoadConfig() *AppConfig {
	cfg, err := Read(GetConfigPath())
	if err != nil {
		return Defaults()
	}
	return cfg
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
func (c *AppConfig) Save() error { return c.SaveTo(GetConfigPath()) }

// SaveWithoutNetease persists this configuration with the host playback
// credential removed and scrubs the same field from the automatic backup, so
// logging out does not leave a usable old cookie in launcher_config.json.bak.
// Every other setting (chat, queue, room, ports, ...) is preserved.
//
// A malformed original is never overwritten: it is reported so the user can
// restore a backup first, exactly like SaveTo.
func (c *AppConfig) SaveWithoutNetease(path string) error {
	next := *c
	next.NeteaseCookie = ""
	if err := next.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("无法创建配置目录")
	}
	old, err := os.ReadFile(path)
	switch {
	case err == nil:
		if !json.Valid(old) {
			return fmt.Errorf("原配置损坏，已保留原文件，请先恢复备份")
		}
		var previous AppConfig
		if json.Unmarshal(old, &previous) != nil {
			return fmt.Errorf("原配置无法识别，已保留原文件")
		}
		previous.NeteaseCookie = ""
		data, marshalErr := json.MarshalIndent(&previous, "", "  ")
		if marshalErr != nil {
			return fmt.Errorf("无法备份配置，未保存修改")
		}
		if writeErr := os.WriteFile(path+".bak", data, 0600); writeErr != nil {
			return fmt.Errorf("无法备份配置，未保存修改")
		}
	case !os.IsNotExist(err):
		return fmt.Errorf("无法读取原配置，未保存修改")
	}
	// An older backup may still hold a previous cookie; scrub it as well.
	if backup, readErr := os.ReadFile(path + ".bak"); readErr == nil && json.Valid(backup) {
		var previous AppConfig
		if json.Unmarshal(backup, &previous) == nil && previous.NeteaseCookie != "" {
			previous.NeteaseCookie = ""
			scrubbed, marshalErr := json.MarshalIndent(&previous, "", "  ")
			if marshalErr == nil {
				if writeErr := os.WriteFile(path+".bak", scrubbed, 0600); writeErr != nil {
					return fmt.Errorf("无法清除备份中的登录凭证，请检查目录权限")
				}
			}
		}
	}
	data, err := json.MarshalIndent(&next, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return fmt.Errorf("无法写入临时配置")
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		return fmt.Errorf("无法替换配置文件")
	}
	return nil
}

// SaveTo preserves the last valid config; a malformed original is never overwritten.
func (c *AppConfig) SaveTo(path string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("无法创建配置目录")
	}
	old, err := os.ReadFile(path)
	if err == nil {
		if !json.Valid(old) {
			return fmt.Errorf("原配置损坏，已保留原文件，请先恢复备份")
		}
		if err = os.WriteFile(path+".bak", old, 0600); err != nil {
			return fmt.Errorf("无法备份配置，未保存修改")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("无法读取原配置，未保存修改")
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return fmt.Errorf("无法写入临时配置")
	}
	if err = os.Rename(path+".tmp", path); err != nil {
		// A failed save must not leave a new playback credential behind in a
		// staging file. The previous config and its backup remain recoverable.
		_ = os.Remove(path + ".tmp")
		return fmt.Errorf("无法替换配置文件")
	}
	return nil
}
