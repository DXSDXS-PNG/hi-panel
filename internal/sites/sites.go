// Package sites 负责 Nginx 站点的创建、修改、启停与配置校验。
//
// 所有写操作遵循「先备份 → 写临时配置 → nginx -t → 失败回滚 → 成功 reload」，
// 保证用户不会因为一个错误配置把整台服务器的网站打挂。
package sites

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/config"
	"hellopanel/internal/svc"
	"hellopanel/internal/util"
)

// Params 是创建一个站点所需的参数。
type Params struct {
	Domain     string
	Domains    []string // 主域名 + 附加域名；为空时自动带 www
	RootPath   string
	Type       string // static | php | proxy
	ProxyTo    string
	PHPVersion string
	PHPAddr    string // 非空时使用 TCP 地址，例如 127.0.0.1:9001
	Template   string // default | wordpress | thinkphp | laravel | custom ...
	Rewrite    string // location / 内的伪静态规则；为空时用模板内容
	SSL        bool
	CertPath   string
	KeyPath    string
	Custom     string
	Remark     string
}

// Status 是 Nginx 的总体状态。
type Status struct {
	Installed   bool     `json:"installed"`
	Version     string   `json:"version"`
	Mode        string   `json:"mode"` // debian | confd | unknown
	ConfDir     string   `json:"conf_dir"`
	TestOK      bool     `json:"test_ok"`
	TestError   string   `json:"test_error,omitempty"`
	PHPVersions []string `json:"php_versions"`
	Running     bool     `json:"running"`
}

// Template 是伪静态模板。
type Template struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Desc    string `json:"desc"`
	Content string `json:"content"`
}

// Discovered 是扫描到的已有 Nginx 配置。
type Discovered struct {
	Domain   string `json:"domain"`
	Root     string `json:"root"`
	ConfPath string `json:"conf_path"`
	Enabled  bool   `json:"enabled"`
}

// Manager 管理 Nginx 站点配置。
type Manager struct {
	cfg     config.Nginx
	webRoot string
	allowed []string
}

// New 创建站点管理器。
func New(cfg config.Nginx, webRoot string, allowedRoots []string) *Manager {
	return &Manager{cfg: cfg, webRoot: webRoot, allowed: allowedRoots}
}

// NginxAvailable 返回 nginx 是否可用及错误信息。
func (m *Manager) NginxAvailable() (bool, string) {
	if !m.cfg.Enabled {
		return false, "站点管理功能未启用（配置文件 nginx.enabled=false）"
	}
	if svc.Path(m.cfg.Binary) == "" {
		return false, "未检测到 Nginx。请先在服务器上执行：apt install -y nginx 或 dnf install -y nginx"
	}
	return true, ""
}

// Mode 返回配置目录布局：debian（sites-available）/ confd（conf.d）。
func (m *Manager) Mode() string {
	if m.cfg.SitesAvailable != "" {
		if st, err := os.Stat(m.cfg.SitesAvailable); err == nil && st.IsDir() {
			return "debian"
		}
	}
	if m.cfg.ConfD != "" {
		if st, err := os.Stat(m.cfg.ConfD); err == nil && st.IsDir() {
			return "confd"
		}
	}
	if st, err := os.Stat(m.cfg.ConfDir); err == nil && st.IsDir() {
		if _, err := os.Stat(filepath.Join(m.cfg.ConfDir, "sites-available")); err == nil {
			return "debian"
		}
		return "confd"
	}
	return "unknown"
}

// SiteDir 返回站点配置文件所在目录。
func (m *Manager) SiteDir() string {
	if m.Mode() == "debian" {
		return m.cfg.SitesAvailable
	}
	if m.cfg.ConfD != "" {
		return m.cfg.ConfD
	}
	return filepath.Join(m.cfg.ConfDir, "conf.d")
}

// EnabledPath 返回站点启用链接 / 文件名。
func (m *Manager) EnabledPath(domain string) string {
	if m.Mode() == "debian" {
		return filepath.Join(m.cfg.SitesEnabled, domain+".conf")
	}
	return "" // conf.d 模式通过重命名启停
}

// ConfPath 返回站点配置文件路径。
func (m *Manager) ConfPath(domain string) string {
	return filepath.Join(m.SiteDir(), domain+".conf")
}

