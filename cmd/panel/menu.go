package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/auth"
	"hellopanel/internal/config"
	"hellopanel/internal/selfupdate"
	"hellopanel/internal/store"
	"hellopanel/internal/svc"
)

const panelServiceName = "hello-panel"

// ensureHiAlias creates /usr/local/bin/hi for the standard installer layout.
// It is best-effort and never prevents the panel service from starting.
func ensureHiAlias() {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if filepath.Clean(exe) != "/usr/local/bin/hello-panel" {
		return
	}
	hi := "/usr/local/bin/hi"
	if _, err := os.Lstat(hi); err == nil {
		return
	}
	_ = os.Symlink(exe, hi)
}

func menuCmd(args []string) {
	fs := flag.NewFlagSet("hi", flag.ExitOnError)
	cfgPath := fs.String("config", config.DefaultPath(), "配置文件路径")
	_ = fs.Parse(args)
	if runtime.GOOS == "linux" && os.Geteuid() != 0 {
		fmt.Println("请使用 root 运行：sudo hi")
		return
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		printHiMenu(*cfgPath)
		fmt.Print("请输入命令编号: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			fmt.Println()
			return
		}
		choice := strings.TrimSpace(line)
		switch choice {
		case "1":
			showPanelInfo(*cfgPath)
		case "2":
			changePanelPassword(reader, *cfgPath)
		case "3":
			changePanelUsername(reader, *cfgPath)
		case "4":
			changePanelPort(reader, *cfgPath)
		case "5":
			changePanelSecurityPath(reader, *cfgPath)
		case "6":
			serviceAction("restart", "重启")
		case "7":
			serviceAction("stop", "停止")
		case "8":
			serviceAction("start", "启动")
		case "9":
			showPanelLogs()
		case "10":
			checkPanelUpdate(reader, *cfgPath)
		case "11":
			clearLoginLimits(*cfgPath)
		case "12":
			clearAllSessions(*cfgPath)
		case "0", "q", "quit", "exit":
			fmt.Println("已退出 Hi Panel 管理菜单")
			return
		default:
			fmt.Println("无效编号，请输入 0–12")
		}
	}
}

func printHiMenu(cfgPath string) {
	fmt.Println()
	fmt.Println("==============================================")
	fmt.Printf("  Hi Panel 管理菜单  v%s\n", Version)
	fmt.Println("==============================================")
	fmt.Printf("  面板服务：%s\n", serviceStatusText())
	fmt.Printf("  配置文件：%s\n", cfgPath)
	fmt.Println("----------------------------------------------")
	fmt.Println("  1) 查看面板信息")
	fmt.Println("  2) 修改面板密码")
	fmt.Println("  3) 修改面板用户名")
	fmt.Println("  4) 修改面板端口")
	fmt.Println("  5) 修改安全入口")
	fmt.Println("  6) 重启面板服务")
	fmt.Println("  7) 停止面板服务")
	fmt.Println("  8) 启动面板服务")
	fmt.Println("  9) 查看面板日志")
	fmt.Println(" 10) 检查并更新面板")
	fmt.Println(" 11) 清除登录失败限制")
	fmt.Println(" 12) 清除全部登录会话")
	fmt.Println("  0) 退出")
	fmt.Println("----------------------------------------------")
}

func serviceStatusText() string {
	res := svc.Run(context.Background(), 5*time.Second, "systemctl", "is-active", panelServiceName)
	state := strings.TrimSpace(res.Stdout)
	if state == "" {
		state = strings.TrimSpace(res.Stderr)
	}
	if state == "active" {
		return "running"
	}
	if state == "" {
		return "unknown"
	}
	return state
}

func panelServiceActive() bool {
	return serviceStatusText() == "running"
}

func runSystemService(action string) error {
	res := svc.Run(context.Background(), 45*time.Second, "systemctl", action, panelServiceName)
	if res.Failed() {
		return fmt.Errorf("%s", strings.TrimSpace(res.Message()))
	}
	return nil
}

