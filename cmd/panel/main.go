// Hi Panel · 服务端入口
//
// 单二进制同时提供 HTTP API 与内嵌的 Web 界面，面向 Linux 云服务器。
// 子命令：
//
//	hello-panel serve          启动面板服务（默认）
//	hello-panel init          初始化配置与管理员账号（安装脚本调用）
//	hello-panel renew-certs   检查并续签即将过期的证书（供 systemd timer 调用）
//	hello-panel genpass       生成一个强随机密码
//	hello-panel pick-port     挑选一个空闲高位端口
//	hello-panel doctor        输出环境自检信息
//	hello-panel version       输出版本
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hellopanel/internal/api"
	"hellopanel/internal/auth"
	"hellopanel/internal/config"
	"hellopanel/internal/selfupdate"
	"hellopanel/internal/sslcert"
	"hellopanel/internal/store"
	"hellopanel/internal/svc"
	"hellopanel/internal/util"
)

var (
	Version   = "0.1.0"
	BuildTime = "unknown"
	Commit    = "unknown"
)

func main() {
	log.SetFlags(log.LstdFlags)
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "hi" {
		menuCmd(os.Args[1:])
		return
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			serveCmd(os.Args[2:])
			return
		case "init":
			initCmd(os.Args[2:])
			return
		case "renew-certs":
			renewCmd(os.Args[2:])
			return
		case "reset-password":
			resetPasswordCmd(os.Args[2:])
			return
		case "genpass":
			genpassCmd(os.Args[2:])
			return
		case "pick-port":
			pickPortCmd(os.Args[2:])
			return
		case "doctor":
			doctorCmd(os.Args[2:])
			return
		case "update-apply":
			updateApplyCmd(os.Args[2:])
			return
		case "hi", "menu":
			menuCmd(os.Args[2:])
			return
		case "version", "-v", "--version":
			fmt.Printf("Hi Panel %s (build %s, commit %s, %s)\n", Version, BuildTime, Commit, runtime.Version())
			return
		case "help", "-h", "--help":
			usage()
			return
		default:
			fmt.Fprintf(os.Stderr, "未知命令：%s\n\n", os.Args[1])
			usage()
			os.Exit(2)
		}
	}
	serveCmd(nil)
}

func usage() {
	fmt.Print(`Hi Panel · 云服务器可视化管理面板

用法：
  hello-panel serve        启动面板（默认）
  hello-panel init         初始化配置和管理员账号
  hello-panel reset-password  重置管理员密码（忘记密码时使用）
  hello-panel renew-certs  续签即将过期的证书
  hello-panel genpass      生成随机密码
  hello-panel pick-port    输出一个空闲端口
  hello-panel doctor       环境自检
  hello-panel version      版本信息
  hi                       终端管理菜单（安装脚本会创建 hi 命令）

常用参数：
  -config <路径>   配置文件路径（默认 /etc/hello-panel/config.json）
  -listen <地址>   监听地址，例如 0.0.0.0:8888
  -data-dir <目录> 数据目录
`)
}

func updateApplyCmd(args []string) {
	fs := flag.NewFlagSet("update-apply", flag.ExitOnError)
	source := fs.String("source", "", "下载好的新程序路径")
	target := fs.String("target", "", "要替换的程序路径")
	service := fs.String("service", "hello-panel", "systemd 服务名")
	dataDir := fs.String("data-dir", "/var/lib/hello-panel", "数据目录")
	_ = fs.Parse(args)
	if err := selfupdate.ApplyHelper(*source, *target, *service, *dataDir); err != nil {
		log.Fatalf("[在线升级] %v", err)
	}
}

// ---------- serve ----------

