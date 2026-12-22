// Package api 提供面板的 HTTP 接口与静态页面服务。
package api

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/appstore"
	"hellopanel/internal/auth"
	"hellopanel/internal/backups"
	"hellopanel/internal/config"
	"hellopanel/internal/cronjob"
	"hellopanel/internal/files"
	"hellopanel/internal/secevents"
	"hellopanel/internal/selfupdate"
	"hellopanel/internal/sites"
	"hellopanel/internal/sslcert"
	"hellopanel/internal/store"
	"hellopanel/internal/svc"
	"hellopanel/internal/sysinfo"
	"hellopanel/web"
)

// Server 是面板 HTTP 服务的依赖集合。
type Server struct {
	Cfg     *config.Config
	CfgPath string
	Store   *store.Store
	Audit   *store.Auditor
	Files   *files.Manager
	Sys     *sysinfo.Collector
	Sites   *sites.Manager
	SSL     *sslcert.Manager
	Apps    *appstore.Manager
	Update  *selfupdate.Manager
	Cron    *cronjob.Manager
	Sec     *secevents.Manager
	Backups *backups.Manager
	Limiter *auth.Limiter

	Version   string
	BuildTime string
	Secure    bool
	StartAt   time.Time

	mu              sync.Mutex
	lastPlatform    time.Time
	bgCtx           context.Context
	platformMu      sync.Mutex
	platformRunning bool
	platformCancel  context.CancelFunc
	sslMu           sync.Mutex
	sslIssuing      map[string]bool
	accessMu        sync.RWMutex
	mux             *http.ServeMux
}

// New 组装面板服务。
func New(cfg *config.Config, cfgPath string, st *store.Store, auditor *store.Auditor, version, buildTime string) (*Server, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("创建数据目录失败：%w", err)
	}
	s := &Server{
		Cfg: cfg, CfgPath: cfgPath, Store: st, Audit: auditor,
		Version: version, BuildTime: buildTime, StartAt: time.Now(),
		Limiter: auth.NewLimiter(),
	}
	s.Files = files.New(cfg.AllowedRoots, cfg.DataDir, cfg.MaxUploadMB)
	s.Sys = sysinfo.New(2*time.Second, 150)
	s.Sites = sites.New(cfg.Nginx, cfg.WebRoot, cfg.AllowedRoots)
	s.SSL = sslcert.New(cfg.Acme, filepath.Join(cfg.DataDir, "certs"))
	s.Apps = appstore.New(cfg.DataDir)
	s.Update = selfupdate.New(cfg.UpdateURL, cfg.DataDir, version)
	s.Cron = cronjob.New("/etc/cron.d/hello-panel")
	s.Sec = secevents.New(cfg.DataDir)
	s.Backups = backups.New(cfg.DataDir)
	s.Files.SetOnChange(func(paths []string) { s.Sec.MarkPanel(paths...) })
	s.mux = s.routes()
	return s, nil
}

// Handler 返回带中间件的 HTTP 处理器。
func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.accessControl(s.recoverer(s.logRequests(s.mux))))
}

// Start 启动后台任务（指标采集、证书巡检、平台心跳）。
func (s *Server) Start(ctx context.Context) {
	s.bgCtx = ctx
	s.Sys.Start()
	go s.certJanitor(ctx)
	go s.backupJanitor(ctx)
	s.Sec.Start(ctx, s.securityRoots)
	if strings.TrimSpace(s.Cfg.Platform.URL) != "" && strings.TrimSpace(s.Cfg.Platform.Token) != "" {
		s.startPlatformHeartbeat()
	}
}

