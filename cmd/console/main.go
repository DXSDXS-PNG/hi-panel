// Package main 提供「Hi Panel」的轻量平台侧控制台。
//
// 它只做三件事：
//  1. 账号体系（注册 / 登录 / 会话）
//  2. 生成一次性激活 token，收下 agent 的激活请求，签发长期心跳 token
//  3. 展示服务器列表与在线状态
//
// 明确不做：不保存服务器密码 / 私钥，不代理业务流量，不代申请证书。
package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"hellopanel/deploy"
	"hellopanel/internal/auth"
	"hellopanel/internal/util"
)

var (
	Version   = "0.1.0"
	BuildTime = "unknown"
)

// ---------- 数据模型 ----------

type user struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	PwdHash   string    `json:"pwd_hash"`
	CreatedAt time.Time `json:"created_at"`
}

type server struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	Hostname       string    `json:"hostname"`
	Version        string    `json:"version"`
	OS             string    `json:"os"`
	Arch           string    `json:"arch"`
	IPs            []string  `json:"ips"`
	Listen         string    `json:"listen"`
	AgentTokenHash string    `json:"agent_token_hash"`
	ActivatedAt    time.Time `json:"activated_at"`
	LastSeen       time.Time `json:"last_seen"`
}

type token struct {
	Hash      string     `json:"hash"`
	UserID    string     `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	Used      bool       `json:"used"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	ServerID  string     `json:"server_id,omitempty"`
}

type session struct {
	Hash      string    `json:"hash"`
	UserID    string    `json:"user_id"`
	CSRF      string    `json:"csrf"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type state struct {
	Schema   int       `json:"schema"`
	Users    []user    `json:"users"`
	Servers  []server  `json:"servers"`
	Tokens   []token   `json:"tokens"`
	Sessions []session `json:"sessions"`
	Updated  time.Time `json:"updated_at"`
}

// store 是控制台的 JSON 持久化（与面板同样的原子写策略）。
type store struct {
	mu   sync.Mutex
	path string
	st   state
}

func openStore(path string) (*store, error) {
	s := &store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.st = state{Schema: 1}
		s.mu.Lock()
		err = s.saveLocked()
		s.mu.Unlock()
		return s, err
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.st); err != nil {
		return nil, fmt.Errorf("状态文件损坏：%w", err)
	}
	if s.st.Schema == 0 {
		s.st.Schema = 1
	}
	return s, nil
}

func (s *store) view(fn func(*state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&s.st)
}

func (s *store) update(fn func(*state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup, _ := json.Marshal(&s.st)
	if err := fn(&s.st); err != nil {
		var prev state
		if json.Unmarshal(backup, &prev) == nil {
			s.st = prev
		}
		return err
	}
	s.st.Updated = time.Now()
	if err := s.saveLocked(); err != nil {
		var prev state
		if json.Unmarshal(backup, &prev) == nil {
			s.st = prev
		}
		return err
	}
	return nil
}

func (s *store) saveLocked() error {
	b, err := json.MarshalIndent(&s.st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return util.WriteFileAtomic(s.path, b, 0o600)
}

// ---------- 控制台 ----------

type options struct {
	Addr          string
	DataPath      string
	PublicURL     string
	InstallBase   string
	BinaryBase    string
	BinaryDir     string
	AllowRegister bool
	SecureCookie  bool
	SessionDays   int
}

type console struct {
	opts    options
	store   *store
	limiter *auth.Limiter
}

func newConsole(opts options) (*console, error) {
	if opts.SessionDays <= 0 {
		opts.SessionDays = 7
	}
	if err := os.MkdirAll(filepath.Dir(opts.DataPath), 0o750); err != nil {
		return nil, err
	}
	st, err := openStore(opts.DataPath)
	if err != nil {
		return nil, err
	}
	return &console{opts: opts, store: st, limiter: auth.NewLimiter()}, nil
}

func (c *console) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/console/health", c.handleHealth)
	mux.HandleFunc("GET /api/console/meta", c.handleMeta)
	mux.HandleFunc("POST /api/console/register", c.handleRegister)
	mux.HandleFunc("POST /api/console/login", c.handleLogin)
	mux.HandleFunc("POST /api/platform/activate", c.handleActivate)
	mux.HandleFunc("POST /api/platform/heartbeat", c.handleHeartbeat)

	mux.Handle("GET /api/console/me", c.authed(c.handleMe))
	mux.Handle("POST /api/console/logout", c.authed(c.handleLogout))
	mux.Handle("GET /api/console/servers", c.authed(c.handleServers))
	mux.Handle("POST /api/console/tokens", c.authed(c.handleCreateToken))

	mux.HandleFunc("GET /ui.css", c.serveAsset("ui.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /ui.js", c.serveAsset("ui.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /install.sh", c.handleInstallScript)
	mux.HandleFunc("GET /uninstall.sh", c.handleUninstallScript)
	if c.opts.BinaryDir != "" {
		mux.HandleFunc("GET /hello-panel-linux-amd64", c.handleBinary("amd64"))
		mux.HandleFunc("GET /hello-panel-linux-arm64", c.handleBinary("arm64"))
		mux.HandleFunc("GET /hello-panel-linux-amd64.sha256", c.handleChecksum("amd64"))
		mux.HandleFunc("GET /hello-panel-linux-arm64.sha256", c.handleChecksum("arm64"))
	}
	mux.HandleFunc("/", c.handleIndex)
	return c.middleware(mux)
}

func (c *console) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, v)
				writeJSON(w, 500, map[string]any{"code": 1500, "msg": "控制台内部错误"})
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (c *console) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"status": "ok", "version": Version})
}

func (c *console) handleMeta(w http.ResponseWriter, r *http.Request) {
	cfgs := 0
	_ = c.store.view(func(st *state) error { cfgs = len(st.Servers); return nil })
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{
		"version": Version, "allow_register": c.opts.AllowRegister, "servers": cfgs,
	}})
}

// ---------- 账号 ----------

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

var usernameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{2,31}$`)

