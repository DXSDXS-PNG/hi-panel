package api

import (
	"net"
	"net/http"
	"regexp"
	"strings"

	"hellopanel/internal/auth"
)

var securityPathRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,32}$`)

func hostOnly(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil {
		return host
	}
	return strings.Trim(strings.TrimSpace(remoteAddr), "[]")
}

func ipMatches(ip string, entries []string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			if network.Contains(parsed) {
				return true
			}
			continue
		}
		if other := net.ParseIP(entry); other != nil && other.Equal(parsed) {
			return true
		}
	}
	return false
}

func (s *Server) isTrustedProxy(ip string) bool {
	s.accessMu.RLock()
	proxies := append([]string(nil), s.Cfg.TrustedProxies...)
	s.accessMu.RUnlock()
	if len(proxies) == 0 {
		return false
	}
	return ipMatches(ip, proxies)
}

// clientIP 只信任来自本机/已知反向代理的转发头，避免直接伪造 X-Forwarded-For。
func (s *Server) clientIP(r *http.Request) string {
	remote := hostOnly(r.RemoteAddr)
	if !s.isTrustedProxy(remote) {
		return remote
	}
	return auth.ClientIP(remote, r.Header.Get("X-Real-IP"), r.Header.Get("X-Forwarded-For"))
}

func securityPathAllowed(path, slug string) bool {
	p := strings.TrimPrefix(path, "/")
	if p == slug || strings.HasPrefix(p, slug+"/") {
		return true
	}
	if p == "assets" || strings.HasPrefix(p, "assets/") ||
		p == "api" || strings.HasPrefix(p, "api/") ||
		p == "manifest.webmanifest" || p == "favicon.ico" ||
		p == "robots.txt" || strings.HasPrefix(p, ".well-known/") {
		return true
	}
	return false
}

func (s *Server) accessControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		s.accessMu.RLock()
		allowed := append([]string(nil), s.Cfg.AllowedIPs...)
		slug := s.Cfg.SecurityPath
		s.accessMu.RUnlock()
		if len(allowed) > 0 && !ipMatches(ip, allowed) {
			http.Error(w, "403 Forbidden", http.StatusForbidden)
			return
		}
		if slug != "" {
			if r.URL.Path == "/"+slug || r.URL.Path == "/"+slug+"/" {
				clone := r.Clone(r.Context())
				clone.URL.Path = "/"
				clone.URL.RawPath = ""
				next.ServeHTTP(w, clone)
				return
			}
			if !securityPathAllowed(r.URL.Path, slug) && r.URL.Query().Get("access") != slug {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleSecurityGet(w http.ResponseWriter, r *http.Request) {
	s.accessMu.RLock()
	ips := append([]string(nil), s.Cfg.AllowedIPs...)
	path := s.Cfg.SecurityPath
	s.accessMu.RUnlock()
	ok(w, map[string]any{
		"allowed_ips":   ips,
		"security_path": path,
		"current_ip":    s.clientIP(r),
	})
}

type securitySetReq struct {
	AllowedIPs   []string `json:"allowed_ips"`
	SecurityPath string   `json:"security_path"`
}

func (s *Server) handleSecuritySet(w http.ResponseWriter, r *http.Request) {
	var req securitySetReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.SecurityPath = strings.Trim(strings.TrimSpace(req.SecurityPath), "/")
	if req.SecurityPath != "" && !securityPathRe.MatchString(req.SecurityPath) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "安全入口只能包含字母、数字、下划线、短横线，长度 4–32")
		return
	}
	seen := map[string]bool{}
	ips := make([]string, 0, len(req.AllowedIPs))
	for _, entry := range req.AllowedIPs {
		entry = strings.TrimSpace(entry)
		if entry == "" || seen[entry] {
			continue
		}
		if net.ParseIP(entry) == nil {
			if _, _, err := net.ParseCIDR(entry); err != nil {
				fail(w, http.StatusBadRequest, CodeBadRequest, "IP / CIDR 格式不正确："+entry)
				return
			}
		}
		seen[entry] = true
		ips = append(ips, entry)
	}
	current := s.clientIP(r)
	if len(ips) > 0 && !ipMatches(current, ips) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "白名单必须包含当前访问 IP："+current)
		return
	}
	s.accessMu.Lock()
	s.Cfg.AllowedIPs = ips
	s.Cfg.SecurityPath = req.SecurityPath
	err := s.Cfg.Save(s.CfgPath)
	s.accessMu.Unlock()
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_settings", req.SecurityPath, r, err)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "保存安全设置失败："+err.Error())
		return
	}
	okMsg(w, "安全设置已保存", map[string]any{
		"allowed_ips":   ips,
		"security_path": req.SecurityPath,
		"current_ip":    current,
		"entry_url":     "/" + req.SecurityPath,
	})
}
