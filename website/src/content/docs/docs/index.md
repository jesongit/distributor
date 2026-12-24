---
title: 快速上手
---
[公开目录](/) · [管理工作台](/admin/) · [静态协议](/docs/api/)

## 部署节点

下载发行镜像或在仓库执行 `docker build -t distributor:local .`。复制 agent.example.yaml 为 agent.yaml，填写经独立渠道确认的公钥、允许的上游主机和项目 ID。设置 roots 为站点根地址。执行 `docker compose up -d` 后查看 /healthz 和 /status.json。

## 注册项目

登录工作台，新建项目。GitHub Release 默认选正式版。固定文件需要已知版本和完整 SHA-256。外部清单需要可信公钥。先用离线样例检查规则，然后绑定允许的节点，预览差异并建立 PR。独立审查通过后确认合并。工作流运行成功后，在分发矩阵手动检查各入口。

## 信任与排障

通过安全渠道固定 Ed25519 公钥。签名输入为 Base64 解码的 payload 原文。轮换先增加公钥，再切换发布私钥，保留旧公钥验证历史。校验失败时检查允许主机、重定向目标、空间预算和公钥，不清空已验证快照。节点停用保留已有下载。

## IPv4 与 IPv6

IPv4 域名只设置 A，IPv6 域名只设置 AAAA，分别放通 TCP 443。参考 deploy/Caddyfile 将两个域名转发到 127.0.0.1:8080。动态 IPv6 使用外部 DDNS。分别从独立外网执行 curl -4 与 curl -6 验证。双栈连通不能证明 IPv6 连通。