// DefaultRoot 返回域名的默认网站根目录。
func (m *Manager) DefaultRoot(domain string) string {
	if strings.TrimSpace(m.webRoot) == "" {
		return "/www/wwwroot/" + domain
	}
	return filepath.Join(m.webRoot, domain)
}

// Status 返回 Nginx 当前状态。
func (m *Manager) Status() Status {
	st := Status{ConfDir: m.cfg.ConfDir, Mode: m.Mode()}
	if svc.Path(m.cfg.Binary) != "" {
		st.Installed = true
		res := svc.Run(context.Background(), 10*time.Second, m.cfg.Binary, "-v")
		// nginx -v 把版本写到 stderr
		v := strings.TrimSpace(res.Stderr)
		if v == "" {
			v = strings.TrimSpace(res.Stdout)
		}
		st.Version = strings.TrimPrefix(v, "nginx version: ")
	}
	st.PHPVersions = DetectPHP()
	if st.Installed {
		if err := m.Test(); err != nil {
			st.TestOK = false
			st.TestError = err.Error()
		} else {
			st.TestOK = true
		}
		if svc.HasSystemd() {
			res := svc.Run(context.Background(), 10*time.Second, "systemctl", "is-active", "nginx")
			st.Running = strings.TrimSpace(res.Stdout) == "active"
		}
	}
	return st
}

// Test 执行 nginx -t。
func (m *Manager) Test() error {
	if svc.Path(m.cfg.Binary) == "" {
		return errors.New("未检测到 Nginx")
	}
	res := svc.Run(context.Background(), 20*time.Second, m.cfg.Binary, "-t")
	if res.Failed() {
		msg := res.Message()
		if msg == "" {
			msg = "Nginx 配置检查未通过"
		}
		return errors.New(msg)
	}
	return nil
}

// Reload 重载 Nginx。
func (m *Manager) Reload() error {
	if svc.Path(m.cfg.Binary) == "" {
		return errors.New("未检测到 Nginx")
	}
	res := svc.RunShell(context.Background(), 30*time.Second, m.cfg.ReloadCmd)
	if res.Failed() {
		return errors.New("Nginx 重载失败：" + res.Message())
	}
	return nil
}

var domainRe = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// ValidateDomain 校验域名格式。
func ValidateDomain(domain string) error {
	domain = strings.TrimSpace(strings.ToLower(domain))
	if domain == "" {
		return errors.New("请填写域名")
	}
	if len(domain) > 253 {
		return errors.New("域名过长")
	}
	if !domainRe.MatchString(domain) {
		return errors.New("域名格式不正确，例如：example.com（不要带 http:// 或路径）")
	}
	if net.ParseIP(domain) != nil {
		return errors.New("请填写域名而不是 IP；IP 证书支持有限")
	}
	if strings.Contains(domain, "..") || strings.HasPrefix(domain, ".") {
		return errors.New("域名格式不正确")
	}
	return nil
}

// ValidateRoot 校验网站根目录：绝对路径、不在系统关键目录内。
func (m *Manager) ValidateRoot(root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("网站目录必须是绝对路径，例如 /www/wwwroot/example.com")
	}
	root = filepath.Clean(root)
	if root == "/" || root == "/etc" || root == "/usr" || root == "/bin" || root == "/sbin" ||
		root == "/boot" || root == "/dev" || root == "/proc" || root == "/sys" || root == "/root" {
		return errors.New("不能把系统关键目录用作网站根目录")
	}
	return nil
}

