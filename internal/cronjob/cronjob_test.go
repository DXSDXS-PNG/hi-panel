package cronjob

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCron(t *testing.T) {
	valid := []string{"0 3 * * *", "*/5 * * * *", "0 9 * * 1-5", "15 2 1 * *"}
	for _, e := range valid {
		if err := ValidateCron(e); err != nil {
			t.Errorf("%q should be valid: %v", e, err)
		}
	}
	invalid := []string{"", "* * * *", "* * * * * *", "0 99 * * *", "a b c d e", "0 3 * * ?"}
	for _, e := range invalid {
		if err := ValidateCron(e); err == nil {
			t.Errorf("%q should be invalid", e)
		}
	}
}

func TestValidateCommand(t *testing.T) {
	if err := ValidateCommand("tar -czf /tmp/a.tgz /www"); err != nil {
		t.Fatalf("normal command rejected: %v", err)
	}
	for _, cmd := range []string{"", "   ", "echo hi\nrm -rf /"} {
		if err := ValidateCommand(cmd); err == nil {
			t.Errorf("command %q should be rejected", cmd)
		}
	}
}

func TestDescribe(t *testing.T) {
	cases := map[string]string{
		"*/5 * * * *": "每 5 分钟执行一次",
		"0 3 * * *":   "每天 03:00 执行",
		"0 9 * * 1-5": "每周一至周五 09:00 执行",
	}
	for expr, want := range cases {
		if got := Describe(expr); got != want {
			t.Errorf("Describe(%q)=%q, want %q", expr, got, want)
		}
	}
}

func TestSyncWritesCronFile(t *testing.T) {
	if !Supported() {
		t.Skip("计划任务仅在 Linux 服务器上可用")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "hello-panel")
	m := New(file)
	tasks := []Task{
		{ID: "t1", Name: "备份", Cron: "0 3 * * *", Command: "tar -czf /tmp/a.tgz /www", Enabled: true},
		{ID: "t2", Name: "清理", Cron: "*/10 * * * *", Command: "echo clean", Enabled: false},
	}
	if err := m.Sync(tasks); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "0 3 * * * root tar -czf /tmp/a.tgz /www") {
		t.Errorf("enabled task missing:\n%s", text)
	}
	if strings.Contains(text, "*/10 * * * * root") {
		t.Errorf("disabled task must not be scheduled:\n%s", text)
	}
	if !strings.Contains(text, "# hello-panel:t2 清理（已暂停）") {
		t.Errorf("disabled marker missing:\n%s", text)
	}
	if err := m.Remove(); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(); err != nil {
		t.Fatalf("remove should be idempotent: %v", err)
	}
}

func TestSyncRejectsBadTask(t *testing.T) {
	if !Supported() {
		t.Skip("计划任务仅在 Linux 服务器上可用")
	}
	m := New(filepath.Join(t.TempDir(), "hello-panel"))
	if err := m.Sync([]Task{{ID: "x", Name: "bad", Cron: "0 3 * *", Command: "echo hi"}}); err == nil {
		t.Fatal("invalid cron should fail sync")
	}
}
