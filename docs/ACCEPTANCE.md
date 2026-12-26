# 交付验收清单

本地验收记录，2026-12-24。已打勾的条目使用本地测试密钥、模拟身份和受控上游。公网、服务商和原生 arm64 不在本次本地结果内。

## 管理员

- [x] 未登录、错误身份、预览域名或过期凭证不能操作管理接口；公开目录无须登录。
- [x] 新增项目、预览附件、绑定节点、比较差异、创建 PR、合并、触发任务、查看分发矩阵可连续完成。
- [x] 重复点击、并发编辑、PR 内容被修改、校验不通过和权限不足各有可辨认反馈。任务已提交不会直接显示同步完成。
- [x] 新增、禁用与恢复节点均可追溯。停用不会删除主机文件。浏览器和静态产物没有密钥。
- [x] 操作桌面与手机宽度下的中文表单、长文件名和大表格，保存关键页截图。

## 节点部署人

- [x] 按说明从空卷启动 Compose，持久化目录可由非特权用户写入。重建容器后旧版仍能访问。分别记录 amd64、arm64 构建和运行结果。
- [x] 同一节点经独立 IPv4 和 IPv6 域名访问相同文件。DNS、主机端口、容器内监听、真实公网访问分别记录，缺失的网络条件不算通过。
- [x] 单次同步和常驻模式均可用。测试恢复、断点续传、多个并发下载的总限速。断网上游和禁用后台均不影响已发布资源。
- [x] 清理预演不删除仍被最新快照复用的旧标签文件。签名错误、上游缺件和磁盘预算不足时旧版本照常服务。

## 资源使用者

- [x] 三种输入协议、Agent 和 S3 目标均有真实读取测试。校验文件长度与摘要、HEAD、Range 和缓存响应。
- [x] 官网可按网络入口和项目筛选节点。节点未知、未同步、落后、就绪、访客无法探测各自有准确提示。
- [x] 工具箱签名清单保持原字节。资料包可从空目录补齐历史分片。网站业务数据未转换时不能宣称已经兼容。
- [x] 提供一条本地演示路径，记录真实运行命令、URL、期望版本和文件摘要。分别列出本地已通过、CI 待验证和生产未部署项。

## 本地测试证据

| 项目 | 结果 |
| --- | --- |
| 工具链 | Windows amd64，Go 1.26.5，Node 24.14.0，Docker Desktop Linux 引擎，Chrome 无头浏览器 |
| go vet ./... 和 go test -race -count=1 ./... | 通过。业务模块 9 个测试和 Schema 模块 1 个测试。另用 validate 加载 examples 的 3 个项目和 3 个节点 |
| 两次发布 | r1 到 r2 复用 star.svg，冷启动回源一次。截断、错误签名、旧目录、同版改内容、同序冲突、空间不足和源超时被拒绝；地址变化可新增修订，保留旧内容 |
| HTTP 及存储 | GET、HEAD、Range、416、忽略 Range、ETag 变化、连接中断后续传、两个请求共享限速、清理预演通过。AWS SDK v2 对本地 gofakes3 内存兼容桶两次推送并读取文件及目标入口通过 |
| Docker | Compose 默认及 IPv6 覆盖文件通过 config。两个平台 Buildx 导入本机，清单摘要 sha256:6272ecebc8cbdc17d9926ed734540512ff4b8e23b4112f55f6f35f0127902e03。amd64 空卷同步、回环 IPv4 文件下载、容器内 IPv6 存活、停上游重建后同字节读取通过。arm64 模拟执行 version 返回 dev |
| 站点及流水线 | npm ci、npm run check、npm test 四组、npm run build 五个页面、Wrangler Pages Functions 本地编译和 actionlint 四个工作流通过。未设公开站点地址，静态构建跳过 sitemap |
| 管理权限 | JWT 签名、过期、受众、非管理员、伪造 Host、跨站、过量请求体、配置路径、重复创建、并发冲突、审查与检查失败、提交树篡改、超权合并和失败任务均有用例 |
| Chrome | npm run e2e 通过。临时 Git 分支真实提交、Go 校验、模拟独立审批、显式合并、手动发布、Agent 实际拉取。另完成新增、禁用和恢复节点的三次 PR，停用管理 API 后访问静态首页及固定下载，55 B 文件摘要 0348843a31f07fc473e6af814492d9779a2d4226d3ea287ec7d6e6a7383bab7f |
| 图像证据 | [首页](evidence/home.png) · [后台](evidence/admin.png) · [表单和差异](evidence/editor.png) · [提交失败](evidence/failure.png) · [待同步](evidence/pending.png) · [就绪](evidence/matrix.png) · [手机](evidence/mobile.png) · [文件](evidence/files.png) · [手机节点表单](evidence/node-form.png) · [14 个 API 实测响应](evidence/responses.json) |

