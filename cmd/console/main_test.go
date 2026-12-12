package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

type apiClient struct {
	t      *testing.T
	ts     *httptest.Server
	client *http.Client
}

func newAPIClient(t *testing.T, h http.Handler) *apiClient {
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &apiClient{t: t, ts: ts, client: &http.Client{Jar: jar}}
}

func (c *apiClient) csrf() string {
	u, _ := url.Parse(c.ts.URL)
	for _, ck := range c.client.Jar.Cookies(u) {
		if ck.Name == csrfCookie {
			return ck.Value
		}
	}
	return ""
}

func (c *apiClient) do(method, path string, body any, authHeader string) (*http.Response, map[string]any) {
	c.t.Helper()
	var buf *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewBuffer(b)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf() != "" {
		req.Header.Set("X-CSRF-Token", c.csrf())
	}
	if authHeader != "" {
		req.Header.Set("Authorization", "Bearer "+authHeader)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	var payload map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	resp.Body.Close()
	return resp, payload
}

func TestConsoleActivationFlow(t *testing.T) {
	c, err := newConsole(options{
		DataPath:      filepath.Join(t.TempDir(), "state.json"),
		AllowRegister: true,
		SessionDays:   1,
		InstallBase:   "https://dl.example.com",
		PublicURL:     "https://console.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	cli := newAPIClient(t, c.routes())

	resp, body := cli.do(http.MethodPost, "/api/console/register", map[string]any{
		"username": "alice", "password": "ConsolePass!2026",
	}, "")
	if resp.StatusCode != 200 {
		t.Fatalf("register: %d %v", resp.StatusCode, body)
	}

	resp, body = cli.do(http.MethodPost, "/api/console/tokens", map[string]any{}, "")
	if resp.StatusCode != 200 {
		t.Fatalf("token: %d %v", resp.StatusCode, body)
	}
	data := body["data"].(map[string]any)
	token, _ := data["token"].(string)
	command, _ := data["command"].(string)
	if token == "" || command == "" {
		t.Fatalf("missing token/command: %v", data)
	}
	if !bytes.Contains([]byte(command), []byte("--token "+token)) ||
		!bytes.Contains([]byte(command), []byte("--platform https://console.example.com")) {
		t.Fatalf("unexpected install command: %s", command)
	}

	// 未登录的 agent 也可以激活
	resp, body = cli.do(http.MethodPost, "/api/platform/activate", map[string]any{
		"hostname": "web-01", "version": "0.1.0", "os": "linux", "arch": "amd64",
		"ips": []string{"203.0.113.10"}, "listen": "0.0.0.0:8888",
	}, token)
	if resp.StatusCode != 200 {
		t.Fatalf("activate: %d %v", resp.StatusCode, body)
	}
	serverID, _ := body["server_id"].(string)
	agentToken, _ := body["agent_token"].(string)
	if serverID == "" || agentToken == "" {
		t.Fatalf("missing server/agent token: %v", body)
	}

	// 心跳使用长期 token
	resp, body = cli.do(http.MethodPost, "/api/platform/heartbeat", map[string]any{
		"hostname": "web-01", "version": "0.1.0", "os": "linux", "arch": "amd64",
		"ips": []string{"203.0.113.11"}, "listen": "0.0.0.0:8888",
	}, agentToken)
	if resp.StatusCode != 200 {
		t.Fatalf("heartbeat: %d %v", resp.StatusCode, body)
	}

	// 服务器列表
	resp, body = cli.do(http.MethodGet, "/api/console/servers", nil, "")
	if resp.StatusCode != 200 {
		t.Fatalf("servers: %d %v", resp.StatusCode, body)
	}
	items := body["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 server, got %d", len(items))
	}
	srv := items[0].(map[string]any)
	if srv["hostname"] != "web-01" || srv["online"] != true {
		t.Fatalf("unexpected server: %v", srv)
	}

	// 错误 token 心跳应失败
	resp, _ = cli.do(http.MethodPost, "/api/platform/heartbeat", map[string]any{"hostname": "x"}, "wrong-token")
	if resp.StatusCode != 401 {
		t.Fatalf("bad heartbeat token should be 401, got %d", resp.StatusCode)
	}

	// 重复激活：同一激活码返回同一服务器并轮换心跳 token
	resp, body = cli.do(http.MethodPost, "/api/platform/activate", map[string]any{
		"hostname": "web-01", "version": "0.1.1",
	}, token)
	if resp.StatusCode != 200 {
		t.Fatalf("reactivate: %d %v", resp.StatusCode, body)
	}
	if body["server_id"] != serverID {
		t.Fatalf("reactivation should return same server, got %v want %v", body["server_id"], serverID)
	}
	if body["agent_token"] == agentToken || body["agent_token"] == "" {
		t.Fatal("reactivation should rotate agent token")
	}
}

func TestConsoleServesInstallScriptAndBinary(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "hello-panel-linux-amd64")
	if err := os.WriteFile(fake, []byte("fake-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := newConsole(options{
		DataPath: filepath.Join(dir, "state.json"), AllowRegister: true,
		BinaryDir: dir, SessionDays: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(c.routes())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Contains(body, []byte("Hi Panel")) {
		t.Fatalf("install.sh not served: %d", resp.StatusCode)
	}
	if !bytes.Contains(body, []byte("--binary")) {
		t.Fatal("install script should document --binary")
	}

	resp, err = http.Get(ts.URL + "/hello-panel-linux-amd64")
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(bin) != "fake-binary" {
		t.Fatalf("binary not served: %d %q", resp.StatusCode, bin)
	}

	resp, _ = http.Get(ts.URL + "/hello-panel-linux-arm64")
	if resp.StatusCode != 404 {
		t.Fatalf("missing arm64 binary should be 404, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestConsoleRegisterValidation(t *testing.T) {
	c, err := newConsole(options{DataPath: filepath.Join(t.TempDir(), "state.json"), AllowRegister: true, SessionDays: 1})
	if err != nil {
		t.Fatal(err)
	}
	cli := newAPIClient(t, c.routes())
	resp, _ := cli.do(http.MethodPost, "/api/console/register", map[string]any{
		"username": "x", "password": "ConsolePass!2026",
	}, "")
	if resp.StatusCode != 400 {
		t.Fatalf("short username should be rejected, got %d", resp.StatusCode)
	}
	resp, _ = cli.do(http.MethodPost, "/api/console/register", map[string]any{
		"username": "bob", "password": "12345678",
	}, "")
	if resp.StatusCode != 400 {
		t.Fatalf("weak password should be rejected, got %d", resp.StatusCode)
	}
	// 未登录访问服务器列表
	cli2 := newAPIClient(t, c.routes())
	resp, _ = cli2.do(http.MethodGet, "/api/console/servers", nil, "")
	if resp.StatusCode != 401 {
		t.Fatalf("anonymous servers list should be 401, got %d", resp.StatusCode)
	}
}
