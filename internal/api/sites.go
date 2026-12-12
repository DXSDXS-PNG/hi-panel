package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hellopanel/internal/sites"
	"hellopanel/internal/store"
)

type siteView struct {
	Domain         string   `json:"domain"`
	Domains        []string `json:"domains,omitempty"`
	RootPath       string   `json:"root_path"`
	Type           string   `json:"type"`
	ProxyTo        string   `json:"proxy_to,omitempty"`
	PHPVersion     string   `json:"php_version,omitempty"`
	PHPAddr        string   `json:"php_addr,omitempty"`
	DBContainer    string   `json:"db_container,omitempty"`
	DBName         string   `json:"db_name,omitempty"`
	BackupExcludes []string `json:"backup_excludes,omitempty"`
	Template       string   `json:"template,omitempty"`
	Rewrite        string   `json:"rewrite,omitempty"`
	Custom         string   `json:"custom,omitempty"`
	Remark         string   `json:"remark,omitempty"`
	SSL            bool     `json:"ssl"`
	Enabled        bool     `json:"enabled"`
	ConfigExists   bool     `json:"config_exists"`
	EnabledNow     bool     `json:"enabled_now"`
	ConfPath       string   `json:"conf_path"`
	CertDays       int      `json:"cert_days,omitempty"`
	CreatedAt      string   `json:"created_at"`
}

