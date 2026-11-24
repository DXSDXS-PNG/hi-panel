package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"hellopanel/internal/sslcert"
	"hellopanel/internal/store"
	"hellopanel/internal/util"
)

type settingsView struct {
	PanelName   string `json:"panel_name"`
	Version     string `json:"version"`
	Listen      string `json:"listen"`
	DataDir     string `json:"data_dir"`
	WebRoot     string `json:"web_root"`
	MaxUploadMB int64  `json:"max_upload_mb"`
	TLSMode     string `json:"tls_mode"`
	Secure      bool   `json:"secure"`
	AcmeEnabled bool   `json:"acme_enabled"`
	AcmeEmail   string `json:"acme_email"`
	AcmeCA      string `json:"acme_ca"`
	AcmePath    string `json:"acme_path"`
	PlatformURL string `json:"platform_url"`
	PlatformTok string `json:"platform_token_masked"`
	PlatformOn  bool   `json:"platform_bound"`
	NginxOn     bool   `json:"nginx_enabled"`
	SessionHour int    `json:"session_hours"`
	InstalledAt string `json:"installed_at"`
	ServerTime  string `json:"server_time"`
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	installed := "—"
	bound := false
	_ = s.Store.View(func(st *store.State) error {
		if !st.Settings.InstalledAt.IsZero() {
			installed = st.Settings.InstalledAt.Format(time.RFC3339)
		}
		bound = st.Settings.PlatformBound
		return nil
	})
	v := settingsView{
		PanelName: s.Cfg.PanelName, Version: s.Version, Listen: s.Cfg.Listen,
		DataDir: s.Cfg.DataDir, WebRoot: s.Cfg.WebRoot, MaxUploadMB: s.Cfg.MaxUploadMB,
		TLSMode: s.Cfg.TLS.Mode, Secure: s.Secure,
		AcmeEnabled: s.Cfg.Acme.Enabled, AcmeEmail: s.Cfg.Acme.Email, AcmeCA: s.Cfg.Acme.CA,
		AcmePath:    s.SSL.AcmePath(),
		PlatformURL: s.Cfg.Platform.URL, PlatformTok: util.Mask(s.Cfg.Platform.Token),
		PlatformOn: bound, NginxOn: s.Cfg.Nginx.Enabled, SessionHour: s.Cfg.SessionHours,
		InstalledAt: installed, ServerTime: time.Now().Format(time.RFC3339),
	}
	ok(w, v)
}

type settingsReq struct {
	PanelName     *string `json:"panel_name"`
	AcmeEmail     *string `json:"acme_email"`
	AcmeCA        *string `json:"acme_ca"`
	PlatformURL   *string `json:"platform_url"`
	PlatformToken *string `json:"platform_token"`
}

func (s *Server) handleSettingsSave(w http.ResponseWriter, r *http.Request) {
	var req settingsReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if req.PanelName != nil {
		name := strings.TrimSpace(*req.PanelName)
		if name == "" || len([]rune(name)) > 20 {
			fail(w, http.StatusBadRequest, CodeBadRequest, "面板名称需要 1-20 个字")
			return
		}
		s.Cfg.PanelName = name
	}
	if req.AcmeEmail != nil {
		email := strings.TrimSpace(*req.AcmeEmail)
		if email != "" && (!strings.Contains(email, "@") || len(email) > 200) {
			fail(w, http.StatusBadRequest, CodeBadRequest, "邮箱格式不正确")
			return
		}
		s.Cfg.Acme.Email = email
	}
	if req.AcmeCA != nil {
		ca := strings.TrimSpace(*req.AcmeCA)
		switch ca {
		case "letsencrypt", "zerossl", "buypass", "google":
			s.Cfg.Acme.CA = ca
			s.Cfg.Acme.Server = ""
		default:
			fail(w, http.StatusBadRequest, CodeBadRequest, "不支持的证书机构")
			return
		}
	}
	platformChanged := false
	if req.PlatformURL != nil {
		url := strings.TrimSpace(*req.PlatformURL)
		if url != "" && !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			fail(w, http.StatusBadRequest, CodeBadRequest, "平台地址需要以 http:// 或 https:// 开头")
			return
		}
		if s.Cfg.Platform.URL != url {
			platformChanged = true
		}
		s.Cfg.Platform.URL = url
	}
	if req.PlatformToken != nil {
		token := strings.TrimSpace(*req.PlatformToken)
		if strings.Contains(token, "***") {
			token = s.Cfg.Platform.Token
		}
		if s.Cfg.Platform.Token != token {
			platformChanged = true
		}
		s.Cfg.Platform.Token = token
	}
	if err := s.Cfg.Save(s.CfgPath); err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "保存配置失败："+err.Error())
		return
	}
	s.SSL = sslcert.New(s.Cfg.Acme, filepath.Join(s.Cfg.DataDir, "certs"))
	if platformChanged {
		// 平台地址 / token 变化：解除旧绑定并重启心跳协程，让新激活码立即生效。
		_ = s.Store.Update(func(st *store.State) error {
			st.Settings.PlatformBound = false
			st.Settings.PlatformID = ""
			return nil
		})
		s.stopPlatformHeartbeat()
		if s.Cfg.Platform.URL != "" && s.Cfg.Platform.Token != "" {
			s.startPlatformHeartbeat()
		}
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "settings_save", "config", r, nil)
	okMsg(w, "设置已保存，面板名称等配置已生效", nil)
}
