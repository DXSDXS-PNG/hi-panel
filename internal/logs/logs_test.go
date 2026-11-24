package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLogFileWithFilter(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.log")
	content := strings.Join([]string{
		"2026-01-01 10:00:00 INFO started",
		"2026-01-01 10:00:01 ERROR boom",
		"2026-01-01 10:00:02 INFO ok",
		"2026-01-01 10:00:03 error again",
		"2026-01-01 10:00:04 INFO done",
	}, "\n") + "\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Read(dir, "file:"+file, 10, "error")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 2 {
		t.Fatalf("expected 2 error lines, got %d: %v", len(res.Lines), res.Lines)
	}
	for _, line := range res.Lines {
		if !strings.Contains(strings.ToLower(line), "error") {
			t.Fatalf("filter leaked non-matching line: %s", line)
		}
	}
}

func TestReadLogFileLimitsLines(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.log")
	var lines []string
	for i := 0; i < 50; i++ {
		lines = append(lines, "line")
	}
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Read(dir, "file:"+file, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 10 || !res.Truncated {
		t.Fatalf("expected 10 truncated lines, got %d truncated=%v", len(res.Lines), res.Truncated)
	}
	if res.Lines[9] != "line" {
		t.Fatalf("unexpected tail: %v", res.Lines)
	}
}

func TestReadRejectsOutsidePaths(t *testing.T) {
	dir := t.TempDir()
	if _, err := Read(dir, "file:/etc/passwd", 10, ""); err == nil {
		t.Fatal("reading outside allowed dirs must fail")
	}
	if _, err := Read(dir, "unknown:test", 10, ""); err == nil {
		t.Fatal("unsupported source must fail")
	}
}

func TestSourcesDedupAndSort(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b.log", "a.log", "note.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list := listFiles([]string{dir, dir})
	if len(list) != 2 {
		t.Fatalf("expected 2 log files after dedup, got %d", len(list))
	}
}
