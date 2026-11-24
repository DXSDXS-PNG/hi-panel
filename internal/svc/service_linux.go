//go:build linux

package svc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Service 描述一个 systemd 服务。
type Service struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Enabled     string `json:"enabled"`
}

// HasSystemd 判断当前系统是否由 systemd 管理。
func HasSystemd() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	st, err := os.Stat("/run/systemd/system")
	return err == nil && st.IsDir()
}

// ListServices 列出全部服务单元，可按关键字过滤。
func ListServices(q string) ([]Service, error) {
	if !HasSystemd() {
		return nil, errors.New("当前系统没有使用 systemd，无法管理服务")
	}
	res := Run(context.Background(), 20*time.Second, "systemctl",
		"list-units", "--type=service", "--all", "--no-pager", "--no-legend", "--plain")
	if res.Failed() {
		return nil, fmt.Errorf("读取服务列表失败：%s", res.Message())
	}
	enabled := serviceEnabledMap()
	out := make([]Service, 0, 160)
	q = strings.ToLower(strings.TrimSpace(q))
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(strings.TrimPrefix(line, "● "))
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		name := strings.TrimSuffix(f[0], ".service")
		desc := ""
		if len(f) > 4 {
			desc = strings.Join(f[4:], " ")
		}
		s := Service{
			Name: name, Description: desc,
			Load: f[1], Active: f[2], Sub: f[3],
			Enabled: enabled[f[0]],
		}
		if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(desc), q) {
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(a string) int {
			switch a {
			case "active":
				return 0
			case "failed":
				return 1
			default:
				return 2
			}
		}
		if rank(out[i].Active) != rank(out[j].Active) {
			return rank(out[i].Active) < rank(out[j].Active)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func serviceEnabledMap() map[string]string {
	m := map[string]string{}
	res := Run(context.Background(), 20*time.Second, "systemctl",
		"list-unit-files", "--type=service", "--no-pager", "--no-legend", "--plain")
	if res.Failed() {
		return m
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.HasSuffix(f[0], ".service") {
			m[f[0]] = f[1]
		}
	}
	return m
}

// ServiceAction 启停 / 重启 / 设置开机自启。action: start|stop|restart|enable|disable
func ServiceAction(name, action string) error {
	if !HasSystemd() {
		return errors.New("当前系统没有使用 systemd")
	}
	name = strings.TrimSuffix(strings.TrimSpace(name), ".service")
	if !validUnitName(name) {
		return errors.New("服务名不合法")
	}
	switch action {
	case "start", "stop", "restart", "enable", "disable", "reload":
	default:
		return errors.New("不支持的操作")
	}
	res := Run(context.Background(), 90*time.Second, "systemctl", action, name+".service")
	if res.Failed() {
		return fmt.Errorf("%s 失败：%s", actionText(action), res.Message())
	}
	return nil
}

func actionText(action string) string {
	return map[string]string{
		"start": "启动", "stop": "停止", "restart": "重启",
		"enable": "设置开机自启", "disable": "取消开机自启", "reload": "重载",
	}[action]
}

func validUnitName(s string) bool {
	if s == "" || len(s) > 200 {
		return false
	}
	for _, r := range s {
		ok := r == '-' || r == '_' || r == '.' || r == '@' || r == ':' ||
			(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// UnitLogs 读取某个服务的 journal 日志。
func UnitLogs(unit string, lines int, keyword string) ([]string, error) {
	unit = strings.TrimSuffix(strings.TrimSpace(unit), ".service")
	if !validUnitName(unit) {
		return nil, errors.New("服务名不合法")
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	res := Run(context.Background(), 20*time.Second, "journalctl",
		"-u", unit+".service", "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso")
	if res.Failed() {
		return nil, fmt.Errorf("读取日志失败：%s", res.Message())
	}
	return filterLines(res.Stdout, keyword), nil
}

func filterLines(text, keyword string) []string {
	raw := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := make([]string, 0, len(raw))
	kw := strings.ToLower(strings.TrimSpace(keyword))
	for _, l := range raw {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(l), kw) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// KillProcess 向进程发送信号，保护 PID 1 与面板自身。
func KillProcess(pid int, signal string) error {
	if pid <= 1 {
		return errors.New("不允许操作 PID 1（系统初始化进程）")
	}
	if pid == os.Getpid() {
		return errors.New("不能结束面板自身的进程")
	}
	sig := syscall.SIGTERM
	switch strings.ToUpper(signal) {
	case "KILL", "9", "SIGKILL":
		sig = syscall.SIGKILL
	case "TERM", "15", "SIGTERM", "":
		sig = syscall.SIGTERM
	case "INT", "2", "SIGINT":
		sig = syscall.SIGINT
	case "HUP", "1", "SIGHUP":
		sig = syscall.SIGHUP
	default:
		return errors.New("不支持的信号")
	}
	if err := syscall.Kill(pid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return errors.New("进程不存在，可能已经退出")
		}
		if errors.Is(err, syscall.EPERM) {
			return errors.New("权限不足，无法结束该进程")
		}
		return fmt.Errorf("结束进程失败：%w", err)
	}
	return nil
}
