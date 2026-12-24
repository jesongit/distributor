---
title: 项目下载接入指南
description: 星笺工具箱、游戏资料和图片如何从 Distributor 获取当前版本，校验后切换下载源。
---

接入只用公开 HTTPS GET，无需 GitHub 登录、R2 密钥或 Docker。客户端配置一个中心地址，并固定 Distributor 发布公钥。**不要把示例中的 `data-8` 或 `v1.1.8` 写死在代码里。**

[中心项目目录](https://cdn.pid.im/api/v1/projects.json) · [节点目录](https://cdn.pid.im/api/v1/nodes.json) · [可运行的 Node.js 示例](https://github.com/jesongit/distributor/blob/main/examples/check-download.mjs)

## 先选迁移范围

| 用途 | 项目 ID | 在分发清单的 `files[].path` 中查找 |
| --- | --- | --- |
| 工具箱自动更新 | `toolbox` | 先 `update.json`，再 `toolbox.exe` |
| 游戏资料全量更新 | `data` | 先 `planet-data.json`，再 `index-packages.json`、`data.zip` |
| 版本历史索引 | `data` | `history.json`，由资料入口中的 `history` 校验 |
| 逐项业务 JSON | `data` | `json/manifest.json`、`json/items/furniture.json` 等 |
| 三档图片索引 | `data` | `json/assets/images.json` |
| 单张图片 | `data` | `images-<档位>/<分片>/<图片摘要>.webp` |
| 分片包 | `data` | `images-<档位>-<分片>.zip`，分片为 0 到 f |

档位统一使用 `thumb`（缩略图）、`standard`（标准图）、`hd`（高清图）。同一个文件在自建节点和 R2 使用完全相同的相对路径。

## 先用三个请求查看实际响应

以 R2 上的工具箱为例。第一步查看节点状态，第二步查看工具箱就绪记录并从 `path` 截取目录，第三步查看文件头。正式客户端还要按下文验签和比对中心目标。Windows PowerShell 可将 `curl` 写成 `curl.exe`。

```sh
curl -fsS https://r2.pid.im/status.json
curl -fsS https://r2.pid.im/projects/toolbox/latest.json
# 下方版本号仅用于示例，实际从上一条响应的 path 取得目录
curl -fsSI https://r2.pid.im/projects/toolbox/v1.1.8/toolbox.exe
```

## 最小接入流程

### 1. 获取并验签中心目录

```text
https://cdn.pid.im/api/v1/
```

相对这个地址读取 `projects.json` 和 `nodes.json`。中心返回签名信封，示意如下。

```json
{"key_id":"…","payload":"…","signature":"…"}
```

用固定的 Ed25519 公钥验证 Base64 解码后 **payload 的原始字节**，再按 UTF-8 解析 JSON。签名也用标准 Base64 解码。`key_id` 是原始公钥 SHA-256 的前 16 位小写十六进制。不要对重新序列化的 JSON 验签。

| 签发者 | 固定公钥（Base64） | 使用位置 |
| --- | --- | --- |
| Distributor | `1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=` | 中心目录、分发清单 |
| planet-data | `yIvBUisw3jJfuzUWl13c2rjTF/UctmoLE+5+nHfs+WM=` | 业务入口 `planet-data.json` |
| planet-toolbox | `CalBSo+bknlqXMTp1/dYV4u3KdZQE0lJSB1O+mhvXK0=` | 更新入口 `update.json` |

通过可信发布渠道将公钥随客户端打包。业务入口沿用各自签名格式，可以没有 `key_id`。不要用响应自带的公钥替换信任配置。

校验两个目录的 `revision` 一致，且节点目录的 payload 摘要等于项目目录内的 `nodes_sha256`。不一致时重新取整对目录。按项目 ID 查找已启用项目，取 `projects[].latest`。下面是资料项目的一个真实版本引用。

```json
{
  "project": "data",
  "version": "data-8",
  "revision": 2,
  "sha256": "0718b7a644ada8a5998c3e8ab8a2f73ff305f0d3e69ffd894ec3d71a4d3b3318",
  "path": "projects/data/data-8/r2.json"
}
```

`version` 是业务版本，`latest.revision` 是该项目的发布修订号，顶层 `revision` 是目录修订号。三者分别处理。保存最近一次验签通过的修订和摘要，拒绝回退及同修订不同摘要。

### 2. 找到可用节点

从 `nodes.nodes[]` 过滤 `enabled` 且 `projects` 含目标 ID 的节点，按 `priority` 从小到大尝试。在同一节点按网络能力选 `endpoints.dual`、`ipv4` 或 `ipv6`。下面是本次部署的入口，实际绑定以签名目录为准。

| 节点 | 入口 | 说明 |
| --- | --- | --- |
| main-server | `https://cdn.posase.net` | 自建双栈，另有 `cdn4.posase.net` 与 `cdn6.posase.net` |
| xdata | `https://r2.pid.im` | R2，根路径直连 |

`xdata` 是签名目录中沿用的节点 ID。请读取节点的 `endpoints`。旧域名 `xdata.pid.im` 的资料已停止更新，保留历史文件，不能用作新版本的回退入口。

读取入口下的 [status.json 示例](https://r2.pid.im/status.json)。它是普通 JSON。检查 `status.id === node.id`，再逐项比较 `status.projects[id]` 与中心 `latest` 的 `project`、`version`、`revision`、`sha256`、`path`。缺项或不一致就尝试下一入口。也可读取 `projects/{id}/latest.json` 查看单个项目的就绪记录。不要仅凭 HTTP 200、时间戳或 `/healthz` 判定已同步。

### 3. 锁定清单，构造下载 URL

优先从已就绪的节点读取对应版本目录下的 `manifest.json`。请求超时或网络失败时，从中心请求 `latest.path`，例如 [资料 r2.json](https://cdn.pid.im/api/v1/projects/data/data-8/r2.json)。两种来源都要用 Distributor 公钥验签，并确认 payload 的 SHA-256 等于 `latest.sha256`，项目、版本、修订号都相符。大清单按项目和摘要缓存，摘要未变就复用。

在清单中按完整路径查找 `files[]`。下面的函数接收已核验的引用、清单和已批准的 HTTPS 节点地址。版本目录取自 `ref.path`，避免自行转换特殊版本号。

```js
function downloadURL(endpoint, ref, manifest, path) {
  const file = manifest.files.find(f => f.path === path)
  if (!file) throw new Error("该版本未分发此文件")
  const dir = ref.path.slice(0, ref.path.lastIndexOf("/") + 1)
  const relative = dir + file.path
  const parts = relative.split("/")
  if (parts.some(p => !p || p === "." || p === ".." || p.includes("\\")))
    throw new Error("路径无效")
  const root = endpoint.replace(/\/+$/, "") + "/"
  return new URL(parts.map(encodeURIComponent).join("/"), root).href
}
```

以 `data.zip` 为例，两个节点得到以下地址。

```text
https://cdn.posase.net/projects/data/data-8/data.zip
https://r2.pid.im/projects/data/data-8/data.zip
```

文件下载到临时位置，按 `file.size` 限制字节数，并对**文件本身**计算 SHA-256 与 `file.sha256` 比较。业务校验全部完成后再原子替换本地版本。

## 各项目改哪里

### 工具箱自动更新

- `planet-toolbox/src-tauri/src/update.rs` 的 `manifest` 从本次选定的版本目录取 `update.json`，保留现有 `verify`、版本递增检查及安装前校验。
- 业务签名里的 `version` 例如 `1.1.8`，分发版本为 `v1.1.8`。保留并验证签名中的 GitHub `url`，另传节点下载 URL 给下载函数。改写签名内容会导致验签失败。
- `toolbox.exe` 的大小和摘要须同时匹配业务签名和分发清单。检查更新到安装之间如目标改变，重新确认版本，避免下载另一个版本。
- `website/releases.js` 需要的发布日期、发行说明等字段可继续从 GitHub Releases 取得。下载按钮单独使用通过检测的文件链接。

### 工具箱资料更新

- `planet-toolbox/src-tauri/src/planet_data/cache.rs` 从节点获取 `planet-data.json`。`planet_data.rs` 按当前分发清单取附件。保持原有签名、序号防回退、结构兼容和缓存切换规则。
- 校验 `"data-" + sequence === ref.version`。先用业务入口的 `packages` 验证 `index-packages.json`，再用索引中的 `files["data.zip"]` 验证资料包。解压后核验包内 `manifest.json` 与 `branches.data.sha256` 及各业务文件摘要。
- 分发目录中的 `manifest.json` 描述下载资源。ZIP 内的同名文件描述游戏数据。两者用途和摘要不同。
- 分片可能复用较早发布的附件。节点 URL 用本次分发版本目录，GitHub 回退按实际来源的标签。节点默认仅保留最新版。若需根据 `history.json` 兼容旧结构，使用已验签的历史 GitHub 附件或本地已验证快照。

### 星笺网站和图片

1. `planet/scripts/planet/source.mjs` 在同一版本目录先读 `planet-data.json` 并验签，再取 `json/manifest.json`，核对其原始字节摘要等于 `branches.data.sha256`。不要把分发用的顶层 `manifest.json` 交给业务解析器。
2. 对业务清单的每个 `files` 键，前置 `json/` 后在分发清单查找。比如 `items/furniture.json` 对应 [家具 JSON](https://r2.pid.im/projects/data/data-8/json/items/furniture.json)。同时比对两份清单的大小和摘要。可按需逐个取用，无需解压整包。
3. 取 [图片索引](https://r2.pid.im/projects/data/data-8/json/assets/images.json)，按原图 ID 和所选档位查到相对路径。例如 `files[原图ID].hd` 的值为 `0/…webp`，则文件键为 `images-hd/0/…webp`。使用索引给出的分片，不按目标图片摘要重新分片。
4. 网站的 `planet/functions/data/[[path]].ts` 可保留原有同源接口，将内部请求从 `/data/images/{tier}/{key}` 映射到本版 `images-{tier}/{key}`。工具箱 `images.rs` 同样从该版本的 `images-hd/` 取单图。验证图片字节摘要与文件名和分发清单一致。

```js
// images 是已校验的 json/assets/images.json。复用上面的 downloadURL。
function imageURL(endpoint, ref, manifest, images, originalID, tier) {
  if (!["thumb", "standard", "hd"].includes(tier)) throw Error("未知档位")
  const key = images.files[originalID]?.[tier]
  if (!key) throw Error("当前版本没有这张图片")
  return downloadURL(endpoint, ref, manifest, "images-" + tier + "/" + key)
}
```

浏览器跨域读取和直接点击下载有区别。当前自建节点的 CORS 允许来源为 `https://cdn.pid.im`，其他站点前端可直接读取 R2 或在原有服务端完成请求。R2 公开 GET、HEAD 使用无凭据请求。桌面原生网络层和服务端不受浏览器 CORS 限制。

## 失败与回退

1. 本次下载固定同一个 `latest`。自建入口不可用时尝试就绪的 R2，再尝试当前签名清单中的 GitHub 原始附件。设置有限超时，遇到 429 按 `Retry-After` 退避。不要向下载源发送账号令牌或 Cookie。
2. 仅当 `file.archive` 缺失时，才可把匹配的 GitHub Releases `sources[]` 当作该文件的直链。限制仓库、HTTPS 主机和重定向目标。浏览器无法跨域读取 GitHub 附件时，可提供直接下载链接。
3. 存在 `archive` 时，来源指向 ZIP。若回退到该来源，先验证 `archive.size` 和 `archive.sha256`，只读取指定 `archive.member`，限制解压大小，再按单文件大小和摘要校验。
4. 断点续传应检查 206 和 `Content-Range`。返回 200 时从头写入。跨节点续传前确认目标摘要和大小相同，最终仍要校验完整文件。
5. 所有来源失败、版本切换导致 404 或验签失败时，保留上一次已验证版本。重新读取目录后按新的完整版本重试，不拼接不同版本的数据。

## 联调验收

在 Distributor 仓库根目录使用 Node.js 22 或更新版本，无需安装依赖。示例每次显式选择一个节点，仅在内存校验下载结果，单文件上限 64 MiB，不安装软件。它不包含解压、持久化防回退或自动选源逻辑。

```sh
node examples/check-download.mjs main-server toolbox
node examples/check-download.mjs xdata toolbox
node examples/check-download.mjs main-server data
node examples/check-download.mjs xdata data
```

[查看完整示例](https://github.com/jesongit/distributor/blob/main/examples/check-download.mjs) · [协议字段与响应](https://github.com/jesongit/distributor/blob/main/docs/PROTOCOL.md) · [网页节点检查](https://cdn.pid.im/)

同一版本的同一文件在两个节点应得到相同大小和 SHA-256。上线前再模拟节点超时、清单修订不符、文件截断和旧版本已清理，确认回退及本地缓存保护生效。
