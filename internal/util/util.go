// Package util 提供面板各处共用的小工具。
package util

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RandomToken 生成 n 字节随机数的 URL-safe 文本，用于会话 / CSRF / 初始密码。
func RandomToken(n int) (string, error) {
	if n <= 0 {
		return "", errors.New("token size must be positive")
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// WriteFileAtomic 原子写文件：先写同目录临时文件，fsync 后再 rename 覆盖。
// 避免断电 / 崩溃时留下半截 JSON 配置。
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// HumanBytes 把字节数转成 "1.2 MB" 这样的可读文本。
func HumanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 5; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ParseSize 解析 "100MB" / "1.5G" / "1024" 形式的容量配置。
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" {
		return 0, errors.New("空容量")
	}
	mult := int64(1)
	for _, suf := range []struct {
		s string
		m int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"T", 1 << 40}, {"G", 1 << 30}, {"M", 1 << 20}, {"K", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(s, suf.s) {
			mult = suf.m
			s = strings.TrimSpace(strings.TrimSuffix(s, suf.s))
			break
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("无法识别的容量：%s", s)
	}
	return int64(f * float64(mult)), nil
}

// FormatTime 统一输出 RFC3339（本地时区），前端直接 new Date() 即可。
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// Retry 简易重试（用于 nginx -t 后 reload 这类可能瞬时失败的场景）。
func Retry(attempts int, wait time.Duration, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil {
			return nil
		}
		if i < attempts-1 {
			time.Sleep(wait)
		}
	}
	return err
}

// Mask 把敏感字符串变成只保留首尾的掩码，用于日志 / 审计。
func Mask(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= 4 {
		return "***"
	}
	return string(r[:2]) + "***" + string(r[len(r)-2:])
}

// IsWithin 判断 child 是否等于 base 或位于 base 目录内（两者都必须是绝对、已 Clean 路径）。
func IsWithin(base, child string) bool {
	base = filepath.Clean(base)
	child = filepath.Clean(child)
	if base == child {
		return true
	}
	if base == string(filepath.Separator) {
		return true
	}
	return strings.HasPrefix(child, base+string(filepath.Separator))
}
