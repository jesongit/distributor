import { chromium } from "playwright-core"
import { createHash } from "node:crypto"
import { mkdirSync, readFileSync } from "node:fs"
import { execFileSync } from "node:child_process"
import { join } from "node:path"
import assert from "node:assert/strict"
import { local } from "./local"
import { read, serialize } from "../src/config"
const { repo, url, edge, close } = await local(18774, false)
async function poll(check: () => Promise<boolean>) {
  const end = Date.now() + 30000
  while (Date.now() < end) {
    if (await check()) return
    await new Promise((y) => setTimeout(y, 350))
  }
  throw Error("未观测到预期结果")
}
const folder = process.env.DIST_EVIDENCE_DIR || "../docs/evidence"
mkdirSync(folder, { recursive: true })
const browser = await chromium.launch({
  executablePath:
    process.env.CHROME_PATH ||
    "C:/Program Files/Google/Chrome/Application/chrome.exe",
  headless: true,
})
const page = await browser.newPage({
  viewport: { width: 1380, height: 880 },
  locale: "zh-CN",
})
page.setDefaultTimeout(7500)
page.on("pageerror", (e) => console.log(e.message))
page.on("dialog", (d) => d.accept())
const click = (name: string) =>
  page.getByRole("button", { name, exact: true }).first().click()
const text = (name: string) =>
  page
    .getByText(name, { exact: false })
    .filter({ visible: true })
    .first()
    .waitFor()
const shot = (name: string) =>
  page.screenshot({ path: folder + "/" + name + ".png", fullPage: true })
const fill = (label: string, value: string) =>
  page.getByLabel(label, { exact: true }).fill(value)