// Close 释放资源。
func (s *Server) Close() {
	s.Sys.Close()
	s.Limiter.Close()
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()

	// 公开接口
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("POST /api/auth/setup", s.handleSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)

	// 登录后接口
	mux.Handle("GET /api/auth/me", s.authed(s.handleMe))
	mux.Handle("POST /api/auth/logout", s.authed(s.handleLogout))
	mux.Handle("POST /api/auth/change-password", s.authed(s.handleChangePassword))
	mux.Handle("POST /api/auth/2fa/setup", s.authed(s.handleTOTPSetup))
	mux.Handle("POST /api/auth/2fa/enable", s.authed(s.handleTOTPEnable))
	mux.Handle("POST /api/auth/2fa/disable", s.authed(s.handleTOTPDisable))
	mux.Handle("POST /api/auth/2fa/recovery", s.authed(s.handleTOTPRecovery))
	mux.Handle("GET /api/auth/sessions", s.authed(s.handleSessions))
	mux.Handle("POST /api/auth/sessions/revoke", s.authed(s.handleSessionRevoke))

	mux.Handle("GET /api/system/overview", s.authed(s.handleOverview))
	mux.Handle("GET /api/system/processes", s.authed(s.handleProcesses))
	mux.Handle("POST /api/system/processes/kill", s.authed(s.handleKillProcess))
	mux.Handle("GET /api/system/ports", s.authed(s.handlePorts))
	mux.Handle("GET /api/system/services", s.authed(s.handleServices))
	mux.Handle("POST /api/system/services/action", s.authed(s.handleServiceAction))
	mux.Handle("GET /api/system/docker", s.authed(s.handleDockerList))
	mux.Handle("POST /api/system/docker/action", s.authed(s.handleDockerAction))
	mux.Handle("GET /api/system/docker/logs", s.authed(s.handleDockerLogs))

	// 应用商店（运行环境）
	mux.Handle("GET /api/apps", s.authed(s.handleApps))
	mux.Handle("GET /api/apps/active", s.authed(s.handleAppsActive))
	mux.Handle("GET /api/apps/history", s.authed(s.handleAppHistory))
	mux.Handle("GET /api/apps/db", s.authed(s.handleDB))
	mux.Handle("GET /api/apps/db/port", s.authed(s.handleDBPort))
	mux.Handle("POST /api/apps/db/install", s.authed(s.handleDBInstall))
	mux.Handle("POST /api/apps/db/control", s.authed(s.handleDBControl))
	mux.Handle("GET /api/databases", s.authed(s.handleDatabaseInstances))
	mux.Handle("GET /api/databases/list", s.authed(s.handleDatabaseList))
	mux.Handle("POST /api/databases/create", s.authed(s.handleDatabaseCreate))
	mux.Handle("POST /api/databases/drop", s.authed(s.handleDatabaseDrop))
	mux.Handle("POST /api/databases/backup", s.authed(s.handleDatabaseBackup))
	mux.Handle("GET /api/databases/download", s.authed(s.handleDatabaseDownload))
	mux.Handle("GET /api/apps/catalog", s.authed(s.handleAppsCatalog))
	mux.Handle("POST /api/apps/remote/install", s.authed(s.handleRemoteInstall))
	mux.Handle("POST /api/apps/remote/control", s.authed(s.handleRemoteControl))
	mux.Handle("POST /api/apps/remote/remove", s.authed(s.handleRemoteRemove))
	mux.Handle("POST /api/apps/install", s.authed(s.handleAppInstall))
	mux.Handle("POST /api/apps/docker/install", s.authed(s.handleDockerInstall))
	mux.Handle("GET /api/apps/job", s.authed(s.handleAppJob))
	mux.Handle("POST /api/apps/control", s.authed(s.handleAppControl))
	mux.Handle("GET /api/apps/php", s.authed(s.handlePHP))
	mux.Handle("GET /api/apps/php/port", s.authed(s.handlePHPPort))
	mux.Handle("POST /api/apps/php/install", s.authed(s.handlePHPInstall))
	mux.Handle("POST /api/apps/php/control", s.authed(s.handlePHPControl))
	mux.Handle("GET /api/system/update/check", s.authed(s.handleUpdateCheck))
	mux.Handle("POST /api/system/update/apply", s.authed(s.handleUpdateApply))
	mux.Handle("GET /api/system/update/status", s.authed(s.handleUpdateStatus))
	mux.Handle("GET /api/system/info", s.authed(s.handleSystemInfo))
	mux.Handle("GET /api/security", s.authed(s.handleSecurityGet))
	mux.Handle("POST /api/security", s.authed(s.handleSecuritySet))
	mux.Handle("POST /api/ai/test", s.authed(s.handleAITest))
	mux.Handle("GET /api/security/events", s.authed(s.handleSecurityEvents))
	mux.Handle("POST /api/security/events/analyze", s.authed(s.handleSecurityAnalyze))
	mux.Handle("POST /api/security/events/handle", s.authed(s.handleSecurityHandle))
	mux.Handle("POST /api/security/fim/rescan", s.authed(s.handleSecurityRescan))
	mux.Handle("POST /api/security/fim/whitelist", s.authed(s.handleSecurityWhitelist))
	mux.Handle("POST /api/security/fim/quarantine", s.authed(s.handleSecurityQuarantine))
	mux.Handle("POST /api/security/fim/pause", s.authed(s.handleSecurityPause))
	mux.Handle("GET /api/backups", s.authed(s.handleBackupList))
	mux.Handle("POST /api/backups/create", s.authed(s.handleBackupCreate))
	mux.Handle("POST /api/backups/delete", s.authed(s.handleBackupDelete))
	mux.Handle("POST /api/backups/restore", s.authed(s.handleBackupRestore))
	mux.Handle("POST /api/backups/settings", s.authed(s.handleBackupSettings))

	mux.Handle("GET /api/files", s.authed(s.handleFileList))
	mux.Handle("GET /api/files/stat", s.authed(s.handleFileStat))
	mux.Handle("GET /api/files/read", s.authed(s.handleFileRead))
	mux.Handle("GET /api/files/download", s.authed(s.handleFileDownload))
	mux.Handle("POST /api/files/write", s.authed(s.handleFileWrite))
	mux.Handle("POST /api/files/mkdir", s.authed(s.handleFileMkdir))
	mux.Handle("POST /api/files/rename", s.authed(s.handleFileRename))
	mux.Handle("POST /api/files/chmod", s.authed(s.handleFileChmod))
	mux.Handle("POST /api/files/delete", s.authed(s.handleFileDelete))
	mux.Handle("POST /api/files/upload", s.authed(s.handleFileUpload))
	mux.Handle("POST /api/files/compress", s.authed(s.handleFileCompress))
	mux.Handle("POST /api/files/extract", s.authed(s.handleFileExtract))
	mux.Handle("GET /api/trash", s.authed(s.handleTrashList))
	mux.Handle("POST /api/trash/restore", s.authed(s.handleTrashRestore))
	mux.Handle("POST /api/trash/purge", s.authed(s.handleTrashPurge))
	mux.Handle("POST /api/trash/empty", s.authed(s.handleTrashEmpty))

	mux.Handle("GET /api/sites", s.authed(s.handleSiteList))
	mux.Handle("POST /api/sites", s.authed(s.handleSiteCreate))
	mux.Handle("POST /api/sites/update", s.authed(s.handleSiteUpdate))
	mux.Handle("POST /api/sites/delete", s.authed(s.handleSiteDelete))
	mux.Handle("POST /api/sites/toggle", s.authed(s.handleSiteToggle))
	mux.Handle("GET /api/sites/config", s.authed(s.handleSiteConfigGet))
	mux.Handle("POST /api/sites/config", s.authed(s.handleSiteConfigSave))
	mux.Handle("GET /api/sites/scan", s.authed(s.handleSiteScan))
	mux.Handle("POST /api/sites/import", s.authed(s.handleSiteImport))
	mux.Handle("POST /api/sites/reload", s.authed(s.handleNginxReload))

	mux.Handle("GET /api/ssl", s.authed(s.handleSSLStatus))
	mux.Handle("POST /api/ssl/issue", s.authed(s.handleSSLIssue))
	mux.Handle("POST /api/ssl/renew", s.authed(s.handleSSLRenew))
	mux.Handle("POST /api/ssl/auto-renew", s.authed(s.handleSSLAutoRenew))
	mux.Handle("GET /api/ssl/download", s.authed(s.handleSSLDownload))
	mux.Handle("GET /api/ssl/live-log", s.authed(s.handleSSLLiveLog))
	mux.Handle("POST /api/ssl/delete", s.authed(s.handleSSLDelete))
	mux.Handle("POST /api/ssl/import", s.authed(s.handleSSLImport))
	mux.Handle("POST /api/ssl/install-acme", s.authed(s.handleInstallAcme))
	mux.Handle("GET /api/ssl/check-domain", s.authed(s.handleCheckDomain))

	mux.Handle("GET /api/tasks", s.authed(s.handleTaskList))
	mux.Handle("POST /api/tasks", s.authed(s.handleTaskCreate))
	mux.Handle("POST /api/tasks/update", s.authed(s.handleTaskUpdate))
	mux.Handle("POST /api/tasks/toggle", s.authed(s.handleTaskToggle))
	mux.Handle("POST /api/tasks/delete", s.authed(s.handleTaskDelete))
	mux.Handle("POST /api/tasks/run", s.authed(s.handleTaskRun))

	mux.Handle("GET /api/logs/sources", s.authed(s.handleLogSources))
	mux.Handle("GET /api/logs", s.authed(s.handleLogs))
	mux.Handle("GET /api/audit", s.authed(s.handleAudit))

	mux.Handle("GET /api/settings", s.authed(s.handleSettingsGet))
	mux.Handle("POST /api/settings", s.authed(s.handleSettingsSave))

	mux.Handle("GET /api/terminal/info", s.authed(s.handleTerminalInfo))
	mux.Handle("GET /api/terminal/ws", s.authed(s.handleTerminalWS))

	mux.HandleFunc("/", s.handleStatic)
	return mux
}

