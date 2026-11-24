//go:build linux

package svc

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Process 描述一个正在运行的进程。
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

// Port 描述一个监听端口。
type Port struct {
	Proto string `json:"proto"`
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	PID   int    `json:"pid"`
	Name  string `json:"name"`
}

const userHZ = 100 // Linux USER_HZ 固定为 100

// ListProcesses 读取 /proc 列出进程，按 CPU 占用倒序，最多 limit 个。
func ListProcesses(limit int) ([]Process, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	uptime := readUptime()
	memTotal := readMemTotal()
	users := passwdUsers()
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, errors.New("读取 /proc 失败，当前系统可能不支持")
	}
	out := make([]Process, 0, 256)
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		p, ok := readProcess(pid, uptime, memTotal, users)
		if !ok {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CPU != out[j].CPU {
			return out[i].CPU > out[j].CPU
		}
		return out[i].RSS > out[j].RSS
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func readProcess(pid int, uptime float64, memTotal uint64, users map[int]string) (Process, bool) {
	statPath := filepath.Join("/proc", strconv.Itoa(pid), "stat")
	b, err := os.ReadFile(statPath)
	if err != nil {
		return Process{}, false
	}
	s := string(b)
	open := strings.IndexByte(s, '(')
	closeIdx := strings.LastIndexByte(s, ')')
	if open < 0 || closeIdx < open {
		return Process{}, false
	}
	name := s[open+1 : closeIdx]
	fields := strings.Fields(s[closeIdx+1:])
	// fields[0]=state, [1]=ppid, [11]=utime, [12]=stime, [19]=starttime, [20]=vsize, [21]=rss
	if len(fields) < 22 {
		return Process{}, false
	}
	ppid, _ := strconv.Atoi(fields[1])
	utime, _ := strconv.ParseFloat(fields[11], 64)
	stime, _ := strconv.ParseFloat(fields[12], 64)
	startTicks, _ := strconv.ParseFloat(fields[19], 64)
	vsz, _ := strconv.ParseUint(fields[20], 10, 64)
	rssPages, _ := strconv.ParseUint(fields[21], 10, 64)
	rss := rssPages * 4096

	elapsed := uptime - startTicks/userHZ
	if elapsed < 1 {
		elapsed = 1
	}
	cpu := (utime + stime) / userHZ / elapsed * 100
	if cpu < 0 {
		cpu = 0
	}
	memPct := 0.0
	if memTotal > 0 {
		memPct = float64(rss) / float64(memTotal) * 100
	}

	uid := -1
	cmdline := readCmdline(pid)
	status, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err == nil {
		sc := bufio.NewScanner(strings.NewReader(string(status)))
		for sc.Scan() {
			line := sc.Text()
			if v, ok := strings.CutPrefix(line, "Uid:"); ok {
				f := strings.Fields(v)
				if len(f) > 0 {
					uid, _ = strconv.Atoi(f[0])
				}
			}
			if v, ok := strings.CutPrefix(line, "Name:"); ok && name == "" {
				name = strings.TrimSpace(v)
			}
		}
	}
	user := ""
	if uid >= 0 {
		if u, ok := users[uid]; ok {
			user = u
		} else {
			user = strconv.Itoa(uid)
		}
	}
	if cmdline == "" {
		cmdline = "[" + name + "]"
	}
	return Process{
		PID: pid, PPID: ppid, Name: name, User: user,
		State: fields[0], CPU: round1(cpu), Mem: round1(memPct),
		RSS: rss, VSZ: vsz, Cmdline: cmdline,
	}, true
}

func readCmdline(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil || len(b) == 0 {
		return ""
	}
	s := strings.ReplaceAll(string(b), "\x00", " ")
	return strings.TrimSpace(s)
}

func readUptime() float64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func readMemTotal() uint64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			f := strings.Fields(v)
			if len(f) > 0 {
				n, _ := strconv.ParseUint(f[0], 10, 64)
				return n * 1024
			}
		}
	}
	return 0
}

var (
	passwdMu    sync.Mutex
	passwdCache map[int]string
	passwdAt    time.Time
)

func passwdUsers() map[int]string {
	passwdMu.Lock()
	defer passwdMu.Unlock()
	if passwdCache != nil && time.Since(passwdAt) < 5*time.Minute {
		return passwdCache
	}
	m := map[int]string{}
	if f, err := os.Open("/etc/passwd"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Split(sc.Text(), ":")
			if len(parts) >= 3 {
				if uid, err := strconv.Atoi(parts[2]); err == nil {
					m[uid] = parts[0]
				}
			}
		}
		_ = f.Close()
	}
	passwdCache = m
	passwdAt = time.Now()
	return m
}

// ListPorts 读取 /proc/net/tcp{,6} 中的监听端口，并尽量关联到进程。
func ListPorts() ([]Port, error) {
	inodePid := socketInodes()
	var out []Port
	for _, proto := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile("/proc/net/" + proto)
		if err != nil {
			continue
		}
		lines := strings.Split(string(b), "\n")
		if len(lines) <= 1 {
			continue
		}
		for _, line := range lines[1:] {
			f := strings.Fields(line)
			if len(f) < 10 {
				continue
			}
			if f[3] != "0A" { // TCP_LISTEN
				continue
			}
			addrHex, portHex, ok := splitHexAddr(f[1])
			if !ok {
				continue
			}
			port, _ := strconv.ParseInt(portHex, 16, 32)
			inode := f[9]
			pid := inodePid[inode]
			name := ""
			if pid > 0 {
				name = readProcessName(pid)
			}
			label := "tcp"
			if proto == "tcp6" {
				label = "tcp6"
			}
			out = append(out, Port{
				Proto: label, Addr: addrHex, Port: int(port), PID: pid, Name: name,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}

func splitHexAddr(s string) (addr, port string, ok bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return "", "", false
	}
	return decodeHexIP(parts[0]), parts[1], true
}

func decodeHexIP(hex string) string {
	if len(hex) == 8 {
		// IPv4 按小端存储
		var b [4]byte
		for i := 0; i < 4; i++ {
			v, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
			if err != nil {
				return hex
			}
			b[3-i] = byte(v)
		}
		return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
	}
	if len(hex) == 32 {
		// IPv6：按 4 字节一组小端还原
		var groups []string
		for i := 0; i < 32; i += 8 {
			chunk := hex[i : i+8]
			var b [4]byte
			ok := true
			for j := 0; j < 4; j++ {
				v, err := strconv.ParseUint(chunk[j*2:j*2+2], 16, 8)
				if err != nil {
					ok = false
					break
				}
				b[3-j] = byte(v)
			}
			if !ok {
				return hex
			}
			groups = append(groups, fmt.Sprintf("%x:%x", uint16(b[0])<<8|uint16(b[1]), uint16(b[2])<<8|uint16(b[3])))
		}
		return strings.Join(groups, ":")
	}
	return hex
}

// socketInodes 扫描 /proc/<pid>/fd，建立 socket inode → pid 映射。
func socketInodes() map[string]int {
	m := map[string]int{}
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return m
	}
	self := os.Getpid()
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		fdDir := filepath.Join("/proc", e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if inode, ok := strings.CutPrefix(link, "socket:["); ok {
				inode = strings.TrimSuffix(inode, "]")
				m[inode] = pid
			}
		}
	}
	return m
}

func readProcessName(pid int) string {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func round1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }

// 确保 syscall 被使用（KillProcess 在 service_linux.go 中）。
var _ = syscall.Getpid
