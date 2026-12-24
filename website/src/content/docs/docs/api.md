---
title: 静态 API
---
访问站点 /api/v1/projects.json 和 /api/v1/nodes.json，按需读取 nodes/ipv4.json、nodes/ipv6.json。各响应均按签名信封包装。按 projects/{id}/versions.json 中的 path 取得不可变版本清单。latest.json 描述发布目标。

节点 GET /status.json 后对照 projects[id].sha256 和目标摘要，确认一致再下载 /projects/{id}/{版本目录}/{path}。资源允许 HEAD 和 Range，静态入口每次重验。405 表示方法未允许，404 表示路径不存在，416 表示区间无效，429 请降低并发。

```sh
curl https://dist.example.com/api/v1/projects.json
curl https://v4.example.com/status.json
curl -r 0-31 https://v4.example.com/projects/demo/r2/catalog.json
```

浏览器主动检测需要节点允许官网跨域访问。无法检测时可从命令行核验，完整示例参见仓库 docs/PROTOCOL.md。
