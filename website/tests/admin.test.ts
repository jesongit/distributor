import test from "node:test"
import { GitHub } from "../server/github"
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { api } from "../server/api"
import { Local, actor, environment, tokens, build } from "./local"
import { allProjects, canonical, projectIDs, read, serialize } from "../src/config"
import * as schemas from "../src/validators.js"
test("Go 与 TS 共享注册表样例", () => {
  const cases = JSON.parse(readFileSync("../schemas/cases.json", "utf8"))
  for (const row of cases)
    assert.equal((schemas as any)[row.kind](row.value), row.ok)
})
test("全项目节点保留自动绑定，按当前启用状态计算范围", () => {
  const path = "registry/nodes/mirror.yaml"
  const node = {
    id: "mirror", name: "Mirror", enabled: true, type: "s3", priority: 1,
    endpoints: { dual: "https://example.com" }, target: "store", projects: ["*"],
  }
  const changes = canonical({}, { [path]: serialize(node) }, ["example.com"])
  const saved = read(changes[path])
  assert.ok(allProjects(saved))
  const projects = [{ id: "first", enabled: true }, { id: "off", enabled: false }]
  assert.deepEqual(projectIDs(saved, projects), ["first"])
  projects.push({ id: "added", enabled: true })
  assert.deepEqual(projectIDs(saved, projects), ["first", "added"])
  assert.deepEqual(projectIDs({projects: ["first"]}, projects), ["first"])
  assert.deepEqual(saved.projects, ["*"])
})
test("拒绝路径、配置注入、未授权地址与悬空引用", () => {
  const x = {
    id: "demo",
    name: "demo",
    enabled: true,
    source: { type: "github-release", repo: "example/demo" },
  }
  const path = "registry/projects/demo.yaml"
  const invalid: Record<string, string>[] = [
    { [path]: serialize({ ...x, script: "x" }) },
    { "../../config": serialize(x) },
    {
      [path]: serialize({
        ...x,
        source: { ...x.source, url: "https://127.0.0.1" },
      }),
    },
    {
      [path]: serialize({
        ...x,
        source: { ...x.source, url: "https://x.example.com" },
      }),
    },
    {
      "registry/nodes/e.yaml": serialize({
        id: "e",
        name: "node",
        enabled: true,
        type: "http",
        projects: ["fake"],
        endpoints: { dual: "https://example.com" },
        priority: 1,
      }),
    },
  ]
  for (const change of invalid)
    assert.throws(() => canonical({}, change, ["example.com", "127.0.0.1"]))
})
test("JWT、同源、Git 配置变更和权限冲突", async (t) => {
  build()
  const env = environment(18779),
    origin = "http://" + env.HOST
  const repo = new Local(origin, "http://127.0.0.1:18780")
  t.after(() => repo.dispose())
  const { key, token } = await tokens(env),
    jwt = await token()
  const send = (
    action: string,
    data?: unknown,
    identity = jwt,
    source = origin,
    host = origin,
  ) =>
    api(
      new Request(host + "/api/admin/" + action, {
        method: data ? "POST" : "GET",
        headers: {
          "cf-access-jwt-assertion": identity,
          "content-type": "application/json",
          origin: source,
          "x-distributor": "1",
        },
        body: data ? JSON.stringify(data) : undefined,
      }),
      env,
      repo,
      key,
    )
  for (const [cred, code] of [
    ["", 401],
    [jwt + "x", 401],
    [await token(actor, "other"), 401],
    [await token(actor, env.AUDIENCE, 10), 401],
    [await token("visitor@example.com"), 403],
  ] as const) {
    const r = await send("state", undefined, cred)
    assert.equal(r.status, code)
    assert.equal(r.headers.get("cache-control"), "no-store")
  }
  assert.equal(
    (await send("state", undefined, jwt, origin, "https://preview.pages.dev"))
      .status,
    403,
  )
  assert.equal(
    (await send("create", {}, jwt, "https://other.example.com")).status,
    403,
  )
  assert.equal(
    (await send("dispatch", { project: "../x", action: "sync" })).status,
    400,
  )
  assert.equal((await send("create", { x: "a".repeat(200000) })).status, 413)
  const { base } = await repo.snapshot()
  const changes = {
    "registry/projects/demo.yaml": serialize({
      id: "demo",
      enabled: true,
      name: "示例",
      source: { type: "github-release", repo: "example/demo" },
    }),
  }
  assert.equal((await send("preview", { base: "stale", changes })).status, 409)
  assert.equal(
    (await send("preview", { base, changes: { "workflow.yml": "x" } })).status,
    422,
  )
  const preview = await (await send("preview", { base, changes })).json()
  assert.ok(preview.diff)
  const commit = async () =>
    await (await send("create", { base, ...preview })).json()
  const pr = await commit()
  assert.ok(pr.head)
  assert.equal((await commit()).number, pr.number)
  const merge = () => send("merge", pr)
  repo.prs[0].verified = false
  assert.equal((await merge()).status, 403)
  repo.prs[0].verified = true
  repo.prs[0].approved = false
  assert.equal((await merge()).status, 422)
  repo.prs[0].approved = true
  repo.prs[0].passed = false
  assert.equal((await merge()).status, 422)
  repo.prs[0].passed = true
  env.MERGERS = ""
  assert.equal((await merge()).status, 403)
  env.MERGERS = actor
  assert.equal((await send("merge", { ...pr, head: "changed" })).status, 409)
  assert.equal((await merge()).status, 200)
  assert.equal((await send("create", { base, ...preview })).status, 409)
  assert.equal((await send("restore", pr)).status, 200)
  assert.equal(
    (await send("dispatch", { project: "demo", action: "check" })).status,
    202,
  )
  for (let i = 0; repo.runs[0].status === "in_progress" && i < 50; i++)
    await new Promise((y) => setTimeout(y, 100))
  assert.equal(repo.runs[0].status, "failure")
})
test("GitHub 适配器绑定 PR 树、独立审查与固定工作流", async () => {
  const env = { ...environment(18779), GH_TOKEN: crypto.randomUUID() }
  const hub = new GitHub(env)
  const base = "a".repeat(40),
    head = "b".repeat(40),
    tree = "c".repeat(40)
  const branch =
    "distributor/" + (await hub.proof(base + tree + actor)).slice(0, 32)
  const commit = {
    parents: [{ sha: base }],
    tree: { sha: tree },
    message: "配置变更 · " + actor,
  }
  const pr = {
    changed_files: 1,
    head: { sha: head, ref: branch, repo: { full_name: "local/distributor" } },
    base: { ref: "main", sha: base },
    state: "open",
    user: { login: "bot" },
  }
  const files = [{ filename: "registry/projects/demo.yaml", status: "added" }]
  const review = {
    commit_id: head,
    user: { login: "reviewer" },
    state: "APPROVED",
  }
  const check = {
    name: "validate",
    app: { slug: "github-actions" },
    conclusion: "success",
  }
  const stubs: Record<string, any> = {
    "/pulls/1": pr,
    ["/git/commits/" + head]: commit,
    "/pulls/1/files?per_page=100": files,
    "/pulls/1/reviews?per_page=100": [review],
    ["/commits/" + head + "/check-runs?per_page=100"]: {
      total_count: 1,
      check_runs: [check],
    },
  }
  hub.call = async (path, method, data) => {
    if (method === "POST") {
      assert.equal(path, "/actions/workflows/publish.yml/dispatches")
      assert.equal(data.ref, "main")
      return {}
    }
    if (method === "PUT") {
      assert.equal(data.sha, head)
      return { merged: true }
    }
    assert.ok(stubs[path])
    return stubs[path]
  }
  const detail = await hub.details(1)
  assert.ok(detail.approved && detail.passed && detail.verified)
  await hub.merge({ ...detail, number: 1 }, actor)
  await hub.dispatch("demo", "check", "test")
  review.user.login = "bot"
  assert.equal((await hub.details(1)).approved, false)
  check.conclusion = "failure"
  assert.equal((await hub.details(1)).passed, false)
  files[0].filename = ".github/workflows/check.yml"
  await assert.rejects(hub.details(1))
  files[0].filename = "registry/projects/demo.yaml"
  commit.tree.sha = "d".repeat(40)
  await assert.rejects(hub.details(1))
})
