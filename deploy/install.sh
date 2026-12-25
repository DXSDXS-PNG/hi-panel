#!/usr/bin/env bash
# ============================================================
# Hi Panel · 一键安装脚本（幂等，可重复执行）
#
# 用法（在服务器上以 root 执行）：
#   bash install.sh
#   bash install.sh --port 8888 --token <平台激活码> --platform https://panel.example.com
#   bash install.sh --binary /root/hello-panel-linux-amd64
#
# GitHub Releases 方式（把 OWNER/REPO 换成你的仓库）：
#   curl -fsSL https://github.com/OWNER/REPO/releases/latest/download/install.sh | bash
#   # Release 里的 install.sh 已把默认下载地址替换为同仓库 Release；
#   # 如果用仓库 raw 脚本，需要显式指定：
#   curl -fsSL https://raw.githubusercontent.com/OWNER/REPO/main/deploy/install.sh \
#     | bash -s -- --base-url https://github.com/OWNER/REPO/releases/latest/download
#
# 可选参数：
#   --port N            指定面板端口（默认 32188，被占用时自动选择空闲端口）
#   --binary PATH       使用本地二进制（离线安装 / 内网源）
#   --base-url URL      二进制下载地址前缀（也可用环境变量 HP_DOWNLOAD_BASE）
#   --token TOKEN       平台激活 token（可选）
#   --platform URL      平台地址（可选）
#   --email EMAIL       证书联系邮箱；用于 acme.sh 注册 CA
#   --no-nginx          不自动安装 Nginx
#   --no-docker         不自动安装 Docker
#   --open-firewall     自动放行面板端口（ufw / firewalld）
#   --force             即使检测到已安装也强制覆盖二进制
#   -h, --help          显示帮助
#
# 特性：
#   * 自动识别 apt（Debian/Ubuntu）与 dnf/yum（Rocky/AlmaLinux/openEuler/CentOS）
#   * 内存 < 512MB 直接提示，不会装到一半 OOM
#   * 端口占用自动换端口
#   * 分步骤输出进度，完整日志写入 /var/log/hello-panel-install.log
#   * 重复执行不会重置管理员密码、不覆盖站点数据
# ============================================================

set -Eeuo pipefail

PANEL_NAME="Hi Panel"
BIN=/usr/local/bin/hello-panel
CONFIG_DIR=/etc/hello-panel
CONFIG=$CONFIG_DIR/config.json
DATA_DIR=/var/lib/hello-panel
WEB_ROOT=/www/wwwroot
UNIT=/etc/systemd/system/hello-panel.service
LOG_FILE=/var/log/hello-panel-install.log

PORT=""
BINARY=""
BASE_URL="${HP_DOWNLOAD_BASE:-https://dl.hellopanel.dev}"
TOKEN=""
PLATFORM=""
ACME_EMAIL=""
WITH_NGINX=1
WITH_DOCKER=1
OPEN_FIREWALL=0
FORCE=0
PUBLIC_IP_OVERRIDE=""
TOTAL_STEPS=9

C_RESET=''; C_BLUE=''; C_GREEN=''; C_YELLOW=''; C_RED=''; C_BOLD=''
if [ -t 1 ]; then
  C_RESET=$'\033[0m'; C_BLUE=$'\033[1;34m'; C_GREEN=$'\033[1;32m'
  C_YELLOW=$'\033[1;33m'; C_RED=$'\033[1;31m'; C_BOLD=$'\033[1m'
fi

step() { printf '\n%s[%s/%s]%s %s\n' "$C_BLUE" "$1" "$TOTAL_STEPS" "$C_RESET" "$2"; }
info() { printf '      %s\n' "$*"; }
ok()   { printf '      %s✓%s %s\n' "$C_GREEN" "$C_RESET" "$*"; }
warn() { printf '      %s!%s %s\n' "$C_YELLOW" "$C_RESET" "$*"; }
die()  { printf '\n%s✗ %s%s\n' "$C_RED" "$*" "$C_RESET" >&2; printf '  完整日志：%s\n' "$LOG_FILE" >&2; exit 1; }
random_hex() {
  local bytes="${1:-4}"
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex "$bytes" | tr -d '\n'
    return
  fi
  od -An -tx1 -N "$bytes" /dev/urandom 2>/dev/null | tr -d ' \n'
}

