package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/docker"
	"hellopanel/internal/store"
	"hellopanel/internal/svc"
)

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	snap := s.Sys.Latest()
	ok(w, map[string]any{
		"snapshot": snap,
		"history":  s.Sys.History(),
		"interval": 2,
		"version":  s.Version,
		"now":      time.Now().Format(time.RFC3339),
	})
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := svc.ListProcesses(limit)
	if err != nil {
		ok(w, map[string]any{"supported": false, "reason": err.Error(), "items": []svc.Process{}})
		return
	}
	ok(w, map[string]any{"supported": true, "items": items})
}

type killReq struct {
	PID     int    `json:"pid"`
	Signal  string `json:"signal"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) handleKillProcess(w http.ResponseWriter, r *http.Request) {
	var req killReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	err := svc.KillProcess(req.PID, req.Signal)
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: cur.user.Username, Action: "kill_process",
		Target: strconv.Itoa(req.PID), IP: s.clientIP(r), OK: err == nil, Msg: errString(err),
	})
	if err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "已发送结束信号", nil)
}

func (s *Server) handlePorts(w http.ResponseWriter, r *http.Request) {
	items, err := svc.ListPorts()
	if err != nil {
		ok(w, map[string]any{"supported": false, "reason": err.Error(), "items": []svc.Port{}})
		return
	}
	ok(w, map[string]any{"supported": true, "items": items})
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request) {
	items, err := svc.ListServices(strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil {
		ok(w, map[string]any{"supported": false, "reason": err.Error(), "items": []svc.Service{}})
		return
	}
	ok(w, map[string]any{"supported": true, "items": items})
}

type serviceActionReq struct {
	Name    string `json:"name"`
	Action  string `json:"action"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	var req serviceActionReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	if strings.EqualFold(req.Name, "hello-panel") && (req.Action == "stop" || req.Action == "restart") {
		fail(w, http.StatusBadRequest, CodeBadRequest, "不能从面板内部停止或重启面板自身。如需操作，请通过 SSH 执行 systemctl 命令")
		return
	}
	cur := s.current(r)
	start := time.Now()
	err := svc.ServiceAction(req.Name, req.Action)
	s.Audit.Log(store.AuditEntry{
		Time: start, User: cur.user.Username, Action: "service_" + req.Action,
		Target: req.Name, IP: s.clientIP(r), OK: err == nil, Msg: errString(err),
	})
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "操作完成", map[string]any{"elapsed_ms": time.Since(start).Milliseconds()})
}

func (s *Server) handleDockerList(w http.ResponseWriter, r *http.Request) {
	if !docker.Available() {
		ok(w, map[string]any{"available": false, "items": []docker.Container{},
			"reason": "这台服务器还没有安装 Docker"})
		return
	}
	items, err := docker.List()
	if err != nil {
		ok(w, map[string]any{"available": false, "items": []docker.Container{}, "reason": err.Error()})
		return
	}
	ok(w, map[string]any{"available": true, "items": items})
}

type dockerActionReq struct {
	ID      string `json:"id"`
	Action  string `json:"action"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) handleDockerAction(w http.ResponseWriter, r *http.Request) {
	var req dockerActionReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	err := docker.Action(req.ID, req.Action)
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: cur.user.Username, Action: "docker_" + req.Action,
		Target: req.ID, IP: s.clientIP(r), OK: err == nil, Msg: errString(err),
	})
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	ok(w, nil)
}

func (s *Server) handleDockerLogs(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	logs, err := docker.Logs(id, 300)
	if err != nil && logs == "" {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	ok(w, map[string]any{"logs": logs, "warning": errString(err)})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
