import type { Config } from "./config"

export const settings = [
  {
    key: "bandwidth_mbps",
    label: "总带宽 (Mbps)",
    env: "BANDWIDTH",
    value: 150,
    min: 1,
    max: 100000,
  },
  {
    key: "request_mbps",
    label: "单请求 (Mbps)",
    env: "REQUEST_LIMIT",
    value: 50,
    min: 1,
    max: 100000,
  },
  {
    key: "storage_gib",
    label: "存储预算 (GiB)",
    env: "STORAGE",
    value: 100,
    min: 1,
    max: 1048576,
  },
  {
    key: "concurrency",
    label: "并发数",
    env: "CONCURRENCY",
    value: 8,
    min: 1,
    max: 128,
  },
  {
    key: "interval_seconds",
    label: "同步间隔 (秒)",
    env: "INTERVAL",
    value: 300,
    min: 10,
    max: 86400,
  },
] as const

export function command(
  repo: string,
  node: Config,
  https: boolean,
  port: number,
  pub: string,
  overrides: Config = {},
  direct = false,
  accelerate = false,
) {
  if (
    !/^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?\/[A-Za-z0-9._-]{1,100}$/.test(
      repo,
    ) ||
    repo.endsWith(".")
  )
    throw Error("仓库名称无效")
  if (
    !node.enabled ||
    node.type !== "agent" ||
    !/^[a-z][a-z0-9-]{0,47}$/.test(node.id) ||
    typeof node.id !== "string"
  )
    throw Error("请选择已发布且启用的 Agent 节点")
  if (https && direct) throw Error("直连与内置 HTTPS 不能同时启用")
  if (pub && !/^[a-zA-Z0-9+/]{43}=$/.test(pub)) throw Error("公钥格式错误")
  if (!https && (!Number.isInteger(port) || port < 1 || port > 65535))
    throw Error("端口范围为 1 至 65535")
  if (
    https &&
    (!Object.keys(node.endpoints).length ||
      Object.values(node.endpoints).some(
        (u) =>
          !/^https:\/\/(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}(?::443)?\/?$/i.test(
            String(u),
          ),
      ))
  )
    throw Error("自动 HTTPS 需要不带路径的公开 HTTPS 域名")
  const name = "distributor-" + node.id
  const args = [
    "docker run -d --name " + name,
    "--restart unless-stopped",
    "-v " + name + "-data:/data",
    https
      ? "-p 80:80 -p 443:443"
      : (direct ? "-p " : "-p 127.0.0.1:") + port + ":8080",
    "-e DIST_REPO=" + repo,
    "-e DIST_NODE=" + node.id,
  ]
  if (pub) args.push("-e DIST_PUBLIC_KEY=" + pub)
  if (repo === "jesongit/distributor") args.push("-e DIST_SITE=cdn.pid.im")
  if (https) args.push("-e DIST_HTTPS=true")
  if (accelerate) args.push("-e DIST_GITHUB_PROXY=https://gh.pid.im")
  for (const f of settings) {
    const v = overrides[f.key]
    if (v === undefined || v === "") continue
    if (!Number.isInteger(v) || v < f.min || v > f.max)
      throw Error(f.label + " 请填写 " + f.min + " 至 " + f.max + " 的整数")
    args.push("-e DIST_" + f.env + "=" + v)
  }
  return [...args, "posase/distributor:repo"].join(" ")
}