// ---------- 中间件 ----------

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		// connect-src 精确到当前主机，避免页面被注入脚本后把数据发往任意外部 WebSocket
		host := r.Host
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data:; font-src 'self' data:; "+
				"connect-src 'self' ws://"+host+" wss://"+host+"; "+
				"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		if s.Secure {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, v)
				fail(w, http.StatusInternalServerError, CodeInternal, "面板内部错误，请查看服务日志")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// Hijack 透传，WebSocket 升级需要。
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("不支持 Hijack")
	}
	return hj.Hijack()
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" {
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, status, time.Since(start).Round(time.Millisecond))
		}
	})
}

// ---------- 静态资源 ----------

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(w, http.StatusMethodNotAllowed, CodeBadRequest, "不支持的方法")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p == "" {
		p = "index.html"
	}
	if strings.HasPrefix(p, "api/") {
		fail(w, http.StatusNotFound, CodeNotFound, "接口不存在")
		return
	}
	if strings.Contains(p, "..") {
		fail(w, http.StatusNotFound, CodeNotFound, "页面不存在")
		return
	}
	data, err := web.ReadFile(p)
	if err != nil {
		if strings.Contains(p, ".") {
			fail(w, http.StatusNotFound, CodeNotFound, "资源不存在")
			return
		}
		// 单页应用：未知路径回落到首页
		data, err = web.ReadFile("index.html")
		if err != nil {
			fail(w, http.StatusNotFound, CodeNotFound, "页面不存在")
			return
		}
		p = "index.html"
	}
	ctype := web.ContentType(p)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

