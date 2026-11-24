// Package web 把前端静态资源编译进二进制。
package web

import (
	"embed"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:static
var embedded embed.FS

var assets fs.FS

// devRoot 非空时直接从磁盘读取前端资源，便于本地开发调试（生产环境不要设置）。
var devRoot = strings.TrimSpace(os.Getenv("HELLO_PANEL_WEB_DIR"))

func init() {
	sub, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err)
	}
	assets = sub
}

// ReadFile 读取静态资源。
func ReadFile(name string) ([]byte, error) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if devRoot != "" {
		return os.ReadFile(filepath.Join(devRoot, filepath.FromSlash(name)))
	}
	return fs.ReadFile(assets, name)
}

// ContentType 根据扩展名返回 Content-Type。
func ContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json", ".webmanifest":
		return "application/json; charset=utf-8"
	case ".ico":
		return "image/x-icon"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// Exists 判断资源是否存在（用于测试）。
func Exists(name string) bool {
	_, err := fs.Stat(assets, name)
	return err == nil
}
