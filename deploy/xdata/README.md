# Cloudflare R2 分发

[查看节点状态](https://xdata.pid.im/distributor/status.json) · [查看或重跑 R2 任务](https://github.com/jesongit/planet-data/actions/workflows/sync-r2.yml) · [编辑项目绑定](https://jesongit.github.io/distributor/admin/#nodes)

## 日常操作

- 在 Distributor 后台编辑 `xdata` 节点，勾选项目并保存。保持存储别名 `xdata`。等中心发布成功后，独立任务每小时第 47 分钟检查一次签名目录。GitHub 排队可能造成延迟。
- 需要立即更新时，在上方 R2 任务页选择 Run workflow，分支选 `main`，标签用 `latest`，不勾选 `check_only`。这会校验兼容镜像，并重新检查签名目录内已绑定的文件。手动指定 `data-N` 只补齐旧客户端的历史文件。勾选 `check_only` 只验证上游资料包，不读写 R2。
- 在官网打开项目并检查绑定节点。只有状态中的版本、修订号和清单摘要全部匹配才显示下载入口。排序为 Posase 自建节点、Cloudflare R2、可用的 GitHub 原始附件。
- 在后台解绑项目或停用节点会从可用入口中移除对应绑定。停用整个节点时应同步暂停原仓库的定时入口，避免重复触发找不到目标的任务。保留原有发布触发时，请留意兼容镜像和独立分发节点共用该任务。

## 两套路径

| 用途 | 路径与保留方式 |
| --- | --- |
| Distributor | `/distributor/status.json`、`/distributor/projects/<项目>/<版本目录>/<文件>`。按项目保留策略推进。新对象写入后读回校验，再发布状态。只清理由本发布者签名、历史可验证的过期文件。 |
| 旧客户端 | `/planet-data.json`、`/releases/data-N/` 和 `/images/{thumb,standard,hd}/`。沿用原始签名及条件更新，历史对象只增不改。 |

资料正式版发布时立即触发兼容镜像更新。Distributor 的两个项目跟随 [dist 分支](https://github.com/jesongit/distributor/tree/dist/api/v1) 中已经签名的版本。R2 任务不会提前发布未经中心签名的新版本。定时任务跳过已就绪的相同版本，不反复下载图片。原有 Docker 节点无需换镜像。

## 维护与回滚

`planet-data` 仓库只保留触发入口和环境授权。[入口工作流](https://github.com/jesongit/planet-data/blob/main/.github/workflows/sync-r2.yml) 固定检出 Distributor 的公开提交，调用本目录中的组合操作。升级程序时先完成测试，再更新入口中的完整提交 SHA。回滚程序同样修改该 SHA，保持已发布版本的防回退检查。

- `planet-data` 的 `xdata` 环境继续使用 `R2_ACCOUNT_ID`、`R2_ACCESS_KEY_ID` 和 `R2_SECRET_ACCESS_KEY`。凭据仅由运行任务使用，权限需限定为 `planet-data` 桶的对象读写。新节点的程序只在 `distributor/` 前缀推送和执行保留策略。
- Distributor 的 `DIST_DELEGATED_NODES` 为 `xdata`，中心任务跳过该节点。其余 S3 节点继续使用原有 `DIST_TARGETS`。站点允许列表 `DIST_HOSTS` 包含 `xdata.pid.im`。
- 发布者公钥固定在 `action.yml`，资料上游公钥固定在 `signing.pub`。轮换密钥时同步更新固定版本。R2 任务只读取受信任版本中的程序，对动态分支只读取并校验签名数据。
- 兼容程序和测试来自 [planet-data 公开版本 ee0cbdb](https://github.com/jesongit/planet-data/tree/ee0cbdb30295aaa4e876672b6757e3adc1275985/.github/scripts)。
