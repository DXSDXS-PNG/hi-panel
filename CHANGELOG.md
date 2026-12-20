# 更新日志

## v0.1.12

- **在线编辑器**：主题切换改为两款深色主题（Material Darker / Base16 Dark），修复切换后文字不可读的问题。

## v0.1.11

- **在线编辑器**：升级为 CodeMirror 代码编辑器，支持语法高亮、行号、多文件标签、目录树、搜索替换、跳转行、字号和主题切换。
- **文件管理**：目录不存在时可直接点击创建目录，不再只显示读取失败。

## v0.1.10

- **Docker 镜像**：数据库和 PHP 镜像改用完整地址 `docker.io/library/...`，修复 Podman 兼容模式下 `short-name resolution` 拉取失败。
- **安装脚本**：RHEL 系系统优先尝试 Docker CE，避免默认装成 Podman 的 docker 兼容命令。

## v0.1.9

- **安装脚本**：默认一并安装并启动 Docker，可用 `--no-docker` 跳过。
- **应用商店**：Docker 缺失时改为「安装 Docker」按钮，点击即可自动安装，不再只显示拦截提示。
- **数据库管理**：移除数据库弹窗里的「终端」入口。
- **PHP / 数据库安装**：检测到 Docker 缺失时先自动安装 Docker，完成后继续原操作。

## v0.1.8

- **SSL**：支持单域名证书，也可按需勾选站点域名申请；不再强制证书覆盖站点全部域名。
- **建站**：输入哪个域名就只使用哪个域名，不再自动附加 `www`。

## 未发布

- **应用商店（运行环境）**：Nginx / PHP-FPM / MariaDB / Redis 检测、apt/dnf 安装、启停与异步安装日志；宝塔等外部服务只检测不接管。
- **PHP 多版本（Docker）**：PHP 7.4–8.4 版本 + 扩展选择，自动构建镜像、启动容器并映射 `127.0.0.1:900X`；建站时可直接选择 Docker PHP 版本。
- **伪静态**：内置 20+ 常用程序模板，模板内容可编辑，新增「自定义」模式和逐站 `rewrite` 规则。
- **SSL**：修复证书机构选择不生效；取消 24 小时硬限制（只阻止并发申请）；导入站点改为只读，避免改写宝塔配置。
- **宝塔 Nginx 接入**：支持 `/www/server/panel/vhost/nginx` 配置目录，文档补充接入方法。
- **PHP-FPM 探测**：兼容 Debian、RHEL `/run/php-fpm/*.sock` 和宝塔 `/tmp/php-cgi-*.sock`。

## v0.1.0（2026-11-24）

首个可运行版本，覆盖开发文档 M1–M6 的主体能力。

### 新增

- **单二进制面板服务**：Go 标准库实现，前端 `go:embed` 打包，无运行时依赖。
- **安装脚本**：apt / dnf / yum 自适应、内存与架构预检、端口占用自动切换、
  幂等安装、systemd 服务、健康检查、安装日志、一键卸载。
- **登录安全**：PBKDF2-SHA256（210,000 次迭代）密码、HttpOnly 会话 Cookie、
  双提交 CSRF、Origin 校验、同 IP 5 次失败锁 10 分钟、首次登录强制改密、
  `reset-password` CLI（忘记密码时使用）。
- **概览**：CPU / 内存 / 交换分区 / 磁盘 / 网络速率 / 负载 / 运行时长，
  2 秒采样、5 分钟趋势图，原生 Canvas 绘制。
- **文件管理**：列目录、上传（拖拽 + 进度）、下载、在线编辑、新建、重命名、
  权限、删除（二次确认）、zip/tar.gz 压缩与解压、路径穿越与 zip-slip 防护。
- **网站管理**：静态 / PHP / 反向代理建站、WordPress/ThinkPHP/Laravel 伪静态、
  自定义 Nginx 指令、`nginx -t` 校验失败自动回滚、启停、原始配置编辑、
  扫描并导入已有站点。
- **SSL 证书**：acme.sh 集成（Let's Encrypt / ZeroSSL / Buypass / Google）、
  HTTP-01、24 小时/域名限流、到期前 30 天自动续签（内置巡检 + systemd timer）、
  连续失败计数与页面告警、域名解析检查。
- **进程与服务**：systemd 服务启停/自启、进程列表与结束、端口占用、Docker 基础管理。
- **计划任务**：可视化 crontab（5 段校验 + 中文频率描述），写入
  `/etc/cron.d/hello-panel`，支持立即运行查看输出。
- **日志**：journal 与日志文件 tail + 关键字高亮，操作审计（不记录凭证）。
- **网页终端**：自研 WebSocket + Linux PTY，支持常用命令与窗口尺寸同步。
- **平台控制台（可选）**：`cmd/console` 提供账号、一次性激活码、服务器列表与心跳；
  内置并分发安装/卸载脚本与 Linux 二进制；面板激活后自动保存长期心跳 token。
- **测试与工具**：Go 单元测试、`scripts/smoke.mjs` 接口冒烟（23 项）、
  `scripts/platform-smoke.mjs` 绑定链路冒烟、`scripts/ui-dom-test.mjs` 前端 DOM 测试（linkedom，14 项）、
  `scripts/ui-check.mjs` 截图检查、`scripts/build.sh` 交叉编译与打包。

### 已知限制

- 未实现数据库管理、DNS-01、网页 SSH 直连、多用户 / 2FA；
- 终端对 vim / htop 等全屏程序支持有限；
- 安装脚本尚未在真实云服务器上完成三发行版回归（见验收清单）。