usage() {
  cat <<'EOF'
Hi Panel · 一键安装脚本

用法（在服务器上以 root 执行）：
  bash install.sh
  bash install.sh --port 8888 --token <平台激活码> --platform https://panel.example.com
  bash install.sh --binary /root/hello-panel-linux-amd64

可选参数：
  --port N            指定面板端口（默认 32188，被占用时自动选择空闲端口）
  --binary PATH       使用本地二进制（离线安装 / 内网源）
  --base-url URL      二进制下载地址前缀（也可用环境变量 HP_DOWNLOAD_BASE）
  --token TOKEN       平台激活 token（可选）
  --platform URL      平台地址（可选）
  --email EMAIL       证书联系邮箱；用于 acme.sh 注册 CA
  --public-ip IP      手动指定面板展示用的公网 IP
  --no-nginx          不自动安装 Nginx
  --no-docker         不自动安装 Docker
  --open-firewall     自动放行面板端口（ufw / firewalld）
  --force             即使检测到已安装也强制覆盖二进制
  -h, --help          显示帮助

重复执行脚本会保留现有配置、账号与站点数据，仅升级程序。
EOF
  exit 0
}

for arg in "$@"; do
  case "$arg" in
    -h|--help) usage ;;
  esac
done

while [ $# -gt 0 ]; do
  case "$1" in
    --port) [ $# -ge 2 ] || die "参数 --port 缺少值"; PORT="$2"; shift 2 ;;
    --binary) [ $# -ge 2 ] || die "参数 --binary 缺少值"; BINARY="$2"; shift 2 ;;
    --base-url) [ $# -ge 2 ] || die "参数 --base-url 缺少值"; BASE_URL="$2"; shift 2 ;;
    --token) [ $# -ge 2 ] || die "参数 --token 缺少值"; TOKEN="$2"; shift 2 ;;
    --platform) [ $# -ge 2 ] || die "参数 --platform 缺少值"; PLATFORM="$2"; shift 2 ;;
    --email) [ $# -ge 2 ] || die "参数 --email 缺少值"; ACME_EMAIL="$2"; shift 2 ;;
    --public-ip) [ $# -ge 2 ] || die "参数 --public-ip 缺少值"; PUBLIC_IP_OVERRIDE="$2"; shift 2 ;;
    --no-nginx) WITH_NGINX=0; shift ;;
    --no-docker) WITH_DOCKER=0; shift ;;
    --open-firewall) OPEN_FIREWALL=1; shift ;;
    --force) FORCE=1; shift ;;
    *) die "未知参数：$1（用 --help 查看用法）" ;;
  esac
done

BASE_URL="${BASE_URL%/}"

if [ -n "$PORT" ]; then
  case "$PORT" in
    *[!0-9]*) die "端口必须是数字：$PORT" ;;
  esac
  if [ "$PORT" -lt 1024 ] || [ "$PORT" -gt 65535 ]; then
    die "端口必须在 1024-65535 之间（建议 20000 以上）：$PORT"
  fi
fi

# ---------- 日志 ----------
mkdir -p /var/log
: > "$LOG_FILE"
chmod 600 "$LOG_FILE"
exec > >(tee -a "$LOG_FILE") 2>&1

on_error() {
  local code=$? line=$1
  printf '\n%s✗ 安装失败%s（第 %s 行，退出码 %s）\n' "$C_RED" "$C_RESET" "$line" "$code" >&2
  printf '  请把 %s 的内容发给技术支持，或查看常见问题：\n' "$LOG_FILE" >&2
  printf '  1) 安全组/防火墙是否放行 22 和面板端口\n' >&2
  printf '  2) 系统版本是否 >= CentOS 7 / Ubuntu 20.04 / Debian 11\n' >&2
  exit "$code"
}
trap 'on_error $LINENO' ERR

printf '%s\n' "=============================================="
printf '  %s · 安装脚本\n' "$PANEL_NAME"
printf '  日志：%s\n' "$LOG_FILE"
printf '%s\n' "=============================================="

# ---------- 1. 环境检查 ----------
step 1 "检查运行环境"
[ "$(id -u)" -eq 0 ] || die "请用 root 账号执行（或 sudo bash install.sh）"
ok "root 权限"