func serveCmd(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	listen := fs.String("listen", "", "覆盖监听地址")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("[启动失败] %v", err)
	}
	ensureHiAlias()
	if *listen != "" {
		cfg.Listen = *listen
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		log.Fatalf("[启动失败] 无法创建数据目录 %s：%v", cfg.DataDir, err)
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		log.Fatalf("[启动失败] %v", err)
	}
	auditor, err := store.NewAuditor(filepath.Join(cfg.DataDir, "audit.log"))
	if err != nil {
		log.Fatalf("[启动失败] 无法创建审计日志：%v", err)
	}
	srv, err := api.New(cfg, *cfgPath, st, auditor, Version, BuildTime)
	if err != nil {
		log.Fatalf("[启动失败] %v", err)
	}
	defer srv.Close()

	// 面板自身 HTTPS
	certPath, keyPath := cfg.TLS.Cert, cfg.TLS.Key
	secure := cfg.TLS.Mode != "off"
	if cfg.TLS.Mode == "selfsigned" {
		if certPath == "" {
			certPath = filepath.Join(cfg.DataDir, "tls", "panel.crt")
		}
		if keyPath == "" {
			keyPath = filepath.Join(cfg.DataDir, "tls", "panel.key")
		}
		if err := api.EnsureSelfSigned(certPath, keyPath, api.SelfSignedHosts()); err != nil {
			log.Fatalf("[启动失败] 生成自签证书失败：%v", err)
		}
	}
	if cfg.TLS.Mode == "file" && (certPath == "" || keyPath == "") {
		log.Fatalf("[启动失败] tls.mode=file 时必须配置 tls.cert 与 tls.key")
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		log.Fatalf("[启动失败] 监听 %s 失败：%v（端口可能被占用，可用 hello-panel pick-port 换一个）", cfg.Listen, err)
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          log.New(os.Stderr, "[http] ", log.LstdFlags),
	}
	if secure {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			log.Fatalf("[启动失败] 加载证书失败：%v", err)
		}
		httpSrv.TLSConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
			NextProtos:   []string{"http/1.1"}, // WebSocket 需要 HTTP/1.1
		}
		ln = tls.NewListener(ln, httpSrv.TLSConfig)
	}
	srv.Secure = secure

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.Start(ctx)

	scheme := "http"
	if secure {
		scheme = "https"
	}
	displayHost := cfg.Listen
	if strings.HasPrefix(displayHost, "0.0.0.0:") {
		displayHost = localHostname() + displayHost[len("0.0.0.0"):]
	}
	log.Printf("==============================================")
	log.Printf("  %s v%s 已启动", cfg.PanelName, Version)
	log.Printf("  访问地址：%s://%s", scheme, displayHost)
	log.Printf("  监听地址：%s（TLS：%s）", cfg.Listen, cfg.TLS.Mode)
	log.Printf("  数据目录：%s", cfg.DataDir)
	log.Printf("  配置文件：%s", *cfgPath)
	if secure && cfg.TLS.Mode == "selfsigned" {
		log.Printf("  提示：当前使用自签证书，浏览器首次访问需点击「继续访问」")
	}
	log.Printf("==============================================")

	go func() {
		var err error
		if secure {
			err = httpSrv.Serve(ln)
		} else {
			err = httpSrv.Serve(ln)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[运行失败] %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("收到退出信号，正在关闭面板…")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("关闭时出现错误：%v", err)
	}
	log.Printf("面板已退出")
}

func localHostname() string {
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "127.0.0.1"
}

// ---------- init ----------

type initOutput struct {
	Username     string `json:"username"`
	Password     string `json:"password,omitempty"`
	MustChange   bool   `json:"must_change"`
	Created      bool   `json:"created"`
	Listen       string `json:"listen"`
	PanelName    string `json:"panel_name"`
	ConfigPath   string `json:"config_path"`
	DataDir      string `json:"data_dir"`
	SecurityPath string `json:"security_path,omitempty"`
}

