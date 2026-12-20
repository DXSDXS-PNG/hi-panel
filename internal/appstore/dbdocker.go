package appstore

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"context"

	"hellopanel/internal/svc"
)

// DBImage 是可安装的数据库 Docker 版本。
type DBImage struct {
	Type    string `json:"type"` // mysql | mariadb
	Version string `json:"version"`
	Image   string `json:"image"`
}

// DBImages 是应用商店提供的数据库版本。
var DBImages = []DBImage{
	{Type: "mysql", Version: "5.5", Image: "docker.io/library/mysql:5.5"},
	{Type: "mysql", Version: "5.6", Image: "docker.io/library/mysql:5.6"},
	{Type: "mysql", Version: "5.7", Image: "docker.io/library/mysql:5.7"},
	{Type: "mysql", Version: "8.0", Image: "docker.io/library/mysql:8.0"},
	{Type: "mysql", Version: "8.4", Image: "docker.io/library/mysql:8.4"},
	{Type: "mariadb", Version: "10.1", Image: "docker.io/library/mariadb:10.1"},
	{Type: "mariadb", Version: "10.2", Image: "docker.io/library/mariadb:10.2"},
	{Type: "mariadb", Version: "10.3", Image: "docker.io/library/mariadb:10.3"},
	{Type: "mariadb", Version: "10.4", Image: "docker.io/library/mariadb:10.4"},
	{Type: "mariadb", Version: "10.5", Image: "docker.io/library/mariadb:10.5"},
	{Type: "mariadb", Version: "10.6", Image: "docker.io/library/mariadb:10.6"},
	{Type: "mariadb", Version: "10.10", Image: "docker.io/library/mariadb:10.10"},
	{Type: "mariadb", Version: "10.11", Image: "docker.io/library/mariadb:10.11"},
	{Type: "mariadb", Version: "11.0", Image: "docker.io/library/mariadb:11.0"},
	{Type: "mariadb", Version: "11.4", Image: "docker.io/library/mariadb:11.4"},
	{Type: "mariadb", Version: "11.8", Image: "docker.io/library/mariadb:11.8"},
}

// DBRuntime 是一个由面板创建的 Docker 数据库实例。
type DBRuntime struct {
	Container string `json:"container"`
	Type      string `json:"type"`
	Version   string `json:"version"`
	Port      int    `json:"port"`
	Addr      string `json:"addr"`
	Image     string `json:"image"`
	DataDir   string `json:"data_dir"`
	Status    string `json:"status"`
}

// DBInstallOptions 是安装数据库的参数。
type DBInstallOptions struct {
	Type         string `json:"type"`
	Version      string `json:"version"`
	Port         int    `json:"port"`
	RootPassword string `json:"root_password"`
}

func dbImageFor(typ, version string) (DBImage, bool) {
	for _, img := range DBImages {
		if img.Type == typ && img.Version == version {
			return img, true
		}
	}
	return DBImage{}, false
}

func dbContainerName(typ, version string, port int) string {
	return fmt.Sprintf("hello-panel-db-%s-%s-%d", typ, strings.ReplaceAll(version, ".", ""), port)
}

func randomDBPassword() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "Hp" + hex.EncodeToString([]byte(time.Now().String()))[:18]
	}
	return "Hp" + hex.EncodeToString(buf)[:20]
}

// NextFreeDB 从 start 开始找一个空闲的本机端口。
func (m *Manager) NextFreeDB(start int) int {
	if start < 1024 || start > 65000 {
		start = 3306
	}
	for p := start; p <= 65535; p++ {
		if !portOpen(p) {
			return p
		}
	}
	return start
}

// CheckDBPort 检查数据库端口是否可用，并给出建议端口。
func (m *Manager) CheckDBPort(port int) (bool, int) {
	if port < 1024 || port > 65535 {
		return false, 3306
	}
	return !portOpen(port), m.NextFreeDB(3306)
}

// ListDB 返回所有由面板创建的数据库容器。
func (m *Manager) ListDB(ctx context.Context) ([]DBRuntime, DockerStatus) {
	st := m.DockerStatus(ctx)
	if !st.Available {
		return nil, st
	}
	res := svc.Run(ctx, 10*time.Second, "docker", "ps", "-a", "--filter", "label=hello-panel.db=1", "--format", "{{.Names}}")
	if res.Failed() {
		return nil, DockerStatus{Available: false, Message: "读取数据库容器失败：" + firstLine(res.Message())}
	}
	var out []DBRuntime
	for _, name := range strings.Fields(res.Stdout) {
		rt, err := m.inspectDB(ctx, name)
		if err == nil {
			out = append(out, rt)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return versionNewer(out[i].Version, out[j].Version)
	})
	return out, st
}

