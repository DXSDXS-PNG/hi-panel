// Package secevents 记录安全事件，并对站点目录做轻量文件完整性巡检。
package secevents

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Event struct {
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"` // login | file | system
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail,omitempty"`
	User     string    `json:"user,omitempty"`
	IP       string    `json:"ip,omitempty"`
	Site     string    `json:"site,omitempty"`
	Path     string    `json:"path,omitempty"`
}

type Root struct {
	Path string
	Site string
}

type Status struct {
	Enabled     bool      `json:"enabled"`
	LastScan    time.Time `json:"last_scan,omitempty"`
	Files       int       `json:"files"`
	Changes     int       `json:"changes"`
	HasBaseline bool      `json:"has_baseline"`
}

type fileInfo struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

type Manager struct {
	mu           sync.Mutex
	eventMu      sync.Mutex
	dir          string
	eventsFile   string
	baselineFile string
	roots        func() []Root
	baseline     map[string]fileInfo
	status       Status
}

func New(dataDir string) *Manager {
	dir := filepath.Join(dataDir, "security")
	_ = os.MkdirAll(dir, 0o700)
	m := &Manager{
		dir: dir, eventsFile: filepath.Join(dir, "events.jsonl"),
		baselineFile: filepath.Join(dir, "fim-baseline.json"),
		baseline:     map[string]fileInfo{},
		status:       Status{Enabled: true},
	}
	m.loadBaseline()
	return m
}

func (m *Manager) loadBaseline() {
	data, err := os.ReadFile(m.baselineFile)
	if err != nil || len(data) == 0 {
		return
	}
	var b map[string]fileInfo
	if json.Unmarshal(data, &b) == nil && len(b) > 0 {
		m.baseline = b
		m.status.HasBaseline = true
	}
}

func (m *Manager) saveBaseline(b map[string]fileInfo) {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return
	}
	tmp := m.baselineFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, m.baselineFile)
	}
}

func (m *Manager) Record(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if e.Severity == "" {
		e.Severity = "info"
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	m.eventMu.Lock()
	defer m.eventMu.Unlock()
	f, err := os.OpenFile(m.eventsFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
}

func (m *Manager) RecordLogin(user, ip, ua, previousIP string) {
	now := time.Now()
	if previousIP != "" && previousIP != ip {
		m.Record(Event{
			Time: now, Kind: "login", Severity: "warning", User: user, IP: ip,
			Title:  "新的登录 IP",
			Detail: "上次登录 IP：" + previousIP + "；本次：" + ip + "；" + shortUA(ua),
		})
	}
	if now.Hour() < 7 || now.Hour() >= 23 {
		m.Record(Event{
			Time: now, Kind: "login", Severity: "info", User: user, IP: ip,
			Title:  "非工作时间登录",
			Detail: "登录时间：" + now.Format("2006-01-02 15:04:05"),
		})
	}
}

func shortUA(ua string) string {
	ua = strings.TrimSpace(ua)
	if len(ua) > 120 {
		return ua[:120]
	}
	return ua
}

func (m *Manager) Events(limit int) []Event {
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	f, err := os.Open(m.eventsFile)
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	out := make([]Event, 0, limit)
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		var e Event
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.status
	s.HasBaseline = len(m.baseline) > 0
	return s
}

func (m *Manager) Start(ctx context.Context, roots func() []Root) {
	m.mu.Lock()
	m.roots = roots
	m.mu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		_, _ = m.Scan(context.Background())
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_, _ = m.Scan(context.Background())
			}
		}
	}()
}

// Scan 对比基线并记录变更，随后把基线更新为当前状态，避免重复告警。
func (m *Manager) Scan(ctx context.Context) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.roots == nil {
		return m.status, nil
	}
	roots := m.roots()
	current := map[string]fileInfo{}
	fileCount := 0
	for _, root := range roots {
		select {
		case <-ctx.Done():
			return m.status, ctx.Err()
		default:
		}
		rootPath := filepath.Clean(root.Path)
		if rootPath == "" {
			continue
		}
		if st, err := os.Stat(rootPath); err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(rootPath, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "vendor" || name == "cache" || name == "tmp" || name == "logs" {
					if path != rootPath {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if fileCount >= 20000 {
				return errors.New("文件数量超过扫描上限")
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return nil
			}
			h := sha256.New()
			_, _ = io.Copy(h, f)
			_ = f.Close()
			current[path] = fileInfo{Hash: hex.EncodeToString(h.Sum(nil)), Size: info.Size()}
			fileCount++
			return nil
		})
	}
	first := !m.status.HasBaseline && len(m.baseline) == 0
	if !first {
		changes := 0
		for path, cur := range current {
			old, ok := m.baseline[path]
			if !ok {
				m.fileEvent(path, "新增文件", cur.Size, rootFor(roots, path))
				changes++
			} else if old.Hash != cur.Hash {
				m.fileEvent(path, "文件被修改", cur.Size, rootFor(roots, path))
				changes++
			}
			if changes >= 30 {
				break
			}
		}
		if changes < 30 {
			for path := range m.baseline {
				if _, ok := current[path]; !ok {
					m.fileEvent(path, "文件被删除", 0, rootFor(roots, path))
					changes++
					if changes >= 30 {
						break
					}
				}
			}
		}
		m.status.Changes = changes
	}
	m.baseline = current
	m.status.Files = fileCount
	m.status.HasBaseline = true
	m.status.LastScan = time.Now()
	m.saveBaseline(current)
	return m.status, nil
}

func rootFor(roots []Root, path string) string {
	best := ""
	site := ""
	for _, r := range roots {
		p := filepath.Clean(r.Path)
		if path == p || strings.HasPrefix(path, p+string(os.PathSeparator)) {
			if len(p) > len(best) {
				best, site = p, r.Site
			}
		}
	}
	return site
}

func (m *Manager) fileEvent(path, title string, size int64, site string) {
	ext := strings.ToLower(filepath.Ext(path))
	base := strings.ToLower(filepath.Base(path))
	sev := "warning"
	if ext == ".php" || ext == ".phtml" || ext == ".phar" || ext == ".jsp" || ext == ".asp" || ext == ".aspx" ||
		base == ".user.ini" || base == ".htaccess" || strings.Contains(strings.ToLower(path), "/uploads/") {
		sev = "critical"
	}
	detail := path
	if size > 0 {
		detail += "（" + humanSize(size) + "）"
	}
	m.Record(Event{
		Time: time.Now(), Kind: "file", Severity: sev, Title: title,
		Detail: detail, Site: site, Path: path,
	})
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n) / 1024
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
