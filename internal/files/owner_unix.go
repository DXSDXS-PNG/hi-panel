//go:build !windows

package files

import (
	"os"
	"syscall"
)

// statOwner 返回文件的 uid / gid（类 Unix 系统）。
func statOwner(info os.FileInfo) [2]int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return [2]int{int(st.Uid), int(st.Gid)}
	}
	return [2]int{0, 0}
}