// Validate 校验建站参数。
func (m *Manager) Validate(p Params) error {
	if err := ValidateDomain(p.Domain); err != nil {
		return err
	}
	for _, d := range siteNames(p) {
		if err := ValidateDomain(d); err != nil {
			return err
		}
	}
	if err := m.ValidateRoot(p.RootPath); err != nil {
		return err
	}
	switch p.Type {
	case "static", "html", "other", "php", "proxy", "java", "node", "go", "python", "dotnet":
	case "":
		p.Type = "static"
	default:
		return errors.New("不支持的网站项目类型")
	}
	if p.Type == "proxy" || isAppType(p.Type) {
		if !proxyRe.MatchString(strings.TrimSpace(p.ProxyTo)) {
			return errors.New("项目地址格式不正确，例如 http://127.0.0.1:3000")
		}
	}
	if p.Template == "" {
		p.Template = "default"
	}
	if _, ok := templateMap()[p.Template]; !ok {
		return errors.New("不支持的伪静态模板")
	}
	if strings.ContainsAny(p.Custom, "\x00") {
		return errors.New("自定义配置包含非法字符")
	}
	if strings.TrimSpace(p.PHPAddr) != "" {
		host, port, err := net.SplitHostPort(strings.TrimSpace(p.PHPAddr))
		if err != nil || (host != "127.0.0.1" && host != "localhost") || port == "" {
			return errors.New("PHP 运行地址必须是 127.0.0.1:端口")
		}
	}
	if strings.ContainsAny(p.Rewrite, "\x00") {
		return errors.New("伪静态规则包含非法字符")
	}
	if len(p.Rewrite) > 64<<10 {
		return errors.New("伪静态规则过长")
	}
	if p.Template == "custom" && strings.TrimSpace(p.Rewrite) == "" {
		return errors.New("选择「自定义」时请填写伪静态规则")
	}
	return nil
}

var proxyRe = regexp.MustCompile(`^https?://[a-zA-Z0-9\.\-_\[\]:]+(:\d{1,5})?(/[^\s]*)?$`)

func isAppType(t string) bool {
	switch t {
	case "java", "node", "go", "python", "dotnet":
		return true
	}
	return false
}

// siteNames 返回 Nginx server_name 使用的域名列表。
func siteNames(p Params) []string {
	primary := strings.ToLower(strings.TrimSpace(p.Domain))
	out := []string{primary}
	seen := map[string]bool{primary: true}
	for _, d := range p.Domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(p.Domains) == 0 && !strings.HasPrefix(primary, "www.") {
		w := "www." + primary
		if !seen[w] {
			out = append(out, w)
		}
	}
	return out
}

