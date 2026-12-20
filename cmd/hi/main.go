// Hi Panel Remote Tool: local browser-based SSH/SFTP client for Windows.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"hellopanel/internal/terminal"
)

const appTitle = "你好面板远程工具"

//go:embed web
var webFS embed.FS

type Server struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	User      string    `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

type diskState struct {
	Servers    []Server          `json:"servers"`
	KnownHosts map[string]string `json:"known_hosts,omitempty"`
}

type Manager struct {
	mu        sync.Mutex
	dir       string
	statePath string
	state     diskState
	sessions  map[string]*Session
}

type Session struct {
	ID          string
	Server      Server
	Client      *ssh.Client
	SFTP        *sftp.Client
	Fingerprint string
	mu          sync.Mutex
}

func (s *Session) getSFTP() (*sftp.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.SFTP != nil {
		return s.SFTP, nil
	}
	c, err := sftp.NewClient(s.Client)
	if err != nil {
		return nil, err
	}
	s.SFTP = c
	return c, nil
}

func newManager(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{dir: dir, statePath: filepath.Join(dir, "remote.json"), sessions: map[string]*Session{}}
	m.state.KnownHosts = map[string]string{}
	if data, err := os.ReadFile(m.statePath); err == nil && len(data) > 0 {
		_ = json.Unmarshal(data, &m.state)
		if m.state.KnownHosts == nil {
			m.state.KnownHosts = map[string]string{}
		}
	}
	return m, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (m *Manager) saveLocked() error {
	data, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.statePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.statePath)
}

func (m *Manager) listServers() []Server {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Server(nil), m.state.Servers...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (m *Manager) serverByID(id string) (Server, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return Server{}, false
}

func (m *Manager) addServer(name, host, user string, port int) (Server, error) {
	name = strings.TrimSpace(name)
	host = strings.TrimSpace(host)
	user = strings.TrimSpace(user)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\") {
		return Server{}, errors.New("服务器地址不正确")
	}
	if port <= 0 || port > 65535 {
		return Server{}, errors.New("端口不正确")
	}
	if user == "" {
		user = "root"
	}
	if name == "" {
		name = host
	}
	s := Server{ID: randomHex(8), Name: name, Host: host, Port: port, User: user, CreatedAt: time.Now()}
	m.mu.Lock()
	m.state.Servers = append(m.state.Servers, s)
	err := m.saveLocked()
	m.mu.Unlock()
	return s, err
}

func (m *Manager) deleteServer(id string) error {
	m.mu.Lock()
	var kept []Server
	for _, s := range m.state.Servers {
		if s.ID != id {
			kept = append(kept, s)
		} else {
			for sid, sess := range m.sessions {
				if sess.Server.ID == id {
					if sess.SFTP != nil {
						_ = sess.SFTP.Close()
					}
					_ = sess.Client.Close()
					delete(m.sessions, sid)
				}
			}
		}
	}
	m.state.Servers = kept
	err := m.saveLocked()
	m.mu.Unlock()
	return err
}

func (m *Manager) hostKeyCallback(addr string) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		m.mu.Lock()
		defer m.mu.Unlock()
		if old, ok := m.state.KnownHosts[addr]; ok {
			if old != fp {
				return fmt.Errorf("服务器主机密钥已变化（%s）", fp)
			}
			return nil
		}
		m.state.KnownHosts[addr] = fp
		return m.saveLocked()
	}
}

func (m *Manager) connect(id, password string) (*Session, string, error) {
	srv, ok := m.serverByID(id)
	if !ok {
		return nil, "", errors.New("服务器不存在")
	}
	if password == "" {
		return nil, "", errors.New("请输入 SSH 密码")
	}
	addr := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
	cfg := &ssh.ClientConfig{
		User:            srv.User,
		Auth:            []ssh.AuthMethod{ssh.Password(password)},
		HostKeyCallback: m.hostKeyCallback(addr),
		Timeout:         12 * time.Second,
	}
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, "", err
	}
	id2 := randomHex(16)
	sess := &Session{ID: id2, Server: srv, Client: client}
	m.mu.Lock()
	m.sessions[id2] = sess
	fp := m.state.KnownHosts[addr]
	m.mu.Unlock()
	return sess, fp, nil
}

func (m *Manager) session(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

func (m *Manager) closeSession(id string) {
	m.mu.Lock()
	s := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if s != nil {
		if s.SFTP != nil {
			_ = s.SFTP.Close()
		}
		_ = s.Client.Close()
	}
}

func (m *Manager) closeAll() {
	m.mu.Lock()
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = map[string]*Session{}
	m.mu.Unlock()
	for _, s := range list {
		if s.SFTP != nil {
			_ = s.SFTP.Close()
		}
		_ = s.Client.Close()
	}
}

type App struct {
	manager *Manager
	token   string
	ui      fs.FS
}

func (a *App) auth(r *http.Request) bool {
	c, err := r.Cookie("hi_token")
	return err == nil && c.Value == a.token
}

func (a *App) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.auth(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/" {
		if token := r.URL.Query().Get("token"); token != "" {
			if token != a.token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "hi_token", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
	}
	if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/") {
		if !a.auth(r) {
			if r.URL.Path != "/" && !strings.HasSuffix(r.URL.Path, ".css") && !strings.HasSuffix(r.URL.Path, ".js") {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			} else {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
			}
			return
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	} else if ext := path.Ext(r.URL.Path); ext != "" {
		if t := mime.TypeByExtension(ext); t != "" {
			w.Header().Set("Content-Type", t)
		}
	}
	http.FileServer(http.FS(a.ui)).ServeHTTP(w, r)
}

func (a *App) handleServers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"ok": true, "servers": a.manager.listServers()})
	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
			Host string `json:"host"`
			Port int    `json:"port"`
			User string `json:"user"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式不正确")
			return
		}
		s, err := a.manager.addServer(req.Name, req.Host, req.User, req.Port)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "server": s})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "不支持的请求")
	}
}