func initCmd(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	listen := fs.String("listen", "", "监听地址，例如 0.0.0.0:8888")
	dataDir := fs.String("data-dir", "", "数据目录")
	username := fs.String("username", "", "管理员用户名（留空自动生成 10 位随机账号）")
	password := fs.String("password", "", "管理员密码（留空自动生成 10 位随机密码）")
	platformURL := fs.String("platform-url", "", "平台地址（可选）")
	token := fs.String("token", "", "平台激活 token（可选）")
	securityPath := fs.String("security-path", "", "安全入口路径（可选，例如 68430f7a）")
	asJSON := fs.Bool("json", false, "以 JSON 输出（供安装脚本解析）")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fatal(*asJSON, err)
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
		cfg.StatePath = filepath.Join(*dataDir, "state.json")
	}
	if *platformURL != "" {
		cfg.Platform.URL = strings.TrimRight(*platformURL, "/")
	}
	if *token != "" {
		cfg.Platform.Token = *token
	}
	if p := strings.Trim(strings.TrimSpace(*securityPath), "/"); p != "" {
		if !validSecurityPath(p) {
			fatal(*asJSON, errors.New("安全入口只能包含字母、数字、下划线、短横线，长度 4–32"))
		}
		cfg.SecurityPath = p
	}
	if err := cfg.Save(*cfgPath); err != nil {
		fatal(*asJSON, fmt.Errorf("保存配置失败：%w", err))
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		fatal(*asJSON, fmt.Errorf("创建数据目录失败：%w", err))
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		fatal(*asJSON, err)
	}

	out := initOutput{
		Username: *username, Listen: cfg.Listen, PanelName: cfg.PanelName,
		ConfigPath: *cfgPath, DataDir: cfg.DataDir, SecurityPath: cfg.SecurityPath,
	}
	if strings.TrimSpace(out.Username) == "" {
		out.Username = GenerateUsername(10)
	}
	err = st.Update(func(state *store.State) error {
		if len(state.Users) > 0 {
			out.Username = state.Users[0].Username
			out.Created = false
			out.MustChange = state.Users[0].MustChange
			return nil
		}
		pw := *password
		if pw == "" {
			pw = GenerateLoginPassword(10, out.Username)
		}
		if err := auth.ValidatePassword(pw, out.Username); err != nil {
			return err
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		state.Users = append(state.Users, store.User{
			ID: "u-" + randomHex(8), Username: out.Username, PwdHash: hash,
			Role: "admin", MustChange: true, CreatedAt: time.Now(),
		})
		out.Password = pw
		out.Created = true
		out.MustChange = true
		return nil
	})
	if err != nil {
		fatal(*asJSON, err)
	}

	if *asJSON {
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return
	}
	if out.Created {
		fmt.Printf("已创建管理员账号\n  用户名：%s\n  初始密码：%s\n  首次登录后必须修改密码\n", out.Username, out.Password)
	} else {
		fmt.Printf("管理员账号已存在：%s（未修改密码）\n", out.Username)
	}
	fmt.Printf("监听地址：%s\n配置文件：%s\n数据目录：%s\n", out.Listen, out.ConfigPath, out.DataDir)
}

func fatal(asJSON bool, err error) {
	if asJSON {
		b, _ := json.Marshal(map[string]any{"error": err.Error()})
		fmt.Println(string(b))
	} else {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
	}
	os.Exit(1)
}

func randomHex(n int) string {
	s, err := util.RandomToken(n)
	if err != nil {
		return "unknown"
	}
	return s
}

// GenerateUsername 生成 10 位左右的随机账号，字母开头，只含字母和数字。
func GenerateUsername(n int) string {
	const lower = "abcdefghijkmnopqrstuvwxyz"
	const chars = "abcdefghijkmnopqrstuvwxyz23456789"
	const digits = "23456789"
	for {
		raw, err := util.RandomToken(n)
		if err != nil {
			return "hp" + strconv.FormatInt(time.Now().UnixNano(), 36)
		}
		out := make([]byte, n)
		for i := 0; i < n; i++ {
			out[i] = chars[int(raw[i])%len(chars)]
		}
		out[0] = lower[int(raw[0])%len(lower)]
		out[1+int(raw[1])%(n-1)] = digits[int(raw[1])%len(digits)]
		name := string(out)
		if usernameReForInstall(name) {
			return name
		}
	}
}

// GenerateLoginPassword 生成纯字母数字的随机密码，长度默认 10 位。
func GenerateLoginPassword(n int, username string) string {
	const letters = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"
	const digits = "23456789"
	const chars = letters + digits
	for {
		raw, err := util.RandomToken(n)
		if err != nil {
			return "hp" + strconv.FormatInt(time.Now().UnixNano(), 36)
		}
		out := make([]byte, n)
		for i := 0; i < n; i++ {
			out[i] = chars[int(raw[i])%len(chars)]
		}
		letterPos := int(raw[1]) % n
		digitPos := int(raw[2]) % n
		if digitPos == letterPos {
			digitPos = (digitPos + 1) % n
		}
		out[letterPos] = letters[int(raw[1])%len(letters)]
		out[digitPos] = digits[int(raw[2])%len(digits)]
		pw := string(out)
		if strings.Contains(strings.ToLower(pw), strings.ToLower(username)) {
			continue
		}
		if auth.ValidatePassword(pw, username) == nil {
			return pw
		}
	}
}

