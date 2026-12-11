package appstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/svc"
)

// PHPImages 是支持的 PHP 主版本（官方 php:<ver>-fpm 镜像）。
var PHPImages = []string{"5.6", "7.0", "7.1", "7.2", "7.3", "7.4", "8.0", "8.1", "8.2", "8.3", "8.4", "8.5"}

// PHPExtensions 是构建镜像时支持的常用扩展。
var PHPExtensions = []string{
	"pdo_mysql", "mysqli", "mbstring", "gd", "zip", "opcache",
	"redis", "bcmath", "exif", "intl", "imagick", "sockets", "pcntl",
}

// PHPRuntime 是一个由面板创建的 Docker PHP-FPM 实例。
type PHPRuntime struct {
	Container  string   `json:"container"`
	Version    string   `json:"version"`
	Port       int      `json:"port"`
	Addr       string   `json:"addr"`
	Image      string   `json:"image"`
	Extensions []string `json:"extensions"`
	Status     string   `json:"status"` // running | stopped
}

// PHPInstallOptions 是安装 PHP 运行时的参数。
type PHPInstallOptions struct {
	Version    string   `json:"version"`
	Extensions []string `json:"extensions"`
	Port       int      `json:"port"`
}

// DockerStatus 描述 Docker 是否可用。
type DockerStatus struct {
	Available bool   `json:"available"`
	Message   string `json:"message,omitempty"`
}

// DockerStatus 检查 docker CLI 与 daemon。
func (m *Manager) DockerStatus(ctx context.Context) DockerStatus {
	if !svc.Available("docker") {
		return DockerStatus{Available: false, Message: "未检测到 docker 命令。请先在服务器安装 Docker，或使用系统包安装 PHP。"}
	}
	res := svc.Run(ctx, 8*time.Second, "docker", "info")
	if res.Failed() {
		return DockerStatus{Available: false, Message: "Docker 已安装但 daemon 不可用：" + firstLine(res.Message())}
	}
	return DockerStatus{Available: true}
}

// ListPHP 返回所有由面板创建的 PHP 容器。
func (m *Manager) ListPHP(ctx context.Context) ([]PHPRuntime, DockerStatus) {
	st := m.DockerStatus(ctx)
	if !st.Available {
		return nil, st
	}
	res := svc.Run(ctx, 10*time.Second, "docker", "ps", "-a", "--filter", "label=hello-panel.php=1", "--format", "{{.Names}}")
	if res.Failed() {
		return nil, DockerStatus{Available: false, Message: "读取 Docker 容器失败：" + firstLine(res.Message())}
	}
	var out []PHPRuntime
	for _, name := range strings.Fields(res.Stdout) {
		rt, err := m.inspectPHP(ctx, name)
		if err == nil {
			out = append(out, rt)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Version != out[j].Version {
			return versionNewer(out[i].Version, out[j].Version)
		}
		return out[i].Port < out[j].Port
	})
	return out, st
}

