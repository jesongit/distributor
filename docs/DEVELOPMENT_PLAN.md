# 开发与恢复进度

勾选表示本地实现和本地验证已完成。尚未执行的云端及真实业务验收单列于末栏。

- [x] **P0 协议与仓库初始化**。检查环境，建立 Go 与站点工程、配置 Schema、版本规则、接口样例和测试基线。明确首次部署的初始化路径。
- [x] **P1 本地闭环**。先做单项目、单文件、单节点，再扩展到多项目、多来源和归档。使用临时目录与本地测试签名密钥。通过下方离线样例。
- [x] **P2 Agent 和 Docker**。打通同步、验证、限速、Range、状态、持久化和断网恢复。提供双架构 Dockerfile、Compose、非 root 运行与构建工作流。
- [x] **P3 持续发布**。实现 dist 历史、Actions 触发、S3 推送、Pages 静态清单更新和两个业务项目适配。验证重复、乱序和跨版本依赖。
- [x] **P4 文档官网与后台**。项目和节点表单、YAML 差异、PR、发布任务、状态矩阵、部署助手、角色鉴权、真实错误反馈。完成浏览器验收。
- [x] **P5 复审交付**。按验收清单回归，做故障演练。更新 README、部署、迁移和故障恢复说明。归纳真实环境仍需的最少配置。

## 可直接使用的输入

[离线测试样例](../tests/fixtures/distributor-demo/README.md) 为合成数据。用它提前验证完整性和版本切换，再核对真实上游格式。

## 工作记录

| 阶段 | 实现与决策 | 已执行命令和证据 | 仍需验证 |
|---|---|---|---|
| P0 | 空目录初始化 main，严格 YAML 和共享 v1 Schema，见 PROTOCOL.md | go test ./schemas、npm test 共用 cases.json | 公网解析分流 |
| P1 | Release、固定文件、签名外部清单、分片 ZIP 和本地镜像 | TestReleaseAndBucket、TestDemo、TestZipAndResume | 超大数据规模 |
| P2 | 非 root 只读容器、持久卷、独立 tcp4/tcp6 和出口预算 | 双平台 buildx、tests/docker.mjs、TestBandwidth | 原生 arm64 和外网 DNS |
| P3 | dist 单写入者、Pages 独立部署、S3 SDK、业务转换 | actionlint、gofakes3 测试桶、TestAdapters、TestRevisionsAndReplay | 真实 R2 |
| P4 | Astro、Starlight、Vue 3、Access、细粒度 PAT、后台七个功能区 | npm ci、check、test、build、Wrangler 本地编译、e2e | 生产 Access、分支规则和凭据 |
| P5 | 预览失败后重试丢失绑定已修复，手机表格重排，补强图片索引、历史保护、模拟权限测试 | go vet、go test -race、浏览器端到端与容器重建复验。截图在 evidence | 见 ACCEPTANCE.md |

上线补充记录见 [Posase 节点](../deploy/posase/) 和[验收记录](ACCEPTANCE.md)。GitHub Actions 负责上游签名校验、目录签名和公开站点发布，私钥只存于 publisher 环境。

如需继续开发，先检查当前工作树和 [验收记录](ACCEPTANCE.md)，不要覆盖已有快照、真实凭据或未提交修改。

v0.2.0 已将项目保留策略接入签名目录、Agent 和 S3 推送。官网只显示最新版并提供 GitHub Releases 备用入口。已执行 go test -race ./...、本地测试桶、双栈容器重建、网站测试和浏览器端到端测试。该版本未验证真实 R2 桶或生产升级。

v0.3.1 新增 Actions 整包发布、仓库首次整包安装、增量回退、可选 GitHub 加速与本地 inbox 导入。验证包括 go test -race ./...、ZIP 篡改和离线校验、双架构镜像构建、容器双栈健康检查、网站测试及浏览器端到端测试。

v0.3.1 已发布到 Docker Hub 和 GHCR，生产节点升级后通过容器内全量校验和公网 IPv4 下载测试。IPv6 已完成服务器本机验证，公网入站测试尚未通过。详见[现场验收记录](ACCEPTANCE.md)。

2026-12-24 v0.3.2 已上线。资料新增三档图片、解包 JSON 和同版本增补修订。GitHub Pages 使用 `cdn.pid.im`，自建和 R2 节点遵循相同路径。旧版 `xdata.pid.im` 的脚本和工作流已恢复到 planet-data，新版 `r2.pid.im` 由 [deploy/xdata](../deploy/xdata/) 发布，复用原仓库的环境授权。Docker Hub、GHCR、生产全量校验、自建节点的公网 IPv4 和 IPv6 下载、R2 抽检及官网联调均已通过。详见[现场验收记录](ACCEPTANCE.md)。

自动分发改为中心每 5 分钟读取公开 Release 元数据，验签后仅对变化发起检查。非 GitHub 来源保留原检查周期。跨仓库通知使用 Distributor 一处授权，R2 原有每小时检查继续运行。未修改上游仓库或节点运行环境。

R2 节点使用通用的全部项目绑定规则。管理后台在新建项目时提示自动加入，节点编辑器可切换全部或指定项目。中心按启用状态生成具体项目列表，旧版节点和 R2 上传任务继续消费原有签名协议。

2026-12-25 已停用 planet-data 的旧版 sync-r2.yml。保留旧数据、域名和上传授权，独立的 distributor-r2.yml 继续同步 r2.pid.im。下载示例优先从就绪节点获取版本清单，网络失败时请求中心同一修订。

GitHub Pages 后台统一复用本机授权，保留原有加密记录。未连接的浏览器可通过 GitHub Actions 运行仓库中已提交的配置。网页不读取仓库 Secret，R2 通知流程不变。

官网下载页改为按项目和节点浏览。发布 Pages 时从已验证的同一份快照生成下载摘要，卡片按清单摘要匹配，完整文件列表按需读取。节点按 ID 合并网络入口，GitHub 原始附件独立展示。节点部署入口归入后台。官网文档和联调示例统一使用项目 ID、节点入口与文件路径。

按提供的 HTML 设计统一官网、文档与控制台。资源卡片读取真实版本和文件大小，节点列表与下载弹窗按项目计算就绪状态。地球标记为示意，耗时来自浏览器到状态文件的实际请求。控制台通过横向标签切换八个管理页面，保留已有授权和审批流程。

控制台现将已有 GitHub 授权校验移至入口。未授权时只显示连接或解锁界面，授权后按需加载管理组件和仓库配置。公开下载和文档仍可直接访问。新建项目和节点的常用输入移到顶部，自动生成名称和 ID，默认值可通过高级设置调整。新建 Agent 默认同步所有启用项目，保留已有节点的绑定。归档提示说明停用、下架和旧文件保留的区别。
