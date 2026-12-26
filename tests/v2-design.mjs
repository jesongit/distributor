// v2 设计验证。只计算集合和字节数，不联网、不安装、不写入存储。
import assert from 'node:assert/strict'
import { createHash, createPublicKey, verify } from 'node:crypto'
import { readFileSync } from 'node:fs'

const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const sum = items => items.reduce((n, item) => n + item.size, 0)
const byHash = files => {
  const objects = new Map()
  for (const file of files) {
    const old = objects.get(file.sha256)
    if (old) assert.equal(old.size, file.size, '同一摘要大小不一致')
    objects.set(file.sha256, file)
  }
  return objects
}

// 对每个项目分别运行。假设现存对象已验证，除非模拟缺件。
function plan(before, after, missing = []) {
  const have = byHash(before)
  for (const hash of missing) have.delete(hash)
  const writes = [...byHash(after).values()].filter(f => !have.has(f.sha256))
  const inputs = byHash(writes.map(f => f.archive ?? f))
  const fetch = [...inputs.values()].filter(f => !have.has(f.sha256))
  return {
    paths: after.length, fullBytes: sum(after),
    objects: writes.length, writeBytes: sum(writes),
    sources: fetch.length, sourceBytes: sum(fetch)
  }
}

const entry = (path, content, archive) => ({
  path, sha256: sha(content), size: Buffer.byteLength(content), archive
})
const a = entry('a', 'one')
const b = entry('b', 'two')
const c = entry('c', 'three')
const pack = entry('pack.zip', 'fixture')
const extracted = [entry('x', 'x', pack), entry('y', 'y', pack)]
assert.equal(plan([a], [{ ...a, path: 'renamed' }, a]).objects, 0)
assert.equal(plan([a], [a, b, { ...b, path: 'copy' }]).objects, 1)
assert.equal(plan([a], [a], [a.sha256]).objects, 1)
assert.equal(plan([], [pack, ...extracted]).sources, 1)
assert.equal(plan([pack], extracted).sources, 0)
assert.equal(plan([a, b], [b, c]).objects, 1)
assert.equal(plan([a], [b, c]).objects, 2) // 跳过中间版本
assert.equal(plan([a, b], [a]).objects, 0)
assert.throws(() => byHash([a, { ...a, size: 5 }]))
console.log('v2 对象复用与归档依赖模型通过')

// 可选输入为两个本地 v1 信封和可信发布公钥，信封仅用作测算样本。
function readManifest(path, publicKey) {
  const env = JSON.parse(readFileSync(path))
  const key = Buffer.from(publicKey, 'base64')
  assert.equal(env.key_id, sha(key).slice(0, 16))
  const payload = Buffer.from(env.payload, 'base64')
  const trusted = createPublicKey({ format: 'jwk', key: {
    kty: 'OKP', crv: 'Ed25519', x: key.toString('base64url')
  } })
  assert(verify(null, payload, trusted, Buffer.from(env.signature, 'base64')), '样本验签失败')
  return JSON.parse(payload)
}
if (process.argv.length > 2) {
  assert.equal(process.argv.length, 5, '参数为旧清单、新清单、发布公钥 Base64')
  const [before, after] = process.argv.slice(2, 4).map(path => readManifest(path, process.argv[4]))
  assert.equal(before.project, after.project)
  assert(before.revision < after.revision)
  console.log(before.project, before.version, '→', after.version, plan(before.files, after.files))
}