func (c *console) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !c.opts.AllowRegister {
		writeJSON(w, 403, map[string]any{"code": 1003, "msg": "本控制台未开放注册"})
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, 403, map[string]any{"code": 1003, "msg": "请求来源异常"})
		return
	}
	var req credentials
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": err.Error()})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !usernameRe.MatchString(req.Username) {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": "用户名需以字母开头，3-32 位，只能包含字母数字下划线"})
		return
	}
	if err := auth.ValidatePassword(req.Password, req.Username); err != nil {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": err.Error()})
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeJSON(w, 500, map[string]any{"code": 1500, "msg": "密码处理失败"})
		return
	}
	id := "u-" + randomID()
	sess, token, csrf, err := newSession(c.opts.SessionDays)
	if err != nil {
		writeJSON(w, 500, map[string]any{"code": 1500, "msg": "会话创建失败"})
		return
	}
	err = c.store.update(func(st *state) error {
		for _, u := range st.Users {
			if strings.EqualFold(u.Username, req.Username) {
				return errors.New("用户名已被占用")
			}
		}
		st.Users = append(st.Users, user{ID: id, Username: req.Username, PwdHash: hash, CreatedAt: time.Now()})
		sess.UserID = id
		st.Sessions = append(st.Sessions, sess)
		return nil
	})
	if err != nil {
		writeJSON(w, 409, map[string]any{"code": 1005, "msg": err.Error()})
		return
	}
	c.setCookies(w, token, csrf)
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "注册成功", "data": map[string]any{
		"user": map[string]any{"id": id, "username": req.Username}, "csrf": csrf,
	}})
}

func (c *console) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, 403, map[string]any{"code": 1003, "msg": "请求来源异常"})
		return
	}
	ip := clientIP(r)
	if ok, wait := c.limiter.Allowed(ip); !ok {
		writeJSON(w, 429, map[string]any{"code": 1006,
			"msg": fmt.Sprintf("失败次数过多，请 %d 分钟后重试", int(wait.Minutes())+1)})
		return
	}
	var req credentials
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": err.Error()})
		return
	}
	var u user
	found := false
	_ = c.store.view(func(st *state) error {
		for _, candidate := range st.Users {
			if strings.EqualFold(candidate.Username, strings.TrimSpace(req.Username)) {
				u = candidate
				found = true
			}
		}
		return nil
	})
	if !found || !auth.VerifyPassword(u.PwdHash, req.Password) {
		locked, _ := c.limiter.Fail(ip)
		if locked {
			writeJSON(w, 429, map[string]any{"code": 1006, "msg": "密码连续错误 5 次，已锁定 10 分钟"})
			return
		}
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "账号或密码不正确"})
		return
	}
	c.limiter.Reset(ip)
	sess, token, csrf, err := newSession(c.opts.SessionDays)
	if err != nil {
		writeJSON(w, 500, map[string]any{"code": 1500, "msg": "会话创建失败"})
		return
	}
	sess.UserID = u.ID
	_ = c.store.update(func(st *state) error {
		now := time.Now()
		kept := st.Sessions[:0]
		for _, old := range st.Sessions {
			if now.Before(old.ExpiresAt) {
				kept = append(kept, old)
			}
		}
		st.Sessions = append(kept, sess)
		return nil
	})
	c.setCookies(w, token, csrf)
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "登录成功", "data": map[string]any{
		"user": map[string]any{"id": u.ID, "username": u.Username}, "csrf": csrf,
	}})
}

