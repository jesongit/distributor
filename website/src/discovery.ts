interface Source {
  id: string
  type: string
  name: string
  enabled: boolean
  priority: number
  endpoints: Record<string, string>
}

export interface Group {
  name: string
  entries: { family: string; root: string }[]
}

function bytes(text: string) {
  return Uint8Array.from(atob(text), (c) => c.charCodeAt(0))
}
async function hash(raw: Uint8Array<ArrayBuffer>) {
  const data = await crypto.subtle.digest("SHA-256", raw)
  return Array.from(new Uint8Array(data), (b) => b.toString(16).padStart(2, "0")).join("")
}

interface Envelope {
  key_id: string
  payload: string
  signature: string
}
async function verified(env: Envelope, keys: string[]) {
  for (const value of keys) {
    const raw = bytes(value)
    if ((await hash(raw)).slice(0, 16) !== env.key_id) continue
    const key = await crypto.subtle.importKey("raw", raw, "Ed25519", false, ["verify"])
    const payload = bytes(env.payload)
    if (await crypto.subtle.verify("Ed25519", key, bytes(env.signature), payload)) {
      return {
        data: JSON.parse(new TextDecoder("utf8", { fatal: true }).decode(payload)),
        digest: await hash(payload),
      }
    }
  }
  throw Error("目录签名无效")
}

export async function directory(projects: Envelope, nodes: Envelope, keys: string[], site: string) {
  const [index, list] = await Promise.all([verified(projects, keys), verified(nodes, keys)])
  const { revision, nodes_sha256 } = index.data
  if (
    !Number.isSafeInteger(revision) ||
    revision < 1 ||
    list.data.revision !== revision ||
    list.data.family !== "all" ||
    nodes_sha256 !== list.digest ||
    !Array.isArray(list.data.nodes)
  )
    throw Error("目录修订或摘要不匹配")

  const groups: Group[] = []
  const seen = new Set<string>()
  const address = (group: Group, family: string, value: string) => {
    if (!value) return
    try {
      const u = new URL(value)
      if (u.protocol !== "https:" || u.username || u.password || u.search || u.hash) return
      const root = u.href.replace(/\/+$/, "")
      if (seen.has(root)) return
      seen.add(root)
      group.entries.push({ family, root })
    } catch {
      return
    }
  }
  const home: Group = { name: "官网", entries: [] }
  address(home, "目录", site)
  if (home.entries.length) groups.push(home)
  const sources: Source[] = list.data.nodes
  for (const node of sources.filter((n) => n.enabled).sort((a, b) => a.priority - b.priority)) {
    const group: Group = {
      name: node.type === "github" ? "GitHub" : node.name || node.id,
      entries: [],
    }
    const ep = node.endpoints
    if (node.type === "github") address(group, "Raw", ep.raw)
    else if (node.type === "agent" || node.type === "s3") {
      address(group, "双栈", ep.dual)
      address(group, "IPv4", ep.ipv4)
      address(group, "IPv6", ep.ipv6)
    }
    if (group.entries.length) groups.push(group)
  }
  return { revision, groups, digest: index.digest }
}
