# R2 下载节点

[节点状态](https://r2.pid.im/status.json) · [同步任务](https://github.com/jesongit/planet-data/actions/workflows/distributor-r2.yml) · [管理后台](https://cdn.pid.im/admin/#nodes) · [接入指南](https://cdn.pid.im/docs/integration/)

## 自动覆盖全部项目

[R2 节点配置](../../registry/nodes/xdata.yaml) 使用 `projects: ["*"]`。所有启用且未归档的项目都参与同步，包括今后新增的项目。每个项目按自己的版本保留策略分发签名清单中的全部文件。自建节点的同步范围独立配置。

`planet-data` 提供任务运行环境和已有的 R2 存储凭据。跨仓库令牌只负责启动这个任务，项目列表来自 Distributor 的签名节点目录。新增普通 GitHub Release 项目无需在上游额外配置令牌。对于其他来源，须先确认上传环境的下载主机允许列表包含对应域名，当前固定版本只允许 GitHub 相关下载域名。

## 下载入口

- 官网、后台和[签名目录](https://cdn.pid.im/api/v1/projects.json)由 GitHub Pages 提供。客户端也可直接使用 [R2 全局目录](https://r2.pid.im/api/v1/projects.json) 和 [节点列表](https://r2.pid.im/api/v1/nodes.json)，不依赖官网或 GitHub。
- R2 节点沿用标识 `xdata`，下载根地址为 `https://r2.pid.im`。自建节点优先，R2 其次，原始附件还可回退到 GitHub Releases。解包文件只在下载节点提供。
- 读取 [资料就绪版本](https://r2.pid.im/projects/data/latest.json) 或 [工具箱就绪版本](https://r2.pid.im/projects/toolbox/latest.json)，核对中心目标，再按版本清单中的路径下载。资料含 `images-thumb/`、`images-standard/`、`images-hd/` 和 `json/`。
- 在 Distributor 仓库根目录运行 `node deploy/xdata/verify.mjs`，需要 Node.js 和 curl。脚本只读，核对启用项目与绑定列表、签名、版本、抽样文件摘要、跨域、长度和范围请求。超过 32 MiB 的抽样文件只检查响应头和范围请求。

## 更新任务与历史地址

[旧版同步任务](https://github.com/jesongit/planet-data/actions/workflows/sync-r2.yml) 已停用。`xdata.pid.im` 的 `/planet-data.json`、`/releases/` 和 `/images/` 保留旧内容。不要将旧入口用作最新版本回退。

[新节点任务](https://github.com/jesongit/planet-data/blob/main/.github/workflows/distributor-r2.yml) 每小时第 47 分钟计划执行一次。配置 [DIST_R2_TOKEN](../../docs/DEPLOY.md#自动分发) 后，Distributor 发布成功还会主动触发此任务。它在 `planet-data` 的 `xdata` 环境内签出固定提交的 Distributor，调用本目录的组合操作。程序从 [dist 分支](https://github.com/jesongit/distributor/tree/dist/api/v1) 读取签名数据，校验后镜像 `/api/v1/` 下的全局目录及最新清单，同步 `/projects/` 并发布 `/status.json`。定时检查会跳过已就绪的相同版本。需要立即执行时，在同步任务页面选择 **Run workflow**，使用 `main`，无需填写参数。

两个域名共用公开桶 `planet-data`，按对象路径区分写入范围。两个域名均可能读取同一对象，域名不提供存储隔离。早期试用的 `/distributor/` 前缀已停止更新。新程序无需 Worker。

## 维护

- 新节点任务继续使用原 `xdata` 环境中的 `R2_ACCOUNT_ID`、`R2_ACCESS_KEY_ID` 和 `R2_SECRET_ACCESS_KEY`。凭据仅供工作流使用，无需放入网站或 Docker 命令。
- Distributor 设置 `DIST_DELEGATED_NODES=xdata`，避免中心任务重复推送。其他 S3 节点继续使用 `DIST_TARGETS`。允许列表 `DIST_HOSTS` 包含 `r2.pid.im` 和 `cdn.pid.im`。
- 发布公钥固定在 `action.yml`。升级同步程序或轮换公钥时，先测试，再更新新节点任务引用的完整提交 SHA。
