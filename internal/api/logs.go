package api

import (
	"net/http"
	"strconv"

	"hellopanel/internal/logs"
)

func (s *Server) handleLogSources(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"sources": logs.Sources(s.Cfg.Nginx.LogDir),
	})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lines, _ := strconv.Atoi(q.Get("lines"))
	res, err := logs.Read(s.Cfg.Nginx.LogDir, q.Get("source"), lines, q.Get("q"))
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	ok(w, res)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 80
	}
	items, err := s.Audit.Tail(limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "读取审计日志失败")
		return
	}
	ok(w, map[string]any{"items": items})
}
