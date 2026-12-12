// Package backups 提供站点文件与数据库的本地备份、恢复和清理。
package backups

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hellopanel/internal/store"
	"hellopanel/internal/svc"
)

type Manager struct {
	dir string
}

func New(dataDir string) *Manager {
	return &Manager{dir: filepath.Join(dataDir, "backups")}
}

func (m *Manager) dataPath(p string) string {
	return filepath.Join(m.dir, filepath.Base(p))
}

// Create 创建一份站点备份。kind 为 daily / manual / pre-restore。
func (m *Manager) Create(ctx context.Context, site store.Site, includeFiles, includeDB bool, kind string) (store.Backup, error) {
	if !includeFiles && !includeDB {
		return store.Backup{}, errors.New("请至少选择文件或数据库")
	}
	if includeDB && (strings.TrimSpace(site.DBContainer) == "" || strings.TrimSpace(site.DBName) == "") {
		return store.Backup{}, errors.New("站点未关联数据库容器和数据库名")
	}
	now := time.Now()
	siteKey := site.ID
	if siteKey == "" {
		siteKey = site.Domain
	}
	dir := filepath.Join(m.dir, sanitize(siteKey), now.Format("20060102-150405.000000"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store.Backup{}, err
	}
	b := store.Backup{
		ID: fmt.Sprintf("%s-%d", siteKey, now.UnixNano()), SiteID: site.ID, Site: site.Domain,
		Domain: site.Domain, Path: dir, Kind: kind, IncludeFiles: includeFiles, IncludeDB: includeDB,
		CreatedAt: now,
	}
	if includeFiles {
		filesPath := filepath.Join(dir, "files.tar.gz")
		if err := archiveSite(site.RootPath, filesPath, site.BackupExcludes); err != nil {
			_ = os.RemoveAll(dir)
			return store.Backup{}, fmt.Errorf("打包网站文件失败：%w", err)
		}
		st, _ := os.Stat(filesPath)
		if st != nil {
			b.Size = st.Size()
		}
		if sum, err := fileSHA(filesPath); err == nil {
			b.SHA256 = sum
		}
	}
	if includeDB {
		dbPath := filepath.Join(dir, "db.sql.gz")
		if err := dumpDB(ctx, site.DBContainer, site.DBName, dbPath); err != nil {
			_ = os.RemoveAll(dir)
			return store.Backup{}, fmt.Errorf("备份数据库失败：%w", err)
		}
		st, _ := os.Stat(dbPath)
		if st != nil {
			b.Size += st.Size()
		}
	}
	manifest, _ := json.MarshalIndent(map[string]any{
		"site": b.Site, "domain": b.Domain, "created_at": b.CreatedAt, "kind": b.Kind,
		"include_files": includeFiles, "include_db": includeDB, "size": b.Size, "sha256": b.SHA256,
	}, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o600)
	return b, nil
}

func (m *Manager) Delete(b store.Backup) error {
	dir := filepath.Clean(b.Path)
	root := filepath.Clean(m.dir)
	if dir == root || !strings.HasPrefix(dir, root+string(os.PathSeparator)) {
		return errors.New("备份目录不正确")
	}
	return os.RemoveAll(dir)
}

// Restore 恢复文件；如果备份包含数据库且站点仍关联数据库，则一并导入。
func (m *Manager) Restore(ctx context.Context, b store.Backup, site store.Site) error {
	files := filepath.Join(b.Path, "files.tar.gz")
	if b.IncludeFiles {
		if b.SHA256 != "" {
			if sum, err := fileSHA(files); err != nil || sum != b.SHA256 {
				return errors.New("备份文件校验失败，可能已损坏")
			}
		}
		if err := extractSite(site.RootPath, files); err != nil {
			return fmt.Errorf("恢复文件失败：%w", err)
		}
	}
	if b.IncludeDB {
		if strings.TrimSpace(site.DBContainer) == "" || strings.TrimSpace(site.DBName) == "" {
			return errors.New("站点未关联数据库，无法恢复数据库")
		}
		dbPath := filepath.Join(b.Path, "db.sql.gz")
		if err := importDB(ctx, site.DBContainer, site.DBName, dbPath); err != nil {
			return fmt.Errorf("恢复数据库失败：%w", err)
		}
	}
	return nil
}

func (m *Manager) Cleanup(ctx context.Context, backups []store.Backup) []store.Backup {
	bySite := map[string][]store.Backup{}
	for _, b := range backups {
		bySite[b.SiteID] = append(bySite[b.SiteID], b)
	}
	var keep []store.Backup
	for _, list := range bySite {
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
		for i, b := range list {
			if i < 2 { // 保留最近两份（今天 + 昨天）
				keep = append(keep, b)
				continue
			}
			_ = m.Delete(b)
		}
	}
	sort.Slice(keep, func(i, j int) bool { return keep[i].CreatedAt.After(keep[j].CreatedAt) })
	return keep
}

func archiveSite(root, dest string, excludes []string) error {
	root = filepath.Clean(root)
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return errors.New("网站目录不存在")
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "vendor" || name == "cache" || name == "logs" {
				return filepath.SkipDir
			}
			return nil
		}
		if excluded(rel, excludes) {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || strings.HasSuffix(strings.ToLower(name), ".log") {
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return nil
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return nil
		}
		_, copyErr := io.Copy(tw, src)
		_ = src.Close()
		return copyErr
	})
}