func validSecurityPath(s string) bool {
	if len(s) < 4 || len(s) > 32 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func usernameReForInstall(name string) bool {
	if len(name) < 3 || len(name) > 32 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	hasDigit := false
	for _, r := range name {
		if r >= '0' && r <= '9' {
			hasDigit = true
		}
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') {
			return false
		}
	}
	return hasDigit
}

// GeneratePassword 生成易读的强随机密码（去掉 0O1lI 等易混淆字符）。
func GeneratePassword(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%^&*-_=+"
	if n < 12 {
		n = 12
	}
	token, err := util.RandomToken(n)
	if err != nil {
		return "ChangeMe-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	b := []byte(token)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	// 保证至少有一个数字和一个符号，避免某些校验规则拒绝
	out[0] = 'A' + (out[0] % 26)
	out[1] = 'a' + (out[1] % 26)
	out[2] = '2' + (out[2] % 8)
	return string(out)
}

// ---------- reset-password ----------

// resetPasswordCmd 忘记密码时在服务器本地重置管理员密码，并让所有会话立即失效。
func resetPasswordCmd(args []string) {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	username := fs.String("username", "admin", "要重置的用户名")
	password := fs.String("password", "", "新密码（留空自动生成）")
	noForce := fs.Bool("no-force-change", false, "登录后不强制修改密码")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fatal(*asJSON, err)
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		fatal(*asJSON, fmt.Errorf("读取状态失败：%w", err))
	}
	pw := *password
	if pw == "" {
		pw = GeneratePassword(20)
	}
	if err := auth.ValidatePassword(pw, *username); err != nil {
		fatal(*asJSON, err)
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		fatal(*asJSON, err)
	}
	sessions := 0
	err = st.Update(func(state *store.State) error {
		u := store.FindUser(state, *username)
		if u == nil {
			return fmt.Errorf("没有找到用户 %q，请先用 hello-panel init 创建管理员", *username)
		}
		u.PwdHash = hash
		u.MustChange = !*noForce
		kept := state.Sessions[:0]
		for _, sess := range state.Sessions {
			if sess.UserID == u.ID {
				sessions++
				continue
			}
			kept = append(kept, sess)
		}
		state.Sessions = kept
		return nil
	})
	if err != nil {
		fatal(*asJSON, err)
	}
	if *asJSON {
		b, _ := json.Marshal(map[string]any{
			"username": *username, "password": pw, "must_change": !*noForce,
			"revoked_sessions": sessions,
		})
		fmt.Println(string(b))
		return
	}
	fmt.Printf("密码已重置\n  用户名：%s\n  新密码：%s\n", *username, pw)
	if !*noForce {
		fmt.Println("  下次登录后需要修改密码")
	}
	fmt.Printf("  已让 %d 个已登录会话失效\n", sessions)
}

// ---------- renew-certs ----------
func renewCmd(args []string) {
	fs := flag.NewFlagSet("renew-certs", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	force := fs.Bool("force", false, "强制续签（忽略剩余天数）")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("读取配置失败：%v", err)
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		log.Fatalf("读取状态失败：%v", err)
	}
	mgr := sslcert.New(cfg.Acme, filepath.Join(cfg.DataDir, "certs"))
	if ok, msg := mgr.Available(); !ok {
		log.Fatalf("无法续签：%s", msg)
	}
	type job struct{ domain string }
	var jobs []job
	_ = st.View(func(state *store.State) error {
		for _, c := range state.Certs {
			if !c.AutoRenew || c.Domain == "" {
				continue
			}
			if !*force && !c.ExpireAt.IsZero() && time.Until(c.ExpireAt) > 30*24*time.Hour {
				continue
			}
			jobs = append(jobs, job{domain: c.Domain})
		}
		return nil
	})
	if len(jobs) == 0 {
		fmt.Println("没有需要续签的证书")
		return
	}
	failed := 0
	for _, j := range jobs {
		fmt.Printf("续签 %s …\n", j.domain)
		_, expire, err := mgr.Renew(j.domain, *force)
		now := time.Now()
		_ = st.Update(func(state *store.State) error {
			if c := store.FindCert(state, j.domain); c != nil {
				c.LastTryAt = &now
				if err != nil {
					c.FailCount++
					c.LastError = err.Error()
				} else {
					c.FailCount = 0
					c.LastError = ""
					c.ExpireAt = expire
				}
			}
			return nil
		})
		if err != nil {
			fmt.Printf("  失败：%v\n", err)
			failed++
			continue
		}
		fmt.Printf("  成功，到期时间 %s\n", expire.Format(time.DateOnly))
	}
	if failed > 0 {
		os.Exit(1)
	}
}