// Render 生成站点配置文本。
func (m *Manager) Render(p Params) string {
	domain := strings.ToLower(strings.TrimSpace(p.Domain))
	names := strings.Join(siteNames(p), " ")
	var b strings.Builder
	b.WriteString("# 由 Hi Panel生成 · " + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString("# 如需手改，请在面板中编辑，面板会先做 nginx -t 校验再加载\n\n")

	if p.SSL && p.CertPath != "" && p.KeyPath != "" {
		b.WriteString("server {\n")
		b.WriteString("    listen 80;\n    listen [::]:80;\n")
		b.WriteString("    server_name " + names + ";\n")
		b.WriteString("    return 301 https://$host$request_uri;\n")
		b.WriteString("}\n\n")
	}

	b.WriteString("server {\n")
	if p.SSL && p.CertPath != "" && p.KeyPath != "" {
		b.WriteString("    listen 443 ssl;\n    listen [::]:443 ssl;\n")
		b.WriteString("    ssl_certificate " + p.CertPath + ";\n")
		b.WriteString("    ssl_certificate_key " + p.KeyPath + ";\n")
		b.WriteString("    ssl_protocols TLSv1.2 TLSv1.3;\n")
		b.WriteString("    ssl_ciphers HIGH:!aNULL:!MD5;\n")
		b.WriteString("    ssl_session_cache shared:SSL:10m;\n")
		b.WriteString("    ssl_session_timeout 10m;\n")
	} else {
		b.WriteString("    listen 80;\n    listen [::]:80;\n")
	}
	b.WriteString("    server_name " + names + ";\n")
	b.WriteString("    root " + filepath.Clean(p.RootPath) + ";\n")
	b.WriteString("    index index.html index.htm index.php;\n")
	b.WriteString("    access_log " + filepath.Join(m.cfg.LogDir, domain+".log") + ";\n")
	b.WriteString("    error_log " + filepath.Join(m.cfg.LogDir, domain+".error.log") + ";\n\n")
	b.WriteString("    client_max_body_size 100m;\n\n")

	if p.Type == "proxy" || isAppType(p.Type) {
		b.WriteString("    location / {\n")
		b.WriteString("        proxy_pass " + strings.TrimSpace(p.ProxyTo) + ";\n")
		b.WriteString("        proxy_http_version 1.1;\n")
		b.WriteString("        proxy_set_header Host $host;\n")
		b.WriteString("        proxy_set_header X-Real-IP $remote_addr;\n")
		b.WriteString("        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n")
		b.WriteString("        proxy_set_header X-Forwarded-Proto $scheme;\n")
		b.WriteString("        proxy_set_header Upgrade $http_upgrade;\n")
		b.WriteString("        proxy_set_header Connection \"upgrade\";\n")
		b.WriteString("        proxy_read_timeout 300s;\n")
		b.WriteString("    }\n")
	} else {
		content := templateMap()[p.Template].Content
		if strings.TrimSpace(p.Rewrite) != "" {
			content = p.Rewrite
		}
		b.WriteString("    location / {\n")
		b.WriteString(indent(content, "        "))
		b.WriteString("    }\n")
		if p.Template == "default" {
			b.WriteString("\n    location ~ /\\.ht {\n        deny all;\n    }\n")
		}
	}

	if p.Type == "php" {
		sock := m.phpSocket(p.PHPVersion)
		if strings.TrimSpace(p.PHPAddr) != "" {
			sock = strings.TrimSpace(p.PHPAddr)
		}
		b.WriteString("\n    location ~ \\.php$ {\n")
		b.WriteString("        try_files $uri =404;\n")
		b.WriteString("        include fastcgi_params;\n")
		b.WriteString("        fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;\n")
		b.WriteString("        fastcgi_pass " + sock + ";\n")
		b.WriteString("        fastcgi_index index.php;\n")
		b.WriteString("    }\n")
	}

	if strings.TrimSpace(p.Custom) != "" {
		b.WriteString("\n    # ---- 自定义配置 ----\n")
		b.WriteString(indent(strings.TrimRight(p.Custom, "\n"), "    "))
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		lines[i] = prefix + lines[i]
	}
	out := strings.Join(lines, "\n")
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

func (m *Manager) phpSocket(version string) string {
	sockets := phpSockets()
	if version != "" {
		if p, ok := sockets[version]; ok {
			return "unix:" + p
		}
	}
	if len(sockets) > 0 {
		keys := make([]string, 0, len(sockets))
		for v := range sockets {
			keys = append(keys, v)
		}
		sort.Slice(keys, func(i, j int) bool { return versionLess(keys[j], keys[i]) })
		return "unix:" + sockets[keys[0]]
	}
	if version != "" {
		return "unix:/run/php/php" + version + "-fpm.sock"
	}
	return "127.0.0.1:9000"
}

// DetectPHP 返回服务器上已安装的 PHP-FPM 版本（新 → 旧）。
func DetectPHP() []string {
	sockets := phpSockets()
	out := make([]string, 0, len(sockets))
	for v := range sockets {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		return versionLess(out[j], out[i])
	})
	return out
}

// phpSockets 汇总常见 PHP-FPM socket 布局：
// Debian/Ubuntu、RHEL 系、以及宝塔的 /tmp/php-cgi-83.sock。
func phpSockets() map[string]string {
	out := map[string]string{}
	add := func(version, path string) {
		if version == "" || path == "" {
			return
		}
		if _, exists := out[version]; !exists {
			out[version] = path
		}
	}
	for _, p := range glob("/run/php/php*-fpm.sock") {
		v := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "php"), "-fpm.sock")
		add(v, p)
	}
	for _, p := range glob("/tmp/php-cgi-*.sock") {
		digits := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "php-cgi-"), ".sock")
		if len(digits) >= 2 {
			add(digits[:1]+"."+digits[1:], p)
		}
	}
	for _, p := range glob("/run/php-fpm/*.sock") {
		add(phpVersionFromBinary(), p)
	}
	return out
}

func phpVersionFromBinary() string {
	res := svc.Run(context.Background(), 3*time.Second, "php-fpm", "-v")
	re := regexp.MustCompile(`PHP\s+([0-9]+\.[0-9]+)`)
	if m := re.FindStringSubmatch(res.Stdout + " " + res.Stderr); len(m) == 2 {
		return m[1]
	}
	return "default"
}

func glob(pattern string) []string {
	matches, _ := filepath.Glob(pattern)
	return matches
}