func (a *App) handleServerDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := a.manager.deleteServer(req.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *App) handleConnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID       string `json:"id"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不正确")
		return
	}
	sess, fp, err := a.manager.connect(req.ID, req.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "连接失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "session": sess.ID, "fingerprint": fp, "server": sess.Server})
}

func (a *App) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Session string `json:"session"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&req)
	a.manager.closeSession(req.Session)
	writeJSON(w, map[string]any{"ok": true})
}

type fileItem struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	Dir     bool      `json:"dir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

func cleanRemotePath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" || p == "." {
		return "/root"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return path.Clean(p)
}

func (a *App) fileSession(w http.ResponseWriter, r *http.Request) *Session {
	sess := a.manager.session(r.URL.Query().Get("session"))
	if sess == nil {
		writeErr(w, http.StatusUnauthorized, "会话已失效，请重新连接")
		return nil
	}
	return sess
}

func (a *App) handleFiles(w http.ResponseWriter, r *http.Request) {
	sess := a.fileSession(w, r)
	if sess == nil {
		return
	}
	fsClient, err := sess.getSFTP()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "SFTP 不可用："+err.Error())
		return
	}
	switch r.URL.Path {
	case "/api/files/list":
		dir := cleanRemotePath(r.URL.Query().Get("path"))
		items, err := fsClient.ReadDir(dir)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取目录失败："+err.Error())
			return
		}
		out := make([]fileItem, 0, len(items))
		for _, it := range items {
			name := it.Name()
			if name == "." || name == ".." {
				continue
			}
			out = append(out, fileItem{Name: name, Path: path.Join(dir, name), Dir: it.IsDir(), Size: it.Size(), Mode: it.Mode().String(), ModTime: it.ModTime()})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Dir != out[j].Dir {
				return out[i].Dir
			}
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		})
		writeJSON(w, map[string]any{"ok": true, "path": dir, "items": out})
	case "/api/files/mkdir":
		var req struct {
			Session string `json:"session"`
			Path    string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式不正确")
			return
		}
		if err := fsClient.MkdirAll(cleanRemotePath(req.Path)); err != nil {
			writeErr(w, http.StatusBadRequest, "创建目录失败："+err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	case "/api/files/delete":
		var req struct {
			Session string `json:"session"`
			Path    string `json:"path"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "请求格式不正确")
			return
		}
		p := cleanRemotePath(req.Path)
		if p == "/" {
			writeErr(w, http.StatusBadRequest, "不能删除根目录")
			return
		}
		st, err := fsClient.Stat(p)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "文件不存在")
			return
		}
		if st.IsDir() {
			err = fsClient.RemoveDirectory(p)
		} else {
			err = fsClient.Remove(p)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "删除失败："+err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	default:
		writeErr(w, http.StatusNotFound, "接口不存在")
	}
}

