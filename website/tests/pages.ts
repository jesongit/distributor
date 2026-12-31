// Exercises the built static admin. Every HTTP request is intercepted.
import { chromium } from "playwright-core"
import assert from "node:assert/strict"
import { resolve, join } from "node:path"
import { randomBytes } from "node:crypto"
import { readFile } from "node:fs/promises"
const dir = resolve(process.argv[2] || "dist")
const repo = process.env.PUBLIC_REPO || "jesongit/distributor"
const prefix = "/" + repo.split("/")[1] + "/"
const site = "https://test.invalid"
const origin = site + prefix + "admin/"
const browser = await chromium.launch({
  executablePath:
    process.env.CHROME_PATH || "C:/Program Files/Google/Chrome/Application/chrome.exe",
})
const page = await browser.newPage()
page.setDefaultTimeout(6000)
const errors: string[] = []
page.on("pageerror", (e) => errors.push(e.message))
page.on("console", (m) => {
  if (
    (m.type() === "error" && !m.text().startsWith("Failed to load resource")) ||
    m.text().includes("Content Security Policy")
  )
    errors.push(m.text())
})
page.on("dialog", (d) => d.accept())
const base = "a".repeat(40),
  next = "b".repeat(40),
  tree = "c".repeat(40),
  blob = "d".repeat(40),
  originalProject = "f".repeat(40),
  old = "e".repeat(40)
const node = "registry/nodes/test-server.yaml"
const config =
  "id: test-server\nname: Test\nenabled: true\ntype: agent\npriority: 1\nendpoints:\n  dual: https://github.com\nprojects: [demo]\n"
const proj = "registry/projects/demo.yaml"
const project =
  "id: demo\nname: Demo\nenabled: true\nsource:\n  type: github-release\n  repo: demo/example\n"
let key = "github_pat_" + randomBytes(39).toString("hex")
const password = "local-test-password"
let head = base,
  saved = "",
  writes = 0,
  canWrite = false,
  adminReads = 0,
  expired = false,
  offline = false
const click = (name: string) => page.getByRole("button", { name, exact: true }).first().click()
const see = (value: string) =>
  page.getByText(value, { exact: false }).filter({ visible: true }).first().waitFor()
const submit = () => page.locator("form button[type=submit]").click()
const field = page.getByLabel("显示名称")
const pass = page.getByPlaceholder("至少 10 个字符")
const storage = () => page.evaluate(() => JSON.stringify(localStorage))
let publicTest = false,
  behind = false