// ---------- genpass / pick-port / doctor ----------

func genpassCmd(args []string) {
	fs := flag.NewFlagSet("genpass", flag.ExitOnError)
	n := fs.Int("n", 20, "密码长度")
	_ = fs.Parse(args)
	fmt.Println(GeneratePassword(*n))
}

func pickPortCmd(args []string) {
	fs := flag.NewFlagSet("pick-port", flag.ExitOnError)
	from := fs.Int("from", 20000, "起始端口")
	to := fs.Int("to", 59999, "结束端口")
	_ = fs.Parse(args)
	if *from < 1024 || *to > 65535 || *to-*from < 10 {
		log.Fatalf("端口范围不合法")
	}
	seed := time.Now().UnixNano()
	span := *to - *from
	for i := 0; i < 500; i++ {
		port := *from + int((seed+int64(i*7919))%int64(span))
		ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
		if err != nil {
			continue
		}
		_ = ln.Close()
		fmt.Println(port)
		return
	}
	log.Fatalf("没有找到空闲端口，请手动指定")
}

func doctorCmd(args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	_ = fs.Parse(args)
	fmt.Printf("Hi Panel %s 环境自检\n", Version)
	fmt.Printf("  系统：%s/%s  内核：%s\n", runtime.GOOS, runtime.GOARCH, kernelInfo())
	fmt.Printf("  配置文件：%s\n", *cfgPath)
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Printf("  [失败] 配置读取：%v\n", err)
		return
	}
	fmt.Printf("  数据目录：%s\n", cfg.DataDir)
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		fmt.Printf("  [失败] 数据目录不可写：%v\n", err)
	} else {
		fmt.Printf("  [正常] 数据目录可写\n")
	}
	fmt.Printf("  监听地址：%s\n", cfg.Listen)
	if ln, err := net.Listen("tcp", cfg.Listen); err != nil {
		fmt.Printf("  [警告] 端口被占用：%v\n", err)
	} else {
		_ = ln.Close()
		fmt.Printf("  [正常] 端口可用\n")
	}
	if svc.HasSystemd() {
		fmt.Printf("  [正常] systemd 可用\n")
	} else {
		fmt.Printf("  [提示] 未检测到 systemd\n")
	}
	if p := svc.Path(cfg.Nginx.Binary); p != "" {
		fmt.Printf("  [正常] Nginx：%s\n", p)
	} else {
		fmt.Printf("  [提示] 未安装 Nginx，站点管理不可用\n")
	}
	if p := svc.Path("acme.sh"); p != "" {
		fmt.Printf("  [正常] acme.sh：%s\n", p)
	} else {
		fmt.Printf("  [提示] 未安装 acme.sh，SSL 申请不可用\n")
	}
	if _, err := store.Open(cfg.StatePath); err != nil {
		fmt.Printf("  [失败] 状态文件：%v\n", err)
	} else {
		fmt.Printf("  [正常] 状态文件可读\n")
	}
	fmt.Printf("  空闲端口示例：%s\n", func() string {
		for p := 21000; p < 21100; p++ {
			if ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", p)); err == nil {
				_ = ln.Close()
				return strconv.Itoa(p)
			}
		}
		return "未找到"
	}())
}

func kernelInfo() string {
	if runtime.GOOS == "linux" {
		if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return runtime.GOOS
}