// ---------- 基础信息 ----------

type metaResp struct {
	PanelName  string `json:"panel_name"`
	NeedsSetup bool   `json:"needs_setup"`
}

func (s *Server) meta() metaResp {
	return metaResp{
		PanelName:  s.Cfg.PanelName,
		NeedsSetup: s.needsSetup(),
	}
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	ok(w, s.meta())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"status": "ok",
		"uptime": int64(time.Since(s.StartAt).Seconds()),
	})
}

func (s *Server) needsSetup() bool {
	n := 0
	_ = s.Store.View(func(st *store.State) error {
		n = len(st.Users)
		return nil
	})
	return n == 0
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	host, _ := os.Hostname()
	data := map[string]any{
		"hostname":     host,
		"go_version":   runtime.Version(),
		"os":           runtime.GOOS,
		"arch":         runtime.GOARCH,
		"data_dir":     s.Cfg.DataDir,
		"web_root":     s.Cfg.WebRoot,
		"listen":       s.Cfg.Listen,
		"nginx_binary": svc.Path(s.Cfg.Nginx.Binary),
		"php_versions": sites.DetectPHP(),
		"acme_path":    s.SSL.AcmePath(),
		"platform_url": s.Cfg.Platform.URL,
		"uptime_sec":   int64(time.Since(s.StartAt).Seconds()),
		"state_size":   fileSize(s.Store.Path()),
		"tls_mode":     s.Cfg.TLS.Mode,
	}
	ok(w, data)
}

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

// ---------- 错误响应辅助 ----------

func (s *Server) failFromErr(w http.ResponseWriter, status int, err error) {
	if err == nil {
		ok(w, nil)
		return
	}
	if errors.Is(err, files.ErrForbidden) {
		fail(w, http.StatusForbidden, CodeForbidden, err.Error())
		return
	}
	failErr(w, status, err)
}

func (s *Server) serverURL(r *http.Request) string {
	scheme := "http"
	if s.Secure || r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// tlsConfig 返回面板自身 HTTPS 配置；强制 HTTP/1.1 以兼容 WebSocket。
func (s *Server) tlsConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
	}
}
