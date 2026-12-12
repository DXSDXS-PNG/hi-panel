# 你好面板（Hello Panel）

> 面向不懂命令行的云服务器用户：用一个网页完成**建站、传文件、开 HTTPS 证书、看监控、管进程**。
> 单二进制部署，数据留在你自己的服务器上。

你好面板是一个开源的 Linux 服务器可视化管理面板：Go 后端编译成**一个无依赖的二进制**，
前端静态资源通过 `go:embed` 打进同一个文件。安装后通过浏览器访问 `https://服务器IP:端口` 即可使用。

```
浏览器 ──HTTPS──> 你好面板（单二进制，systemd 托管）
                    ├─ 概览：CPU / 内存 / 磁盘 / 网络 / 负载
                    ├─ 文件：上传下载、在线编辑、压缩解压、权限
                    ├─ 网站：一键建站、Nginx 配置可视化与校验回滚
                    ├─ SSL：免费 DV 证书申请 + 自动续签
                    ├─ 进程与服务：systemd / 进程 / 端口 / Docker
                    ├─ 计划任务：可视化 crontab
                    ├─ 日志：journal 与日志文件、操作审计
                    └─ 终端：浏览器内 WebSocket + 本地 PTY
数据目录：/var/lib/hello-panel（状态、证书、审计日志）
```

## 快速开始

### 从 GitHub Releases 安装（推荐）

> 发布流程见 [GitHub 发布指南](docs/GitHub发布指南.md)。

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/install.sh | bash
```

固定版本（生产环境推荐，避免 latest 漂移）：

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/download/v0.1.0/install.sh | bash
```

### 自建下载源

```bash
curl -fsSL https://dl.hellopanel.dev/install.sh | bash
```

在全新的 Ubuntu / Debian / Rocky / AlmaLinux / openEuler 上，以 **root** 执行。

脚本会：

1. 检查系统、内存（< 512MB 直接提示）、架构（x86_64 / aarch64）；
2. 自动选择空闲端口，安装 Nginx（已有 Apache 时跳过）；
3. 下载二进制到 `/usr/local/bin/hello-panel`，生成配置文件；
4. 注册 systemd 服务并启动，输出面板地址、**10 位随机账号和密码**（首次登录需修改密码）；
5. 安装证书续签定时器，日志写入 `/var/log/hello-panel-install.log`。

离线 / 内网环境：

```bash
# 先把 hello-panel-linux-amd64 传到服务器
bash install.sh --binary /root/hello-panel-linux-amd64 --port 8888
```

指定平台激活码（可选，纯本地使用不需要）：

```bash
bash install.sh --token <激活码> --platform https://panel.example.com
```

卸载（网站文件永远保留）：

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/uninstall.sh | bash -s -- --yes
```

更多内容见 [部署指南](docs/部署指南.md)。

## 功能状态

| 模块 | 状态 | 说明 |
|---|---|---|
| 登录 / 会话 / CSRF / 限流 | ✅ | PBKDF2-SHA256（21 万次迭代）、HttpOnly Cookie、Origin 校验 |
| 概览监控 | ✅ | 读取 `/proc`，2 秒采样、5 分钟历史曲线 |
| 文件管理 | ✅ | 上传下载、在线编辑、压缩解压（zip/tar.gz）、权限、防路径穿越 |
| 网站管理 | ✅ | 静态 / PHP / 反向代理、20+ 伪静态模板、自定义规则、`nginx -t` 校验失败自动回滚 |
| SSL 证书 | ✅ | acme.sh + Let's Encrypt / ZeroSSL，HTTP-01，30 天自动续签、失败计数 |
| 应用商店（运行环境） | ✅ | Nginx / PHP-FPM / MariaDB / Redis 检测、apt/dnf 安装、启停、异步安装日志；PHP 7.4–8.4 多版本 Docker 运行时 |
| 进程与服务 | ✅ | systemd 启停/自启、进程列表与结束、端口占用 |
| 计划任务 | ✅ | 写 `/etc/cron.d/hello-panel`，支持立即运行验证 |
| 日志 | ✅ | journal / 日志文件 tail + 关键字过滤、操作审计 |
| 终端 | ✅ | WebSocket + PTY，支持常用命令；全屏程序（vim/htop）体验有限 |
| Docker | ✅ 基础 | 列表、启停、删除、日志 |
| 数据库管理 | ⏳ | v0.1 未实现（文档中 P1 项） |
| 网页 SSH 直连（路径 B） | ⏳ | 需要 `ssh.wasm` 等前端依赖，v0.1 未实现 |
| 平台控制台 | ✅ 轻量 | `cmd/console`：账号、激活码、服务器列表、心跳；不含计费与自动更新 |

## 可选：平台控制台

如果你想把「生成安装命令、查看服务器是否在线」也放到一个网页里，可以部署轻量控制台：

```bash
go run ./cmd/console -listen 127.0.0.1:8899 -data .dev/console/state.json \
  -public-url http://127.0.0.1:8899 -binary-dir ./bin