func versionLess(a, b string) bool {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, _ := strconv.Atoi(pa[i])
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na < nb
		}
	}
	return len(pa) < len(pb)
}

func templateMap() map[string]Template {
	return map[string]Template{
		"default": {
			Key: "default", Label: "普通静态站点", Desc: "适合纯 HTML / Vue / React 打包后的静态文件",
			Content: "try_files $uri $uri/ =404;",
		},
		"spa": {
			Key: "spa", Label: "单页应用（Vue / React）", Desc: "所有前端路由回退到 index.html",
			Content: "try_files $uri $uri/ /index.html;",
		},
		"wordpress": {
			Key: "wordpress", Label: "WordPress", Desc: "经典 WordPress 伪静态规则",
			Content: "try_files $uri $uri/ /index.php?$args;",
		},
		"wp2": {
			Key: "wp2", Label: "WordPress（无参数模式）", Desc: "部分 WordPress 主题/插件兼容写法",
			Content: "if (!-e $request_filename) {\n    rewrite ^ /index.php last;\n}",
		},
		"thinkphp": {
			Key: "thinkphp", Label: "ThinkPHP", Desc: "ThinkPHP 3/5/6 兼容写法",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?s=$1 last;\n    break;\n}",
		},
		"laravel": {
			Key: "laravel", Label: "Laravel / Lumen", Desc: "Laravel 官方推荐规则",
			Content: "try_files $uri $uri/ /index.php?$query_string;",
		},
		"typecho": {
			Key: "typecho", Label: "Typecho", Desc: "Typecho 地址重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php$1 last;\n}",
		},
		"zblog": {
			Key: "zblog", Label: "Z-Blog", Desc: "Z-Blog PHP 伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"emlog": {
			Key: "emlog", Label: "Emlog", Desc: "Emlog 地址重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"drupal": {
			Key: "drupal", Label: "Drupal", Desc: "Drupal 7/8/9/10 兼容",
			Content: "try_files $uri $uri/ /index.php?$query_string;",
		},
		"discuz": {
			Key: "discuz", Label: "Discuz!", Desc: "Discuz! 论坛常见伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^([^\\.]*)/topic-(.+)\\.html$ $1/portal.php?mod=topic&topic=$2 last;\n    rewrite ^([^\\.]*)/article-([0-9]+)-([0-9]+)\\.html$ $1/portal.php?mod=view&aid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/forum-(\\w+)-([0-9]+)\\.html$ $1/forum.php?mod=forumdisplay&fid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/thread-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ $1/forum.php?mod=viewthread&tid=$2&extra=page%3D$4&page=$3 last;\n    rewrite ^([^\\.]*)/space-(username|uid)-(.+)\\.html$ $1/home.php?mod=space&$2=$3 last;\n    rewrite ^([^\\.]*)/([a-z]+)\\.html$ $1/$2.php last;\n}",
		},
		"discuzx": {
			Key: "discuzx", Label: "Discuz! X", Desc: "Discuz! X 系列论坛常见伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^([^\\.]*)/topic-(.+)\\.html$ $1/portal.php?mod=topic&topic=$2 last;\n    rewrite ^([^\\.]*)/article-([0-9]+)-([0-9]+)\\.html$ $1/portal.php?mod=view&aid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/forum-(\\w+)-([0-9]+)\\.html$ $1/forum.php?mod=forumdisplay&fid=$2&page=$3 last;\n    rewrite ^([^\\.]*)/thread-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ $1/forum.php?mod=viewthread&tid=$2&extra=page%3D$4&page=$3 last;\n    rewrite ^([^\\.]*)/space-(username|uid)-(.+)\\.html$ $1/home.php?mod=space&$2=$3 last;\n    rewrite ^([^\\.]*)/([a-z]+)\\.html$ $1/$2.php last;\n}",
		},
		"dedecms": {
			Key: "dedecms", Label: "DedeCMS（织梦）", Desc: "DedeCMS 列表/内容页伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^/plus/list-([0-9]+)\\.html$ /plus/list.php?tid=$1 last;\n    rewrite ^/plus/list-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ /plus/list.php?tid=$1&totalresult=$2&PageNo=$3 last;\n    rewrite ^/plus/view-([0-9]+)-([0-9]+)\\.html$ /plus/view.php?arcID=$1&pageno=$2 last;\n    rewrite ^/plus/view-([0-9]+)\\.html$ /plus/view.php?aid=$1 last;\n}",
		},
		"phpcms": {
			Key: "phpcms", Label: "PHPCMS", Desc: "PHPCMS v9 常见伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^/content-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ /index.php?m=content&c=index&a=show&catid=$2&id=$1&page=$3 last;\n    rewrite ^/show-([0-9]+)-([0-9]+)-([0-9]+)\\.html$ /index.php?m=content&c=index&a=show&catid=$2&id=$1&page=$3 last;\n    rewrite ^/list-([0-9]+)-([0-9]+)\\.html$ /index.php?m=content&c=index&a=lists&catid=$1&page=$2 last;\n}",
		},
		"ecshop": {
			Key: "ecshop", Label: "ECShop", Desc: "ECShop 商品/分类/文章页伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^/category-([0-9]+)-([0-9]+)\\.html$ /category.php?id=$1&page=$2 last;\n    rewrite ^/goods-([0-9]+)\\.html$ /goods.php?id=$1 last;\n    rewrite ^/article-([0-9]+)\\.html$ /article.php?id=$1 last;\n}",
		},
		"pbootcms": {
			Key: "pbootcms", Label: "PbootCMS", Desc: "PbootCMS 官方推荐写法",
			Content: "if (!-e $request_filename) {\n    rewrite ^/(.*)$ /index.php?/$1 last;\n}",
		},
		"niushop": {
			Key: "niushop", Label: "Niushop", Desc: "Niushop 商城伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php?s=/$1 last;\n}",
		},
		"maccms": {
			Key: "maccms", Label: "苹果CMS（MacCMS）", Desc: "MacCMS v10 通用入口重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"seacms": {
			Key: "seacms", Label: "海洋CMS（SeaCMS）", Desc: "SeaCMS 通用入口重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"sablog": {
			Key: "sablog", Label: "Sablog", Desc: "Sablog 博客通用入口重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"dbshop": {
			Key: "dbshop", Label: "DBShop", Desc: "DBShop 商城通用入口重写",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /index.php/$1 last;\n}",
		},
		"edusoho": {
			Key: "edusoho", Label: "EduSoho", Desc: "EduSoho 网校系统伪静态",
			Content: "if (!-e $request_filename) {\n    rewrite ^(.*)$ /app.php/$1 last;\n}",
		},
		"custom": {
			Key: "custom", Label: "自定义（在下方编辑）", Desc: "自己编写 location / 内的 Nginx 规则",
			Content: "",
		},
	}
}

