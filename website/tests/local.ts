import { generateKeyPairSync, createHash, randomUUID } from "node:crypto"
import { spawn, execFile, execFileSync } from "node:child_process"
import {
  readFileSync,
  mkdirSync,
  writeFileSync,
  mkdtempSync,
  rmSync,
  existsSync,
} from "node:fs"
import { resolve, join, extname, sep } from "node:path"
import { createServer } from "node:http"
import { promisify } from "node:util"
import { SignJWT, generateKeyPair, type JWTVerifyGetKey } from "jose"
import {
  api,
  fail,
  type Env,
  type PR,
  type Details,
  type Repo,
  type Snapshot,
} from "../server/api"
import { serialize, validPath, type Files } from "../src/config"
import { setTimeout as delay } from "node:timers/promises"
const run = promisify(execFile)
export const actor = "maintainer@example.com"
export const environment = (port: number): Env => ({
  HOST: "127.0.0.1:" + port,
  HOSTS: "127.0.0.1,example.com",
  ADMINS: actor,
  MERGERS: actor,
  ISSUER: "https://example.cloudflareaccess.com",
  AUDIENCE: "sandbox",
  REPO: "local/distributor",
})
export async function tokens(env: Env) {
  const pair = await generateKeyPair("RS256")
  const key: JWTVerifyGetKey = async () => pair.publicKey
  const token = (
    email = actor,
    aud = env.AUDIENCE,
    exp: number | string = "1h",
  ) =>
    new SignJWT({ email })
      .setProtectedHeader({ alg: "RS256" })
      .setIssuer(env.ISSUER)
      .setAudience(aud)
      .setIssuedAt()
      .setExpirationTime(exp)
      .sign(pair.privateKey)
  return { key, token }
}
const out = resolve("../out")
export const binary = resolve(
  out,
  process.platform === "win32" ? "distributor.exe" : "distributor",
)
export function build() {
  mkdirSync(out, { recursive: true })
  execFileSync("go", ["build", "-o", binary, "./cmd/distributor"], {
    cwd: resolve(".."),
  })
}
export class Local implements Repo {
  root: string
  prs: Details[] = []
  runs: any[] = []
  disabled = false
  env: NodeJS.ProcessEnv
  pub: string
  snapshotPath: string
  hash: string
  asset = readFileSync(
    resolve("../tests/fixtures/distributor-demo/upstream/r2/catalog.json"),
  )
  git = (...args: string[]) =>
    execFileSync("git", args, {
      cwd: this.root,
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    }).trim()
  constructor(
    public url: string,
    public edge: string,
  ) {
    mkdirSync(out, { recursive: true })
    this.root = mkdtempSync(join(out, "sandbox-"))
    this.snapshotPath = join(this.root, "static/api/v1")
    this.hash = createHash("sha256").update(this.asset).digest("hex")
    const k = generateKeyPairSync("ed25519").privateKey.export({
      format: "jwk",
    })
    this.pub = Buffer.from(k.x!, "base64url").toString("base64")
    this.env = {
      ...process.env,
      DIST_SIGN_SEED: Buffer.from(k.d!, "base64url").toString("base64"),
      DIST_PUBLIC_KEYS: this.pub,
      DIST_HOSTS: "127.0.0.1,example.com",
    }
    for (const kind of ["nodes", "projects"]) {
      const name = join(this.root, "registry", kind)
      mkdirSync(name, { recursive: true })
      writeFileSync(join(name, ".gitkeep"), "")
    }
    this.git("init", "-b", "main")
    this.git("config", "user.name", "Distributor Test")
    this.git("config", "user.email", actor)
    this.git("config", "core.autocrlf", "false")
    this.git("config", "commit.gpgSign", "false")
    this.write({
      "registry/nodes/edge.yaml": serialize({
        id: "edge",
        type: "agent",
        name: "本地 Agent",
        enabled: true,
        projects: [],
        priority: 1,
        endpoints: { ipv4: edge },
      }),
    })
    this.git("add", "registry")
    this.git("commit", "-m", "seed")
    writeFileSync(
      join(this.root, "agent.yaml"),
      JSON.stringify({
        id: "edge",
        roots: [url],
        hosts: ["127.0.0.1"],
        keys: [this.pub],
        test_loopback: true,
        data: join(this.root, "data"),
        interval_seconds: 10,
        concurrency: 4,
        projects: ["demo", "guide"],
        cors: url,
        listen4: new URL(edge).host,
      }),
    )
  }
  write(files: Files) {
    for (const [name, raw] of Object.entries(files)) {
      if (!validPath(name)) return fail(403, "路径被拒绝")
      writeFileSync(join(this.root, name), raw)
    }
  }
  async snapshot(ref = "main") {
    const base = this.git("rev-parse", ref),
      files: Files = {}
    for (const name of this.git(
      "ls-tree",
      "--name-only",
      "-r",
      base,
      "registry",
    )
      .split("\n")
      .filter(validPath))
      files[name] = this.git("show", base + ":" + name) + "\n"
    return { base, files }
  }
  async overview() {
    return {
      prs: this.prs,
      runs: this.runs,
      permissions: { push: true, pull: true },
    }
  }
  async create(s: Snapshot, changes: Files, actor: string) {
    const branch =
      "distributor/" +
      createHash("sha256")
        .update(s.base + JSON.stringify(changes))
        .digest("hex")
        .slice(0, 12)
    const old = this.prs.find((x) => x.branch === branch)
    if (old) return old
    if (this.git("rev-parse", "main") !== s.base)
      return fail(409, "main 已变化")
    this.git("switch", "-c", branch)
    try {
      this.write(changes)
      this.git("add", "registry")
      this.git("commit", "-m", "配置 · " + actor)
      let passed = true
      try {
        execFileSync(binary, ["validate", "--test-loopback"], {
          cwd: this.root,
          env: this.env,
          stdio: "pipe",
        })
      } catch {
        passed = false
      }
      const head = this.git("rev-parse", "HEAD")
      const pr: Details = {
        base: s.base,
        branch,
        number: this.prs.length + 1,
        state: "open",
        actor,
        time: new Date().toISOString(),
        url: "",
        head,
        approved: passed,
        passed,
        verified: true,
        changed: Object.keys(changes),
        diff: this.git("diff", s.base, head),
      }
      this.prs.unshift(pr)
      return pr
    } finally {
      this.git("switch", "main")
    }
  }
  async details(n: number) {
    const pr = this.prs.find((p) => p.number === n)
    if (!pr) return fail(404, "不存在")
    return { ...pr, head: this.git("rev-parse", pr.branch) }
  }
  async merge(pr: Details) {
    if (this.git("rev-parse", pr.branch) !== pr.head)
      return fail(409, "分支已变化")
    this.git("merge", "--ff-only", pr.head)
    this.prs.find((p) => p.number === pr.number)!.state = "merged"
  }
  publish(args: string[] = []) {
    return run(
      binary,
      [
        "publish",
        "--init",
        "--out",
        this.snapshotPath,
        "--test-loopback",
        ...args,
      ],
      { cwd: this.root, env: this.env, timeout: 25000 },
    )
  }
  async dispatch(project: string, action: string, id: string) {
    const row: any = {
      title: project + " · " + action + " · " + id,
      status: "in_progress",
      sha: this.git("rev-parse", "main"),
      id,
      time: new Date().toISOString(),
    }
    if (this.runs.some((r) => r.status === "in_progress"))
      return fail(409, "已有任务运行中")
    this.runs.unshift(row)
    const task =
      action === "check" || action === "dry-run" || action === "publish-v1"
        ? this.publish([
            "--project",
            project,
            ...(action === "publish-v1" ? ["--protocol", "v1"] : []),
            ...(action === "dry-run" ? ["--dry-run"] : []),
          ])
        : run(binary, ["verify-dist", "--out", this.snapshotPath], {
            env: this.env,
          })
    void task.then(
      () => {
        row.status = "success"
      },
      () => {
        row.status = "failure"
        row.error = "发布校验失败，检查来源和摘要"
      },
    )
  }
  dispose() {
    rmSync(this.root, { recursive: true, force: true, maxRetries: 3 })
  }
}
export async function local(port = 18770, seed = true) {
  build()
  const env = environment(port),
    url = "http://" + env.HOST,
    edge = "http://127.0.0.1:" + (port + 1),
    repo = new Local(url, edge)
  const { key, token } = await tokens(env),
    session = randomUUID()
  let jwt = ""
  const site = resolve("dist")
  const server = createServer(async (req, res) => {
    try {
      if (req.headers.host !== env.HOST) {
        res.writeHead(403).end()
        return
      }
      const u = new URL(req.url!, url),
        path = decodeURIComponent(u.pathname)
      if (path === "/login") {
        if (req.method === "POST" && req.headers.origin === url) {
          jwt = await token()
          res
            .writeHead(303, {
              "Set-Cookie":
                "demo=" + session + "; HttpOnly; SameSite=Strict; Path=/",
              Location: "/admin/",
            })
            .end()
          return
        }
        res.setHeader("Content-Type", "text/html; charset=utf-8")
        res.end(
          '<main style="margin:15vh auto;max-width:540px;font:16px/2 sans-serif"><h1>Distributor · 本地验收</h1><p>仅回环开放，使用临时 Git 仓库和模拟身份。</p><form method="post"><button style="padding:12px 20px">以测试管理员登录</button></form></main>',
        )
        return
      }
      if (path.startsWith("/api/admin/")) {
        if (repo.disabled) {
          res.writeHead(503).end()
          return
        }
        const pieces = []
        for await (const chunk of req) pieces.push(chunk)
        const headers = new Headers()
        for (const k of ["content-type", "origin", "x-distributor"])
          if (req.headers[k]) headers.set(k, String(req.headers[k]))
        if (req.headers.cookie?.split("; ").includes("demo=" + session))
          headers.set("cf-access-jwt-assertion", jwt)
        const response = await api(
          new Request(u, {
            headers,
            method: req.method,
            body: pieces.length ? Buffer.concat(pieces) : undefined,
          }),
          env,
          repo,
          key,
        )
        res.writeHead(response.status, Object.fromEntries(response.headers))
        res.end(Buffer.from(await response.arrayBuffer()))
        return
      }
      if (path === "/fixture/catalog.json") {
        res.end(repo.asset)
        return
      }
      const root = path.startsWith("/api/v1/") || path.startsWith("/api/v2/")
        ? join(repo.root, "static")
        : site
      const file = resolve(
        root,
        "." + path + (path.endsWith("/") ? "index.html" : ""),
      )
      if (!file.startsWith(root + sep) || !existsSync(file)) {
        res.writeHead(404).end()
        return
      }
      const types: Record<string, string> = {
        ".html": "text/html; charset=utf-8",
        ".js": "text/javascript",
        ".css": "text/css",
        ".json": "application/json",
        ".svg": "image/svg+xml",
      }
      res.setHeader(
        "Content-Type",
        types[extname(file)] || "application/octet-stream",
      )
      res.end(readFileSync(file))
    } catch {
      res.writeHead(500).end()
    }
  })
  await new Promise<void>((yes, no) =>
    server.once("error", no).listen(port, "127.0.0.1", yes),
  )
  if (seed) {
    const s = await repo.snapshot()
    const node = JSON.parse(
      JSON.stringify({
        id: "edge",
        type: "agent",
        name: "本地 Agent",
        enabled: true,
        projects: ["demo"],
        priority: 1,
        endpoints: { ipv4: edge },
      }),
    )
    const pr = await repo.create(
      s,
      {
        "registry/projects/demo.yaml": serialize({
          id: "demo",
          name: "星图资源示例",
          enabled: true,
          source: {
            type: "http",
            url: url + "/fixture/catalog.json",
            version: "r2",
            sha256: repo.hash,
            path: "catalog.json",
          },
        }),
        "registry/nodes/edge.yaml": serialize(node),
      },
      actor,
    )
    if (!pr.passed) throw Error("演示配置验证失败")
    await repo.merge(pr)
  }
  await repo.publish()
  const agent = spawn(
    binary,
    ["agent", "--config", join(repo.root, "agent.yaml")],
    { stdio: "ignore" },
  )
  for (let i = 0; i < 50; i++) {
    if ((await fetch(edge + "/healthz").catch(() => null))?.ok) break
    await delay(100)
  }
  return {
    repo,
    url,
    edge,
    close: async () => {
      agent.kill()
      server.closeAllConnections()
      server.close()
      await delay(350)
      repo.dispose()
    },
  }
}
