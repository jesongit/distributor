# 在 Linux 上部署 Distributor Agent

## 仓库模式

只需 Docker。管理员在「节点管理」添加 Agent 和项目绑定，合并并等待签名发布。在节点列表点击「部署命令」，或打开[只读生成器](https://jesongit.github.io/distributor/#deploy)。选择节点和访问方式，复制 docker run 到服务器。部署命令不会创建节点。注册控制的是同步配置，节点 ID 是公开标识，不能用作身份凭据。

```sh
docker run -d --name distributor-main-server --restart unless-stopped -v distributor-main-server-data:/data -p 8080:8080 -e DIST_REPO=jesongit/distributor -e DIST_NODE=main-server posase/distributor:repo
```

- **IP 直连** 用 `-p 8080:8080`。无需域名或 Caddy，请确认公网防火墙和 Docker IPv6 转发。用 `http://公网IPv4:8080/status.json` 或 `http://[公网IPv6]:8080/status.json` 验收。HTTP 明文只适合公开文件，务必通过可信渠道校验摘要。[HTTPS 页面的混合内容限制](https://developer.mozilla.org/en-US/docs/Web/Security/Mixed_content)可能影响检测和下载。
- **已有宿主机反代** 改用 `-p 127.0.0.1:8080:8080`，代理配置证书并转发到本机 8080。
- **自动 HTTPS** 将端口参数换为 `-p 80:80 -p 443:443 -e DIST_HTTPS=true`，先确保所有登记入口均为已解析的 HTTPS 域名。Caddy 仅在此模式启动，证书随数据卷保存。签名域名变化时会重启 Caddy。
- 直连不改变目录登记的地址。要让目录列出 IP，请先在发布仓库的 DIST_HOSTS 和管理后台的 HOSTS 中批准公网 IP（IPv6 按压缩小写形式，不写方括号和端口），编辑 Agent 对应 ipv4、ipv6 入口并发布。使用带协议和端口的完整地址，IPv6 地址用方括号包裹。单个 IP 不能填入 dual。内网、回环、链路本地地址不允许公开登记。上游仍需 HTTPS 和主机授权。

### 信任和迁移

将 DIST_REPO 换为公开 GitHub 分发仓库的 owner/repo，DIST_NODE 填已发布的 Agent ID。仓库需有 dist 分支的 api/v1 签名目录和 publisher.pub，发布脚本会自动写入。CLI 也接受 `agent --repo owner/repo --node ID --data DIR`。默认只访问该仓库的 GitHub Raw、Pages 和 GitHub 附件相关主机。额外 HTTPS 下载主机需在服务器上用 DIST_EXTRA_HOSTS 逐一批准，多个主机以逗号隔开。

推荐使用生成器带出的 DIST_PUBLIC_KEY，并通过独立渠道核对。未显式指定时首次通过 HTTPS 信任该仓库的 publisher.pub，验证目录后固定签名公钥。之后不自动接受更换密钥或更换节点。卷内 repository.json 用于离线恢复。签名有效才会应用新设置，已同步文件在上游故障或节点停用时仍可读取。

首次安装自动拉取镜像。已有旧版时先备份并停止旧容器，确保同一卷只有一个写入者。迁移 Posase Compose 时将生成命令的卷名替换为原卷 `distributor-posase_snapshots`，旧独立 Caddy 的证书卷另行保留。后续资源同步无需重拉镜像。可用 `docker logs distributor-main-server` 和 `docker exec distributor-main-server /distributor verify` 排查。

### 本地配置优先级

按「本地硬限制、服务器覆盖值、签名节点 defaults、镜像默认值」顺序生效。未填硬限制时，服务器覆盖值也是本地限制。否则使用下表的默认限制。每轮同步检查设置变化。

| 节点字段 | 服务器覆盖值 | 镜像默认值 | 本地限制变量和默认值 |
| --- | --- | --- | --- |
| bandwidth_mbps | DIST_BANDWIDTH | 150 | DIST_MAX_BANDWIDTH 150 |
| request_mbps | DIST_REQUEST_LIMIT | 50 | DIST_MAX_REQUEST_LIMIT 50 |
| storage_gib | DIST_STORAGE | 100 | DIST_MAX_STORAGE 100 |
| concurrency | DIST_CONCURRENCY | 8 | DIST_MAX_CONCURRENCY 8 |
| interval_seconds | DIST_INTERVAL | 300 | DIST_MIN_INTERVAL 30 |

构建此镜像使用 `docker buildx build --target repository -t distributor:repo .`。原有[三域名配置包](../deploy/posase/)和下方手动方式仍然可用。

## 手动配置

以下适用于已安装 Docker Engine 和 Compose v2 的 amd64 或 arm64 主机。首次自建平台先看下方「没有中心时」，已有中心只需向维护者取得站点根地址、节点 ID、项目列表、允许的来源域名和可信发布公钥。

## 1. 获取程序

以下命令用于首次安装，请在空目录执行。镜像位于 [Docker Hub](https://hub.docker.com/r/posase/distributor)。amd64 与 arm64 共用同一个标签。若要锁定已验证的双架构清单，可使用 `posase/distributor@sha256:099a02cd3181f8926aed8c2abc93a1c1cca8baf4abb13b1177c0df2cda433035` 替代版本标签。

```sh
mkdir -p distributor && cd distributor
base=https://raw.githubusercontent.com/jesongit/distributor/v0.1.0
curl -fsSLo compose.yaml "$base/compose.yaml"
curl -fsSLo agent.example.yaml "$base/agent.example.yaml"
docker pull posase/distributor:v0.1.0
docker run --rm posase/distributor:v0.1.0 version
cp -n agent.example.yaml agent.yaml
test -e .env || printf '%s\n' 'DIST_IMAGE=posase/distributor:v0.1.0' > .env
```

如已存在 .env，请确认 DIST_IMAGE 为 `posase/distributor:v0.1.0`。默认仅监听宿主机 127.0.0.1:8080，适合交给同机 Caddy。离线导入时可先执行 `docker load -i distributor-linux.tar`，将 DIST_IMAGE 改为加载后显示的标签，跳过 pull。

## 2. 修改 agent.yaml

- id 填已登记的节点 ID。roots 填中心 HTTPS 根地址，不带 /api/v1。keys 填独立渠道核实的 Ed25519 公钥 Base64，示例占位符不能启动。
- hosts 必须包含中心、所有实际下载主机及重定向主机，例如 github.com 和 release-assets.githubusercontent.com，不写协议。projects 只填允许同步的项目 ID。
- private 为 false 时，中心要有同 ID、已启用、已绑定项目的 agent 节点。未登记的自用镜像可设 true，仍要签名中心和本机授权列表。
- data 保持 /data。cors 填发起浏览器检测的官网源，含 https://，不带路径。保留示例限速即单请求 50 Mbps、总出口 150 Mbps。
- 确保容器内 UID 10001 对 agent.yaml 可读。配置只需要公钥，不能放发布种子、GitHub 令牌或存储密钥。

## 3. 启动与验收

```sh
docker compose config --quiet
docker compose up -d --no-build
docker compose logs --tail 30 agent
curl -i http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/status.json
docker compose exec agent /distributor verify --config /config/agent.yaml
```

healthz 返回 204 表示存活。status.json 的 projects 中出现目标版本，且 sha256 与中心公布的清单摘要相同，才表示同步完成。首次拉取耗时取决于文件大小。空列表时检查日志、主机白名单、节点绑定和公钥。修改配置后用 `docker compose up -d --no-build --force-recreate` 重建，勿删除数据卷。

## 4. HTTPS 与回滚

参考 deploy/Caddyfile，把正式域名反代到 127.0.0.1:8080。仅开放代理所需公网端口，IPv4 与 IPv6 独立域名分别配置 A 与 AAAA。外网用 curl -4 和 curl -6 测试 status.json。升级前备份配置和 snapshots 卷，回滚时将 .env 中 DIST_IMAGE 改回旧版本或摘要，再拉取并重建。

## 没有中心时

独立部署时，请先在自己的副本中更换 registry 登记、域名和密钥，再按 [中心部署](DEPLOY.md#发布环境) 配置 GitHub Actions 和 Pages，设置发布密钥、公钥、来源白名单及自有站点。使用可信 main 手动运行 publish 的 bootstrap 生成第一份签名目录。在 registry/projects 和 registry/nodes 登记获授权的真实数据并启用，确认站点 /api/v1/projects.json 能返回签名目录。公开官网与后台单独部署到 Pages，Agent 只负责下载与静态服务。

只想在本机试用时，使用 Git 克隆完整仓库，在仓库内运行 `npm --prefix website run start`。演示站使用临时密钥和仅回环地址，不要拿它给公网节点配置。

## 升级与保留策略

- v0.2.0 的 `repo`、`latest` 和 `posase` 镜像支持自动清理。现有节点升级前先到项目管理核对策略。若要保留现存旧文件，请先保存「永久保留」并等待发布成功，备份数据卷后再升级。新安装直接使用后台生成的命令即可。
- 已用仓库模式安装时，执行 `docker pull posase/distributor:repo`，停止并改名旧容器，按原端口、参数和卷名重新执行后台命令。预配置版拉取对应的 `:posase`。同一数据卷同时只运行一个写入者。仅重启原容器不会更换镜像。后续只改策略时无需重新拉取。
- `keep` 省略或填 1 表示仅保留最新版，正整数 N 表示最近 N 个版本（含当前版本），0 表示永久保留。不会补拉错过的版本。策略变更在下一次成功同步执行，失败、未绑定或已停用时不会新清理该项目。过期的直链会失效，恢复旧配置不能找回已删除的快照。
- 卷内当前版本已与签名目录一致时，可用 `/distributor sync --dry-run` 配合原有仓库参数或配置文件预览待清理目录。普通同步先完成新文件下载、校验和目录切换，随后才清理。请预留下载新版的空间。
- S3/R2 推送目标在新版本写入并读回校验后清理旧对象，需授予专用前缀范围内的对象删除权限。仅处理与签名历史一致的托管清单和清单列出的文件。开启桶版本控制时，非当前对象的物理占用仍受桶生命周期规则影响。独立 HTTP 镜像由维护者管理。

## 整包同步与网络受限环境

由 publish 工作流将每个项目的最新签名清单及去重后的原始附件打进 ZIP。固定发布标签为 `dist-bundles-v1`，文件名为 `项目ID-清单SHA256.zip`。仓库模式自动启用。手动配置可加入 `bundle_repo: jesongit/distributor`。原始附件总大小接近 2 GiB 或超过 ZIP 条目限制时应使用普通增量同步。

- 首次安装先取整包。整包不存在或校验失败时尝试原始清单和各附件。已有版本先按摘要复用缓存，增量失败再取整包。最终由 Agent 校验签名、文件大小、SHA-256 和解压成员后切换，失败保留当前版本。
- 可选 `DIST_GITHUB_PROXY=https://gh.pid.im`，只给公开的 GitHub Releases 附件和 Raw 请求加前缀。遇到限流按 Retry-After 暂停使用加速站并尝试直连。原始公钥仍直接获取，网络受限时建议使用后台命令中的固定公钥。该服务独立于本项目，不保证可用性。
- 初次下载较慢时，在网络良好的机器上取对应 ZIP，核对 Release 和资产摘要。将其放入数据卷的 `inbox/`，文件名保持不变。Agent 在取得当前签名目录后只使用与发布目标匹配的文件，忽略其他版本。确认就绪后可移走手工放入的包。自动下载使用临时空间，部署时须为原始压缩包、缓存和解压资源留出空间。
- 检查 `/healthz` 应为 204，`/status.json` 中每个项目的 version、revision、sha256 应与官网目录一致。节点根路径没有首页，返回 404 正常。
