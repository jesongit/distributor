import { test } from "node:test"
import assert from "node:assert/strict"
import { downloadSummary, downloadURL } from "../src/downloads"
import { releaseAsset } from "../src/catalog"
test("GitHub 备用入口只接受原始发布附件", () => {
  const asset = "https://github.com/example/toolbox/releases/download/v1/tool.exe"
  assert.equal(releaseAsset({ sources: ["https://cdn.example.net/tool.exe", asset] }), asset)
  assert.equal(releaseAsset({ sources: [asset], archive: { member: "tool.png" } }), undefined)
  for (const url of [
    asset.replace("github.com", "github.com.fake.net"),
    asset.replace("v1", "%2e%2e"),
    asset + "#fragment",
    asset + "?token=abc",
    asset.replace("https:", "http:"),
    asset.replace("tool.exe", "a/b"),
  ]) {
    assert.equal(releaseAsset({ sources: [url] }), undefined)
  }
})

test("首页从当前版本选择安装包或同名文件，不给解包成员添加 GitHub 下载", () => {
  const ref = { project: "demo", version: "v3", revision: 4, path: "projects/demo/v3/r4.json" }
  const p = { id: "demo", latest: ref }
  const asset = "https://github.com/org/repo/releases/download/v3/demo.zip"
  const member = { path: "icons/logo.png", sources: [asset], archive: { member: "logo.png" } }
  const zip = { path: "demo.zip", sources: [asset] }
  const app = { path: "launcher.exe", group: "installer" }
  const files = [member, { path: "a.json", group: "metadata" }, { path: "extra.zip" }, zip]
  assert.equal(downloadSummary(p, { ...ref, files }).main, zip)
  assert.equal(downloadSummary(p, { ...ref, files: [...files, app] }).main, app)
  assert.equal(downloadSummary(p, { ...ref, files: [member] }).original, undefined)
  assert.equal(downloadSummary(p, { ...ref, files: [member, zip] }).original, zip)
  assert.throws(() => downloadSummary(p, { ...ref, files, revision: 3 }))
  assert.equal(
    downloadURL("https://node.invalid/sub/", ref, { path: "bin/a b.zip" }),
    "https://node.invalid/sub/projects/demo/v3/bin/a%20b.zip",
  )
  assert.equal(downloadURL("https://node.invalid/", ref, { path: "../a" }), "")
})
