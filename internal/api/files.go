package api

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"hellopanel/internal/store"
)

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		p = s.Files.Roots()[0]
	}
	entries, err := s.Files.List(p)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	abs, _ := s.Files.Resolve(p)
	parent := ""
	if abs != "" {
		if dir := filepath.Dir(abs); dir != abs {
			if _, err := s.Files.Resolve(dir); err == nil {
				parent = dir
			}
		}
	}
	ok(w, map[string]any{
		"path":       abs,
		"parent":     parent,
		"roots":      s.Files.Roots(),
		"entries":    entries,
		"max_upload": s.Files.MaxUpload(),
	})
}

func (s *Server) handleFileStat(w http.ResponseWriter, r *http.Request) {
	e, err := s.Files.Stat(r.URL.Query().Get("path"))
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	ok(w, e)
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	content, truncated, err := s.Files.ReadText(p, 2<<20)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	e, _ := s.Files.Stat(p)
	ok(w, map[string]any{
		"path": e.Path, "name": e.Name, "content": content,
		"truncated": truncated, "size": e.Size, "mtime": e.ModTime,
	})
}

type fileWriteReq struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	var req fileWriteReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Content) > 8<<20 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "文件内容超过 8MB，请下载后用本地编辑器修改")
		return
	}
	cur := s.current(r)
	err := s.Files.WriteText(req.Path, req.Content)
	s.auditWrite(cur.user.Username, "file_write", req.Path, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "文件已保存", nil)
}

type mkdirReq struct {
	Path string `json:"path"`
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
	var req mkdirReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	cur := s.current(r)
	err := s.Files.Mkdir(req.Path)
	s.auditWrite(cur.user.Username, "file_mkdir", req.Path, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "目录已创建", nil)
}

type renameReq struct {
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	Overwrite bool   `json:"overwrite"`
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var req renameReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	cur := s.current(r)
	err := s.Files.Rename(req.Src, req.Dst, req.Overwrite)
	s.auditWrite(cur.user.Username, "file_rename", req.Src+" -> "+req.Dst, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "已重命名", nil)
}

type chmodReq struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

func (s *Server) handleFileChmod(w http.ResponseWriter, r *http.Request) {
	var req chmodReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	cur := s.current(r)
	err := s.Files.Chmod(req.Path, req.Mode)
	s.auditWrite(cur.user.Username, "file_chmod", req.Path+" "+req.Mode, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "权限已修改", nil)
}

type deleteFilesReq struct {
	Paths   []string `json:"paths"`
	Confirm bool     `json:"confirm"`
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	var req deleteFilesReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := requireConfirm(req.Confirm); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	if len(req.Paths) == 0 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "没有选择要删除的文件")
		return
	}
	if len(req.Paths) > 100 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "一次最多删除 100 项")
		return
	}
	cur := s.current(r)
	type failure struct {
		Path string `json:"path"`
		Msg  string `json:"msg"`
	}
	var failures []failure
	deleted := 0
	for _, p := range req.Paths {
		err := s.Files.MoveToTrash(p)
		s.auditWrite(cur.user.Username, "file_trash", p, r, err)
		if err != nil {
			failures = append(failures, failure{Path: p, Msg: err.Error()})
			continue
		}
		deleted++
	}
	if deleted == 0 && len(failures) > 0 {
		fail(w, http.StatusBadRequest, CodeBadRequest, failures[0].Msg)
		return
	}
	okMsg(w, "已移入回收站", map[string]any{"deleted": deleted, "failures": failures})
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	max := s.Files.MaxUpload()
	r.Body = http.MaxBytesReader(w, r.Body, max+(64<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "上传解析失败（可能文件过大）："+err.Error())
		return
	}
	dir := r.FormValue("path")
	file, header, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, "没有收到文件")
		return
	}
	defer file.Close()
	cur := s.current(r)
	n, err := s.Files.Save(dir, header.Filename, file)
	s.auditWrite(cur.user.Username, "file_upload", filepath.Join(dir, header.Filename), r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "上传成功", map[string]any{"name": header.Filename, "size": n})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	f, st, err := s.Files.Open(p)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()
	name := st.Name()
	ctype := "application/octet-stream"
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition",
		"attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

type compressReq struct {
	Paths []string `json:"paths"`
	Dest  string   `json:"dest"`
}

func (s *Server) handleFileCompress(w http.ResponseWriter, r *http.Request) {
	var req compressReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.Dest) == "" {
		fail(w, http.StatusBadRequest, CodeBadRequest, "请填写压缩包路径，例如 /www/wwwroot/a.zip")
		return
	}
	cur := s.current(r)
	size, err := s.Files.Compress(req.Paths, req.Dest)
	s.auditWrite(cur.user.Username, "file_compress", req.Dest, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, "压缩完成", map[string]any{"dest": req.Dest, "size": size})
}

type extractReq struct {
	Path string `json:"path"`
	Dest string `json:"dest"`
}

func (s *Server) handleFileExtract(w http.ResponseWriter, r *http.Request) {
	var req extractReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	abs, err := s.Files.Resolve(req.Path)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	dest := strings.TrimSpace(req.Dest)
	if dest == "" {
		dest = filepath.Dir(abs)
	}
	cur := s.current(r)
	n, err := s.Files.Extract(req.Path, dest)
	s.auditWrite(cur.user.Username, "file_extract", req.Path+" -> "+dest, r, err)
	if err != nil {
		s.failFromErr(w, http.StatusBadRequest, err)
		return
	}
	okMsg(w, fmt.Sprintf("解压完成，共 %d 个文件", n), map[string]any{"dest": dest, "count": n})
}

func (s *Server) handleTrashList(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{"items": s.Files.ListTrash()})
}

type trashReq struct {
	ID string `json:"id"`
}

func (s *Server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	var req trashReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Files.RestoreTrash(req.ID); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "trash_restore", req.ID, r, nil)
	okMsg(w, "已恢复到原位置", nil)
}

func (s *Server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	var req trashReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.Files.PurgeTrash(req.ID); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "trash_purge", req.ID, r, nil)
	okMsg(w, "已永久删除", nil)
}

func (s *Server) handleTrashEmpty(w http.ResponseWriter, r *http.Request) {
	if err := s.Files.EmptyTrash(); err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "trash_empty", "", r, nil)
	okMsg(w, "回收站已清空", nil)
}
func (s *Server) auditWrite(user, action, target string, r *http.Request, err error) {
	s.Audit.Log(store.AuditEntry{
		Time: time.Now(), User: user, Action: action, Target: target,
		IP: s.clientIP(r), OK: err == nil, Msg: errString(err),
	})
}
