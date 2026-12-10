# API 文档（v0.1）

面板自身就是一个 HTTP(S) 服务，接口前缀为 `/api`。除特别说明外，所有接口都需要登录。

## 1. 约定

### 响应结构

```json
{ "code": 0, "msg": "ok", "data": { } }
```

- `code = 0` 表示成功；非 0 为业务错误码；
- HTTP 状态码同时保持语义正确（400 / 401 / 403 / 404 / 409 / 429 / 500）；
- 失败时也可能带 `data`（例如证书申请失败的 `log`）。

### 认证

1. `POST /api/auth/login` 成功后，服务端下发两个 Cookie：
   - `hp_sid`：会话令牌（HttpOnly）
   - `hp_csrf`：CSRF 令牌（前端可读）
2. 所有写请求（POST/PUT/PATCH/DELETE）必须带请求头：
   ```
   X-CSRF-Token: <hp_csrf 的值>
   ```
3. 请求来源（`Origin` / `Referer`）必须与面板 Host 一致。

### 错误码

| code | 含义 |
|---|---|
| 0 | 成功 |
| 1001 | 参数错误 |
| 1002 | 未登录 / 会话失效 |
| 1003 | 无权限 / CSRF 校验失败 |
| 1004 | 资源不存在 |
| 1005 | 冲突（重名、已初始化等） |
| 1006 | 请求过于频繁（登录限流、证书频率限制） |
| 1007 | 面板尚未初始化 |
| 1008 | 需要先修改初始密码 |
| 1009 | 功能未启用（如未安装 Nginx） |
| 1500 | 服务端内部错误 |
| 2001 | 系统命令执行失败（Nginx / acme.sh / systemctl 等） |

### 示例（curl）

```bash
# 登录（自签证书加 -k）
curl -kc /tmp/hp.cookie -k -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"你的密码"}' \
  https://127.0.0.1:8888/api/auth/login

CSRF=$(awk '$6=="hp_csrf"{print $7}' /tmp/hp.cookie)

# 读概览
curl -kb /tmp/hp.cookie -k https://127.0.0.1:8888/api/system/overview

# 写请求（必须带 CSRF）
curl -kb /tmp/hp.cookie -k -H "X-CSRF-Token: $CSRF" \
  -H 'Content-Type: application/json' \
  -d '{"path":"/www/wwwroot/demo"}' \
  https://127.0.0.1:8888/api/files/mkdir
```

## 2. 公开接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查，返回状态、版本、运行秒数 |
| GET | `/api/meta` | 面板名称、版本、是否需要初始化、功能开关、主机名 |
| POST | `/api/auth/setup` | 首次创建管理员 `{username, password, panel_name?}`，仅当无用户时可用 |
| POST | `/api/auth/login` | 登录 `{username, password}` |

## 3. 账号

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/auth/me` | 当前用户、CSRF、会话过期时间 |
| POST | `/api/auth/logout` | 退出（删除当前会话） |
| POST | `/api/auth/change-password` | `{old_password, new_password}`，成功后其他会话失效 |

## 4. 系统

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/system/overview` | 最新快照 + 最近 5 分钟历史点（2 秒采样） |
| GET | `/api/system/processes?limit=100` | 进程列表；不支持时 `supported=false` |
| POST | `/api/system/processes/kill` | `{pid, signal, confirm}`；保护 PID 1 与自身 |
| GET | `/api/system/ports` | 监听端口及所属进程 |
| GET | `/api/system/services?q=nginx` | systemd 服务列表 |
| POST | `/api/system/services/action` | `{name, action, confirm}`，action: start/stop/restart/reload/enable/disable |
| GET | `/api/system/docker` | Docker 容器列表 |
| POST | `/api/system/docker/action` | `{id, action, confirm}`，action: start/stop/restart/remove |
| GET | `/api/system/docker/logs?id=` | 最近 300 行容器日志 |
| GET | `/api/system/info` | 运行环境信息（Go 版本、路径、监听地址等） |

## 5. 文件

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/files?path=/www` | 列目录；不传 path 时使用第一个允许根目录 |
| GET | `/api/files/stat?path=` | 单个文件/目录信息 |
| GET | `/api/files/read?path=` | 读取文本（最大 2MB，二进制会被拒绝） |
| POST | `/api/files/write` | `{path, content}`，原子写入，保留原权限 |
| POST | `/api/files/mkdir` | `{path}` |
| POST | `/api/files/rename` | `{src, dst, overwrite}` |
| POST | `/api/files/chmod` | `{path, mode}`，mode 为八进制字符串 |
| POST | `/api/files/delete` | `{paths: [], confirm: true}`，最多 100 项，返回失败明细 |
| POST | `/api/files/upload` | multipart：`path`（目录）+ `file` |
| GET | `/api/files/download?path=` | 以附件下载，支持 Range |
| POST | `/api/files/compress` | `{paths: [], dest}`，支持 .zip / .tar / .tar.gz / .tgz |
| POST | `/api/files/extract` | `{path, dest}`，支持同上的解压格式，带 zip-slip 防护 |

路径安全：所有路径必须位于 `allowed_roots` 内；面板数据目录及其上级不可访问；
`/`、`/etc`、`/usr`、`/boot`、`/proc` 等系统目录不可删除 / 改名 / 改权限。

## 6. 网站

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/sites` | 站点列表 + Nginx 状态 + 伪静态模板 |
| POST | `/api/sites` | 建站 `{domain, root_path, type, proxy_to, php_version, template, rewrite, custom, remark}` |
| POST | `/api/sites/update` | 修改站点（域名不可改） |
| POST | `/api/sites/delete` | `{domain, remove_root, confirm}` |
| POST | `/api/sites/toggle` | `{domain, enabled}` |
| GET | `/api/sites/config?domain=` | 读取原始 Nginx 配置 |
| POST | `/api/sites/config` | `{domain, content}`，保存前 `nginx -t`，失败回滚 |
| GET | `/api/sites/scan` | 扫描配置目录中已有的站点 |
| POST | `/api/sites/import` | `{domain, root}` 导入已有站点 |
| POST | `/api/sites/reload` | 手动测试并重载 Nginx |