func (m *Manager) inspectDB(ctx context.Context, name string) (DBRuntime, error) {
	if !strings.HasPrefix(name, "hello-panel-db-") {
		return DBRuntime{}, fmt.Errorf("not a panel database container")
	}
	res := svc.Run(ctx, 8*time.Second, "docker", "inspect", name)
	if res.Failed() {
		return DBRuntime{}, fmt.Errorf("%s", firstLine(res.Message()))
	}
	var items []dockerInspect
	if err := json.Unmarshal([]byte(res.Stdout), &items); err != nil || len(items) == 0 {
		return DBRuntime{}, fmt.Errorf("inspect failed")
	}
	it := items[0]
	labels := it.Config.Labels
	port, _ := strconv.Atoi(labels["hello-panel.db.port"])
	status := "stopped"
	if it.State.Running {
		status = "running"
	}
	return DBRuntime{
		Container: name,
		Type:      labels["hello-panel.db.type"],
		Version:   labels["hello-panel.db.version"],
		Port:      port,
		Addr:      fmt.Sprintf("127.0.0.1:%d", port),
		Image:     it.Image,
		DataDir:   filepath.Join("/var/lib/hello-panel/db", name, "data"),
		Status:    status,
	}, nil
}

// StartDBInstall 启动数据库容器创建任务。
func (m *Manager) StartDBInstall(opts DBInstallOptions) (*Job, error) {
	opts.Type = strings.ToLower(strings.TrimSpace(opts.Type))
	opts.Version = strings.TrimSpace(opts.Version)
	img, ok := dbImageFor(opts.Type, opts.Version)
	if !ok {
		return nil, fmt.Errorf("不支持的数据库版本：%s %s", opts.Type, opts.Version)
	}
	if opts.Port < 1024 || opts.Port > 65535 {
		return nil, fmt.Errorf("端口必须在 1024–65535 之间")
	}
	if portOpen(opts.Port) {
		return nil, fmt.Errorf("端口 %d 已被占用，换一个端口", opts.Port)
	}
	if len(opts.RootPassword) < 8 {
		return nil, fmt.Errorf("数据库 root 密码至少 8 位")
	}
	if strings.ContainsAny(opts.RootPassword, "\n\r") {
		return nil, fmt.Errorf("数据库密码不能包含换行")
	}
	st := m.DockerStatus(context.Background())
	if !st.Available {
		return nil, fmt.Errorf("%s", st.Message)
	}
	container := dbContainerName(opts.Type, opts.Version, opts.Port)
	m.mu.Lock()
	if !svc.Run(context.Background(), 3*time.Second, "docker", "inspect", container).Failed() {
		m.mu.Unlock()
		return nil, fmt.Errorf("容器 %s 已存在，请换一个端口", container)
	}
	job := &Job{
		ID: newID(), AppID: "db-" + opts.Type + "-" + opts.Version,
		Status: "running", Progress: 5, StartedAt: time.Now(),
		Log: "正在准备数据库 " + img.Image + "…\n",
	}
	m.jobs[job.ID] = job
	m.trimJobsLocked()
	m.mu.Unlock()
	m.saveJobs()
	go m.runDBInstall(job, container, img, opts)
	return job, nil
}