func serviceAction(action, label string) {
	fmt.Printf("正在%s面板服务…\n", label)
	if err := runSystemService(action); err != nil {
		fmt.Printf("操作失败：%v\n", err)
		return
	}
	fmt.Printf("面板服务已%s\n", label)
}

func showPanelInfo(cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		fmt.Println("读取状态失败：", err)
		return
	}
	var users []store.User
	_ = st.View(func(state *store.State) error {
		users = append(users, state.Users...)
		return nil
	})
	fmt.Println()
	fmt.Println("========== Hi Panel 信息 ==========")
	fmt.Printf("版本：%s\n", Version)
	fmt.Printf("服务：%s\n", serviceStatusText())
	fmt.Printf("监听：%s\n", cfg.Listen)
	fmt.Printf("TLS：%s\n", cfg.TLS.Mode)
	fmt.Printf("安全入口：%s\n", slashOrRoot(cfg.SecurityPath))
	fmt.Printf("配置文件：%s\n", cfgPath)
	fmt.Printf("数据目录：%s\n", cfg.DataDir)
	fmt.Printf("面板地址：%s\n", panelURL(cfg))
	if infoURL := installEntryURL(); infoURL != "" {
		fmt.Printf("安装日志地址：%s（修改端口或安全入口后可能已过期）\n", infoURL)
	}
	if len(users) == 0 {
		fmt.Println("管理员账号：未创建")
	} else {
		for _, u := range users {
			fmt.Printf("管理员账号：%s（角色：%s）\n", u.Username, u.Role)
		}
	}
	fmt.Println("密码：只保存 PBKDF2-SHA256 哈希，无法查看；请用本菜单重置")
	fmt.Println("===================================")
}

func panelURL(cfg *config.Config) string {
	host, port := splitListen(cfg.Listen)
	scheme := "https"
	if cfg.TLS.Mode == "off" {
		scheme = "http"
	}
	if port == "" {
		port = "8888"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "<服务器公网IP>"
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	path := slashOrRoot(cfg.SecurityPath)
	return fmt.Sprintf("%s://%s:%s%s", scheme, host, port, path)
}

func slashOrRoot(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return "/"
	}
	return "/" + p
}

func splitListen(listen string) (string, string) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err == nil {
		return host, port
	}
	if strings.HasPrefix(listen, ":") {
		return "", strings.TrimPrefix(listen, ":")
	}
	return "", ""
}

func installEntryURL() string {
	data, err := os.ReadFile("/var/log/hello-panel-install.log")
	if err != nil {
		return ""
	}
	url := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "面板地址:") || strings.HasPrefix(line, "面板地址：") {
			v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "面板地址:"), "面板地址："))
			if v != "" {
				url = v
			}
		}
	}
	return url
}

func adminUser(cfgPath string) (*store.Store, *config.Config, store.User, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, nil, store.User{}, fmt.Errorf("读取配置失败：%w", err)
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		return nil, nil, store.User{}, fmt.Errorf("读取状态失败：%w", err)
	}
	var user store.User
	found := false
	_ = st.View(func(state *store.State) error {
		if len(state.Users) > 0 {
			user = state.Users[0]
			found = true
		}
		return nil
	})
	if !found {
		return nil, nil, store.User{}, fmt.Errorf("没有找到管理员账号")
	}
	return st, cfg, user, nil
}