func extractSite(root, archive string) error {
	root = filepath.Clean(root)
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		dest := filepath.Join(root, name)
		if !strings.HasPrefix(dest, root+string(os.PathSeparator)) && dest != root {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			_ = os.MkdirAll(dest, 0o755)
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode)&0o777)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, tr)
		_ = out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
}

func dumpDB(ctx context.Context, container, dbName, dest string) error {
	pass, err := dbPassword(container)
	if err != nil {
		return err
	}
	res := svc.Run(ctx, 10*time.Minute, "docker", "exec", container,
		"mysqldump", "-uroot", "-p"+pass, "--single-transaction", "--routines", "--triggers", "--databases", dbName)
	if res.Failed() {
		return errors.New("mysqldump 执行失败")
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	_, copyErr := io.WriteString(gz, res.Stdout)
	_ = gz.Close()
	_ = f.Close()
	return copyErr
}

func importDB(ctx context.Context, container, dbName, archive string) error {
	pass, err := dbPassword(container)
	if err != nil {
		return err
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		return err
	}
	sql, err := io.ReadAll(gz)
	_ = gz.Close()
	_ = f.Close()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "hello-panel-restore-*.sql")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(sql); err != nil {
		_ = tmp.Close()
		return err
	}
	_ = tmp.Close()
	script := "docker exec -i " + shellQuote(container) + " mysql -uroot -p" + shellQuote(pass) + " " + shellQuote(dbName) +
		" < " + shellQuote(tmpName)
	res := svc.RunShell(ctx, 10*time.Minute, script)
	if res.Failed() {
		return errors.New("mysql 导入失败")
	}
	return nil
}

func dbPassword(container string) (string, error) {
	if !strings.HasPrefix(container, "hello-panel-db-") {
		return "", errors.New("不是面板管理的数据库")
	}
	data, err := os.ReadFile(filepath.Join("/var/lib/hello-panel/db", container, "root-password"))
	if err != nil {
		return "", errors.New("找不到数据库 root 密码")
	}
	return strings.TrimSpace(string(data)), nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func excluded(rel string, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	base := path.Base(rel)
	for _, p := range patterns {
		p = strings.TrimSpace(filepath.ToSlash(p))
		if p == "" {
			continue
		}
		if strings.HasPrefix(rel, strings.TrimSuffix(p, "/")+"/") || rel == strings.TrimSuffix(p, "/") {
			return true
		}
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
		if !strings.Contains(p, "/") {
			if ok, _ := path.Match(p, base); ok {
				return true
			}
		}
	}
	return false
}

func sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, s)
	if s == "" {
		return "site"
	}
	return s
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