// Templates 返回全部伪静态模板。
func Templates() []Template {
	keys := []string{
		"default", "spa", "wordpress", "wp2", "thinkphp", "laravel",
		"typecho", "zblog", "emlog", "drupal", "discuz", "discuzx",
		"dedecms", "phpcms", "ecshop", "pbootcms", "niushop", "maccms",
		"seacms", "sablog", "dbshop", "edusoho", "custom",
	}
	m := templateMap()
	out := make([]Template, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

// Create 创建站点：建目录 → 写配置 → 启用 → 校验 → 重载；失败自动回滚。
func (m *Manager) Create(p Params) (string, error) {
	if ok, msg := m.NginxAvailable(); !ok {
		return "", errors.New(msg)
	}
	if err := m.Validate(p); err != nil {
		return "", err
	}
	p.Domain = strings.ToLower(strings.TrimSpace(p.Domain))
	p.RootPath = filepath.Clean(p.RootPath)
	confPath := m.ConfPath(p.Domain)
	if _, err := os.Stat(confPath); err == nil {
		return "", errors.New("该域名的站点配置已存在：" + confPath)
	}
	if err := os.MkdirAll(p.RootPath, 0o755); err != nil {
		return "", fmt.Errorf("创建网站目录失败：%w", err)
	}
	if strings.TrimSpace(p.PHPAddr) != "" {
		// Docker PHP 镜像里的 www-data 固定为 UID/GID 1000；让网站目录可写，
		// 否则 WordPress 等程序无法上传文件。
		_ = os.Chown(p.RootPath, 1000, 1000)
		_ = os.Chmod(p.RootPath, 0o775)
	}
	if err := os.MkdirAll(m.SiteDir(), 0o755); err != nil {
		return "", fmt.Errorf("Nginx 配置目录不可写：%w", err)
	}
	content := m.Render(p)
	// 恢复 .bak（如果之前人工留过）
	if err := util.WriteFileAtomic(confPath, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("写入配置失败：%w", err)
	}
	created := []string{confPath}
	link := m.EnabledPath(p.Domain)
	if link != "" {
		_ = os.MkdirAll(filepath.Dir(link), 0o755)
		if err := os.Symlink(confPath, link); err != nil && !os.IsExist(err) {
			_ = os.Remove(confPath)
			return "", fmt.Errorf("启用站点失败：%w", err)
		}
		created = append(created, link)
	}
	if err := m.Test(); err != nil {
		for _, f := range created {
			_ = os.Remove(f)
		}
		return "", fmt.Errorf("Nginx 配置校验失败，已回滚：%s", err.Error())
	}
	if err := m.Reload(); err != nil {
		return confPath, err
	}
	return confPath, nil
}

// Update 修改站点配置（域名不可改，改域名请删了重建）。
func (m *Manager) Update(p Params) error {
	if ok, msg := m.NginxAvailable(); !ok {
		return errors.New(msg)
	}
	p.Domain = strings.ToLower(strings.TrimSpace(p.Domain))
	if err := ValidateDomain(p.Domain); err != nil {
		return err
	}
	if err := m.ValidateRoot(p.RootPath); err != nil {
		return err
	}
	confPath := m.ConfPath(p.Domain)
	backup, backupErr := os.ReadFile(confPath)
	if backupErr != nil {
		return errors.New("站点配置不存在：" + confPath)
	}
	content := m.Render(p)
	if err := util.WriteFileAtomic(confPath, []byte(content), 0o644); err != nil {
		return err
	}
	if err := m.Test(); err != nil {
		_ = util.WriteFileAtomic(confPath, backup, 0o644)
		return fmt.Errorf("Nginx 配置校验失败，已恢复原配置：%s", err.Error())
	}
	return m.Reload()
}

// WriteRaw 直接保存用户手改的配置内容，带校验与回滚。
func (m *Manager) WriteRaw(domain, content string) error {
	if ok, msg := m.NginxAvailable(); !ok {
		return errors.New(msg)
	}
	if err := ValidateDomain(domain); err != nil {
		return err
	}
	confPath := m.ConfPath(domain)
	backup, err := os.ReadFile(confPath)
	if err != nil {
		return errors.New("站点配置不存在")
	}
	if err := util.WriteFileAtomic(confPath, []byte(content), 0o644); err != nil {
		return err
	}
	if err := m.Test(); err != nil {
		_ = util.WriteFileAtomic(confPath, backup, 0o644)
		return fmt.Errorf("Nginx 配置校验失败，已恢复原配置：%s", err.Error())
	}
	return m.Reload()
}

// ReadRaw 读取原始站点配置。
func (m *Manager) ReadRaw(domain string) (string, error) {
	b, err := os.ReadFile(m.ConfPath(domain))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("站点配置不存在，可能已被手动删除")
		}
		return "", err
	}
	return string(b), nil
}

