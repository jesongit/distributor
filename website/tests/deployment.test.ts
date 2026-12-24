import { test } from "node:test"
import assert from "node:assert/strict"
import { command } from "../src/deployment"
import { validate } from "../src/config"

const node = {
  id: "edge",
  enabled: true,
  name: "test",
  type: "agent",
  projects: [],
  priority: 1,
  endpoints: { dual: "https://assets.example.org" },
}
const repo = "owner/test"
const pub = "A".repeat(43) + "="
test("部署命令仅接受受限的公开参数", () => {
  const local = command(repo, node, false, 8081, pub)
  assert.match(local, /-p 127\.0\.0\.1:8081:8080/)
  assert.ok(local.includes("DIST_PUBLIC_KEY=" + pub))
  assert.ok(local.includes("DIST_REPO=owner/test -e DIST_NODE=edge"))
  assert.ok(!local.includes("DIST_HTTPS"))
  assert.ok(!local.includes("DIST_GITHUB_PROXY"))
  const accelerated = command(repo, node, false, 8081, pub, {}, false, true)
  assert.ok(accelerated.includes("-e DIST_GITHUB_PROXY=https://gh.pid.im "))
  const tls = command(repo, node, true, 0, pub, { bandwidth_mbps: 120 })
  assert.match(tls, /-p 80:80 -p 443:443/)
  assert.match(
    tls,
    /DIST_HTTPS=true -e DIST_BANDWIDTH=120 posase\/distributor:repo$/,
  )
  for (const bad of ["a/b;env", "x/y\nid", "x/..", "x/z | sh", "bad"])
    assert.throws(() => command(bad, node, true, 0, pub))
  for (const patch of [
    { id: "edge;pwd" },
    { enabled: false },
    { type: "s3" },
    { endpoints: { dual: "https://evil.test/a" } },
  ])
    assert.throws(() => command(repo, { ...node, ...patch }, true, 0, pub))
  assert.throws(() => command(repo, node, false, 65536, pub))
  assert.throws(() => command(repo, node, false, 8080, pub + ";echo 1"))
  assert.throws(() => command(repo, node, true, 0, pub, { storage_gib: 0 }))
})

test("服务器默认值仅允许已知的数字字段和 Agent 节点", () => {
  const hosts = ["assets.example.org"]
  validate(
    "nodes",
    { ...node, defaults: { storage_gib: 75, concurrency: 5 } },
    hosts,
  )
  for (const defaults of [
    { data: "/tmp" },
    { interval_seconds: 0 },
    { concurrency: 129 },
    { bandwidth_mbps: "8" },
  ])
    assert.throws(() => validate("nodes", { ...node, defaults }, hosts))
  assert.throws(() =>
    validate(
      "nodes",
      { ...node, type: "http", defaults: { concurrency: 2 } },
      hosts,
    ),
  )
})

test("IP 直连仅对预先批准的 Agent 公网地址开放", () => {
  const hosts = [
    "1.1.1.1",
    "2606:4700:4700::1111",
    "127.0.0.1",
    "10.0.0.1",
    "::1",
    "169.254.169.254",
  ]
  const endpoints = {
    ipv4: "http://1.1.1.1:8080",
    ipv6: "http://[2606:4700:4700::1111]:8080",
  }
  validate("nodes", { ...node, endpoints }, hosts)
  const direct = command(
    repo,
    { ...node, endpoints },
    false,
    8091,
    pub,
    {},
    true,
  )
  assert.match(direct, /-p 8091:8080 /)
  assert.ok(!direct.includes("DIST_HTTPS"))
  for (const ipv4 of [
    "http://127.0.0.1",
    "http://10.0.0.1",
    "http://169.254.169.254",
    "http://1.1.1.1/path",
    "http://8.8.8.8",
    endpoints.ipv6,
  ])
    assert.throws(() =>
      validate("nodes", { ...node, endpoints: { ipv4 } }, hosts),
    )
  assert.throws(() =>
    validate("nodes", { ...node, endpoints: { ipv6: "http://[::1]" } }, hosts),
  )
  assert.throws(() =>
    validate(
      "projects",
      {
        id: "test",
        enabled: true,
        name: "test",
        source: {
          type: "http",
          version: "a",
          url: endpoints.ipv4,
          path: "test",
          sha256: "a".repeat(64),
        },
      },
      hosts,
    ),
  )
})