func (a *App) handleDownload(w http.ResponseWriter, r *http.Request) {
	sess := a.fileSession(w, r)
	if sess == nil {
		return
	}
	p := cleanRemotePath(r.URL.Query().Get("path"))
	fsClient, err := sess.getSFTP()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "SFTP 不可用："+err.Error())
		return
	}
	f, err := fsClient.Open(p)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "打开文件失败："+err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "读取文件信息失败")
		return
	}
	name := path.Base(p)
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlPathEscape(name))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	_, _ = io.Copy(w, f)
}

func urlPathEscape(s string) string {
	// Lightweight percent-encoding for Content-Disposition filename.
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("-._~", rune(c)) {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	sess := a.fileSession(w, r)
	if sess == nil {
		return
	}
	dir := cleanRemotePath(r.URL.Query().Get("path"))
	fsClient, err := sess.getSFTP()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "SFTP 不可用："+err.Error())
		return
	}
	reader, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "上传格式不正确")
		return
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "上传中断")
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		name := path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		if name == "." || name == ".." || name == "" {
			_ = part.Close()
			writeErr(w, http.StatusBadRequest, "文件名不正确")
			return
		}
		dest := path.Join(dir, name)
		f, err := fsClient.Create(dest)
		if err != nil {
			_ = part.Close()
			writeErr(w, http.StatusBadRequest, "创建文件失败："+err.Error())
			return
		}
		n, err := io.Copy(f, part)
		_ = f.Close()
		_ = part.Close()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "写入失败："+err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "path": dest, "size": n})
	}
	writeErr(w, http.StatusBadRequest, "没有选择文件")
}

type wsOutput struct {
	conn *terminal.Conn
}

