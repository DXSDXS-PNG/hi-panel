package api

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hellopanel/internal/config"
	"hellopanel/internal/store"
)

type testEnv struct {
	t       *testing.T
	srv     *Server
	ts      *httptest.Server
	client  *http.Client
	cfg     *config.Config
	fileDir string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Listen = "127.0.0.1:0"
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.StatePath = filepath.Join(cfg.DataDir, "state.json")
	cfg.WebRoot = filepath.Join(dir, "www")
	fileDir := filepath.Join(dir, "files")
	cfg.AllowedRoots = []string{fileDir}
	cfg.MaxUploadMB = 10
	cfg.SessionHours = 1
	cfg.TLS = config.TLS{Mode: "off"}
	cfg.Nginx = config.Nginx{
		Enabled: false, Binary: "definitely-not-nginx",
		ConfDir: filepath.Join(dir, "nginx"), LogDir: filepath.Join(dir, "nginxlog"),
	}
	cfg.Acme = config.Acme{Enabled: false, CA: "letsencrypt", Home: filepath.Join(dir, "acme")}
	cfg.Platform = config.Platform{}

	for _, d := range []string{cfg.DataDir, cfg.WebRoot, fileDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	aud, err := store.NewAuditor(filepath.Join(cfg.DataDir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(&cfg, filepath.Join(dir, "config.json"), st, aud, "test-version", "test-build")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	jar, _ := cookiejar.New(nil)
	t.Cleanup(func() {
		ts.Close()
		srv.Close()
	})
	return &testEnv{t: t, srv: srv, ts: ts, client: &http.Client{Jar: jar}, cfg: &cfg, fileDir: fileDir}
}

func (e *testEnv) do(method, path string, body any, csrf bool, extraHeaders map[string]string) (*http.Response, map[string]any) {
	e.t.Helper()
	var buf *bytes.Buffer
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		buf = bytes.NewBuffer(b)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, buf)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-CSRF-Token", e.csrf())
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	return resp, payload
}

func (e *testEnv) csrf() string {
	u, _ := url.Parse(e.ts.URL)
	for _, c := range e.client.Jar.Cookies(u) {
		if c.Name == "hp_csrf" {
			return c.Value
		}
	}
	return ""
}

func (e *testEnv) setup() {
	e.t.Helper()
	resp, body := e.do(http.MethodPost, "/api/auth/setup", map[string]any{
		"username": "admin", "password": "TestPassw0rd!x",
	}, false, nil)
	if resp.StatusCode != 200 {
		e.t.Fatalf("setup failed: %d %v", resp.StatusCode, body)
	}
	if e.csrf() == "" {
		e.t.Fatal("setup should issue csrf cookie")
	}
}

func TestSetupAndMe(t *testing.T) {
	env := newTestEnv(t)
	_, meta := env.do(http.MethodGet, "/api/meta", nil, false, nil)
	data := meta["data"].(map[string]any)
	if data["needs_setup"] != true {
		t.Fatalf("fresh panel should need setup: %v", data)
	}

	resp, body := env.do(http.MethodPost, "/api/auth/setup", map[string]any{
		"username": "admin", "password": "12345678",
	}, false, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("weak password should be rejected: %d %v", resp.StatusCode, body)
	}

	env.setup()
	resp, body = env.do(http.MethodGet, "/api/auth/me", nil, false, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("me failed: %d %v", resp.StatusCode, body)
	}
	user := body["data"].(map[string]any)["user"].(map[string]any)
	if user["username"] != "admin" {
		t.Fatalf("unexpected user %v", user)
	}

	_, meta = env.do(http.MethodGet, "/api/meta", nil, false, nil)
	if meta["data"].(map[string]any)["needs_setup"] != false {
		t.Fatal("needs_setup should be false after setup")
	}
}

func TestCSRFProtection(t *testing.T) {
	env := newTestEnv(t)
	env.setup()
	dir := filepath.Join(env.fileDir, "a")
	resp, _ := env.do(http.MethodPost, "/api/files/mkdir", map[string]any{"path": dir}, false, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("write without csrf must be 403, got %d", resp.StatusCode)
	}
	resp, body := env.do(http.MethodPost, "/api/files/mkdir", map[string]any{"path": dir}, true, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("write with csrf failed: %d %v", resp.StatusCode, body)
	}
	resp, _ = env.do(http.MethodPost, "/api/files/mkdir", map[string]any{"path": dir + "2"}, true,
		map[string]string{"X-CSRF-Token": "wrong"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong csrf must be 403, got %d", resp.StatusCode)
	}
}

func TestFilesAPI(t *testing.T) {
	env := newTestEnv(t)
	env.setup()

	path := filepath.Join(env.fileDir, "site")
	if resp, body := env.do(http.MethodPost, "/api/files/mkdir", map[string]any{"path": path}, true, nil); resp.StatusCode != 200 {
		t.Fatalf("mkdir: %d %v", resp.StatusCode, body)
	}
	if resp, body := env.do(http.MethodPost, "/api/files/write", map[string]any{
		"path": filepath.Join(path, "index.html"), "content": "<h1>hello</h1>",
	}, true, nil); resp.StatusCode != 200 {
		t.Fatalf("write: %d %v", resp.StatusCode, body)
	}

	resp, body := env.do(http.MethodGet, "/api/files?path="+url.QueryEscape(path), nil, false, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %v", resp.StatusCode, body)
	}
	entries := body["data"].(map[string]any)["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	resp, body = env.do(http.MethodGet, "/api/files/read?path="+url.QueryEscape(filepath.Join(path, "index.html")), nil, false, nil)
	if resp.StatusCode != 200 || !strings.Contains(body["data"].(map[string]any)["content"].(string), "hello") {
		t.Fatalf("read: %d %v", resp.StatusCode, body)
	}

	// 上传
	var mp bytes.Buffer
	w := multipart.NewWriter(&mp)
	_ = w.WriteField("path", path)
	fw, _ := w.CreateFormFile("file", "upload.txt")
	_, _ = fw.Write([]byte("upload-body"))
	_ = w.Close()
	req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/files/upload", &mp)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-CSRF-Token", env.csrf())
	upResp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer upResp.Body.Close()
	if upResp.StatusCode != 200 {
		t.Fatalf("upload failed: %d", upResp.StatusCode)
	}

	// 删除需要二次确认
	resp, _ = env.do(http.MethodPost, "/api/files/delete", map[string]any{
		"paths": []string{filepath.Join(path, "upload.txt")}, "confirm": false,
	}, true, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("delete without confirm must fail, got %d", resp.StatusCode)
	}
	resp, body = env.do(http.MethodPost, "/api/files/delete", map[string]any{
		"paths": []string{path}, "confirm": true,
	}, true, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("delete: %d %v", resp.StatusCode, body)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("directory should be removed")
	}

	// 数据目录不可访问
	resp, _ = env.do(http.MethodGet, "/api/files?path="+url.QueryEscape(env.cfg.DataDir), nil, false, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("data dir must be forbidden, got %d", resp.StatusCode)
	}
}

func TestLogoutInvalidatesSession(t *testing.T) {
	env := newTestEnv(t)
	env.setup()
	resp, body := env.do(http.MethodPost, "/api/auth/logout", map[string]any{}, true, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("logout: %d %v", resp.StatusCode, body)
	}
	resp, _ = env.do(http.MethodGet, "/api/system/overview", nil, false, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session should be invalid after logout, got %d", resp.StatusCode)
	}
}

func TestOverview(t *testing.T) {
	env := newTestEnv(t)
	env.setup()
	resp, body := env.do(http.MethodGet, "/api/system/overview", nil, false, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("overview: %d %v", resp.StatusCode, body)
	}
	data := body["data"].(map[string]any)
	snap, ok := data["snapshot"].(map[string]any)
	if !ok || snap["hostname"] == "" {
		t.Fatalf("snapshot missing: %v", data)
	}
	if _, ok := snap["mem"].(map[string]any); !ok {
		t.Fatalf("memory metrics missing: %v", snap)
	}
	if _, ok := data["history"].([]any); !ok {
		t.Fatalf("history missing: %v", data)
	}
}

func TestLoginRateLimit(t *testing.T) {
	env := newTestEnv(t)
	env.setup()
	env.do(http.MethodPost, "/api/auth/logout", map[string]any{}, true, nil)
	// 使用不带 Cookie 的客户端，避免已有会话影响
	raw := &http.Client{}
	last := 0
	for i := 0; i < 6; i++ {
		req, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/api/auth/login",
			bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := raw.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		last = resp.StatusCode
		if i < 4 && resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, resp.StatusCode)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("after 5 failures expected 429, got %d", last)
	}
}

func TestStaticAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Get(env.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("index: %d", resp.StatusCode)
	}
	if !strings.Contains(body.String(), "Hi Panel") {
		t.Fatal("index page should contain panel name")
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "connect-src 'self' ws://") {
		t.Fatalf("unexpected CSP: %s", csp)
	}
	resp2, _ := http.Get(env.ts.URL + "/api/does-not-exist")
	if resp2.StatusCode != 404 {
		t.Fatalf("unknown api should be 404, got %d", resp2.StatusCode)
	}
	resp2.Body.Close()
}

func TestSelfSignedCertificate(t *testing.T) {
	certPEM, keyPEM, err := GenerateSelfSigned([]string{"panel.example.com", "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	if len(keyPEM) == 0 {
		t.Fatal("empty private key")
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("cert pem decode failed")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(cert.NotAfter) < 24*time.Hour {
		t.Fatal("certificate should be valid for a while")
	}
	foundDNS, foundIP := false, false
	for _, n := range cert.DNSNames {
		if n == "panel.example.com" {
			foundDNS = true
		}
	}
	for _, ip := range cert.IPAddresses {
		if ip.String() == "192.0.2.10" {
			foundIP = true
		}
	}
	if !foundDNS || !foundIP {
		t.Fatalf("SAN missing: dns=%v ip=%v", cert.DNSNames, cert.IPAddresses)
	}

	dir := t.TempDir()
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	if err := EnsureSelfSigned(certPath, keyPath, []string{"localhost"}); err != nil {
		t.Fatal(err)
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		t.Fatalf("generated cert/key not loadable: %v", err)
	}
	// 第二次调用不应重新生成
	before, _ := os.Stat(keyPath)
	time.Sleep(10 * time.Millisecond)
	if err := EnsureSelfSigned(certPath, keyPath, []string{"localhost"}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(keyPath)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("valid certificate should not be regenerated")
	}
}
