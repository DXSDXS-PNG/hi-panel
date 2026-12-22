package api

import (
	"context"
	"errors"
	"net/http"
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	man, err := s.Update.Check(r.Context())
	if err != nil {
		fail(w, http.StatusBadGateway, CodeCommand, err.Error())
		return
	}
	ok(w, map[string]any{
		"current_version":  s.Version,
		"version":          man.Version,
		"channel":          man.Channel,
		"published_at":     man.PublishedAt,
		"notes":            man.Notes,
		"update_available": s.Update.HasUpdate(man),
	})
}

type updateApplyReq struct {
	Confirm bool `json:"confirm"`
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	var req updateApplyReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !req.Confirm {
		fail(w, http.StatusBadRequest, CodeBadRequest, "缺少更新确认")
		return
	}
	err := s.Update.StartApply(context.Background())
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "panel_update", "apply", r, err)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, context.Canceled) {
			status = http.StatusRequestTimeout
		}
		fail(w, status, CodeCommand, err.Error())
		return
	}
	okMsg(w, "已开始升级，面板将在替换程序后自动重启", map[string]any{"status": s.Update.Status()})
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"status": s.Update.Status(), "version": s.Version})
}
