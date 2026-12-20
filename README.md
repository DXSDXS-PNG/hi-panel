# Hi Panel（你好面板）

Hi Panel（你好面板）是一个 Linux 云服务器可视化管理面板。

GitHub: https://github.com/DXSDXS-PNG/hi-panel  
Gitee: https://gitee.com/dxs99/hi-panel

## 安装

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/install.sh | bash
```

国内 Gitee：

```bash
curl -fsSL https://gitee.com/dxs99/hi-panel/releases/download/v0.1.10/install.sh | bash
```

```text
面板地址: https://<公网IP>:<端口>/<安全入口>
面板账号: xxxxxxxxxx
面板密码: xxxxxxxxxx
```

固定版本：

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/download/v0.1.10/install.sh | bash
```

离线安装：

```bash
bash install.sh --binary /root/hello-panel-linux-amd64 --port 8888
```

卸载：

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/latest/download/uninstall.sh | bash -s -- --yes
```

## 功能

- 概览：CPU、内存、磁盘、网络、负载、历史曲线
- 网站：静态 / PHP / 反向代理、伪静态、Nginx 校验与回滚
- SSL：acme.sh、HTTP-01、自动续签
- 文件：上传下载、在线编辑、压缩解压、权限、回收站
- 数据库：MySQL / MariaDB 多版本、创建、备份
- 运行环境：PHP 多版本 Docker、Nginx、MariaDB、Redis
- 备份：文件 + 数据库、定时备份、恢复前快照
- 安全：登录审计、文件完整性、白名单、隔离、AI 分析
- 进程与服务、计划任务、日志、网页终端
- 远程工具：Windows `hi.exe`，服务器列表、SSH 终端、SFTP 文件管理
- 移动端适配

## 构建

```bash
git clone https://github.com/DXSDXS-PNG/hi-panel.git
cd hi-panel
go test ./...
bash scripts/build.sh

# Windows 远程工具
go build -ldflags "-H=windowsgui" -o hi.exe ./cmd/hi
```

## 文档

- [部署指南](docs/部署指南.md)
- [用户指南](docs/用户指南.md)
- [安全说明](docs/安全说明.md)
- [API](docs/API.md)
- [开发指南](docs/开发指南.md)
