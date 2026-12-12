# 把「Hi Panel」发布到 GitHub

可以。GitHub 适合做两件事：

1. **托管源码和构建流程**（Actions 自动测试、编译、打包）；
2. **托管下载文件**（Releases 里的 `install.sh` 和 Linux 二进制）。

不建议只把 `install.sh` 扔在仓库根目录用 `raw.githubusercontent.com` 直接跑：raw 文件没有版本号、没有校验和，脚本更新会直接影响所有用户。推荐用 **Git tag + GitHub Release**。

> 下文把 `OWNER/REPO` 换成你的 GitHub 用户名和仓库名，例如 `alice/hello-panel`。

---

## 1. 准备仓库

1. 在 GitHub 新建一个 **Public** 仓库（私有仓库的 Release 资产下载需要登录，`curl` 安装命令会失效）；
2. 建议开启 2FA，并给 `v*` 标签加保护规则；
3. 先确定许可证（当前仓库还没有 `LICENSE`）：
   - MIT：最简单，允许商用和闭源分发；
   - Apache-2.0：同样宽松，额外包含专利授权条款；
   - GPL-3.0：衍生作品必须开源。

许可证是法律选择，建议按你的分发计划决定；没有许可证时默认是“保留所有权利”，不适合公开分发。

推送代码：

```bash
cd hello-panel
git remote add origin git@github.com:OWNER/REPO.git
git branch -M main
git push -u origin main
```

## 2. 仓库里已经准备好的工作流

### `.github/workflows/ci.yml`

每次 push / PR 自动执行：

- `gofmt` 检查；
- `go vet ./...`；
- `go test ./...`；
- `go build ./...`；
- `bash -n` 检查安装/卸载脚本；
- `node --check` 检查前端 ES Module 语法。

### `.github/workflows/release.yml`

推送 `v*` 标签时自动：

1. 在 Ubuntu runner 上跑测试；
2. 交叉编译 `linux/amd64`、`linux/arm64` 的面板与控制台；
3. 生成每个二进制的 `.sha256` 和 `SHA256SUMS`；
4. 生成带文档的 `.tar.gz`；
5. **把 `install.sh` 里的默认下载地址替换为当前仓库的 Release 地址**；
6. 创建 GitHub Release 并上传所有资产。

> 第 5 步很关键：Release 里的 `install.sh` 不再依赖 `dl.hellopanel.dev`，而是从
> `https://github.com/OWNER/REPO/releases/latest/download/` 下载二进制。

## 3. 发布第一个版本

```bash
git tag -a v0.1.0 -m "Hi Panel v0.1.0"
git push origin v0.1.0
```

然后打开仓库的 **Actions** 页面，等待 `Release` 工作流完成。完成后在 **Releases** 里会看到：

| 资产 | 用途 |
|---|---|
| `install.sh` | 一键安装脚本（默认从本 Release 下载二进制） |
| `uninstall.sh` | 卸载脚本 |
| `hello-panel-linux-amd64` | x86_64 面板二进制 |
| `hello-panel-linux-arm64` | ARM64 面板二进制 |
| `hello-panel-linux-*.sha256` | 二进制校验值 |
| `hello-panel-console-linux-*` | 平台控制台二进制 |
| `hello-panel-0.1.0-linux-*.tar.gz` | 含文档、systemd 单元的完整包 |
| `SHA256SUMS` / `SHA256SUMS.release` | 校验和清单 |

## 4. 安装命令

最新版：

```bash
curl -fsSL https://github.com/OWNER/REPO/releases/latest/download/install.sh | bash
```

固定版本（推荐生产环境使用，避免 latest 漂移）：

```bash
curl -fsSL https://github.com/OWNER/REPO/releases/download/v0.1.0/install.sh | bash
```

服务器只有 wget：

```bash
wget -qO- https://github.com/OWNER/REPO/releases/latest/download/install.sh | bash
```

