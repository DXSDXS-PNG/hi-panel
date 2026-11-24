//go:build linux

package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	tiocSPTLCK = 0x40045431 // 解锁 pty
	tiocGPTN   = 0x80045430 // 获取 pty 编号
	tiocSWINSZ = 0x5414     // 设置窗口大小
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

type linuxPTY struct {
	master *os.File
	cmd    *exec.Cmd
	once   sync.Once
}

func ioctlPtr(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

// startPTY 在 Linux 上打开伪终端并启动登录 shell。
func startPTY(shell string) (ptySession, error) {
	if shell == "" {
		shell = defaultShell()
	}
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, fmt.Errorf("打开 /dev/ptmx 失败：%w", err)
	}
	var unlock int32
	if err := ioctlPtr(master.Fd(), tiocSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("解锁伪终端失败：%w", err)
	}
	var n uint32
	if err := ioctlPtr(master.Fd(), tiocGPTN, unsafe.Pointer(&n)); err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("获取伪终端编号失败：%w", err)
	}
	slavePath := fmt.Sprintf("/dev/pts/%d", n)
	slave, err := os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("打开 %s 失败：%w", slavePath, err)
	}

	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"HOME=/root",
		"LANG=C.UTF-8",
	)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0, // 子进程中 stdin 对应的 fd
	}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, fmt.Errorf("启动 shell 失败：%w", err)
	}
	_ = slave.Close()

	p := &linuxPTY{master: master, cmd: cmd}
	_ = p.Resize(120, 32)
	return p, nil
}

func (p *linuxPTY) Read(b []byte) (int, error)  { return p.master.Read(b) }
func (p *linuxPTY) Write(b []byte) (int, error) { return p.master.Write(b) }
func (p *linuxPTY) Pid() int {
	if p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *linuxPTY) Wait() error { return p.cmd.Wait() }

func (p *linuxPTY) Close() error {
	p.once.Do(func() {
		if p.cmd.Process != nil {
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGHUP)
			_ = p.cmd.Process.Kill()
		}
		_ = p.master.Close()
	})
	return nil
}

func (p *linuxPTY) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return nil
	}
	ws := winsize{Row: rows, Col: cols}
	return ioctlPtr(p.master.Fd(), tiocSWINSZ, unsafe.Pointer(&ws))
}

func defaultShell() string {
	for _, s := range []string{"/bin/bash", "/usr/bin/bash", "/bin/sh"} {
		if st, err := os.Stat(s); err == nil && !st.IsDir() {
			return s
		}
	}
	return "/bin/sh"
}
