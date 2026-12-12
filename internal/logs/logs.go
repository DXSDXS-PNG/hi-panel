// Package logs 提供日志查看：systemd journal + 常见日志文件。
package logs

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"hellopanel/internal/svc"
	"hellopanel/internal/util"
)

// Source 是一个可查看的日志来源。
type Source struct {
	Type  string `json:"type"` // journal | file
	ID    string `json:"id"`   // unit 名或文件路径
	Label string `json:"label"`
	Size  int64  `json:"size,omitempty"`
	MTime string `json:"mtime,omitempty"`
}

// Result 是读取日志的结果。
type Result struct {
	Source    string   `json:"source"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated"`
}

// knownUnits 是默认展示的服务日志。
var knownUnits = []struct{ unit, label string }{
	{"hello-panel", "Hi Panel 自身"},
	{"nginx", "Nginx 网站服务"},
	{"mysql", "MySQL 数据库"},
	{"mariadb", "MariaDB 数据库"},
	{"redis", "Redis 缓存"},
	{"docker", "Docker"},
	{"sshd", "SSH 登录"},
	{"cron", "计划任务"},
	{"php-fpm", "PHP-FPM"},
}

// AllowedDirs 是允许查看日志的目录前缀。
func AllowedDirs(nginxLogDir string) []string {
	dirs := []string{"/var/log", "/www/wwwlogs", "/www/wwwlog"}
	if strings.TrimSpace(nginxLogDir) != "" {
		dirs = append(dirs, nginxLogDir)
	}
	return dirs
}

// Sources 列出可用的日志来源。
func Sources(nginxLogDir string) []Source {
	var out []Source
	if runtime.GOOS == "linux" && svc.HasSystemd() {
		for _, k := range knownUnits {
			if unitExists(k.unit) {
				out = append(out, Source{Type: "journal", ID: k.unit, Label: k.label})
			}
		}
	}
	for _, f := range listFiles(AllowedDirs(nginxLogDir)) {
		out = append(out, f)
	}
	return out
}

func unitExists(name string) bool {
	candidates := []string{
		"/etc/systemd/system/" + name + ".service",
		"/lib/systemd/system/" + name + ".service",
		"/usr/lib/systemd/system/" + name + ".service",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func listFiles(dirs []string) []Source {
	var out []Source
	seen := map[string]bool{}
	for _, dir := range dirs {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				// 限制遍历深度，避免 /var/log 下深层目录拖慢
				rel, _ := filepath.Rel(dir, path)
				if strings.Count(rel, string(filepath.Separator)) >= 2 {
					return filepath.SkipDir
				}
				return nil
			}
			lower := strings.ToLower(d.Name())
			if !strings.HasSuffix(lower, ".log") && !strings.Contains(lower, ".log.") {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.Size() == 0 || info.Size() > 512<<20 {
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			out = append(out, Source{
				Type: "file", ID: path, Label: path,
				Size: info.Size(), MTime: info.ModTime().Format("2006-01-02 15:04"),
			})
			if len(out) > 200 {
				return errors.New("enough")
			}
			return nil
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].MTime > out[j].MTime })
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// Read 读取日志：source=journal:<unit> 或 file:<path>，最多 lines 行，可按关键字过滤。
func Read(nginxLogDir, source string, lines int, keyword string) (Result, error) {
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	if source == "" {
		source = "journal:hello-panel"
	}
	if strings.HasPrefix(source, "journal:") {
		unit := strings.TrimPrefix(source, "journal:")
		if runtime.GOOS != "linux" {
			return Result{}, errors.New("journal 日志仅在 Linux 服务器上可用")
		}
		raw, err := svc.UnitLogs(unit, lines*3, keyword)
		if err != nil {
			return Result{}, err
		}
		trunc := len(raw) > lines
		if trunc {
			raw = raw[len(raw)-lines:]
		}
		return Result{Source: source, Lines: raw, Truncated: trunc}, nil
	}
	if strings.HasPrefix(source, "file:") {
		path := strings.TrimPrefix(source, "file:")
		if err := checkAllowed(path, nginxLogDir); err != nil {
			return Result{}, err
		}
		raw, trunc, err := tailLines(path, lines, keyword)
		if err != nil {
			return Result{}, err
		}
		return Result{Source: source, Lines: raw, Truncated: trunc}, nil
	}
	return Result{}, errors.New("不支持的日志来源")
}

func checkAllowed(path, nginxLogDir string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for _, dir := range AllowedDirs(nginxLogDir) {
		base, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if util.IsWithin(base, abs) {
			return nil
		}
	}
	return errors.New("只能查看 /var/log 等日志目录下的文件")
}

// tailLines 读取文件尾部，返回过滤后的最后 lines 行。
func tailLines(path string, lines int, keyword string) ([]string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, false, errors.New("没有读取该日志的权限")
		}
		return nil, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	// 最多读取文件末尾 4MB，避免超大日志拖垮内存
	const maxRead = int64(4 << 20)
	start := st.Size() - maxRead
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, false, err
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	kw := strings.ToLower(strings.TrimSpace(keyword))
	ring := make([]string, 0, lines)
	truncated := start > 0
	for sc.Scan() {
		line := sc.Text()
		if start > 0 && len(ring) == 0 && kw == "" {
			// 丢弃被截断的首行
			start = 0
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(line), kw) {
			continue
		}
		ring = append(ring, line)
		if len(ring) > lines {
			ring = ring[1:]
			truncated = true
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	return ring, truncated, nil
}

// AuditTail 读取面板审计日志（JSONL），由 API 层解析。
func AuditTail(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if maxBytes <= 0 {
		maxBytes = 512 << 10
	}
	start := st.Size() - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if start > 0 {
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return b, nil
}

var _ = time.Now
