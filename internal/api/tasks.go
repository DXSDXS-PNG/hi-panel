package api

import (
	"net/http"
	"strings"
	"time"

	"hellopanel/internal/cronjob"
	"hellopanel/internal/store"
)

type taskView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Cron      string `json:"cron"`
	Command   string `json:"command"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
	Describe  string `json:"describe"`
}

func toTaskViews(st *store.State) []taskView {
	out := make([]taskView, 0, len(st.Tasks))
	for _, t := range st.Tasks {
		out = append(out, taskView{
			ID: t.ID, Name: t.Name, Cron: t.Cron, Command: t.Command,
			Enabled: t.Enabled, CreatedAt: t.CreatedAt.Format(time.RFC3339),
			Describe: cronjob.Describe(t.Cron),
		})
	}
	return out
}

func (s *Server) handleTaskList(w http.ResponseWriter, r *http.Request) {
	var items []taskView
	_ = s.Store.View(func(st *store.State) error {
		items = toTaskViews(st)
		return nil
	})
	ok(w, map[string]any{
		"supported": cronjob.Supported(),
		"items":     items,
		"cron_file": "/etc/cron.d/hello-panel",
		"hint":      "计划任务以 root 身份执行，请只运行你信任的命令",
	})
}

type taskReq struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Cron    string `json:"cron"`
	Command string `json:"command"`
	Enabled *bool  `json:"enabled"`
}

func (s *Server) validateTask(req *taskReq) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Cron = strings.TrimSpace(req.Cron)
	req.Command = strings.TrimSpace(req.Command)
	if req.Name == "" {
		req.Name = "未命名任务"
	}
	if len([]rune(req.Name)) > 60 {
		return errText("任务名称太长（最多 60 个字）")
	}
	if err := cronjob.ValidateCron(req.Cron); err != nil {
		return err
	}
	if err := cronjob.ValidateCommand(req.Command); err != nil {
		return err
	}
	return nil
}

func errText(s string) error { return &textError{s} }

type textError struct{ s string }

func (e *textError) Error() string { return e.s }

// syncTasks 先把候选任务同步到系统 cron，成功后再落盘，避免状态与系统不一致。
func (s *Server) syncTasks(candidate []store.Task) error {
	ct := make([]cronjob.Task, 0, len(candidate))
	for _, t := range candidate {
		ct = append(ct, cronjob.Task{ID: t.ID, Name: t.Name, Cron: t.Cron, Command: t.Command, Enabled: t.Enabled})
	}
	return s.Cron.Sync(ct)
}

func (s *Server) handleTaskCreate(w http.ResponseWriter, r *http.Request) {
	if !cronjob.Supported() {
		fail(w, http.StatusBadRequest, CodeFeatureOff, "计划任务仅支持 Linux 服务器")
		return
	}
	var req taskReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.validateTask(&req); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	task := store.Task{
		ID: randID(), Name: req.Name, Cron: req.Cron, Command: req.Command,
		Enabled: enabled, CreatedAt: time.Now(),
	}
	var candidate []store.Task
	_ = s.Store.View(func(st *store.State) error {
		candidate = append(candidate, st.Tasks...)
		return nil
	})
	candidate = append(candidate, task)
	if err := s.syncTasks(candidate); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, "写入系统计划任务失败："+err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Tasks = append(st.Tasks, task)
		return nil
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "task_create", task.Name, r, nil)
	okMsg(w, "计划任务已创建", map[string]any{"id": task.ID})
}

func (s *Server) handleTaskUpdate(w http.ResponseWriter, r *http.Request) {
	var req taskReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.validateTask(&req); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	var candidate []store.Task
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for _, t := range st.Tasks {
			if req.ID != "" && t.ID == req.ID {
				found = true
				t.Name, t.Cron, t.Command = req.Name, req.Cron, req.Command
				if req.Enabled != nil {
					t.Enabled = *req.Enabled
				}
			}
			candidate = append(candidate, t)
		}
		return nil
	})
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "任务不存在")
		return
	}
	if err := s.syncTasks(candidate); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, "写入系统计划任务失败："+err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Tasks = candidate
		return nil
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "task_update", req.Name, r, nil)
	okMsg(w, "任务已更新", nil)
}

type toggleTaskReq struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

func (s *Server) handleTaskToggle(w http.ResponseWriter, r *http.Request) {
	var req toggleTaskReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	var candidate []store.Task
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for _, t := range st.Tasks {
			if t.ID == req.ID {
				t.Enabled = req.Enabled
				found = true
			}
			candidate = append(candidate, t)
		}
		return nil
	})
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "任务不存在")
		return
	}
	if err := s.syncTasks(candidate); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Tasks = candidate
		return nil
	})
	msg := "任务已启用"
	if !req.Enabled {
		msg = "任务已暂停"
	}
	okMsg(w, msg, nil)
}

type taskIDReq struct {
	ID      string `json:"id"`
	Confirm bool   `json:"confirm"`
}

func (s *Server) handleTaskDelete(w http.ResponseWriter, r *http.Request) {
	var req taskIDReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	var candidate []store.Task
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for _, t := range st.Tasks {
			if t.ID == req.ID {
				found = true
				continue
			}
			candidate = append(candidate, t)
		}
		return nil
	})
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "任务不存在")
		return
	}
	if err := s.syncTasks(candidate); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Tasks = candidate
		return nil
	})
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "task_delete", req.ID, r, nil)
	okMsg(w, "任务已删除", nil)
}

func (s *Server) handleTaskRun(w http.ResponseWriter, r *http.Request) {
	var req taskIDReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	var task store.Task
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for _, t := range st.Tasks {
			if t.ID == req.ID {
				task = t
				found = true
			}
		}
		return nil
	})
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "任务不存在")
		return
	}
	cur := s.current(r)
	out, err := cronjob.RunNow(task.Command)
	s.auditWrite(cur.user.Username, "task_run", task.Name, r, err)
	if err != nil {
		failData(w, http.StatusBadRequest, CodeCommand, "执行失败："+err.Error(), map[string]any{"output": out})
		return
	}
	okMsg(w, "执行完成", map[string]any{"output": out})
}
