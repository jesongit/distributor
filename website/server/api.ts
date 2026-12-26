import { jwtVerify, createRemoteJWKSet, type JWTVerifyGetKey } from "jose"
import { canonical, validID, validPath, read, type Files } from "../src/config"
import { createTwoFilesPatch } from "diff"
export type Env = Record<string, string>
export class Failure extends Error {
  constructor(
    public code: number,
    message: string,
  ) {
    super(message)
  }
}
export const fail = (code: number, msg: string): never => {
  throw new Failure(code, msg)
}
export type Snapshot = { base: string; files: Files }
export type PR = {
  number: number
  head: string
  base: string
  state: string
  actor: string
  time: string
  url: string
  branch: string
  check?: string
}
export type Details = PR & {
  diff: string
  approved: boolean
  passed: boolean
  verified: boolean
  changed: string[]
}
export interface Repo {
  snapshot(ref?: string): Promise<Snapshot>
  overview(): Promise<{ prs: PR[]; runs: any[]; permissions: any }>
  create(s: Snapshot, changes: Files, actor: string): Promise<PR>
  details(number: number): Promise<Details>
  merge(pr: Details, actor: string): Promise<void>
  dispatch(project: string, action: string, id: string): Promise<void>
}
const rates = new Map<string, { at: number; n: number }>()
export async function identity(req: Request, env: Env, key?: JWTVerifyGetKey) {
  const token = req.headers.get("cf-access-jwt-assertion")
  if (
    !env.ISSUER ||
    !env.AUDIENCE ||
    !env.ADMINS ||
    !token ||
    !/^https:\/\/[\w-]+\.cloudflareaccess\.com$/.test(env.ISSUER)
  )
    return fail(401, "请通过 Access 登录")
  try {
    const result = await jwtVerify(
      token,
      key || createRemoteJWKSet(new URL(env.ISSUER + "/cdn-cgi/access/certs")),
      {
        issuer: env.ISSUER,
        audience: env.AUDIENCE,
        algorithms: ["RS256"],
        requiredClaims: ["exp", "email", "iat"],
      },
    )
    const actor = String(result.payload.email).toLowerCase()
    if (!env.ADMINS.toLowerCase().split(",").includes(actor))
      return fail(403, "不在管理员名单")
    return actor
  } catch (e) {
    if (e instanceof Failure) throw e
    return fail(401, "登录凭据无效或已过期")
  }
}
async function body(req: Request) {
  if (
    !req.body ||
    req.headers.get("content-type")?.split(";")[0] !== "application/json"
  )
    return fail(415, "仅接受 JSON")
  const reader = req.body.getReader(),
    decoder = new TextDecoder()
  let size = 0,
    text = ""
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    size += value.length
    if (size > 196608) return fail(413, "请求过大")
    text += decoder.decode(value, { stream: true })
  }
  try {
    return JSON.parse(text + decoder.decode())
  } catch {
    return fail(400, "JSON 无效")
  }
}
export async function api(
  req: Request,
  env: Env,
  repo: Repo,
  localKey?: JWTVerifyGetKey,
) {
  const respond = (v: unknown, status = 200) =>
    Response.json(v, {
      status,
      headers: {
        "cache-control": "no-store",
        "X-Content-Type-Options": "nosniff",
      },
    })
  try {
    const u = new URL(req.url),
      local = !!localKey
    if (
      !env.HOST ||
      u.host !== env.HOST ||
      (local
        ? u.hostname !== "127.0.0.1"
        : u.protocol !== "https:" ||
          !env.GH_TOKEN ||
          !env.REPO ||
          env.HOST.endsWith(".pages.dev"))
    )
      return fail(403, "管理域名或环境不允许")
    const actor = await identity(req, env, localKey)
    const row = rates.get(actor)
    if (!row || Date.now() - row.at >= 60000)
      rates.set(actor, { at: Date.now(), n: 1 })
    else if (++row.n > 90) return fail(429, "操作频繁，请稍后重试")
    const endpoint = u.pathname.replace(/^\/api\/admin\//, "")
    if (req.method === "GET" && endpoint === "state") {
      const [s, data] = await Promise.all([repo.snapshot(), repo.overview()])
      return respond({
        ...s,
        ...data,
        actor,
        hosts: env.HOSTS?.split(",") || [],
        canMerge: env.MERGERS?.split(",").includes(actor),
        repo: env.REPO,
        configured: { Access: true, GitHub: !!env.GH_TOKEN || local },
        now: new Date().toISOString(),
        local,
      })
    }
    if (req.method !== "POST") return fail(405, "方法不允许")
    if (
      req.headers.get("origin") !== u.origin ||
      req.headers.get("x-distributor") !== "1"
    )
      return fail(403, "同源检查失败")
    const data = await body(req)
    if (!data || typeof data !== "object") return fail(400, "需要对象")
    if (["detail", "merge", "restore"].includes(endpoint)) {
      if (!Number.isSafeInteger(data.number) || data.number < 1)
        return fail(400, "PR 编号不合法")
      const pr = await repo.details(data.number)
      if (endpoint === "detail") return respond(pr)
      if (
        !pr.verified ||
        pr.changed.length === 0 ||
        pr.changed.some((v) => !validPath(v))
      )
        return fail(403, "变更来源或文件范围不受信任")
      if (endpoint === "restore") {
        if (pr.state !== "merged") return fail(409, "仅允许恢复已合并的版本")
        const old = await repo.snapshot(pr.base)
        const now = await repo.snapshot()
        const files: Files = {}
        for (const k of pr.changed)
          if (old.files[k]) files[k] = old.files[k]
          else {
            if (now.files[k]) {
              const x = read(now.files[k])
              x.enabled = false
              files[k] = JSON.stringify(x)
            }
          }
        return respond({ files })
      }
      if (!env.MERGERS?.split(",").includes(actor))
        return fail(403, "没有合并权限，请在 GitHub 请求审查")
      if (
        pr.head !== data.head ||
        pr.state !== "open" ||
        (await repo.snapshot()).base !== pr.base
      )
        return fail(409, "PR 或 main 已变更，请重新比较")
      if (!pr.passed || !pr.approved)
        return fail(422, "需独立审查及全部检查通过")
      await repo.merge(pr, actor)
      return respond({ merged: true })
    }
    if (!["preview", "create", "dispatch"].includes(endpoint))
      return fail(404, "操作不允许")
    const s = await repo.snapshot()
    if (endpoint === "dispatch") {
      if (
        !validID(data.project) ||
        !["check", "dry-run", "sync", "republish", "publish-v1"].includes(data.action) ||
        !s.files["registry/projects/" + data.project + ".yaml"] ||
        !read(s.files["registry/projects/" + data.project + ".yaml"]).enabled
      )
        return fail(400, "请先选择启用的已登记项目")
      const id = crypto.randomUUID()
      await repo.dispatch(data.project, data.action, id)
      return respond({ id }, 202)
    }
    if (s.base !== data.base) return fail(409, "main 已更新，请重新加载并比较")
    if (
      !data.changes ||
      typeof data.changes !== "object" ||
      Object.keys(data.changes).length > 20
    )
      return fail(400, "变更范围无效")
    let changes: Files
    try {
      changes = canonical(
        s.files,
        data.changes,
        env.HOSTS?.split(",") || [],
        local,
      )
    } catch (e) {
      return fail(
        422,
        e instanceof Error && !/line |column/.test(e.message)
          ? e.message.slice(0, 160)
          : "YAML 格式错误",
      )
    }
    if (!Object.keys(changes).length) return fail(422, "没有配置差异")
    const diff = Object.keys(changes)
      .sort()
      .map((k) => createTwoFilesPatch(k, k, s.files[k] || "", changes[k]))
      .join("\n")
    if (endpoint === "preview") return respond({ changes, diff })
    if (data.diff !== diff) return fail(409, "预览已失效，请重新比较")
    return respond(await repo.create(s, changes, actor), 201)
  } catch (e) {
    return e instanceof Failure
      ? respond({ error: e.message }, e.code)
      : respond({ error: "仓库操作失败，请检查连接、权限和配置" }, 502)
  }
}
