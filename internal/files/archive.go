package files

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"hellopanel/internal/util"
)

const (
	maxExtractBytes = int64(4) << 30
	maxExtractFiles = 200000
)

// Compress 把多个文件 / 目录打成压缩包，格式由 dest 扩展名决定：
// .zip / .tar / .tar.gz / .tgz。返回压缩包大小。
func (m *Manager) Compress(sources []string, dest string) (int64, error) {
	if len(sources) == 0 {
		return 0, errors.New("请先选择要压缩的文件或目录")
	}
	dst, err := m.Resolve(dest)
	if err != nil {
		return 0, err
	}
	format := detectArchive(dst)
	if format == "" {
		return 0, errors.New("压缩格式不支持，请使用 .zip / .tar.gz / .tgz / .tar")
	}
	if _, err := os.Lstat(dst); err == nil {
		return 0, errors.New("目标压缩包已存在，请换个文件名")
	}
	absSources := make([]string, 0, len(sources))
	for _, s := range sources {
		a, err := m.Resolve(s)
		if err != nil {
			return 0, err
		}
		if m.IsProtected(a) {
			return 0, fmt.Errorf("%s 是系统关键目录，不允许压缩", a)
		}
		absSources = append(absSources, a)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".hp-archive-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	switch format {
	case "zip":
		zw := zip.NewWriter(tmp)
		for _, src := range absSources {
			if err := addToZip(zw, src); err != nil {
				return 0, err
			}
		}
		if err := zw.Close(); err != nil {
			return 0, err
		}
	case "tar.gz", "tgz":
		gz := gzip.NewWriter(tmp)
		tw := tar.NewWriter(gz)
		for _, src := range absSources {
			if err := addToTar(tw, src); err != nil {
				return 0, err
			}
		}
		if err := tw.Close(); err != nil {
			return 0, err
		}
		if err := gz.Close(); err != nil {
			return 0, err
		}
	case "tar":
		tw := tar.NewWriter(tmp)
		for _, src := range absSources {
			if err := addToTar(tw, src); err != nil {
				return 0, err
			}
		}
		if err := tw.Close(); err != nil {
			return 0, err
		}
	}
	if err := tmp.Sync(); err != nil {
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return 0, err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return 0, err
	}
	m.notify(dst)
	return st.Size(), nil
}

func detectArchive(p string) string {
	lower := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return "zip"
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(lower, ".tar"):
		return "tar"
	}
	return ""
}

func addToZip(zw *zip.Writer, src string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(filepath.Dir(src), path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Deflate
		if info.IsDir() {
			hdr.Name = strings.TrimSuffix(name, "/") + "/"
			hdr.Method = zip.Store
			_, err = zw.CreateHeader(hdr)
			return err
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(w, f)
		return err
	})
}

func addToTar(tw *tar.Writer, src string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(filepath.Dir(src), path)
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			hdr.Name = strings.TrimSuffix(hdr.Name, "/") + "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
}

// Extract 解压压缩包到 dest 目录（zip / tar / tar.gz / tgz），带 zip-slip 与解压炸弹防护。
func (m *Manager) Extract(archivePath, dest string) (int, error) {
	src, err := m.Resolve(archivePath)
	if err != nil {
		return 0, err
	}
	dst, err := m.Resolve(dest)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	format := detectArchive(src)
	switch format {
	case "zip":
		n, err := extractZip(src, dst)
		if err == nil {
			m.notify(dst)
		}
		return n, err
	case "tar.gz", "tgz":
		f, err := os.Open(src)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return 0, errors.New("压缩包损坏或不是 gzip 格式")
		}
		defer gz.Close()
		n, err := extractTar(gz, dst)
		if err == nil {
			m.notify(dst)
		}
		return n, err
	case "tar":
		f, err := os.Open(src)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		n, err := extractTar(f, dst)
		if err == nil {
			m.notify(dst)
		}
		return n, err
	default:
		return 0, errors.New("只支持解压 .zip / .tar.gz / .tgz / .tar")
	}
}

func extractZip(path, dest string) (int, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return 0, errors.New("压缩包损坏或不是 zip 格式")
	}
	defer zr.Close()
	var total int64
	count := 0
	for _, f := range zr.File {
		if count > maxExtractFiles {
			return count, errors.New("压缩包内文件过多，已中止解压")
		}
		target, err := safeJoin(dest, f.Name)
		if err != nil {
			return count, err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return count, err
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			continue // 忽略符号链接，避免解压出危险链接
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return count, err
		}
		rc, err := f.Open()
		if err != nil {
			return count, err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := writeExtracted(target, rc, mode, &total); err != nil {
			_ = rc.Close()
			return count, err
		}
		_ = rc.Close()
		count++
	}
	return count, nil
}

func extractTar(r io.Reader, dest string) (int, error) {
	tr := tar.NewReader(r)
	var total int64
	count := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return count, errors.New("压缩包损坏，无法继续解压")
		}
		if count > maxExtractFiles {
			return count, errors.New("压缩包内文件过多，已中止解压")
		}
		target, err := safeJoin(dest, hdr.Name)
		if err != nil {
			return count, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return count, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return count, err
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			if err := writeExtracted(target, tr, mode, &total); err != nil {
				return count, err
			}
			count++
		default:
			// 符号链接 / 硬链接 / 设备文件等一律跳过
			continue
		}
	}
	return count, nil
}

func writeExtracted(target string, r io.Reader, mode os.FileMode, total *int64) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(r, maxExtractBytes-*total+1))
	*total += n
	if err != nil {
		return err
	}
	if *total > maxExtractBytes {
		return errors.New("解压后的总大小超过 4GB 限制，已中止")
	}
	return nil
}

func safeJoin(dest, name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, "/")
	name = strings.TrimPrefix(name, "/")
	target := filepath.Join(dest, filepath.FromSlash(name))
	if !util.IsWithin(dest, target) {
		return "", errors.New("压缩包内包含非法路径（试图跳出解压目录），已中止")
	}
	return target, nil
}
