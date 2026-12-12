// Package files 实现文件管理：列目录、上传下载、在线编辑、权限、压缩解压。
//
// 安全约束：
//  1. 所有路径必须先 Resolve：绝对路径、Clean 后仍位于 allowed_roots 内，
//     且解析软链接后依旧在范围内；
//  2. 面板自己的数据目录（含配置、会话、证书私钥）永远不可访问；
//  3. 删除 / 改名 / 改权限不允许作用于根目录与系统关键目录本身。
package files

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"hellopanel/internal/util"
)

// ErrForbidden 表示路径不在允许范围内或属于受保护路径。
var ErrForbidden = errors.New("没有权限访问该路径")

// Entry 是文件列表中的一项。
type Entry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Dir      bool      `json:"dir"`
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"`
	ModeOct  string    `json:"mode_oct"`
	ModTime  time.Time `json:"mtime"`
	UID      int       `json:"uid"`
	GID      int       `json:"gid"`
	Symlink  bool      `json:"symlink"`
	LinkTo   string    `json:"link_to,omitempty"`
	Readable bool      `json:"readable"`
}

// Manager 是文件管理器的入口。
type Manager struct {
	roots     []string
	dataDir   string
	maxUpload int64
	protected map[string]bool
	onChange  func([]string)
	mu        sync.Mutex
}

// SetOnChange 注册面板写文件后的回调，用于 FIM 标记授权变更。
func (m *Manager) SetOnChange(fn func([]string)) { m.onChange = fn }

func (m *Manager) notify(paths ...string) {
	if m.onChange != nil && len(paths) > 0 {
		m.onChange(paths)
	}
}

// New 创建管理器。maxUploadMB <= 0 时默认 2GB。
func New(roots []string, dataDir string, maxUploadMB int64) *Manager {
	if maxUploadMB <= 0 {
		maxUploadMB = 2048
	}
	clean := make([]string, 0, len(roots))
	for _, r := range roots {
		if abs, err := filepath.Abs(r); err == nil {
			clean = append(clean, filepath.Clean(abs))
		}
	}
	if len(clean) == 0 {
		clean = []string{string(filepath.Separator)}
	}
	var dataAbs string
	if dataDir != "" {
		dataAbs, _ = filepath.Abs(dataDir)
	}
	protected := map[string]bool{
		"/": true, "/etc": true, "/usr": true, "/bin": true, "/sbin": true,
		"/lib": true, "/lib32": true, "/lib64": true, "/boot": true,
		"/dev": true, "/proc": true, "/sys": true, "/run": true, "/root": true,
	}
	if dataAbs != "" {
		// 数据目录本身及其所有上级目录都不能被删除 / 改名，
		// 否则用户可能通过删除上级目录把面板自己的配置和证书一起删掉。
		dataAbs = filepath.Clean(dataAbs)
		protected[dataAbs] = true
		for p := filepath.Dir(dataAbs); p != "." && p != string(filepath.Separator); p = filepath.Dir(p) {
			protected[p] = true
			if filepath.Dir(p) == p {
				break
			}
		}
	}
	return &Manager{roots: clean, dataDir: filepath.Clean(dataAbs), maxUpload: maxUploadMB << 20, protected: protected}
}

// Roots 返回允许访问的根目录列表。
func (m *Manager) Roots() []string { return append([]string(nil), m.roots...) }

// MaxUpload 返回单文件上传上限（字节）。
func (m *Manager) MaxUpload() int64 { return m.maxUpload }

// DataDir 返回面板数据目录。
func (m *Manager) DataDir() string { return m.dataDir }

// Resolve 校验并规范化用户传入的路径。
func (m *Manager) Resolve(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", errors.New("路径不能为空")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("非法路径")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("无法解析路径：%w", err)
	}
	abs = filepath.Clean(abs)
	if !m.inRoots(abs) {
		return "", ErrForbidden
	}
	if m.dataDir != "" && util.IsWithin(m.dataDir, abs) {
		return "", ErrForbidden
	}
	// 存在则解析软链接，防止通过链接跳出允许范围。
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		real = filepath.Clean(real)
		if !m.inRoots(real) || (m.dataDir != "" && util.IsWithin(m.dataDir, real)) {
			return "", ErrForbidden
		}
	}
	return abs, nil
}

