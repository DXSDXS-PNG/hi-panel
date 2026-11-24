// Package svc 封装服务器运维操作：执行命令、systemd 服务、进程、端口。
package svc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Result 是一次外部命令执行结果。
type Result struct {
	Stdout string
	Stderr string
	Exit   int
	Err    error
}

// Failed 表示命令未成功执行（退出码非 0 或启动失败）。
func (r Result) Failed() bool { return r.Err != nil || r.Exit != 0 }

// Message 返回适合展示给用户的错误信息。
func (r Result) Message() string {
	if r.Stderr != "" {
		return strings.TrimSpace(r.Stderr)
	}
	if r.Stdout != "" {
		return strings.TrimSpace(r.Stdout)
	}
	if r.Err != nil {
		return r.Err.Error()
	}
	return fmt.Sprintf("命令退出码 %d", r.Exit)
}

const maxCmdOutput = 1 << 20 // 1MB

// Run 执行命令，带超时与输出上限（防止某些命令刷屏拖垮内存）。
func Run(ctx context.Context, timeout time.Duration, name string, args ...string) Result {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	cmd.Env = commandEnv()
	cmd.WaitDelay = 3 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedWriter{buf: &stdout, limit: maxCmdOutput}
	cmd.Stderr = &limitedWriter{buf: &stderr, limit: maxCmdOutput}
	err := cmd.Run()
	res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Err: err}
	if cmd.ProcessState != nil {
		res.Exit = cmd.ProcessState.ExitCode()
	}
	if errors.Is(cctx.Err(), context.DeadlineExceeded) {
		res.Err = fmt.Errorf("命令执行超时（%s）", timeout)
	}
	return res
}

// RunShell 通过 /bin/sh -c 执行脚本片段。
func RunShell(ctx context.Context, timeout time.Duration, script string) Result {
	if runtime.GOOS == "windows" {
		return Run(ctx, timeout, "cmd.exe", "/C", script)
	}
	return Run(ctx, timeout, "/bin/sh", "-c", script)
}

// Available 检查某个命令是否存在。
func Available(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Path 返回命令的绝对路径，找不到返回空串。
func Path(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// commandEnv 补齐 sbin 路径并固定语言，避免中文环境导致解析失败。
func commandEnv() []string {
	path := "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	if p := os.Getenv("PATH"); p != "" {
		path = p + ":" + path
	}
	return []string{
		"PATH=" + path,
		"HOME=/root",
		"LANG=C",
		"LC_ALL=C",
		"TERM=dumb",
	}
}

type limitedWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len() >= w.limit {
		return len(p), nil // 丢弃超出部分，避免内存膨胀
	}
	remain := w.limit - w.buf.Len()
	if len(p) > remain {
		_, _ = w.buf.Write(p[:remain])
		return len(p), nil
	}
	return w.buf.Write(p)
}
