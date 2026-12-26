---
title: 项目下载接入指南
description: 根据项目 ID 找到最新版，从就绪节点下载文件并验证完整性。
---

客户端只需知道**任一可达的目录入口、发布公钥和项目 ID**。所有公开接口都可以用 GET 读取，无需登录。项目决定发布哪些文件，客户端按清单中的相对路径选择文件。安装包、图片、JSON 和压缩包都遵循同一套流程。

[v2 目录](../../api/v2/catalog.json) · [v1 项目](../../api/v1/projects.json) · [v1 节点](../../api/v1/nodes.json) · [静态 API](../api/) · [v1 Node.js 示例](https://github.com/jesongit/distributor/blob/main/examples/download.mjs)

## v2 增量接入

后续版本默认发布到 v2。旧程序可通过 v1 获取最后一次手动发布的升级包。新程序按下列顺序读取静态接口，后文的 v1 接入说明仅供旧程序维护使用。

1. 从同一根地址取得 `api/v2/catalog.json`，按下文相同的信封规则验签。核对 `protocol=2` 和 `kind=catalog`，分别记录 v2 目录和项目的最高修订。不要把 v1 修订号与 v2 相比较。
2. 从目标项目的 `latest.path` 取得 `api/v2/{latest.path}`，验签并核对 payload 摘要、项目、版本、修订和 `kind=release`。选择 `groups[]` 中需要的组。
3. 对每个 `indexes[]`，用 `api/v2/projects/{id}/index/{sha256}.json` 读取文件表。先核对原始字节的大小和 SHA-256。未变化的分片可复用本地已验证副本。查单个文件时，取规范化路径 UTF-8 字节的 SHA-256，选择 `prefix` 匹配的分片。
4. 在绑定该项目的节点读取 `v2/ready/{id}.json`。核对节点、项目、版本、修订、快照摘要及所需组。文件路径取自索引，内容地址为 `v2/objects/{id}/sha256/{摘要前两位}/{完整摘要}`。复用本地校验通过的内容，只下载缺失文件。
5. 校验所有必需文件后再切换整份本地快照。旧版程序需先通过原更新通道取得支持 v2 的程序，不会自动识别新协议。

## 自动发现目录入口

**首次启动**时，从上方「当前目录入口」选择一个可达地址，也可复制入口配置。建议至少保留两个不同网络的初始入口，允许用户手动补充。官网和 GitHub 均不可用时，指定任一可达的镜像即可。复制的配置是当时的快照。

**后续启动**时，从已知入口读取 `api/v1/projects.json` 和 `api/v1/nodes.json`，按下文验签。上方列表也通过这两个 API 生成，点击地址可查看对应的签名节点目录。

1. 在通过验证的目录中选择最高修订。同修订内容冲突时停止更新。只在同一入口配对读取两份文件。
2. 遍历启用的 `nodes[]`。Agent 和对象存储取 `endpoints.dual`、`ipv4`、`ipv6`，GitHub 取 `endpoints.raw`。保留路径前缀并去重，按节点 ID 合并不同线路。上方列表和示例只导出 HTTPS 地址。
3. 保留初始入口作为恢复途径，用新目录**替换**旧的节点列表，持久化修订、摘要和可用地址。新增、停用和域名变更在发布后随目录更新。读取失败时保留上一次验证通过的结果。

目录发现无需按项目筛选。实际下载前再检查项目绑定和同步状态。GitHub Raw 只用于读取目录，GitHub Releases 提供原始附件，默认优先尝试已就绪的镜像。

## 先试一次下载

使用 Node.js 22 或更高版本，在仓库根目录运行以下命令。第一条列出本站已发布的项目。后续每一步都使用上一步的输出替换尖括号中的内容。

```sh
node examples/download.mjs
node examples/download.mjs "<项目 ID>"
node examples/download.mjs "<项目 ID>" "<HTTPS 节点入口>"
node examples/download.mjs "<项目 ID>" "<HTTPS 节点入口>" "<文件相对路径>"
```

第二条列出已绑定的 HTTPS 镜像和可选的 GitHub 来源。第三条检查指定节点是否就绪，并列出该版本的文件路径和字节数。最后一条在内存中下载并校验文件，成功时输出版本、下载地址、大小和 SHA-256。示例限制单文件不超过 64 MiB，不会写入磁盘或安装软件。

例如 `node examples/download.mjs toolbox github` 只列出 GitHub 原始附件，`node examples/download.mjs toolbox github update.json` 从 GitHub Releases 下载并校验。选择镜像时不会自动访问 GitHub 附件。

运行 `node examples/download.mjs --entries` 可通过 API 导出当前的 `bootstrap` JSON。示例默认用官网首次连接。用 `DIST_BOOTSTRAP` 指定任一入口即可独立运行，多个地址用英文逗号分隔，也可将「复制入口配置」得到的整段 JSON 作为环境变量的值。将下方占位符替换为上方列表中的镜像根地址，保留子路径。

```sh
export DIST_BOOTSTRAP="<镜像根地址>"
node examples/download.mjs --entries
node examples/download.mjs "<项目 ID>" "$DIST_BOOTSTRAP"
```

PowerShell 可在点击「复制入口配置」后执行 `$env:DIST_BOOTSTRAP = Get-Clipboard -Raw`，或使用 `$env:DIST_BOOTSTRAP="<镜像根地址>"`。示例不会主动连接新发现的主机，也不会在磁盘保存状态。正式应用应保存已验证的目录，按允许的地址范围使用新入口。

## 1. 确定项目的最新版本

| 本站配置 | 值 |
| --- | --- |
| 目录地址 | 在入口根地址后拼接 `/api/v1/` |
| Ed25519 公钥（Base64） | `1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=` |

自建平台时同时替换这两项。通过可信渠道核对并固定公钥，不能从下载响应中直接接受新密钥。

从同一个目录入口读取 `projects.json` 和 `nodes.json`。两个响应都采用签名信封。

```json
{"key_id":"…","payload":"…","signature":"…"}
```

1. `key_id` 是原始公钥 SHA-256 的前 16 位小写十六进制。用标准 Base64 解码 `payload` 和 `signature`。对 **payload 原始字节**做 Ed25519 验签，通过后才按 UTF-8 解析 JSON。
2. 两份目录的顶层 `revision` 应相同，节点目录的 payload 摘要应等于项目目录的 `nodes_sha256`。不一致时重新获取两份目录。
3. 在 `projects[]` 中按 ID 查找已启用项目，取出 `latest`。没有 `latest` 表示暂时没有可下载版本。

下面用虚构的项目 `demo` 说明字段，摘要已省略。

```json
{
  "project": "demo",
  "version": "v1.2.0",
  "revision": 3,
  "sha256": "…",
  "path": "projects/demo/v1.2.0/r3.json"
}
```

`version` 为项目版本，`latest.revision` 为发布修订号。相同版本也可能发布新的修订。客户端应记录最近验签通过的目录修订和摘要，拒绝修订回退或同修订不同摘要。

## 2. 选择就绪节点

对 `type: github` 跳过状态探测和路径拼接，按下文的备用来源规则处理。对其余镜像，在 `nodes[]` 中筛选 `enabled` 为真、`projects` 包含项目 ID 的节点。按 `priority` 从小到大尝试，根据网络选择 `endpoints.dual`、`ipv4` 或 `ipv6`。只访问客户端允许的入口，保留地址中的路径前缀。

读取节点的 `status.json`，核对 `status.id === node.id`。再逐项比较 `status.projects[id]` 与中心 `latest` 的 `project`、`version`、`revision`、`sha256`、`path`。缺项或不一致就换下一个入口。HTTP 200 只能说明请求成功。

## 3. 读取清单并构造文件地址

从 `latest.path` 去掉最后一个文件名，得到版本目录。直接使用该目录可以兼容特殊版本号。上例在节点和中心分别对应以下路径。

| 读取内容 | 相对路径 |
| --- | --- |
| 节点版本清单，优先读取 | `projects/demo/v1.2.0/manifest.json` |
| 任一目录入口同一修订的清单，节点读取失败时使用 | `projects/demo/v1.2.0/r3.json` |
| 节点文件，假设清单包含 `assets/icon.png` | `projects/demo/v1.2.0/assets/icon.png` |

两种清单都要使用发布公钥验签，核对 payload 的 SHA-256 等于 `latest.sha256`，并检查项目、版本、修订号一致。从清单的 `files[]` 中按完整路径选择文件。下面的函数接收已核验的版本引用、清单和已批准的节点入口。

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

## 4. 校验和切换版本

将文件下载到临时位置。限制接收字节数，检查实际长度等于 `file.size`，再对**文件原始字节**计算 SHA-256，与 `file.sha256` 比较。如果项目有独立的签名或格式要求，还需完成相应检查。全部通过后再替换本地版本。

多个文件构成一组资源时，应共用同一份已验证的清单。不要在每个文件下载前重新选择最新版。

## 失败与回退

1. 节点不可用时按优先级尝试其他就绪入口，保持同一修订。设置有限超时，遇到 429 按 `Retry-After` 退避。不要向下载源发送账号令牌或 Cookie。
2. 仅当 `file.archive` 缺失时，才可把匹配的 GitHub Releases `sources[]` 当作该文件的直链。限制仓库、HTTPS 主机和重定向目标。浏览器无法跨域读取 GitHub 附件时，可提供直接下载链接。
3. 存在 `archive` 时，来源指向 ZIP。若回退到该来源，先验证 `archive.size` 和 `archive.sha256`，只读取指定 `archive.member`，限制解压大小，再按单文件大小和摘要校验。
4. 断点续传应检查 206 和 `Content-Range`。返回 200 时从头写入。跨节点续传前确认目标摘要和大小相同，最终仍要校验完整文件。
5. 所有来源失败、版本切换导致 404 或验签失败时，保留上一次已验证版本。重新读取目录后按新的完整版本重试，不拼接不同版本的数据。

浏览器脚本读取跨站响应需要节点允许当前网站的来源。能直接点击下载，不代表脚本也能读取并校验响应。上线前请测试节点超时、清单过期、文件截断和摘要不符的情况。
