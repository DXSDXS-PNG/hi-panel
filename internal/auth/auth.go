// Package auth 实现面板的密码哈希、登录限流与会话相关的纯逻辑部分。
//
// 红线：任何情况下都不记录、不返回明文密码。
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/util"
)

const (
	pbkdf2Iter   = 210000
	saltLen      = 16
	keyLen       = 32
	hashPrefix   = "pbkdf2-sha256"
	MaxLoginFail = 5
	LockWindow   = 10 * time.Minute
)

// HashPassword 生成形如 pbkdf2-sha256$210000$salt$hash 的密码串。
func HashPassword(password string) (string, error) {
	if len([]rune(password)) < 8 {
		return "", errors.New("密码至少 8 位")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	sum := pbkdf2SHA256([]byte(password), salt, pbkdf2Iter, keyLen)
	return fmt.Sprintf("%s$%d$%s$%s", hashPrefix, pbkdf2Iter,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(sum)), nil
}

// VerifyPassword 校验密码；任何解析错误都返回 false。
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashPrefix {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 10000 || iter > 5_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got := pbkdf2SHA256([]byte(password), salt, iter, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// ValidatePassword 检查新密码强度，返回给小白用户看的中文提示。
func ValidatePassword(password, username string) error {
	runes := []rune(password)
	if len(runes) < 8 {
		return errors.New("密码至少 8 位，建议用「字母 + 数字 + 符号」组合")
	}
	if len(runes) > 128 {
		return errors.New("密码过长，请控制在 128 位以内")
	}
	low := strings.ToLower(password)
	if strings.Contains(low, strings.ToLower(username)) && username != "" {
		return errors.New("密码里不要包含用户名")
	}
	weak := []string{"12345678", "123456789", "password", "passw0rd", "qwertyui", "admin123", "11111111", "88888888", "abc12345", "root1234", "hello123", "panel123", "a1234567", "12341234"}
	for _, w := range weak {
		if low == w {
			return errors.New("这个密码太常见了，很容易被撞库，请换一个")
		}
	}
	if isSingleRepeated(low) {
		return errors.New("密码不能是重复字符（如 11111111）")
	}
	return nil
}

func isSingleRepeated(s string) bool {
	if s == "" {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			return false
		}
	}
	return true
}

// pbkdf2SHA256 是 RFC 8018 的标准实现（只支持 SHA-256，够用且无依赖）。
func pbkdf2SHA256(password, salt []byte, iter, keyLen int) []byte {
	hLen := sha256.Size
	numBlocks := (keyLen + hLen - 1) / hLen
	out := make([]byte, 0, numBlocks*hLen)
	var buf [4]byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		_, _ = mac.Write(salt)
		buf[0] = byte(block >> 24)
		buf[1] = byte(block >> 16)
		buf[2] = byte(block >> 8)
		buf[3] = byte(block)
		_, _ = mac.Write(buf[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iter; i++ {
			mac.Reset()
			_, _ = mac.Write(u)
			u = mac.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

// Limiter 是一个「同 IP 连续失败 N 次锁 M 分钟」的登录限流器。
// 内存实现即可：面板重启后清空，攻击者也无法借此获得额外收益。
type Limiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
	stop    chan struct{}
}

type limitEntry struct {
	fails     int
	firstAt   time.Time
	lockedTil time.Time
}

// NewLimiter 创建限流器，并启动清理协程。
func NewLimiter() *Limiter {
	l := &Limiter{entries: map[string]*limitEntry{}, stop: make(chan struct{})}
	go l.cleanup()
	return l
}

// Close 停止清理协程。
func (l *Limiter) Close() { close(l.stop) }

// Allowed 判断该 IP 当前是否允许尝试登录。
func (l *Limiter) Allowed(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[ip]
	if !ok {
		return true, 0
	}
	if time.Now().Before(e.lockedTil) {
		return false, time.Until(e.lockedTil)
	}
	return true, 0
}

// Fail 记录一次失败；达到阈值则锁定。
func (l *Limiter) Fail(ip string) (locked bool, remaining int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	e, ok := l.entries[ip]
	if !ok || now.Sub(e.firstAt) > LockWindow {
		e = &limitEntry{firstAt: now}
		l.entries[ip] = e
	}
	e.fails++
	if e.fails >= MaxLoginFail {
		e.lockedTil = now.Add(LockWindow)
		e.fails = 0
		e.firstAt = now
		return true, 0
	}
	return false, MaxLoginFail - e.fails
}

// Reset 登录成功后清空该 IP 的失败记录。
func (l *Limiter) Reset(ip string) {
	l.mu.Lock()
	delete(l.entries, ip)
	l.mu.Unlock()
}

func (l *Limiter) cleanup() {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-t.C:
			l.mu.Lock()
			now := time.Now()
			for k, e := range l.entries {
				if now.After(e.lockedTil) && now.Sub(e.firstAt) > LockWindow {
					delete(l.entries, k)
				}
			}
			l.mu.Unlock()
		}
	}
}

// NewSessionToken 生成会话明文 token（32 字节）与入库用的哈希。
func NewSessionToken() (token, hash string, err error) {
	token, err = util.RandomToken(32)
	if err != nil {
		return "", "", err
	}
	return token, hashToken(token), nil
}

// HashToken 返回 token 的 SHA-256 十六进制串，供存储层比对。
func HashToken(token string) string { return hashToken(token) }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawStdEncoding.EncodeToString(sum[:])
}

// ClientIP 从请求头推断真实 IP（面板通常直接暴露，取 RemoteAddr 即可；
// 若前面有反向代理，读取 X-Real-IP / X-Forwarded-For 的第一个值）。
func ClientIP(remoteAddr, realIP, forwardedFor string) string {
	if realIP != "" {
		return strings.TrimSpace(realIP)
	}
	if forwardedFor != "" {
		if i := strings.IndexByte(forwardedFor, ','); i >= 0 {
			return strings.TrimSpace(forwardedFor[:i])
		}
		return strings.TrimSpace(forwardedFor)
	}
	if i := strings.LastIndexByte(remoteAddr, ':'); i > 0 {
		return strings.Trim(remoteAddr[:i], "[]")
	}
	return remoteAddr
}