func readPrompt(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func readSecret(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	restore := false
	if runtime.GOOS == "linux" {
		cmd := exec.Command("stty", "-echo")
		cmd.Stdin = os.Stdin
		if cmd.Run() == nil {
			restore = true
		}
	}
	line, err := reader.ReadString('\n')
	if restore {
		_ = exec.Command("stty", "echo").Run()
	}
	fmt.Println()
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func stopPanelForEdit() error {
	if !panelServiceActive() {
		return nil
	}
	if err := runSystemService("stop"); err != nil {
		return fmt.Errorf("停止面板服务失败：%w", err)
	}
	return nil
}

func startPanelAfterEdit() {
	if err := runSystemService("start"); err != nil {
		fmt.Printf("配置已保存，但启动面板服务失败：%v\n", err)
		return
	}
	fmt.Println("面板服务已启动")
}

func changePanelPassword(reader *bufio.Reader, cfgPath string) {
	_, cfg, user, err := adminUser(cfgPath)
	if err != nil {
		fmt.Println(err)
		return
	}
	pw, err := readSecret(reader, "请输入新密码（至少 8 位）: ")
	if err != nil || pw == "" {
		fmt.Println("已取消")
		return
	}
	pw2, err := readSecret(reader, "请再次输入新密码: ")
	if err != nil || pw != pw2 {
		fmt.Println("两次输入的密码不一致")
		return
	}
	if err := auth.ValidatePassword(pw, user.Username); err != nil {
		fmt.Println(err)
		return
	}
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取状态失败：", err)
		return
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("生成密码失败：", err)
		return
	}
	err = st.Update(func(state *store.State) error {
		u := store.FindUser(state, user.Username)
		if u == nil {
			return fmt.Errorf("没有找到管理员账号 %s", user.Username)
		}
		u.PwdHash = hash
		u.MustChange = false
		kept := state.Sessions[:0]
		for _, sess := range state.Sessions {
			if sess.UserID != u.ID {
				kept = append(kept, sess)
			}
		}
		state.Sessions = kept
		return nil
	})
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("修改密码失败：", err)
		return
	}
	_ = cfg
	fmt.Println("密码已修改")
	startPanelAfterEdit()
	fmt.Println("请使用新密码登录面板")
}

func validMenuUsername(username string) bool {
	if len(username) < 3 || len(username) > 32 {
		return false
	}
	for _, r := range username {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func changePanelUsername(reader *bufio.Reader, cfgPath string) {
	_, cfg, user, err := adminUser(cfgPath)
	if err != nil {
		fmt.Println(err)
		return
	}
	name, err := readPrompt(reader, "请输入新的管理员用户名: ")
	if err != nil || name == "" {
		fmt.Println("已取消")
		return
	}
	if !validMenuUsername(name) {
		fmt.Println("用户名需要 3–32 位，只能包含字母、数字、下划线、短横线或点")
		return
	}
	if name == user.Username {
		fmt.Println("用户名没有变化")
		return
	}
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取状态失败：", err)
		return
	}
	err = st.Update(func(state *store.State) error {
		for _, u := range state.Users {
			if strings.EqualFold(u.Username, name) && u.ID != user.ID {
				return fmt.Errorf("用户名 %s 已存在", name)
			}
		}
		u := store.FindUser(state, user.Username)
		if u == nil {
			return fmt.Errorf("没有找到管理员账号 %s", user.Username)
		}
		u.Username = name
		kept := state.Sessions[:0]
		for _, sess := range state.Sessions {
			if sess.UserID != u.ID {
				kept = append(kept, sess)
			}
		}
		state.Sessions = kept
		return nil
	})
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("修改用户名失败：", err)
		return
	}
	fmt.Println("用户名已修改为：", name)
	startPanelAfterEdit()
	fmt.Println("请使用新用户名登录面板")
}

