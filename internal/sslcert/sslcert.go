// Package sslcert 封装免费 DV 证书的申请与续签（基于 acme.sh，在用户服务器本地执行）。
//
// 重要设计：证书申请必须从用户服务器本地发起，绝不由平台统一代申请，
// 否则所有请求会从平台出口 IP 发出，触发 CA 限流甚至封禁。
package sslcert

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hellopanel/internal/config"
	"hellopanel/internal/svc"
)

// Manager 管理证书生命周期。
type Manager struct {
	cfg     config.Acme
	certDir string
}

// New 创建证书管理器；certDir 存放安装后的 fullchain/key。
func New(cfg config.Acme, certDir string) *Manager {
	return &Manager{cfg: cfg, certDir: certDir}
}

// CertDir 返回证书存放目录。
func (m *Manager) CertDir() string { return m.certDir }

// Available 返回 acme.sh 是否可用与提示。
func (m *Manager) Available() (bool, string) {
	if !m.cfg.Enabled {
		return false, "证书模块未启用（配置 acme.enabled=false）"
	}
	if m.AcmePath() == "" {
		return false, "未检测到 acme.sh，请重新运行面板安装脚本，或在服务器执行：curl https://get.acme.sh | sh -s email=你的邮箱"
	}
	return true, ""
}

// AcmePath 查找 acme.sh 可执行文件。
func (m *Manager) AcmePath() string {
	candidates := []string{}
	if m.cfg.Home != "" {
		candidates = append(candidates, filepath.Join(m.cfg.Home, "acme.sh"))
	}
	candidates = append(candidates, "/root/.acme.sh/acme.sh")
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return svc.Path("acme.sh")
}

// CAFlag 返回 acme.sh 的 --server 参数值。
func (m *Manager) CAFlag() string {
	if strings.TrimSpace(m.cfg.Server) != "" {
		return strings.TrimSpace(m.cfg.Server)
	}
	switch strings.ToLower(strings.TrimSpace(m.cfg.CA)) {
	case "zerossl":
		return "zerossl"
	case "buypass":
		return "buypass"
	case "google":
		return "google"
	case "letsencrypt", "":
		return "letsencrypt"
	default:
		// 允许用户直接填写 ACME 目录 URL
		if strings.HasPrefix(m.cfg.CA, "http") {
			return m.cfg.CA
		}
		return "letsencrypt"
	}
}

// InstallAcme 安装 acme.sh（可选操作，需要服务器能访问外网）。
func (m *Manager) InstallAcme(email string) (string, error) {
	if svc.Path("curl") == "" {
		return "", errors.New("服务器上没有 curl，请先安装：apt install -y curl 或 dnf install -y curl")
	}
	email = strings.TrimSpace(email)
	script := "curl -fsS --max-time 120 https://get.acme.sh | sh"
	if email != "" {
		script += " -s email=" + shellQuote(email)
	}
	res := svc.RunShell(context.Background(), 240*time.Second, script)
	if res.Failed() {
		return res.Stdout + res.Stderr, fmt.Errorf("acme.sh 安装失败：%s", res.Message())
	}
	return res.Stdout + res.Stderr, nil
}

// Issue 申请单域名证书。
func (m *Manager) Issue(domain, method, webroot string) (certPath, keyPath string, expire time.Time, log string, err error) {
	return m.IssueDomains([]string{domain}, method, webroot)
}

// IssueDomains 申请一张包含多个域名（SAN）的证书，第一个域名作为主域名。
func (m *Manager) IssueDomains(domains []string, method, webroot string) (certPath, keyPath string, expire time.Time, log string, err error) {
	return m.IssueDomainsTo("", domains, method, webroot)
}

