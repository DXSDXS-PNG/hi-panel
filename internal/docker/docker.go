// Package docker 提供基础的 Docker 容器查看与操作。
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"hellopanel/internal/svc"
)

// Container 是一个 Docker 容器。
type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Ports   string `json:"ports"`
	Created string `json:"created"`
}

// Available 判断 docker 是否安装。
func Available() bool { return svc.Path("docker") != "" }

// List 列出全部容器。
func List() ([]Container, error) {
	if !Available() {
		return nil, errors.New("这台服务器还没有安装 Docker。如需要，可执行：curl -fsSL https://get.docker.com | sh")
	}
	res := svc.Run(context.Background(), 20*time.Second, "docker",
		"ps", "-a", "--no-trunc", "--format", "{{json .}}")
	if res.Failed() {
		msg := res.Message()
		if strings.Contains(msg, "permission denied") {
			return nil, errors.New("面板没有访问 Docker 的权限，请确认 Docker 服务已启动且面板以 root 运行")
		}
		return nil, fmt.Errorf("读取容器列表失败：%s", msg)
	}
	out := make([]Container, 0, 32)
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		out = append(out, Container{
			ID:      str(raw["ID"]),
			Name:    str(raw["Names"]),
			Image:   str(raw["Image"]),
			State:   str(raw["State"]),
			Status:  str(raw["Status"]),
			Ports:   str(raw["Ports"]),
			Created: str(raw["RunningFor"]) + " " + str(raw["CreatedAt"]),
		})
	}
	return out, nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return fmt.Sprintf("%.0f", t)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// Action 对容器执行 start / stop / restart / remove。
func Action(id, action string) error {
	if !Available() {
		return errors.New("未安装 Docker")
	}
	if !validID(id) {
		return errors.New("容器 ID 不合法")
	}
	args := []string{}
	switch action {
	case "start", "stop", "restart":
		args = []string{action, id}
	case "remove":
		args = []string{"rm", "-f", id}
	default:
		return errors.New("不支持的操作")
	}
	res := svc.Run(context.Background(), 60*time.Second, "docker", args...)
	if res.Failed() {
		return fmt.Errorf("操作失败：%s", res.Message())
	}
	return nil
}

func validID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !ok {
			return false
		}
	}
	return true
}

// Logs 读取容器最近日志。
func Logs(id string, lines int) (string, error) {
	if !Available() {
		return "", errors.New("未安装 Docker")
	}
	if !validID(id) {
		return "", errors.New("容器 ID 不合法")
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	cmd := exec.Command("docker", "logs", "--tail", fmt.Sprint(lines), id)
	// 合并 stdout/stderr（docker logs 默认把业务日志写到 stderr）
	out, err := cmd.CombinedOutput()
	text := string(out)
	if len(text) > 512<<10 {
		text = text[len(text)-(512<<10):]
	}
	if err != nil {
		return text, fmt.Errorf("读取日志失败：%v", err)
	}
	return text, nil
}
