# 在 Linux 上部署 Distributor Agent

已登记的 main-server 使用[Posase 三域名配置](../deploy/posase/)，可跳过通用模板。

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
