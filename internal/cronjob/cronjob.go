// Package cronjob 把计划任务渲染到 /etc/cron.d/hello-panel（单文件、由面板托管）。
package cronjob

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"hellopanel/internal/svc"
	"hellopanel/internal/util"
)

// Task 是面板里的一条计划任务（与 store.Task 字段对齐）。
type Task struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Cron    string `json:"cron"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
}

// Manager 负责把任务同步给系统 cron。
type Manager struct {
	file string
}

// New 创建管理器；file 默认为 /etc/cron.d/hello-panel。
func New(file string) *Manager {
	if file == "" {
		file = "/etc/cron.d/hello-panel"
	}
	return &Manager{file: file}
}

// Supported 判断当前系统是否支持 cron。
func Supported() bool {
	return runtime.GOOS == "linux"
}

// cronFields 是 5 段表达式各字段的取值范围与中文名。
var cronFields = []struct {
	name string
	min  int
	max  int
}{
	{"分钟", 0, 59},
	{"小时", 0, 23},
	{"日期", 1, 31},
	{"月份", 1, 12},
	{"星期", 0, 7},
}

var cronNames = map[int]map[string]int{
	3: {"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12},
	4: {"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6},
}

// ValidateCron 校验 5 段 cron 表达式（支持 * / , - 与月份、星期英文缩写）。
func ValidateCron(expr string) error {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return errors.New("Cron 表达式需要 5 段：分 时 日 月 周，例如「0 3 * * *」表示每天 3 点")
	}
	for i, f := range fields {
		if err := validateCronField(i, f); err != nil {
			return fmt.Errorf("%s字段有误：%w", cronFields[i].name, err)
		}
	}
	return nil
}

func validateCronField(idx int, field string) error {
	if field == "" {
		return errors.New("不能为空")
	}
	for _, item := range strings.Split(field, ",") {
		if item == "" {
			return errors.New("存在多余的逗号")
		}
		base := item
		if strings.Contains(item, "/") {
			parts := strings.Split(item, "/")
			if len(parts) != 2 {
				return fmt.Errorf("步长格式不正确：%s", item)
			}
			step, err := strconv.Atoi(parts[1])
			if err != nil || step <= 0 {
				return fmt.Errorf("步长必须是正整数：%s", item)
			}
			base = parts[0]
		}
		if base == "*" {
			continue
		}
		bounds := strings.SplitN(base, "-", 2)
		values := make([]int, 0, len(bounds))
		for _, b := range bounds {
			v, ok := parseCronValue(idx, b)
			if !ok {
				return fmt.Errorf("无法识别 %q", b)
			}
			if v < cronFields[idx].min || v > cronFields[idx].max {
				return fmt.Errorf("%d 超出范围 %d-%d", v, cronFields[idx].min, cronFields[idx].max)
			}
			values = append(values, v)
		}
		if len(values) == 2 && values[0] > values[1] {
			return fmt.Errorf("范围起始值不能大于结束值：%s", base)
		}
	}
	return nil
}

func parseCronValue(idx int, s string) (int, bool) {
	if v, err := strconv.Atoi(s); err == nil {
		return v, true
	}
	if names, ok := cronNames[idx]; ok {
		if v, ok := names[strings.ToLower(s)]; ok {
			return v, true
		}
	}
	return 0, false
}

// ValidateCommand 做基础安全检查，阻止明显破坏性的空命令。
func ValidateCommand(cmd string) error {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return errors.New("请填写要执行的命令")
	}
	if len(cmd) > 4000 {
		return errors.New("命令过长")
	}
	if strings.ContainsRune(cmd, 0) || strings.ContainsAny(cmd, "\r\n") {
		return errors.New("命令中不能包含换行符")
	}
	return nil
}

// Describe 把常见 cron 表达式翻译成中文，方便小白理解。
func Describe(expr string) string {
	f := strings.Fields(strings.TrimSpace(expr))
	if len(f) != 5 {
		return expr
	}
	min, hour, dom, mon, dow := f[0], f[1], f[2], f[3], f[4]
	everyMin := func(s string) (int, bool) {
		if v, ok := strings.CutPrefix(s, "*/"); ok {
			n, err := strconv.Atoi(v)
			return n, err == nil && n > 0
		}
		return 0, false
	}
	if n, ok := everyMin(min); ok && hour == "*" && dom == "*" && mon == "*" && dow == "*" {
		return fmt.Sprintf("每 %d 分钟执行一次", n)
	}
	if min == "*" && hour == "*" && dom == "*" && mon == "*" && dow == "*" {
		return "每分钟执行一次"
	}
	if h, err := strconv.Atoi(hour); err == nil {
		if m, err2 := strconv.Atoi(min); err2 == nil && dom == "*" && mon == "*" {
			switch dow {
			case "*":
				return fmt.Sprintf("每天 %02d:%02d 执行", h, m)
			case "1-5":
				return fmt.Sprintf("每周一至周五 %02d:%02d 执行", h, m)
			case "0", "7":
				return fmt.Sprintf("每周日 %02d:%02d 执行", h, m)
			case "1":
				return fmt.Sprintf("每周一 %02d:%02d 执行", h, m)
			}
		}
	}
	return expr
}

// Sync 把任务列表写入 cron 文件；没有任务时写入说明性空文件。
func (m *Manager) Sync(tasks []Task) error {
	if !Supported() {
		return errors.New("计划任务仅在 Linux 服务器上可用")
	}
	var b strings.Builder
	b.WriteString("# 由 Hi Panel自动生成，请勿手工修改\n")
	b.WriteString("# 修改请回面板「计划任务」页面，手工修改会在下次保存时被覆盖\n")
	b.WriteString("SHELL=/bin/bash\nPATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n\n")
	for _, t := range tasks {
		if err := ValidateCron(t.Cron); err != nil {
			return fmt.Errorf("任务「%s」的表达式有误：%w", t.Name, err)
		}
		if err := ValidateCommand(t.Command); err != nil {
			return fmt.Errorf("任务「%s」的命令有误：%w", t.Name, err)
		}
		marker := "# hello-panel:" + t.ID + " " + sanitizeComment(t.Name)
		if !t.Enabled {
			b.WriteString(marker + "（已暂停）\n")
			continue
		}
		b.WriteString(marker + "\n")
		b.WriteString(t.Cron + " root " + t.Command + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(m.file), 0o755); err != nil {
		return err
	}
	return util.WriteFileAtomic(m.file, []byte(b.String()), 0o644)
}

// Remove 删除面板托管的 cron 文件（卸载时使用）。
func (m *Manager) Remove() error {
	err := os.Remove(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// RunNow 立即执行一次任务命令，返回输出（供用户验证命令是否正确）。
func RunNow(command string) (string, error) {
	if err := ValidateCommand(command); err != nil {
		return "", err
	}
	if runtime.GOOS != "linux" {
		return "", errors.New("计划任务仅在 Linux 服务器上可用")
	}
	res := svc.RunShell(context.Background(), 120*time.Second, command)
	out := res.Stdout
	if res.Stderr != "" {
		out += "\n" + res.Stderr
	}
	out = strings.TrimSpace(out)
	if res.Failed() {
		msg := res.Message()
		if msg == "" {
			msg = "命令执行失败"
		}
		return out, errors.New(msg)
	}
	if len(out) > 20000 {
		out = out[:20000] + "\n...(输出过长已截断)"
	}
	return out, nil
}

func sanitizeComment(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}