func (m *Manager) runDBInstall(job *Job, container string, img DBImage, opts DBInstallOptions) {
	defer m.saveJobs()
	defer func() {
		m.mu.Lock()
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
	fail := func(msg string) {
		m.mu.Lock()
		job.Status = "failed"
		job.Log += "\n" + msg + "\n"
		m.mu.Unlock()
	}

	setProgress(10)
	logf("拉取镜像 %s…\n", img.Image)
	pull := svc.Run(context.Background(), 20*time.Minute, "docker", "pull", img.Image)
	m.mu.Lock()
	job.Log += "=== docker pull ===\n" + joined(pull) + "\n"
	m.mu.Unlock()
	if pull.Failed() {
		fail("镜像拉取失败，请检查 Docker 网络或镜像源")
		return
	}
	setProgress(65)

	dataDir := filepath.Join("/var/lib/hello-panel/db", container, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		fail("创建数据库目录失败：" + err.Error())
		return
	}
	passFile := filepath.Join("/var/lib/hello-panel/db", container, "root-password")
	if err := os.WriteFile(passFile, []byte(opts.RootPassword+"\n"), 0o600); err != nil {
		fail("保存数据库密码失败：" + err.Error())
		return
	}
	setProgress(75)

	stopped, err := m.stopOtherDBs(context.Background(), container)
	if err != nil {
		fail(err.Error())
		return
	}
	if len(stopped) > 0 {
		logf("已停止其他数据库实例：%s\n", strings.Join(stopped, "、"))
	}
	logf("启动容器 %s，映射 127.0.0.1:%d → 3306…\n", container, opts.Port)
	args := []string{
		"run", "-d",
		"--name", container,
		"--restart", "unless-stopped",
		"-p", fmt.Sprintf("127.0.0.1:%d:3306", opts.Port),
		"-v", dataDir + ":/var/lib/mysql",
		"-e", "MYSQL_ROOT_PASSWORD=" + opts.RootPassword,
		"-e", "MARIADB_ROOT_PASSWORD=" + opts.RootPassword,
		"-e", "TZ=Asia/Shanghai",
		"--label", "hello-panel.db=1",
		"--label", "hello-panel.db.type=" + img.Type,
		"--label", "hello-panel.db.version=" + img.Version,
		"--label", "hello-panel.db.port=" + strconv.Itoa(opts.Port),
		img.Image,
		"--character-set-server=utf8mb4",
		"--collation-server=utf8mb4_unicode_ci",
	}
	run := svc.Run(context.Background(), 2*time.Minute, "docker", args...)
	m.mu.Lock()
	job.Log += "=== docker run ===\n" + joined(run) + "\n"
	m.mu.Unlock()
	if run.Failed() {
		fail("数据库容器启动失败，请查看上面的输出")
		return
	}
	setProgress(85)

	for i := 0; i < 30; i++ {
		time.Sleep(2 * time.Second)
		setProgress(85 + i/3)
		check := svc.Run(context.Background(), 10*time.Second, "docker", "exec", container,
			"mysqladmin", "ping", "-h127.0.0.1", "-uroot", "-p"+opts.RootPassword)
		if !check.Failed() {
			m.mu.Lock()
			job.Progress = 100
			job.Status = "success"
			job.Log += "\n数据库已启动：" + fmt.Sprintf("127.0.0.1:%d", opts.Port) + "\n"
			m.mu.Unlock()
			return
		}
	}
	logs := svc.Run(context.Background(), 5*time.Second, "docker", "logs", "--tail", "50", container)
	m.mu.Lock()
	job.Log += "=== 容器日志 ===\n" + joined(logs) + "\n"
	m.mu.Unlock()
	fail("数据库未在预期时间内就绪")
}

// ControlDB 启动/停止/重启/删除数据库容器。
func (m *Manager) stopOtherDBs(ctx context.Context, keep string) ([]string, error) {
	res := svc.Run(ctx, 10*time.Second, "docker", "ps",
		"--filter", "label=hello-panel.db=1", "--format", "{{.Names}}")
	if res.Failed() {
		return nil, fmt.Errorf("读取运行中的数据库实例失败")
	}
	var stopped []string
	for _, name := range strings.Fields(res.Stdout) {
		if name == keep {
			continue
		}
		stop := svc.Run(ctx, 90*time.Second, "docker", "stop", name)
		if stop.Failed() {
			return stopped, fmt.Errorf("停止数据库实例 %s 失败", name)
		}
		stopped = append(stopped, name)
	}
	return stopped, nil
}

func (m *Manager) ControlDB(ctx context.Context, container, action string) (string, error) {
	if !strings.HasPrefix(container, "hello-panel-db-") {
		return "", fmt.Errorf("不是面板管理的数据库容器")
	}
	if _, err := m.inspectDB(ctx, container); err != nil {
		return "", fmt.Errorf("数据库容器不存在")
	}
	switch action {
	case "start", "stop", "restart":
		prefix := ""
		if action == "start" || action == "restart" {
			stopped, err := m.stopOtherDBs(ctx, container)
			if err != nil {
				return "", err
			}
			if len(stopped) > 0 {
				prefix = "已停止其他数据库实例：" + strings.Join(stopped, "、") + "\n"
			}
		}
		res := svc.Run(ctx, 60*time.Second, "docker", action, container)
		if res.Failed() {
			return joined(res), fmt.Errorf("docker %s 失败：%s", action, firstLine(res.Message()))
		}
		return prefix + joined(res), nil
	case "remove":
		res := svc.Run(ctx, 60*time.Second, "docker", "rm", "-f", container)
		if res.Failed() {
			return joined(res), fmt.Errorf("删除容器失败：%s", firstLine(res.Message()))
		}
		return joined(res), nil
	default:
		return "", fmt.Errorf("不支持的操作")
	}
}