const latest = {
  project: "demo",
  version: "v2",
  revision: 2,
  sha256: "a".repeat(64),
  path: "projects/demo/v2/r2.json",
}
const asset = "https://github.com/demo/example/releases/download/v2/data.zip"
const object = { path: "bin/星图 资料.tar.gz", sha256: "b".repeat(64), size: 4, group: "default" }
const objectURL = "https://mirror.invalid/v2/objects/demo/sha256/bb/" + object.sha256
let useV2 = false, truncated = false
await page.route("**/*", async (route) => {
  const req = route.request(),
    url = new URL(req.url()),
    path = url.pathname
  const json = (json: unknown, status = 200) =>
    route.fulfill({ json, status, headers: { "access-control-allow-origin": site } })
  if (req.url() === objectURL)
    return route.fulfill({
      body: truncated ? "bad" : "demo",
      contentType: "application/octet-stream",
      headers: { "access-control-allow-origin": site },
    })
  if (useV2 && path === "/v2/ready/demo.json")
    return json({ ...latest, protocol: 2, node: "test-server", groups: [object.group] })
  if (["https://mirror.invalid", "https://v4.invalid", "https://v6.invalid"].includes(url.origin))
    return json({
      id: "test-server",
      projects: { demo: behind ? { ...latest, revision: 1 } : latest },
    })
  if (url.origin === site && path.startsWith(prefix)) {
    if (path === prefix + "api/v2/catalog.json") {
      if (!useV2) return json({}, 404)
      const catalog = {
        protocol: 2, kind: "catalog",
        projects: [{ id: "demo", name: "Demo", latest }],
        nodes: [{ id: "test-server", projects: ["demo"] }],
      }
      return json({ payload: Buffer.from(JSON.stringify(catalog)).toString("base64") })
    }
    if (path === prefix) return route.fulfill({ path: join(dir, "index.html") })
    if (path === prefix + "downloads.json")
      return json({
        demo: {
          sha256: latest.sha256,
          count: 2,
          main: useV2 ? object : { path: "data.zip", sources: [asset], size: 4 },
          original: { path: "data.zip", sources: [asset], size: 4 },
        },
      })
    if (publicTest && path.startsWith(prefix + "api/v1/")) {
      const meta = (v: unknown) =>
        json({ payload: Buffer.from(JSON.stringify(v)).toString("base64") })
      if (path.endsWith("/projects.json"))
        return meta({ revision: 2, projects: [{ id: "demo", name: "Demo", latest }] })
      if (path.endsWith("/nodes.json"))
        return meta({
          revision: 2,
          nodes: [
            {
              id: "test-server",
              name: "Mirror",
              enabled: true,
              endpoints: {
                dual: "https://mirror.invalid",
                ipv4: "https://v4.invalid",
                ipv6: "https://v6.invalid",
              },
              projects: ["demo"],
            },
            {
              id: "@github",
              type: "github",
              name: "GitHub Releases",
              enabled: true,
              endpoints: { raw: "https://raw.githubusercontent.com/example/dist/dist" },
              projects: ["demo"],
            },
          ],
        })
      if (path.endsWith(latest.path))
        return meta({
          ...latest,
          files: [
            { path: "data.zip", sources: [asset], size: 4, sha256: latest.sha256 },
            {
              path: "image.png",
              archive: { member: "image.png" },
              sources: [asset],
              size: 2,
              sha256: latest.sha256,
            },
          ],
        })
      throw Error("Unexpected catalog read " + path)
    }
    assert(!path.endsWith("/registry.json"))
    if (path.endsWith("projects.json") || path.endsWith("nodes.json"))
      return json({
        payload: Buffer.from('{"revision":1,"projects":[],"nodes":[]}').toString("base64"),
      })
    return route.fulfill({
      path: join(dir, path.slice(prefix.length) + (path.endsWith("/") ? "index.html" : "")),
    })
  }
  assert.equal(url.origin, "https://api.github.com")
  if (offline) return json({}, 403)
  const auth = req.headers().authorization
  assert.equal(auth, "Bearer " + key)
  if (expired && auth) return json({}, 401)
  if (path === "/user") {
    assert.ok(auth)
    return json({ login: "owner" })
  }
  const p = path.slice(("/repos/" + repo).length)
  if (!p) return json({ permissions: { push: canWrite }, full_name: repo })
  adminReads++
  if (p === "/commits/main" || p === "/commits/" + base)
    return json({
      sha: p.endsWith("main") ? head : base,
      commit: { tree: { sha: p.endsWith("main") && head === next ? next : tree } },
    })
  if (p.endsWith("/runs")) return json({ workflow_runs: [] })
  const log = {
    sha: next,
    parents: [{ sha: base }],
    commit: { message: "Update", committer: { date: new Date().toISOString() } },
  }
  if (p === "/commits") return json(saved ? [log] : [])
  if (p === "/commits/" + next)
    return json({ ...log, files: [{ filename: node, status: "modified", sha: blob }] })
  if (p.startsWith("/git/trees/"))
    return json({
      tree: [
        { path: node, type: "blob", mode: "100644", sha: p.endsWith(next) ? blob : old },
        { path: proj, type: "blob", mode: "100644", sha: originalProject },
      ],
    })
  if (p.startsWith("/git/blobs/"))
    return json({
      sha: p.split("/").at(-1),
      encoding: "base64",
      content: Buffer.from(
        p.endsWith(originalProject) ? project : p.endsWith(old) ? config : saved,
      ).toString("base64"),
    })
  assert.ok(auth)
  const data = req.postDataJSON()
  writes++
  if (p === "/git/trees") {
    assert.equal(data.base_tree, tree)
    assert.equal(data.tree.length, 1)
    assert.equal(data.tree[0].path, node)
    saved = data.tree[0].content
    assert.ok(saved.includes("Updated"))
    return json({ sha: next })
  }
  if (p === "/git/commits") {
    assert.deepEqual(data.parents, [base])
    assert.equal(data.tree, next)
    return json({ sha: next })
  }
  if (p === "/git/refs/heads/main") {
    assert.equal(req.method(), "PATCH")
    assert.deepEqual(data, { sha: next, force: false })
    head = next
    return json({})
  }
  if (p.endsWith("/dispatches")) {
    assert.equal(data.ref, "main")
    assert.equal(data.inputs.project, "demo")
    assert.equal(data.inputs.action, writes === 4 ? "publish-v1" : "check")
    return json({})
  }
  throw Error("Unexpected request " + path)
})
try {
  const gated = async () => {
    await page.locator(".gate").waitFor()
    assert.equal(
      await page.locator(".workspace, .console-tabs, .drawer, .deployment, .quick-editor").count(),
      0,
    )
  }
  const connect = async () => {
    await page.getByLabel("已有 GitHub 令牌").fill(key)
    await pass.fill(password)
    await submit()
  }
  const unlock = async () => {
    assert.equal(await page.getByLabel("已有 GitHub 令牌").count(), 0)
    await pass.fill(password)
    await submit()
    await see("锁定")
  }
  await page.clock.install()
  await page.goto(origin + "#jobs")
  await gated()
  await page.goto(origin + "#deploy")
  await gated()
  await connect()
  await see("没有此仓库的写入权限")
  await gated()
  assert.equal(adminReads, 0)
  assert.equal(writes, 0)
  assert.equal(await storage(), "{}")
  canWrite = true
  await connect()
  await see("部署已登记的节点")
  assert.ok((await storage()).includes("distributor:github"))
  assert.ok(!(await storage()).includes(key) && !(await storage()).includes(password))
  await click("项目管理")
  await click("新增项目")
  await page.getByLabel("GitHub 仓库").fill("https://github.com/demo/My.App.git")
  const id = page.getByLabel("ID", { exact: true })
  assert.equal(await id.inputValue(), "my-app")
  assert.equal(await field.inputValue(), "My.App")
  await click("预览差异")
  await see("实际变更")
  await see("repo: demo/My.App")
  await click("返回列表")
  await click("编辑")
  await page.locator("summary").filter({ hasText: "高级设置" }).click()
  await page.getByLabel("归档项目").check()
  assert(await page.getByLabel("启用", { exact: true }).isDisabled())
  await click("预览差异")
  await see("archived: true")
  await click("返回列表")
  await click("节点管理")
  await click("新增节点")
  await page.getByLabel("访问地址", { exact: true }).fill("github.com")
  assert.equal(await id.inputValue(), "github-com")
  assert.equal(await field.inputValue(), "github.com")
  await click("预览差异")
  await see("dual: https://github.com")
  assert.match(
    await page.locator(".panel pre").last().innerText(),
    /projects:\s*\+?\s*- ["']\*["']/,
  )
  await click("返回列表")
  await click("编辑")
  await field.fill("Updated")
  await click("预览差异")
  await see("实际变更")
  assert.equal(writes, 0)
  await click("保存并发布")
  await see("已提交")
  assert.equal(writes, 3)
  await see("Updated")
  await page.getByRole("button", { name: /变更记录/ }).click()
  await click("预览恢复")
  await see("确认恢复并发布")
  await click("发布任务")
  await page.reload()
  await gated()
  await see("解锁控制台")
  assert.equal(await page.locator("input[type=password]").count(), 1)
  await pass.fill(password + "2")
  await submit()
  await see("密码不正确")
  await gated()
  assert.equal(writes, 3)
  await unlock()
  await see("已连接的 GitHub 账号 owner")
  const operation = page.getByLabel("操作", {exact:true})
  await operation.selectOption("publish-v1")
  await click("提交任务")
  await see("已提交")
  assert.equal(await operation.inputValue(), "check")
  assert.equal(writes, 4)
  await click("提交任务")
  await see("已提交")
  assert.equal(writes, 5)
  await click("节点管理")
  await click("编辑")
  await click("锁定")
  await gated()
  await unlock()
  await click("编辑")
  await field.fill("Draft")
  head = base
  await click("保存并发布")
  await see("main 已更新")
  assert.equal(writes, 5)
  expired = true
  await click("保存并发布")
  await gated()
  await see("令牌无效")
  await page.setViewportSize({ width: 375, height: 740 })
  await click("忘记令牌")
  assert.equal(await storage(), "{}")
  await page.getByRole("checkbox", { name: "在本机加密保存" }).uncheck()
  expired = false
  key = "ghp_" + randomBytes(18).toString("hex")
  await page.getByLabel("已有 GitHub 令牌").fill(key)
  await submit()
  await see("锁定")
  assert.equal(await storage(), "{}")
  await click("发布任务")
  await click("提交任务")
  await see("已提交")
  assert.equal(writes, 6)
  offline = true
  await click("刷新")
  await see("正在显示缓存")
  await page.clock.fastForward(901000)
  await gated()
  await page.reload()
  await gated()
  await page.getByLabel("已有 GitHub 令牌").waitFor()
  publicTest = true
  await page.goto(site + prefix)
  await page.locator("#color-mode").selectOption("dark")
  await page.getByRole("link", { name: "接入指南", exact: true }).click()
  await page.waitForURL(site + prefix + "docs/integration/")
  await page.getByRole("button", { name: "刷新入口" }).waitFor()
  await see("暂时无法验证入口")
  assert.equal(await page.locator("#entries a").count(), 0)
  await page.getByRole("heading", { level: 1, name: "项目下载接入指南" }).waitFor()
  assert.equal(await page.locator("html").getAttribute("data-theme"), "dark")
  assert.equal(
    (await page.locator(".doc-links a[aria-current]").textContent())?.trim(),
    "项目下载接入指南",
  )
  await page.setViewportSize({ width: 360, height: 760 })
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  await page.locator(".sl-menu-button").click()
  await page.locator(".doc-links a").filter({ hasText: "静态 API" }).click()
  await page.waitForURL(site + prefix + "docs/api/")
  await page.locator(".sl-menu-button").click()
  await page.locator(".doc-links a").filter({ hasText: "查看节点" }).click()
  await see("GitHub Releases")
  assert.equal(await page.locator(".node-block").count(), 2)
  assert.equal(await page.locator(".node-block:first-child .protocols span").count(), 3)
  await click("详情")
  await see("https://mirror.invalid")
  await click("关闭")
  await page.locator(".node-block").last().getByText("详情").click()
  assert.equal(await page.locator(".node-row .btn").getAttribute("href"), asset)
  await click("关闭")
  await click("IPv6")
  await click("详情")
  await page.locator('.node-row a[href^="https://v6.invalid/"]').waitFor()
  assert.equal(await page.locator(".node-block").count(), 1)
  await click("关闭")
  await click("导航菜单")
  await page.locator('.site-tabs [data-route="projects"]').click()
  const download = page.getByRole("link", { name: "下载最新版" })
  await click("下载")
  assert.equal(
    await download.getAttribute("href"),
    "https://mirror.invalid/projects/demo/v2/data.zip",
  )
  await page.getByRole("radio", { name: /GitHub/ }).check()
  assert.equal(await download.getAttribute("href"), asset)
  await page.getByRole("link", { name: "查看全部文件" }).click()
  await see("最新版 · v2")
  await click("检查绑定节点")
  await click("选择镜像")
  await page.getByLabel("下载线路").selectOption("ipv4")
  assert.equal(await download.getAttribute("href"), "https://v4.invalid/projects/demo/v2/data.zip")
  await click("关闭")
  await page.locator(".file-entry").filter({ hasText: "image.png" }).getByRole("button").click()
  assert.equal(await page.getByRole("radio", { name: /GitHub/ }).count(), 0)
  assert.equal(
    await download.getAttribute("href"),
    "https://mirror.invalid/projects/demo/v2/image.png",
  )
  await click("关闭")
  behind = true
  await click("检查绑定节点")
  await see("版本落后")
  await click("选择镜像")
  assert.equal(await download.getAttribute("href"), asset)
  assert.equal(await page.getByRole("radio", { name: /Mirror/ }).isDisabled(), true)
  await click("关闭")
  useV2 = true
  await page.goto(site + prefix + "#resources")
  await page.reload()
  await click("下载")
  await page.locator(`a[href="${objectURL}"]`).waitFor()
  const save = async (link: typeof download) => {
    const [file] = await Promise.all([page.waitForEvent("download"), link.click()])
    assert.equal(file.suggestedFilename(), "星图 资料.tar.gz")
    assert.equal(await readFile(await file.path(), "utf8"), "demo")
  }
  await save(download)
  truncated = true
  await download.click()
  await see("文件大小不符")
  truncated = false
  await click("关闭")
  await page.goto(site + prefix + "#nodes")
  await click("详情")
  await save(page.locator(".node-row .btn"))
  await click("关闭")
  await page.goto(site + prefix + "#deploy")
  await page.waitForURL(origin + "#deploy")
  await gated()
  assert.deepEqual(errors, [])
  console.log("Pages browser tests passed")
} catch (e) {
  console.log(errors, (await page.locator("body").innerText()).slice(-800))
  throw e
} finally {
  await browser.close()
}