[ -r /etc/os-release ] || die "无法识别系统类型（缺少 /etc/os-release）"
# shellcheck disable=SC1091
. /etc/os-release
OS_ID="${ID:-unknown}"
OS_NAME="${PRETTY_NAME:-$OS_ID}"
info "系统：$OS_NAME"
ok "系统识别完成"

command -v systemctl >/dev/null 2>&1 || die "未找到 systemd，本面板依赖 systemd 管理服务"
[ -d /run/systemd/system ] || warn "systemd 似乎没有作为 init 运行，服务可能无法自动启动"

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "暂不支持 $ARCH_RAW 架构（支持 x86_64 / aarch64）" ;;
esac
ok "CPU 架构：$ARCH"

# 内存检查（doc 要求：< 512MB 直接提示，而不是装到一半 OOM）
MEM_KB="$(awk '/MemTotal/{print $2}' /proc/meminfo 2>/dev/null || echo 0)"
MEM_MB=$(( MEM_KB / 1024 ))
if [ "$MEM_MB" -lt 512 ]; then
  die "内存只有 ${MEM_MB}MB，低于最低要求 512MB。请升级配置后重试（面板本身约占用 20-40MB）"
fi
ok "内存：${MEM_MB}MB"

AVAIL_KB="$(df -Pk /var 2>/dev/null | awk 'NR==2{print $4}' || echo 0)"
if [ -n "$AVAIL_KB" ] && [ "$AVAIL_KB" -lt 204800 ]; then
  warn "根分区可用空间不足 200MB，安装可能失败"
else
  ok "磁盘空间充足"
fi

# 包管理器
if command -v apt-get >/dev/null 2>&1; then PKG=apt
elif command -v dnf >/dev/null 2>&1; then PKG=dnf
elif command -v yum >/dev/null 2>&1; then PKG=yum
else die "未找到 apt / dnf / yum，暂不支持当前发行版"; fi
ok "包管理器：$PKG"

# ---------- 2. 安装基础依赖 ----------
step 2 "安装基础依赖（curl / ca-certificates / tar）"
need_pkgs=()
command -v curl >/dev/null 2>&1 || need_pkgs+=(curl)
[ -f /etc/ssl/certs/ca-certificates.crt ] || [ -f /etc/pki/tls/certs/ca-bundle.crt ] || need_pkgs+=(ca-certificates)
command -v tar >/dev/null 2>&1 || need_pkgs+=(tar)
if [ ${#need_pkgs[@]} -eq 0 ]; then
  ok "依赖已齐全"
else
  info "需要安装：${need_pkgs[*]}"
  case "$PKG" in
    apt)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq || warn "apt-get update 失败，尝试继续"
      apt-get install -y -qq "${need_pkgs[@]}" || die "依赖安装失败，请先执行 apt-get update && apt-get install -y ${need_pkgs[*]}"
      ;;
    dnf) dnf install -y -q "${need_pkgs[@]}" || die "依赖安装失败" ;;
    yum) yum install -y -q "${need_pkgs[@]}" || die "依赖安装失败" ;;
  esac
  ok "依赖安装完成"
fi

# ---------- 3. 安装 / 更新二进制 ----------
step 3 "安装面板程序"
# 放在 /usr/local/bin 而不是 /tmp：部分服务器把 /tmp 挂载为 noexec，会导致无法执行
TMP_BIN="$(mktemp /usr/local/bin/.hello-panel.XXXXXX)"
cleanup_tmp() { rm -f "$TMP_BIN" "$TMP_BIN.sha256" "$BIN.new"; }
trap 'cleanup_tmp' EXIT

if [ -n "$BINARY" ]; then
  [ -f "$BINARY" ] || die "指定的二进制不存在：$BINARY"
  install -m 755 "$BINARY" "$TMP_BIN"
  info "使用本地二进制：$BINARY"
else
  URL="$BASE_URL/hello-panel-linux-$ARCH"
  info "下载：$URL"
  curl -fL --retry 3 --retry-delay 2 --connect-timeout 15 --max-time 300 "$URL" -o "$TMP_BIN" \
    || die "下载失败。若是内网/离线环境，请用 --binary 指定本地二进制，或设置 HP_DOWNLOAD_BASE"
  chmod +x "$TMP_BIN"
fi

