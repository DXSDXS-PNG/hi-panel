// Package config 负责面板配置的加载、默认值与持久化。
//
// 配置文件默认位于 /etc/hello-panel/config.json，权限 0600。
// 首次启动若文件不存在，会自动写入一份带随机默认值的配置。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"hellopanel/internal/util"
)

// TLS 配置面板自身 HTTPS。selfsigned 会自动生成自签证书（推荐，小白可直接用）。
type TLS struct {
	Mode string `json:"mode"` // selfsigned | file | off
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// Nginx 站点管理相关路径，启动时会自动探测最常见的两种发行版布局。
type Nginx struct {
	Enabled        bool   `json:"enabled"`
	Binary         string `json:"binary"`
	ConfDir        string `json:"conf_dir"`        // 主配置目录，例如 /etc/nginx
	SitesAvailable string `json:"sites_available"` // Debian 系
	SitesEnabled   string `json:"sites_enabled"`   // Debian 系
	ConfD          string `json:"confd"`           // RHEL 系
	User           string `json:"user"`            // nginx 运行用户
	ReloadCmd      string `json:"reload_cmd"`      // 默认 nginx -s reload
	LogDir         string `json:"log_dir"`         // /var/log/nginx
}

// Acme 免费证书模块配置。证书在用户服务器本地申请，不经过平台。
type Acme struct {
	Enabled bool   `json:"enabled"`
	Email   string `json:"email"`
	CA      string `json:"ca"`     // letsencrypt | zerossl
	Server  string `json:"server"` // 可选，自定义 ACME 目录 URL
	Home    string `json:"home"`   // acme.sh 安装目录，默认 /root/.acme.sh
	Webroot string `json:"webroot"`
}

// Platform 平台侧激活绑定（路径 A）。留空表示纯本地模式，不向任何地方上报。
type Platform struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// AI 是 AI 助手接入配置；当前预留 DeepSeek（OpenAI 兼容接口）。
type AI struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	APIKey   string `json:"api_key"`
}

// Config 是面板的全部可配置项。
type Config struct {
	PanelName      string         `json:"panel_name"`
	Listen         string         `json:"listen"`
	DataDir        string         `json:"data_dir"`
	StatePath      string         `json:"state_path"`
	WebRoot        string         `json:"web_root"` // 一键建站的默认网站根目录
	AllowedRoots   []string       `json:"allowed_roots"`
	MaxUploadMB    int64          `json:"max_upload_mb"`
	SessionHours   int            `json:"session_hours"`
	IdleMinutes    int            `json:"idle_minutes,omitempty"`
	BackupTime     string         `json:"backup_time,omitempty"`
	BackupDisabled bool           `json:"backup_disabled,omitempty"`
	AllowedIPs     []string       `json:"allowed_ips,omitempty"`
	SecurityPath   string         `json:"security_path,omitempty"`
	TrustedProxies []string       `json:"trusted_proxies,omitempty"`
	TLS            TLS            `json:"tls"`
	Nginx          Nginx          `json:"nginx"`
	Acme           Acme           `json:"acme"`
	Platform       Platform       `json:"platform"`
	AI             AI             `json:"ai"`
	UpdateURL      string         `json:"update_url,omitempty"`
	StoreURL       string         `json:"store_url,omitempty"`
	Extra          map[string]any `json:"extra,omitempty"`
}

// Default 返回一份可直接运行的默认配置（Linux 生产布局）。
func Default() Config {
	name := "Hi Panel"
	if runtime.GOOS == "windows" {
		wd, _ := os.Getwd()
		return Config{
			PanelName:    name,
			Listen:       "127.0.0.1:8888",
			DataDir:      filepath.Join(wd, ".dev", "data"),
			StatePath:    filepath.Join(wd, ".dev", "data", "state.json"),
			WebRoot:      filepath.Join(wd, ".dev", "wwwroot"),
			AllowedRoots: []string{wd},
			MaxUploadMB:  1024,
			SessionHours: 24,
			TLS:          TLS{Mode: "off"},
			Nginx: Nginx{
				Enabled:   false,
				Binary:    "nginx",
				ConfDir:   "/etc/nginx",
				User:      "www-data",
				ReloadCmd: "nginx -s reload",
				LogDir:    "/var/log/nginx",
			},
			Acme:      Acme{Enabled: false, CA: "letsencrypt", Home: "/root/.acme.sh"},
			Platform:  Platform{},
			AI:        AI{Provider: "deepseek", BaseURL: "https://api.deepseek.com", Model: "deepseek-chat"},
			UpdateURL: "https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/update.json",
			StoreURL:  "https://linux.hi.cn/store/catalog.json",
		}
	}
	return Config{
		PanelName:      name,
		Listen:         "0.0.0.0:8888",
		DataDir:        "/var/lib/hello-panel",
		StatePath:      "/var/lib/hello-panel/state.json",
		WebRoot:        "/www/wwwroot",
		AllowedRoots:   []string{"/"},
		MaxUploadMB:    2048,
		SessionHours:   24,
		IdleMinutes:    120,
		BackupTime:     "03:45",
		TrustedProxies: []string{"127.0.0.1", "::1"},
		TLS:            TLS{Mode: "selfsigned"},
		Nginx: Nginx{
			Enabled:        true,
			Binary:         "nginx",
			ConfDir:        "/etc/nginx",
			SitesAvailable: "/etc/nginx/sites-available",
			SitesEnabled:   "/etc/nginx/sites-enabled",
			ConfD:          "/etc/nginx/conf.d",
			User:           "www-data",
			ReloadCmd:      "nginx -s reload",
			LogDir:         "/var/log/nginx",
		},
		Acme: Acme{
			Enabled: true,
			CA:      "letsencrypt",
			Home:    "/root/.acme.sh",
			Webroot: "/www/wwwroot",
		},
		Platform:  Platform{},
		AI:        AI{Provider: "deepseek", BaseURL: "https://api.deepseek.com", Model: "deepseek-chat"},
		UpdateURL: "https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/update.json",
		StoreURL:  "https://linux.hi.cn/store/catalog.json",
	}
}

