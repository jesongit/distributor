import { ref } from "vue"
import type { Config } from "./config"
export const base = (import.meta.env?.BASE_URL || "/").replace(/\/?$/, "/")
export async function digest(bytes: ArrayBuffer) {
  const data = await crypto.subtle.digest("SHA-256", bytes)
  return Array.from(new Uint8Array(data), n => n.toString(16).padStart(2, "0")).join("")
}
export async function metadata(path: string, protocol: 1 | 2 = 1, hash?: string) {
  const r = await fetch(base + "api/v" + protocol + "/" + path, { cache: "no-cache" })
  if (!r.ok) throw Object.assign(Error("目录暂不可读 · HTTP " + r.status), { status: r.status })
  const env = await r.json()
  const bytes = Uint8Array.from(atob(env.payload), (x) => x.charCodeAt(0))
  if (hash && await digest(bytes.buffer) !== hash) throw Error("清单校验失败")
  return JSON.parse(new TextDecoder().decode(bytes))
}
export function catalog() {
  const index = ref<Config>({ projects: [] }),
    nodes = ref<Config[]>([]),
    states = ref<Config>({}),
    loading = ref(false),
    error = ref(""),
    elapsed = ref<Record<string, number>>({}),
    testing = ref(false)
  let control = new AbortController()
  async function refresh() {
    loading.value = true
    error.value = ""
    try {
      const [p, n] = await Promise.all([metadata("projects.json"), metadata("nodes.json")])
      if (p.revision !== n.revision) throw Error("正在切换目录，请稍后刷新")
      index.value = p
      nodes.value = n.nodes
      states.value = {}
    } catch (e) {
      error.value = String(e)
    } finally {
      loading.value = false
    }
  }
  const result = (n: Config, u: string, id: string, ref?: Config) => {
    if (!n.enabled) return "已停用"
    if (!ref) return "待发布"
    const s = states.value[u]
    if (!s) return "未检测"
    if (s.error) return s.error
    if (s.id !== n.id) return "节点不符"
    const v = s.projects?.[id]
    if (!v) return "待同步"
    if (v.revision < ref.revision) return "版本落后"
    if (
      v.revision === ref.revision &&
      v.sha256 === ref.sha256 &&
      v.version === ref.version &&
      v.project === id &&
      v.path === ref.path
    )
      return "已就绪"
    return "版本不符"
  }
  async function probe(urls: string[], v2: Map<string, string> = new Map()) {
    if (testing.value) return
    const queue = [...new Set(urls)]
    testing.value = true
    control = new AbortController()
    await Promise.all(
      Array.from({ length: 3 }, async () => {
        while (queue.length && !control.signal.aborted) {
          const u = queue.pop()!, project = v2.get(u),
            url = project ? u : u.replace(/\/$/, "") + "/status.json"
          if (location.protocol === "https:" && url.startsWith("http:")) {
            states.value[u] = { error: "HTTPS 页面无法检测 HTTP 入口，请用 curl 验证" }
            continue
          }
          const signal = AbortSignal.any([control.signal, AbortSignal.timeout(5000)])
          const start = performance.now()
          delete elapsed.value[u]
          try {
            const r = await fetch(url, {
              signal,
              cache: "no-store",
              credentials: "omit",
              redirect: "error",
            })
            if (r.ok) {
              const doc = await r.json()
              states.value[u] = !project ? doc :
                doc.protocol === 2 && Array.isArray(doc.groups) && doc.groups.length > 0
                  ? { id: doc.node, projects: { [project]: doc } }
                  : { error: "v2 就绪记录无效" }
            } else states.value[u] = {
              error: r.status === 404 ? "缺少状态文件" : "HTTP " + r.status,
            }
            if (r.ok) elapsed.value[u] = Math.round(performance.now() - start)
          } catch {
            let msg = signal.aborted ? "超时" : "网络失败"
            if (!signal.aborted)
              try {
                await fetch(url, {
                  signal,
                  mode: "no-cors",
                  method: "HEAD",
                  credentials: "omit",
                  redirect: "error",
                })
                msg = "跨域受限或状态无效"
              } catch {}
            states.value[u] = { error: control.signal.aborted ? "已取消" : msg }
          }
        }
      }),
    )
    testing.value = false
  }
  return {
    index,
    nodes,
    states,
    elapsed,
    error,
    loading,
    refresh,
    probe,
    testing,
    result,
    cancel: () => control.abort(),
  }
}
export const date = (time?: string) =>
  time ? new Date(time).toLocaleString("zh-CN", { hour12: false }) : "—"
export const size = (n: number) =>
  n < 1024
    ? n + " B"
    : n < 1048576
      ? (n / 1024).toFixed(1) + " KB"
      : (n / 1048576).toFixed(1) + " MB"
export const short = (s?: string) => (s ? s.slice(0, 10) : "—")
export const endpoint = (n: Config) => Object.entries(n.endpoints) as [string, string][]
export const route = (path: string) => path.split("/").map(encodeURIComponent).join("/")
export const labels: Record<string, string> = {
  ipv4: "IPv4",
  ipv6: "IPv6",
  dual: "双栈",
  agent: "Agent",
  http: "HTTP",
  s3: "S3 / R2",
  "github-release": "GitHub Release",
  manifest: "签名清单",
  queued: "排队中",
  in_progress: "执行中",
  success: "成功",
  failure: "失败",
  cancelled: "已取消",
  merged: "已合并",
  open: "待合并",
  closed: "已关闭",
}

// A ZIP member does not share the size or digest of its source archive.
export function releaseAsset(file: Config): string | undefined {
  if (file.archive || !Array.isArray(file.sources)) return
  return file.sources.find((value: unknown) => {
    if (
      typeof value !== "string" ||
      !/^https:\/\/github\.com\/[a-zA-Z0-9-]+\/[\w.-]+\/releases\/download\/[^/?#\\\s]+\/[^/?#\\\s]+$/.test(
        value,
      )
    )
      return false
    try {
      return value
        .split("/")
        .slice(3)
        .every((part) => {
          const decoded = decodeURIComponent(part)
          return decoded !== "." && decoded !== ".." && !/[\\/\x00-\x1f]/.test(decoded)
        })
    } catch {
      return false
    }
  })
}