func (s *Server) siteViews(st *store.State) []siteView {
	out := make([]siteView, 0, len(st.Sites))
	for _, site := range st.Sites {
		v := siteView{
			Domain: site.Domain, Domains: store.SiteDomains(&site),
			RootPath: site.RootPath, Type: site.Type,
			ProxyTo: site.ProxyTo, PHPVersion: site.PHPVersion, PHPAddr: site.PHPAddr, Template: site.Template,
			DBContainer: site.DBContainer, DBName: site.DBName, BackupExcludes: site.BackupExcludes,
			Rewrite: site.Rewrite, Custom: site.Custom, Remark: site.Remark, SSL: site.SSL, Enabled: site.Enabled,
			ConfPath: s.Sites.ConfPath(site.Domain), CreatedAt: site.CreatedAt.Format(time.RFC3339),
			CertDays: -1,
		}
		if _, err := os.Stat(v.ConfPath); err == nil {
			v.ConfigExists = true
		}
		v.EnabledNow = s.Sites.IsEnabled(site.Domain)
		if c := store.FindCert(st, site.Domain); c != nil && !c.ExpireAt.IsZero() {
			v.CertDays = int(time.Until(c.ExpireAt).Hours() / 24)
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) handleSiteList(w http.ResponseWriter, r *http.Request) {
	var views []siteView
	_ = s.Store.View(func(st *store.State) error {
		views = s.siteViews(st)
		return nil
	})
	st := s.Sites.Status()
	phpRuntimes, _ := s.Apps.ListPHP(r.Context())
	ok(w, map[string]any{
		"nginx":        st,
		"templates":    sites.Templates(),
		"sites":        views,
		"web_root":     s.Cfg.WebRoot,
		"php_runtimes": phpRuntimes,
	})
}

type siteReq struct {
	Domain         string   `json:"domain"`
	Domains        []string `json:"domains"`
	RootPath       string   `json:"root_path"`
	Type           string   `json:"type"`
	ProxyTo        string   `json:"proxy_to"`
	PHPVersion     string   `json:"php_version"`
	PHPAddr        string   `json:"php_addr"`
	DBContainer    string   `json:"db_container"`
	DBName         string   `json:"db_name"`
	BackupExcludes []string `json:"backup_excludes"`
	Template       string   `json:"template"`
	Rewrite        string   `json:"rewrite"`
	Custom         string   `json:"custom"`
	Remark         string   `json:"remark"`
	SSL            bool     `json:"ssl"`
}

func (req siteReq) params(ssl bool, certPath, keyPath string) sites.Params {
	return sites.Params{
		Domain: req.Domain, Domains: req.Domains, RootPath: req.RootPath, Type: req.Type,
		ProxyTo: req.ProxyTo, PHPVersion: req.PHPVersion, PHPAddr: req.PHPAddr, Template: req.Template,
		Rewrite: req.Rewrite, Custom: req.Custom, Remark: req.Remark, SSL: ssl,
		CertPath: certPath, KeyPath: keyPath,
	}
}

func cleanList(items []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// normalizeSiteDomains 返回主域名 + 去重后的附加域名；未填写附加域名时默认带 www。
func normalizeSiteDomains(primary string, aliases []string, addWWW bool) ([]string, error) {
	primary = strings.ToLower(strings.TrimSpace(primary))
	if err := sites.ValidateDomain(primary); err != nil {
		return nil, err
	}
	out := []string{primary}
	seen := map[string]bool{primary: true}
	for _, d := range aliases {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" {
			continue
		}
		if err := sites.ValidateDomain(d); err != nil {
			return nil, err
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if addWWW && len(out) == 1 && !strings.HasPrefix(primary, "www.") {
		out = append(out, "www."+primary)
	}
	return out, nil
}

func (s *Server) handleSiteCreate(w http.ResponseWriter, r *http.Request) {
	var req siteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	domains, err := normalizeSiteDomains(req.Domain, req.Domains, true)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	req.Domains = domains
	req.RootPath = strings.TrimSpace(req.RootPath)
	if req.RootPath == "" {
		req.RootPath = s.Sites.DefaultRoot(req.Domain)
	}
	if req.Type == "" {
		req.Type = "static"
	}
	if req.Template == "" {
		req.Template = "default"
	}
	if req.SSL {
		fail(w, http.StatusBadRequest, CodeBadRequest, "新站点请先以 HTTP 建站，再在「SSL 证书」里申请证书，面板会自动启用 HTTPS")
		return
	}
	p := req.params(false, "", "")
	if ok, msg := s.Sites.NginxAvailable(); !ok {
		fail(w, http.StatusBadRequest, CodeFeatureOff, msg)
		return
	}
	if err := s.Sites.Validate(p); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	existing := false
	_ = s.Store.View(func(st *store.State) error {
		for _, d := range domains {
			if store.FindSite(st, d) != nil {
				existing = true
				break
			}
		}
		return nil
	})
	if existing {
		fail(w, http.StatusConflict, CodeConflict, "面板里已经有使用这个域名的站点了")
		return
	}
	confPath, err := s.Sites.Create(p)
	cur := s.current(r)
	if err != nil && confPath == "" {
		s.auditWrite(cur.user.Username, "site_create", req.Domain, r, err)
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	site := store.Site{
		ID: randID(), Domain: req.Domain, Domains: domains, RootPath: req.RootPath, ConfPath: confPath,
		Type: req.Type, ProxyTo: req.ProxyTo, PHPVersion: req.PHPVersion, PHPAddr: req.PHPAddr,
		DBContainer: strings.TrimSpace(req.DBContainer), DBName: strings.TrimSpace(req.DBName),
		BackupExcludes: cleanList(req.BackupExcludes),
		Template:       req.Template, Rewrite: req.Rewrite, Custom: req.Custom, Remark: req.Remark,
		SSL: false, Enabled: true, CreatedAt: time.Now(),
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Sites = append(st.Sites, site)
		return nil
	})
	s.auditWrite(cur.user.Username, "site_create", req.Domain, r, err)
	if err != nil {
		okMsg(w, "站点已创建，但 Nginx 重载失败："+err.Error(), map[string]any{"domain": req.Domain})
		return
	}
	okMsg(w, "网站创建成功", map[string]any{
		"domain": req.Domain, "root": req.RootPath, "conf": confPath,
	})
}

func (s *Server) handleSiteUpdate(w http.ResponseWriter, r *http.Request) {
	var req siteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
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
		fail(w, http.StatusNotFound, CodeNotFound, "站点不存在")
		return
	}
	if site.Imported {
		fail(w, http.StatusConflict, CodeConflict, "该站点是从已有 Nginx 配置导入的，面板不会改写原文件；请先在原面板/手动编辑配置，或删除记录后在本面板新建站点")
		return
	}
	if len(req.Domains) == 0 {
		req.Domains = store.SiteDomains(&site)
	}
	domains, err := normalizeSiteDomains(req.Domain, req.Domains, false)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	req.Domains = domains
	conflict := false
	_ = s.Store.View(func(st *store.State) error {
		for _, d := range domains {
			if v := store.FindSite(st, d); v != nil && v.ID != site.ID {
				conflict = true
			}
		}
		return nil
	})
	if conflict {
		fail(w, http.StatusConflict, CodeConflict, "有域名已被其他站点使用")
		return
	}
	if req.RootPath == "" {
		req.RootPath = site.RootPath
	}
	if req.Type == "" {
		req.Type = site.Type
	}
	if req.Template == "" {
		req.Template = site.Template
	}
	certPath, keyPath := "", ""
	sslOn := false
	sslDisableReason := ""
	if site.SSL {
		certPath = filepath.Join(s.SSL.CertDir(), req.Domain, "fullchain.pem")
		keyPath = filepath.Join(s.SSL.CertDir(), req.Domain, "key.pem")
		if _, err := os.Stat(certPath); err == nil {
			sslOn = true
		}
	}
	if sslOn {
		if err := certCoversDomains(certPath, domains); err != nil {
			sslOn = false
			certPath = ""
			keyPath = ""
			sslDisableReason = err.Error()
		}
	}
	p := req.params(sslOn, certPath, keyPath)
	cur := s.current(r)
	err = s.Sites.Update(p)
	s.auditWrite(cur.user.Username, "site_update", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			v.Domains = domains
			v.RootPath = req.RootPath
			v.Type = req.Type
			v.ProxyTo = req.ProxyTo
			v.PHPVersion = req.PHPVersion
			v.PHPAddr = req.PHPAddr
			v.DBContainer = strings.TrimSpace(req.DBContainer)
			v.DBName = strings.TrimSpace(req.DBName)
			v.BackupExcludes = cleanList(req.BackupExcludes)
			v.Template = req.Template
			v.Rewrite = req.Rewrite
			v.Custom = req.Custom
			v.Remark = req.Remark
			v.SSL = sslOn
		}
		return nil
	})
	msg := "站点配置已更新"
	if sslDisableReason != "" {
		msg = "站点已更新，HTTPS 已关闭：" + sslDisableReason + "；请重新申请覆盖全部域名的证书"
	}
	okMsg(w, msg, map[string]any{"message": msg})
}

type siteDomainReq struct {
	Domain     string `json:"domain"`
	RemoveRoot bool   `json:"remove_root"`
	Confirm    bool   `json:"confirm"`
}

func (s *Server) handleSiteDelete(w http.ResponseWriter, r *http.Request) {
	var req siteDomainReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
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
		fail(w, http.StatusNotFound, CodeNotFound, "站点不存在")
		return
	}
	cur := s.current(r)
	if site.Imported {
		// 导入的站点只从面板移除记录，绝不动原 Nginx 配置和网站目录。
		_ = s.Store.Update(func(st *store.State) error {
			kept := st.Sites[:0]
			for _, v := range st.Sites {
				if v.Domain != req.Domain {
					kept = append(kept, v)
				}
			}
			st.Sites = kept
			return nil
		})
		s.auditWrite(cur.user.Username, "site_import_remove", req.Domain, r, nil)
		okMsg(w, "已从面板移除记录，原 Nginx 配置和网站目录未改动", nil)
		return
	}
	err := s.Sites.Delete(req.Domain, req.RemoveRoot, site.RootPath)
	s.auditWrite(cur.user.Username, "site_delete", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		kept := st.Sites[:0]
		for _, v := range st.Sites {
			if v.Domain != req.Domain {
				kept = append(kept, v)
			}
		}
		st.Sites = kept
		return nil
	})
	okMsg(w, "站点已删除", nil)
}