// IssueDomainsTo 申请证书，但把证书文件安装到 target 域名目录。
// 用于站点证书：即使只勾选了附加域名，证书文件也统一放在站点主域名目录下。
func (m *Manager) IssueDomainsTo(target string, domains []string, method, webroot string) (certPath, keyPath string, expire time.Time, log string, err error) {
	if ok, msg := m.Available(); !ok {
		return "", "", time.Time{}, "", errors.New(msg)
	}
	if method != "" && method != "http01" {
		return "", "", time.Time{}, "", errors.New("v1 仅支持 HTTP-01 验证（DNS-01 需要 DNS API 密钥，将在后续版本提供）")
	}
	seen := map[string]bool{}
	var names []string
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		names = append(names, d)
	}
	if len(names) == 0 {
		return "", "", time.Time{}, "", errors.New("至少需要一个域名")
	}
	acmeDomain := names[0]
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = acmeDomain
	}
	if webroot == "" {
		webroot = m.cfg.Webroot
	}
	if st, err := os.Stat(webroot); err != nil || !st.IsDir() {
		return "", "", time.Time{}, "", fmt.Errorf("网站根目录不存在：%s，请先创建站点", webroot)
	}
	acme := m.AcmePath()
	acmeHome := m.cfg.Home
	if acmeHome == "" {
		acmeHome = "/root/.acme.sh"
	}
	_ = os.Truncate(filepath.Join(acmeHome, "acme.sh.log"), 0)
	args := []string{"--issue"}
	for _, d := range names {
		args = append(args, "-d", d)
	}
	args = append(args,
		"-w", webroot,
		"--keylength", "ec-256",
		"--server", m.CAFlag(),
		"--log",
		"--force",
	)
	if m.cfg.Email != "" && strings.EqualFold(m.CAFlag(), "zerossl") {
		// ZeroSSL 需要先注册账号（幂等）
		reg := svc.Run(context.Background(), 60*time.Second, acme,
			"--register-account", "-m", m.cfg.Email, "--server", m.CAFlag())
		if reg.Failed() {
			log += "注册 ZeroSSL 账号： " + reg.Message() + "\n"
		}
	}
	res := svc.Run(context.Background(), 300*time.Second, acme, args...)
	log += redactAcme(res.Stdout + res.Stderr)
	if res.Failed() {
		return "", "", time.Time{}, log, fmt.Errorf("证书申请失败：%s", acmeHint(res.Stdout+res.Stderr))
	}

	dir := filepath.Join(m.certDir, target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", time.Time{}, log, err
	}
	certPath = filepath.Join(dir, "fullchain.pem")
	keyPath = filepath.Join(dir, "key.pem")
	reloadCmd := "true"
	if svc.Path("nginx") != "" {
		reloadCmd = "nginx -s reload"
	}
	install := svc.Run(context.Background(), 60*time.Second, acme,
		"--install-cert", "-d", acmeDomain, "--ecc",
		"--key-file", keyPath,
		"--fullchain-file", certPath,
		"--reloadcmd", reloadCmd)
	log += redactAcme(install.Stdout + install.Stderr)
	if install.Failed() {
		return "", "", time.Time{}, log, fmt.Errorf("证书已签发，但安装到面板目录失败：%s", install.Message())
	}
	_ = os.Chmod(keyPath, 0o600)
	expire, err = ReadExpiry(certPath)
	if err != nil {
		return certPath, keyPath, time.Time{}, log, err
	}
	return certPath, keyPath, expire, log, nil
}

// Renew 续签单域名证书。force=true 时忽略 30 天剩余期限限制。
func (m *Manager) Renew(domain string, force bool) (log string, expire time.Time, err error) {
	return m.RenewDomains(domain, []string{domain}, force)
}

// RenewDomains 续签多域名证书；target 是证书文件安装目录，domains 是证书第一域名（acme 标识）。
func (m *Manager) RenewDomains(target string, domains []string, force bool) (log string, expire time.Time, err error) {
	if ok, msg := m.Available(); !ok {
		return "", time.Time{}, errors.New(msg)
	}
	seen := map[string]bool{}
	var names []string
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		names = append(names, d)
	}
	if len(names) == 0 {
		return "", time.Time{}, errors.New("证书域名列表为空")
	}
	acmeDomain := names[0]
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = acmeDomain
	}
	acme := m.AcmePath()
	args := []string{"--renew", "-d", acmeDomain, "--ecc"}
	if force {
		args = append(args, "--force")
	}
	res := svc.Run(context.Background(), 300*time.Second, acme, args...)
	log += redactAcme(res.Stdout + res.Stderr)
	if res.Failed() {
		return log, time.Time{}, fmt.Errorf("续签失败：%s", acmeHint(res.Stdout+res.Stderr))
	}
	// 续签后重新安装一次，确保面板目录里是最新证书
	certPath := filepath.Join(m.certDir, target, "fullchain.pem")
	keyPath := filepath.Join(m.certDir, target, "key.pem")
	install := svc.Run(context.Background(), 60*time.Second, acme,
		"--install-cert", "-d", acmeDomain, "--ecc",
		"--key-file", keyPath, "--fullchain-file", certPath,
		"--reloadcmd", "nginx -s reload")
	log += redactAcme(install.Stdout + install.Stderr)
	if install.Failed() {
		return log, time.Time{}, fmt.Errorf("续签成功但安装证书失败：%s", install.Message())
	}
	expire, err = ReadExpiry(certPath)
	return log, expire, err
}

// ReadExpiry 读取证书到期时间（取第一个证书）。
func ReadExpiry(path string) (time.Time, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, err
	}
	for {
		block, rest := pem.Decode(b)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return time.Time{}, fmt.Errorf("证书解析失败：%w", err)
			}
			return cert.NotAfter, nil
		}
		b = rest
	}
	return time.Time{}, errors.New("证书文件中没有找到证书内容")
}