```

打开 `http://127.0.0.1:8899/` 注册 → 添加服务器 → 复制安装命令即可。控制台只保存
账号、激活码、主机名、版本、IP 与在线时间，不含任何服务器凭证。
详见 [平台控制台文档](docs/平台控制台.md)。

## 从源码构建

需要 Go 1.24+，不需要 Node.js（前端是原生 ES Module，无构建步骤）。

```bash
git clone <repo> hello-panel && cd hello-panel
go test ./...
bash scripts/build.sh          # 产出 bin/hello-panel-linux-amd64 等
```

本地开发（Windows / macOS / Linux 均可预览界面）：

```bash
go run ./cmd/panel serve -config .dev/config.json
# 若还没有配置，先执行：
go run ./cmd/panel init -config .dev/config.json -listen 127.0.0.1:8888
```

前端热更新：设置 `HELLO_PANEL_WEB_DIR=<repo>/web/static` 后，修改前端文件无需重新编译。

## 安全承诺（以及诚实的边界）

- 面板不保存任何云厂商 / SSH 凭证：v0.1 没有「网页填 IP 密码直连」功能；
- 只监听你指定的端口，默认 HTTPS（自签证书），强制登录；
- 不向任何第三方上报文件、命令、日志；平台心跳仅在你自己配置平台地址后发送
  **主机名、版本、IP、运行时长**；
- 面板以 root 运行（文件管理 / Nginx / systemd 需要），因此面板账号密码等同于服务器 root 权限，
  请使用强密码、限制端口来源 IP。

详见 [安全说明](docs/安全说明.md)。

## 目录结构

```
cmd/panel/          面板服务端入口（serve / init / reset-password / renew-certs / doctor ...）
cmd/console/        轻量平台控制台（账号、激活码、心跳、服务器列表）
deploy/             安装 / 卸载脚本（嵌入控制台）、systemd 单元
internal/           后端模块：auth store files sites sslcert svc cronjob logs terminal api
web/                内嵌前端（原生 ES Module + Canvas 图表，无第三方依赖）
scripts/            构建、冒烟测试、UI 截图脚本
docs/               部署、安全、API、用户与开发文档
```

## 文档

- [部署指南](docs/部署指南.md)
- [用户指南（小白版）](docs/用户指南.md)
- [安全说明](docs/安全说明.md)
- [API 文档](docs/API.md)
- [平台控制台](docs/平台控制台.md)
- [GitHub 发布指南](docs/GitHub发布指南.md)
- [开发指南与设计取舍](docs/开发指南.md)
- [验收清单现状](docs/验收清单.md)

## 已知限制

1. v0.1 未提供数据库管理、网页 SSH 直连、多用户协作；
2. 终端是自研的轻量渲染器，`vim`、`htop` 等全屏程序显示不完整，建议用 SSH；
3. 自签证书会让浏览器提示「不安全」，这是自签证书的正常现象；绑定域名后可在
   `config.json` 中换成正式证书；
4. SSL 仅支持 HTTP-01 验证（需要 80 端口可达），DNS-01 需要 DNS API 密钥，尚未实现；
5. 安装脚本面向 systemd 发行版，容器（无 systemd）环境请手动运行二进制。

## 免责声明

本项目按「现状」提供。面板拥有服务器 root 权限，任何误操作都可能影响业务；
请在测试环境验证后再用于生产，并自行做好快照与备份。
