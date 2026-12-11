package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/svc"
)

var dbNameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func dbFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

type databaseReq struct {
	Container string `json:"container"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Password  string `json:"password"`
}

func (s *Server) dbPassword(container string) (string, error) {
	if !strings.HasPrefix(container, "hello-panel-db-") {
		return "", errors.New("不是面板管理的数据库")
	}
	data, err := os.ReadFile(filepath.Join("/var/lib/hello-panel/db", container, "root-password"))
	if err != nil {
		return "", errors.New("找不到数据库 root 密码，请通过应用商店重新安装")
	}
	return strings.TrimSpace(string(data)), nil
}

func (s *Server) dbQuery(ctx context.Context, container, sql string) (string, error) {
	pass, err := s.dbPassword(container)
	if err != nil {
		return "", err
	}
	running, err := s.dbContainerRunning(ctx, container)
	if err != nil {
		return "", err
	}
	if !running {
		return "", errDBStopped
	}
	res := svc.Run(ctx, 30*time.Second, "docker", "exec", container,
		"mysql", "-uroot", "-p"+pass, "-N", "-B", "-e", sql)
	if res.Failed() {
		return res.Stdout, errors.New(dbFirstLine(res.Message()))
	}
	return res.Stdout, nil
}

var errDBStopped = errors.New("数据库实例已停止，请先启动实例")

// dbContainerRunning 检查面板管理的数据库容器是否正在运行。
func (s *Server) dbContainerRunning(ctx context.Context, container string) (bool, error) {
	inspect := svc.Run(ctx, 5*time.Second, "docker", "inspect", "-f", "{{.State.Running}}", container)
	if inspect.Failed() {
		return false, errors.New("数据库容器不存在，请到应用商店重新安装")
	}
	return strings.TrimSpace(inspect.Stdout) == "true", nil
}

func (s *Server) handleDatabaseInstances(w http.ResponseWriter, r *http.Request) {
	runtimes, docker := s.Apps.ListDB(r.Context())
	ok(w, map[string]any{"instances": runtimes, "docker": docker})
}

func (s *Server) handleDatabaseList(w http.ResponseWriter, r *http.Request) {
	container := strings.TrimSpace(r.URL.Query().Get("container"))
	out, err := s.dbQuery(r.Context(), container, `
SELECT s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME,
       IFNULL(ROUND(SUM(t.DATA_LENGTH + t.INDEX_LENGTH) / 1024 / 1024, 2), 0)
FROM information_schema.SCHEMATA s
LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
WHERE s.SCHEMA_NAME NOT IN ('information_schema','performance_schema','mysql','sys')
GROUP BY s.SCHEMA_NAME, s.DEFAULT_CHARACTER_SET_NAME
ORDER BY s.SCHEMA_NAME`)
	if err != nil {
		if errors.Is(err, errDBStopped) {
			failData(w, http.StatusConflict, CodeConflict, err.Error(), map[string]any{
				"stopped": true, "container": container,
			})
			return
		}
		fail(w, http.StatusBadRequest, CodeCommand, "读取数据库失败："+err.Error())
		return
	}
	type item struct {
		Name    string  `json:"name"`
		Charset string  `json:"charset"`
		SizeMB  float64 `json:"size_mb"`
	}
	items := []item{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		size, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		items = append(items, item{Name: parts[0], Charset: parts[1], SizeMB: size})
	}
	ok(w, map[string]any{"container": container, "databases": items})
}

func (s *Server) handleDatabaseCreate(w http.ResponseWriter, r *http.Request) {
	var req databaseReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		req.Username = req.Name
	}
	if !dbNameRe.MatchString(req.Name) || !dbNameRe.MatchString(req.Username) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "数据库名和用户名只能包含字母、数字、下划线")
		return
	}
	if len(req.Password) < 8 {
		fail(w, http.StatusBadRequest, CodeBadRequest, "数据库密码至少 8 位")
		return
	}
	pass := strings.ReplaceAll(strings.ReplaceAll(req.Password, `\`, `\\`), `'`, `''`)
	sql := fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci; CREATE USER '%s'@'%%' IDENTIFIED BY '%s'; GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%'; FLUSH PRIVILEGES;",
		req.Name, req.Username, pass, req.Name, req.Username)
	if _, err := s.dbQuery(r.Context(), req.Container, sql); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, "创建数据库失败："+err.Error())
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "database_create", req.Name, r, nil)
	okMsg(w, "数据库创建成功", map[string]any{
		"name": req.Name, "username": req.Username, "password": req.Password,
	})
}

func (s *Server) handleDatabaseDrop(w http.ResponseWriter, r *http.Request) {
	var req databaseReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !dbNameRe.MatchString(req.Name) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "数据库名不合法")
		return
	}
	if _, err := s.dbQuery(r.Context(), req.Container, "DROP DATABASE `"+req.Name+"`"); err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, "删除数据库失败："+err.Error())
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "database_drop", req.Name, r, nil)
	okMsg(w, "数据库已删除", nil)
}

func (s *Server) handleDatabaseBackup(w http.ResponseWriter, r *http.Request) {
	var req databaseReq
	if err := decodeJSON(w, r, &req); err != nil {
		failErr(w, http.StatusBadRequest, err)
		return
	}
	if !dbNameRe.MatchString(req.Name) {
		fail(w, http.StatusBadRequest, CodeBadRequest, "数据库名不合法")
		return
	}
	pass, err := s.dbPassword(req.Container)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	running, err := s.dbContainerRunning(r.Context(), req.Container)
	if err != nil {
		fail(w, http.StatusBadRequest, CodeCommand, err.Error())
		return
	}
	if !running {
		fail(w, http.StatusConflict, CodeConflict, errDBStopped.Error())
		return
	}
	res := svc.Run(r.Context(), 5*time.Minute, "docker", "exec", req.Container,
		"mysqldump", "-uroot", "-p"+pass, "--single-transaction", "--routines", "--triggers", "--databases", req.Name)
	if res.Failed() {
		fail(w, http.StatusBadRequest, CodeCommand, "备份失败："+dbFirstLine(res.Message()))
		return
	}
	dir := filepath.Join("/var/lib/hello-panel/db/backups", req.Container)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "创建备份目录失败")
		return
	}
	name := fmt.Sprintf("%s-%s.sql", req.Name, time.Now().Format("20060102-150405"))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(res.Stdout), 0o600); err != nil {
		fail(w, http.StatusInternalServerError, CodeInternal, "写入备份失败")
		return
	}
	cur := s.current(r)
	s.auditWrite(cur.user.Username, "database_backup", req.Name, r, nil)
	okMsg(w, "备份已生成", map[string]any{"file": name, "size": len(res.Stdout)})
}

func (s *Server) handleDatabaseDownload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.TrimSpace(r.URL.Query().Get("file")))
	if name == "" || name == "." || name == ".." {
		fail(w, http.StatusBadRequest, CodeBadRequest, "文件名不合法")
		return
	}
	path := filepath.Join("/var/lib/hello-panel/db/backups", name)
	matches, _ := filepath.Glob(filepath.Join("/var/lib/hello-panel/db/backups", "*", name))
	if len(matches) == 1 {
		path = matches[0]
	}
	base := filepath.Clean("/var/lib/hello-panel/db/backups") + string(os.PathSeparator)
	if !strings.HasPrefix(filepath.Clean(path), base) {
		fail(w, http.StatusForbidden, CodeForbidden, "路径不允许下载")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail(w, http.StatusNotFound, CodeNotFound, "备份文件不存在")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(path)+`"`)
	w.Header().Set("Content-Type", "application/sql")
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
}
