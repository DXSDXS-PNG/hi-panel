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
curl -fsSL https://gitee.com/dxs99/hi-panel/releases/download/v0.1.16/install.sh | bash
```

```text
面板地址: https://<公网IP>:<端口>/<安全入口>
面板账号: xxxxxxxxxx
面板密码: xxxxxxxxxx
```

固定版本：

```bash
curl -fsSL https://github.com/DXSDXS-PNG/hi-panel/releases/download/v0.1.16/install.sh | bash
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
- 移动端适配

## 终端管理菜单

安装后面板服务器上可以直接输入：

```bash
hi
```

会打开类似宝塔 `bt` 的终端管理菜单，可以查看面板信息、修改密码、修改用户名、修改端口、修改安全入口、启停服务、查看日志、清除登录限制和清除登录会话。

没有 `hi` 命令的旧版本可以直接运行：

```bash
hello-panel menu
```

## 升级

面板不包含在线自更新和远程应用仓库。需要升级时重新执行安装脚本即可，现有配置、账号和站点数据会保留。

## 构建

```bash
git clone https://github.com/DXSDXS-PNG/hi-panel.git
cd hi-panel
go test ./...
bash scripts/build.sh
```

## 文档

- [部署指南](docs/部署指南.md)
- [用户指南](docs/用户指南.md)
- [安全说明](docs/安全说明.md)
- [API](docs/API.md)
- [开发指南](docs/开发指南.md)