func (m *Manager) inRoots(p string) bool {
	for _, r := range m.roots {
		if util.IsWithin(r, p) {
			return true
		}
	}
	return false
}

// IsProtected 判断路径是否为受保护路径（不可删除 / 改名 / 改权限）。
func (m *Manager) IsProtected(p string) bool {
	p = filepath.Clean(p)
	if m.protected[p] {
		return true
	}
	return false
}

// List 列出目录内容，目录在前、同类按名称排序。
func (m *Manager) List(p string) ([]Entry, error) {
	dir, err := m.Resolve(p)
	if err != nil {
		return nil, err
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, errors.New("没有读取该目录的权限（请用 root 账号运行面板）")
		}
		return nil, fmt.Errorf("读取目录失败：%w", err)
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		full := filepath.Join(dir, de.Name())
		e, err := m.entryFrom(full, de)
		if err != nil {
			// 单个文件读不到元信息时跳过，不影响整个目录展示。
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (m *Manager) entryFrom(full string, de os.DirEntry) (Entry, error) {
	info, err := de.Info()
	if err != nil {
		return Entry{}, err
	}
	e := Entry{
		Name:    de.Name(),
		Path:    full,
		Mode:    info.Mode().String(),
		ModeOct: strconv.FormatInt(int64(info.Mode().Perm()), 8),
		ModTime: info.ModTime(),
		Dir:     info.IsDir(),
		Size:    info.Size(),
	}
	if info.Mode()&os.ModeSymlink != 0 {
		e.Symlink = true
		e.Dir = false
		if target, err := os.Readlink(full); err == nil {
			e.LinkTo = target
			if st, err := os.Stat(full); err == nil {
				e.Dir = st.IsDir()
				e.Size = st.Size()
			}
		}
	}
	owner := statOwner(info)
	e.UID, e.GID = owner[0], owner[1]
	if f, err := os.Open(full); err == nil {
		e.Readable = true
		_ = f.Close()
	}
	return e, nil
}

// Stat 返回单个路径的信息。
func (m *Manager) Stat(p string) (Entry, error) {
	abs, err := m.Resolve(p)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return Entry{}, err
	}
	de, err := os.ReadDir(filepath.Dir(abs))
	if err == nil {
		for _, d := range de {
			if d.Name() == filepath.Base(abs) {
				return m.entryFrom(abs, d)
			}
		}
	}
	return Entry{
		Name: filepath.Base(abs), Path: abs, Dir: info.IsDir(),
		Size: info.Size(), Mode: info.Mode().String(),
		ModeOct: strconv.FormatInt(int64(info.Mode().Perm()), 8),
		ModTime: info.ModTime(), UID: statOwner(info)[0], GID: statOwner(info)[1],
	}, nil
}

// ReadText 读取文本文件（上限 maxBytes），返回内容与是否被截断。
func (m *Manager) ReadText(p string, maxBytes int64) (string, bool, error) {
	abs, err := m.Resolve(p)
	if err != nil {
		return "", false, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", false, userFriendlyErr(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	if st.IsDir() {
		return "", false, errors.New("这是一个目录，不能在线编辑")
	}
	if maxBytes <= 0 {
		maxBytes = 2 << 20
	}
	buf := make([]byte, maxBytes+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", false, err
	}
	truncated := int64(n) > maxBytes
	if truncated {
		n = int(maxBytes)
	}
	data := buf[:n]
	if strings.IndexByte(string(data), 0) >= 0 {
		return "", false, errors.New("这是二进制文件，不支持在线编辑（可以下载后修改）")
	}
	return string(data), truncated, nil
}

// WriteText 覆盖写入文本文件，保留原文件权限；文件不存在时创建 0644。
func (m *Manager) WriteText(p, content string) error {
	abs, err := m.Resolve(p)
	if err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if st, err := os.Stat(abs); err == nil {
		if st.IsDir() {
			return errors.New("目标是一个目录")
		}
		perm = st.Mode().Perm()
	}
	if err := util.WriteFileAtomic(abs, []byte(content), perm); err != nil {
		return err
	}
	m.notify(abs)
	return nil
}

// Mkdir 创建目录（支持多级），已存在时返回明确提示。
func (m *Manager) Mkdir(p string) error {
	abs, err := m.Resolve(p)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err == nil {
		return errors.New("同名目录或文件已存在")
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return userFriendlyErr(err)
	}
	m.notify(abs)
	return nil
}

// Rename 重命名 / 移动。
func (m *Manager) Rename(src, dst string, overwrite bool) error {
	a, err := m.Resolve(src)
	if err != nil {
		return err
	}
	b, err := m.Resolve(dst)
	if err != nil {
		return err
	}
	if m.IsProtected(a) || m.IsProtected(b) {
		return errors.New("这是系统关键目录，不允许改名")
	}
	if !overwrite {
		if _, err := os.Lstat(b); err == nil {
			return errors.New("目标位置已存在同名文件或目录")
		}
	}
	if err := os.Rename(a, b); err != nil {
		return userFriendlyErr(err)
	}
	m.notify(a, b)
	return nil
}

// Chmod 修改权限，mode 为八进制字符串（如 "755"）。
func (m *Manager) Chmod(p, mode string) error {
	abs, err := m.Resolve(p)
	if err != nil {
		return err
	}
	if m.IsProtected(abs) {
		return errors.New("系统关键目录不允许修改权限")
	}
	v, err := strconv.ParseUint(strings.TrimPrefix(mode, "0"), 8, 32)
	if err != nil || v > 0o7777 {
		return errors.New("权限格式不正确，例如 755")
	}
	return userFriendlyErr(os.Chmod(abs, os.FileMode(v)))
}

// Remove 删除文件或目录（递归），需要 confirm 由上层校验。
func (m *Manager) Remove(p string) error {
	abs, err := m.Resolve(p)
	if err != nil {
		return err
	}
	if m.IsProtected(abs) {
		return errors.New("这是系统关键目录，不允许删除")
	}
	for _, r := range m.roots {
		if abs == r {
			return errors.New("不允许删除允许访问的根目录")
		}
	}
	if abs == "/" {
		return errors.New("不允许删除根目录")
	}
	if err := os.RemoveAll(abs); err != nil {
		return userFriendlyErr(err)
	}
	m.notify(abs)
	return nil
}

// Save 把上传流写入 dir/filename；超限返回错误并清理临时文件。
func (m *Manager) Save(dir, filename string, r io.Reader) (int64, error) {
	d, err := m.Resolve(dir)
	if err != nil {
		return 0, err
	}
	st, err := os.Stat(d)
	if err != nil || !st.IsDir() {
		return 0, errors.New("上传目录不存在")
	}
	name := sanitizeName(filename)
	if name == "" || name == "." || name == ".." {
		return 0, errors.New("文件名不合法")
	}
	dest := filepath.Join(d, name)
	if _, err := m.Resolve(dest); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(d, ".hp-upload-*")
	if err != nil {
		return 0, userFriendlyErr(err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	limited := io.LimitReader(r, m.maxUpload+1)
	n, err := io.Copy(tmp, limited)
	if err != nil {
		return 0, fmt.Errorf("写入失败：%w", err)
	}
	if n > m.maxUpload {
		return 0, fmt.Errorf("文件超过单次上传上限 %s", util.HumanBytes(m.maxUpload))
	}
	if err := tmp.Sync(); err != nil {
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return 0, userFriendlyErr(err)
	}
	m.notify(dest)
	return n, nil
}

// Open 打开文件用于下载，返回文件句柄与信息。
func (m *Manager) Open(p string) (*os.File, os.FileInfo, error) {
	abs, err := m.Resolve(p)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, nil, userFriendlyErr(err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if st.IsDir() {
		_ = f.Close()
		return nil, nil, errors.New("这是一个目录，请先压缩再下载")
	}
	return f, st, nil
}

// sanitizeName 去掉路径分隔符与控制字符，只保留安全的文件名。
func sanitizeName(name string) string {
	name = strings.ReplaceAll(name, `\`, "_")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if len(name) > 200 {
		ext := filepath.Ext(name)
		name = name[:200-len(ext)] + ext
	}
	return name
}

// userFriendlyErr 把裸系统错误翻译成小白能看懂的中文。
type trashMeta struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Original  string    `json:"original"`
	Dir       bool      `json:"dir"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
}

// TrashEntry 是回收站中的一项。
type TrashEntry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Original  string    `json:"original"`
	Dir       bool      `json:"dir"`
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`
}

func (m *Manager) trashDir() string {
	return filepath.Join(m.dataDir, "trash")
}

// MoveToTrash 把文件或目录移入回收站。
func (m *Manager) MoveToTrash(p string) error {
	abs, err := m.Resolve(p)
	if err != nil {
		return err
	}
	if m.IsProtected(abs) {
		return ErrForbidden
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return userFriendlyErr(err)
	}
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	dir := filepath.Join(m.trashDir(), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return userFriendlyErr(err)
	}
	meta := trashMeta{
		ID: id, Name: filepath.Base(abs), Original: abs,
		Dir: st.IsDir(), Size: st.Size(), DeletedAt: time.Now(),
	}
	payload := filepath.Join(dir, "payload")
	if err := os.Rename(abs, payload); err != nil {
		_ = os.RemoveAll(dir)
		return userFriendlyErr(err)
	}
	data, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), data, 0o600); err != nil {
		_ = os.Rename(payload, abs)
		_ = os.RemoveAll(dir)
		return userFriendlyErr(err)
	}
	m.notify(abs)
	return nil
}

// ListTrash 返回回收站内容。
func (m *Manager) ListTrash() []TrashEntry {
	des, err := os.ReadDir(m.trashDir())
	if err != nil {
		return nil
	}
	out := make([]TrashEntry, 0, len(des))
	for _, de := range des {
		if !de.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.trashDir(), de.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var meta trashMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		out = append(out, TrashEntry{ID: meta.ID, Name: meta.Name, Original: meta.Original, Dir: meta.Dir, Size: meta.Size, DeletedAt: meta.DeletedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeletedAt.After(out[j].DeletedAt) })
	return out
}

// RestoreTrash 把项目恢复到原路径。
func (m *Manager) RestoreTrash(id string) error {
	dir := filepath.Join(m.trashDir(), filepath.Base(id))
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return errors.New("回收站项目不存在")
	}
	var meta trashMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return errors.New("回收站项目已损坏")
	}
	parent := filepath.Dir(meta.Original)
	if _, err := m.Resolve(parent); err != nil {
		return errors.New("原目录已不存在，无法恢复")
	}
	if _, err := os.Lstat(meta.Original); err == nil {
		return errors.New("原路径已有同名文件，无法恢复")
	}
	if err := os.Rename(filepath.Join(dir, "payload"), meta.Original); err != nil {
		return userFriendlyErr(err)
	}
	_ = os.RemoveAll(dir)
	m.notify(meta.Original)
	return nil
}

// PurgeTrash 永久删除一个回收站项目。
func (m *Manager) PurgeTrash(id string) error {
	return os.RemoveAll(filepath.Join(m.trashDir(), filepath.Base(id)))
}

// EmptyTrash 清空回收站。
func (m *Manager) EmptyTrash() error {
	des, err := os.ReadDir(m.trashDir())
	if err != nil {
		return nil
	}
	for _, de := range des {
		_ = os.RemoveAll(filepath.Join(m.trashDir(), de.Name()))
	}
	return nil
}

func userFriendlyErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("权限不足：请确认面板以 root 运行，或该文件属于其他用户")
	}
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("文件或目录不存在，可能已被移动或删除")
	}
	if errors.Is(err, os.ErrExist) {
		return errors.New("同名文件已存在")
	}
	return err
}