// ReadCertInfo 返回证书域名与到期时间，用于展示。
func ReadCertInfo(path string) (names []string, expire time.Time, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, time.Time{}, errors.New("证书格式不正确")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, time.Time{}, err
	}
	names = append(names, cert.DNSNames...)
	if len(names) == 0 && cert.Subject.CommonName != "" {
		names = append(names, cert.Subject.CommonName)
	}
	return names, cert.NotAfter, nil
}

// TLSConfig 加载证书，供面板自身 HTTPS 或校验使用。
func TLSConfig(certPath, keyPath string) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, nil
}

// DomainPointsHere 粗略检测域名是否解析到本机（多个 IP 时只做提示，不阻断申请）。
func DomainPointsHere(domain string) (bool, []string, []string) {
	remote, err := net.LookupHost(domain)
	if err != nil {
		return false, nil, localIPs()
	}
	local := localIPs()
	set := map[string]bool{}
	for _, ip := range local {
		set[ip] = true
	}
	for _, ip := range remote {
		if set[ip] {
			return true, remote, local
		}
	}
	return false, remote, local
}

func localIPs() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				if v4 := ipnet.IP.To4(); v4 != nil {
					out = append(out, v4.String())
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// LocalIPs 返回本机所有 IPv4 地址（用于自签证书 SAN 与平台上报）。
func LocalIPs() []string { return localIPs() }

// CAOptions 返回前端可选的 CA 列表。
func CAOptions() []map[string]string {
	return []map[string]string{
		{"value": "letsencrypt", "label": "Let's Encrypt（推荐）", "note": "全球通用，90 天有效期，自动续签"},
		{"value": "zerossl", "label": "ZeroSSL", "note": "Let's Encrypt 限流时的备选，需要邮箱注册"},
		{"value": "buypass", "label": "Buypass", "note": "北欧 CA，部分环境可用"},
	}
}

// acmeHint 把 acme.sh 的常见英文错误翻译成小白能看懂的提示。
func acmeHint(output string) string {
	low := strings.ToLower(output)
	switch {
	case strings.Contains(low, "dns problem"), strings.Contains(low, "nxdomain"):
		return "域名解析失败。请先到域名服务商把域名 A 记录解析到这台服务器的公网 IP，等待 5 分钟后再试"
	case strings.Contains(low, "connection reset"), strings.Contains(low, "econnreset"):
		return "CA 验证连接被重置：可能是安全组、云防火墙、WAF 拦截了境外验证节点，或 80 端口没有对全网开放。请检查安全组 / 宝塔防火墙 / WAF，必要时换一个 CA 或域名"
	case strings.Contains(low, "retryafter="), strings.Contains(low, "too many pending"):
		return "CA 暂时限制了该域名的验证（返回了较长的重试时间）。请稍后重试，或换一个域名 / 证书机构"
	case strings.Contains(low, "timeout"), strings.Contains(low, "connection refused"):
		return "CA 无法访问你的网站。请检查：① 安全组是否放行 80 端口 ② 网站是否能正常打开 ③ 域名解析是否生效"
	case strings.Contains(low, "too many"), strings.Contains(low, "rate limit"):
		return "CA 申请过于频繁被限流。Let's Encrypt 同一组域名每周最多 5 张重复证书，请稍后再试或换一个域名"
	case strings.Contains(low, "unauthorized"), strings.Contains(low, "invalid response"):
		return "验证文件无法访问。请确认网站根目录正确、80 端口未拦截，并且没有开启强制 HTTPS 跳转"
	case strings.Contains(low, "port 80"), strings.Contains(low, "cannot listen"):
		return "80 端口被占用。请先停掉占用 80 端口的程序，或让网站正常监听 80 端口后再申请"
	case strings.Contains(low, "no such file"):
		return "服务器缺少必要组件，请确认网站根目录存在、acme.sh 已正确安装"
	}
	last := lastLines(output, 3)
	if last != "" {
		return "申请失败：" + last
	}
	return "申请失败，请查看下方详细日志"
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.TrimSpace(strings.Join(lines, "；"))
	if len(out) > 400 {
		out = out[:400]
	}
	return out
}

// redactAcme 去掉日志里可能出现的邮箱等个人信息。
func redactAcme(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.Contains(l, "ACCOUNT_EMAIL") || strings.Contains(l, "ACCOUNT_KEY_PATH") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// FormatDaysLeft 返回剩余天数（向下取整，最少 0）。
func FormatDaysLeft(expire time.Time) int {
	if expire.IsZero() {
		return 0
	}
	d := int(time.Until(expire).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}
