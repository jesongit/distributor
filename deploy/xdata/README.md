# R2 下载节点

[节点状态](https://r2.pid.im/status.json) · [同步任务](https://github.com/jesongit/distributor/actions/workflows/distributor-r2.yml) · [管理后台](https://cdn.pid.im/admin/#nodes) · [接入指南](https://cdn.pid.im/docs/integration/)

## 自动覆盖全部项目

[R2 节点配置](../../registry/nodes/xdata.yaml) 使用 `projects: ["*"]`。所有启用且未归档的项目都参与同步，包括今后新增的项目。每个项目按自己的版本保留策略分发签名清单中的全部文件。自建节点的同步范围独立配置。

本仓库的 `xdata` 环境提供 R2 对象读写授权。同步时读取 Distributor 的签名节点目录。新增普通 GitHub Release 项目无需在上游额外配置令牌。对于其他来源，须先确认上传环境的下载主机允许列表包含对应域名，当前只允许 GitHub 相关下载域名。

## 下载入口

- 官网、后台和[签名目录](https://cdn.pid.im/api/v1/projects.json)由 GitHub Pages 提供。客户端也可直接使用 [R2 全局目录](https://r2.pid.im/api/v1/projects.json) 和 [节点列表](https://r2.pid.im/api/v1/nodes.json)，不依赖官网或 GitHub。
- R2 节点沿用标识 `xdata`，下载根地址为 `https://r2.pid.im`。自建节点优先，R2 其次，原始附件还可回退到 GitHub Releases。解包文件只在下载节点提供。
- 读取 [资料就绪版本](https://r2.pid.im/projects/data/latest.json) 或 [工具箱就绪版本](https://r2.pid.im/projects/toolbox/latest.json)，核对中心目标，再按版本清单中的路径下载。资料含 `images-thumb/`、`images-standard/`、`images-hd/` 和 `json/`。
- 在 Distributor 仓库根目录运行 `node deploy/xdata/verify.mjs`，需要 Node.js 和 curl。脚本只读，核对启用项目与绑定列表、签名、版本、抽样文件摘要、跨域、长度和范围请求。超过 32 MiB 的抽样文件只检查响应头和范围请求。

## 更新任务与历史地址

默认发布 [v2](../../docs/V2.md)，同步任务读取签名 `api/v2/catalog.json`，按项目列举桶内对象，先补齐缺件并回读校验，再提交 `v2/ready/{项目}.json`。桶授权必须允许在目标前缀列举、读取和写入。当 v2 目录已有 data 项目时，通知依据 v2 就绪记录，并携带 `protocol: 2`、`project: data`。仅有旧目录时沿用 v1 通知。上线前需让接收端支持新字段和对象路径。

[旧版同步任务](https://github.com/jesongit/planet-data/actions/workflows/sync-r2.yml) 已停用。`xdata.pid.im` 的 `/planet-data.json`、`/releases/` 和 `/images/` 保留旧内容。不要将旧入口用作最新版本回退。

[发布任务](../../.github/workflows/publish.yml) 在发布新快照后运行独立的 `r2` 作业。[本仓库 R2 工作流](../../.github/workflows/distributor-r2.yml) 在每小时第 47 分钟计划运行。两种入口及手动任务共享一把并发锁。每次取得锁后从 [dist 分支](https://github.com/jesongit/distributor/tree/dist/api/v1) 读取签名数据，校验后镜像 `/api/v1/` 下的目录及最新清单，同步 `/projects/` 并更新 `/status.json`。中心目标和本地就绪状态分别展示。

自动发布和定时检查跳过已就绪的版本。后台明确请求同步、重新发布或在 R2 工作流选择 **Run workflow**（`main`，默认全量）时，重新核对现存文件的摘要并补齐缺件。仅需增量检查时取消全量选项。发布触发的运行记录在 [publish](https://github.com/jesongit/distributor/actions/workflows/publish.yml) 的 `r2`，独立任务记录在本页顶部的同步任务链接。

两个域名共用公开桶 `planet-data`，按对象路径区分写入范围。两个域名均可能读取同一对象，域名不提供存储隔离。早期试用的 `/distributor/` 前缀已停止更新。新程序无需 Worker。

## 星笺网站通知

在 R2 上传成功后，发布、手动同步与每小时检查都会复查星笺网站的资料进度。即使本次无需写入 R2，也会复查。只处理签名目录中已启用且绑定到 xdata 的 data 项目。

1. 先确认网站 main 已部署接收逻辑，并已批准自动发布。在 [planet_wiki 仓库变量](https://github.com/jesongit/planet_wiki/settings/variables/actions) 设置 `PLANET_AUTO_SYNC=1`。
2. 在 Distributor 受保护的 `xdata` 环境优先使用专用密钥 `PLANET_WIKI_DISPATCH_TOKEN`，未配置时使用 `DISTRIBUTOR_TOKEN`。使用仅授权 `jesongit/planet_wiki` 的细粒度令牌，按 [GitHub 接口要求](https://docs.github.com/en/rest/repos/repos#create-a-repository-dispatch-event) 给予 Contents 读写权限。令牌仅注入通知步骤。缺少令牌时会发出警告并跳过通知，R2 上传仍可执行。
3. 用独立 R2 工作流在 main 手动执行一次增量检查。通知步骤复验本次签名目录和 [R2 节点状态](https://r2.pid.im/status.json)，逐项核对项目、版本、修订、摘要、路径。常规同步只有[网站清单](https://xbgd.pid.im/data/manifest.json)中的 `releaseSequence` 小于 `data-N` 的 N 时才向 `jesongit/planet_wiki` 发送 `planet-data-ready` 事件。`client_payload` 仅含签名引用的 `version`、`revision` 和 `sha256`。
4. HTTP 204 表示 GitHub 接收了事件。请继续检查[网站工作流](https://github.com/jesongit/planet_wiki/actions/workflows/site-data.yml)和线上清单。网站尚未切版时，下次成功同步 R2 后会补发。状态不明、版本不匹配或请求失败会标记通知步骤失败，不回滚已经上传的对象。常规同步在网站版本相同或更高时跳过通知，单独更新同一 data-N 的分发修订不会重发网站资料。

仅需验证跨仓库授权时，在独立 R2 工作流的 main 手动运行界面取消 `full`，勾选 `verify_notification`。该选项默认关闭。它在 R2 增量检查后仅向同一发布序号发送一次真实通知，网站应记录去重并跳过 KV 写入。缺少通知授权、目标未就绪或版本不同都会使验证失败。请同时核对网站端工作流的接收记录。

如需停止自动通知，确保两个通知密钥均不可用，同时关闭网站的自动同步开关。先核对两边是否存在排队或运行中的任务。

## 维护

- `jesongit/distributor` 的 `xdata` 环境只允许 `main` 分支。账号变量为 `R2_ACCOUNT_ID`，环境密钥为 `R2_ACCESS_KEY_ID` 和 `R2_SECRET_ACCESS_KEY`。上传作业只需仓库内容读取权限，发布签名密钥和 R2 授权分开保管。
- `publish.yml` 在通用 S3 推送步骤排除 `xdata`，由同仓库独立作业处理。其他 S3 节点继续使用 `DIST_TARGETS`。R2 上传本身无需另配委托变量或跨仓库令牌。
- 上传脚本固定桶名 `planet-data`，对象前缀为空。发布公钥固定在 `push.py`。升级同步程序随本仓库 main 生效。轮换公钥时先验证兼容性。
- 故障时可在本仓库回退工作流提交并手动复验。若必须恢复原仓库任务，先暂停本仓库自动与手动上传并确认无在途写入，再启用原仓库的 `distributor-r2.yml`。保留旧版 `sync-r2.yml` 的停用状态。
