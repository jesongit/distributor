# 系统设计起点

面向公开软件包、数据文件、图片和离线资源。平台维护项目注册表、发布清单和资源副本。使用方自行决定下载源。

本文记录原有 v1 架构。默认发布 v2、跨版本对象复用和旧版升级流程见 [v2 增量分发](ARCHITECTURE_V2.md)。

## 组件和权责

| 组件 | 权威数据或职责 | 失败时的行为 |
|---|---|---|
| GitHub main | 项目、节点配置和工作流 | 保留上次已发布配置 |
| Publisher 与 dist | 可验证的公开版本、文件依赖、发布序号和历史 | 单项目失败不覆盖已发布入口 |
| Agent | 主动拉取和本地就绪记录 | 缺文件时继续提供旧快照 |
| S3、R2 | 受控任务推送静态文件 | 只在回读成功后激活该目标 |
| 外部 HTTP 节点 | 维护者自行同步 | 无有效状态时显示未知 |
| Pages 官网 | 文档、静态清单、资源目录和下载链接 | 不依赖后台 API |
| 管理区与 Functions | 受保护的配置变更、PR 和任务操作 | 未通过鉴权不得读写管理数据 |

## 发布流程

```mermaid
flowchart TD
    A[后台配置变更] --> B[GitHub PR]
    B --> C[校验及授权合并]
    C --> D[Publisher]
    E[检查上游发布] --> D
    D --> F[静态签名清单]
    F --> G[Pages 公开目录]
    F --> H[Agent 拉取]
    D --> I[R2 推送]
    H --> J[节点本地验收]
    I --> K[存储目标回读验收]
    K --> L[R2 资料就绪且星笺网站落后时通知网站]
```

同一版本到达各个节点的时间可以不同。分发矩阵显示目标版本、节点实有版本和最后观测时间。例如目标已是 data-9，家庭节点仍在 data-8，节点继续服务 data-8，官网标记落后并等待 data-9 就绪。浏览器连不上节点时，只能说明这次探测未成功。

## 已实现的决策

- cmd/distributor 提供唯一 CLI。internal/dist 按 model、network、source、adapters、publish、store、agent、http 和 s3 划分职责。注册表与清单共用 schemas v1，Go 嵌入，npm 安装时用 AJV 预编译为静态模块，Workers 不需要运行时生成代码。
- 协议与权限见 [PROTOCOL.md](PROTOCOL.md)。项目目录记录归一化配置摘要，发布目标与目录修订分开。相同文件修改来源可升修订，同一版本文件集合或字节变更会失败。Actions 串行更新 dist，检查当前历史再推送，不强制覆盖。Pages 单独取最新快照，部署失败可独立重试。
- Go 使用标准库 Ed25519、SHA-256、net/http 和 ZIP。AWS SDK v2 对接 S3。下载支持临时文件及强 ETag 续传，缓存按摘要复用。节点以项目锁串行激活，临时目录与 public 同卷，用硬链接物化并原子重命名。status 和 latest 从就绪记录生成，仍在保留期内的旧版本可按固定路径访问。探测为访客本机观测。
- 管理后台用 GitHub 细粒度 PAT，业务身份由 Cloudflare Access 证明。服务端只构造限定路径和固定 main 的 Git 请求。仓库规则须要求最新提交通过检查和独立审查。所有演示代码位于 website/tests，仅在回环运行。线上 Functions 无绕过开关。

## 只读上游兼容

- [planet-toolbox](https://github.com/jesongit/planet-toolbox) 的 update.json 为 payload 和 signature。适配器验证原始 payload，校对签名 URL 与标签，保留原信封和完整 toolbox.exe。当前客户端仍需自行增加镜像入口。没有生成 EXE 差分。
- [planet-data 版本规范](https://github.com/jesongit/planet-data/blob/main/VERSIONING.md) 中的 sequence 与 data-N 对应。对照本机同名只读仓库的 1.2.0 发布脚本，按签名引用读取 history 和 packages，验证历史序号、真实 tag、name、size、sha256。data.zip 是必需离线包；tiers 选择分片，extract_images 用 assets/images.json 核对原图 ID 到分片成员的映射和转码摘要。manifest 文件 group 标注 metadata、offline、online-standard 等，original 仅按需保留 ZIP。分组收录范围固定，同一业务版本若要增加文件应采用新的项目 ID 或上游新版本。单元测试中的 data-8 为合成的四附件发布，复用 data-3。真实发行版另见 [验收记录](ACCEPTANCE.md)。
- [planet_wiki](https://github.com/jesongit/planet_wiki) 仍由业务端产出转换结果。examples/projects/wiki.yaml 假设授权 ZIP 根含 manifest.json、v/{hash}/...，映射到节点 /projects/wiki/{版本}/data/ 下。主站反代可将 /data/ 映射到该固定前缀，升级时需保留仍引用的旧 hash。目前未启用此 ZIP 方案。R2 同步后可按[接入说明](../deploy/xdata/README.md)发送资料就绪通知，由网站自行验签、转换和发布。通知只携带签名资料引用的版本、修订和摘要。原始 data.zip 不可替代站点数据。
- examples 默认全部禁用。全零公钥、摘要和 example.com 仅用于结构说明。真实启用前通过独立渠道确认签名公钥、授权、版本和域名。上游仅作只读核对，未写入任何外部仓库。

## 容量边界

首版是面向小型维护团队的批处理系统。项目每次检查接触真实上游并校验附件，空轮询不增加发布修订和站点构建。大型资料需按实际 API 配额、站点文件数、云带宽与单对象限制评估。单清单 payload 上限 17 MiB，单个 ZIP 上限 5 万成员、16 GiB 总展开量、单成员 8 GiB、压缩比约 200。达到上限会拒绝该次激活。每个项目的 keep 随签名目录下发。按快照修订号从新到旧计算已安装的不同版本，默认留一份，0 表示永久保留。节点在同一数据卷加锁，先将过期版本移出公开路径，再逐一清理清单列出的文件和不再被引用的摘要缓存。保留清单直到清理结束，便于中断恢复。发布端的签名历史和上游附件保持不变。
