package api

import (
	"net/http"
	"strconv"
	"strings"

	"hellopanel/internal/appstore"
)

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	apps, pm := s.Apps.List(r.Context())
	ok(w, map[string]any{
		"apps":            apps,
		"package_manager": pm,
		"jobs":            s.Apps.Jobs(),
	})
}

func (s *Server) handleAppsActive(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"jobs": s.Apps.Active()})
}

func (s *Server) handleAppHistory(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"jobs": s.Apps.Jobs()})
}

func (s *Server) handleDB(w http.ResponseWriter, r *http.Request) {
	runtimes, docker := s.Apps.ListDB(r.Context())
	ok(w, map[string]any{
		"images":    appstore.DBImages,
		"runtimes":  runtimes,
		"docker":    docker,
		"next_port": s.Apps.NextFreeDB(3306),
	})
}

func (s *Server) handleDBPort(w http.ResponseWriter, r *http.Request) {
	port, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("port")))
	available, suggested := s.Apps.CheckDBPort(port)
	ok(w, map[string]any{"port": port, "available": available, "suggested": suggested})
}

type dbInstallReq struct {
	Type         string `json:"type"`
	Version      string `json:"version"`
	Port         int    `json:"port"`
	RootPassword string `json:"root_password"`
}

func (s *Server) handleDBInstall(w http.ResponseWriter, r *http.Request) {
	var req dbInstallReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	job, err := s.Apps.StartDBInstall(appstore.DBInstallOptions{
		Type: req.Type, Version: req.Version, Port: req.Port, RootPassword: req.RootPassword,
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "db_install", req.Type+" "+req.Version, r, err)
	if err != nil {
		data := map[string]any{}
		if strings.Contains(err.Error(), "已被占用") {
			data["suggested_port"] = s.Apps.NextFreeDB(3306)
		}
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), data)
		return
	}
	okMsg(w, "数据库安装任务已开始", map[string]any{"job_id": job.ID})
}

type dbControlReq struct {
	Container string `json:"container"`
	Action    string `json:"action"`
}

func (s *Server) handleDBControl(w http.ResponseWriter, r *http.Request) {
	var req dbControlReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	log, err := s.Apps.ControlDB(r.Context(), strings.TrimSpace(req.Container), strings.TrimSpace(req.Action))
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "db_control", req.Container, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "操作成功", map[string]any{"log": log})
}

type appInstallReq struct {
	ID string `json:"id"`
}

func (s *Server) handleAppInstall(w http.ResponseWriter, r *http.Request) {
	var req appInstallReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	job, err := s.Apps.StartInstall(req.ID)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "app_install", req.ID, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "安装任务已开始", map[string]any{"job_id": job.ID})
}

func (s *Server) handleDockerInstall(w http.ResponseWriter, r *http.Request) {
	job, err := s.Apps.StartDockerInstall()
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "docker_install", "docker", r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "Docker 安装任务已开始", map[string]any{"job_id": job.ID})
}

func (s *Server) handleAppJob(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "缺少任务 id")
		return
	}
	job, found := s.Apps.Job(id)
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "任务不存在或已过期")
		return
	}
	ok(w, job)
}

type appControlReq struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

func (s *Server) handleAppControl(w http.ResponseWriter, r *http.Request) {
	var req appControlReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Action = strings.TrimSpace(req.Action)
	out, err := s.Apps.Control(r.Context(), req.ID, req.Action)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "app_"+req.Action, req.ID, r, err)
	if err != nil {
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), map[string]any{"log": out})
		return
	}
	okMsg(w, "操作成功", map[string]any{"log": out})
}

func (s *Server) handlePHP(w http.ResponseWriter, r *http.Request) {
	runtimes, docker := s.Apps.ListPHP(r.Context())
	ok(w, map[string]any{
		"versions":   appstore.PHPImages,
		"extensions": appstore.PHPExtensions,
		"runtimes":   runtimes,
		"docker":     docker,
		"next_port":  s.Apps.NextFreePHP(9001),
	})
}

func (s *Server) handlePHPPort(w http.ResponseWriter, r *http.Request) {
	port, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("port")))
	available, suggested := s.Apps.CheckPHPPort(port)
	ok(w, map[string]any{"port": port, "available": available, "suggested": suggested})
}

func (s *Server) handlePHPInstall(w http.ResponseWriter, r *http.Request) {
	var req appstore.PHPInstallOptions
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	job, err := s.Apps.StartPHPInstall(req)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "php_install", req.Version, r, err)
	if err != nil {
		data := map[string]any{}
		if strings.Contains(err.Error(), "已被占用") {
			data["suggested_port"] = s.Apps.NextFreePHP(req.Port)
		}
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), data)
		return
	}
	okMsg(w, "PHP 安装任务已开始", map[string]any{"job_id": job.ID})
}

type phpControlReq struct {
	Container string `json:"container"`
	Action    string `json:"action"`
}

func (s *Server) handlePHPControl(w http.ResponseWriter, r *http.Request) {
	var req phpControlReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	out, err := s.Apps.ControlPHP(r.Context(), req.Container, req.Action)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "php_"+req.Action, req.Container, r, err)
	if err != nil {
		failData(w, http.StatusBadRequest, CodeCommand, err.Error(), map[string]any{"log": out})
		return
	}
	okMsg(w, "操作成功", map[string]any{"log": out})
}
