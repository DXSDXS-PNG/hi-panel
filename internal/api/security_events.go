package api

import (
	"net/http"
	"strconv"
	"strings"

	"hellopanel/internal/secevents"
	"hellopanel/internal/store"
)

func (s *Server) securityRoots() []secevents.Root {
	seen := map[string]bool{}
	var roots []secevents.Root
	add := func(path, site string) {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		roots = append(roots, secevents.Root{Path: path, Site: site})
	}
	_ = s.Store.View(func(st *store.State) error {
		for _, site := range st.Sites {
			add(site.RootPath, site.Domain)
		}
		return nil
	})
	add("/etc/cron.d", "system")
	add("/root/.ssh", "system")
	return roots
}

func (s *Server) handleSecurityEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ok(w, map[string]any{
		"events": s.Sec.Events(limit),
		"status": s.Sec.Status(),
	})
}

func (s *Server) handleSecurityRescan(w http.ResponseWriter, r *http.Request) {
	status, err := s.Sec.Scan(r.Context())
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_fim_rescan", "files", r, err)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "文件完整性扫描失败："+err.Error())
		return
	}
	okMsg(w, "文件完整性扫描完成", map[string]any{"status": status})
}
