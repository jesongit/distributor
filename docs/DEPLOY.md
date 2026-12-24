# 部署与恢复

## 本机与容器

1. 复制 agent.example.yaml 为 agent.yaml。用可信渠道收到的 32 字节 Ed25519 公钥标准 Base64 替换占位符，可同时填多个。roots 写站点根地址，不带 /api/v1。hosts 明确列出每个中心、来源及实际重定向主机名。禁止通配、端口和带凭据 URL。不要在部署环境使用 test_loopback。
2. 注册模式将本机 projects 与签名目录中启用的同 ID Agent 绑定取交集。私有模式设 private 为 true，仍需可信中心清单，只使用本机 projects。空项目列表不拉取任何项目。中心不能设置路径、主机白名单或监听地址。
3. Go 的 --config 选择唯一 YAML 文件，默认当前目录 agent.yaml。Compose 由 shell 环境覆盖 .env，再使用 compose.yaml 中的默认值，DIST_CONFIG 选择宿主挂载文件。Agent 启动的默认参数是 agent --config /config/agent.yaml。命令行覆盖镜像 CMD 时需同时传 --config。代理机本地也可只用 sync，Nginx 根目录仅指向数据卷下 public，不开放索引、符号链接和私有目录。
4. 从源码构建并启动。使用命名卷会由镜像初始化 UID/GID 10001。改用空宿主卷时，在 Linux 运行 `sudo install -d -m 0755 -o 10001 -g 10001 /srv/distributor`，再挂载到 /data。需要可用硬链接和原子重命名的本地文件系统。配置须允许该 UID 读取。

```sh
docker compose config --quiet
docker compose up -d --build
docker compose logs --tail 30 agent
docker compose exec agent /distributor health
docker compose exec agent /distributor verify --config /config/agent.yaml
curl -i http://127.0.0.1:8080/status.json
docker compose up -d --force-recreate --no-build
docker compose stop -t 25
```

health 访问 /healthz，仅表示进程能应答。IPv6-only 改用 `health --health-url http://[::1]:8080/healthz` 并同步修改容器健康检查。就绪以 status 和固定资源摘要为准。进程启动先验盘，随后自主拉取，每轮结束后等待 interval_seconds 再加至多约 20% 错峰。断网重启仍读本地清单。Compose 启用日志轮转、只读根、临时 tmpfs 和自动重启。

### 带宽与网络

200 Mbps 主机示例 total_bps 为 150000000，request_bps 为 50000000，均为 bit/s，作用于内置 HTTP 响应体。共享与单请求令牌桶各允许 32 KiB 突发，concurrency 分别限制上游并行文件和下游请求数。TLS、请求头、反向代理缓存和同机其他进程不计入该预算。可用多个并行 curl -o /dev/null 请求同一大文件，合计稳态每秒下载字节约不超过 18.75 MB，另用宿主接口统计核对实际物理出口。go test -run TestBandwidth ./internal/dist 在小预算下测并发时间下界。

默认只发布 127.0.0.1:8080。推荐 Caddy 在宿主分别接收 A-only 与 AAAA-only 的 443 流量，见 deploy/Caddyfile。只放通必要的 80、443 端口，检查路由器、云安全组及 IPv6 入站防火墙。家庭 NAS 可用外部 DDNS。需要容器 IPv6 时启用 Docker IPv6、YAML 的 listen6 为 [::]:8080，运行 `docker compose -f compose.yaml -f deploy/ipv6.yaml up -d`。单栈通过将另一 listen 字段留空实现。以两台外网客户机的 `curl -4 https://v4.example.com/status.json` 和 `curl -6 https://v6.example.com/status.json` 及同一文件摘要验收。配置、监听和公网入站分别记录。

### 升级与回退

先暂停写入并备份整个数据卷、配置和所有历史公钥。固定镜像 digest，在 .env 设置 DIST_IMAGE，执行 docker compose pull agent 和 docker compose up -d --no-build。健康或文件检查失败时改回上一 digest，保留卷再重建。不要用 down -v 操作生产。仅 clean --dry-run 预览超过 24 小时且未锁的 .part，实际 clean 也不会删除正式资源、共享摘要和历史分片。丢失发布历史应从经核验的 dist 提交恢复，禁止新建空历史覆盖，禁止降低已接受的序号。发现损坏文件先隔离卷，从经验证的备份恢复或用全新卷重新拉取，验收后切换反代。

## 发布环境

