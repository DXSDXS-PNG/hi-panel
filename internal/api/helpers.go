package api

import (
	"hellopanel/internal/util"
)

// randomHex 生成指定字节数的随机十六进制串，用于站点 / 任务 ID。
func randomHex(n int) string {
	s, err := util.RandomToken(n)
	if err != nil {
		return "unknown"
	}
	return s
}
