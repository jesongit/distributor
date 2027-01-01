# Distributor

**客户端接入**　[多入口下载指南](https://cdn.pid.im/docs/integration/) · [v1 示例](examples/download.mjs)。Agent 和 R2 均提供完整的公开项目目录、节点目录与最新签名清单。客户端可在无法连接官网和 GitHub 时使用任一可达节点启动。

**节点同步**　从 v0.5.0 起，Agent 和 S3/R2 推送任务可以从已就绪的其他节点拉取 v2 对象，按实测速度选择线路，失败时回退上游。见[节点间自动择优](docs/V2.md#节点间自动择优)。

用于公开文件的版本发布和镜像。Go 程序负责生成签名清单、拉取快照、静态下载和 S3 推送。Astro、Starlight、Vue 3 共用一个 Pages 站点。GitHub Pages 工作台可直接管理公开仓库。

[公开目录](https://cdn.pid.im/) · [管理后台](https://cdn.pid.im/admin/) · [v2 签名目录](https://cdn.pid.im/api/v2/catalog.json) · [发布记录](https://github.com/jesongit/distributor/actions/workflows/publish.yml)

## 管理节点和项目

进入[控制台](https://cdn.pid.im/admin/)先验证现有 GitHub 令牌和仓库写入权限。已在本机加密保存时，只需用本地密码解锁。刷新、锁定或闲置 15 分钟后需要重新验证。控制台的访问限制不会改变公开仓库和下载目录的可见性。

- 在「项目管理 → 新增项目」粘贴公开 GitHub 仓库地址，核对自动生成的 ID 和绑定节点，点「保存并发布」。默认分发最新正式版的全部附件。
- 在「节点管理 → 新增节点」填已批准的访问地址。新 Agent 默认同步全部启用项目，发布后到「节点部署」复制命令。
- 可展开「高级设置」调整绑定、版本保留或网络参数。归档项目会停止更新并从公开目录下架，保留配置和已有文件。

保存会直接提交到 main，自动触发发布。在「发布任务」查看结果，在「变更记录」预览恢复。已发布的节点可以直接复制部署命令。详细权限和注意事项见[发布环境](docs/DEPLOY.md#发布环境)。

## 自动更新

**增量分发 v2**　所有项目默认发布 v2，Agent 和 R2 按内容摘要复用文件。需要向旧客户端提供升级包时，在后台「发布任务」中选择项目和「手动发布 v1（仅本次）」。下一次仍默认发布 v2。见 [接入与验收](docs/V2.md) 和 [协议架构](docs/ARCHITECTURE_V2.md)。

[检查上游版本](https://github.com/jesongit/distributor/actions/workflows/poll.yml) 每 5 分钟计划运行一次。GitHub 正式版标签发生变化时，中心自动检查并发布。上游无需增加工作流。要提前检查某个项目，可在[发布任务](https://cdn.pid.im/admin/#jobs)中选择「检查并发布」。自建节点按自身间隔拉取，R2 支持发布后触发和每小时检查。详见[自动分发配置](docs/DEPLOY.md#自动分发)。

## 下载和保留版本

接入自己的项目时，请看[项目下载接入指南](https://cdn.pid.im/docs/integration/)、[静态 API](https://cdn.pid.im/docs/api/)和[联调示例](examples/download.mjs)。运行 `node examples/download.mjs` 列出已发布的项目，按项目 ID 查询绑定节点，再按清单选择文件。节点可绑定全部启用项目或指定项目。

[公开目录](https://cdn.pid.im/)只展示最新版。点击卡片的「下载」切换下载来源，点击项目名称打开完整文件列表。页面优先选择已就绪的节点，GitHub Releases 原始附件提供备用直链。解压生成的单个文件只能通过节点获取。

[项目管理](https://cdn.pid.im/admin/#projects)可设置「仅保留最新版」「保留最近 N 个版本」或「永久保留」。默认只保留最新版。Agent v0.2.0 起，成功切换后自动清理过期版本，保留仍被引用的压缩包和文件。失败时继续服务上一份可用快照。已停用的项目不主动清理。详情见[升级与保留策略](docs/QUICKSTART.md#升级与保留策略)。

## 部署 Agent

推荐使用[部署命令生成器](https://cdn.pid.im/admin/#deploy)。选择已发布的 Agent 和访问方式，一键复制命令到服务器。只需 Docker，不用下载 YAML。其他仓库的接入方式和本机限制见[仓库模式](docs/QUICKSTART.md#仓库模式)。

公网 IP 直连示例会对外开放 TCP 8080，适合公开文件。HTTP 无传输加密。重建同一节点时，请先停止原容器并复用原数据卷。

```sh
docker run -d --name distributor-main-server --restart unless-stopped -v distributor-main-server-data:/data -p 8080:8080 -e DIST_REPO=jesongit/distributor -e DIST_NODE=main-server posase/distributor:repo
```

### 整包和 GitHub 加速

从 v0.3.1 开始，仓库模式首次安装优先下载 [Distributor 同步包](https://github.com/jesongit/distributor/releases/tag/dist-bundles-v1)，之后优先复用已有文件。增量同步失败时自动尝试整包。可在部署页面勾选 GitHub 加速，或在镜像名前加 `-e DIST_GITHUB_PROXY=https://gh.pid.im`。加速服务只能看到公开下载请求。签名密钥不交给加速服务。

## 手动配置

[Docker Hub](https://hub.docker.com/r/posase/distributor) · [服务器部署步骤](docs/QUICKSTART.md) · [中心、密钥和回滚](docs/DEPLOY.md)

```sh
docker pull posase/distributor:v0.1.0
docker run --rm posase/distributor:v0.1.0 version
```

v0.1.0 手动配置模式需要一个提供签名清单的 HTTPS 站点、可信发布公钥和项目列表。仅运行镜像不会自动生成业务资源或管理后台。

## 本机验收

使用 Go 1.26.5、Git、Node 24 和 npm。在仓库根目录运行以下命令。首次安装需能访问 Go 模块代理和 npm。

```sh
npm --prefix website run start
```

[公开目录](http://127.0.0.1:18770/) · [模拟登录](http://127.0.0.1:18770/login) · [节点状态](http://127.0.0.1:18771/status.json) · [固定下载](http://127.0.0.1:18771/projects/demo/r2/catalog.json)

沙箱仅监听 IPv4 回环，使用 out 下的临时 Git 工作副本和一次性签名密钥。启动后检查项目「星图资源示例」，点击项目名称，再点击「检查绑定节点」「选择镜像」「检测文件」。r2 的 catalog.json 长度 55 字节，SHA-256 为 `0348843a31f07fc473e6af814492d9779a2d4226d3ea287ec7d6e6a7383bab7f`。Ctrl+C 停止。后台演示可在根目录 PowerShell 运行 `New-Item -ItemType File out/stop-demo` 停止。无需线上凭据，也不会写远程仓库。重新演示可直接运行 `npm --prefix website run demo`。

运行 `npm --prefix website run e2e` 在独立端口从空目录自动完成 PR、Agent 拉取与下载验收。默认使用 Windows 标准安装路径下的 Chrome，其他环境设置 CHROME_PATH。查看[验收记录](docs/ACCEPTANCE.md)、[移动端截图](docs/evidence/mobile.png)和[开发计划](docs/DEVELOPMENT_PLAN.md)。

## 维护入口

| 文档 | 适用场景 |
| --- | --- |
| [设计和边界](docs/ARCHITECTURE.md) | 数据流、故障隔离、上游兼容性 |
| [静态协议](docs/PROTOCOL.md) | 签名字节、URL、缓存、权限和响应 |
| [部署和回滚](docs/DEPLOY.md) | Docker、IPv6、Actions、Pages、密钥配置 |
| [管理手册](docs/ADMIN.md) | 接入项目、登记节点、审批、恢复、故障处理 |

### Go CLI

```sh
go build -o out/distributor ./cmd/distributor
out/distributor help
out/distributor validate --registry registry
out/distributor publish --out out/v1 --init --dry-run
out/distributor publish --out out/v1 --init
out/distributor verify-dist --out out/v1
out/distributor sync --config agent.yaml
out/distributor verify --config agent.yaml
out/distributor clean --config agent.yaml --dry-run
out/distributor agent --config agent.yaml
```

Windows 构建时将输出名改为 out/distributor.exe。发布用环境变量见部署文档。registry 存放已登记的项目和节点，examples 提供配置示例。--init 只在首次创建目录时使用。命令默认向标准输出返回 JSON 摘要，错误在标准错误。签名失败、上游错误、预算不足返回非零。push 单独推送已验证版本。管理任务不接收 shell 命令。

### 本地检查

```sh
go vet ./...
go test -race ./...
docker compose config --quiet
docker buildx build --platform linux/amd64,linux/arm64 --load -t distributor:local .
node tests/docker.mjs
cd website
npm ci
npm run check
npm test
npm run build
npx wrangler pages functions build --outdir ../out/functions
npm run e2e
```

收到离线镜像包后可用 `docker image load -i distributor-linux.tar` 导入 distributor:local，配置 agent.yaml 后执行 `docker compose up -d --no-build`。

Docker 测试需先生成本机 Go 可执行文件，使用独立命名卷和回环测试上游。多平台本地导入要求支持多平台清单的镜像存储，其他环境先只构建宿主平台。测试不需要发布权限。仓库不包含生产域名、私钥或真实桶配置。
