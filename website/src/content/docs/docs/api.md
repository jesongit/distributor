---
title: 静态 API
---
迁移工具箱、资料或图片的下载接口，请先看[项目下载接入指南](../integration/)，其中包括真实地址、签名验证和可运行示例。

访问站点 /api/v1/projects.json 和 /api/v1/nodes.json，按需读取 nodes/ipv4.json、nodes/ipv6.json。各响应均按签名信封包装。按 projects/{id}/versions.json 中的 path 取得不可变版本清单。latest.json 描述发布目标。

节点路径相对于 nodes.json 中登记的完整入口地址。先请求 `status.json`，确认节点 ID、项目、版本、修订号和清单摘要与中心一致，再下载 `projects/{id}/{版本目录}/{path}`。资源允许 HEAD 和 Range，静态入口每次重验。405 表示方法未允许，404 表示路径不存在，416 表示区间无效，429 请降低并发。

R2 的入口是 `https://xdata.pid.im/distributor`，拼接相对路径时保留 `/distributor`。原有 `https://xdata.pid.im/planet-data.json` 继续服务旧客户端。静态节点可通过状态、清单和文件检测，健康检查 `/healthz` 仅供 Agent 使用。

```sh
curl https://dist.example.com/api/v1/projects.json
curl https://v4.example.com/status.json
curl -r 0-31 https://v4.example.com/projects/demo/r2/catalog.json
curl -fsS https://xdata.pid.im/distributor/status.json
curl -fsS https://xdata.pid.im/distributor/projects/data/latest.json
```

浏览器主动检测需要节点允许官网跨域访问。无法检测时可从命令行核验，完整示例参见仓库 docs/PROTOCOL.md。
