# Posase 双栈下载节点

这套配置仅用于已登记的 `main-server`。一台 Linux 服务器、一份数据卷即可服务三个域名。需安装 Docker Engine，并能访问 Docker Hub、GitHub 及其 Release 附件。可先启动 Agent 同步，DNS 生效后再启用 HTTPS。

## 一条命令启动

新装时按下面两种方式任选其一。镜像 `posase/distributor:posase` 已包含本节点的公钥、同步地址、项目和三域名配置。首次运行会自动拉取镜像。无需下载 ZIP、安装 Compose 或另放 YAML 文件。

**已有宿主机反代** 时运行下方命令。三个域名都转发至 `http://127.0.0.1:8080`，由现有反代管理证书。此时容器只启动 Agent。

```sh
docker run -d --name distributor --restart unless-stopped -v distributor-posase_snapshots:/data -p 127.0.0.1:8080:8080 posase/distributor:posase
```

**需要自动 HTTPS** 时先按第 1 节设置 DNS 并确认 80、443 空闲和可从公网访问，再运行下方命令。末尾的 `https` 会同时启动 Caddy。证书和下载数据保存在同一个命名卷的不同目录中，请保护卷中的证书私钥。

```sh
docker run -d --name distributor --restart unless-stopped -v distributor-posase_snapshots:/data -p 80:80 -p 443:443 posase/distributor:posase https
```

执行 `docker logs --tail 30 distributor` 查看启动日志。等待首次同步完成，再执行 `docker exec distributor /distributor verify --config /config/agent.yaml` 确认 data 和 toolbox 均出现。可用第 3 节的公网命令验收。无需手动更新上游资源。

如果已经运行了 Compose，可以继续使用。迁移前确认卷名，先停止旧 Agent，避免两个实例同时写入。上述命令沿用此目录 Compose 默认的 snapshots 卷。旧 Compose 的 Caddy 证书在单独的卷中，切换到内置 HTTPS 时会重新申请证书。不要删除原有数据卷。

维护者可用 `docker buildx build --platform linux/amd64,linux/arm64 -t posase/distributor:posase deploy/posase` 在仓库根目录构建此专用镜像。通用镜像的 latest 和 v0.1.0 保持原有行为。

## 可选的 Compose 部署

只有选择外置配置时才需要 Compose v2 和以下文件。如需直接在服务器获取[配置包](https://jesongit.github.io/distributor/posase.zip)，请在空目录执行以下命令。先核对公钥及镜像摘要。

```sh
curl -fSLO https://jesongit.github.io/distributor/posase.zip
unzip -n posase.zip
cat publisher.pub
```

## 1. 设置 DNS

在 posase.net 的 DNS 控制台填写以下记录。每列填同一台机器对应的公网地址。横线表示该类型不应有记录。

| 主机记录 | A | AAAA | 用途 |
| --- | --- | --- | --- |
| cdn | 公网 IPv4 | 公网 IPv6 | 默认下载，客户端选线路 |
| cdn4 | 公网 IPv4 | — | 强制 IPv4 |
| cdn6 | — | 公网 IPv6 | 强制 IPv6 |

若使用 Cloudflare，这三个名称选「仅 DNS」灰云，让外部拿到真实地址。该方式会公开服务器 IP。核对现有记录、通配符和代理，不要删除其他服务使用的记录。使用 dig 分别查询三个名称的 A、AAAA，确认没有多余地址。公网 IPv4 和 IPv6 均需允许 TCP 80、443，家庭网络还需处理路由器端口转发或 IPv6 入站规则。8080 只在本机访问。

## 2. 仅使用 Compose 时在本目录启动

**服务器空闲 80 和 443** 时用内置 Caddy 自动签发和续期证书。DNS 生效后运行

```sh
docker compose --profile https up -d
docker compose --profile https logs --tail 30
```

**已有 Nginx、宝塔或其他宿主机反代** 时只运行 `docker compose up -d`。让现有反代绑定三个域名，分别启用 IPv4 和 IPv6 监听，为三个域名配置 HTTPS，统一转发到 `http://127.0.0.1:8080`，保留原始路径，允许 GET、HEAD、OPTIONS、Range。若代理也在容器内，容器里的 127.0.0.1 指向它自身，可将代理接入同一 Docker 网络并转发到 `http://agent:8080`。

8080 已占用时，可在本目录新建 .env，写入 `DIST_PORT=18080`。宿主机反代和下面的本机命令同步改用 18080。内置 Caddy 的容器目标保持不变。

## 3. 确认两个项目就绪

首次同步需要下载和校验文件，可能耗时几分钟。运行

```sh
docker compose logs --tail 30 agent
curl -fsS http://127.0.0.1:8080/status.json
docker compose exec agent /distributor verify --config /config/agent.yaml
```

当 projects 中同时出现 toolbox 和 data，且版本、sha256 与[公开目录](https://jesongit.github.io/distributor/)一致时，再从外网分别检查三个地址。后两条需要对应线路，三个响应都应包含相同的项目和摘要。

```sh
curl -fsS https://cdn.posase.net/status.json
curl -4fsS https://cdn4.posase.net/status.json
curl -6fsS https://cdn6.posase.net/status.json
```

## 配置速查

默认无需编辑。公钥在 [publisher.pub](publisher.pub) 和 [agent.config.yaml](agent.config.yaml) 的 keys 中。请和维护者提供的值核对。服务器不需要签名私钥、GitHub Token 或仓库写入权限。

| 字段 | 含义 |
| --- | --- |
| id、private、projects | 以已登记节点身份同步，private 为 false，实际项目取本机和签名节点配置的交集 |
| roots、keys | 同时检查 GitHub Raw 和 Pages，以公钥验证签名后采用最新可用目录 |
| hosts | 只允许访问列出的中心、上游和下载跳转主机 |
| data、max_bytes | /data 对应 snapshots 持久卷。预算 100 GiB，不会预分配，超限时检查可用空间和日志 |
| listen4、listen6 | 容器内部用 IPv4 监听 8080。由反向代理接收公网双栈请求 |
| cors | 允许公开目录所在的浏览器来源读取节点状态 |
| interval_seconds | 每轮结束后等待约 5 至 6 分钟再检查。中心约每 3 小时检查一次上游 |
| concurrency | 同步文件与下载请求各最多并行 8 个 |
| request_bps、total_bps | 单次下载上限 50 Mbps，合计 150 Mbps。可按服务器出口调整，单位为 bit/s |

变更后按原来的方式再次执行启动命令并加 `--force-recreate`。镜像已锁定版本与摘要。升级前备份数据卷，避免使用 `down -v`，以免删除快照和证书。