// Load 读取配置；文件不存在时生成默认配置并落盘。
// 返回的路径为实际使用的配置文件路径。
func Load(path string) (*Config, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	c := Default()
	data, err := os.ReadFile(abs)
	if errors.Is(err, os.ErrNotExist) {
		if err := c.Save(abs); err != nil {
			return nil, fmt.Errorf("生成默认配置失败：%w", err)
		}
		return &c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取配置失败：%w", err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("配置文件格式错误（%s）：%w", abs, err)
	}
	c.normalize()
	if err := os.Chmod(abs, 0o600); err != nil && runtime.GOOS != "windows" {
		return nil, fmt.Errorf("配置文件权限修正失败：%w", err)
	}
	return &c, nil
}

// DefaultPath 返回默认配置路径，可用环境变量覆盖（便于测试与容器部署）。
func DefaultPath() string {
	if p := strings.TrimSpace(os.Getenv("HELLO_PANEL_CONFIG")); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(".dev", "config.json")
	}
	return "/etc/hello-panel/config.json"
}

// normalize 补齐用户手写配置时可能漏掉的字段，并做基础安全检查。
func (c *Config) normalize() {
	def := Default()
	if strings.TrimSpace(c.PanelName) == "" {
		c.PanelName = def.PanelName
	}
	if strings.TrimSpace(c.Listen) == "" {
		c.Listen = def.Listen
	}
	if strings.TrimSpace(c.DataDir) == "" {
		c.DataDir = def.DataDir
	}
	if strings.TrimSpace(c.StatePath) == "" {
		c.StatePath = filepath.Join(c.DataDir, "state.json")
	}
	if strings.TrimSpace(c.WebRoot) == "" {
		c.WebRoot = def.WebRoot
	}
	if len(c.AllowedRoots) == 0 {
		c.AllowedRoots = def.AllowedRoots
	}
	for i := range c.AllowedRoots {
		if abs, err := filepath.Abs(c.AllowedRoots[i]); err == nil {
			c.AllowedRoots[i] = abs
		}
	}
	if c.MaxUploadMB <= 0 {
		c.MaxUploadMB = def.MaxUploadMB
	}
	if c.SessionHours <= 0 {
		c.SessionHours = def.SessionHours
	}
	if c.IdleMinutes <= 0 {
		c.IdleMinutes = def.IdleMinutes
	}
	if strings.TrimSpace(c.BackupTime) == "" {
		c.BackupTime = "03:45"
	}
	if len(c.TrustedProxies) == 0 {
		c.TrustedProxies = def.TrustedProxies
	}
	if strings.TrimSpace(c.AI.Provider) == "" {
		c.AI.Provider = "deepseek"
	}
	if strings.TrimSpace(c.AI.BaseURL) == "" {
		c.AI.BaseURL = "https://api.deepseek.com"
	}
	if strings.TrimSpace(c.AI.Model) == "" {
		c.AI.Model = "deepseek-chat"
	}
	switch c.TLS.Mode {
	case "", "selfsigned", "file", "off":
		if c.TLS.Mode == "" {
			c.TLS.Mode = "selfsigned"
		}
	default:
		c.TLS.Mode = "selfsigned"
	}
	if strings.TrimSpace(c.Nginx.Binary) == "" {
		c.Nginx.Binary = "nginx"
	}
	if strings.TrimSpace(c.Nginx.ConfDir) == "" {
		c.Nginx.ConfDir = "/etc/nginx"
	}
	if strings.TrimSpace(c.Nginx.ReloadCmd) == "" {
		c.Nginx.ReloadCmd = "nginx -s reload"
	}
	if strings.TrimSpace(c.Nginx.LogDir) == "" {
		c.Nginx.LogDir = "/var/log/nginx"
	}
	if strings.TrimSpace(c.Acme.CA) == "" {
		c.Acme.CA = "letsencrypt"
	}
	if strings.TrimSpace(c.Acme.Home) == "" {
		c.Acme.Home = "/root/.acme.sh"
	}
	if strings.TrimSpace(c.Acme.Webroot) == "" {
		c.Acme.Webroot = c.WebRoot
	}
	if strings.TrimSpace(c.UpdateURL) == "" {
		c.UpdateURL = def.UpdateURL
	} else if strings.EqualFold(strings.TrimSpace(c.UpdateURL), "off") {
		c.UpdateURL = ""
	}
	if strings.TrimSpace(c.StoreURL) == "" {
		c.StoreURL = def.StoreURL
	} else if strings.EqualFold(strings.TrimSpace(c.StoreURL), "off") {
		c.StoreURL = ""
	}
}

// Save 原子写入配置文件（0600）。
func (c *Config) Save(path string) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return util.WriteFileAtomic(abs, data, 0o600)
}