# 若下载源同时提供 .sha256 校验文件，则校验后再安装（可选）
if [ -z "$BINARY" ] && command -v sha256sum >/dev/null 2>&1; then
  if curl -fsSL --max-time 20 "$URL.sha256" -o "$TMP_BIN.sha256" 2>/dev/null; then
    EXPECTED="$(awk '{print $1}' "$TMP_BIN.sha256" | head -n1)"
    ACTUAL="$(sha256sum "$TMP_BIN" | awk '{print $1}')"
    rm -f "$TMP_BIN.sha256"
    if [ -n "$EXPECTED" ] && [ "$EXPECTED" != "$ACTUAL" ]; then
      die "二进制校验失败（期望 $EXPECTED，实际 $ACTUAL），请检查下载源是否被篡改"
    fi
    [ -n "$EXPECTED" ] && ok "SHA256 校验通过"
  fi
fi

"$TMP_BIN" version >/dev/null 2>&1 || die "下载的文件无法运行（架构不匹配？），请确认服务器架构为 $ARCH"
NEW_VER="$("$TMP_BIN" version 2>/dev/null | head -n1)"
ok "$NEW_VER"

EXISTING=0
[ -f "$CONFIG" ] && EXISTING=1

if [ "$EXISTING" -eq 1 ] && [ "$FORCE" -eq 0 ]; then
  info "检测到已安装，保留现有配置与账号，仅更新程序"
fi
# 先落到同目录临时文件再 mv，避免正在运行的可执行文件被覆盖时报「Text file busy」
install -m 755 "$TMP_BIN" "$BIN.new"
mv -f "$BIN.new" "$BIN"
ok "已安装到 $BIN"
ln -sfn "$BIN" /usr/local/bin/hi
ok "已创建终端菜单命令：hi"

# ---------- 4. 目录与端口 ----------
step 4 "准备目录与端口"
mkdir -p "$CONFIG_DIR" "$DATA_DIR" "$WEB_ROOT" /var/log/hello-panel
chmod 700 "$CONFIG_DIR" "$DATA_DIR"
ok "目录：$CONFIG_DIR / $DATA_DIR / $WEB_ROOT"

if systemctl is-active --quiet hello-panel 2>/dev/null; then
  info "停止运行中的面板服务"
  systemctl stop hello-panel || warn "停止旧面板服务失败，将继续安装"
  sleep 1
fi

PORT_FROM_CONFIG=""
if [ -f "$CONFIG" ]; then
  PORT_FROM_CONFIG="$(sed -n 's/.*"listen"[[:space:]]*:[[:space:]]*"[^"]*:\([0-9][0-9]*\)".*/\1/p' "$CONFIG" | head -n1)"
fi

if [ -z "$PORT" ] && [ -n "$PORT_FROM_CONFIG" ]; then
  PORT="$PORT_FROM_CONFIG"
  info "沿用现有端口：$PORT"
fi

port_in_use() {
  local p=$1
  if command -v ss >/dev/null 2>&1; then
    ss -lntH 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$p$"
  elif command -v netstat >/dev/null 2>&1; then
    netstat -lnt 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$p$"
  else
    return 1
  fi
}

if [ -z "$PORT" ]; then
  if ! port_in_use 32188; then
    PORT=32188
    info "使用默认端口：32188"
  else
    PORT="$("$BIN" pick-port)"
    info "32188 已被占用，自动选择空闲端口：$PORT"
  fi
elif port_in_use "$PORT"; then
  if [ "$EXISTING" -eq 1 ] && [ "$PORT" = "$PORT_FROM_CONFIG" ] && systemctl is-active --quiet hello-panel; then
    info "端口 $PORT 正被现有面板占用，继续使用"
  else
    NEW_PORT="$("$BIN" pick-port)"
    warn "端口 $PORT 已被占用，自动改用 $NEW_PORT"
    PORT="$NEW_PORT"
  fi
fi
ok "面板端口：$PORT"

if [ "$OPEN_FIREWALL" -eq 1 ]; then
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow "$PORT/tcp" >/dev/null 2>&1 && ok "ufw 已放行 $PORT/tcp" || warn "ufw 放行失败，请手动执行：ufw allow $PORT/tcp"
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    firewall-cmd --permanent --add-port="$PORT/tcp" >/dev/null 2>&1 && firewall-cmd --reload >/dev/null 2>&1 \
      && ok "firewalld 已放行 $PORT/tcp" || warn "firewalld 放行失败，请手动执行：firewall-cmd --permanent --add-port=$PORT/tcp && firewall-cmd --reload"
  else
    warn "未检测到 ufw/firewalld，请手动放行端口"
  fi
fi

# ---------- 5. Nginx 与 Docker ----------
step 5 "检查 Nginx 与 Docker"
if command -v nginx >/dev/null 2>&1; then
  ok "Nginx 已安装：$(nginx -v 2>&1 | sed 's/nginx version: //')"
elif [ "$WITH_NGINX" -eq 0 ]; then
  warn "按参数跳过 Nginx 安装"
elif command -v apache2 >/dev/null 2>&1 || command -v httpd >/dev/null 2>&1; then
  warn "检测到 Apache，为避免端口冲突，未自动安装 Nginx。需要时可手动安装并停用 Apache"
else
  info "正在安装 Nginx…"
  case "$PKG" in
    apt) apt-get install -y -qq nginx >/dev/null 2>&1 || warn "Nginx 安装失败（不影响面板本身，网站功能暂不可用）" ;;
    dnf) dnf install -y -q nginx >/dev/null 2>&1 || warn "Nginx 安装失败（不影响面板本身）" ;;
    yum) yum install -y -q nginx >/dev/null 2>&1 || warn "Nginx 安装失败（不影响面板本身）" ;;
  esac
  if command -v nginx >/dev/null 2>&1; then
    systemctl enable --now nginx >/dev/null 2>&1 || true
    ok "Nginx 安装完成"
  fi
