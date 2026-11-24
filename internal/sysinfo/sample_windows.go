//go:build windows

package sysinfo

import (
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Windows 版本仅用于开发调试与本地预览；生产环境面向 Linux。
// 这里通过 kernel32 调用采集内存 / CPU / 磁盘，不依赖任何外部命令。

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetTickCount64       = kernel32.NewProc("GetTickCount64")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type winFiletime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

// sample 在 Windows 上提供与 Linux 对齐的基础指标，便于本地开发调试。
func (c *Collector) sample() (Snapshot, error) {
	var s Snapshot
	s.Hostname, _ = os.Hostname()
	s.OS = "Windows"
	s.Kernel = "windows"
	s.Arch = runtime.GOARCH
	s.Time = time.Now()

	if ticks, _, _ := procGetTickCount64.Call(); ticks != 0 {
		s.UptimeSec = int64(ticks / 1000)
	}

	// 内存
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r != 0 {
		s.Mem.Total = ms.TotalPhys
		s.Mem.Available = ms.AvailPhys
		s.Mem.Free = ms.AvailPhys
		if ms.TotalPhys >= ms.AvailPhys {
			s.Mem.Used = ms.TotalPhys - ms.AvailPhys
		}
		s.Mem.Percent = pct(s.Mem.Used, s.Mem.Total)
		s.Swap.Total = ms.TotalPageFile
		s.Swap.Available = ms.AvailPageFile
		if ms.TotalPageFile >= ms.AvailPageFile {
			s.Swap.Used = ms.TotalPageFile - ms.AvailPageFile
		}
		s.Swap.Percent = pct(s.Swap.Used, s.Swap.Total)
	}

	// CPU：kernel 时间包含 idle 时间
	var idle, kern, user winFiletime
	if r, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kern)),
		uintptr(unsafe.Pointer(&user)),
	); r != 0 {
		total := toTicks(kern) + toTicks(user)
		idleTicks := toTicks(idle)
		if total > 0 {
			s.CPU.Percent = c.cpuPercent(total, idleTicks)
		}
	}
	s.CPU.Model = "Windows CPU"
	s.CPU.Cores = runtime.NumCPU()

	// 磁盘
	for _, drive := range []string{"C:\\", "D:\\"} {
		if _, err := os.Stat(drive); err != nil {
			continue
		}
		var freeAvail, total, totalFree uint64
		p, err := syscall.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		if r, _, _ := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(p)),
			uintptr(unsafe.Pointer(&freeAvail)),
			uintptr(unsafe.Pointer(&total)),
			uintptr(unsafe.Pointer(&totalFree))); r == 0 || total == 0 {
			continue
		}
		s.Disks = append(s.Disks, Disk{
			Mount:   drive,
			FS:      "ntfs",
			Total:   total,
			Used:    total - totalFree,
			Free:    freeAvail,
			Percent: pct(total-totalFree, total),
		})
	}
	return s, nil
}

func toTicks(ft winFiletime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
