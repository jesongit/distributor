import { canonical, validID, validPath, read, serialize, type Files, type Config } from "./config"
import { createTwoFilesPatch } from "diff"
import { ApiError, actor, authorizedSignal, requests, repository } from "./pages-session"

const hosts: string[] = (import.meta.env?.PUBLIC_DIST_HOSTS || "").split(",").filter(Boolean)
type Snapshot = { base: string; files: Files; blobs: Files }
let activeSession: AbortSignal | undefined
let current: Snapshot | undefined
let history: Config[] = []
type Client = ReturnType<typeof requests>
function sha(value: string) {
  if (!/^[0-9a-f]{40}$/.test(value)) throw Error("GitHub 版本号无效")
  return value
}
function conflict(): never {
  throw new ApiError("main 已更新，请保留草稿，重新加载后检查差异", 409)
}
async function snapshot(get: Client, commit: Config, cached?: Snapshot): Promise<Snapshot> {
  const base = sha(commit.sha)
  if (cached?.base === base) return cached
  const result = await get("/git/trees/" + sha(commit.commit.tree.sha) + "?recursive=1")
  if (result.truncated) throw Error("仓库文件列表不完整")
  const files: Files = {},
    blobs: Files = {}
  for (const entry of result.tree) {
    if (!validPath(entry.path)) continue
    if (entry.mode !== "100644" || entry.type !== "blob" || entry.size > 65536)
      throw Error("配置类型或大小无效")
    const id = (blobs[entry.path] = sha(entry.sha))
    if (cached && cached.blobs[entry.path] === id) {
      files[entry.path] = cached.files[entry.path]
      continue
    }
    const blob = await get("/git/blobs/" + id)
    if (blob.encoding !== "base64" || blob.sha !== id) throw Error("GitHub 返回的文件无效")
    files[entry.path] = new TextDecoder("utf-8", { fatal: true }).decode(
      Uint8Array.from(atob(blob.content), (c) => c.charCodeAt(0)),
    )
  }
  return { base, files, blobs }
}
async function state() {
  const get = requests()
  const signal = authorizedSignal()
  const cached = current
  let warning = ""
  const [head, jobs, log] = await Promise.allSettled([
    get("/commits/main").then((commit) => snapshot(get, commit, cached)),
    get("/actions/workflows/publish.yml/runs?branch=main&per_page=20"),
    get("/commits?sha=main&path=registry&per_page=30"),
  ])
  signal.throwIfAborted()
  if (head.status === "rejected") {
    if (!cached) throw head.reason
    warning = "GitHub 暂不可用，正在显示缓存的配置。保存前会再次核对 main。"
    current = cached
  } else current = head.value
  if (!warning && (log.status === "rejected" || jobs.status === "rejected"))
    warning = "部分 GitHub 记录暂时无法读取，请稍后刷新。"
  history =
    log.status === "fulfilled"
      ? log.value.map((c: Config) => ({
          sha: sha(c.sha),
          title: c.commit.message.split("\n")[0],
          time: c.commit.committer.date,
          url: "https://github.com/" + repository + "/commit/" + c.sha,
          canRestore: c.parents.length === 1,
        }))
      : []
  const runs =
    jobs.status === "fulfilled"
      ? jobs.value.workflow_runs.map((r: Config) => ({
          title: r.display_title,
          status: r.conclusion || r.status,
          sha: r.head_sha,
          time: r.created_at,
          url: r.html_url,
        }))
      : []
  return {
    ...current,
    repo: repository,
    actor: actor.value,
    hosts,
    direct: true,
    local: false,
    history,
    runs,
    warning,
    now: new Date().toISOString(),
  }
}
function preview(data: Config) {
  if (!current || current.base !== data.base) conflict()
  const input = data.changes
  if (
    !input ||
    typeof input !== "object" ||
    Array.isArray(input) ||
    Object.keys(input).length > 20 ||
    new TextEncoder().encode(JSON.stringify(input)).length > 196608
  )
    throw Error("配置变更过大或格式错误")
  const changes = canonical(current.files, input, hosts)
  if (!Object.keys(changes).length) throw Error("配置没有变化")
  if (/github_pat_|gh[pousr]_[a-zA-Z0-9]{20,}/.test(JSON.stringify(changes)))
    throw Error("配置疑似包含令牌，请移除后重试")
  const diff = Object.entries(changes)
    .map(([path, text]) => createTwoFilesPatch(path, path, current!.files[path] || "", text))
    .join("\n")
  return { changes, diff, base: data.base }
}
async function save(data: Config) {
  const { changes, base } = preview(data)

  const send = requests()
  const head = await send("/commits/main")
  if (sha(head.sha) !== base) conflict()
  const tree = Object.entries(changes).map(([path, content]) => ({
    path,
    mode: "100644",
    type: "blob",
    content,
  }))
  const result = await send("/git/trees", "POST", {
    base_tree: sha(head.commit.tree.sha),
    tree,
  })
  const commit = await send("/git/commits", "POST", {
    message: "更新分发配置 · " + tree.map((t) => t.path.slice(9, -5)).join(", "),
    tree: sha(result.sha),
    parents: [base],
  })
  const id = sha(commit.sha)
  await send("/git/refs/heads/main", "PATCH", { sha: id, force: false })
  return { sha: id }
}
async function restore(data: Config) {
  if (!current || current.base !== data.base) conflict()
  const now = current
  if (!history.some((item) => item.sha === data.sha && item.canRestore))
    throw Error("无法恢复此提交")
  const get = requests()
  const commit = await get("/commits/" + sha(data.sha))
  if (commit.parents.length !== 1 || commit.files.length >= 300)
    throw Error("此变更需要在 GitHub 手动处理")
  const changes: Files = {}
  const paths = commit.files.filter(
    (f: Config) => validPath(f.filename) || validPath(f.previous_filename),
  )
  for (const f of paths) {
    if (
      !["modified", "added"].includes(f.status) ||
      !validPath(f.filename) ||
      now.blobs[f.filename] !== f.sha
    )
      throw Error("文件已被后续修改或涉及删除、重命名，请在 GitHub 核对")
  }
  const before = await snapshot(get, await get("/commits/" + sha(commit.parents[0].sha)), now)
  for (const f of paths) {
    const name = f.filename
    changes[name] =
      f.status === "added"
        ? serialize({ ...read(now.files[name]), enabled: false })
        : before.files[name]
  }
  return preview({ base: now.base, changes })
}
export async function operation(action: string, data: Config = {}) {
  const signal = authorizedSignal()
  if (signal !== activeSession) {
    activeSession = signal
    signal.addEventListener(
      "abort",
      () => {
        current = undefined
        history = []
        activeSession = undefined
      },
      { once: true },
    )
  }
  switch (action) {
    case "state":
      return state()
    case "preview":
      return preview(data)
    case "save":
      return save(data)
    case "restore":
      return restore(data)
    case "dispatch": {
      const { project, action } = data
      if (
        !current ||
        !validID(project) ||
        !read(current.files["registry/projects/" + project + ".yaml"]).enabled ||
        !["check", "dry-run", "sync", "republish", "publish-v1"].includes(action)
      )
        throw Error("请检查项目和任务类型")

      const id = crypto.randomUUID()
      await requests()("/actions/workflows/publish.yml/dispatches", "POST", {
        ref: "main",
        inputs: { project, action, request_id: id },
      })
      return { id }
    }
    default:
      throw Error("不支持该操作")
  }
}