func (c *console) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess, _, err := c.sessionFrom(r)
	if err == nil {
		_ = c.store.update(func(st *state) error {
			kept := st.Sessions[:0]
			for _, old := range st.Sessions {
				if old.Hash != sess.Hash {
					kept = append(kept, old)
				}
			}
			st.Sessions = kept
			return nil
		})
	}
	c.clearCookies(w)
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "已退出"})
}

func (c *console) handleMe(w http.ResponseWriter, r *http.Request) {
	_, u, _ := c.sessionFrom(r)
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{
		"user": map[string]any{"id": u.ID, "username": u.Username},
	}})
}

// ---------- 激活与心跳 ----------

func (c *console) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	_, u, err := c.sessionFrom(r)
	if err != nil {
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "未登录"})
		return
	}
	plain, err := util.RandomToken(24)
	if err != nil {
		writeJSON(w, 500, map[string]any{"code": 1500, "msg": "生成失败"})
		return
	}
	hash := hashToken(plain)
	expires := time.Now().Add(24 * time.Hour)
	_ = c.store.update(func(st *state) error {
		now := time.Now()
		kept := st.Tokens[:0]
		for _, t := range st.Tokens {
			if now.Before(t.ExpiresAt) || (!t.Used && now.Sub(t.CreatedAt) < 7*24*time.Hour) {
				kept = append(kept, t)
			}
		}
		st.Tokens = append(kept, token{
			Hash: hash, UserID: u.ID, CreatedAt: now, ExpiresAt: expires,
		})
		return nil
	})
	base := c.opts.InstallBase
	if base == "" {
		base = requestOrigin(r)
	}
	public := c.opts.PublicURL
	if public == "" {
		public = requestOrigin(r)
	}
	binaryBase := c.opts.BinaryBase
	if binaryBase == "" && c.opts.BinaryDir != "" {
		binaryBase = requestOrigin(r)
	}
	cmd := fmt.Sprintf("curl -fsSL %s/install.sh | bash -s -- --token %s --platform %s", base, plain, public)
	if binaryBase != "" {
		cmd += " --base-url " + binaryBase
	}
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "已生成激活码", "data": map[string]any{
		"token": plain, "expires_at": expires.Format(time.RFC3339), "command": cmd,
	}})
}

func (c *console) handleActivate(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	if tok == "" {
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "缺少 Authorization Bearer token"})
		return
	}
	var req struct {
		Hostname string   `json:"hostname"`
		Version  string   `json:"version"`
		OS       string   `json:"os"`
		Arch     string   `json:"arch"`
		IPs      []string `json:"ips"`
		Listen   string   `json:"listen"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": err.Error()})
		return
	}
	hash := hashToken(tok)
	var (
		serverID   string
		agentPlain string
		errMsg     string
		status     = 401
	)
	err := c.store.update(func(st *state) error {
		var found *token
		for i := range st.Tokens {
			if st.Tokens[i].Hash == hash {
				found = &st.Tokens[i]
				break
			}
		}
		if found == nil {
			errMsg = "激活码无效"
			return nil
		}
		if !found.Used && time.Now().After(found.ExpiresAt) {
			errMsg = "激活码已过期，请在控制台重新生成"
			return nil
		}
		now := time.Now()
		if found.Used {
			// 重复激活：同一个 token 绑定的服务器直接返回，并轮换心跳 token
			if found.ServerID == "" {
				errMsg = "激活码已被使用"
				return nil
			}
			for i := range st.Servers {
				if st.Servers[i].ID == found.ServerID {
					agentPlain, _ = util.RandomToken(24)
					st.Servers[i].AgentTokenHash = hashToken(agentPlain)
					st.Servers[i].Hostname = req.Hostname
					st.Servers[i].Version = req.Version
					st.Servers[i].OS = req.OS
					st.Servers[i].Arch = req.Arch
					st.Servers[i].IPs = req.IPs
					st.Servers[i].Listen = req.Listen
					st.Servers[i].LastSeen = now
					serverID = st.Servers[i].ID
					status = 200
					return nil
				}
			}
			errMsg = "激活码对应的服务器不存在"
			return nil
		}
		serverID = "s-" + randomID()
		agentPlain, _ = util.RandomToken(24)
		st.Servers = append(st.Servers, server{
			ID: serverID, UserID: found.UserID,
			Hostname: req.Hostname, Version: req.Version, OS: req.OS, Arch: req.Arch,
			IPs: req.IPs, Listen: req.Listen,
			AgentTokenHash: hashToken(agentPlain),
			ActivatedAt:    now, LastSeen: now,
		})
		found.Used = true
		found.UsedAt = &now
		found.ServerID = serverID
		status = 200
		return nil
	})
	if err != nil || errMsg != "" {
		if errMsg == "" {
			errMsg = "激活失败"
		}
		writeJSON(w, status, map[string]any{"code": 1002, "msg": errMsg})
		return
	}
	writeJSON(w, 200, map[string]any{
		"server_id":   serverID,
		"agent_token": agentPlain,
		"license":     map[string]any{"plan": "free", "expires_at": nil},
	})
}

func (c *console) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	tok := bearer(r)
	if tok == "" {
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "缺少 Authorization Bearer token"})
		return
	}
	var req struct {
		Hostname string   `json:"hostname"`
		Version  string   `json:"version"`
		OS       string   `json:"os"`
		Arch     string   `json:"arch"`
		IPs      []string `json:"ips"`
		Listen   string   `json:"listen"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, 400, map[string]any{"code": 1001, "msg": err.Error()})
		return
	}
	hash := hashToken(tok)
	found := ""
	_ = c.store.update(func(st *state) error {
		for i := range st.Servers {
			if st.Servers[i].AgentTokenHash == hash {
				st.Servers[i].LastSeen = time.Now()
				st.Servers[i].Hostname = req.Hostname
				st.Servers[i].Version = req.Version
				st.Servers[i].OS = req.OS
				st.Servers[i].Arch = req.Arch
				st.Servers[i].IPs = req.IPs
				st.Servers[i].Listen = req.Listen
				found = st.Servers[i].ID
				return nil
			}
		}
		return nil
	})
	if found == "" {
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "心跳 token 无效，请重新激活"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "server_id": found})
}