// Delete 删除站点配置并重载；removeRoot 为 true 时同时删除网站目录。
func (m *Manager) Delete(domain string, removeRoot bool, rootPath string) error {
	if ok, msg := m.NginxAvailable(); !ok {
		return errors.New(msg)
	}
	domain = strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateDomain(domain); err != nil {
		return err
	}
	confPath := m.ConfPath(domain)
	backup, err := os.ReadFile(confPath)
	if err != nil {
		return errors.New("站点配置不存在，可能已被手动删除")
	}
	link := m.EnabledPath(domain)
	linkExisted := false
	if link != "" {
		if _, statErr := os.Lstat(link); statErr == nil {
			linkExisted = true
			_ = os.Remove(link)
		}
	}
	if err := os.Remove(confPath); err != nil {
		return err
	}
	if err := m.Test(); err != nil {
		// 回滚：恢复配置与启用链接，避免「删了站点导致 Nginx 整体不可用」
		_ = util.WriteFileAtomic(confPath, backup, 0o644)
		if link != "" && linkExisted {
			_ = os.Symlink(confPath, link)
		}
		return fmt.Errorf("删除后 Nginx 配置校验失败，已恢复原站点：%s", err.Error())
	}
	if err := m.Reload(); err != nil {
		return err
	}
	if removeRoot && rootPath != "" {
		if err := m.ValidateRoot(rootPath); err == nil {
			if err := os.RemoveAll(filepath.Clean(rootPath)); err != nil {
				return fmt.Errorf("站点已删除，但网站目录清理失败：%w", err)
			}
		}
	}
	return nil
}