`type`：`static` / `php` / `proxy`；`template`：`default` / `wordpress` / `discuz` / `custom` 等 20+ 个，`rewrite` 可覆盖模板内容。

## 7. 证书

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/ssl` | 证书列表、可用性、CA 选项、可申请域名 |
| POST | `/api/ssl/issue` | `{domain, method:"http01", ca, webroot}`；同一域名只阻止并发申请，不强制 24 小时限制 |
| POST | `/api/ssl/renew` | `{domain, force}` |
| POST | `/api/ssl/install-acme` | `{email}` 安装 acme.sh |
| GET | `/api/ssl/check-domain?domain=` | 检查域名是否解析到本机 |

### 应用商店

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/apps` | 运行环境列表、包管理器、最近安装任务 |
| POST | `/api/apps/install` | `{id}`，启动异步安装，返回 `job_id` |
| GET | `/api/apps/job?id=` | 查询安装任务状态与日志 |
| POST | `/api/apps/control` | `{id, action}`，action 为 `start` / `stop` / `restart` |

`id`：`nginx` / `php` / `mariadb` / `redis`。安装只调用 apt / dnf / yum，不编译源码；由宝塔等外部面板管理的服务会标记为 `external`，面板不接管。

### PHP 多版本（Docker）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/apps/php` | PHP 版本、扩展、Docker 状态、已安装运行时 |
| POST | `/api/apps/php/install` | `{version, extensions:[], port}`，异步构建镜像并启动容器 |
| POST | `/api/apps/php/control` | `{container, action}`，action 为 `start` / `stop` / `restart` / `remove` |

容器名格式 `hello-panel-php-<版本>-<端口>`，只映射 `127.0.0.1:<端口>:9000`；建站时把 PHP 地址填成该端口即可。

## 8. 计划任务

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/tasks` | 任务列表与中文频率描述 |
| POST | `/api/tasks` | `{name, cron, command, enabled}` |
| POST | `/api/tasks/update` | `{id, name, cron, command, enabled}` |
| POST | `/api/tasks/toggle` | `{id, enabled}` |
| POST | `/api/tasks/delete` | `{id, confirm}` |
| POST | `/api/tasks/run` | `{id}` 立即执行一次并返回输出（最长 2 分钟） |

任务写入 `/etc/cron.d/hello-panel`，以 root 执行。

## 9. 日志与审计

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/logs/sources` | journal 服务与日志文件列表 |
| GET | `/api/logs?source=journal:nginx&lines=200&q=error` | 读取日志，按关键字过滤 |
| GET | `/api/audit?limit=100` | 操作审计（新 → 旧） |

`source` 支持 `journal:<unit>` 与 `file:<绝对路径>`；文件路径必须在 `/var/log`、
Nginx 日志目录或 `/www/wwwlogs` 下。

## 10. 设置

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/settings` | 面板信息（平台 Token 会掩码） |
| POST | `/api/settings` | 修改面板名称、证书邮箱、CA、平台地址/Token |

## 11. 终端 WebSocket

```
GET /api/terminal/ws
Upgrade: websocket
Origin: https://<面板地址>   （必须与 Host 一致）
```

- 服务端 → 客户端：
  - 文本帧：`{"type":"ready","shell":"/bin/bash","pid":123}`
  - 文本帧：`{"type":"exit"}` / `{"type":"error","message":"..."}`
  - 二进制帧：终端原始输出（UTF-8 字节）
- 客户端 → 服务端（文本帧 JSON）：
  - `{"type":"input","data":"ls\r"}`
  - `{"type":"resize","cols":120,"rows":32}`
- 服务端每 30 秒发送 ping；空闲 30 分钟断开。

## 12. 频率与限制

| 限制 | 值 |
|---|---|
| 登录失败 | 5 次 / 10 分钟锁定（按 IP） |
| 证书申请 | 同一域名并发申请会被拒绝；不强制 24 小时限制，CA 配额另计（Let's Encrypt 同一组域名每周最多 5 张重复证书） |
| 单文件上传 | 默认 2GB（`max_upload_mb`） |
| 在线编辑 | 2MB（超过提示下载编辑） |
| JSON 请求体 | 2MB |
| 删除文件 | 单次最多 100 项 |
