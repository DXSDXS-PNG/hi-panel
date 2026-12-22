// Package selfupdate implements signed online updates for the panel binary.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/trust"
	"hellopanel/internal/util"
)

const maxManifestBytes = 2 << 20

// Asset describes one downloadable panel binary.
type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest is the signed update payload.
type Manifest struct {
	Schema      int              `json:"schema"`
	Channel     string           `json:"channel"`
	Version     string           `json:"version"`
	MinVersion  string           `json:"min_version"`
	PublishedAt string           `json:"published_at"`
	Notes       string           `json:"notes"`
	Assets      map[string]Asset `json:"assets"`
}

// Status is the persisted state of the latest update attempt.
type Status struct {
	State          string `json:"state"` // idle | downloading | restarting | success | failed
	CurrentVersion string `json:"current_version,omitempty"`
	TargetVersion  string `json:"target_version,omitempty"`
	Message        string `json:"message,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// Manager checks and starts signed panel updates.
type Manager struct {
	url            string
	dataDir        string
	currentVersion string
	client         *http.Client

	mu   sync.Mutex
	busy bool
}

// New creates an update manager.
func New(manifestURL, dataDir, currentVersion string) *Manager {
	return &Manager{
		url: strings.TrimSpace(manifestURL), dataDir: dataDir, currentVersion: strings.TrimSpace(currentVersion),
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

func (m *Manager) statusPath() string { return filepath.Join(m.dataDir, "update-status.json") }

// Status returns the persisted update state.
func (m *Manager) Status() Status {
	var st Status
	data, err := os.ReadFile(m.statusPath())
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if st.State == "" {
		st.State = "idle"
	}
	st.CurrentVersion = m.currentVersion
	return st
}

func (m *Manager) writeStatus(st Status) {
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = os.MkdirAll(m.dataDir, 0o750)
	_ = util.WriteFileAtomic(m.statusPath(), data, 0o600)
}

// LastStatusPath returns the path of the status file (used by the detached helper).
func LastStatusPath(dataDir string) string {
	return filepath.Join(dataDir, "update-status.json")
}

// Check fetches and verifies the update manifest.
func (m *Manager) Check(ctx context.Context) (*Manifest, error) {
	if m.url == "" {
		return nil, errors.New("未配置更新地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url, nil)
	if err != nil {
		return nil, fmt.Errorf("更新地址无效：%w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "HiPanel/"+m.currentVersion)
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("检查更新失败：HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取更新清单失败：%w", err)
	}
	if len(raw) > maxManifestBytes {
		return nil, errors.New("更新清单过大")
	}
	data, err := trust.VerifyEnvelope(raw)
	if err != nil {
		return nil, err
	}
	var man Manifest
	if err := json.Unmarshal(data, &man); err != nil {
		return nil, fmt.Errorf("更新清单格式错误：%w", err)
	}
	if man.Schema != 1 {
		return nil, fmt.Errorf("不支持的更新清单版本：%d", man.Schema)
	}
	if !validVersion(man.Version) {
		return nil, fmt.Errorf("更新版本号无效：%s", man.Version)
	}
	if man.MinVersion != "" && !validVersion(man.MinVersion) {
		return nil, fmt.Errorf("最低版本号无效：%s", man.MinVersion)
	}
	if man.MinVersion != "" && versionLess(m.currentVersion, man.MinVersion) {
		return nil, fmt.Errorf("当前版本 %s 低于最低可升级版本 %s，请先手动升级", m.currentVersion, man.MinVersion)
	}
	key := runtime.GOOS + "-" + runtime.GOARCH
	asset, ok := man.Assets[key]
	if !ok {
		return nil, fmt.Errorf("更新清单未提供当前平台 %s 的安装包", key)
	}
	if err := validateAsset(asset); err != nil {
		return nil, err
	}
	return &man, nil
}

// HasUpdate reports whether the manifest version is newer than this binary.
func (m *Manager) HasUpdate(man *Manifest) bool {
	return man != nil && versionNewer(man.Version, m.currentVersion)
}

// StartApply verifies the manifest and starts a background update. The replacement
// is performed by a detached `hello-panel update-apply` transient systemd unit so
// it survives the panel restart.
func (m *Manager) StartApply(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return errors.New("在线升级仅支持 Linux 服务器")
	}
	if os.Geteuid() != 0 {
		return errors.New("在线升级需要 root 权限")
	}
	m.mu.Lock()
	if m.busy {
		m.mu.Unlock()
		return errors.New("已有升级任务正在运行")
	}
	m.busy = true
	m.mu.Unlock()

	man, err := m.Check(ctx)
	if err != nil {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		return err
	}
	if !m.HasUpdate(man) {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		return errors.New("当前已经是最新版本")
	}
	exe, err := os.Executable()
	if err != nil {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		return fmt.Errorf("无法定位面板程序：%w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if filepath.Base(exe) != "hello-panel" {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		return fmt.Errorf("当前程序 %s 不是由标准安装脚本安装，无法在线替换", exe)
	}
	if path, err := exec.LookPath("systemd-run"); err != nil || path == "" {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		return errors.New("未找到 systemd-run，无法安全重启面板")
	}
	m.writeStatus(Status{State: "downloading", CurrentVersion: m.currentVersion, TargetVersion: man.Version, Message: "正在下载更新…"})
	go m.apply(exe, man)
	return nil
}

func (m *Manager) apply(exe string, man *Manifest) {
	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
	}()
	fail := func(msg string) {
		m.writeStatus(Status{State: "failed", CurrentVersion: m.currentVersion, TargetVersion: man.Version, Message: msg})
	}
	asset := man.Assets[runtime.GOOS+"-"+runtime.GOARCH]
	dir := filepath.Dir(exe)
	source := filepath.Join(dir, ".hello-panel.update-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	cleanup := func() { _ = os.Remove(source) }
	removeSource := true
	defer func() {
		if removeSource {
			cleanup()
		}
	}()
	tmpFile, err := os.CreateTemp(dir, ".hello-panel.download-*")
	if err != nil {
		fail("创建临时文件失败：" + err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()
	defer os.Remove(tmpPath)
	if err := downloadTo(&http.Client{Timeout: 10 * time.Minute}, asset, tmpPath); err != nil {
		fail(err.Error())
		return
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		fail("设置程序权限失败：" + err.Error())
		return
	}
	if err := os.Rename(tmpPath, source); err != nil {
		fail("移动新程序失败：" + err.Error())
		return
	}
	// Verify the downloaded binary can start and reports the expected version.
	verifyCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(verifyCtx, source, "version").CombinedOutput()
	if err != nil {
		fail("新版本自检失败：" + err.Error())
		return
	}
	if !strings.Contains(string(out), man.Version) {
		fail("新版本自检输出的版本不匹配")
		return
	}
	unit := "hello-panel-updater-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	m.writeStatus(Status{State: "restarting", CurrentVersion: m.currentVersion, TargetVersion: man.Version, Message: "正在替换程序并重启面板…"})
	args := []string{
		"--unit=" + unit, "--collect", "--quiet", "--",
		exe, "update-apply",
		"-source", source, "-target", exe, "-service", "hello-panel", "-data-dir", m.dataDir,
	}
	cmd := exec.Command("systemd-run", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		fail("启动更新辅助任务失败：" + strings.TrimSpace(string(out)) + " " + err.Error())
		return
	}
	removeSource = false
}

func downloadTo(client *http.Client, asset Asset, dest string) error {
	u, err := url.Parse(asset.URL)
	if err != nil {
		return fmt.Errorf("更新下载地址无效：%w", err)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return errors.New("更新下载地址必须使用 HTTPS")
	}
	req, err := http.NewRequest(http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "HiPanel-Updater")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("写入更新文件失败：%w", err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, asset.Size+1))
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("下载更新失败：%w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("写入更新文件失败：%w", closeErr)
	}
	if n != asset.Size {
		return fmt.Errorf("更新文件大小不匹配（期望 %d，实际 %d）", asset.Size, n)
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), asset.SHA256) {
		return errors.New("更新文件 SHA256 校验失败")
	}
	return nil
}

func validateAsset(a Asset) error {
	if a.URL == "" || a.Size <= 0 || a.Size > 256<<20 {
		return errors.New("更新安装包信息无效")
	}
	if len(a.SHA256) != 64 {
		return errors.New("更新安装包 SHA256 无效")
	}
	if _, err := hex.DecodeString(a.SHA256); err != nil {
		return errors.New("更新安装包 SHA256 无效")
	}
	return nil
}

var versionRe = regexp.MustCompile(`^[vV]?(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$`)

func validVersion(v string) bool { return versionRe.MatchString(strings.TrimSpace(v)) }

func versionParts(v string) ([3]int, bool) {
	var out [3]int
	m := versionRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return out, false
	}
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func versionLess(a, b string) bool {
	pa, oka := versionParts(a)
	pb, okb := versionParts(b)
	if !oka || !okb {
		return false
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func versionNewer(a, b string) bool { return versionLess(b, a) }

// ApplyHelper is run by `hello-panel update-apply` inside a transient systemd unit.
// It replaces the binary, restarts the service, and rolls back on failure.
func ApplyHelper(source, target, service, dataDir string) error {
	if runtime.GOOS != "linux" {
		return errors.New("update-apply 仅支持 Linux")
	}
	if os.Geteuid() != 0 {
		return errors.New("update-apply 需要 root 权限")
	}
	// Give the HTTP response of the running panel time to flush before it is restarted.
	time.Sleep(1200 * time.Millisecond)
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if filepath.Base(target) != "hello-panel" {
		return errors.New("目标程序名必须是 hello-panel")
	}
	if service == "" || strings.ContainsAny(service, " \t\r\n/") {
		return errors.New("服务名无效")
	}
	st, err := os.Stat(source)
	if err != nil || !st.Mode().IsRegular() {
		return errors.New("更新文件不存在")
	}
	writeFail := func(msg string) error {
		writeHelperStatus(dataDir, "failed", msg)
		return errors.New(msg)
	}
	if err := os.Chmod(source, 0o755); err != nil {
		return writeFail("设置新程序权限失败：" + err.Error())
	}
	backup := target + ".bak"
	if err := copyFile(target, backup, 0o755); err != nil {
		return writeFail("备份旧程序失败：" + err.Error())
	}
	if err := os.Rename(source, target); err != nil {
		return writeFail("替换程序失败：" + err.Error())
	}
	if _, err := runSystemctl("restart", service); err != nil {
		_ = restoreFile(backup, target)
		_, _ = runSystemctl("restart", service)
		return writeFail("重启新版本失败，已恢复旧版本：" + err.Error())
	}
	ok := false
	for i := 0; i < 8; i++ {
		if _, err := runSystemctl("is-active", "--quiet", service); err == nil {
			ok = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !ok {
		_ = restoreFile(backup, target)
		_, _ = runSystemctl("restart", service)
		return writeFail("新版本启动后服务未运行，已恢复旧版本")
	}
	writeHelperStatus(dataDir, "success", "面板已升级并重启完成")
	return nil
}

func runSystemctl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", args...)
	return cmd.CombinedOutput()
}

func writeHelperStatus(dataDir, state, message string) {
	cur := ""
	if data, err := os.ReadFile(filepath.Join(dataDir, "update-status.json")); err == nil {
		var old Status
		if json.Unmarshal(data, &old) == nil {
			cur = old.TargetVersion
		}
	}
	st := Status{State: state, TargetVersion: cur, Message: message, UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	data, _ := json.MarshalIndent(st, "", "  ")
	data = append(data, '\n')
	_ = os.MkdirAll(dataDir, 0o750)
	_ = util.WriteFileAtomic(filepath.Join(dataDir, "update-status.json"), data, 0o600)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func restoreFile(backup, target string) error {
	if err := copyFile(backup, target, 0o755); err != nil {
		return err
	}
	return os.Chmod(target, 0o755)
}
