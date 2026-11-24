//go:build linux

package sysinfo

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// sample 读取本机 /proc 与系统调用，生成一次快照。
func (c *Collector) sample() (Snapshot, error) {
	var s Snapshot
	s.Hostname, _ = os.Hostname()
	s.OS = osPrettyName()
	s.Kernel = kernelRelease()
	s.Arch = runtime.GOARCH
	s.Time = time.Now()

	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			if v, err := strconv.ParseFloat(f[0], 64); err == nil {
				s.UptimeSec = int64(v)
			}
		}
	}

	// CPU
	total, idle, err := readCPUTicks()
	if err == nil {
		s.CPU.Percent = c.cpuPercent(total, idle)
	}
	s.CPU.Model, s.CPU.Cores = readCPUInfo()

	// 内存
	s.Mem, s.Swap = readMemInfo()

	// 负载
	s.Load = readLoadAvg()

	// 磁盘
	s.Disks = readDisks()

	// 网络
	rx, tx := readNetDev()
	now := s.Time
	s.Net.RxBytes, s.Net.TxBytes = rx, tx
	s.Net.RxRate, s.Net.TxRate = c.netRates(rx, tx, now)

	// 进程数
	s.Processes = countProcesses()
	return s, nil
}

func readCPUTicks() (total, idle uint64, err error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, fmt.Errorf("empty /proc/stat")
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, fmt.Errorf("unexpected /proc/stat")
	}
	for i := 1; i < len(fields) && i <= 8; i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			continue
		}
		total += v
		if i == 4 || i == 5 { // idle + iowait
			idle += v
		}
	}
	return total, idle, nil
}

func readCPUInfo() (model string, cores int) {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return "", runtime.NumCPU()
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	cores = 0
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "processor") {
			cores++
		}
		if model == "" {
			if k, v, ok := strings.Cut(line, ":"); ok {
				k = strings.TrimSpace(k)
				if k == "model name" || k == "Hardware" || k == "Model" || k == "cpu model" {
					model = strings.TrimSpace(v)
				}
			}
		}
	}
	if cores == 0 {
		cores = runtime.NumCPU()
	}
	if model == "" {
		model = runtime.GOARCH
	}
	return strings.TrimSpace(model), runtime.NumCPU()
}

func readMemInfo() (mem, swap Usage) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	vals := map[string]uint64{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		vals[strings.TrimSpace(k)] = n * 1024 // kB -> B
	}
	mem.Total = vals["MemTotal"]
	available := vals["MemAvailable"]
	if available == 0 {
		available = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	mem.Available = available
	mem.Free = vals["MemFree"]
	if mem.Total >= available {
		mem.Used = mem.Total - available
	}
	mem.Percent = pct(mem.Used, mem.Total)

	swap.Total = vals["SwapTotal"]
	swap.Free = vals["SwapFree"]
	if swap.Total >= swap.Free {
		swap.Used = swap.Total - swap.Free
	}
	swap.Available = swap.Free
	swap.Percent = pct(swap.Used, swap.Total)
	return mem, swap
}

func readLoadAvg() [3]float64 {
	var out [3]float64
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return out
	}
	f := strings.Fields(string(b))
	for i := 0; i < 3 && i < len(f); i++ {
		out[i], _ = strconv.ParseFloat(f[i], 64)
	}
	return out
}

// readDisks 读取真实块设备挂载点；同一设备只保留一次。
func readDisks() []Disk {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		b, err = os.ReadFile("/proc/mounts")
		if err != nil {
			return nil
		}
	}
	knownFS := map[string]bool{
		"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true,
		"f2fs": true, "zfs": true, "jfs": true, "reiserfs": true,
		"overlay": true, "nfs": true, "nfs4": true, "cifs": true, "vfat": true,
	}
	seenDev := map[string]bool{}
	var out []Disk
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		dev, mount, fs := f[0], unescapeMount(f[1]), f[2]
		if !knownFS[fs] {
			continue
		}
		if strings.HasPrefix(dev, "/dev/loop") || strings.Contains(mount, "/snap/") {
			continue
		}
		if seenDev[dev] {
			continue
		}
		var st syscall.Statfs_t
		if err := syscall.Statfs(mount, &st); err != nil || st.Blocks == 0 {
			continue
		}
		total := st.Blocks * uint64(st.Bsize)
		free := st.Bavail * uint64(st.Bsize)
		used := total - st.Bfree*uint64(st.Bsize)
		if total == 0 {
			continue
		}
		seenDev[dev] = true
		out = append(out, Disk{
			Mount:   mount,
			FS:      fs,
			Total:   total,
			Used:    used,
			Free:    free,
			Percent: pct(used, used+free),
		})
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func unescapeMount(s string) string {
	// /proc/mounts 用 \040 等八进制转义空格等字符。
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func readNetDev() (rx, tx uint64) {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	lines := strings.Split(string(b), "\n")
	for _, line := range lines {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "lo" || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		r, err1 := strconv.ParseUint(f[0], 10, 64)
		t, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 == nil && err2 == nil {
			rx += r
			tx += t
		}
	}
	return rx, tx
}

func countProcesses() int {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(e.Name()); err == nil {
			n++
		}
	}
	return n
}

func osPrettyName() string {
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
				return strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
	}
	if b, err := os.ReadFile("/etc/redhat-release"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return "Linux"
}

func kernelRelease() string {
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err != nil {
		return ""
	}
	b := make([]byte, 0, len(uts.Release))
	for _, c := range uts.Release {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}