try {
  await page.goto(url + "/admin/")
  await text("通过 Access 登录")
  await page.goto(url + "/login")
  await click("以测试管理员登录")
  await text("暂无公开版本")
  await click("项目管理")
  await click("新增项目")
  const advanced = page.locator("summary").filter({hasText:"高级设置"})
  await advanced.click()
  assert.equal(await page.getByLabel("分发协议").count(), 0)
  await page.locator("summary").filter({hasText:"YAML 配置"}).click()
  const policy=page.getByLabel("版本保留策略")
  assert.equal(await policy.inputValue(),"latest")
  await policy.selectOption("recent")
  await page.getByLabel(/保留数量/).fill("4")
  await text("keep: 4")
  await policy.selectOption("all")
  await text("keep: 0")
  await policy.selectOption("latest")
  await text("keep: 1")
  await fill("ID", "demo")
  await fill("显示名称", "星图资料 · 中文测试")
  await page.getByLabel("来源类型").selectOption("http")
  await fill("来源地址", url + "/fixture/catalog.json")
  await fill("版本", "r2")
  const filename = "星图目录-" + "超长中文文件名".repeat(6) + ".json"
  await fill("文件路径", filename)
  await fill("SHA-256", repo.hash)
  await click("添加规则")
  await fill("匹配", "*.json")
  await page.locator("summary").filter({ hasText: "预览附件规则" }).click()
  await text("update.json →")
  await page.getByLabel(/本地 Agent/).check()
  repo.disabled = true
  await click("预览差异")
  await text("管理 API 不可用")
  await page.screenshot({ path: folder + "/failure.png" })
  repo.disabled = false
  await click("预览差异")
  await text("实际变更")
  await text("registry/nodes/edge.yaml")
  await page.evaluate(() => scrollTo(0, 0))
  await shot("editor")
  await click("确认创建 PR")
  await click("查看差异")
  await text("校验 通过")
  await click("确认合并")
  await text("已合并")
  await click("发布任务")
  const action = page.getByLabel("操作", { exact: true })
  assert.equal(await action.inputValue(), "check")
  await action.selectOption("publish-v1")
  await click("提交任务")
  await text("已提交")
  await poll(async () => repo.runs[0]?.status === "success")
  assert.match(repo.runs[0].title, /publish-v1/)
  assert.equal(await action.inputValue(), "check")
  await click("提交任务")
  await text("已提交")
  await poll(async () => repo.runs.length === 2 && repo.runs[0]?.status === "success")
  await click("刷新")
  await text("成功")
  await click("分发矩阵")
  await text("demo · v2")
  await click("检测节点")
  await text("待同步")
  await shot("pending")
  await poll(
    async () =>
      (await (await fetch(edge + "/status.json")).json()).projects.demo
        ?.version === "r2",
  )
  await poll(async () => {
    const r = await fetch(edge + "/v2/ready/demo.json")
    return r.ok && (await r.json()).version === "r2"
  })
  await click("检测节点")
  await text("已就绪")
  await page.locator(".matrix tbody tr").filter({hasText: "demo · v2"}).getByText("已就绪").waitFor()
  const sha = repo.hash
  const object = await fetch(edge + "/v2/objects/demo/sha256/" + sha.slice(0, 2) + "/" + sha)
  assert.equal(object.status, 200)
  assert.equal(createHash("sha256").update(Buffer.from(await object.arrayBuffer())).digest("hex"), sha)
  await shot("matrix")
  await page.setViewportSize({ width: 390, height: 844 })
  await shot("mobile")
  assert(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  )
  await page.setViewportSize({ width: 1380, height: 880 })
  await page.goto(url + "/admin/#overview")
  await text("最近发布")
  await shot("admin")
  repo.disabled = true
  await page.goto(url)
  await text("星图资料")
  await shot("home")
  await page.locator(".all-files").first().click()
  await text("最新版 · r2")
  assert.equal(await page.getByText("历史版本").count(),0)
  await click("检查绑定节点")
  await click("选择镜像")
  await page.getByRole("button",{name:"复制直链"}).waitFor()
  await click("检测文件")
  await text("长度一致")
  await shot("files")
  await page.locator('a[href*="/v2/objects/demo/"]').first().waitFor({state:"attached"})
  const href = edge + "/projects/demo/r2/" + encodeURIComponent(filename)
  const data = await fetch(href)
  assert.equal(data.status, 200)
  const digest = createHash("sha256")
    .update(Buffer.from(await data.arrayBuffer()))
    .digest("hex")
  assert.equal(digest, repo.hash)
  console.log("本地 Git PR、发布、Agent、后台停用后的下载通过", digest)
  repo.disabled = false
  await page.goto(url + "/admin/#nodes")
  await click("部署命令")
  await text("Docker 一键部署")
  await fill("本机端口","18080")
  await text("127.0.0.1:18080:8080")
  await page.locator(".deployment summary").click()
  await fill("并发数","3")
  await text("DIST_CONCURRENCY=3")
  await page.context().grantPermissions(["clipboard-read","clipboard-write"])
  await click("复制 docker run")
  await text("已复制")
  const run=await page.evaluate(()=>navigator.clipboard.readText())
  assert.match(run,/DIST_REPO=local\/distributor -e DIST_NODE=edge/)
  assert.ok(run.endsWith("posase/distributor:repo"))
  await shot("deploy")
  await page.locator(".deployment select").selectOption("direct")
  await text("-p 18080:8080")
  await click("复制 docker run")
  await poll(async()=> (await page.evaluate(()=>navigator.clipboard.readText())).includes(" -p 18080:8080 "))
  await click("关闭")
  await click("新增节点")
  await fill("ID", "nas")
  await fill("显示名称", "家庭节点")
  await advanced.click()
  await fill("总带宽 (Mbps)", "90")
  await fill("存储预算 (GiB)", "60")
  await fill("IPV6", "https://example.com")
  const automatic = page.getByLabel(/全部启用项目/)
  assert(await automatic.isChecked())
  await automatic.check()
  await text("当前覆盖 1 个项目")
  await automatic.uncheck()
  assert(await page.getByLabel(/星图资料/).isChecked())
  await automatic.check()
  await page.setViewportSize({ width: 390, height: 844 })
  await shot("node-form")
  await page.setViewportSize({ width: 1380, height: 880 })
  const approve = async (n: number) => {
    await text("#" + n)
    await click("查看差异")
    await text("校验 通过")
    await click("确认合并")
    await poll(async () => repo.prs[0].state === "merged")
    await text("已合并，请在发布任务")
  }
  await click("预览差异")
  await click("确认创建 PR")
  await approve(2)
  assert.match((await repo.snapshot()).files["registry/nodes/nas.yaml"],/bandwidth_mbps: 90/)
  assert.match((await repo.snapshot()).files["registry/nodes/nas.yaml"], /projects:\s+- ["']\*["']/)
  await click("节点管理")
  await text("全部启用项目")
  await page
    .getByRole("row")
    .filter({ hasText: "家庭节点" })
    .getByRole("button", { name: "编辑" })
    .click()
  await page.getByLabel("启用", { exact: true }).uncheck()
  await click("预览差异")
  await click("确认创建 PR")
  await approve(3)
  assert.match(
    (await repo.snapshot()).files["registry/nodes/nas.yaml"],
    /enabled: false/,
  )
  await click("查看差异")
  await click("预览恢复 PR")
  await click("确认建立恢复 PR")
  await approve(4)
  assert.match(
    (await repo.snapshot()).files["registry/nodes/nas.yaml"],
    /enabled: true/,
  )
  console.log("新增、停用及恢复节点 PR 通过")
  const state = await repo.snapshot()
  const configPath = "registry/projects/demo.yaml"
  const project = read(state.files[configPath])
  project.source.version = "r3"
  const change = await repo.create(state, {[configPath]: serialize(project)}, "maintainer@example.com")
  assert(change.passed)
  await repo.merge(change)
  await repo.publish()
  const dir = join(repo.root, "static")
  execFileSync(process.execPath, ["--import","tsx","scripts/downloads.ts",dir])
  const summary = JSON.parse(readFileSync(join(dir,"downloads.json"),"utf8"))
  assert.equal(summary.demo.main.sha256,repo.hash)
  assert.equal(summary.demo.main.group,"default")
  await poll(async () => (await (await fetch(edge + "/v2/ready/demo.json")).json()).version === "r3")
  assert.equal((await (await fetch(edge + "/status.json")).json()).projects.demo.version, "r2")
  repo.disabled = true
  await page.goto(url + "/#projects/demo")
  await text("最新版 · r3")
  await click("选择镜像")
  const link = page.locator('a[href*="/v2/objects/demo/"]').first()
  await link.waitFor()
  const [saved] = await Promise.all([page.waitForEvent("download"), link.click()])
  assert.equal(saved.suggestedFilename(), filename)
  assert.equal(createHash("sha256").update(readFileSync(await saved.path())).digest("hex"), repo.hash)
  assert.equal((await fetch(href)).status, 200)
  console.log("v1 升级入口保留、v2 项目页与对象下载通过")
} catch (e) {
  console.log((await page.locator("body").innerText()).slice(-900))
  await page.screenshot({ path: "../out/error.png" })
  throw e
} finally {
  await browser.close()
  await close()
}
