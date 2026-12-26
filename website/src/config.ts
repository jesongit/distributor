import * as schemas from "./validators.js"
import { parse, stringify } from "yaml"
export type Kind = "projects" | "nodes"
export type Config = Record<string, any>
export type Files = Record<string, string>
export const allProjects = (node: Config) =>
  node.projects.length === 1 && node.projects[0] === "*"
export const projectIDs = (node: Config, projects: Config[]): string[] =>
  allProjects(node)
    ? projects.filter(p => p.enabled && !p.archived).map(p => p.id)
    : node.projects
export const validID = (id: string) =>
  typeof id === "string" &&
  /^[a-z][a-z0-9-]{0,47}$/.test(id) &&
  !/^(con|prn|aux|nul|com[0-9]|lpt[0-9])$/.test(id)
export const validPath = (name: string) =>
  /^registry\/(projects|nodes)\/[a-z][a-z0-9-]{0,47}\.yaml$/.test(name)
export function read(text: string): Config {
  if (typeof text !== "string" || new TextEncoder().encode(text).length > 65536)
    throw Error("单份配置限 64 KiB")
  const x = parse(text, { maxAliasCount: 0, uniqueKeys: true })
  if (!x || !validID(x.id))
    throw Error("ID 必须以小写字母开头，仅允许小写字母、数字和短横线")
  return x
}
export const serialize = (x: Config) =>
  stringify(x, {
    sortMapEntries: true,
    lineWidth: 0,
    aliasDuplicateObjects: false,
  })
function safe(s: string) {
  return (
    s.normalize() === s &&
    !/[\\:%?#*<>|"'\x00-\x1f]/.test(s) &&
    s
      .split("/")
      .every(
        (t) =>
          t &&
          !/^\.|\.$|^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)/i.test(t) &&
          t.trim() === t,
      )
  )
}
function publicAddress(host: string) {
  if (host.includes(":")) {
    return /^[23][0-9a-f]{3}:/.test(host) && !/^(2001:(db8|0):|2001::|2002:|3fff:)/.test(host)
  }
  const [a,b,c]=host.split(".").map(Number)
  return a>0 && a<224 && a!==10 && a!==127 && !(a===169 && b===254) &&
    !(a===100 && b>=64 && b<128) && !(a===172 && b>=16 && b<32) &&
    !(a===192 && (b===168 || b===0 && (c===0 || c===2))) &&
    !(a===198 && (b===18 || b===19 || b===51 && c===100)) && !(a===203 && b===0 && c===113)
}
export function validate(
  kind: Kind,
  x: Config,
  hosts: string[],
  local = false,
) {
  const fn: any = kind === "projects" ? schemas.project : schemas.node
  if (!fn(x)) {
    const e = fn.errors[0]
    throw Error(
      "配置字段无效 " +
        e.instancePath +
        " " +
        (e.params.additionalProperty || e.params.missingProperty || e.keyword),
    )
  }
  if (!validID(x.id) || (x.enabled && x.archived))
    throw Error("ID 或归档状态无效")
  const source = x.source
  const urls: [string,string][] = kind==="nodes" ? Object.entries(x.endpoints)
    : source.url ? [["source",source.url]] : []
  for (const [family,raw] of urls) {
    let u: URL
    try {
      u = new URL(raw)
    } catch {
      throw Error("地址无效")
    }
    const is6 = u.hostname.startsWith("[")
    const address = is6 ? u.hostname.slice(1,-1) : u.hostname
    const ip = is6 || /^\d+\.\d+\.\d+\.\d+$/.test(address)
    if (ip && !(local && address==="127.0.0.1" && u.protocol==="http:")) {
      if(kind!=="nodes" || x.type!=="agent" || family!==(is6?"ipv6":"ipv4") ||
        !hosts.includes(address) || !publicAddress(address) || u.port==="0" ||
        !/^https?:\/\/(?:\[[a-fA-F0-9:]+\]|\d+\.\d+\.\d+\.\d+)(?::\d+)?\/?$/.test(raw))
        throw Error("请使用已批准的公网 IP，分别填写 IPv4 和 IPv6 入口")
      continue
    }
    if (
      !hosts.includes(u.hostname) ||
      raw.includes("\\") ||
      u.username ||
      u.password ||
      u.search ||
      u.hash ||
      (!(local && u.hostname === "127.0.0.1" && u.protocol === "http:") &&
        (u.protocol !== "https:" ||
          u.port ||
          !u.hostname.includes(".") ||
          /^\d+\.\d+\.\d+\.\d+$/.test(u.hostname) ||
          u.hostname.endsWith(".local")))
    )
      throw Error("请使用已批准的 HTTPS 地址")
  }
  if (kind === "nodes") return
  if (
    (source.repo && !safe(source.repo)) ||
    (source.path && !safe(source.path)) ||
    (source.tag && !/^[A-Za-z0-9][A-Za-z0-9._+-]{0,95}$/.test(source.tag))
  )
    throw Error("来源路径或标签不合法")
  if (
    (source.type === "manifest" || source.adapter) &&
    (!/^[a-zA-Z0-9+/]{43}=$/.test(source.public_key) ||
      (source.adapter && source.type !== "github-release"))
  )
    throw Error("检查适配器及上游公钥")
  for (const rule of x.rules || []) {
    if (
      (rule.to && !safe(rule.to.replace(/\/$/, ""))) ||
      [rule.match, rule.member || ""].some(
        (v) => v.includes("..") || /[\\:]/.test(v),
      )
    )
      throw Error("筛选或映射路径不安全")
  }
}
export function canonical(
  files: Files,
  changes: Files,
  hosts: string[],
  local = false,
) {
  const out: Files = {}
  for (const [name, raw] of Object.entries({ ...files, ...changes })) {
    if (!validPath(name)) throw Error("配置路径不允许")
    const x = read(raw),
      kind = name.split("/")[1] as Kind
    if (name !== "registry/" + kind + "/" + x.id + ".yaml")
      throw Error("文件名与 ID 不一致")
    validate(kind, x, hosts, local)
    if (kind === "nodes")
      for (const id of Object.keys(x.v2_groups || {})) {
        const project = "registry/projects/" + id + ".yaml"
        if ((!allProjects(x) && !x.projects.includes(id)) ||
            (!Object.hasOwn(files, project) && !Object.hasOwn(changes, project)))
          throw Error("v2 资源组未绑定项目 " + id)
      }
    if (kind === "nodes" && !allProjects(x))
      for (const id of x.projects)
        if (
          !Object.hasOwn(changes, "registry/projects/" + id + ".yaml") &&
          !Object.hasOwn(files, "registry/projects/" + id + ".yaml")
        )
          throw Error("未登记的项目 " + id)
    if (Object.hasOwn(changes, name) && serialize(x) !== files[name])
      out[name] = serialize(x)
  }
  return out
}