fi

# Docker：PHP 多版本与数据库图标依赖它；安装面板时默认一起装好。
if [ "$WITH_DOCKER" -eq 0 ]; then
  warn "按参数跳过 Docker 安装"
elif command -v docker >/dev/null 2>&1; then
  if [ -e /run/systemd/system ]; then
    systemctl enable --now docker >/dev/null 2>&1 || true
  fi
  if docker info >/dev/null 2>&1; then
    ok "Docker 已安装并运行"
  else
    service docker start >/dev/null 2>&1 || true
    if docker info >/dev/null 2>&1; then
      ok "Docker 已安装并启动"
    else
      warn "Docker 已安装，但服务未能启动，可在应用商店中重试"
    fi
  fi
else
  info "正在安装 Docker…"
  case "$PKG" in
    apt)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq >>"$LOG_FILE" 2>&1 || true
      apt-get install -y -qq docker.io >>"$LOG_FILE" 2>&1 || true
      ;;
    dnf)
      dnf install -y -q docker-ce docker-ce-cli containerd.io >>"$LOG_FILE" 2>&1 || dnf install -y -q docker >>"$LOG_FILE" 2>&1 || true
      ;;
    yum)
      yum install -y -q docker-ce docker-ce-cli containerd.io >>"$LOG_FILE" 2>&1 || yum install -y -q docker >>"$LOG_FILE" 2>&1 || true
      ;;
  esac
  if ! command -v docker >/dev/null 2>&1; then
    info "系统软件源安装失败，尝试 Docker 官方脚本（阿里云镜像）…"
    if curl -fsSL --connect-timeout 10 --max-time 30 https://get.docker.com -o /tmp/get-docker.sh >>"$LOG_FILE" 2>&1; then
      sh /tmp/get-docker.sh --mirror Aliyun >>"$LOG_FILE" 2>&1 || true
      rm -f /tmp/get-docker.sh
    fi
  fi
  if command -v docker >/dev/null 2>&1; then
    if [ -e /run/systemd/system ]; then
      systemctl enable --now docker >>"$LOG_FILE" 2>&1 || true
    else
      service docker start >>"$LOG_FILE" 2>&1 || true
    fi
    if docker info >/dev/null 2>&1; then
      ok "Docker 安装完成并已启动"
    else
      warn "Docker 已安装，但服务未能启动，可在应用商店中重试"
    fi
  else
    warn "Docker 安装失败，可在面板「应用商店」里点击安装 Docker 重试"
  fi
fi

# ---------- 6. 初始化配置与管理员 ----------
step 6 "初始化面板配置"
INIT_ARGS=(--config "$CONFIG" --listen "0.0.0.0:$PORT" --json)
if [ "$EXISTING" -eq 0 ]; then
  SECURITY_PATH="$(random_hex 4)"
  [ -n "$SECURITY_PATH" ] && INIT_ARGS+=(--security-path "$SECURITY_PATH")
