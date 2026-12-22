package appstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/svc"
	"hellopanel/internal/trust"
)

const remoteContainerPrefix = "hello-panel-app-"

var remoteIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// RemoteEnv describes an install form field for a remote app.
type RemoteEnv struct {
	Key      string `json:"key"`
	Label    string `json:"label,omitempty"`
	Default  string `json:"default,omitempty"`
	Required bool   `json:"required,omitempty"`
	Secret   bool   `json:"secret,omitempty"`
}

// RemoteVolume describes a persistent volume for a remote app.
type RemoteVolume struct {
	Name      string `json:"name,omitempty"`
	Container string `json:"container"`
}

// RemoteApp is one application in the signed remote catalog.
type RemoteApp struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Description     string         `json:"description"`
	Category        string         `json:"category,omitempty"`
	Icon            string         `json:"icon,omitempty"`
	Image           string         `json:"image"`
	ContainerPort   int            `json:"container_port,omitempty"`
	DefaultHostPort int            `json:"default_host_port,omitempty"`
	Website         bool           `json:"website,omitempty"`
	DomainRequired  bool           `json:"domain_required,omitempty"`
	MinPanelVersion string         `json:"min_panel_version,omitempty"`
	Enabled         *bool          `json:"enabled,omitempty"`
	Env             []RemoteEnv    `json:"env,omitempty"`
	Volumes         []RemoteVolume `json:"volumes,omitempty"`
}

// Catalog is the remote app catalog payload.
type Catalog struct {
	Schema      int         `json:"schema"`
	GeneratedAt string      `json:"generated_at"`
	Apps        []RemoteApp `json:"apps"`
}

