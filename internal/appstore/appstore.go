// Package appstore 提供「应用商店」的运行环境检测、安装与服务控制。
//
// 设计取舍：不编译 PHP/MySQL 源码，只调用发行版的 apt/dnf/yum 安装包，
// 这样面板仍然保持单二进制、零运行时依赖；多版本/源码编译留给 Docker。
package appstore

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/svc"
)

// App 是一个可安装/可管理的运行环境组件。
type App struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Desc       string `json:"desc"`
	Icon       string `json:"icon"`
	Category   string `json:"category"`
	Port       int    `json:"port,omitempty"`
	Package    string `json:"package,omitempty"`
	Installed  bool   `json:"installed"`
	Version    string `json:"version,omitempty"`
	Unit       string `json:"unit,omitempty"`
	Status     string `json:"status"` // running | stopped | external | not_installed
	CanInstall bool   `json:"can_install"`
	CanControl bool   `json:"can_control"`
	Note       string `json:"note,omitempty"`
}

// Job 是一次异步安装任务。
type Job struct {
	ID         string    `json:"id"`
	AppID      string    `json:"app_id"`
	Status     string    `json:"status"` // running | success | failed
	Progress   int       `json:"progress"`
	Log        string    `json:"log"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

// Manager 管理运行环境检测与安装任务。
type Manager struct {
	mu         sync.Mutex
	jobs       map[string]*Job
	running    bool
	jobsFile   string
	remoteFile string
	remote     map[string]RemoteInstalled
}

// New 创建应用商店管理器；传入 dataDir 时会持久化任务历史。
func New(dataDir ...string) *Manager {
	m := &Manager{jobs: map[string]*Job{}, remote: map[string]RemoteInstalled{}}
	if len(dataDir) > 0 && dataDir[0] != "" {
		m.jobsFile = filepath.Join(dataDir[0], "appstore-jobs.json")
		m.remoteFile = filepath.Join(dataDir[0], "remote-apps.json")
		m.loadJobs()
		m.loadRemote()
	}
	return m
}

type appDef struct {
	ID       string
	Name     string
	Desc     string
	Icon     string
	Port     int
	Packages map[string]string
}

var defs = []appDef{
	{
		ID: "nginx", Name: "Nginx", Desc: "Web 服务器 / 反向代理，网站管理依赖它",
		Icon: "globe", Port: 80,
		Packages: map[string]string{"apt": "nginx", "dnf": "nginx", "yum": "nginx"},
	},
	{
		ID: "php", Name: "PHP-FPM", Desc: "PHP 运行环境，安装后可在建站时选择 PHP",
		Icon: "code", Port: 9000,
		Packages: map[string]string{
			"apt": "php-fpm php-mysql",
			"dnf": "php-fpm php-mysqlnd",
			"yum": "php-fpm php-mysqlnd",
		},
	},
	{
		ID: "mariadb", Name: "MariaDB / MySQL", Desc: "关系型数据库，用于网站和程序数据",
		Icon: "database", Port: 3306,
		Packages: map[string]string{"apt": "mariadb-server", "dnf": "mariadb-server", "yum": "mariadb-server"},
	},
	{
		ID: "redis", Name: "Redis", Desc: "高性能内存缓存，可选组件",
		Icon: "memory", Port: 6379,
		Packages: map[string]string{"apt": "redis-server", "dnf": "redis", "yum": "redis"},
	},
}

var semverRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// List 检测当前服务器上的运行环境。
func (m *Manager) List(ctx context.Context) ([]App, string) {
	pm := detectPM()
	out := make([]App, 0, len(defs))
	for _, d := range defs {
		app := App{
			ID: d.ID, Name: d.Name, Desc: d.Desc, Icon: d.Icon,
			Category: "runtime", Port: d.Port, Package: d.Packages[pm],
			Status: "not_installed",
		}
		var bin, version, unit, status string
		switch d.ID {
		case "nginx":
			bin = firstExisting("nginx", "/usr/sbin/nginx", "/www/server/nginx/sbin/nginx")
			version = versionOf(ctx, bin, "-v")
			unit, status = detectUnit(ctx, "nginx")
			app.Note = "用于网站管理；安装脚本通常已经装好"
		case "php":
			bin, version = detectPHP(ctx)
			unit, status = detectPHPUnit(ctx)
			app.Note = "安装的是发行版默认 PHP 版本；多版本建议用 Docker"
		case "mariadb":
			bin = firstExisting("mysqld", "mariadbd", "/usr/sbin/mysqld", "/usr/sbin/mariadbd", "/www/server/mysql/bin/mysqld")
			version = versionOf(ctx, bin, "--version")
			unit, status = detectUnit(ctx, "mariadb", "mysqld", "mysql")
			app.Note = "如果服务器已有宝塔/其他面板的 MySQL，面板只检测不接管"
		case "redis":
			bin = firstExisting("redis-server", "/usr/bin/redis-server", "/usr/local/bin/redis-server")
			version = versionOf(ctx, bin, "--version")
			unit, status = detectUnit(ctx, "redis-server", "redis")
			app.Note = "可选组件；PHP 使用 Redis 还需要安装 phpredis 扩展"
		}
		app.Installed = bin != "" || unit != ""
		app.Version = version
		app.Unit = unit
		app.Status = status
		if !app.Installed {
			app.Status = "not_installed"
		}
		if app.Installed && app.Status != "running" && externallyRunning(ctx, d.ID) {
			// 系统里有进程/端口在跑，但不是这个 systemd 服务（常见于宝塔）。
			app.Status = "external"
		}
		if app.Installed && app.Status == "not_installed" {
			app.Status = "external"
		}
		if app.Installed && app.Status == "external" {
			app.Note = "检测到进程/端口，但服务不由 systemd 管理（可能由宝塔或其他面板管理），面板不会接管"
		} else if app.Installed && app.Unit == "" {
			app.Note = "已安装，但未找到 systemd 服务（可能由宝塔或其他面板管理）"
		}
		app.CanInstall = !app.Installed && pm != ""
		app.CanControl = app.Installed && app.Unit != "" && app.Status != "external" && svc.Available("systemctl")
		out = append(out, app)
	}
	return out, pm
}

// StartInstall 启动异步安装任务。
func (m *Manager) StartInstall(id string) (*Job, error) {
	ctx := context.Background()
	apps, pm := m.List(ctx)
	var target *App
	for i := range apps {
		if apps[i].ID == id {
			target = &apps[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("未知的应用")
	}
	if target.Installed {
		return nil, fmt.Errorf("%s 已经安装", target.Name)
	}
	if pm == "" {
		return nil, fmt.Errorf("未找到 apt / dnf / yum，当前系统暂不支持自动安装")
	}
	def := findDef(id)
	if def == nil || def.Packages[pm] == "" {
		return nil, fmt.Errorf("当前系统没有 %s 的安装包", target.Name)
	}

	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil, fmt.Errorf("已有安装任务正在进行，请等待完成")
	}
	m.running = true
	job := &Job{
		ID: newID(), AppID: id, Status: "running", Progress: 5,
		StartedAt: time.Now(), Log: "正在准备安装 " + target.Name + "…\n",
	}
	m.jobs[job.ID] = job
	m.trimJobsLocked()
	m.mu.Unlock()
	m.saveJobs()

	go m.runInstall(job, target, def, pm)
	return job, nil
}

func (m *Manager) runInstall(job *Job, target *App, def *appDef, pm string) {
	defer m.saveJobs()
	defer func() {
		m.mu.Lock()
		m.running = false
		job.FinishedAt = time.Now()
		m.mu.Unlock()
	}()

	logf := func(format string, args ...any) {
		m.mu.Lock()
		job.Log += fmt.Sprintf(format, args...)
		m.mu.Unlock()
	}
	setProgress := func(v int) {
		m.mu.Lock()
		if v > job.Progress {
			job.Progress = v
		}
		m.mu.Unlock()
	}
	// 安装命令执行期间缓慢推进进度，避免长时间停在同一个百分比。
	tick := func(stop <-chan struct{}, max int) {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				m.mu.Lock()
				if job.Progress < max {
					job.Progress++
				}
				m.mu.Unlock()
			}
		}
	}

	var output string
	if pm == "apt" {
		setProgress(10)
		update := svc.Run(context.Background(), 5*time.Minute, "apt-get", "update")
		output += "=== apt-get update ===\n" + joined(update) + "\n"
		setProgress(35)
		logf("已更新软件源，开始安装 %s…\n", target.Name)
		stop := make(chan struct{})
		go tick(stop, 75)
		res := svc.RunShell(context.Background(), 15*time.Minute,
			"DEBIAN_FRONTEND=noninteractive apt-get install -y "+def.Packages[pm])
		close(stop)
		output += "=== apt-get install ===\n" + joined(res) + "\n"
	} else {
		setProgress(20)
		args := append([]string{"install", "-y"}, strings.Fields(def.Packages[pm])...)
		stop := make(chan struct{})
		go tick(stop, 75)
		res := svc.Run(context.Background(), 15*time.Minute, pm, args...)
		close(stop)
		output += "=== " + pm + " install ===\n" + joined(res) + "\n"
	}
	setProgress(80)

	m.mu.Lock()
	job.Log += output
	m.mu.Unlock()

	// 安装完成后重新检测一次，找到 systemd 服务并尝试启动。
	apps, _ := m.List(context.Background())
	var installed *App
	for i := range apps {
		if apps[i].ID == target.ID {
			installed = &apps[i]
			break
		}
	}
	if installed == nil || !installed.Installed {
		m.mu.Lock()
		job.Status = "failed"
		job.Log += "\n安装命令结束，但没有检测到 " + target.Name + "，请查看上面的输出。\n"
		m.mu.Unlock()
		return
	}
	setProgress(90)

	if installed.Unit != "" && svc.Available("systemctl") {
		res := svc.Run(context.Background(), 60*time.Second, "systemctl", "enable", "--now", installed.Unit+".service")
		m.mu.Lock()
		job.Log += "=== 启动服务 ===\n" + joined(res) + "\n"
		m.mu.Unlock()
	}

	m.mu.Lock()
	job.Progress = 100
	job.Status = "success"
	job.Log += "\n安装完成：" + target.Name + " " + installed.Version + "\n"
	m.mu.Unlock()
}

// Control 启停/重启一个已安装组件。
func (m *Manager) Control(ctx context.Context, id, action string) (string, error) {
	if action != "start" && action != "stop" && action != "restart" {
		return "", fmt.Errorf("不支持的操作")
	}
	apps, _ := m.List(ctx)
	var target *App
	for i := range apps {
		if apps[i].ID == id {
			target = &apps[i]
			break
		}
	}
	if target == nil {
		return "", fmt.Errorf("未知的应用")
	}
	if !target.Installed {
		return "", fmt.Errorf("%s 还没有安装", target.Name)
	}
	if target.Unit == "" {
		return "", fmt.Errorf("未找到 %s 的 systemd 服务，可能由其他面板管理", target.Name)
	}
	res := svc.Run(ctx, 60*time.Second, "systemctl", action, target.Unit+".service")
	if res.Failed() {
		return joined(res), fmt.Errorf("systemctl %s 失败：%s", action, res.Message())
	}
	return joined(res), nil
}

// Job 读取一个安装任务。
func (m *Manager) Job(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

// Jobs 返回最近的安装任务。
func (m *Manager) Jobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, *j)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// Active 返回正在运行的任务，供左上角全局进度使用。
func (m *Manager) Active() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, 1)
	for _, j := range m.jobs {
		if j.Status == "running" {
			cp := *j
			cp.Log = "" // 轮询接口不返回大段日志
			out = append(out, cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out
}

func (m *Manager) loadJobs() {
	data, err := os.ReadFile(m.jobsFile)
	if err != nil {
		return
	}
	var list []*Job
	if json.Unmarshal(data, &list) != nil {
		return
	}
	now := time.Now()
	for _, j := range list {
		if j == nil || j.ID == "" {
			continue
		}
		if j.Status == "running" {
			j.Status = "failed"
			j.FinishedAt = now
			j.Log += "\n面板在任务完成前重启，任务已中断。\n"
		}
		m.jobs[j.ID] = j
	}
	m.trimJobsLocked()
}

func (m *Manager) saveJobs() {
	m.mu.Lock()
	list := make([]*Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		cp := *j
		list = append(list, &cp)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].StartedAt.Before(list[j].StartedAt) })
	if len(list) > 20 {
		list = list[len(list)-20:]
	}
	path := m.jobsFile
	m.mu.Unlock()
	if path == "" {
		return
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (m *Manager) trimJobsLocked() {
	if len(m.jobs) <= 20 {
		return
	}
	var all []*Job
	for _, j := range m.jobs {
		all = append(all, j)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].StartedAt.Before(all[j].StartedAt) })
	for _, j := range all[:len(all)-20] {
		delete(m.jobs, j.ID)
	}
}

func findDef(id string) *appDef {
	for i := range defs {
		if defs[i].ID == id {
			return &defs[i]
		}
	}
	return nil
}

func detectPM() string {
	for _, name := range []string{"apt-get", "dnf", "yum"} {
		if svc.Available(name) {
			if name == "apt-get" {
				return "apt"
			}
			return name
		}
	}
	return ""
}

func firstExisting(names ...string) string {
	for _, name := range names {
		if name == "" {
			continue
		}
		if filepath.IsAbs(name) {
			if st, err := os.Stat(name); err == nil && !st.IsDir() {
				return name
			}
			continue
		}
		if p := svc.Path(name); p != "" {
			return p
		}
	}
	return ""
}

func versionOf(ctx context.Context, bin string, args ...string) string {
	if bin == "" {
		return ""
	}
	res := svc.Run(ctx, 5*time.Second, bin, args...)
	return semverRe.FindString(res.Stdout + " " + res.Stderr)
}

func detectPHP(ctx context.Context) (string, string) {
	candidates := []string{"php-fpm", "/usr/sbin/php-fpm", "/usr/local/sbin/php-fpm"}
	if matches, _ := filepath.Glob("/www/server/php/*/sbin/php-fpm"); len(matches) > 0 {
		sort.Strings(matches)
		candidates = append(matches, candidates...)
	}
	if matches, _ := filepath.Glob("/usr/sbin/php-fpm*"); len(matches) > 0 {
		sort.Strings(matches)
		candidates = append(matches, candidates...)
	}
	bin := firstExisting(candidates...)
	return bin, versionOf(ctx, bin, "-v")
}

func detectPHPUnit(ctx context.Context) (string, string) {
	if !svc.Available("systemctl") {
		return "", "unknown"
	}
	res := svc.Run(ctx, 5*time.Second, "systemctl", "list-unit-files", "--type=service", "--no-legend")
	if res.Exit != 0 {
		return "", "unknown"
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		unit := strings.TrimSuffix(fields[0], ".service")
		if strings.Contains(unit, "php") && strings.Contains(unit, "fpm") {
			return unit, activeState(ctx, unit)
		}
	}
	return "", "unknown"
}

func detectUnit(ctx context.Context, candidates ...string) (string, string) {
	if !svc.Available("systemctl") {
		return "", "unknown"
	}
	for _, unit := range candidates {
		res := svc.Run(ctx, 5*time.Second, "systemctl", "list-unit-files", unit+".service", "--no-legend")
		if res.Exit == 0 && strings.Contains(res.Stdout, unit+".service") {
			return unit, activeState(ctx, unit)
		}
	}
	return "", "unknown"
}

func activeState(ctx context.Context, unit string) string {
	res := svc.Run(ctx, 5*time.Second, "systemctl", "is-active", unit+".service")
	state := strings.TrimSpace(res.Stdout)
	switch state {
	case "active":
		return "running"
	case "inactive", "failed", "deactivating":
		return "stopped"
	default:
		return "unknown"
	}
}

// externallyRunning 检查端口或进程，识别不由 systemd 管理的运行环境（例如宝塔）。
func externallyRunning(ctx context.Context, id string) bool {
	switch id {
	case "nginx":
		return portOpen(80) || portOpen(443)
	case "php":
		if len(svc.Run(ctx, 3*time.Second, "pgrep", "-f", "php-fpm").Stdout) > 0 {
			return true
		}
		for _, pattern := range []string{"/run/php/*.sock", "/run/php-fpm/*.sock", "/tmp/php-cgi-*.sock"} {
			if matches, _ := filepath.Glob(pattern); len(matches) > 0 {
				return true
			}
		}
		return false
	case "mariadb":
		return portOpen(3306) || len(svc.Run(ctx, 3*time.Second, "pgrep", "-x", "mysqld").Stdout) > 0
	case "redis":
		return portOpen(6379)
	}
	return false
}

func portOpen(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func joined(res svc.Result) string {
	out := strings.TrimSpace(res.Stdout + "\n" + res.Stderr)
	if out == "" {
		if res.Err != nil {
			return res.Err.Error()
		}
		return "（无输出）"
	}
	return out
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
