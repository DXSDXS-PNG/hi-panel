package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hellopanel/internal/sites"
	"hellopanel/internal/sslcert"
	"hellopanel/internal/store"
)

type certView struct {
	Domain    string `json:"domain"`
	CA        string `json:"ca"`
	Method    string `json:"method"`
	IssuedAt  string `json:"issued_at"`
	ExpireAt  string `json:"expire_at"`
	DaysLeft  int    `json:"days_left"`
	AutoRenew bool   `json:"auto_renew"`
	FailCount int    `json:"fail_count"`
	LastError string `json:"last_error,omitempty"`
	Installed bool   `json:"installed"`
	InUse     bool   `json:"in_use"`
}

func (s *Server) handleSSLStatus(w http.ResponseWriter, r *http.Request) {
	avail, hint := s.SSL.Available()
	var certs []certView
	var domains []map[string]any
	_ = s.Store.View(func(st *store.State) error {
		for _, c := range st.Certs {
			certPath := filepath.Join(s.SSL.CertDir(), c.Domain, "fullchain.pem")
			_, statErr := os.Stat(certPath)
			days := 0
			if !c.ExpireAt.IsZero() {
				days = int(time.Until(c.ExpireAt).Hours() / 24)
			}
			inUse := false
			if site := store.FindSite(st, c.Domain); site != nil && site.SSL {
				inUse = true
			}
			certs = append(certs, certView{
				Domain: c.Domain, CA: c.CA, Method: c.Method,
				IssuedAt: c.IssuedAt.Format(time.RFC3339), ExpireAt: c.ExpireAt.Format(time.RFC3339),
				DaysLeft: days, AutoRenew: c.AutoRenew, FailCount: c.FailCount,
				LastError: c.LastError, Installed: statErr == nil, InUse: inUse,
			})
		}
		for _, site := range st.Sites {
			domains = append(domains, map[string]any{
				"domain": site.Domain, "root": site.RootPath,
				"ssl": site.SSL, "enabled": site.Enabled,
				"cert_days": certDays(st, site.Domain),
			})
		}
		return nil
	})
	ok(w, map[string]any{
		"available":      avail,
		"hint":           hint,
		"acme_installed": s.SSL.AcmePath() != "",
		"acme_path":      s.SSL.AcmePath(),
		"email":          s.Cfg.Acme.Email,
		"ca":             s.Cfg.Acme.CA,
		"ca_options":     sslcert.CAOptions(),
		"certs":          certs,
		"domains":        domains,
		"renew_policy":   "证书到期前 30 天自动续签；连续失败 3 次会在首页提示",
	})
}

func certDays(st *store.State, domain string) int {
	c := store.FindCert(st, domain)
	if c == nil || c.ExpireAt.IsZero() {
		return -1
	}
	return int(time.Until(c.ExpireAt).Hours() / 24)
}

type issueReq struct {
	Domain  string `json:"domain"`
	Method  string `json:"method"`
	CA      string `json:"ca"`
	Webroot string `json:"webroot"`
}

