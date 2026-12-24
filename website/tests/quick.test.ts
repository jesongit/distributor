import { test } from "node:test"
import assert from "node:assert/strict"
import { nodeAddress, repositoryName, suggestedID } from "../src/quick"
import { validID, validate } from "../src/config"

test("公开仓库、保留名称和数字开头的 ID", () => {
  assert.equal(repositoryName(" https://github.com/demo/Quick.App.git "), "demo/Quick.App")
  assert.equal(repositoryName("owner/repo"), "owner/repo")
  assert.equal(suggestedID("Quick.App", "project"), "quick-app")
  for (const name of ["123", "CON", "lpt1", "a".repeat(100), "a".repeat(47) + ".zip"]) {
    assert(validID(suggestedID(name, "project")))
  }
})
test("域名和公网 IP 快速填写，保留指定端口并执行原有主机校验", () => {
  const hosts = ["cdn.example.org", "8.8.8.8", "2606:4700:4700::1111"]
  const check = (input: string) => {
    const entry = nodeAddress(input)
    validate(
      "nodes",
      {
        id: suggestedID(entry.name, "node"),
        name: entry.name,
        type: "agent",
        enabled: true,
        priority: 10,
        projects: ["*"],
        endpoints: { [entry.family]: entry.url },
      },
      hosts,
    )
    return entry
  }
  assert.equal(check("cdn.example.org").url, "https://cdn.example.org")
  assert.equal(check("8.8.8.8").url, "http://8.8.8.8:8080")
  assert.equal(check("8.8.8.8:9000").url, "http://8.8.8.8:9000")
  assert.equal(check("[2606:4700:4700::1111]").family, "ipv6")
  assert.equal(check("https://8.8.8.8").family, "ipv4")
  assert.throws(() => check("unknown.example.org"))
  assert.throws(() => check("127.0.0.1"))
})