func (c *console) handleServers(w http.ResponseWriter, r *http.Request) {
	_, u, err := c.sessionFrom(r)
	if err != nil {
		writeJSON(w, 401, map[string]any{"code": 1002, "msg": "未登录"})
		return
	}
	type serverView struct {
		ID          string   `json:"id"`
		Hostname    string   `json:"hostname"`
		Version     string   `json:"version"`
		OS          string   `json:"os"`
		Arch        string   `json:"arch"`
		IPs         []string `json:"ips"`
		Listen      string   `json:"listen"`
		Online      bool     `json:"online"`
		LastSeen    string   `json:"last_seen"`
		ActivatedAt string   `json:"activated_at"`
	}
	var out []serverView
	_ = c.store.view(func(st *state) error {
		for _, s := range st.Servers {
			if s.UserID != u.ID {
				continue
			}
			out = append(out, serverView{
				ID: s.ID, Hostname: s.Hostname, Version: s.Version, OS: s.OS, Arch: s.Arch,
				IPs: s.IPs, Listen: s.Listen,
				Online:      time.Since(s.LastSeen) < 3*time.Minute,
				LastSeen:    s.LastSeen.Format(time.RFC3339),
				ActivatedAt: s.ActivatedAt.Format(time.RFC3339),
			})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	writeJSON(w, 200, map[string]any{"code": 0, "msg": "ok", "data": map[string]any{"items": out}})
}

// ---------- 会话 ----------

const (
	sidCookie  = "cw_sid"
	csrfCookie = "cw_csrf"
)

func newSession(days int) (session, string, string, error) {
	plain, err := util.RandomToken(32)
	if err != nil {
		return session{}, "", "", err
	}
	csrf, err := util.RandomToken(24)
	if err != nil {
		return session{}, "", "", err
	}
	now := time.Now()
	return session{
		Hash: hashToken(plain), CSRF: csrf, CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
	}, plain, csrf, nil
}

func (c *console) setCookies(w http.ResponseWriter, token, csrf string) {
	maxAge := c.opts.SessionDays * 86400
	http.SetCookie(w, &http.Cookie{Name: sidCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: c.opts.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: csrf, Path: "/", HttpOnly: false,
		Secure: c.opts.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}

func (c *console) clearCookies(w http.ResponseWriter) {
	for _, name := range []string{sidCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1,
			HttpOnly: name == sidCookie, Secure: c.opts.SecureCookie, SameSite: http.SameSiteLaxMode})
	}
}

func (c *console) sessionFrom(r *http.Request) (session, user, error) {
	var zero session
	cookie, err := r.Cookie(sidCookie)
	if err != nil || cookie.Value == "" {
		return zero, user{}, errors.New("no session")
	}
	hash := hashToken(cookie.Value)
	var sess session
	var u user
	found := false
	_ = c.store.view(func(st *state) error {
		for _, s := range st.Sessions {
			if s.Hash != hash {
				continue
			}
			if time.Now().After(s.ExpiresAt) {
				return nil
			}
			for _, candidate := range st.Users {
				if candidate.ID == s.UserID {
					sess = s
					u = candidate
					found = true
					return nil
				}
			}
		}
		return nil
	})
	if !found {
		return zero, user{}, errors.New("invalid session")
	}
	return sess, u, nil
}

func (c *console) authed(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, u, err := c.sessionFrom(r)
		if err != nil {
			writeJSON(w, 401, map[string]any{"code": 1002, "msg": "登录已失效，请重新登录"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) {
				writeJSON(w, 403, map[string]any{"code": 1003, "msg": "请求来源异常"})
				return
			}
			if got := r.Header.Get("X-CSRF-Token"); got == "" || got != sess.CSRF {
				writeJSON(w, 403, map[string]any{"code": 1003, "msg": "CSRF 校验失败，请刷新页面"})
				return
			}
		}
		_ = u
		next(w, r)
	})
}

// ---------- 静态页面 ----------

func (c *console) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := readAsset("ui.html")
	if err != nil {
		http.Error(w, "界面资源缺失", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (c *console) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(deploy.InstallScript())
}

func (c *console) handleUninstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(deploy.UninstallScript())
}

// handleBinary 分发面板二进制；只允许固定的文件名，避免路径穿越。
func (c *console) handleBinary(arch string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(c.opts.BinaryDir, "hello-panel-linux-"+arch)
		if _, err := os.Stat(p); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, p)
	}
}

