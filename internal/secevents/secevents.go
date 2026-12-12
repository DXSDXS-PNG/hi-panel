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
	ID        string    `json:"id,omitempty"`
	Time      time.Time `json:"time"`
	Kind      string    `json:"kind"` // login | file | system
	Severity  string    `json:"severity"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail,omitempty"`
	User      string    `json:"user,omitempty"`
	IP        string    `json:"ip,omitempty"`
	Site      string    `json:"site,omitempty"`
	Path      string    `json:"path,omitempty"`
	Analysis  string    `json:"analysis,omitempty"`
	Intrusion bool      `json:"intrusion,omitempty"`
	Analyzed  bool      `json:"analyzed,omitempty"`
	Handled   bool      `json:"handled,omitempty"`
}

type eventState struct {
	Analysis  string    `json:"analysis,omitempty"`
	Intrusion bool      `json:"intrusion,omitempty"`
	Analyzed  bool      `json:"analyzed,omitempty"`
	Handled   bool      `json:"handled,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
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
	Whitelist   int       `json:"whitelist"`
	PausedUntil time.Time `json:"paused_until,omitempty"`
}

type fileInfo struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

type Manager struct {
	mu            sync.Mutex
	eventMu       sync.Mutex
	dir           string
	eventsFile    string
	stateFile     string
	baselineFile  string
	whitelistFile string
	states        map[string]eventState
	roots         func() []Root
	baseline      map[string]fileInfo
	whitelist     []string
	panelMarks    map[string]time.Time
	pausedUntil   time.Time
	status        Status
}

func New(dataDir string) *Manager {
	dir := filepath.Join(dataDir, "security")
	_ = os.MkdirAll(dir, 0o700)
	m := &Manager{
		dir: dir, eventsFile: filepath.Join(dir, "events.jsonl"),
		stateFile:     filepath.Join(dir, "event-state.json"),
		baselineFile:  filepath.Join(dir, "fim-baseline.json"),
		whitelistFile: filepath.Join(dir, "fim-whitelist.json"),
		baseline:      map[string]fileInfo{},
		states:        map[string]eventState{},
		panelMarks:    map[string]time.Time{},
		status:        Status{Enabled: true},
	}
	m.loadBaseline()
	m.loadWhitelist()
	m.loadStates()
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

func (m *Manager) loadStates() {
	data, err := os.ReadFile(m.stateFile)
	if err != nil || len(data) == 0 {
		return
	}
	var st map[string]eventState
	if json.Unmarshal(data, &st) == nil {
		m.states = st
	}
}

func (m *Manager) saveStatesLocked() {
	data, _ := json.MarshalIndent(m.states, "", "  ")
	tmp := m.stateFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, m.stateFile)
	}
}

func eventID(e Event) string {
	sum := sha256.Sum256([]byte(e.Time.String() + "|" + e.Kind + "|" + e.Title + "|" + e.Detail + "|" + e.Path + "|" + e.User + "|" + e.IP))
	return "evt-" + hex.EncodeToString(sum[:8])
}

func (m *Manager) SetAnalysis(id, analysis string, intrusion bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.states[id]
	st.Analysis, st.Intrusion, st.Analyzed = analysis, intrusion, true
	st.UpdatedAt = time.Now()
	m.states[id] = st
	m.saveStatesLocked()
}

func (m *Manager) SetHandled(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.states[id]
	st.Handled = true
	st.UpdatedAt = time.Now()
	m.states[id] = st
	m.saveStatesLocked()
}

func (m *Manager) EventByID(id string) (Event, bool) {
	for _, e := range m.Events(300) {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

func (m *Manager) loadWhitelist() {
	data, err := os.ReadFile(m.whitelistFile)
	if err != nil || len(data) == 0 {
		return
	}
	var list []string
	if json.Unmarshal(data, &list) == nil {
		m.whitelist = list
	}
}

func (m *Manager) saveWhitelistLocked() {
	data, _ := json.MarshalIndent(m.whitelist, "", "  ")
	tmp := m.whitelistFile + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, m.whitelistFile)
	}
}

func (m *Manager) Whitelist() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.whitelist...)
}

func (m *Manager) AddWhitelist(path string) error {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." || path == string(os.PathSeparator) {
		return errors.New("白名单路径不正确")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.whitelist {
		if p == path {
			return nil
		}
	}
	m.whitelist = append(m.whitelist, path)
	m.status.Whitelist = len(m.whitelist)
	m.saveWhitelistLocked()
	return nil
}

// MarkPanel 记录面板自己刚修改过的路径，FIM 扫描时不再对外告警。
func (m *Manager) MarkPanel(paths ...string) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		p = filepath.Clean(strings.TrimSpace(p))
		if p != "" {
			m.panelMarks[p] = now
		}
	}
}

func (m *Manager) markedByPanel(path string) bool {
	for mark, at := range m.panelMarks {
		if time.Since(at) > 10*time.Minute {
			delete(m.panelMarks, mark)
			continue
		}
		if path == mark || strings.HasPrefix(path, strings.TrimRight(mark, string(os.PathSeparator))+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func (m *Manager) whitelisted(path string) bool {
	for _, p := range m.whitelist {
		if path == p || strings.HasPrefix(path, strings.TrimRight(p, string(os.PathSeparator))+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// Quarantine 把疑似文件移动到安全目录，返回隔离后的路径。
func (m *Manager) Quarantine(path string) (string, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" {
		return "", errors.New("路径不正确")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("只能隔离普通文件")
	}
	if !m.pathInRoots(path) {
		return "", errors.New("只能隔离网站目录内的文件")
	}
	destDir := filepath.Join(m.dir, "quarantine", time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(destDir, filepath.Base(path))
	if _, err := os.Stat(dest); err == nil {
		dest = dest + "-" + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	if err := os.Rename(path, dest); err != nil {
		return "", err
	}
	m.MarkPanel(path)
	m.Record(Event{
		Time: time.Now(), Kind: "file", Severity: "critical", Title: "文件已隔离",
		Detail: path + " → " + dest, Path: path,
	})
	return dest, nil
}

func (m *Manager) pathInRoots(path string) bool {
	m.mu.Lock()
	roots := m.roots
	m.mu.Unlock()
	if roots == nil {
		return false
	}
	for _, r := range roots() {
		if r.Site == "system" {
			continue
		}
		p := filepath.Clean(r.Path)
		if path == p || strings.HasPrefix(path, p+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func (m *Manager) Record(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if e.ID == "" {
		e.ID = eventID(e)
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

// RecordFailedLogin 记录失败的密码/验证码尝试；锁定后升级为严重事件。
func (m *Manager) RecordFailedLogin(user, ip string, locked bool) {
	title := "登录失败"
	sev := "info"
	detail := "账号或密码不正确"
	if locked {
		title = "登录失败次数过多"
		sev = "critical"
		detail = "连续失败已触发 10 分钟锁定"
	}
	m.Record(Event{
		Time: time.Now(), Kind: "login", Severity: sev, Title: title,
		Detail: detail, User: user, IP: ip,
	})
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
	m.mu.Lock()
	states := make(map[string]eventState, len(m.states))
	for k, v := range m.states {
		states[k] = v
	}
	m.mu.Unlock()
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		var e Event
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			if e.ID == "" {
				e.ID = eventID(e)
			}
			if st, ok := states[e.ID]; ok {
				e.Analysis, e.Intrusion, e.Analyzed, e.Handled = st.Analysis, st.Intrusion, st.Analyzed, st.Handled
			}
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
	s.Whitelist = len(m.whitelist)
	s.PausedUntil = m.pausedUntil
	return s
}

func (m *Manager) Pause(minutes int) Status {
	if minutes < 5 {
		minutes = 5
	}
	if minutes > 1440 {
		minutes = 1440
	}
	m.mu.Lock()
	m.pausedUntil = time.Now().Add(time.Duration(minutes) * time.Minute)
	m.status.PausedUntil = m.pausedUntil
	m.mu.Unlock()
	m.Record(Event{Time: time.Now(), Kind: "system", Severity: "info", Title: "文件监控已暂停", Detail: fmt.Sprintf("%d 分钟后恢复", minutes)})
	return m.Status()
}

func (m *Manager) Resume() Status {
	m.mu.Lock()
	m.pausedUntil = time.Time{}
	m.status.PausedUntil = time.Time{}
	m.mu.Unlock()
	m.Record(Event{Time: time.Now(), Kind: "system", Severity: "info", Title: "文件监控已恢复"})
	return m.Status()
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
		go startFIMWatcher(ctx, m.roots, func(ctx context.Context) { _, _ = m.Scan(ctx) })
		t := time.NewTicker(60 * time.Second)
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
				if name == ".git" || name == "node_modules" || name == "vendor" || name == "cache" || name == "logs" {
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
	if !first && !time.Now().Before(m.pausedUntil) {
		changes := 0
		for path, cur := range current {
			old, ok := m.baseline[path]
			if ok && old.Hash == cur.Hash {
				continue
			}
			if m.whitelisted(path) || m.markedByPanel(path) {
				continue
			}
			if !ok {
				m.fileEvent(path, "新增文件", cur.Size, rootFor(roots, path))
			} else {
				m.fileEvent(path, "文件被修改", cur.Size, rootFor(roots, path))
			}
			changes++
			if changes >= 30 {
				break
			}
		}
		if changes < 30 {
			for path := range m.baseline {
				if _, ok := current[path]; !ok {
					if m.whitelisted(path) || m.markedByPanel(path) {
						continue
					}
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
	m.status.Whitelist = len(m.whitelist)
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
