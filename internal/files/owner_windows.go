//go:build windows

package files

import "os"

// statOwner 在 Windows 上不支持 uid/gid，固定返回 0。
func statOwner(info os.FileInfo) [2]int { return [2]int{0, 0} }