// handleChecksum 分发二进制的 SHA256 校验值（安装脚本可选校验）。
func (c *console) handleChecksum(arch string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(c.opts.BinaryDir, "hello-panel-linux-"+arch+".sha256")
		data, err := os.ReadFile(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}
}

func (c *console) serveAsset(name, ctype string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := readAsset(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}
}

// ---------- 工具 ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return fmt.Errorf("请求格式不正确：%w", err)
	}
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawStdEncoding.EncodeToString(sum[:])
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return ""
}

func randomID() string {
	s, err := util.RandomToken(8)
	if err != nil {
		return "unknown"
	}
	return s
}

func clientIP(r *http.Request) string {
	return auth.ClientIP(r.RemoteAddr, r.Header.Get("X-Real-IP"), r.Header.Get("X-Forwarded-For"))
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := urlParse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u, r.Host)
}

func urlParse(raw string) (string, error) {
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return "", errors.New("invalid origin")
	}
	rest := raw[idx+3:]
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	if rest == "" {
		return "", errors.New("invalid origin")
	}
	return rest, nil
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.Split(proto, ",")[0]
	}
	return scheme + "://" + r.Host
}

// ---------- 入口 ----------

func main() {
	fs := flag.NewFlagSet("console", flag.ExitOnError)
	addr := fs.String("listen", "127.0.0.1:8899", "监听地址")
	dataPath := fs.String("data", "/var/lib/hello-panel-console/state.json", "状态文件路径")
	publicURL := fs.String("public-url", "", "对外访问地址（安装命令里使用），留空则按请求 Host 推断")
	installBase := fs.String("install-base", "", "install.sh 所在地址前缀，留空使用当前控制台地址")
	binaryBase := fs.String("binary-base", "", "面板二进制下载地址前缀，留空且配置 binary-dir 时使用当前控制台地址")
	binaryDir := fs.String("binary-dir", "", "本地二进制目录（包含 hello-panel-linux-amd64/arm64），用于控制台直接分发")
	allowRegister := fs.Bool("allow-register", true, "是否开放注册")
	secure := fs.Bool("secure-cookie", false, "Cookie 是否加 Secure（HTTPS 部署时开启）")
	sessionDays := fs.Int("session-days", 7, "控制台登录有效期（天）")
	fs.Parse(os.Args[1:])

	c, err := newConsole(options{
		Addr: *addr, DataPath: *dataPath, PublicURL: *publicURL,
		InstallBase: *installBase, BinaryBase: *binaryBase, BinaryDir: *binaryDir,
		AllowRegister: *allowRegister, SecureCookie: *secure, SessionDays: *sessionDays,
	})
	if err != nil {
		log.Fatalf("启动失败：%v", err)
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           c.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("Hi Panel 控制台 v%s 已启动：http://%s", Version, *addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("运行失败：%v", err)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	c.limiter.Close()
}
