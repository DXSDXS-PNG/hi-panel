package api

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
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
	Domain    string   `json:"domain"`
	Domains   []string `json:"domains,omitempty"`
	CA        string   `json:"ca"`
	Method    string   `json:"method"`
	IssuedAt  string   `json:"issued_at"`
	ExpireAt  string   `json:"expire_at"`
	DaysLeft  int      `json:"days_left"`
	AutoRenew bool     `json:"auto_renew"`
	FailCount int      `json:"fail_count"`
	LastError string   `json:"last_error,omitempty"`
	Installed bool     `json:"installed"`
	InUse     bool     `json:"in_use"`
	CertPath  string   `json:"cert_path,omitempty"`
	KeyPath   string   `json:"key_path,omitempty"`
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
				Domain: c.Domain, Domains: c.Domains, CA: c.CA, Method: c.Method,
				IssuedAt: c.IssuedAt.Format(time.RFC3339), ExpireAt: c.ExpireAt.Format(time.RFC3339),
				DaysLeft: days, AutoRenew: c.AutoRenew, FailCount: c.FailCount,
				LastError: c.LastError, Installed: statErr == nil, InUse: inUse,
				CertPath: c.CertPath, KeyPath: c.KeyPath,
			})
		}
		for _, site := range st.Sites {
			domains = append(domains, map[string]any{
				"domain": site.Domain, "root": site.RootPath,
				"ssl": site.SSL, "enabled": site.Enabled, "imported": site.Imported,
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

type certAutoRenewReq struct {
	Domain  string `json:"domain"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) handleSSLAutoRenew(w http.ResponseWriter, r *http.Request) {
	var req certAutoRenewReq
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
	err := s.Store.Update(func(st *store.State) error {
		c := store.FindCert(st, req.Domain)
		if c == nil {
			return errors.New("证书不存在")
		}
		if req.Enabled && c.Method == "import" {
			return errors.New("导入的证书不支持自动续签，请重新申请证书")
		}
		c.AutoRenew = req.Enabled
		return nil
	})
	s.auditWrite(cur.user.Username, "ssl_auto_renew", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	okMsg(w, "自动续签设置已保存", nil)
}

func (s *Server) handleSSLDownload(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if err := sites.ValidateDomain(domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("file"))
	var cert *store.Cert
	_ = s.Store.View(func(st *store.State) error {
		cert = store.FindCert(st, domain)
		return nil
	})
	if cert == nil {
		fail(w, http.StatusNotFound, CodeNotFound, "证书不存在")
		return
	}
	path := cert.CertPath
	name := domain + "-fullchain.pem"
	contentType := "application/x-pem-file"
	if kind == "key" {
		path = cert.KeyPath
		name = domain + "-key.pem"
	}
	if path == "" {
		if kind == "key" {
			path = filepath.Join(s.SSL.CertDir(), domain, "key.pem")
		} else {
			path = filepath.Join(s.SSL.CertDir(), domain, "fullchain.pem")
		}
	}
	base := filepath.Clean(s.SSL.CertDir()) + string(os.PathSeparator)
	if !strings.HasPrefix(filepath.Clean(path), base) {
		fail(w, http.StatusForbidden, CodeForbidden, "证书路径不允许下载")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, CodeNotFound, "证书文件不存在")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "读取证书失败")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func (s *Server) handleSSLLiveLog(w http.ResponseWriter, r *http.Request) {
	home := s.Cfg.Acme.Home
	if home == "" {
		home = "/root/.acme.sh"
	}
	data, err := os.ReadFile(filepath.Join(home, "acme.sh.log"))
	if err != nil {
		ok(w, map[string]any{"log": ""})
		return
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 200 {
		lines = lines[len(lines)-200:]
	}
	ok(w, map[string]any{"log": strings.Join(lines, "\n")})
}

func (s *Server) handleSSLDelete(w http.ResponseWriter, r *http.Request) {
	var req certAutoRenewReq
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
	err := s.Store.Update(func(st *store.State) error {
		if site := store.FindSite(st, req.Domain); site != nil && site.SSL {
			return errors.New("该证书正在被站点使用，请先在站点里关闭 HTTPS")
		}
		kept := st.Certs[:0]
		found := false
		for _, c := range st.Certs {
			if c.Domain == req.Domain {
				found = true
				continue
			}
			kept = append(kept, c)
		}
		if !found {
			return errors.New("证书不存在")
		}
		st.Certs = kept
		return nil
	})
	s.auditWrite(cur.user.Username, "ssl_delete", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	okMsg(w, "证书记录已删除（证书文件保留）", nil)
}

type importCertReq struct {
	Domain  string   `json:"domain"`
	Domains []string `json:"domains"`
	Cert    string   `json:"cert"`
	Key     string   `json:"key"`
}

func (s *Server) handleSSLImport(w http.ResponseWriter, r *http.Request) {
	var req importCertReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if err := sites.ValidateDomain(req.Domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Cert) == "" || strings.TrimSpace(req.Key) == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请粘贴证书和私钥")
		return
	}

	var site store.Site
	found := false
	_ = s.Store.View(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			site = *v
			found = true
		}
		return nil
	})
	if !found {
		fail(w, http.StatusBadRequest, CodeBadRequest, "站点不存在")
		return
	}
	if site.Imported {
		fail(w, http.StatusConflict, CodeConflict, "导入的站点不能由面板写入证书")
		return
	}

	siteDomains := store.SiteDomains(&site)
	owned := map[string]bool{}
	for _, d := range siteDomains {
		owned[d] = true
	}
	selected := []string{}
	seen := map[string]bool{}
	for _, d := range req.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		if !owned[d] {
			fail(w, http.StatusBadRequest, CodeBadRequest, "域名 "+d+" 不属于这个站点")
			return
		}
		seen[d] = true
		selected = append(selected, d)
	}
	if len(selected) == 0 {
		selected = append(selected, siteDomains...)
	}
	if len(selected) != len(siteDomains) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "启用 HTTPS 的证书必须覆盖站点的全部域名："+strings.Join(siteDomains, "、"))
		return
	}

	pair, err := tls.X509KeyPair([]byte(req.Cert), []byte(req.Key))
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "证书或私钥格式不正确，或两者不匹配："+err.Error())
		return
	}
	if len(pair.Certificate) == 0 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "证书内容为空")
		return
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "证书解析失败："+err.Error())
		return
	}
	if time.Now().After(leaf.NotAfter) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "证书已经过期")
		return
	}
	for _, d := range selected {
		if err := leaf.VerifyHostname(d); err != nil {
			fail(w, http.StatusBadRequest, CodeBadRequest, "证书不包含域名 "+d+"，请确保证书覆盖所有站点域名")
			return
		}
	}

	dir := filepath.Join(s.SSL.CertDir(), req.Domain)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "创建证书目录失败："+err.Error())
		return
	}
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "key.pem")
	oldCert, _ := os.ReadFile(certPath)
	oldKey, _ := os.ReadFile(keyPath)
	restore := func() {
		if oldCert != nil {
			_ = os.WriteFile(certPath, oldCert, 0o600)
		}
		if oldKey != nil {
			_ = os.WriteFile(keyPath, oldKey, 0o600)
		}
	}
	if err := os.WriteFile(certPath+".new", []byte(strings.TrimSpace(req.Cert)+"\n"), 0o600); err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "写入证书失败："+err.Error())
		return
	}
	if err := os.WriteFile(keyPath+".new", []byte(strings.TrimSpace(req.Key)+"\n"), 0o600); err != nil {
		_ = os.Remove(certPath + ".new")
		fail(w, http.StatusInternalServerError, CodeInternal, "写入私钥失败："+err.Error())
		return
	}
	if err := os.Rename(certPath+".new", certPath); err != nil {
		restore()
		fail(w, http.StatusInternalServerError, CodeInternal, "保存证书失败："+err.Error())
		return
	}
	if err := os.Rename(keyPath+".new", keyPath); err != nil {
		restore()
		fail(w, http.StatusInternalServerError, CodeInternal, "保存私钥失败："+err.Error())
		return
	}
	_ = os.Chmod(keyPath, 0o600)

	if err := s.applySiteSSL(req.Domain); err != nil {
		restore()
		fail(w, http.StatusBadRequest, CodeCommand, "证书已写入，但启用 HTTPS 失败："+err.Error())
		return
	}

	ca := leaf.Issuer.CommonName
	if ca == "" && len(leaf.Issuer.Organization) > 0 {
		ca = leaf.Issuer.Organization[0]
	}
	cur := s.current(r)
	_ = s.Store.Update(func(st *store.State) error {
		c := store.FindCert(st, req.Domain)
		if c == nil {
			now := time.Now()
			st.Certs = append(st.Certs, store.Cert{
				Domain: req.Domain, Domains: selected, CA: ca, Method: "import",
				IssuedAt: leaf.NotBefore, ExpireAt: leaf.NotAfter, AutoRenew: false,
				CertPath: certPath, KeyPath: keyPath, LastTryAt: &now,
			})
			return nil
		}
		c.Domains = selected
		c.CA = ca
		c.Method = "import"
		c.IssuedAt = leaf.NotBefore
		c.ExpireAt = leaf.NotAfter
		c.AutoRenew = false
		c.FailCount = 0
		c.LastError = ""
		c.CertPath = certPath
		c.KeyPath = keyPath
		return nil
	})
	s.auditWrite(cur.user.Username, "ssl_import", req.Domain, r, nil)
	okMsg(w, "证书已保存并启用 HTTPS", map[string]any{
		"domain": req.Domain, "expire_at": leaf.NotAfter.Format(time.RFC3339),
		"days_left": int(time.Until(leaf.NotAfter).Hours() / 24),
	})
}

type issueReq struct {
	Domain  string   `json:"domain"`
	Domains []string `json:"domains"`
	Method  string   `json:"method"`
	CA      string   `json:"ca"`
	Webroot string   `json:"webroot"`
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
	_ = s.Store.View(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			site = *v
			found = true
		}
		return nil
	})
	if !found {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请先在「网站」里创建这个域名的站点，再申请证书")
		return
	}
	if site.Imported {
		fail(w, http.StatusConflict, CodeConflict, "该站点是从已有 Nginx 配置导入的，面板不会改写原文件；请先在原面板申请证书，或删除记录后在本面板新建站点再申请")
		return
	}
	webroot := strings.TrimSpace(req.Webroot)
	if webroot == "" {
		webroot = site.RootPath
	}
	if st, err := os.Stat(webroot); err != nil || !st.IsDir() {
		fail(w, http.StatusBadRequest, CodeBadRequest, "网站根目录不存在："+webroot)
		return
	}

	names := []string{req.Domain}
	if len(req.Domains) == 0 {
		names = append([]string{}, store.SiteDomains(&site)...)
	}
	owned := map[string]bool{}
	for _, d := range store.SiteDomains(&site) {
		owned[d] = true
	}
	seen := map[string]bool{}
	for _, d := range names {
		seen[d] = true
	}
	for _, d := range req.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		if err := sites.ValidateDomain(d); err != nil {
			fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
			return
		}
		if !owned[d] {
			fail(w, http.StatusBadRequest, CodeBadRequest, "域名 "+d+" 不属于站点 "+site.Domain)
			return
		}
		seen[d] = true
		names = append(names, d)
	}
	if len(names) != len(owned) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "启用 HTTPS 的证书必须覆盖站点的全部域名："+strings.Join(store.SiteDomains(&site), "、"))
		return
	}
	req.Domains = names

	// 同一域名只阻止并发申请，不做 24 小时硬限制：
	// 用户修正 DNS / 防火墙后应当可以立即重试，真正的配额由 CA 自己控制。
	s.sslMu.Lock()
	if s.sslIssuing == nil {
		s.sslIssuing = make(map[string]bool)
	}
	if s.sslIssuing[req.Domain] {
		s.sslMu.Unlock()
		fail(w, http.StatusTooManyRequests, CodeTooMany, "该域名正在申请证书，请等待本次申请结束")
		return
	}
	s.sslIssuing[req.Domain] = true
	s.sslMu.Unlock()
	defer func() {
		s.sslMu.Lock()
		delete(s.sslIssuing, req.Domain)
		s.sslMu.Unlock()
	}()

	ca := strings.ToLower(strings.TrimSpace(req.CA))
	if ca == "" {
		ca = s.Cfg.Acme.CA
	}
	cur := s.current(r)
	certPath, keyPath, expire, log, err := s.SSL.IssueDomains(req.Domains, req.Method, webroot)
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
					Domain: req.Domain, Domains: req.Domains, CA: ca, Method: req.Method,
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
		c.Domains = req.Domains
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

// certCoversDomains 检查证书文件是否覆盖全部域名。
func certCoversDomains(certPath string, domains []string) error {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return errors.New("证书文件不存在，请重新申请证书")
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return errors.New("证书文件格式不正确")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return errors.New("证书解析失败：" + err.Error())
	}
	for _, d := range domains {
		if err := leaf.VerifyHostname(d); err != nil {
			return fmt.Errorf("当前证书不包含域名 %s，请先申请覆盖全部域名的新证书", d)
		}
	}
	return nil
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
	if site.Imported {
		return errors.New("该站点是从已有 Nginx 配置导入的，面板不会改写原文件")
	}
	certDir := filepath.Join(s.SSL.CertDir(), domain)
	certPath := filepath.Join(certDir, "fullchain.pem")
	keyPath := filepath.Join(certDir, "key.pem")
	if _, err := os.Stat(certPath); err != nil {
		return errors.New("证书文件不存在，请重新申请")
	}
	p := sites.Params{
		Domain: site.Domain, Domains: store.SiteDomains(&site),
		RootPath: site.RootPath, Type: site.Type,
		ProxyTo: site.ProxyTo, PHPVersion: site.PHPVersion, PHPAddr: site.PHPAddr, Template: site.Template,
		Rewrite: site.Rewrite, Custom: site.Custom, SSL: true, CertPath: certPath, KeyPath: keyPath,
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
