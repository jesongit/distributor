import assert from "node:assert/strict"
import test from "node:test"
import { generateKeyPairSync, sign, createHash } from "node:crypto"
import { directory } from "../src/discovery"

const { publicKey, privateKey } = generateKeyPairSync("ed25519")
const raw = Buffer.from(publicKey.export({ format: "jwk" }).x!, "base64url")
const keys = [raw.toString("base64")]
const hash = (data: Buffer) => createHash("sha256").update(data).digest("hex")
function signed(item: unknown) {
  const data = Buffer.from(JSON.stringify(item))
  return {
    payload: data.toString("base64"),
    signature: sign(null, data, privateKey).toString("base64"),
    key_id: hash(raw).slice(0, 16),
  }
}
const site = "https://docs.example/app/"
const node = {
  name: "Edge",
  type: "agent",
  id: "edge",
  priority: 1,
  enabled: true,
  endpoints: {
    dual: "https://one.example/sub/",
    ipv4: "https://four.example",
    ipv6: "https://six.example",
  },
}
function snapshot(revision: number, nodes: unknown[]) {
  const list = signed({ revision, family: "all", nodes })
  const projects = signed({ revision, nodes_sha256: hash(Buffer.from(list.payload, "base64")) })
  return { list, projects }
}
test("directory follows new, disabled and renamed nodes and groups their routes", async () => {
  const first = snapshot(1, [node])
  const old = await directory(first.projects, first.list, keys, site)
  assert.equal(old.groups.length, 2)
  assert.equal(old.groups[0].entries[0].root, "https://docs.example/app")
  assert.equal(old.groups[1].entries.length, 3)
  const next = snapshot(2, [
    { ...node, enabled: false },
    {
      ...node,
      name: "Storage",
      id: "bucket",
      type: "s3",
      priority: 3,
      endpoints: { dual: "https://bucket.example", ipv4: "https://bucket.example/" },
    },
    {
      ...node,
      id: "new",
      name: "New",
      endpoints: {
        dual: "https://new.example/sub/",
        ipv4: "https://user:pass@unsafe.example",
        ipv6: "javascript:alert(1)",
      },
    },
    {
      ...node,
      type: "github",
      priority: 9,
      endpoints: { raw: "https://raw.example/owner/repo/dist", dual: "https://ignored.example" },
    },
  ])
  const updated = await directory(next.projects, next.list, keys, site)
  assert.deepEqual(
    updated.groups.flatMap((g) => g.entries.map((e) => e.root)),
    [
      "https://docs.example/app",
      "https://new.example/sub",
      "https://bucket.example",
      "https://raw.example/owner/repo/dist",
    ],
  )
  const moved = snapshot(3, [{ ...node, endpoints: { dual: "https://moved.example" } }])
  assert.equal(
    (await directory(moved.projects, moved.list, keys, site)).groups[1].entries[0].root,
    "https://moved.example",
  )
})
test("directory rejects invalid signatures, substitutions and mixed revisions", async () => {
  const a = snapshot(4, [node]),
    b = snapshot(4, [])
  await assert.rejects(
    directory({ ...a.projects, signature: b.projects.signature }, a.list, keys, site),
  )
  await assert.rejects(directory(a.projects, { ...a.list, payload: b.list.payload }, keys, site))
  await assert.rejects(directory(a.projects, b.list, keys, site))
  const mixed = signed({ revision: 5, nodes_sha256: hash(Buffer.from(a.list.payload, "base64")) })
  await assert.rejects(directory(mixed, a.list, keys, site))
})