fi
if [ -n "$PLATFORM" ]; then INIT_ARGS+=(--platform-url "$PLATFORM"); fi
if [ -n "$TOKEN" ]; then INIT_ARGS+=(--token "$TOKEN"); fi
INIT_JSON=""
set +e
INIT_JSON="$("$BIN" init "${INIT_ARGS[@]}" 2>>"$LOG_FILE")"
INIT_RC=$?
set -e
[ $INIT_RC -eq 0 ] || die "初始化失败，请查看日志：$LOG_FILE"
[ -n "$INIT_JSON" ] || die "初始化没有返回结果，请查看日志"

NEW_PASSWORD=""
ADMIN_USER=""
MUST_CHANGE="0"
CREATED="0"
if printf '%s' "$INIT_JSON" | grep -q '"password"'; then
  NEW_PASSWORD="$(printf '%s' "$INIT_JSON" | sed -n 's/.*"password":"\([^"]*\)".*/\1/p')"
fi
if printf '%s' "$INIT_JSON" | grep -q '"username"'; then
  ADMIN_USER="$(printf '%s' "$INIT_JSON" | sed -n 's/.*"username":"\([^"]*\)".*/\1/p')"
fi
if printf '%s' "$INIT_JSON" | grep -q '"created":true'; then CREATED=1; fi
if printf '%s' "$INIT_JSON" | grep -q '"must_change":true'; then MUST_CHANGE=1; fi
[ -n "$ADMIN_USER" ] || die "初始化没有返回管理员账号，请查看日志"
chmod 600 "$CONFIG"
ok "配置：$CONFIG"
if [ "$CREATED" -eq 1 ]; then ok "管理员账号：$ADMIN_USER（首次登录需修改密码）"; else ok "管理员账号已存在，未做修改"; fi

# ---------- 7. 安装 systemd 服务 ----------
step 7 "安装系统服务"
cat > "$UNIT" <<EOF
[Unit]
Description=$PANEL_NAME · 云服务器可视化管理面板
Documentation=https://github.com/DXSDXS-PNG/hi-panel
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
Group=root
ExecStart=$BIN serve -config $CONFIG
Restart=on-failure
RestartSec=3
TimeoutStopSec=20
LimitNOFILE=65535
UMask=0022
# 面板需要读取 /root/.acme.sh、管理 Nginx 与文件，因此以 root 运行；
# 对外只暴露一个端口，并强制登录 + HTTPS。
NoNewPrivileges=false

[Install]
WantedBy=multi-user.target
EOF
chmod 644 "$UNIT"
systemctl daemon-reload
systemctl enable hello-panel >/dev/null 2>&1 || warn "设置开机自启失败"
systemctl restart hello-panel || die "面板服务启动失败，请执行 journalctl -u hello-panel -n 50 查看原因"
ok "服务已启动：hello-panel"

# 证书续签 timer（与面板内置巡检互为兜底）
cat > /etc/systemd/system/hello-panel-cert-renew.service <<EOF
[Unit]
Description=$PANEL_NAME · 证书续签检查
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=$BIN renew-certs -config $CONFIG
EOF
cat > /etc/systemd/system/hello-panel-cert-renew.timer <<EOF
[Unit]
Description=$PANEL_NAME · 每天检查证书续签

[Timer]
OnCalendar=*-*-* 03:30:00
RandomizedDelaySec=1800
Persistent=true

[Install]
WantedBy=timers.target
EOF
systemctl daemon-reload
systemctl enable --now hello-panel-cert-renew.timer >/dev/null 2>&1 || warn "证书续签定时器安装失败（面板内置巡检仍会工作）"
ok "证书续签定时器已启用"

# ---------- 8. 健康检查 ----------
step 8 "等待面板就绪"
TLS_MODE="$(sed -n 's/.*"mode"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$CONFIG" | head -n1)"
SCHEME=https
[ "$TLS_MODE" = "off" ] && SCHEME=http
READY=0
for _ in $(seq 1 40); do
  if curl -kfsS --max-time 2 "$SCHEME://127.0.0.1:$PORT/api/health" >/dev/null 2>&1; then READY=1; break; fi
  sleep 1
done
if [ "$READY" -eq 1 ]; then
  ok "健康检查通过（$SCHEME://127.0.0.1:$PORT/api/health）"
else
  warn "健康检查未通过，服务可能还在启动，请稍后访问面板"
fi

# ---------- 9. acme.sh ----------
step 9 "配置免费证书工具"
ACME_SH=""
[ -x /root/.acme.sh/acme.sh ] && ACME_SH=/root/.acme.sh/acme.sh
if command -v acme.sh >/dev/null 2>&1; then ACME_SH="$(command -v acme.sh)"; fi
if [ -n "$ACME_SH" ]; then
  ok "acme.sh 已安装：$ACME_SH"
elif ! command -v curl >/dev/null 2>&1; then
  warn "未找到 curl，跳过 acme.sh；请先安装 curl 后重新运行安装脚本"
elif [ -n "$ACME_EMAIL" ]; then
  info "正在安装 acme.sh…"
  if curl -fsS --max-time 120 https://get.acme.sh | sh -s email="$ACME_EMAIL" >>"$LOG_FILE" 2>&1; then
    ok "acme.sh 安装完成"
  else
    warn "acme.sh 安装失败，可稍后重新运行安装脚本"
  fi
else
  info "正在安装 acme.sh…"
  if curl -fsS --max-time 120 https://get.acme.sh | sh >>"$LOG_FILE" 2>&1; then
    ok "acme.sh 安装完成"
  else
    warn "acme.sh 安装失败，可稍后重新运行安装脚本"
  fi
fi

# ---------- 完成 ----------
PUBLIC_IP="$PUBLIC_IP_OVERRIDE"
if [ -z "$PUBLIC_IP" ]; then
  for url in \
    "http://metadata.tencentyun.com/latest/meta-data/public-ipv4" \
    "https://api.ipify.org" \
    "https://ifconfig.me/ip" \
    "https://ipinfo.io/ip" \
    "https://icanhazip.com"; do
    CANDIDATE="$(curl -fsS --max-time 4 "$url" 2>/dev/null | tr -d '[:space:]' || true)"
    case "$CANDIDATE" in
      ""|10.*|127.*|192.168.*|169.254.*|172.1[6-9].*|172.2[0-9].*|172.3[0-1].*|*[!0-9a-fA-F:.]*) continue ;;
    esac
    PUBLIC_IP="$CANDIDATE"
    break
  done
fi
if [ -z "$PUBLIC_IP" ]; then
  PUBLIC_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
fi
[ -n "$PUBLIC_IP" ] || PUBLIC_IP="<服务器公网IP>"

ACCESS_PATH="$(sed -n 's/.*"security_path"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$CONFIG" 2>/dev/null | head -n1)"
ENTRY_URL="$SCHEME://$PUBLIC_IP:$PORT"
if [ -n "$ACCESS_PATH" ]; then
  ENTRY_URL="$ENTRY_URL/$ACCESS_PATH"
fi

printf '\n%s==============================================%s\n' "$C_GREEN" "$C_RESET"
printf '%s  %s 安装完成%s\n' "$C_BOLD" "$PANEL_NAME" "$C_RESET"
printf '%s==============================================%s\n' "$C_GREEN" "$C_RESET"
printf '  面板地址: %s\n' "$ENTRY_URL"
printf '  面板账号: %s\n' "$ADMIN_USER"
if [ "$CREATED" -eq 1 ] && [ -n "$NEW_PASSWORD" ]; then
  printf '  面板密码: %s\n' "$NEW_PASSWORD"
else
  printf '  面板密码: 沿用原有密码（升级未修改）\n'
fi
printf '  数据目录: %s\n' "$DATA_DIR"
printf '  配置文件: %s\n' "$CONFIG"
printf '  安装日志: %s\n' "$LOG_FILE"
printf '\n  下一步：\n'
printf '   1. 在云厂商控制台「安全组」放行 TCP %s 端口（否则外网打不开）\n' "$PORT"
printf '   2. 浏览器打开上面的地址。自签证书会提示不安全，选择「继续访问」\n'
printf '   3. 登录后到「网站」里创建第一个站点；建议尽快修改面板密码\n'
printf '\n  升级：重新执行本脚本即可（保留数据与账号）\n'
printf '  卸载：bash uninstall.sh（或curl 下载后执行）\n'
printf '\n  提示：建议在安全组里把面板端口限制为仅你自己的 IP 可访问。\n'
printf '%s==============================================%s\n' "$C_GREEN" "$C_RESET"