本仓库的公开目录由 GitHub Pages 托管。仓库设置 Pages 选择 GitHub Actions，变量 `PUBLIC_PAGES_ENABLED` 设为 `true`。本站绑定 `cdn.pid.im` 并开启强制 HTTPS，变量 `PUBLIC_BASE` 设为 `/`。使用 GitHub 默认项目地址时留空，构建会自动使用仓库名作为路径。签名元数据来自 dist 分支的 api/v1，GitHub Raw 作为第二入口。[管理后台](https://cdn.pid.im/admin/)由浏览器直接调用 GitHub API。只使用 GitHub Pages 时可跳过 Cloudflare 相关配置。

- 查看公开配置、预览、生成部署命令均无需令牌。保存配置和手动提交任务共用同一份 GitHub 授权，分别需要当前仓库的 Contents 和 Actions 读写权限。已连接时直接提交，锁定时只需本地密码。首次在此浏览器编辑配置可用「连接 GitHub」添加已有的个人访问令牌。建议只授予所需仓库的必要权限。
- 如本机没有保存授权，在「发布任务」选择项目和操作后点「到 GitHub 运行」。在 GitHub 的 Run workflow 表单选择 main，按页面提示填写 action 和 project，request_id 留空，核对后确认运行。此方式使用有仓库写权限的 GitHub 登录账号，仅运行已提交的配置。仓库 Secret `DIST_R2_TOKEN` 供发布工作流通知 R2，网页不读取该值。
- 仅在可信设备、可信站点输入令牌。Contents 可写仓库内其他文件，前端的路径限制只约束本应用。同一 GitHub Pages 域名下的其他站点共享浏览器存储。请使用短期令牌并审核同源站点和代码变更。不要向他人提供令牌，也不要把它写入 YAML、命令、仓库变量或 URL。
- 勾选「在本机加密保存」时请设独立的长密码，至少 10 个字符。浏览器使用 PBKDF2-SHA256 和 AES-GCM 保存密文。刷新、锁定或闲置 15 分钟后需重新解锁。共用设备请取消勾选并在使用后锁定。「系统检查 → 忘记令牌」只删除本机记录。过期、遗忘密码或泄露时在 GitHub 撤销或更新令牌，再重新连接。
- 「保存并发布」校验配置后以当前 main 为父提交，一次写入涉及的配置文件。若 main 已更新，请保留草稿并刷新核对。提交成功后仍需查看发布任务和签名目录。「变更记录」仅恢复未被后续改动的配置，以新提交记录恢复。对新增条目执行停用，涉及合并、移动或删除时请在 GitHub 处理。

在受控密钥管理环境生成 Ed25519 密钥。DIST_SIGN_SEED 为 32 字节种子的标准 Base64，DIST_PUBLIC_KEYS 为对应公钥及历史公钥的 Base64，以空格分隔。禁止提交密钥、把生产密钥用于沙箱，或在命令行参数中传密钥。初次配置以下资源需要仓库所有者操作。

| 位置 | 配置 |
| --- | --- |
| GitHub 仓库 Variables | DIST_HOSTS 逗号分隔且不留空格，包括 API、下载、跳转和登记端点。DIST_PUBLIC_KEYS。GitHub Pages 使用 PUBLIC_PAGES_ENABLED，Cloudflare 使用 PAGES_PROJECT、CLOUDFLARE_ACCOUNT_ID |
| publisher 受保护环境 Secrets | DIST_SIGN_SEED；有对象存储才需要 DIST_TARGETS |
| Cloudflare 部署专用 pages 受保护环境 Secrets | CLOUDFLARE_API_TOKEN，限制目标账户 Pages 编辑权限 |
| Cloudflare Pages 生产 Variables | HOST 精确管理域名，ISSUER 如 https://team.cloudflareaccess.com，AUDIENCE 为该 Access 应用 AUD，REPO 为 owner/distributor，HOSTS 与 DIST_HOSTS 一致。ADMINS、MERGERS 用小写邮箱和英文逗号分隔 |
| Cloudflare Pages 生产 Secrets | GH_TOKEN，仅给这个仓库的细粒度 PAT。预览环境不设相同凭据 |

DIST_TARGETS 是仅发布进程可见的 JSON，键为节点 target 别名，值字段为 Endpoint、Bucket、Region、Prefix、Access、Secret。各节点独占前缀，非空前缀以 / 结束。R2 使用对应的 S3 HTTPS 地址和 auto 区域，密钥只给该桶必要的读写权限。对外只公开资源前缀，允许官网跨域 GET、HEAD、Range，暴露 ETag、Content-Length。无需公共写权限。S3 推送实现单次 PutObject，不支持超出后端单次上传限制的对象。

1. 禁止强推和未授权的工作流修改。GitHub Pages 简化保存要求当前用户有权直接写 main。若仓库强制审查，请按原规则走 GitHub PR，或采用下方 Cloudflare 审查模式。保护 dist，仅允许可信发布任务写入。对 v* 正式标签设规则。镜像 PR 只构建，受保护的稳定标签生成版本、SHA 和 latest，预发布不更新 latest，手动仅 main 勾选 push 后推送 SHA。未发布前使用本地构建。
2. 选择 GitHub Pages 或 Cloudflare Pages。后者创建直传项目，生产分支 main，关闭重复 Git 自动部署。配置环境后在可信 main 手动运行 publish 的 bootstrap。后续配置提交、refresh 事件、错峰定时和手动任务均只读 main。已有历史必须能验签。任务只提交 api/v1 下已签元数据。无变化跳过构建。失败项目保留旧指针，其他成功项目仍可发布。存储修复后手动执行 sync 或 republish 重验并重推，未带项目则处理全部目标。
3. pages 工作流与发布后的复用工作流共享部署锁。每次重新构建 main，部署前重新读取并验证 dist，复制 api/v1 到 website/dist/api/v1。需单独重试时手动运行 pages。仅在手动部署 Cloudflare Pages 时从 website 运行 `npx wrangler pages deploy dist --branch main --project-name <项目名>`，必须先放入完整已验清单。仅推 dist 不会刷新网站。
4. Cloudflare Access 仅保护 /admin、/admin/*、/api/admin/*，同一个应用和受众，启用多因素策略。禁止 pages.dev 和预览主机访问管理功能，对替代域名应用同样限制或重定向。默认静态壳不含私有数据。Functions 在生产只接受 HOST 上的 HTTPS 及有效 JWT，拒绝 pages.dev。对管理路径额外启用边缘限频，进程内 90 次/人/分钟仅覆盖一个实例。核验匿名访问公开 JSON 正常，管理 API 被阻止。
5. Cloudflare Functions 服务端的 GH_TOKEN 使用单仓库细粒度 PAT。限制 Contents、Pull requests、Actions 为读写，Checks、Metadata 为只读，禁止 Workflows 写权限和分支规则绕过。只授权指定服务账号并定期轮换。PAT 也用于绑定系统分支和变更树，轮换后旧 PR 的管理接口校验会失败，先处理在途 PR，旧历史可在 GitHub 核对后重新建立配置 PR。

相关服务说明见 [Pages 路由](https://developers.cloudflare.com/pages/functions/routing/)、[Bindings](https://developers.cloudflare.com/pages/functions/bindings/)、[Access JWT](https://developers.cloudflare.com/cloudflare-one/access-controls/applications/http-apps/authorization-cookie/validating-json/)、[工作流接口](https://docs.github.com/en/rest/actions/workflows)、[PR 接口](https://docs.github.com/en/rest/pulls/pulls) 与 [Docker 多平台构建](https://docs.docker.com/build/building/multi-platform/)。

## 自动分发

1. [检查上游版本](https://github.com/jesongit/distributor/actions/workflows/poll.yml) 每 5 分钟计划检查一次已启用的 GitHub Release 项目。GitHub Actions 可能延迟执行。它先用 `DIST_PUBLIC_KEYS` 验证 dist 分支的项目目录，再比对正式版标签。指定 `source.tag` 的项目遵循固定标签。仅使用工作流自带的 `GITHUB_TOKEN`，权限为 Contents 读取和 Actions 写入。
2. 没有变化时无需下载附件或构建。一个项目变化时仅提交该项目。多个项目同时变化时合并为一次全量检查。上游请求失败会标记该轮异常，其他项目仍能提交。HTTP 和外部清单来源保留每 3 小时检查一次的计划。若在同一标签下补充附件，可从[后台](https://cdn.pid.im/admin/#jobs)执行「检查并发布」。已发布文件的内容仍不可覆盖。
3. [发布工作流](https://github.com/jesongit/distributor/actions/workflows/publish.yml) 验证上游、生成签名快照和节点同步包。官网自动更新，Agent 继续自主拉取。对于已委托给独立任务的 R2 节点，仅在产生发布或明确请求同步、重新发布后才尝试通知。
4. 即时通知只需在 Distributor 配置一次。在 [GitHub 创建细粒度令牌](https://github.com/settings/personal-access-tokens/new?name=Distributor-R2&target_name=jesongit&actions=write)，仓库只选 `jesongit/planet-data`，Actions 选 Read and write。将其保存为 [Distributor Actions Secret](https://github.com/jesongit/distributor/settings/secrets/actions/new) `DIST_R2_TOKEN`。不要把令牌填入公开配置、Docker 参数或上游仓库。适用权限见 [GitHub workflow dispatch](https://docs.github.com/en/rest/actions/workflows#create-a-workflow-dispatch-event)。
5. 未授权或授权过期时，发布日志会提示警告，[R2 独立任务](https://github.com/jesongit/planet-data/actions/workflows/distributor-r2.yml) 仍按每小时第 47 分钟的计划检查。通知成功只代表任务已提交，实际就绪版本以 [R2 状态](https://r2.pid.im/status.json) 为准。旧版 `sync-r2.yml` 已停用，保留 `xdata` 环境供新节点任务使用。