// Toggle 启用 / 停用站点。
func (m *Manager) Toggle(domain string, enabled bool) error {
	if ok, msg := m.NginxAvailable(); !ok {
		return errors.New(msg)
	}
	domain = strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateDomain(domain); err != nil {
		return err
	}
	confPath := m.ConfPath(domain)
	link := m.EnabledPath(domain)
	rollback := func() {}
	if link != "" {
		if enabled {
			_ = os.MkdirAll(filepath.Dir(link), 0o755)
			if _, err := os.Lstat(link); err == nil {
				return nil
			}
			if err := os.Symlink(confPath, link); err != nil {
				return fmt.Errorf("启用失败：%w", err)
			}
			rollback = func() { _ = os.Remove(link) }
		} else {
			if err := os.Remove(link); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("停用失败：%w", err)
			}
			rollback = func() { _ = os.Symlink(confPath, link) }
		}
	} else {
		// conf.d 模式：改扩展名
		disabled := confPath + ".disabled"
		if enabled {
			if _, err := os.Stat(disabled); err == nil {
				if err := os.Rename(disabled, confPath); err != nil {
					return err
				}
				rollback = func() { _ = os.Rename(confPath, disabled) }
			}
		} else {
			if err := os.Rename(confPath, disabled); err != nil {
				return err
			}
			rollback = func() { _ = os.Rename(disabled, confPath) }
		}
	}
	if err := m.Test(); err != nil {
		rollback()
		return fmt.Errorf("Nginx 配置校验失败，已恢复原状态：%s", err.Error())
	}
	return m.Reload()
}

// IsEnabled 判断站点当前是否启用。
func (m *Manager) IsEnabled(domain string) bool {
	if link := m.EnabledPath(domain); link != "" {
		_, err := os.Lstat(link)
		return err == nil
	}
	_, err := os.Stat(m.ConfPath(domain))
	return err == nil
}

// Scan 扫描已有配置，便于用户把服务器上原有的站点导入面板。
func (m *Manager) Scan() ([]Discovered, error) {
	dir := m.SiteDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读取 Nginx 配置目录失败：%w", err)
	}
	var out []Discovered
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || (!strings.HasSuffix(name, ".conf") && !strings.HasSuffix(name, ".conf.disabled")) {
			continue
		}
		full := filepath.Join(dir, name)
		b, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		text := string(b)
		domains := parseServerNames(text)
		roots := parseRoots(text)
		enabled := strings.HasSuffix(name, ".conf")
		if strings.HasPrefix(name, "default") || name == "nginx.conf" {
			continue
		}
		for _, d := range domains {
			d = strings.TrimPrefix(d, "www.")
			out = append(out, Discovered{
				Domain: d, Root: first(roots), ConfPath: full, Enabled: enabled,
			})
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out, nil
}

var (
	serverNameRe = regexp.MustCompile(`(?m)^\s*server_name\s+([^;]+);`)
	rootRe       = regexp.MustCompile(`(?m)^\s*root\s+([^;]+);`)
)

func parseServerNames(text string) []string {
	var out []string
	for _, m := range serverNameRe.FindAllStringSubmatch(stripComments(text), -1) {
		for _, n := range strings.Fields(m[1]) {
			n = strings.TrimSpace(n)
			if n != "" && n != "_" && !strings.Contains(n, "$") {
				out = append(out, n)
			}
		}
	}
	return out
}

func parseRoots(text string) []string {
	var out []string
	for _, m := range rootRe.FindAllStringSubmatch(stripComments(text), -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func stripComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if idx := strings.Index(l, "#"); idx >= 0 {
			lines[i] = l[:idx]
		}
	}
	return strings.Join(lines, "\n")
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}