如果使用仓库里的 raw 脚本（不是 Release 资产），需要显式告诉脚本从哪里下载二进制：

```bash
curl -fsSL https://raw.githubusercontent.com/OWNER/REPO/main/deploy/install.sh \
  | bash -s -- --base-url https://github.com/OWNER/REPO/releases/latest/download
```

`--base-url` 指向的目录必须包含：

```text
hello-panel-linux-amd64
hello-panel-linux-arm64
hello-panel-linux-amd64.sha256
hello-panel-linux-arm64.sha256
```

我们的 `install.sh` 会在下载后尝试读取 `$URL.sha256` 做校验；GitHub Release 已经自动生成这些文件。

## 5. 国内访问与镜像

GitHub 在国内部分网络下可能很慢，`releases/latest/download` 还会 302 到
`objects.githubusercontent.com`。生产分发建议：

1. **对象存储 + 自定义域名**（推荐）
   - Cloudflare R2 / 阿里云 OSS / 腾讯云 COS；
   - 在 CI 里加一步，把 `release/` 同步到 bucket；
   - 安装命令加 `--base-url https://dl.example.com/hello-panel`。
2. **反向代理 / CDN**
   - 用 Nginx 反代 GitHub Release，或者用 Cloudflare Workers 做缓存；
   - 注意 Release 资源会重定向，代理要跟随重定向。
3. **第三方加速站（不推荐用于 root 脚本）**
   - 例如 `ghproxy.net`、`gh-proxy.com` 等；
   - 它们能看到并修改脚本内容，等于把 root 权限交给第三方；
   - 如果必须用，至少把 `install.sh` 固定到具体版本，并人工核对内容。

示例（仅演示形式，不代表推荐）：

```bash
curl -fsSL https://ghproxy.net/https://github.com/OWNER/REPO/releases/download/v0.1.0/install.sh \
  | bash -s -- --base-url https://ghproxy.net/https://github.com/OWNER/REPO/releases/download/v0.1.0
```

## 6. 安全与维护清单

- [ ] Release 只从**受保护的 tag** 构建；
- [ ] 仓库开启 2FA；
- [ ] 不在脚本里写任何密码、Token、私钥；
- [ ] 每个版本保留 `.sha256`，安装脚本默认校验；
- [ ] 重要客户使用**固定版本**的安装 URL，而不是 `latest`；
- [ ] 升级前先看 `CHANGELOG.md`；
- [ ] 定期清理旧 Release 的二进制，避免仓库存储无限增长；
- [ ] 如果要商用，先确定许可证和免责声明；
- [ ] 不要把 Actions 的 `GITHUB_TOKEN` 权限开到 `write-all`，当前工作流只需要 `contents: write`。

## 7. 常见问题

**Actions 没有触发**

- 确认推的是 `v*` 标签，例如 `v0.1.0`，不是 `0.1.0`；
- 确认仓库的 Actions 没有被禁用（Settings → Actions → General）。

**Release 资产 404**

- `latest/download/...` 只在有 Release 时有效；
- 检查文件名大小写，GitHub 区分大小写；
- 私有仓库无法匿名下载。

**安装脚本仍去 `dl.hellopanel.dev`**

- 你用的可能是仓库里的 raw 脚本，而不是 Release 里被替换过的 `install.sh`；
- 加 `--base-url` 指向 Release 目录，或改用 Release 资产。

**`curl | bash` 安全吗**

- 它会把远程脚本直接交给 root shell；
- 更保守的方式是：
  ```bash
  curl -fsSLO https://github.com/OWNER/REPO/releases/latest/download/install.sh
  less install.sh      # 先看一遍
  bash install.sh
  ```
- 我们的脚本没有交互式 `read`，可以安全地用管道执行；但“先下载再看”永远更稳。

**Release 下载很慢**

- 用对象存储 + 自定义域名；
- 或者在 CI 里额外上传一份到 OSS/COS/R2，安装时用 `--base-url` 指向镜像。
