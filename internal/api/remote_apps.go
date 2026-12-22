package api

import (
	"net/http"
	"strings"

	"hellopanel/internal/appstore"
	"hellopanel/internal/sites"
)

func (s *Server) handleAppsCatalog(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(s.Cfg.StoreURL) == "" {
		fail(w, http.StatusBadRequest, CodeFeatureOff, "未配置应用仓库地址（store_url）")
		return
	}
	cat, err := appstore.FetchCatalog(r.Context(), s.Cfg.StoreURL)
	if err != nil {
		fail(w, http.StatusBadGateway, CodeCommand, err.Error())
		return
	}
	ok(w, map[string]any{
		"source":       s.Cfg.StoreURL,
		"generated_at": cat.GeneratedAt,
		"apps":         cat.Apps,
		"installed":    s.Apps.RemoteApps(r.Context()),
		"docker":       s.Apps.DockerStatus(r.Context()),
	})
}

type remoteInstallReq struct {
	ID       string            `json:"id"`
	HostPort int               `json:"host_port"`
	Env      map[string]string `json:"env"`
	Domain   string            `json:"domain"`
	Replace  bool              `json:"replace"`
}

func (s *Server) handleRemoteInstall(w http.ResponseWriter, r *http.Request) {
	var req remoteInstallReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "缺少应用 ID")
		return
	}
	if strings.TrimSpace(s.Cfg.StoreURL) == "" {
		fail(w, http.StatusBadRequest, CodeFeatureOff, "未配置应用仓库地址（store_url）")
		return
	}
	cat, err := appstore.FetchCatalog(r.Context(), s.Cfg.StoreURL)
	if err != nil {
		fail(w, http.StatusBadGateway, CodeCommand, err.Error())
		return
	}
	var app *appstore.RemoteApp
	for i := range cat.Apps {
		if cat.Apps[i].ID == req.ID {
			app = &cat.Apps[i]
			break
		}
	}
	if app == nil {
		fail(w, http.StatusNotFound, CodeNotFound, "应用不存在或已下架")
		return
	}
	req.Domain = strings.ToLower(strings.TrimSpace(req.Domain))
	if req.Domain != "" {
		if err := sites.ValidateDomain(req.Domain); err != nil {
			fail(w, http.StatusBadRequest, CodeBadRequest, "域名无效："+err.Error())
			return
		}
		if app.ContainerPort <= 0 {
			fail(w, http.StatusBadRequest, CodeBadRequest, "该应用没有 Web 端口，不能绑定域名")
			return
		}
	}
	if app.DomainRequired && req.Domain == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "该应用安装时必须填写域名")
		return
	}
	if req.HostPort == 0 {
		req.HostPort = app.DefaultHostPort
	}
	if app.ContainerPort > 0 && req.HostPort == 0 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "该应用需要填写本机端口")
		return
	}
	for _, env := range app.Env {
		val := req.Env[env.Key]
		if val == "" {
			val = env.Default
		}
		if env.Required && strings.TrimSpace(val) == "" {
			fail(w, http.StatusBadRequest, CodeBadRequest, "请填写："+firstNonEmpty(env.Label, env.Key))
			return
		}
		if req.Env == nil {
			req.Env = map[string]string{}
		}
		req.Env[env.Key] = val
	}
	job, err := s.Apps.StartRemoteInstall(appstore.RemoteInstallOptions{
		App: *app, HostPort: req.HostPort, Env: req.Env, Domain: req.Domain, Replace: req.Replace,
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "remote_app_install", req.ID+" "+app.Version, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "应用安装任务已开始", map[string]any{
		"job_id": job.ID, "host_port": req.HostPort, "container_port": app.ContainerPort, "domain": req.Domain,
	})
}

type remoteControlReq struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

func (s *Server) handleRemoteControl(w http.ResponseWriter, r *http.Request) {
	var req remoteControlReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Action != "start" && req.Action != "stop" && req.Action != "restart" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "不支持的操作")
		return
	}
	err := s.Apps.ControlRemote(r.Context(), req.ID, req.Action)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "remote_app_control", req.ID+" "+req.Action, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "操作成功", nil)
}

type remoteRemoveReq struct {
	ID         string `json:"id"`
	DeleteData bool   `json:"delete_data"`
	Confirm    bool   `json:"confirm"`
}

func (s *Server) handleRemoteRemove(w http.ResponseWriter, r *http.Request) {
	var req remoteRemoveReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !req.Confirm {
		fail(w, http.StatusBadRequest, CodeBadRequest, "缺少删除确认")
		return
	}
	err := s.Apps.RemoveRemote(r.Context(), req.ID, req.DeleteData)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "remote_app_remove", req.ID, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	okMsg(w, "应用已删除", nil)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
