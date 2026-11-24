//go:build !linux

package terminal

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
)

// 非 Linux 平台（开发调试用）退化为管道模式：没有伪终端能力，
// 但足以验证 WebSocket 通道、鉴权和前端交互。

type pipePTY struct {
	in   io.WriteCloser
	out  io.ReadCloser
	cmd  *exec.Cmd
	once sync.Once
}

// startPTY 在非 Linux 平台启动 cmd.exe 并用管道通信。
func startPTY(shell string) (ptySession, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("cmd.exe")
	cmd.Stdout = pw
	cmd.Stderr = pw
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, err
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, fmt.Errorf("启动 shell 失败：%w", err)
	}
	_ = pw.Close()
	return &pipePTY{in: stdin, out: pr, cmd: cmd}, nil
}

func (p *pipePTY) Read(b []byte) (int, error)  { return p.out.Read(b) }
func (p *pipePTY) Write(b []byte) (int, error) { return p.in.Write(b) }
func (p *pipePTY) Pid() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *pipePTY) Wait() error { return p.cmd.Wait() }

func (p *pipePTY) Close() error {
	p.once.Do(func() {
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		_ = p.in.Close()
		_ = p.out.Close()
	})
	return nil
}

func (p *pipePTY) Resize(cols, rows uint16) error { return nil }

func defaultShell() string { return "cmd.exe" }