type dockerInspect struct {
	Name  string `json:"Name"`
	Image string `json:"Image"`
	State struct {
		Running bool   `json:"Running"`
		Status  string `json:"Status"`
	} `json:"State"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

func (m *Manager) inspectPHP(ctx context.Context, name string) (PHPRuntime, error) {
	if !strings.HasPrefix(name, "hello-panel-php-") {
		return PHPRuntime{}, fmt.Errorf("not a panel php container")
	}
	res := svc.Run(ctx, 8*time.Second, "docker", "inspect", name)
	if res.Failed() {
		return PHPRuntime{}, fmt.Errorf("%s", firstLine(res.Message()))
	}
	var items []dockerInspect
	if err := json.Unmarshal([]byte(res.Stdout), &items); err != nil || len(items) == 0 {
		return PHPRuntime{}, fmt.Errorf("inspect failed")
	}
	it := items[0]
	labels := it.Config.Labels
	port, _ := strconv.Atoi(labels["hello-panel.php.port"])
	rt := PHPRuntime{
		Container: name,
		Version:   labels["hello-panel.php.version"],
		Port:      port,
		Image:     it.Image,
		Status:    "stopped",
	}
	if it.State.Running {
		rt.Status = "running"
	}
	rt.Addr = fmt.Sprintf("127.0.0.1:%d", port)
	if ext := labels["hello-panel.php.extensions"]; ext != "" {
		rt.Extensions = strings.Split(ext, ",")
	}
	return rt, nil
}

// NextFreePHP 从 start 开始找一个空闲的本机端口。
func (m *Manager) NextFreePHP(start int) int {
	if start < 1024 || start > 65000 {
		start = 9001
	}
	for p := start; p <= 65535; p++ {
		if !portOpen(p) {
			return p
		}
	}
	return start
}

// CheckPHPPort 检查端口是否可用，并给出建议端口。
func (m *Manager) CheckPHPPort(port int) (bool, int) {
	if port < 1024 || port > 65535 {
		return false, 9001
	}
	return !portOpen(port), m.NextFreePHP(9001)
}

// StartPHPInstall 启动 PHP 镜像构建 + 容器创建任务。
func (m *Manager) StartPHPInstall(opts PHPInstallOptions) (*Job, error) {
	opts.Version = strings.TrimSpace(opts.Version)
	if !containsString(PHPImages, opts.Version) {
		return nil, fmt.Errorf("不支持的 PHP 版本")
	}
	if opts.Port == 0 {
		opts.Port = 9001
	}
	if opts.Port < 1024 || opts.Port > 65535 {
		return nil, fmt.Errorf("端口必须在 1024–65535 之间")
	}
	if portOpen(opts.Port) {
		return nil, fmt.Errorf("端口 %d 已被占用，请换一个", opts.Port)
	}
	exts := normalizeExtensions(opts.Extensions)
	if len(exts) == 0 {
		exts = []string{"pdo_mysql", "mbstring", "gd", "zip", "opcache", "redis"}
	}
	for _, e := range exts {
		if !containsString(PHPExtensions, e) {
			return nil, fmt.Errorf("不支持的 PHP 扩展：%s", e)
		}
	}
	st := m.DockerStatus(context.Background())
	if !st.Available {
		return nil, fmt.Errorf("%s", st.Message)
	}

	container := fmt.Sprintf("hello-panel-php-%s-%d", strings.ReplaceAll(opts.Version, ".", ""), opts.Port)
	m.mu.Lock()
	if !svc.Run(context.Background(), 3*time.Second, "docker", "inspect", container).Failed() {
		m.mu.Unlock()
		return nil, fmt.Errorf("容器 %s 已存在，请换一个端口", container)
	}
	job := &Job{
		ID: newID(), AppID: "php-" + opts.Version, Status: "running", Progress: 5,
		StartedAt: time.Now(), Log: "正在准备 PHP " + opts.Version + " Docker 运行时…\n",
	}
	m.jobs[job.ID] = job
	m.trimJobsLocked()
	m.mu.Unlock()
	m.saveJobs()

	go m.runPHPInstall(job, container, opts, exts)
	return job, nil
}

func (m *Manager) runPHPInstall(job *Job, container string, opts PHPInstallOptions, exts []string) {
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
	tag := fmt.Sprintf("hello-panel/php:%s-%s", opts.Version, shortHash(opts.Version+","+strings.Join(exts, ",")+",v3"))
	ctxDir := filepath.Join("/var/lib/hello-panel/php-build", strings.ReplaceAll(tag, "/", "_"))
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		fail("创建构建目录失败：" + err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "Dockerfile"), []byte(phpDockerfile(opts.Version, exts)), 0o644); err != nil {
		fail("写入 Dockerfile 失败：" + err.Error())
		return
	}
	logf("构建镜像 %s（扩展：%s）…\n", tag, strings.Join(exts, ", "))
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				m.mu.Lock()
				if job.Progress < 65 {
					job.Progress++
				}
				m.mu.Unlock()
			}
		}
	}()
	build := svc.Run(context.Background(), 20*time.Minute, "docker", "build", "-t", tag, ctxDir)
	close(stop)
	m.mu.Lock()
	job.Log += "=== docker build ===\n" + joined(build) + "\n"
	m.mu.Unlock()
	if build.Failed() {
		fail("镜像构建失败，请查看上面的输出")
		return
	}
	setProgress(75)

	cfgDir := filepath.Join("/var/lib/hello-panel/php", container)
	if err := os.MkdirAll(filepath.Join(cfgDir, "conf.d"), 0o755); err != nil {
		fail("创建 PHP 配置目录失败：" + err.Error())
		return
	}
	phpIni := "[PHP]\nmemory_limit = 256M\nupload_max_filesize = 100M\npost_max_size = 100M\ndate.timezone = Asia/Shanghai\nexpose_php = Off\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "php.ini"), []byte(phpIni), 0o644); err != nil {
		fail("写入 php.ini 失败：" + err.Error())
		return
	}
	setProgress(80)

	logf("启动容器 %s，映射 127.0.0.1:%d → 9000…\n", container, opts.Port)
	args := []string{
		"run", "-d",
		"--name", container,
		"--restart", "unless-stopped",
		"-p", fmt.Sprintf("127.0.0.1:%d:9000", opts.Port),
		"-v", "/www/wwwroot:/www/wwwroot",
		"-v", filepath.Join(cfgDir, "php.ini") + ":/usr/local/etc/php/php.ini:ro",
		"--label", "hello-panel.php=1",
		"--label", "hello-panel.php.version=" + opts.Version,
		"--label", "hello-panel.php.port=" + strconv.Itoa(opts.Port),
		"--label", "hello-panel.php.extensions=" + strings.Join(exts, ","),
		tag,
	}
	run := svc.Run(context.Background(), 2*time.Minute, "docker", args...)
	m.mu.Lock()
	job.Log += "=== docker run ===\n" + joined(run) + "\n"
	m.mu.Unlock()
	if run.Failed() {
		fail("容器启动失败，请查看上面的输出")
		return
	}
	setProgress(88)

	for i := 0; i < 15; i++ {
		time.Sleep(time.Second)
		setProgress(88 + i)
		check := svc.Run(context.Background(), 5*time.Second, "docker", "exec", container, "php", "-v")
		if !check.Failed() {
			m.mu.Lock()
			job.Progress = 100
			job.Status = "success"
			job.Log += "\nPHP " + opts.Version + " 已启动：" + fmt.Sprintf("127.0.0.1:%d", opts.Port) + "\n"
			m.mu.Unlock()
			return
		}
	}
	logs := svc.Run(context.Background(), 5*time.Second, "docker", "logs", "--tail", "30", container)
	m.mu.Lock()
	job.Log += "=== 容器日志 ===\n" + joined(logs) + "\n"
	m.mu.Unlock()
	fail("PHP-FPM 未在预期时间内就绪")
}

// ControlPHP 启动/停止/重启/删除 PHP 容器。
func (m *Manager) ControlPHP(ctx context.Context, container, action string) (string, error) {
	if !strings.HasPrefix(container, "hello-panel-php-") {
		return "", fmt.Errorf("不是面板管理的 PHP 容器")
	}
	switch action {
	case "start", "stop", "restart":
		res := svc.Run(ctx, 60*time.Second, "docker", action, container)
		if res.Failed() {
			return joined(res), fmt.Errorf("docker %s 失败：%s", action, firstLine(res.Message()))
		}
		return joined(res), nil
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

func phpVersionLess(version, target string) bool {
	parse := func(v string) (int, int) {
		parts := strings.Split(v, ".")
		major, _ := strconv.Atoi(parts[0])
		minor := 0
		if len(parts) > 1 {
			minor, _ = strconv.Atoi(parts[1])
		}
		return major, minor
	}
	am, an := parse(version)
	bm, bn := parse(target)
	return am < bm || (am == bm && an < bn)
}

func phpDockerfile(version string, exts []string) string {
	apt := []string{"libpng-dev", "libjpeg62-turbo-dev", "libfreetype6-dev", "libzip-dev", "libonig-dev", "libicu-dev"}
	if containsString(exts, "imagick") {
		apt = append(apt, "libmagickwand-dev")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FROM php:%s-fpm\n", version)
	b.WriteString("RUN usermod -u 1000 www-data && groupmod -g 1000 www-data\n")
	b.WriteString("RUN set -eux; \\\n")
	b.WriteString("    . /etc/os-release; \\\n")
	b.WriteString("    if [ \"$VERSION_ID\" = \"8\" ] || [ \"$VERSION_ID\" = \"9\" ] || [ \"$VERSION_ID\" = \"10\" ] || [ \"$VERSION_ID\" = \"11\" ]; then \\\n")
	b.WriteString("      sed -i 's|deb.debian.org|mirrors.aliyun.com/debian-archive|g; s|security.debian.org|mirrors.aliyun.com/debian-archive|g' /etc/apt/sources.list; \\\n")
	b.WriteString("      sed -i '/-updates/d' /etc/apt/sources.list; \\\n")
	b.WriteString("      printf '%s\\n' 'Acquire::Check-Valid-Until \"false\";' 'Acquire::AllowInsecureRepositories \"true\";' 'Acquire::AllowDowngradeToInsecureRepositories \"true\";' > /etc/apt/apt.conf.d/99archive; \\\n")
	b.WriteString("    elif [ -f /etc/apt/sources.list.d/debian.sources ]; then \\\n")
	b.WriteString("      sed -i 's|deb.debian.org|mirrors.tuna.tsinghua.edu.cn|g' /etc/apt/sources.list.d/debian.sources; \\\n")
	b.WriteString("    elif [ -f /etc/apt/sources.list ]; then \\\n")
	b.WriteString("      sed -i 's|deb.debian.org|mirrors.tuna.tsinghua.edu.cn|g' /etc/apt/sources.list; \\\n")
	b.WriteString("    fi\n")
	b.WriteString("RUN set -eux; \\\n")
	b.WriteString("    apt-get update; \\\n")
	b.WriteString("    apt-get install -y --allow-unauthenticated --no-install-recommends $PHPIZE_DEPS " + strings.Join(apt, " ") + "; \\\n")
	b.WriteString("    rm -rf /var/lib/apt/lists/*\n")
	if containsString(exts, "gd") {
		if phpVersionLess(version, "7.4") {
			b.WriteString("RUN docker-php-ext-configure gd --with-freetype-dir=/usr/include/freetype2 --with-jpeg-dir=/usr/include\n")
		} else {
			b.WriteString("RUN docker-php-ext-configure gd --with-freetype --with-jpeg\n")
		}
	}
	var core []string
	for _, e := range exts {
		switch e {
		case "redis", "imagick":
		default:
			core = append(core, e)
		}
	}
	if len(core) > 0 {
		b.WriteString("RUN docker-php-ext-install -j$(nproc) " + strings.Join(core, " ") + "\n")
	}
	if containsString(exts, "redis") {
		switch {
		case phpVersionLess(version, "7.0"):
			b.WriteString("RUN pecl install redis-4.3.0 && docker-php-ext-enable redis\n")
		case phpVersionLess(version, "7.4"):
			b.WriteString("RUN pecl install redis-5.3.7 && docker-php-ext-enable redis\n")
		default:
			b.WriteString("RUN pecl install redis && docker-php-ext-enable redis\n")
		}
	}
	if containsString(exts, "imagick") {
		if phpVersionLess(version, "7.4") {
			b.WriteString("RUN pecl install imagick-3.4.4 && docker-php-ext-enable imagick\n")
		} else {
			b.WriteString("RUN pecl install imagick && docker-php-ext-enable imagick\n")
		}
	}
	b.WriteString("RUN php -m\n")
	return b.String()
}

func normalizeExtensions(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:8]
}

func versionNewer(a, b string) bool {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, _ := strconv.Atoi(pa[i])
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na > nb
		}
	}
	return len(pa) > len(pb)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
