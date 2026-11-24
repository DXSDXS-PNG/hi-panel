package files

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	root := t.TempDir()
	m := New([]string{root}, filepath.Join(root, "data"), 10)
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	return m, root
}

func TestResolveRejectsTraversal(t *testing.T) {
	m, root := newTestManager(t)
	outside := filepath.Join(filepath.Dir(root), "outside.txt")
	if _, err := m.Resolve(outside); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
	if _, err := m.Resolve(root + "/../" + filepath.Base(root) + "/ok.txt"); err != nil {
		t.Fatalf("legit path inside root should work: %v", err)
	}
}

func TestResolveRejectsDataDir(t *testing.T) {
	m, root := newTestManager(t)
	if _, err := m.Resolve(filepath.Join(root, "data")); !errors.Is(err, ErrForbidden) {
		t.Fatalf("data dir must be forbidden, got %v", err)
	}
	if _, err := m.Resolve(filepath.Join(root, "data", "state.json")); !errors.Is(err, ErrForbidden) {
		t.Fatalf("data dir files must be forbidden, got %v", err)
	}
}

func TestProtectedAncestorCannotBeRemoved(t *testing.T) {
	m, root := newTestManager(t)
	if err := m.Remove(root); err == nil {
		t.Fatal("removing allowed root must fail")
	}
	if err := m.Remove(filepath.Join(root, "data")); err == nil {
		t.Fatal("removing data dir must fail")
	}
}

func TestReadWriteAndBinaryDetection(t *testing.T) {
	m, root := newTestManager(t)
	path := filepath.Join(root, "hello.txt")
	if err := m.WriteText(path, "你好，面板\n"); err != nil {
		t.Fatal(err)
	}
	content, truncated, err := m.ReadText(path, 1<<20)
	if err != nil || truncated {
		t.Fatalf("read: %v truncated=%v", err, truncated)
	}
	if content != "你好，面板\n" {
		t.Fatalf("unexpected content %q", content)
	}

	bin := filepath.Join(root, "a.bin")
	if err := os.WriteFile(bin, []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.ReadText(bin, 1<<20); err == nil {
		t.Fatal("binary file should be rejected for inline editing")
	}
}

func TestMkdirRenameChmod(t *testing.T) {
	m, root := newTestManager(t)
	dir := filepath.Join(root, "uploads")
	if err := m.Mkdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := m.Mkdir(dir); err == nil {
		t.Fatal("mkdir existing dir should fail with friendly message")
	}
	file := filepath.Join(dir, "a.txt")
	if err := m.WriteText(file, "x"); err != nil {
		t.Fatal(err)
	}
	if err := m.Rename(file, filepath.Join(dir, "b.txt"), false); err != nil {
		t.Fatal(err)
	}
	if err := m.Chmod(filepath.Join(dir, "b.txt"), "640"); err != nil {
		t.Fatal(err)
	}
	e, err := m.Stat(filepath.Join(dir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if e.Dir || e.Name != "b.txt" {
		t.Fatalf("unexpected entry %+v", e)
	}
}

func TestCompressExtractZipRoundTrip(t *testing.T) {
	m, root := newTestManager(t)
	src := filepath.Join(root, "site")
	if err := os.MkdirAll(filepath.Join(src, "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "index.html"), []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "css", "a.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(root, "site.zip")
	if _, err := m.Compress([]string{src}, zipPath); err != nil {
		t.Fatalf("compress: %v", err)
	}
	dest := filepath.Join(root, "out")
	n, err := m.Extract(zipPath, dest)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if n != 2 {
		t.Fatalf("expected 2 files, got %d", n)
	}
	data, err := os.ReadFile(filepath.Join(dest, "site", "index.html"))
	if err != nil || string(data) != "<h1>hi</h1>" {
		t.Fatalf("extracted content mismatch: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "site", "css", "a.css")); err != nil {
		t.Fatalf("nested file missing: %v", err)
	}
}

func TestExtractRejectsZipSlip(t *testing.T) {
	m, root := newTestManager(t)
	zipPath := filepath.Join(root, "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()
	_ = f.Close()

	_, err = m.Extract(zipPath, filepath.Join(root, "out"))
	if err == nil || !strings.Contains(err.Error(), "非法路径") {
		t.Fatalf("zip slip must be rejected, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(root), "evil.txt")); statErr == nil {
		t.Fatal("evil file escaped the extraction directory")
	}
}

func TestSaveUpload(t *testing.T) {
	m, root := newTestManager(t)
	dir := filepath.Join(root, "up")
	if err := m.Mkdir(dir); err != nil {
		t.Fatal(err)
	}
	n, err := m.Save(dir, "report.txt", bytes.NewBufferString("hello"))
	if err != nil || n != 5 {
		t.Fatalf("save: n=%d err=%v", n, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "report.txt"))
	if string(data) != "hello" {
		t.Fatalf("content mismatch: %q", data)
	}
	// 文件名中的路径分隔符会被清理，不能借上传跳目录
	if _, err := m.Save(dir, "../evil.sh", bytes.NewBufferString("x")); err != nil {
		t.Fatalf("save sanitized name should succeed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil.sh")); err == nil {
		t.Fatal("upload escaped destination directory")
	}
}
