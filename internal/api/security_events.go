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

type fimPathReq struct {
	Path string `json:"path"`
}

func (s *Server) handleSecurityWhitelist(w http.ResponseWriter, r *http.Request) {
	var req fimPathReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	err := s.Sec.AddWhitelist(req.Path)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_fim_whitelist", req.Path, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	okMsg(w, "已加入 FIM 白名单", map[string]any{"whitelist": s.Sec.Whitelist()})
}

func (s *Server) handleSecurityQuarantine(w http.ResponseWriter, r *http.Request) {
	var req fimPathReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	dest, err := s.Sec.Quarantine(req.Path)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "security_fim_quarantine", req.Path, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	okMsg(w, "文件已隔离", map[string]any{"dest": dest})
}

func (s *Server) handleSecurityPause(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Minutes int  `json:"minutes"`
		Resume  bool `json:"resume"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	cur := s.current(r)
	var status secevents.Status
	if req.Resume {
		status = s.Sec.Resume()
	} else {
		status = s.Sec.Pause(req.Minutes)
	}
	s.auditWrite(cur.user.Username, "security_fim_pause", map[bool]string{true: "resume", false: "pause"}[req.Resume], r, nil)
	okMsg(w, "文件监控状态已更新", map[string]any{"status": status})
}
