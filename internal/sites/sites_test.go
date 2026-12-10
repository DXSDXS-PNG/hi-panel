package sites

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hellopanel/internal/config"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	confD := filepath.Join(dir, "conf.d")
	if err := os.MkdirAll(confD, 0o755); err != nil {
		t.Fatal(err)
	}
	return New(config.Nginx{
		Enabled:   true,
		Binary:    "definitely-not-nginx",
		ConfDir:   dir,
		ConfD:     confD,
		LogDir:    "/var/log/nginx",
		ReloadCmd: "true",
	}, filepath.Join(dir, "wwwroot"), []string{"/"})
}

func TestValidateDomain(t *testing.T) {
	valid := []string{"example.com", "a-b.example.co", "sub.domain.com.cn", "x1.y2.dev"}
	for _, d := range valid {
		if err := ValidateDomain(d); err != nil {
			t.Errorf("domain %q should be valid: %v", d, err)
		}
	}
	invalid := []string{"", "http://example.com", "example", "example..com", "127.0.0.1", "exa mple.com", "-bad.com"}
	for _, d := range invalid {
		if err := ValidateDomain(d); err == nil {
			t.Errorf("domain %q should be invalid", d)
		}
	}
}

func TestValidateRoot(t *testing.T) {
	m := testManager(t)
	if err := m.ValidateRoot("relative/path"); err == nil {
		t.Fatal("relative root must be rejected")
	}
	for _, p := range []string{"/", "/etc", "/usr", "/proc", "/root"} {
		if err := m.ValidateRoot(p); err == nil {
			t.Errorf("system path %q must be rejected", p)
		}
	}
	if err := m.ValidateRoot(filepath.Join(t.TempDir(), "www", "example.com")); err != nil {
		t.Fatalf("normal root rejected: %v", err)
	}
}

func TestRenderStatic(t *testing.T) {
	m := testManager(t)
	out := strings.ReplaceAll(m.Render(Params{
		Domain: "example.com", RootPath: "/www/wwwroot/example.com",
		Type: "static", Template: "wordpress",
	}), "\\", "/")
	for _, want := range []string{
		"listen 80;", "server_name example.com www.example.com;",
		"root /www/wwwroot/example.com;", "try_files $uri $uri/ /index.php?$args;",
		"access_log /var/log/nginx/example.com.log;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered config missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "listen 443") {
		t.Error("static site without SSL must not listen on 443")
	}
}

func TestRenderMultiDomain(t *testing.T) {
	m := testManager(t)
	out := m.Render(Params{
		Domain: "example.com", Domains: []string{"example.com", "www.example.com", "example.cn"},
		RootPath: "/www/wwwroot/example.com", Type: "static", Template: "default",
	})
	if !strings.Contains(out, "server_name example.com www.example.com example.cn;") {
		t.Fatalf("multi-domain server_name missing:\n%s", out)
	}
}

func TestRenderPHPAndProxy(t *testing.T) {
	m := testManager(t)
	php := m.Render(Params{
		Domain: "blog.example.com", RootPath: "/www/wwwroot/blog", Type: "php", Template: "default",
	})
	for _, want := range []string{"location ~ \\.php$", "fastcgi_pass", "SCRIPT_FILENAME"} {
		if !strings.Contains(php, want) {
			t.Errorf("php config missing %q", want)
		}
	}
	proxy := m.Render(Params{
		Domain: "app.example.com", RootPath: "/www/wwwroot/app", Type: "proxy",
		ProxyTo: "http://127.0.0.1:3000",
	})
	for _, want := range []string{"proxy_pass http://127.0.0.1:3000;", "proxy_set_header Host $host;"} {
		if !strings.Contains(proxy, want) {
			t.Errorf("proxy config missing %q", want)
		}
	}
}

func TestRenderSSL(t *testing.T) {
	m := testManager(t)
	out := strings.ReplaceAll(m.Render(Params{
		Domain: "example.com", RootPath: "/www/wwwroot/example.com", Type: "static",
		SSL: true, CertPath: "/etc/hello-panel/certs/example.com/fullchain.pem",
		KeyPath: "/etc/hello-panel/certs/example.com/key.pem",
	}), "\\", "/")
	for _, want := range []string{
		"listen 443 ssl;", "ssl_certificate /etc/hello-panel/certs/example.com/fullchain.pem;",
		"return 301 https://$host$request_uri;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ssl config missing %q", want)
		}
	}
}