func changePanelPort(reader *bufio.Reader, cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	host, currentPort := splitListen(cfg.Listen)
	portText, err := readPrompt(reader, fmt.Sprintf("请输入新的面板端口（当前 %s）: ", currentPort))
	if err != nil || portText == "" {
		fmt.Println("已取消")
		return
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1024 || port > 65535 {
		fmt.Println("端口必须在 1024–65535 之间")
		return
	}
	if strconv.Itoa(port) == currentPort {
		fmt.Println("端口没有变化")
		return
	}
	if host == "" {
		host = "0.0.0.0"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		fmt.Printf("端口 %d 无法监听：%v\n", port, err)
		return
	}
	_ = ln.Close()
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	cfg, err = config.Load(cfgPath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取配置失败：", err)
		return
	}
	oldListen := cfg.Listen
	cfg.Listen = net.JoinHostPort(host, strconv.Itoa(port))
	if err := cfg.Save(cfgPath); err != nil {
		startPanelAfterEdit()
		fmt.Println("保存配置失败：", err)
		return
	}
	if err := runSystemService("start"); err != nil {
		cfg.Listen = oldListen
		_ = cfg.Save(cfgPath)
		_ = runSystemService("start")
		fmt.Println("新端口启动失败，已恢复原端口：", err)
		return
	}
	fmt.Printf("面板端口已修改为 %d，请记得在防火墙和安全组放行\n", port)
}

func changePanelSecurityPath(reader *bufio.Reader, cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	current := cfg.SecurityPath
	fmt.Printf("当前安全入口：%s\n", slashOrRoot(current))
	value, err := readPrompt(reader, "输入新安全入口（4–32 位，输入 0 关闭）: ")
	if err != nil || value == "" {
		fmt.Println("已取消")
		return
	}
	value = strings.Trim(strings.TrimSpace(value), "/")
	if value == "0" {
		value = ""
	} else if !validSecurityPath(value) {
		fmt.Println("安全入口只能包含字母、数字、下划线、短横线，长度 4–32")
		return
	}
	if value == current {
		fmt.Println("安全入口没有变化")
		return
	}
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	cfg, err = config.Load(cfgPath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取配置失败：", err)
		return
	}
	old := cfg.SecurityPath
	if old == value {
		startPanelAfterEdit()
		fmt.Println("安全入口没有变化")
		return
	}
	cfg.SecurityPath = value
	if err := cfg.Save(cfgPath); err != nil {
		startPanelAfterEdit()
		fmt.Println("保存配置失败：", err)
		return
	}
	if err := runSystemService("start"); err != nil {
		cfg.SecurityPath = old
		_ = cfg.Save(cfgPath)
		_ = runSystemService("start")
		fmt.Println("安全入口启动失败，已恢复原配置：", err)
		return
	}
	fmt.Printf("安全入口已修改为：%s\n", slashOrRoot(value))
}

func showPanelLogs() {
	res := svc.Run(context.Background(), 20*time.Second, "journalctl", "-u", panelServiceName, "-n", "80", "--no-pager")
	text := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	if text == "" {
		fmt.Println("没有读取到面板日志")
		return
	}
	fmt.Println(text)
}

func checkPanelUpdate(reader *bufio.Reader, cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	manager := selfupdate.New(cfg.UpdateURL, cfg.DataDir, Version)
	fmt.Println("正在检查更新…")
	man, err := manager.Check(context.Background())
	if err != nil {
		fmt.Println("检查更新失败：", err)
		return
	}
	fmt.Printf("当前版本：%s\n最新版本：%s\n", Version, man.Version)
	if !manager.HasUpdate(man) {
		fmt.Println("当前已经是最新版本")
		return
	}
	fmt.Println("更新说明：")
	fmt.Println(man.Notes)
	fmt.Print("是否立即升级？[y/N]: ")
	line, _ := reader.ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(line), "y") && !strings.EqualFold(strings.TrimSpace(line), "yes") {
		fmt.Println("已取消")
		return
	}
	if err := manager.StartApply(context.Background()); err != nil {
		fmt.Println("升级失败：", err)
		return
	}
	fmt.Println("升级任务已启动，面板将在替换程序后自动重启")
}

func clearLoginLimits(cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取状态失败：", err)
		return
	}
	err = st.Update(func(state *store.State) error {
		for i := range state.Users {
			state.Users[i].FailedCount = 0
			state.Users[i].LockedUntil = nil
		}
		return nil
	})
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("清除失败：", err)
		return
	}
	fmt.Println("已清除登录失败限制")
	startPanelAfterEdit()
}

func clearAllSessions(cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("读取配置失败：", err)
		return
	}
	if err := stopPanelForEdit(); err != nil {
		fmt.Println(err)
		return
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		startPanelAfterEdit()
		fmt.Println("读取状态失败：", err)
		return
	}
	if err := st.Update(func(state *store.State) error {
		state.Sessions = nil
		return nil
	}); err != nil {
		startPanelAfterEdit()
		fmt.Println("清除失败：", err)
		return
	}
	fmt.Println("已清除全部登录会话")
	startPanelAfterEdit()
}
