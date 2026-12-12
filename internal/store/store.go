// Package store 提供面板的轻量持久化。
//
// 设计取舍：v1 使用单文件 JSON（原子写入、0600）保存用户 / 站点 / 证书 / 计划任务，
// 而不是 SQLite。原因是 agent 必须做到「单二进制、零依赖、交叉编译」，
// 而 SQLite 驱动要么依赖 cgo、要么引入较大的第三方包；本面板的数据规模
// （几十条记录）用 JSON 完全够用，且便于用户备份与排查。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/util"
)

// User 面板账号。密码只保存 PBKDF2 哈希。
type User struct {
	ID           string     `json:"id"`
	Username     string     `json:"username"`
	PwdHash      string     `json:"pwd_hash"`
	Role         string     `json:"role"` // admin
	MustChange   bool       `json:"must_change_pwd"`
	CreatedAt    time.Time  `json:"created_at"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`
	LastLoginIP  string     `json:"last_login_ip,omitempty"`
	FailedCount  int        `json:"failed_count,omitempty"`
	LockedUntil  *time.Time `json:"locked_until,omitempty"`
	TOTPSecret   string     `json:"totp_secret,omitempty"`
	TOTPEnabled  bool       `json:"totp_enabled,omitempty"`
	TOTPLastStep int64      `json:"totp_last_step,omitempty"`
	Recovery     []string   `json:"recovery_hashes,omitempty"`
}

