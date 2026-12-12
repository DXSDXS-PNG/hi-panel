#!/usr/bin/env bash
# 构建 / 打包 Hi Panel
# 用法：
#   bash scripts/build.sh             # 默认版本 0.1.0
#   VERSION=0.1.1 bash scripts/build.sh
# 产出：
#   bin/hello-panel                     当前平台（开发用）
#   bin/hello-panel-linux-amd64|arm64   Linux 发布二进制
#   bin/hello-panel-windows-amd64.exe   Windows 预览
#   bin/SHA256SUMS                      校验和
#   dist/hello-panel-<ver>-linux-<arch>.tar.gz
set -Eeuo pipefail

cd "$(dirname "$0")/.."
ROOT=$(pwd)
VERSION="${VERSION:-0.1.0}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
LDFLAGS="-s -w -X main.Version=${VERSION} -X main.BuildTime=${BUILD_TIME} -X main.Commit=${COMMIT}"

command -v go >/dev/null 2>&1 || { echo "请先安装 Go 1.24+"; exit 1; }
mkdir -p bin dist

echo "==> 运行测试"
go test ./...

echo "==> 编译当前平台（开发用）"
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o bin/hello-panel ./cmd/panel
CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o bin/hello-panel-console ./cmd/console

echo "==> 交叉编译 Linux"
for arch in amd64 arm64; do
  echo "    linux/$arch"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "bin/hello-panel-linux-$arch" ./cmd/panel
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" \
    -o "bin/hello-panel-console-linux-$arch" ./cmd/console
done

echo "==> 编译 Windows（本地预览用）"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" \
  -o bin/hello-panel-windows-amd64.exe ./cmd/panel
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" \
  -o bin/hello-panel-console-windows-amd64.exe ./cmd/console

echo "==> 生成校验和"
sha_files() {
  ls hello-panel-linux-* hello-panel-console-linux-* hello-panel-windows-* 2>/dev/null | grep -v '\.sha256$' || true
}
if command -v sha256sum >/dev/null 2>&1; then
  (cd bin && sha256sum $(sha_files) > SHA256SUMS)
  for f in bin/hello-panel-linux-* bin/hello-panel-console-linux-*; do
    [ -f "$f" ] || continue
    case "$f" in *.sha256) continue ;; esac
    sha256sum "$f" | awk '{print $1}' > "$f.sha256"
  done
else
  (cd bin && shasum -a 256 $(sha_files) > SHA256SUMS)
  for f in bin/hello-panel-linux-* bin/hello-panel-console-linux-*; do
    [ -f "$f" ] || continue
    case "$f" in *.sha256) continue ;; esac
    shasum -a 256 "$f" | awk '{print $1}' > "$f.sha256"
  done
fi

echo "==> 打包发布"
for arch in amd64 arm64; do
  name="hello-panel-${VERSION}-linux-${arch}"
  rm -rf "dist/$name"
  mkdir -p "dist/$name"
  cp "bin/hello-panel-linux-$arch" "dist/$name/hello-panel"
  cp deploy/install.sh deploy/uninstall.sh "dist/$name/"
  cp deploy/hello-panel.service deploy/hello-panel-cert-renew.* "dist/$name/"
  cp docs/部署指南.md docs/安全说明.md "dist/$name/"
  tar -C dist -czf "dist/$name.tar.gz" "$name"
  rm -rf "dist/$name"
  echo "    dist/$name.tar.gz"

  cname="hello-panel-console-${VERSION}-linux-${arch}"
  rm -rf "dist/$cname"
  mkdir -p "dist/$cname"
  cp "bin/hello-panel-console-linux-$arch" "dist/$cname/hello-panel-console"
  cp deploy/hello-panel-console.service "dist/$cname/"
  cp docs/平台控制台.md "dist/$cname/" 2>/dev/null || true
  tar -C dist -czf "dist/$cname.tar.gz" "$cname"
  rm -rf "dist/$cname"
  echo "    dist/$cname.tar.gz"
done

echo
echo "完成："
ls -lh bin/hello-panel-linux-* bin/hello-panel-console-linux-* dist/*.tar.gz 2>/dev/null || true
echo "校验和：bin/SHA256SUMS"
