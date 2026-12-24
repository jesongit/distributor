import { test } from "node:test"
import assert from "node:assert/strict"
import { releaseAsset } from "../src/catalog"
test("GitHub 备用入口只接受原始发布附件", () => {
  const asset = "https://github.com/example/toolbox/releases/download/v1/tool.exe"
  assert.equal(
    releaseAsset({ sources: ["https://cdn.example.net/tool.exe", asset] }),
    asset,
  )
  assert.equal(
    releaseAsset({ sources: [asset], archive: { member: "tool.png" } }),
    undefined,
  )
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