// Session 登录会话。Cookie 中是明文 token，这里只存 SHA-256。
type Session struct {
	TokenHash string    `json:"token_hash"`
	UserID    string    `json:"user_id"`
	CSRF      string    `json:"csrf"`
	IP        string    `json:"ip"`
	UA        string    `json:"ua"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	LastSeen  time.Time `json:"last_seen"`
}

// Site 一个 Nginx 站点。
type Site struct {
	ID             string    `json:"id"`
	Domain         string    `json:"domain"`
	Domains        []string  `json:"domains,omitempty"` // 主域名 + 附加域名
	RootPath       string    `json:"root_path"`
	ConfPath       string    `json:"conf_path"`
	Type           string    `json:"type"` // static | php | proxy
	ProxyTo        string    `json:"proxy_to,omitempty"`
	PHPVersion     string    `json:"php_version,omitempty"`
	PHPAddr        string    `json:"php_addr,omitempty"` // 例如 127.0.0.1:9001（Docker PHP-FPM）
	DBContainer    string    `json:"db_container,omitempty"`
	DBName         string    `json:"db_name,omitempty"`
	BackupExcludes []string  `json:"backup_excludes,omitempty"`
	Template       string    `json:"template,omitempty"` // wordpress | thinkphp | laravel | custom ...
	Rewrite        string    `json:"rewrite,omitempty"`  // location / 内的伪静态规则（覆盖模板）
	Custom         string    `json:"custom,omitempty"`   // 用户自定义 Nginx 指令
	SSL            bool      `json:"ssl"`
	Enabled        bool      `json:"enabled"`
	Imported       bool      `json:"imported,omitempty"` // 从已有 Nginx 配置导入，只读，面板不改写原文件
	Remark         string    `json:"remark,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// Cert 一张已申请的证书及其续签状态。
type Cert struct {
	Domain    string     `json:"domain"`
	Domains   []string   `json:"domains,omitempty"` // 证书覆盖的域名（SAN）
	CA        string     `json:"ca"`
	Method    string     `json:"method"` // http01 | dns01
	IssuedAt  time.Time  `json:"issued_at"`
	ExpireAt  time.Time  `json:"expire_at"`
	AutoRenew bool       `json:"auto_renew"`
	FailCount int        `json:"fail_count"`
	LastError string     `json:"last_error,omitempty"`
	CertPath  string     `json:"cert_path"`
	KeyPath   string     `json:"key_path"`
	LastTryAt *time.Time `json:"last_try_at,omitempty"`
}

// Task 计划任务（写入 /etc/cron.d/hello-panel）。
type Task struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Cron      string     `json:"cron"`
	Command   string     `json:"command"`
	Enabled   bool       `json:"enabled"`
	CreatedAt time.Time  `json:"created_at"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
}

// Settings 面板运行期设置。
type Settings struct {
	InstalledAt   time.Time `json:"installed_at"`
	PlatformBound bool      `json:"platform_bound"`
	PlatformID    string    `json:"platform_server_id,omitempty"`
	Notice        string    `json:"notice,omitempty"`
	LastCertCheck time.Time `json:"last_cert_check"`
	DNSNames      []string  `json:"dns_names,omitempty"`
}

// Backup 是站点备份记录。
type Backup struct {
	ID           string    `json:"id"`
	SiteID       string    `json:"site_id"`
	Site         string    `json:"site"`
	Domain       string    `json:"domain"`
	Path         string    `json:"path"`
	Kind         string    `json:"kind"` // daily | manual | pre-restore
	Size         int64     `json:"size"`
	SHA256       string    `json:"sha256,omitempty"`
	IncludeFiles bool      `json:"include_files"`
	IncludeDB    bool      `json:"include_db"`
	CreatedAt    time.Time `json:"created_at"`
}

// State 是落盘的全部数据。
type State struct {
	Schema    int                  `json:"schema"`
	Users     []User               `json:"users"`
	Sessions  []Session            `json:"sessions"`
	Sites     []Site               `json:"sites"`
	Certs     []Cert               `json:"certs"`
	Tasks     []Task               `json:"tasks"`
	Backups   []Backup             `json:"backups,omitempty"`
	Settings  Settings             `json:"settings"`
	SSLApply  map[string]time.Time `json:"ssl_apply,omitempty"` // 域名 -> 上次申请时间（CA 限流保护）
	UpdatedAt time.Time            `json:"updated_at"`
}

// Store 是线程安全的 State 容器。写操作通过 Update 闭包完成并立即落盘。
type Store struct {
	mu   sync.RWMutex
	path string
	st   State
}

// Open 加载状态文件；不存在时创建一个空状态。
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s.st = State{Schema: 1, Settings: Settings{InstalledAt: time.Now()}, SSLApply: map[string]time.Time{}}
		s.mu.Lock()
		err = s.saveLocked()
		s.mu.Unlock()
		return s, err
	}
	if err != nil {
		return nil, fmt.Errorf("读取状态文件失败：%w", err)
	}
	if err := json.Unmarshal(data, &s.st); err != nil {
		return nil, fmt.Errorf("状态文件损坏（%s）：%w", path, err)
	}
	if s.st.Schema == 0 {
		s.st.Schema = 1
	}
	if s.st.SSLApply == nil {
		s.st.SSLApply = map[string]time.Time{}
	}
	if s.st.Settings.InstalledAt.IsZero() {
		s.st.Settings.InstalledAt = time.Now()
	}
	// 兼容旧数据：早期导入的站点没有 imported 字段，按备注补成只读，
	// 避免面板后续改写这些外部 Nginx 配置。
	for i := range s.st.Sites {
		if strings.Contains(s.st.Sites[i].Remark, "从已有配置导入") {
			s.st.Sites[i].Imported = true
		}
	}
	return s, nil
}

// Path 返回状态文件路径。
func (s *Store) Path() string { return s.path }

// View 在只读锁下读取状态。fn 中禁止修改数据。
func (s *Store) View(fn func(*State) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fn(&s.st)
}

// Update 在写锁下修改状态，成功后原子落盘；失败时回滚内存，保证内存与磁盘一致。
func (s *Store) Update(fn func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup, err := json.Marshal(&s.st)
	if err != nil {
		return err
	}
	if err := fn(&s.st); err != nil {
		s.restoreLocked(backup)
		return err
	}
	s.st.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		s.restoreLocked(backup)
		return err
	}
	return nil
}

func (s *Store) restoreLocked(data []byte) {
	var prev State
	if json.Unmarshal(data, &prev) == nil {
		s.st = prev
	}
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(&s.st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return util.WriteFileAtomic(s.path, data, 0o600)
}

// FindUser 按用户名查找；找不到返回 nil。
func FindUser(st *State, username string) *User {
	for i := range st.Users {
		if st.Users[i].Username == username {
			return &st.Users[i]
		}
	}
	return nil
}

// FindUserByID 按 ID 查找。
func FindUserByID(st *State, id string) *User {
	for i := range st.Users {
		if st.Users[i].ID == id {
			return &st.Users[i]
		}
	}
	return nil
}

// FindSite 按域名查找站点（包含附加域名）。
func FindSite(st *State, domain string) *Site {
	domain = strings.ToLower(strings.TrimSpace(domain))
	for i := range st.Sites {
		s := &st.Sites[i]
		if s.Domain == domain {
			return s
		}
		for _, d := range s.Domains {
			if d == domain {
				return s
			}
		}
	}
	return nil
}

// SiteDomains 返回站点主域名和附加域名，旧数据没有 Domains 时回退到主域名。
func SiteDomains(s *Site) []string {
	if s == nil {
		return nil
	}
	out := []string{s.Domain}
	seen := map[string]bool{s.Domain: true}
	for _, d := range s.Domains {
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// FindCert 按域名查找证书。
func FindCert(st *State, domain string) *Cert {
	for i := range st.Certs {
		if st.Certs[i].Domain == domain {
			return &st.Certs[i]
		}
	}
	return nil
}

// AuditEntry 审计日志条目。只记录动作与对象，不记录任何凭证。
type AuditEntry struct {
	Time   time.Time `json:"time"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	IP     string    `json:"ip"`
	OK     bool      `json:"ok"`
	Msg    string    `json:"msg,omitempty"`
}

// Auditor 以 JSONL 形式追加审计日志，单文件超过 10MB 自动轮转一次。
type Auditor struct {
	mu   sync.Mutex
	path string
}

// NewAuditor 创建审计日志写入器。
func NewAuditor(path string) (*Auditor, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	return &Auditor{path: path}, nil
}

// Log 追加一条审计记录；失败只忽略（审计不能影响主流程）。
func (a *Auditor) Log(e AuditEntry) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if fi, err := os.Stat(a.path); err == nil && fi.Size() > 10<<20 {
		_ = os.Rename(a.path, a.path+".1")
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	f, err := os.OpenFile(a.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// Tail 读取最近 n 条审计记录（新 → 旧）。
func (a *Auditor) Tail(n int) ([]AuditEntry, error) {
	if a == nil {
		return nil, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.Open(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := readTail(f, 1<<20)
	if err != nil {
		return nil, err
	}
	lines := splitLines(data)
	out := make([]AuditEntry, 0, n)
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		var e AuditEntry
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}