func (s *Server) handleSSLIssue(w http.ResponseWriter, r *http.Request) {
	var req issueReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if err := sites.ValidateDomain(req.Domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	if req.Method == "" {
		req.Method = "http01"
	}
	if req.CA != "" {
		ca := strings.ToLower(strings.TrimSpace(req.CA))
		switch ca {
		case "letsencrypt", "zerossl", "buypass", "google":
		default:
			fail(w, http.StatusBadRequest, CodeBadRequest, "不支持的证书机构")
			return
		}
		if s.Cfg.Acme.CA != ca {
			s.Cfg.Acme.CA = ca
			s.Cfg.Acme.Server = ""
			if err := s.Cfg.Save(s.CfgPath); err != nil {
				fail(w, http.StatusInternalServerError, CodeInternal, "保存证书机构设置失败："+err.Error())
				return
			}
			s.SSL = sslcert.New(s.Cfg.Acme, filepath.Join(s.Cfg.DataDir, "certs"))
		}
	}
	if ok, msg := s.SSL.Available(); !ok {
		fail(w, http.StatusBadRequest, CodeFeatureOff, msg)
		return
	}

	var site store.Site
	found := false
	var lastApply time.Time
	var existing *store.Cert
	_ = s.Store.View(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			site = *v
			found = true
		}
		lastApply = st.SSLApply[req.Domain]
		if c := store.FindCert(st, req.Domain); c != nil {
			cp := *c
			existing = &cp
		}
		return nil
	})
	if !found {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请先在「网站」里创建这个域名的站点，再申请证书")
		return
	}
	// 成功签发后同一域名 24 小时内不再申请，避免打爆 CA 配额；
	// 失败时只做 5 分钟冷却，方便用户修正 DNS/防火墙后立即重试。
	if time.Since(lastApply) < 24*time.Hour {
		left := 24*time.Hour - time.Since(lastApply)
		fail(w, http.StatusTooManyRequests, CodeTooMany,
			fmt.Sprintf("同一域名 24 小时内只能成功申请一次，请在 %d 小时后再试（避免触发 CA 限流）", int(left.Hours())+1))
		return
	}
	if existing != nil && existing.FailCount > 0 && existing.LastTryAt != nil {
		if since := time.Since(*existing.LastTryAt); since < 5*time.Minute {
			fail(w, http.StatusTooManyRequests, CodeTooMany,
				fmt.Sprintf("上次申请失败，请 %d 分钟后再试", int((5*time.Minute-since).Minutes())+1))
			return
		}
	}
	webroot := strings.TrimSpace(req.Webroot)
	if webroot == "" {
		webroot = site.RootPath
	}
	if st, err := os.Stat(webroot); err != nil || !st.IsDir() {
		fail(w, http.StatusBadRequest, CodeBadRequest, "网站根目录不存在："+webroot)
		return
	}

	ca := strings.ToLower(strings.TrimSpace(req.CA))
	if ca == "" {
		ca = s.Cfg.Acme.CA
	}
	cur := s.current(r)
	certPath, keyPath, expire, log, err := s.SSL.Issue(req.Domain, req.Method, webroot)
	if err != nil {
		s.Audit.Log(store.AuditEntry{
			Time: time.Now(), User: cur.user.Username, Action: "ssl_issue",
			Target: req.Domain, IP: s.clientIP(r), OK: false, Msg: err.Error(),
		})
		_ = s.Store.Update(func(state *store.State) error {
			now := time.Now()
			c := store.FindCert(state, req.Domain)
			if c == nil {
				state.Certs = append(state.Certs, store.Cert{
					Domain: req.Domain, CA: ca, Method: req.Method,
					AutoRenew: true, FailCount: 1, LastError: err.Error(),
					IssuedAt: now, LastTryAt: &now,
				})
			} else {
				c.FailCount++
				c.LastError = err.Error()
				c.CA = ca
				c.LastTryAt = &now
			}
			return nil
		})
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), map[string]any{"log": log})
		return
	}

	days := sslcert.FormatDaysLeft(expire)
	warning := ""
	if err := s.applySiteSSL(req.Domain); err != nil {
		warning = "证书已签发，但自动启用 HTTPS 失败：" + err.Error() + "，请到「网站」里手动检查配置"
	}
	_ = s.Store.Update(func(state *store.State) error {
		c := store.FindCert(state, req.Domain)
		if c == nil {
			c = &store.Cert{Domain: req.Domain, AutoRenew: true}
			state.Certs = append(state.Certs, *c)
			c = &state.Certs[len(state.Certs)-1]
		}
		now := time.Now()
		state.SSLApply[req.Domain] = now
		c.CA = ca
		c.Method = req.Method
		c.IssuedAt = now
		c.ExpireAt = expire
		c.CertPath = certPath
		c.KeyPath = keyPath
		c.FailCount = 0
		c.LastError = ""
		c.LastTryAt = &now
		return nil
	})
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: cur.user.Username, Action: "ssl_issue",
		Target: req.Domain, IP: s.clientIP(r), OK: true,
	})
	okMsg(w, fmt.Sprintf("证书申请成功，有效期还剩 %d 天", days), map[string]any{
		"domain": req.Domain, "expire_at": expire.Format(time.RFC3339),
		"days_left": days, "log": log, "warning": warning,
	})
}

