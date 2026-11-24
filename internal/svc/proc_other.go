//go:build !linux

package svc

import "errors"

// Process 描述一个正在运行的进程（非 Linux 平台的空类型）。
type Process struct {
	PID     int     `json:"pid"`
	PPID    int     `json:"ppid"`
	Name    string  `json:"name"`
	User    string  `json:"user"`
	State   string  `json:"state"`
	CPU     float64 `json:"cpu"`
	Mem     float64 `json:"mem"`
	RSS     uint64  `json:"rss"`
	VSZ     uint64  `json:"vsz"`
	Cmdline string  `json:"cmdline"`
}

// Port 描述一个监听端口（非 Linux 平台的空类型）。
type Port struct {
	Proto string `json:"proto"`
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	PID   int    `json:"pid"`
	Name  string `json:"name"`
}

// ListProcesses 非 Linux 平台不支持 /proc 采集。
func ListProcesses(limit int) ([]Process, error) {
	return nil, errors.New("进程管理仅在 Linux 服务器上可用")
}

// ListPorts 非 Linux 平台不支持 /proc 采集。
func ListPorts() ([]Port, error) {
	return nil, errors.New("端口查看仅在 Linux 服务器上可用")
}
