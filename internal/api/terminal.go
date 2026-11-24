package api

import (
	"net/http"
	"time"

	"hellopanel/internal/terminal"
)

func (s *Server) handleTerminalInfo(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"enabled": true,
		"hint":    "终端以面板进程权限运行（通常是 root），命令会直接生效，请谨慎操作",
	})
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	// WebSocket 不走 CSRF 头，必须严格校验 Origin，防止跨站 WebSocket 劫持。
	origin := r.Header.Get("Origin")
	if origin == "" {
		fail(w, http.StatusForbidden, CodeForbidden, "缺少 Origin，拒绝建立终端连接")
		return
	}
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, CodeForbidden, "终端只允许从面板页面连接")
		return
	}
	h := &terminal.Handler{Idle: 30 * time.Minute}
	h.ServeHTTP(w, r)
}
