#!/usr/bin/env bash
# ============================================================
# Hi Panel · 卸载脚本
#
# 用法：
#   bash uninstall.sh              # 交互式确认后卸载
#   bash uninstall.sh --yes        # 无人值守卸载（保留数据）
#   bash uninstall.sh --yes --purge  # 连数据/配置一起删除
#
# 默认保留 /var/lib/hello-panel 下的数据与 /etc/hello-panel 配置，
# 方便以后重装恢复；加 --purge 才会删除。
# 网站目录 /www/wwwroot 永远保留，不会被脚本删除。
# ============================================================

set -Eeuo pipefail

BIN=/usr/local/bin/hello-panel
CONFIG_DIR=/etc/hello-panel
DATA_DIR=/var/lib/hello-panel
WEB_ROOT=/www/wwwroot
CRON_FILE=/etc/cron.d/hello-panel
LOG_DIR=/var/log/hello-panel
INSTALL_LOG=/var/log/hello-panel-install.log

ASSUME_YES=0
PURGE=0

usage() {
  cat <<'EOF'
Hi Panel · 卸载脚本

用法：
  bash uninstall.sh              交互式确认
  bash uninstall.sh --yes        无人值守（保留配置与数据）
  bash uninstall.sh --yes --purge  连配置与数据一起删除

说明：
  * 网站目录 /www/wwwroot 与用户网站文件不会被删除
  * Nginx、acme.sh 等面板安装的依赖不会被删除
EOF
  exit 0
}

while [ $# -gt 0 ]; do
  case "$1" in
    -y|--yes) ASSUME_YES=1; shift ;;
    --purge) PURGE=1; shift ;;
    -h|--help) usage ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

[ "$(id -u)" -eq 0 ] || { echo "请用 root 执行卸载" >&2; exit 1; }

echo "=============================================="
echo "  Hi Panel · 卸载"
echo "=============================================="
echo "将执行："
echo "  - 停止并删除 systemd 服务"
echo "  - 删除 $BIN"
echo "  - 删除证书续签定时器与 $CRON_FILE"
if [ "$PURGE" -eq 1 ]; then
  echo "  - 删除配置目录 $CONFIG_DIR 与数据目录 $DATA_DIR（含证书私钥，无法恢复）"
else
  echo "  - 保留配置目录 $CONFIG_DIR 与数据目录 $DATA_DIR"
fi
echo "  - 保留网站目录 $WEB_ROOT（如不需要请自行确认后删除）"
echo

if [ "$ASSUME_YES" -ne 1 ]; then
  if [ ! -t 0 ]; then
    echo "非交互环境请加 --yes 参数" >&2
    exit 1
  fi
  read -r -p "确认卸载？输入 yes 继续：" answer
  [ "$answer" = "yes" ] || { echo "已取消"; exit 0; }
fi

echo "[1/5] 停止服务"
if systemctl list-unit-files 2>/dev/null | grep -q '^hello-panel\.service'; then
  systemctl stop hello-panel 2>/dev/null || true
  systemctl disable hello-panel 2>/dev/null || true
  echo "  已停止 hello-panel.service"
else
  echo "  未安装 hello-panel.service，跳过"
fi

echo "[2/5] 删除定时器与计划任务"
for unit in hello-panel-cert-renew.timer hello-panel-cert-renew.service; do
  if [ -f "/etc/systemd/system/$unit" ]; then
    systemctl stop "$unit" 2>/dev/null || true
    systemctl disable "$unit" 2>/dev/null || true
  fi
done
rm -f /etc/systemd/system/hello-panel-cert-renew.timer \
      /etc/systemd/system/hello-panel-cert-renew.service \
      /etc/systemd/system/hello-panel.service \
      "$CRON_FILE"
rm -rf /etc/systemd/system/hello-panel.service.d
systemctl daemon-reload 2>/dev/null || true
systemctl reset-failed 2>/dev/null || true
echo "  已清理"

echo "[3/5] 删除程序文件"
rm -f "$BIN" "$BIN.new" /usr/local/bin/hi
echo "  已删除 $BIN 和 hi 命令"

echo "[4/5] 处理数据目录"
if [ "$PURGE" -eq 1 ]; then
  rm -rf "$CONFIG_DIR" "$DATA_DIR" "$LOG_DIR"
  rm -f "$INSTALL_LOG"
  echo "  已删除配置、数据与日志"
else
  echo "  已保留 $CONFIG_DIR 与 $DATA_DIR"
  echo "  如需彻底清理：rm -rf $CONFIG_DIR $DATA_DIR $LOG_DIR"
fi

echo "[5/5] 检查残留"
if command -v ss >/dev/null 2>&1; then
  PORT="$(sed -n 's/.*"listen"[[:space:]]*:[[:space:]]*"[^"]*:\([0-9][0-9]*\)".*/\1/p' "$CONFIG_DIR/config.json" 2>/dev/null | head -n1 || true)"
  if [ -n "${PORT:-}" ] && ss -lntH 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$PORT$"; then
    echo "  警告：端口 $PORT 仍有程序在监听，请手动确认：ss -lntp | grep $PORT"
  else
    echo "  未发现面板端口残留监听"
  fi
fi

echo
echo "卸载完成。网站文件仍在 $WEB_ROOT，如需删除请确认后自行操作。"
echo "Nginx / acme.sh 等依赖未被删除；如不再需要可自行卸载。"
