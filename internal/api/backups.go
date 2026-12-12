package api

import (
	"net/http"
	"sort"
	"strings"

	"hellopanel/internal/store"
)

func (s *Server) handleBackupList(w http.ResponseWriter, r *http.Request) {
	var items []store.Backup
	_ = s.Store.View(func(st *store.State) error {
		items = append(items, st.Backups...)
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	ok(w, map[string]any{"backups": items})
}

type backupCreateReq struct {
	Sites        []string `json:"sites"`
	IncludeFiles bool     `json:"include_files"`
	IncludeDB    bool     `json:"include_db"`
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request) {
	var req backupCreateReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Sites) == 0 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请选择要备份的站点")
		return
	}
	if !req.IncludeFiles && !req.IncludeDB {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请选择文件或数据库")
		return
	}
	cur := s.current(r)
	var created []store.Backup
	var errs []string
	for _, domain := range req.Sites {
		var site store.Site
		found := false
		_ = s.Store.View(func(st *store.State) error {
			if v := store.FindSite(st, domain); v != nil {
				site, found = *v, true
			}
			return nil
		})
		if !found {
			errs = append(errs, domain+"：站点不存在")
			continue
		}
		b, err := s.Backups.Create(r.Context(), site, req.IncludeFiles, req.IncludeDB, "manual")
		s.auditWrite(cur.user.Username, "backup_create", domain, r, err)
		if err != nil {
			errs = append(errs, domain+"："+err.Error())
			continue
		}
		created = append(created, b)
	}
	if len(created) > 0 {
		_ = s.Store.Update(func(st *store.State) error {
			st.Backups = append(st.Backups, created...)
			st.Backups = s.Backups.Cleanup(r.Context(), st.Backups)
			return nil
		})
	}
	if len(created) == 0 {
		fail(w, http.StatusBadRequest, CodeCommand, strings.Join(errs, "；"))
		return
	}
	okMsg(w, "备份完成", map[string]any{"backups": created, "errors": errs})
}

type backupDeleteReq struct {
	ID string `json:"id"`
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	var req backupDeleteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	var target store.Backup
	found := false
	_ = s.Store.View(func(st *store.State) error {
		for _, b := range st.Backups {
			if b.ID == req.ID {
				target, found = b, true
				break
			}
		}
		return nil
	})
	if !found {
		fail(w, http.StatusNotFound, CodeNotFound, "备份不存在")
		return
	}
	err := s.Backups.Delete(target)
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "backup_delete", target.Domain, r, err)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		kept := st.Backups[:0]
		for _, b := range st.Backups {
			if b.ID != target.ID {
				kept = append(kept, b)
			}
		}
		st.Backups = kept
		return nil
	})
	okMsg(w, "备份已删除", nil)
}

type backupRestoreReq struct {
	ID      string `json:"id"`
	Confirm string `json:"confirm"`
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var req backupRestoreReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	var backup store.Backup
	var site store.Site
	foundBackup, foundSite := false, false
	_ = s.Store.View(func(st *store.State) error {
		for _, b := range st.Backups {
			if b.ID == req.ID {
				backup, foundBackup = b, true
				break
			}
		}
		if foundBackup {
			if v := store.FindSite(st, backup.Domain); v != nil {
				site, foundSite = *v, true
			}
		}
		return nil
	})
	if !foundBackup {
		fail(w, http.StatusNotFound, CodeNotFound, "备份不存在")
		return
	}
	if !foundSite {
		fail(w, http.StatusBadRequest, CodeBadRequest, "站点已不存在，无法恢复")
		return
	}
	if strings.TrimSpace(req.Confirm) != backup.Domain {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请输入域名确认恢复")
		return
	}
	cur := s.current(r)
	pre, err := s.Backups.Create(r.Context(), site, backup.IncludeFiles, backup.IncludeDB, "pre-restore")
	if err != nil {
		s.auditWrite(cur.user.Username, "backup_restore", backup.Domain, r, err)
		fail(w, http.StatusBadRequest, CodeCommand, "创建恢复前快照失败："+err.Error())
		return
	}
	if err := s.Backups.Restore(r.Context(), backup, site); err != nil {
		s.auditWrite(cur.user.Username, "backup_restore", backup.Domain, r, err)
		fail(w, http.StatusInternalServerError, CodeCommand, "恢复失败："+err.Error())
		return
	}
	_ = s.Store.Update(func(st *store.State) error {
		st.Backups = append(st.Backups, pre)
		st.Backups = s.Backups.Cleanup(r.Context(), st.Backups)
		return nil
	})
	s.auditWrite(cur.user.Username, "backup_restore", backup.Domain, r, nil)
	okMsg(w, "恢复完成", map[string]any{"pre_restore": pre})
}