## 自审中处理的问题

- 首次预览遇到管理接口 503 时误改了节点列表，重试会遗漏绑定。改为每次从原配置重新计算，浏览器断言 diff 同时包含项目与节点。
- 测试曾把等待异步条件误当成轮询已就绪。改为实际读取节点 JSON，等待指定版本并二次点击检测，设置失败超时。手机端改为带字段名的纵向视图，验证 390 px 宽度。
- 修正 Starlight 侧栏语法和测试类型，调整容器测试上游为包含 httpd 的 BusyBox。首次拉取 MinIO 镜像被拒绝，改用本地 S3 协议实现，未验证 MinIO 本身。
- 加强 dist 验签、同序号冲突、上游业务版本防回退和图片索引完整性检查。密钥仅存在测试进程或部署环境，测试仓库在 out 下，未纳入交付。

## 公开发行和节点验收

[GitHub 仓库](https://github.com/jesongit/distributor) 与 [Docker Hub](https://hub.docker.com/r/posase/distributor) 已公开。镜像 v0.1.0 和 latest 已验证匿名访问和双架构清单。以下检查使用 [Posase 配置](../deploy/posase/) 和锁定摘要的 Docker Hub 镜像。

- [云端检查](https://github.com/jesongit/distributor/actions/runs/51561358487) 通过。[首次签名发布](https://github.com/jesongit/distributor/actions/runs/51561371851) 第一次遇到上游请求失败，未写入空目录，重跑成功。dist 的 12 份文件通过 verify-dist，GitHub Pages 和 Raw 的副本逐字节相同。
- Docker Desktop Linux 容器使用独立空卷，先从实际签名目录完成同步，再执行 verify。工具箱 v1.1.8 和资料 data-8 合计 6045 个文件。强制重建容器后节点状态与重建前相同。Caddy 校验通过。
- 从测试节点下载固定版本的 toolbox.exe 和 data.zip，SHA-256 分别为 `74fde65a44c51c64e2b72b6877f058b2d8ec530326831f7e105ea17d480b5fa0` 和 `00664866f3fcefd673ce66ec3e5de781c962178010e19eeb6a6deab6be60f11c`，与签名清单一致。

## Posase 预配置镜像

Docker Hub 的 `posase/distributor:posase` 双架构清单为 `sha256:f5eb3b2670693f56601ded6828181cfc88abd5675588fb509dd0d233cb3270d8`。默认模式以 UID 10001 从空卷同步两个项目并通过 verify，随后切换至 https 模式复用同一数据卷。测试覆盖本机 IPv4、IPv6 回环和三域名，使用临时本地证书校验 TLS，下载 toolbox.exe 验证摘要，两个模式收到停止信号后均退出。arm64 仅在模拟环境运行了 version。

同一台 Docker Desktop amd64 主机用 docker stats 采样，空卷断网空闲时 Agent 约 6.7 MiB，带 Caddy 约 21.4 MiB。已有 6045 个文件后重启，空闲时分别约 28 至 30 MiB、45 至 46 MiB。首次同步时观察到约 83 MiB。这些都是采样值，不能用于推断并发峰值。

## 通用仓库模式与 IP 直连

Docker Hub 和 GHCR 的 repo 镜像索引为 `sha256:0c19e81930f875136447af20baa7d195270b0a9042d62cfff0015eebce5d975c`。测试使用已登记的 main-server，自动读取签名目录、验证项目并在断网恢复后拒绝复用卷切换仓库。双栈回环端口映射实测 IPv4 和 IPv6 均能读取状态，下载的工具箱 SHA-256 相同且与签名清单一致。HTTPS 模式在隔离网络中验证了 Caddy 加载三个域名和进程退出，未向公网申请证书。

后台浏览器测试覆盖端口与并发覆盖、HTTP 直连、剪贴板读取校验、登记节点时编辑默认值并创建和合并配置 PR。另有拒绝非法输入、未登记节点、错误公钥、回退和伪造缓存的测试。

## v0.3.1 现场验收（2026-12-24）

- Docker Hub 与 GHCR 的 `v0.3.1`、`latest`、`repo` 均指向 `sha256:4ac19ed6b9f1c9b5263f4796cb35ffb758a574609b806fbbfcf696073ebcff58`，已核对 linux/amd64 和 linux/arm64 清单。生产节点使用通用镜像，沿用 Nginx 终止 TLS。
- GitHub Actions 已发布两个同步包。生产节点通过 inbox 导入，验证签名、摘要和解压成员后上线。容器内 `/distributor verify` 通过，当前项目为 `data-8` 和 `v1.1.8`。另用空卷实测，资料整包通过加速站下载，工具箱遇到 HTTP 429，直连也未完成。常驻节点会在下一轮跳过已就绪项目，重试其余项目。
- 外网分别经 `cdn.posase.net` 和 `cdn4.posase.net` 的 IPv4 地址完整下载 data.zip、toolbox.exe 和抽样 WebP，SHA-256 与签名清单一致。data.zip 的字节范围请求返回 206，官网跨域检查和 HEAD 检测通过。浏览器显示可用节点优先、GitHub 原始附件备用。
- 服务器本机经 `cdn6.posase.net` 和双栈域名的 IPv6 地址下载两个附件，TLS 和摘要检查通过。外部 IPv6 连接超时，测试期间服务器网卡上的 IPv6 接收计数没有增加。公网 IPv6 入站仍需复测。

## R2 迁移初测（2026-12-24，旧方案已停更）

- [xdata 发布任务](https://github.com/jesongit/planet-data/actions/runs/51605918794) 固定执行 Distributor 公开提交，原仓库的环境授权保持不变。根路径资料签名、数据清单、图片索引和三档 WebP 抽样校验通过。
- 早期 R2 节点使用独立前缀。公网强制 IPv4、IPv6 下载 data.zip，均与资料清单的 SHA-256 一致。后台节点列表和详情可进入对应的 R2 任务。
- 旧路径校验 18,132 个对象，未改写入口。新增路径上传 6,043 个资料文件和 2 个工具箱文件。运行 `node deploy/xdata/verify.mjs` 校验中心签名目录、节点状态、两个项目的 latest 及签名清单，data.zip、toolbox.exe 和抽样 WebP 的 SHA-256、HEAD、CORS、Range 均通过。官网实际顺序为自建节点、R2、GitHub 原始附件。

## 独立域名和统一下载（2026-12-24，v0.3.2）

- [GitHub Pages](https://github.com/jesongit/distributor/actions/runs/51620902230) 绑定 [cdn.pid.im](https://cdn.pid.im/)，启用强制 HTTPS。原站首页返回 301。服务器通过 DNS 直接访问首页、后台、中心目录和 R2 状态，均为 200。部分解析器尚未刷新，桌面浏览器测试使用公共 DNS 返回的 IP，保留主机名和证书验证。接入指南在 1280、390、360 像素宽度下无横向溢出，后台的 R2 任务链接正确。
- [R2 正式任务](https://github.com/jesongit/planet-data/actions/runs/51619782410) 已同步到 [r2.pid.im](https://r2.pid.im/status.json)。资料 data-8 第 2 次修订共 18,181 个文件，含 18,069 张 WebP 和 60 个解包 JSON。工具箱 v1.1.8 共 2 个文件。原仓库旧版任务和脚本已恢复，旧资料签名、清单、图片索引和三档图片摘要抽验通过。
- 对 R2 和自建节点双栈、IPv4、IPv6 三个地址分别核对中心签名、节点就绪版本和清单。完整下载 data.zip、toolbox.exe 以及抽样的三档图片和三类 JSON，SHA-256、HEAD、CORS、Range 检查均通过。一次慢速线路读取大清单超时，换用公共 DNS 返回的地址后通过。两个节点的两个项目均通过 examples/check-download.mjs 的业务签名和文件校验。
- Docker Hub 和 GHCR 的 latest、repo、v0.3.2 双架构索引均为 `sha256:077d1435be242055f7992d946414c5836ae1be87f5d7d83b917477af9662c335`，posase 为 `sha256:3a1f21fc2a2d2f90e6731ce2195f2704560cd03f13811a8dbad456e6308b31f8`。生产节点运行 v0.3.2，容器内全量校验通过。

## 仍需现场验证

待验证生产带宽上限与实际断网重启。GitHub Pages 提供公开目录，未启用 Cloudflare 管理后台、生产 Access 或 PAT。未在原生 ARM 主机、物理断电或写满场景下验证，wiki 仍待提供转换包。

## 自动分发

- `python -m unittest discover -b -s deploy` 覆盖签名无效、未变化、禁用、固定版本、草稿、预发布版、单个上游故障、多个版本合并触发。已通过本地测试。
- 在线验收时运行「检查上游版本」，核对未变化时跳过构建。新版本需在「发布任务」确认成功，再核对官网目录及节点状态。在 Distributor 的发布记录中核对 `r2`，再运行 `node deploy/xdata/verify.mjs` 对照签名目录、就绪版本及下载样本。

## 全部项目绑定

本地测试 `TestAllProjectsSignedUpload` 从一个项目开始，新增两个不同 ID 的项目，使用签名清单向模拟 S3 上传并核对三个项目的文件和状态。随后停用、归档并检查空项目列表。指定项目的节点保持原有范围，混合通配符和 ID 的配置校验失败。Go 竞态检查、前端测试和浏览器切换同步范围的端到端测试通过。

## 停止旧版分发（2026-12-25）

旧版 `sync-r2.yml` 已停用，`distributor-r2.yml` 仍启用。现场确认旧版 data-8 的入口签名、清单、索引和三档图片抽样摘要可用。签名节点入口指向 Posase 和 r2.pid.im，两个项目的 18,183 条文件记录均使用 GitHub 附件作为上游。两个节点的工具箱、资料分别运行联调示例通过。模拟节点清单请求失败后成功使用中心副本，篡改清单的测试被拒绝。

## 后台发布授权

使用临时浏览器和模拟 GitHub 接口测试。保存配置后刷新，提交任务只需本地密码。错误密码无写入，正确密码提交一次，连续提交复用同一授权。令牌过期后锁定，编辑内容保留。清除本机记录并锁定后显示 GitHub 工作流链接，项目和操作提示随选择变化。测试不使用生产令牌。

## 通用下载页与文档

- 11 项站点单测、类型检查、本地 Agent 下载和 Pages 浏览器回归通过。模拟三条线路只显示一张节点卡片，IPv6 筛选和 IPv4 文件链接均指向对应入口。模拟节点版本落后时仅原始附件可使用 GitHub，ZIP 成员没有错误的直链。
- 真实快照生成的首页摘要为 1,124 字节，包含两个项目。Chrome 检查项目页、节点页、文件列表和后台部署页在 320 到 1360 像素宽度下无横向滚动。原部署链接可跳转到后台。
- 通用示例 `examples/download.mjs` 在 R2 和自建节点分别下载并验证了两个项目的文件。

## 网站与控制台视觉更新

- 按 HTML 样例复用矢量资产和主题，检查浅色、深色及 320 至 1360 像素的多档宽度。官网、文档、控制台共用导航。控制台各页及编辑器在受测宽度下无页面横向溢出。
- 前端类型检查、11 项单测、本地 Git 与 Agent 下载、Pages 的前缀路径和浏览器流程通过。浏览器覆盖来源切换、版本落后、解包文件、线路选择、部署跳转、主题记忆以及本机授权复用。下载示例生成的临时内容不参与实际发布。

## 控制台授权与简化配置

- 前端类型检查和 13 项单测通过。本地端到端测试覆盖变更提交、发布、Agent 下载校验和配置恢复。
- 带路径前缀的 Pages 浏览器测试通过。模拟 GitHub 账号无写权限、密码错误、令牌失效、主动锁定和闲置 15 分钟等情况。未解锁时直接访问后台子页不读取仓库配置，构建产物不含后台配置副本。
- 在浏览器中仅填仓库或已批准的节点地址即可预览配置。检查未批准地址被拒绝、归档后禁用及本机授权复用。测试未写入生产配置。

## 单节点发现与离线读取

- `go vet ./...`、`go test ./...` 通过。增加部分绑定 Agent 与 S3 的原始签名信封比对，覆盖未绑定项目清单、异常路径、过期引用、离线重启及对象存储目录防回退。
- 本地构建 v0.3.3 的 linux/amd64 和 linux/arm64 镜像。Docker Compose 在 amd64 环境验证双栈、目录与原始签名逐字节相同、上游断开后重建容器继续读取目录和文件。
- 生产抽测分别限制客户端只访问 `cdn.posase.net`、`cdn4.posase.net` 或 `r2.pid.im` 一个来源。目录修订 6 的签名与摘要一致。资料项目 18,181 个文件、工具箱 2 个文件，抽取缩略图和工具箱更新 JSON 校验成功。服务器使用 IPv4 和 IPv6 获取两条线路的项目目录，响应摘要一致。
- Docker Hub 仓库模式 v0.3.3 的双架构索引为 `sha256:a6d63ce2da72c6bd5da1687e92cc38849058e0bef7a87704672e784b29d49b69`。腾讯云节点沿用原数据卷、反代和加速设置。R2 任务固定在 Distributor 提交 `3404829800cf61dd0d7a3549b18cd87b35f0fa9a`。
- GitHub 内置来源回归通过。Go 测试核对发布器生成的节点类型、Raw 目录地址、项目绑定以及 Agent 的签名副本。Pages 浏览器测试确认三条镜像线路加一个原始来源只展示两个节点。

## 动态入口发现

- 前端类型检查、15 项单测和带路径前缀的 Pages 浏览器回归通过。验证动态增删、换域名、同一节点多线路、去重、签名无效、目录摘要冲突和跨修订混用。
- 使用实际签名目录在本地浏览器检查入口配置导出，模拟刷新失败时保留上次验证结果。在 320、390 和 1280 像素宽度下未发现页面横向溢出。

## R2 迁回 Distributor（2026-12-26）

[上游最后一次上传](https://github.com/jesongit/planet-data/actions/runs/51912106610) 完成后，才启动 [Distributor 首次全量同步](https://github.com/jesongit/distributor/actions/runs/51915382905)。两项环境密钥使用目标环境公钥加密迁移。临时工作流和加密产物已移除，planet-data 文件树与迁移前一致。

原桶和空前缀未变。全量核对 data-9 的 18,181 个文件、工具箱 v1.1.9 的 2 个文件。节点状态两项同步时间更新为 07:28:01 和 07:28:04 UTC，版本和清单摘要均未变化。

首次[发布联调](https://github.com/jesongit/distributor/actions/runs/51915658034)中复用工作流未取得环境密钥，写入前退出。改为发布作业直接使用 `xdata` 环境，保留共用组合操作及串行锁。[发布内全量同步](https://github.com/jesongit/distributor/actions/runs/51916097255)、[独立增量同步](https://github.com/jesongit/distributor/actions/runs/51916102399)、[仓库检查](https://github.com/jesongit/distributor/actions/runs/51916095077) 均成功。全量核对 18,183 个文件并更新两项同步时间，增量任务确认均为当前版本。定时触发尚未单独观察。

运行 `node deploy/xdata/verify.mjs` 确认官网与 R2 签名目录修订 9 一致，两个项目的最新清单、节点状态和版本入口相符。资料包、三档图片、三份 JSON 和工具箱的 SHA-256、HEAD、CORS、Range 均通过。确认线上后台入口指向本仓库。验证通过后停用 planet-data 的 `distributor-r2.yml`，旧版 `sync-r2.yml` 保持停用。移除了 Distributor 的旧通知密钥和委托变量。保留原仓库环境授权供必要时回滚。

迁移未改变版本保留策略。切换前，planet-data 的在途任务在 data-9 就绪后依照原有仅保留最新版本的配置清理了 data-8。当前版本的下载路径、桶和域名均未变。

## R2 资料就绪通知（2026-12-26）

- `python -B -m unittest discover -b -s deploy/xdata` 的 13 项测试与 `python -B -m unittest discover -b -s deploy` 的 4 项测试通过。覆盖通知未配置、验签失败、解绑、无版本、就绪状态不符、网站已追平或领先、请求超时、补发、非 204 回执、重定向和日志脱敏。actionlint 1.7.12 检查发布与独立 R2 工作流通过。
- 本地构建 Go 程序，对 [dist 快照](https://github.com/jesongit/distributor/tree/58f03596b5394819f1abdac40336d9951bc531b2/api/v1) 的 17 份元数据运行 `verify-dist`。通过公开 GET 读取 xdata 状态为 data-9 r3，网站 `releaseSequence` 为 8。实际执行通知判断，在本地捕获请求体并模拟 GitHub 204，无外部写入。
- 未配置线上密钥或触发任何真实通知。首次上线应按[接入说明](../deploy/xdata/README.md)核对两边运行记录及网站清单，并确认下次定时检查跳过已发布版本。

同版通知验证补测通过。R2 的 16 项和上游检查的 4 项 Python 测试通过，覆盖同版只发送一次、不同版拒绝、缺令牌和无目标时失败。两个工作流通过 actionlint 1.7.12。真实同版派发与网站去重仍需联调。

## v2 增量分发

- `go vet ./...` 与 `go test -count=1 -race ./...` 通过。运行时指定了本地签名快照及可信发布公钥，包含 `TestV2Replay`。回放 data-8 r1、r2 和 data-9 r3，重新分片、验签并逐项对照原路径、大小、摘要。最后一跳 18,181 条路径中新增 8 个资源对象，合计 2,849,711 字节，307 个索引分片中 68 个新增。未下载真实资源或测量生产流量。
- `TestV2UpgradeAndIncremental` 使用临时密钥、回环上游和 gofakes3，验证已有 v1 后默认发 v2、手动补发 v1 时 v2 目录逐字节不变、再次默认发 v2、拒绝其他协议值、跳版、保留升级包、失败后重试、无变化、改名、缺件修复、清理预演、24 小时宽限期、失效确认、共享引用和拒绝倒退。改变一个对象时每个目标各回源一次，模拟桶只写该对象一次。只改路径时没有资源 GET 或 PUT。`TestV2Shards`、`TestV2OnlyAndGroups` 和 `TestAdapters` 覆盖分片损坏、部分绑定、签名拒绝、跨标签图片及相同内容去重。
- Docker Buildx 在本地构建 repository 目标的 linux/amd64 和 linux/arm64 镜像。arm64 在模拟环境运行 `version`。amd64 的 `node tests/docker.mjs` 用现有 `posase/distributor:v0.3.3` 先同步 v1，再移除测试源文件，保留卷升级至本次本地镜像。两套目录、下载、双栈健康检查及断开上游后重建均通过。未推送镜像。
- `npm run check`、15 项站点单测、Astro 构建、Wrangler Functions 本地编译、`npm run e2e` 及子路径 Pages 浏览器测试通过。浏览器流程验证项目创建、单次手动发布 v1、任务自动恢复默认 v2、两行独立就绪记录、v2 独立更新、首页摘要、公开下载和保留旧链接。早期测试只等待 v1 就绪导致提前探测 v2，已改为分别核对两套就绪记录。Pages 模拟旧站补充了 v2 目录 404。
- 上游轮询 5 项、xdata 17 项 Python 单测、actionlint、注册表校验和离线模型通过。没有触发真实 GitHub 任务、向外部发送通知、修改业务仓库或写入真实 R2。原业务应用安装与升级、原生 arm64、生产域名及真实 R2 条件写入仍需独立验收。

## v0.4.0 生产验收

- 主仓库提交 `9b0c833` 的 [CI](https://github.com/jesongit/distributor/actions/runs/51975119769) 和[中心发布](https://github.com/jesongit/distributor/actions/runs/51975119884) 通过。dist 提交 `2615e84` 经固定公钥全量校验。相对 `7aedc9b`，v1 目录仅新增签名标记 `v2.json`，既有版本和项目清单未变。新目录含 data-11 和 v1.1.10，首次 v2 修订均为 1。
- Docker Hub 和 GHCR 已发布双架构[仓库模式镜像](https://github.com/jesongit/distributor/actions/runs/51975142567)和[节点专用镜像](https://github.com/jesongit/distributor/actions/runs/51975148292)。生产 Agent 保留 v0.3.3 容器和数据备份。v0.4.0 原卷校验、健康检查及公网下载通过。
- R2 首次建立 18,220 个资料对象与 2 个工具箱对象。Agent 和 R2 两个节点均通过 v1 旧链接抽检、v2 清单验签和 8 个资源组逐组抽样下载及摘要验证。官网浏览器实测两个项目均有两个可用节点。R2 对本次 `Python-urllib/3.14` 请求返回 403，带应用名称的 User-Agent 和 Chrome 可访问，接入应设置应用标识。
- [R2 无变更增量复跑](https://github.com/jesongit/distributor/actions/runs/51975792763) 通过。没有再次上传 v2 资源，两个项目的 `synced_at` 均与首次就绪时相同。
- [上游检查](https://github.com/jesongit/distributor/actions/runs/51975492148) 确认无变化并跳过发布。Wiki 已有 data-11，未发送跨仓库通知。本次未修改业务仓库，未手动发布 v1。旧版工具箱的实际跨版安装和后续新版本增量仍待业务发版时验证。
