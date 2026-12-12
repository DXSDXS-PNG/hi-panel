//go:build linux

package secevents

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// startFIMWatcher 使用 inotify 触发快速扫描；60 秒定时扫描仍作为兜底。
func startFIMWatcher(ctx context.Context, roots func() []Root, scan func(context.Context)) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		return
	}
	defer syscall.Close(fd)
	mask := uint32(syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MODIFY |
		syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO | syscall.IN_ATTRIB)
	for _, root := range roots() {
		addWatchTree(fd, root.Path, mask)
	}
	buf := make([]byte, 64*1024)
	trigger := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-trigger:
				time.Sleep(2 * time.Second)
				scan(context.Background())
			}
		}
	}()
	for {
		n, err := syscall.Read(fd, buf)
		if err != nil {
			return
		}
		if n <= 0 {
			continue
		}
		select {
		case trigger <- struct{}{}:
		default:
		}
	}
}

func addWatchTree(fd int, root string, mask uint32) {
	root = filepath.Clean(root)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != root && (name == ".git" || name == "node_modules" || name == "vendor" || name == "cache" || name == "logs") {
			return filepath.SkipDir
		}
		_, _ = syscall.InotifyAddWatch(fd, path, mask)
		return nil
	})
}