func (w wsOutput) Write(p []byte) (int, error) {
	if err := w.conn.WriteBinary(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (a *App) handleTerminal(w http.ResponseWriter, r *http.Request) {
	sess := a.manager.session(r.URL.Query().Get("session"))
	if sess == nil {
		http.Error(w, "session expired", http.StatusUnauthorized)
		return
	}
	ws, err := terminal.Upgrade(w, r)
	if err != nil {
		http.Error(w, "WebSocket: "+err.Error(), http.StatusBadRequest)
		return
	}
	defer ws.Close(1000, "closed")

	sshSess, err := sess.Client.NewSession()
	if err != nil {
		_ = ws.WriteText([]byte(`{"type":"error","message":"无法创建 SSH 会话"}`))
		return
	}
	defer sshSess.Close()

	cols, rows := 120, 32
	if v, err := strconv.Atoi(r.URL.Query().Get("cols")); err == nil && v > 10 {
		cols = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("rows")); err == nil && v > 4 {
		rows = v
	}
	if err := sshSess.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		_ = ws.WriteText([]byte(`{"type":"error","message":"PTY 请求失败"}`))
		return
	}
	stdin, err := sshSess.StdinPipe()
	if err != nil {
		return
	}
	sshSess.Stdout = wsOutput{conn: ws}
	sshSess.Stderr = wsOutput{conn: ws}
	if err := sshSess.Shell(); err != nil {
		_ = ws.WriteText([]byte(`{"type":"error","message":"启动 Shell 失败"}`))
		return
	}
	_ = ws.WriteText([]byte(`{"type":"ready"}`))

	done := make(chan struct{})
	go func() {
		err := sshSess.Wait()
		msg := map[string]any{"type": "exit"}
		if err != nil {
			msg["message"] = err.Error()
		}
		b, _ := json.Marshal(msg)
		_ = ws.WriteText(b)
		ws.Close(1000, "shell exited")
		close(done)
	}()

	for {
		_, data, err := ws.Read()
		if err != nil {
			break
		}
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Cols uint16 `json:"cols"`
			Rows uint16 `json:"rows"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "input":
			if _, err := io.WriteString(stdin, msg.Data); err != nil {
				break
			}
		case "resize":
			if msg.Cols >= 10 && msg.Rows >= 4 {
				_ = sshSess.WindowChange(int(msg.Rows), int(msg.Cols))
			}
		}
	}
	_ = stdin.Close()
	_ = sshSess.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func (a *App) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true})
	go func() {
		time.Sleep(150 * time.Millisecond)
		a.manager.closeAll()
		os.Exit(0)
	}()
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/servers", a.authed(a.handleServers))
	mux.HandleFunc("/api/servers/delete", a.authed(a.handleServerDelete))
	mux.HandleFunc("/api/connect", a.authed(a.handleConnect))
	mux.HandleFunc("/api/disconnect", a.authed(a.handleDisconnect))
	mux.HandleFunc("/api/files/list", a.authed(a.handleFiles))
	mux.HandleFunc("/api/files/mkdir", a.authed(a.handleFiles))
	mux.HandleFunc("/api/files/delete", a.authed(a.handleFiles))
	mux.HandleFunc("/api/files/upload", a.authed(a.handleUpload))
	mux.HandleFunc("/api/files/download", a.authed(a.handleDownload))
	mux.HandleFunc("/api/terminal", a.authed(a.handleTerminal))
	mux.HandleFunc("/api/quit", a.authed(a.handleQuit))
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"ok": true}) })
	mux.HandleFunc("/", a.handleIndex)
	return mux
}

func openBrowser(url string) {
	if runtime.GOOS == "windows" {
		candidates := []string{
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		}
		for _, p := range candidates {
			if p == "" {
				continue
			}
			if _, err := os.Stat(p); err == nil {
				_ = exec.Command(p, "--app="+url).Start()
				return
			}
		}
		_ = exec.Command("cmd", "/c", "start", "", url).Start()
		return
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", url).Start()
		return
	}
	_ = exec.Command("xdg-open", url).Start()
}

func main() {
	noBrowser := flag.Bool("no-browser", false, "不自动打开窗口")
	flag.Parse()

	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	dataDir := filepath.Join(dir, "HiPanelRemote")
	if override := os.Getenv("HIPANEL_REMOTE_DIR"); override != "" {
		dataDir = override
	}
	// Log to a file because the Windows GUI build has no console.
	_ = os.MkdirAll(dataDir, 0o700)
	if f, err := os.OpenFile(filepath.Join(dataDir, "remote.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		defer f.Close()
		log.SetOutput(f)
	}

	mgr, err := newManager(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	ui, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	token := randomHex(24)
	app := &App{manager: mgr, token: token, ui: ui}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	addr := ln.Addr().String()
	url := "http://" + addr + "/?token=" + token
	srv := &http.Server{Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Println(err)
		}
	}()
	log.Printf("%s %s", appTitle, url)
	if !*noBrowser {
		openBrowser(url)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	mgr.closeAll()
	_ = srv.Close()
}
