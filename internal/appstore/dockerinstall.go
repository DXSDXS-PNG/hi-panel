package appstore

import (
	"context"
	"fmt"
	"time"

	"hellopanel/internal/svc"
)

// StartDockerInstall 启动 Docker 安装任务；面板安装脚本通常已经装好 Docker，
// 这里作为缺失时的兜底，用户只需要在页面上点一次。
func (m *Manager) StartDockerInstall() (*Job, error) {
	if st := m.DockerStatus(context.Background()); st.Available {
		return nil, fmt.Errorf("Docker 已经可用")
	}
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil, fmt.Errorf("已有安装任务正在进行，请等待完成")
	}
	m.running = true
	job := &Job{
		ID: newID(), AppID: "docker", Status: "running", Progress: 5,
		StartedAt: time.Now(), Log: "正在准备安装 Docker…\n",
	}
	m.jobs[job.ID] = job
	m.trimJobsLocked()
	m.mu.Unlock()
	m.saveJobs()
	go m.runDockerInstall(job)
	return job, nil
}

func (m *Manager) runDockerInstall(job *Job) {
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
	fail := func(msg string) {
		logf("\n%s\n", msg)
		m.mu.Lock()
		job.Status = "failed"
		m.mu.Unlock()
	}
	startDaemon := func() {
		if svc.Available("systemctl") {
			res := svc.Run(context.Background(), 30*time.Second, "systemctl", "enable", "--now", "docker")
			logf("%s", joined(res))
		}
		if st := m.DockerStatus(context.Background()); !st.Available {
			res := svc.Run(context.Background(), 30*time.Second, "service", "docker", "start")
			logf("%s", joined(res))
		}
	}

	// 已有 docker 命令时只尝试启动 daemon，不重复安装软件包。
	if svc.Available("docker") {
		logf("检测到 docker 命令，正在启动服务…\n")
		startDaemon()
		st := m.DockerStatus(context.Background())
		if st.Available {
			setProgress(100)
			m.mu.Lock()
			job.Status = "success"
			m.mu.Unlock()
			logf("\nDocker 已启动。\n")
			return
		}
		fail("Docker 已安装但服务无法启动：" + st.Message)
		return
	}

	pm := detectPM()
	if pm == "" {
		fail("未找到 apt / dnf / yum，不能自动安装 Docker")
		return
	}
	setProgress(20)
	logf("使用 %s 安装 Docker…\n", pm)

	var res svc.Result
	switch pm {
	case "apt":
		res = svc.RunShell(context.Background(), 15*time.Minute,
			"export DEBIAN_FRONTEND=noninteractive; apt-get update -qq; apt-get install -y -qq docker.io")
	case "dnf":
		res = svc.RunShell(context.Background(), 15*time.Minute,
			"dnf install -y -q docker-ce docker-ce-cli containerd.io || dnf install -y -q docker")
	case "yum":
		res = svc.RunShell(context.Background(), 15*time.Minute,
			"yum install -y -q docker-ce docker-ce-cli containerd.io || yum install -y -q docker")
	}
	logf("%s\n", joined(res))
	if res.Failed() {
		logf("系统软件源安装失败，尝试 Docker 官方脚本（阿里云镜像）…\n")
		res = svc.RunShell(context.Background(), 15*time.Minute,
			"curl -fsSL --connect-timeout 10 --max-time 30 https://get.docker.com -o /tmp/get-docker.sh && sh /tmp/get-docker.sh --mirror Aliyun")
		logf("%s\n", joined(res))
	}
	if res.Failed() {
		fail("Docker 安装失败，请检查服务器网络或软件源。")
		return
	}
	setProgress(75)
	startDaemon()
	setProgress(90)
	st := m.DockerStatus(context.Background())
	if !st.Available {
		fail("Docker 安装完成，但服务未能启动：" + st.Message)
		return
	}
	setProgress(100)
	m.mu.Lock()
	job.Status = "success"
	m.mu.Unlock()
	logf("\nDocker 安装完成。\n")
}
