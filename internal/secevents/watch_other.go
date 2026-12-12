//go:build !linux

package secevents

import "context"

// 非 Linux 环境没有 inotify，依赖定时扫描。
func startFIMWatcher(ctx context.Context, roots func() []Root, scan func(context.Context)) {}
