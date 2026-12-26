# v1 协议和授权

所有项目默认发布 [v2 协议](V2.md)。手动发布 v1 只影响所选项目的当次发布。v1 的固定路径和旧版升级入口保持独立。

客户端接入步骤见[项目下载接入指南](../website/src/content/docs/docs/integration.md)，可用[联调示例](../examples/download.mjs)对照实际下载结果。

Publisher 读取 main 上的严格 YAML（schemas/*.v1.json），只信任运维在环境设置的主机和桶。文件按相对路径排序，NFC，大小写折叠后不能重复。原始版本另存，安全短标签直接作目录，其余使用 ~ 加 SHA-256。公开目录为 /api/v1，下文省略前缀。projects.json、nodes.json 和 nodes/{ipv4,ipv6}.json 按登记内容与目标变化递增 revision。projects/{id}/latest.json 和 versions.json 引用 {version}/r{revision}.json，不可变清单另有 manifest.json 新修订别名。只改变源地址也需更新修订。业务版本不能退回已被替代的旧版本。

节点注册表可设置 `projects: ["*"]`，自动选择所有已启用且未归档的项目。不能将 `*` 与项目 ID 混用。空数组表示不绑定项目。中心在签名前展开为具体 ID 列表，`nodes.json` 对外格式不变，已部署的节点无需升级。停用或归档项目后，下一次发布会将其从同步范围中移除，既有对象不会因此自动删除。

签名信封为 key_id、payload、signature，后两项用标准带填充 Base64，签名输入为解码后原始字节。key_id 为原始公钥 SHA-256 的前 16 位十六进制。先验证 Ed25519 再解码业务 JSON，入口的 sha256 指向清单 payload。轮换先向节点加入新公钥，再更换发布密钥，历史验证所需公钥长期保留。上游使用独立公钥，原信封按原字节下载。浏览器只展示 HTTPS 来源，节点负责验签。静态节点本地 latest 是就绪指针，status 汇总本机记录，不是心跳。

| 主体 | 权限 |
| --- | --- |
| 访客 | GET /api/v1、节点就绪内容，浏览器自动检测节点状态，可手动检测文件 |
| Access 管理员 | 读取配置和任务，校验、提 PR、触发固定任务 |
| 合并管理员 | 另需最新提交受审、检查通过和仓库允许合并 |
| 发布任务 | 读授权来源、签名、写 dist 和预置目标 |
| 节点 | 仅拉取，不能把中心配置当作本地权限 |

本地磁盘和部署者属于信任边界。外部清单、ZIP、事件参数、浏览器表单均不可信。私钥、令牌和私有地址不进入清单。首发显式初始化，之后从历史继续。CLI 成功返回 0，运行失败 1，用法错误 2。

projects.json 中的项目可含 keep。缺省值为 1，0 表示保留全部已同步版本，正数表示保留数量（含当前版）。同版更新清单只计一次。修改 keep 触发目录更新，无需增加内容修订。官网直接使用 latest.path，versions.json 仅作为可核验的发布记录，历史清单不保证对应节点仍提供文件。原始 GitHub Releases 附件可作为备用入口，archive 成员不得使用压缩包地址作为单文件直链。

## 静态读接口

节点表中的路径相对于 `nodes.json` 对应的 `endpoints` 地址。拼接时保留地址中的目录前缀，去掉末尾斜杠后再追加路径。所有节点都使用同一套相对路径，资源目录取自中心的 `latest.path`。使用 URL 构造器时可写成 `new URL("status.json", endpoint.replace(/\/+$/, "") + "/")`。第二个参数必须以斜杠结尾，第一个参数不要以斜杠开头，否则会丢失目录前缀。

客户端从[中心签名目录](https://cdn.pid.im/api/v1/projects.json)获取版本，从同一目录的 `nodes.json` 读取节点。Agent 另提供 `/healthz` 和 `/probe.bin`。静态存储节点可通过就绪状态和实际文件检查。

完整的本机样例见 [responses.json](evidence/responses.json)，每项含请求地址、状态、原始 JSON 及可读的已解码载荷。采样使用临时身份，重启后签名和时间会改变。公开元数据按 HTTPS 信任站点展示，Agent 独立验签。示例中的业务版本 r2 首次登记，平台 revision 因而是 1。

| 根 | 路径 | 结果 |
| --- | --- | --- |
| 中心 /api/v1 | projects.json | 目录 revision、config_sha256、nodes_sha256 及已启用项目的 latest |
| 中心 /api/v1 | nodes.json、nodes/ipv4.json、nodes/ipv6.json | family 分别为 all、ipv4、ipv6。没有独立入口时为空数组 |
| 中心 /api/v1 | projects/demo/latest.json、projects/demo/versions.json | 版本引用及历史修订数组 |
| 中心 /api/v1 | projects/demo/r2/manifest.json、projects/demo/r2/r1.json | 该版本当前和不可变指定修订，含 files、来源、归档依赖 |
| 节点 | /status.json、/projects/demo/latest.json | 明文就绪信息，path 引用中心 /api/v1 下的修订，不是节点文件路径 |
| 节点 | /projects/demo/r2/manifest.json | 节点已验证的签名信封 |
| 节点 | /projects/demo/r2/catalog.json | 固定文件。请求 Range 时返回 206 及 Content-Range |
| Agent | /probe.bin、/healthz | 64 KiB 探测文件、无内容的 204 存活响应 |

```sh
curl -f http://127.0.0.1:18770/api/v1/projects.json
curl -f http://127.0.0.1:18770/api/v1/nodes/ipv6.json
curl -f http://127.0.0.1:18770/api/v1/projects/demo/versions.json
curl -f http://127.0.0.1:18770/api/v1/projects/demo/r2/r1.json
curl -f http://127.0.0.1:18771/status.json
curl -I http://127.0.0.1:18771/projects/demo/r2/catalog.json
curl -i -r 0-15 http://127.0.0.1:18771/projects/demo/r2/catalog.json
curl -i -r 0-31 http://127.0.0.1:18771/probe.bin
```

Pages 生产站 /api/v1 每次重新验证，管理 API no-store。节点状态、最新入口、清单和探测文件 no-cache，固定资源 public、immutable、一年，ETag 为带引号的文件 SHA-256。资源支持条件请求 304、HEAD 和可选 OPTIONS。缺件或非法路径 404，不支持方法 405，区间越界 416，并发占满 429。管理接口错误见 [管理手册](ADMIN.md)。

## 来源格式和路径规则

HTTP 明确版本、文件名和摘要。外部 manifest 使用 schemas/manifest.v1.json 的原始 UTF-8 JSON 加上游签名信封，project 必须相同，输入 files 给出可直取文件。需要解压时提供 ZIP 本体并配置 rules。GitHub 发布先锁定 tag，再按返回的附件下载地址取数据。所有协议均要求运维显式授权实际主机，HTTPS 默认 443，禁用 URL 账户、查询和散列，重定向签名参数只随当次下载使用。私有网络只允许隔离测试模式的显式 HTTP 回环地址。生产主机白名单不应包含第三方可控制的 DNS。

路径必须是 NFC 相对路径，不使用空段、点开头段、Windows 设备名、冒号或反斜杠，不与 manifest.json、其他文件或父目录冲突。原始版本仅在满足 96 字符内、小写安全 ASCII、非保留名时直接用作目录，其他版本目录使用 ~ 加原版本 UTF-8 的 SHA-256。优先从 ref.path 取得目录。归档项 sources 指向 ZIP，archive 给出 ZIP 的 sha256、size、member，顶层摘要和大小针对输出文件。

## 多入口发现

Agent v0.3.3 和对象存储同步任务复制原始签名信封，提供 `/api/v1/projects.json`、`/api/v1/nodes.json`、`/api/v1/projects/{id}/latest.json` 及当前 `/api/v1/{latest.path}`。这些元数据覆盖所有已发布项目。文件和 `/status.json` 仍按本节点实际同步结果提供。Agent 验证全套目录后切换本地副本，重启时重新校验。对象存储最后写项目目录。读取时始终核对两份目录修订号和节点摘要，不一致则重新获取或换入口。历史清单以中心为准。

客户端内置多个网络独立的入口和可信公钥，支持手动指定节点。选择验签通过的最高目录修订，持久化该修订及摘要，拒绝回退或同修订不同内容。仅访问节点也可完成发现和下载。

## GitHub 原生来源

签名全量目录自动包含一个系统生成的 `@github` 条目，类型为 `github`，绑定具备已发布版本的 GitHub Release 项目。其 ID 不与可登记的节点 ID 重叠。发布环境中 `GITHUB_REPOSITORY` 确定 `endpoints.raw` 指向的 dist 分支地址。此入口只提供签名目录和清单，不参与状态探测。附件由已验证文件清单的来源定位，优先使用同步完成的镜像。

## 入口配置

客户端从任一可信初始入口配对读取项目与节点目录。通过验签、修订及摘要校验后，从启用的 Agent 和 S3 节点提取双栈、IPv4、IPv6 地址，从 GitHub 条目读取 Raw 地址。按节点 ID 分组，相同入口去重，保留路径前缀。首次连接和恢复入口由客户端配置。后续用最新签名目录替换动态候选列表。文档的复制按钮和 `node examples/download.mjs --entries` 输出的 `bootstrap` 是 HTTPS 入口快照，不能代替已签名的目录。