type toggleSiteReq struct {
	Domain  string `json:"domain"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) handleSiteToggle(w http.ResponseWriter, r *http.Request) {
	var req toggleSiteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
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
		fail(w, http.StatusNotFound, CodeNotFound, "站点不存在")
		return
	}
	if site.Imported {
		fail(w, http.StatusConflict, CodeConflict, "该站点是从已有 Nginx 配置导入的，面板不会改写原文件；请在原面板中启停")
		return
	}
	cur := s.current(r)
	err := s.Sites.Toggle(req.Domain, req.Enabled)
	s.auditWrite(cur.user.Username, "site_toggle", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			v.Enabled = req.Enabled
			if cert := store.FindCert(st, req.Domain); cert != nil && !req.Enabled {
				// 证书保留，重新启用站点时会自动恢复 HTTPS
			}
		}
		return nil
	})
	msg := "站点已启用"
	if !req.Enabled {
		msg = "站点已停用"
	}
	okMsg(w, msg, nil)
}

func (s *Server) handleSiteConfigGet(w http.ResponseWriter, r *http.Request) {
	domain := strings.TrimSpace(r.URL.Query().Get("domain"))
	content, err := s.Sites.ReadRaw(domain)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	ok(w, map[string]any{"domain": domain, "content": content, "path": s.Sites.ConfPath(domain)})
}

type siteConfigReq struct {
	Domain  string `json:"domain"`
	Content string `json:"content"`
}

func (s *Server) handleSiteConfigSave(w http.ResponseWriter, r *http.Request) {
	var req siteConfigReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Content) > 256<<10 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "配置内容过大")
		return
	}
	var imported bool
	_ = s.Store.View(func(st *store.State) error {
		if v := store.FindSite(st, req.Domain); v != nil {
			imported = v.Imported
		}
		return nil
	})
	if imported {
		fail(w, http.StatusConflict, CodeConflict, "该站点是从已有 Nginx 配置导入的，面板不会改写原文件；请直接编辑服务器上的原配置")
		return
	}
	cur := s.current(r)
	err := s.Sites.WriteRaw(req.Domain, req.Content)
	s.auditWrite(cur.user.Username, "site_config_save", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "配置已保存并通过 Nginx 校验", nil)
}

func (s *Server) handleNginxReload(w http.ResponseWriter, r *http.Request) {
	cur := s.current(r)
	var err error
	if err = s.Sites.Test(); err == nil {
		err = s.Sites.Reload()
	}
	s.auditWrite(cur.user.Username, "nginx_reload", "nginx", r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "Nginx 已重载", nil)
}

type discoveredView struct {
	sites.Discovered
	Imported bool `json:"imported"`
}

func (s *Server) handleSiteScan(w http.ResponseWriter, r *http.Request) {
	items, err := s.Sites.Scan()
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	imported := map[string]bool{}
	_ = s.Store.View(func(st *store.State) error {
		for _, site := range st.Sites {
			imported[site.Domain] = true
		}
		return nil
	})
	out := make([]discoveredView, 0, len(items))
	for _, it := range items {
		out = append(out, discoveredView{Discovered: it, Imported: imported[it.Domain]})
	}
	ok(w, map[string]any{"items": out})
}

type importSiteReq struct {
	Domain string `json:"domain"`
	Root   string `json:"root"`
}

func (s *Server) handleSiteImport(w http.ResponseWriter, r *http.Request) {
	var req importSiteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if err := sites.ValidateDomain(req.Domain); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	conf := s.Sites.ConfPath(req.Domain)
	if _, err := os.Stat(conf); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "没有找到对应的 Nginx 配置文件")
		return
	}
	root := strings.TrimSpace(req.Root)
	if root == "" {
		root = s.Sites.DefaultRoot(req.Domain)
	}
	site := store.Site{
		ID: randID(), Domain: req.Domain, RootPath: root, ConfPath: conf,
		Type: "static", Template: "default", Enabled: s.Sites.IsEnabled(req.Domain),
		Imported: true, CreatedAt: time.Now(), Remark: "从已有配置导入（只读）",
	}
	err := s.Store.Update(func(st *store.State) error {
		if store.FindSite(st, req.Domain) != nil {
			return errors.New("该站点已在面板中")
		}
		st.Sites = append(st.Sites, site)
		return nil
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "site_import", req.Domain, r, err)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err.Error())
		return
	}
	okMsg(w, "已导入站点", nil)
}

func randID() string {
	return time.Now().Format("20060102") + "-" + randomHex(8)
}
