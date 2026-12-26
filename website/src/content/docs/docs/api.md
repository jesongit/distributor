---
title: 静态 API
description: 查询项目、节点、版本清单与文件的路径、响应格式和校验规则。
---

读取公开资源无需登录。新版本默认使用 v2，验签和文件选择步骤见[接入指南](../integration/)。

## v2 增量下载

| 相对入口的 GET 路径 | 用途 |
| --- | --- |
| `api/v2/catalog.json` | 签名项目目录、最新快照引用和节点绑定 |
| `api/v2/{latest.path}` | 签名快照及资源组的分片索引 |
| `api/v2/projects/{id}/index/{sha256}.json` | 文件路径、摘要和大小 |
| `v2/ready/{id}.json` | 当前节点已同步的快照和资源组 |
| `v2/objects/{id}/sha256/{摘要前两位}/{完整摘要}` | 内容对象 |

## v1 旧版升级

以下接口保留最后发布的 v1 版本。项目仅发布 v2 时，v1 项目目录不包含该项目。`{dir}` 是 v1 的 `latest.path` 去掉最后一个文件名后得到的相对目录。

### 任意节点启动

从[当前目录入口](../integration/#entries)选任一可用地址即可启动。官网、Agent（v0.3.3 起）和对象存储均提供下列接口。客户端每次刷新签名目录时，从 `nodes.json` 的 `nodes[].endpoints` 获取最新入口，新增节点无需逐一配置。

| 相对入口的 GET 路径 | 用途 |
| --- | --- |
| `api/v1/projects.json` | 已发布 v1 的项目与目标版本 |
| `api/v1/nodes.json` | 全部启用节点与实际绑定 |
| `api/v1/projects/{id}/latest.json` | 已发布项目的最新签名引用 |
| `api/v1/{latest.path}` | 当前版本的签名文件清单 |

目录中有项目不代表本节点已经同步其文件。下载前读取下方的节点状态。发布切换期间如两份目录修订或摘要不匹配，应重试或更换入口。历史修订和按地址族拆分的目录请查询中心。

## 中心接口

从官网根地址拼接 `api/v1/` 即可访问中心接口。下列路径均相对于中心地址，返回包含 `key_id`、`payload`、`signature` 的签名信封。表中字段指验签后解析的 payload。

| GET 路径 | 内容 |
| --- | --- |
| [projects.json](../../api/v1/projects.json) | 项目列表、各项目的 `latest`、目录修订号和 `nodes_sha256` |
| [nodes.json](../../api/v1/nodes.json) | 节点 ID、启用状态、优先级、绑定项目与入口地址 |
| `nodes/ipv4.json`、`nodes/ipv6.json` | 指定地址族的独立入口 |
| `projects/{id}/latest.json` | 中心发布的最新版本引用 |
| `projects/{id}/versions.json` | 历史版本引用，节点可能已按保留策略清理文件 |
| `latest.path` 指定的路径 | 固定修订的版本清单，包含文件路径、大小、摘要和来源 |

## GitHub 原生来源

发布器为已发布的 GitHub Release 项目自动加入一个 `id: @github`、`type: github` 的内置条目，绑定信息在签名的 `nodes.json` 中。按类型区分来源，避免把 GitHub 当作 Agent 探测。

- `endpoints.raw` 为 GitHub Raw 的目录根地址。保留路径前缀，拼接 `api/v1/projects.json` 和 `api/v1/nodes.json` 即可查询。未指定发布仓库时该字段可空。
- GitHub 不提供 `status.json`。下载使用已验签清单中对应文件的 `sources[]`。有 `archive` 时该链接指向压缩包，不能作为解压后单个文件的直链。
- 不访问 GitHub 的客户端仍可通过任一镜像 发现全部来源，跳过 GitHub 类型即可。

## 节点接口

节点入口取自 `nodes.json` 的 `endpoints`。拼接路径时保留入口已有的子目录。所有节点使用相同的资源路径。

| GET 路径 | 响应 |
| --- | --- |
| `status.json` | 普通 JSON，包含节点 ID 与各项目的就绪版本 |
| `projects/{id}/latest.json` | 普通 JSON，当前节点已就绪的版本引用 |
| `{dir}/manifest.json` | 已签名的版本清单 |
| `{dir}/{file.path}` | 文件原始字节，按路径段进行 URL 编码 |

中心的 `latest` 表示发布目标，节点的 `latest` 表示实际可用版本。两者的项目、版本、修订号、清单摘要和路径应全部匹配。节点状态不能替代签名验证。

## 文件字段

| 字段 | 含义 |
| --- | --- |
| `path` | 版本目录内的相对路径，可含子目录 |
| `size`、`sha256` | 最终文件的字节数和 SHA-256 |
| `sources[]` | 上游来源，使用前按客户端策略检查主机和重定向 |
| `archive` | 可选。存在时，来源是 ZIP，`member` 指定成员，`size` 和 `sha256` 描述压缩包 |

## 请求与错误处理

文件可使用 HEAD 查询响应头，使用 Range 请求部分内容。浏览器跨站读取需节点允许相应来源。

| HTTP 状态 | 处理方式 |
| --- | --- |
| 200 | 完整响应。续传时收到 200 应从头写入 |
| 206 | 核对 `Content-Range` 后写入对应区间 |
| 404 | 检查路径、版本是否仍可用，或换用同修订的就绪节点 |
| 405 | 改用支持的请求方法 |
| 416 | 区间无效，核对文件长度和本地偏移 |
| 429 | 降低并发，按 `Retry-After` 延迟重试 |