// RemoteInstalled is a panel-managed remote app instance.
type RemoteInstalled struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Version       string    `json:"version"`
	Image         string    `json:"image"`
	Container     string    `json:"container"`
	HostPort      int       `json:"host_port,omitempty"`
	ContainerPort int       `json:"container_port,omitempty"`
	Domain        string    `json:"domain,omitempty"`
	DataDir       string    `json:"data_dir"`
	Status        string    `json:"status"`
	InstalledAt   time.Time `json:"installed_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// RemoteInstallOptions is passed by the API layer.
type RemoteInstallOptions struct {
	App      RemoteApp
	HostPort int
	Env      map[string]string
	Domain   string
	Replace  bool
}

// FetchCatalog downloads and verifies the signed remote application catalog.
func FetchCatalog(ctx context.Context, catalogURL string) (*Catalog, error) {
	if strings.TrimSpace(catalogURL) == "" {
		return nil, errors.New("未配置应用仓库地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogURL, nil)
	if err != nil {
		return nil, fmt.Errorf("应用仓库地址无效：%w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "HiPanel-AppStore")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接应用仓库失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("应用仓库返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 6<<20+1))
	if err != nil {
		return nil, fmt.Errorf("读取应用仓库失败：%w", err)
	}
	if len(raw) > 6<<20 {
		return nil, errors.New("应用仓库数据过大")
	}
	data, err := trust.VerifyEnvelope(raw)
	if err != nil {
		return nil, err
	}
	var cat Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("应用仓库格式错误：%w", err)
	}
	if cat.Schema != 1 {
		return nil, fmt.Errorf("不支持的应用仓库版本：%d", cat.Schema)
	}
	out := make([]RemoteApp, 0, len(cat.Apps))
	for _, app := range cat.Apps {
		if app.Enabled != nil && !*app.Enabled {
			continue
		}
		if strings.TrimSpace(app.ID) == "" || strings.TrimSpace(app.Image) == "" {
			continue
		}
		out = append(out, app)
	}
	cat.Apps = out
	return &cat, nil
}

// RemoteApps returns installed remote apps with live Docker status.
func (m *Manager) RemoteApps(ctx context.Context) []RemoteInstalled {
	m.mu.Lock()
	list := make([]RemoteInstalled, 0, len(m.remote))
	for _, item := range m.remote {
		list = append(list, item)
	}
	m.mu.Unlock()
	for i := range list {
		list[i].Status = m.remoteContainerStatus(ctx, list[i].Container)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].InstalledAt.After(list[j].InstalledAt) })
	return list
}

func (m *Manager) remoteContainerStatus(ctx context.Context, name string) string {
	res := svc.Run(ctx, 5*time.Second, "docker", "inspect", "-f", "{{.State.Status}}", name)
	if res.Failed() {
		return "missing"
	}
	switch strings.TrimSpace(res.Stdout) {
	case "running":
		return "running"
	case "exited", "created", "paused", "dead":
		return "stopped"
	default:
		return strings.TrimSpace(res.Stdout)
	}
}

func (m *Manager) loadRemote() {
	if m.remoteFile == "" {
		return
	}
	data, err := os.ReadFile(m.remoteFile)
	if err != nil {
		return
	}
	var list []RemoteInstalled
	if json.Unmarshal(data, &list) != nil {
		return
	}
	for _, it := range list {
		if it.ID != "" {
			m.remote[it.ID] = it
		}
	}
}

func (m *Manager) saveRemote() {
	m.mu.Lock()
	list := make([]RemoteInstalled, 0, len(m.remote))
	for _, item := range m.remote {
		list = append(list, item)
	}
	path := m.remoteFile
	m.mu.Unlock()
	if path == "" {
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].InstalledAt.Before(list[j].InstalledAt) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	_ = writeFileAtomic(path, data, 0o600)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (m *Manager) remoteRoot() string {
	if m.remoteFile == "" {
		return filepath.Join(os.TempDir(), "hello-panel-apps")
	}
	return filepath.Join(filepath.Dir(m.remoteFile), "remote-apps")
}

// StartRemoteInstall starts an asynchronous remote app install or replace job.
func (m *Manager) StartRemoteInstall(opts RemoteInstallOptions) (*Job, error) {
	app := opts.App
	app.ID = strings.TrimSpace(app.ID)
	if !remoteIDRe.MatchString(app.ID) {
		return nil, errors.New("应用 ID 只能使用小写字母、数字和连字符，长度为 2–40")
	}
	if strings.TrimSpace(app.Name) == "" {
		app.Name = app.ID
	}
	img := strings.TrimSpace(app.Image)
	if img == "" || len(img) > 512 || strings.ContainsAny(img, " \t\r\n") || strings.HasPrefix(img, "-") {
		return nil, errors.New("应用镜像地址无效")
	}
	if app.ContainerPort < 0 || app.ContainerPort > 65535 {
		return nil, errors.New("容器端口无效")
	}
	if app.ContainerPort == 0 {
		opts.HostPort = 0
	}
	if opts.HostPort != 0 && (opts.HostPort < 1024 || opts.HostPort > 65535) {
		return nil, errors.New("本机端口必须在 1024–65535 之间")
	}
	opts.Domain = strings.ToLower(strings.TrimSpace(opts.Domain))
	container := remoteContainerPrefix + app.ID
	oldExists := !svc.Run(context.Background(), 5*time.Second, "docker", "inspect", container).Failed()
	if oldExists && !opts.Replace {
		return nil, fmt.Errorf("应用 %s 已安装，请先卸载或使用更新", app.Name)
	}
	if opts.Replace && !oldExists {
		opts.Replace = false
	}
	if opts.HostPort > 0 && !opts.Replace && portOpen(opts.HostPort) {
		return nil, fmt.Errorf("端口 %d 已被占用，请换一个端口", opts.HostPort)
	}
	for _, env := range app.Env {
		if !envKeyRe.MatchString(env.Key) {
			return nil, fmt.Errorf("环境变量名无效：%s", env.Key)
		}
	}
	for i, vol := range app.Volumes {
		if !strings.HasPrefix(vol.Container, "/") || strings.Contains(vol.Container, "..") || strings.ContainsAny(vol.Container, "\r\n:") {
			return nil, fmt.Errorf("挂载路径无效：%s", vol.Container)
		}
		if vol.Name != "" {
			vol.Name = sanitizeVolumeName(vol.Name)
		}
		if vol.Name == "" {
			vol.Name = "data" + strconv.Itoa(i)
		}
		app.Volumes[i] = vol
	}
	st := m.DockerStatus(context.Background())
	if !st.Available {
		return nil, errors.New(st.Message)
	}
	m.mu.Lock()
	job := &Job{
		ID: newID(), AppID: "remote-" + app.ID, Status: "running", Progress: 3,
		StartedAt: time.Now(), Log: "正在准备 " + app.Name + " " + app.Version + "…\n",
	}
	m.jobs[job.ID] = job
	m.trimJobsLocked()
	m.mu.Unlock()
	m.saveJobs()
	go m.runRemoteInstall(job, app, opts, container)
	return job, nil
}

func sanitizeVolumeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' || r == '/' {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "data"
	}
	return out
}

func (m *Manager) runRemoteInstall(job *Job, app RemoteApp, opts RemoteInstallOptions, container string) {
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
	logf("拉取镜像 %s…\n", app.Image)
	pull := svc.Run(context.Background(), 30*time.Minute, "docker", "pull", app.Image)
	m.mu.Lock()
	job.Log += "=== docker pull ===\n" + joined(pull) + "\n"
	m.mu.Unlock()
	if pull.Failed() {
		fail("拉取镜像失败")
		return
	}
	setProgress(40)
	dataRoot := filepath.Join(m.remoteRoot(), app.ID)
	oldName := ""
	if opts.Replace {
		oldName = container + "-old-" + strconv.FormatInt(time.Now().Unix(), 10)
		if r := svc.Run(context.Background(), 30*time.Second, "docker", "stop", container); !r.Failed() {
			logf("已停止旧容器\n")
		}
		if r := svc.Run(context.Background(), 30*time.Second, "docker", "rename", container, oldName); r.Failed() {
			fail("备份旧容器失败：" + r.Message())
			return
		}
		logf("已保留旧容器 %s\n", oldName)
	}
	runArgs := []string{
		"run", "-d", "--name", container, "--restart", "unless-stopped",
		"--label", "hello-panel.app=" + app.ID,
		"--label", "hello-panel.app.version=" + app.Version,
		"--label", "hello-panel.app.name=" + app.Name,
	}
	if opts.Domain != "" {
		runArgs = append(runArgs, "--label", "hello-panel.app.domain="+opts.Domain)
	}
	if opts.HostPort > 0 && app.ContainerPort > 0 {
		bind := "0.0.0.0"
		if opts.Domain != "" {
			bind = "127.0.0.1"
		}
		runArgs = append(runArgs, "-p", fmt.Sprintf("%s:%d:%d", bind, opts.HostPort, app.ContainerPort))
	}
	for _, env := range app.Env {
		if !envKeyRe.MatchString(env.Key) {
			continue
		}
		val := opts.Env[env.Key]
		if val == "" {
			val = env.Default
		}
		runArgs = append(runArgs, "-e", env.Key+"="+val)
	}
	for _, vol := range app.Volumes {
		hostPath := filepath.Join(dataRoot, vol.Name)
		if err := os.MkdirAll(hostPath, 0o755); err != nil {
			fail("创建数据目录失败：" + err.Error())
			return
		}
		runArgs = append(runArgs, "-v", hostPath+":"+vol.Container)
	}
	runArgs = append(runArgs, app.Image)
	setProgress(60)
	logf("启动容器 %s…\n", container)
	run := svc.Run(context.Background(), 5*time.Minute, "docker", runArgs...)
	m.mu.Lock()
	job.Log += "=== docker run ===\n" + joined(run) + "\n"
	m.mu.Unlock()
	if run.Failed() {
		_ = svc.Run(context.Background(), 30*time.Second, "docker", "rm", "-f", container)
		if oldName != "" {
			_ = svc.Run(context.Background(), 30*time.Second, "docker", "rename", oldName, container)
			_ = svc.Run(context.Background(), 30*time.Second, "docker", "start", container)
		}
		fail("启动应用失败")
		return
	}
	if oldName != "" {
		_ = svc.Run(context.Background(), 60*time.Second, "docker", "rm", "-f", oldName)
	}
	setProgress(90)
	status := m.remoteContainerStatus(context.Background(), container)
	if status == "missing" || status == "stopped" {
		logf("容器已创建，但当前状态为 %s，请查看日志\n", status)
	}
	now := time.Now()
	rec := RemoteInstalled{
		ID: app.ID, Name: app.Name, Version: app.Version, Image: app.Image, Container: container,
		HostPort: opts.HostPort, ContainerPort: app.ContainerPort, Domain: opts.Domain,
		DataDir: dataRoot, Status: status, InstalledAt: now, UpdatedAt: now,
	}
	m.mu.Lock()
	if old, ok := m.remote[app.ID]; ok && !old.InstalledAt.IsZero() {
		rec.InstalledAt = old.InstalledAt
	}
	m.remote[app.ID] = rec
	job.Status = "success"
	job.Progress = 100
	job.Log += "\n安装完成：" + app.Name + " " + app.Version + "\n"
	m.mu.Unlock()
	m.saveRemote()
}

// ControlRemote starts, stops, restarts, or removes an installed app container.
func (m *Manager) ControlRemote(ctx context.Context, id, action string) error {
	id = strings.TrimSpace(id)
	if !remoteIDRe.MatchString(id) {
		return errors.New("应用 ID 无效")
	}
	container := remoteContainerPrefix + id
	switch action {
	case "start", "stop", "restart", "remove":
	default:
		return errors.New("不支持的操作")
	}
	r := svc.Run(ctx, 60*time.Second, "docker", action, container)
	if action == "remove" {
		r = svc.Run(ctx, 60*time.Second, "docker", "rm", "-f", container)
	}
	if r.Failed() {
		return fmt.Errorf("操作失败：%s", firstLine(r.Message()))
	}
	if action == "remove" {
		m.mu.Lock()
		delete(m.remote, id)
		m.mu.Unlock()
		m.saveRemote()
	}
	return nil
}

// RemoveRemote removes an installed app and optionally its persisted data.
func (m *Manager) RemoveRemote(ctx context.Context, id string, deleteData bool) error {
	id = strings.TrimSpace(id)
	if !remoteIDRe.MatchString(id) {
		return errors.New("应用 ID 无效")
	}
	container := remoteContainerPrefix + id
	_ = svc.Run(ctx, 60*time.Second, "docker", "rm", "-f", container)
	m.mu.Lock()
	rec, ok := m.remote[id]
	delete(m.remote, id)
	m.mu.Unlock()
	if ok && deleteData && rec.DataDir != "" {
		root := m.remoteRoot()
		clean := filepath.Clean(rec.DataDir)
		if strings.HasPrefix(clean, filepath.Clean(root)+string(os.PathSeparator)) {
			_ = os.RemoveAll(clean)
		}
	}
	m.saveRemote()
	return nil
}
