//go:build !linux

package svc

import (
	"errors"
	"runtime"
)

// Service 描述一个 systemd 服务（非 Linux 平台上为空实现）。
type Service struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Enabled     string `json:"enabled"`
}

// HasSystemd 非 Linux 平台返回 false。
func HasSystemd() bool { return false }

// ListServices 非 Linux 平台不支持 systemd。
func ListServices(q string) ([]Service, error) {
	return nil, errors.New("当前系统是 " + runtime.GOOS + "，不支持 systemd 服务管理（本功能面向 Linux 服务器）")
}

// ServiceAction 非 Linux 平台不支持。
func ServiceAction(name, action string) error {
	return errors.New("当前系统不支持 systemd 服务管理")
}

// UnitLogs 非 Linux 平台不支持 journalctl。
func UnitLogs(unit string, lines int, keyword string) ([]string, error) {
	return nil, errors.New("当前系统不支持 journalctl 日志")
}

// KillProcess 非 Linux 平台不支持（避免误伤 Windows 进程）。
func KillProcess(pid int, signal string) error {
	return errors.New("当前系统不支持结束进程")
}