func TestTemplates(t *testing.T) {
	ts := Templates()
	if len(ts) < 20 {
		t.Fatalf("expected at least 20 templates, got %d", len(ts))
	}
	for _, tpl := range ts {
		if tpl.Key == "" || tpl.Label == "" {
			t.Errorf("incomplete template: %+v", tpl)
		}
		if tpl.Key != "custom" && tpl.Content == "" {
			t.Errorf("template %s has no content", tpl.Key)
		}
	}
}

func TestRenderCustomRewrite(t *testing.T) {
	m := testManager(t)
	p := Params{
		Domain: "example.com", RootPath: "/www/wwwroot/example.com",
		Type: "static", Template: "custom",
		Rewrite: "rewrite ^/old/(.*)$ /new/$1 last;",
	}
	out := strings.ReplaceAll(m.Render(p), "\\", "/")
	if !strings.Contains(out, "rewrite ^/old/(.*)$ /new/$1 last;") {
		t.Fatalf("custom rewrite missing:\n%s", out)
	}
}

func TestValidateCustomRewriteRequired(t *testing.T) {
	m := testManager(t)
	root := filepath.Join(t.TempDir(), "www", "example.com")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	p := Params{Domain: "example.com", RootPath: root, Type: "static", Template: "custom"}
	if err := m.Validate(p); err == nil {
		t.Fatal("empty custom rewrite must be rejected")
	}
	p.Rewrite = "try_files $uri $uri/ /index.php?$args;"
	if err := m.Validate(p); err != nil {
		t.Fatalf("valid custom rewrite rejected: %v", err)
	}
}

func TestRenderPHPAddr(t *testing.T) {
	m := testManager(t)
	out := strings.ReplaceAll(m.Render(Params{
		Domain: "php.example.com", RootPath: "/www/wwwroot/php.example.com",
		Type: "php", Template: "default", PHPVersion: "8.3", PHPAddr: "127.0.0.1:9001",
	}), "\\", "/")
	if !strings.Contains(out, "fastcgi_pass 127.0.0.1:9001;") {
		t.Fatalf("php addr missing:\n%s", out)
	}
}

func TestValidatePHPAddr(t *testing.T) {
	m := testManager(t)
	root := filepath.Join(t.TempDir(), "www", "php.example.com")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	p := Params{Domain: "php.example.com", RootPath: root, Type: "php", Template: "default", PHPAddr: "8.8.8.8:9001"}
	if err := m.Validate(p); err == nil {
		t.Fatal("non-loopback PHP address must be rejected")
	}
	p.PHPAddr = "127.0.0.1:9001"
	if err := m.Validate(p); err != nil {
		t.Fatalf("valid PHP address rejected: %v", err)
	}
}

func TestScanExistingConfig(t *testing.T) {
	m := testManager(t)
	conf := `server {
    listen 80;
    server_name www.old-site.com old-site.com;
    root /www/wwwroot/old-site.com;
}`
	if err := os.WriteFile(filepath.Join(m.SiteDir(), "old-site.com.conf"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.SiteDir(), "default.conf"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.SiteDir(), "off.conf.disabled"), []byte(`server {
    listen 80;
    server_name off.example.com;
    root /www/wwwroot/off.example.com;
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := m.Scan()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range list {
		if d.Domain == "old-site.com" {
			found = true
			if d.Root != "/www/wwwroot/old-site.com" {
				t.Errorf("unexpected root %q", d.Root)
			}
		}
		if d.Domain == "default" {
			t.Error("default.conf should be skipped")
		}
	}
	if !found {
		t.Fatalf("did not discover old-site.com: %+v", list)
	}
	if len(list) != 2 {
		t.Fatalf("expected old-site.com and off.example.com, got %+v", list)
	}
}

func TestValidateProxyTarget(t *testing.T) {
	m := testManager(t)
	p := Params{Domain: "a.com", RootPath: filepath.Join(t.TempDir(), "a"), Type: "proxy", ProxyTo: "ftp://x"}
	if err := m.Validate(p); err == nil {
		t.Fatal("invalid proxy target must be rejected")
	}
	p.ProxyTo = "http://127.0.0.1:8080"
	if err := m.Validate(p); err != nil {
		t.Fatalf("valid proxy target rejected: %v", err)
	}
}