// applySiteSSL 用已安装的证书重新生成站点配置并启用 443。
func (s *Server) applySiteSSL(domain string) error {
	var site store.Site
	found := false
	_ = s.Store.View(func(st *store.State) error {
		if v := store.FindSite(st, domain); v != nil {
			site = *v
			found = true
		}
		return nil
	})
	if !found {
		return errors.New("站点不存在")
	}
	certDir := filepath.Join(s.SSL.CertDir(), domain)
	certPath := filepath.Join(certDir, "fullchain.pem")
	keyPath := filepath.Join(certDir, "key.pem")
	if _, err := os.Stat(certPath); err != nil {
		return errors.New("证书文件不存在，请重新申请")
	}
	p := sites.Params{
		Domain: site.Domain, RootPath: site.RootPath, Type: site.Type,
		ProxyTo: site.ProxyTo, PHPVersion: site.PHPVersion, Template: site.Template,
		Custom: site.Custom, SSL: true, CertPath: certPath, KeyPath: keyPath,
	}
	if err := s.Sites.Update(p); err != nil {
		return err
	}
	return s.Store.Update(func(st *store.State) error {
		if v := store.FindSite(st, domain); v != nil {
			v.SSL = true
		}
		return nil
	})
}

type renewReq struct {
	Domain string `json:"domain"`
	Force  bool   `json:"force"`
}

func (s *Server) handleSSLRenew(w http.ResponseWriter, r *http.Request) {
	var req renewReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if err := sites.ValidateDomain(req.Domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	log, expire, err := s.SSL.Renew(req.Domain, req.Force)
	if err != nil {
		_ = s.Store.Update(func(state *store.State) error {
			if c := store.FindCert(state, req.Domain); c != nil {
				c.FailCount++
				c.LastError = err.Error()
				now := time.Now()
				c.LastTryAt = &now
			}
			return nil
		})
		s.Audit.Log(store.AuditEntry{
			Time: time.Now(), User: cur.user.Username, Action: "ssl_renew",
			Target: req.Domain, IP: s.clientIP(r), OK: false, Msg: err.Error(),
		})
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), map[string]any{"log": log})
		return
	}
	_ = s.Store.Update(func(state *store.State) error {
		if c := store.FindCert(state, req.Domain); c != nil {
			now := time.Now()
			c.ExpireAt = expire
			c.LastTryAt = &now
			c.FailCount = 0
			c.LastError = ""
			c.AutoRenew = true
		}
		return nil
	})
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: cur.user.Username, Action: "ssl_renew",
		Target: req.Domain, IP: s.clientIP(r), OK: true,
	})
	okMsg(w, "续签成功", map[string]any{
		"expire_at": expire.Format(time.RFC3339), "days_left": sslcert.FormatDaysLeft(expire), "log": log,
	})
}

type installAcmeReq struct {
	Email string `json:"email"`
}

func (s *Server) handleInstallAcme(w http.ResponseWriter, r *http.Request) {
	var req installAcmeReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Email = strings.TrimSpace(req.Email)
	if req.Email != "" && (!strings.Contains(req.Email, "@") || len(req.Email) > 200) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "邮箱格式不正确")
		return
	}
	log, err := s.SSL.InstallAcme(req.Email)
	cur := s.current(r)
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: cur.user.Username, Action: "install_acme",
		IP: s.clientIP(r), OK: err == nil, Msg: errString(err),
	})
	if err != nil {
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), map[string]any{"log": log})
		return
	}
	if req.Email != "" {
		s.Cfg.Acme.Email = req.Email
		if saveErr := s.Cfg.Save(s.CfgPath); saveErr != nil {
			log += "\n配置保存失败：" + saveErr.Error()
		}
		s.SSL = sslcert.New(s.Cfg.Acme, filepath.Join(s.Cfg.DataDir, "certs"))
	}
	okMsg(w, "acme.sh 安装成功", map[string]any{"log": log})
}

func (s *Server) handleCheckDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if err := sites.ValidateDomain(domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	pointsHere, remote, local := sslcert.DomainPointsHere(domain)
	hint := "域名已解析到这台服务器，可以申请证书"
	if !pointsHere {
		hint = "域名当前没有解析到这台服务器。请到域名服务商处添加 A 记录，把域名指向服务器公网 IP，等待解析生效（通常 5-10 分钟）后再申请"
	}
	ok(w, map[string]any{
		"domain": domain, "points_here": pointsHere,
		"resolved_ips": remote, "local_ips": local, "hint": hint,
	})
}
