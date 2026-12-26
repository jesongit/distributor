// Read-only smoke test of the published v1 contract. Run with Node.js and curl.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash, createPublicKey, verify } from 'node:crypto'

const site = 'https://cdn.pid.im/api/v1/'
const origin = new URL(site).origin
const key = createPublicKey({
  format: 'der', type: 'spki',
  key: Buffer.concat([Buffer.from('302a300506032b6570032100', 'hex'),
    Buffer.from('1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=', 'base64')])
})
const hash = bytes => createHash('sha256').update(bytes).digest('hex')
const get = (url, ...args) => execFileSync(process.platform === 'win32' ? 'curl.exe' : 'curl',
  ['-q', '-fsS', '--max-time', '50', '--retry', '2', '-H', 'Origin: ' + origin, ...args, url],
  { maxBuffer: 32 * 1024 * 1024 })
function signed(raw, expected) {
  const envelope = JSON.parse(raw)
  const bytes = Buffer.from(envelope.payload, 'base64')
  assert(verify(null, bytes, key, Buffer.from(envelope.signature, 'base64')))
  if (expected) assert.equal(hash(bytes), expected)
  return JSON.parse(bytes)
}
const rawIndex = get(site + 'projects.json')
const index = signed(rawIndex)
const rawNodes = get(site + 'nodes.json')
const nodes = signed(rawNodes, index.nodes_sha256)
assert.equal(nodes.revision, index.revision)
const node = nodes.nodes.find(n => n.id === 'xdata')
assert.equal(node.type, 's3')
assert.equal(node.endpoints.dual, 'https://r2.pid.im')
const base = node.endpoints.dual + '/'
const mirror = base + 'api/v1/'
assert.equal(hash(get(mirror + 'projects.json')), hash(rawIndex))
assert.equal(hash(get(mirror + 'nodes.json')), hash(rawNodes))
console.log('R2 signed catalog and nodes match revision', index.revision)
const status = JSON.parse(get(base + 'status.json'))
assert.equal(status.id, node.id)
const enabled = index.projects.filter(p => p.enabled)
assert.deepEqual([...node.projects].sort(), enabled.map(p => p.id).sort(), 'R2 必须覆盖所有启用项目')
for (const {id, latest: ref} of enabled) {
  assert(ref, id + ' 尚未发布可用版本')
  const ready = JSON.parse(get(base + 'projects/' + id + '/latest.json'))
  assert.deepEqual(status.projects[id], ready)
  const {synced_at, ...actual} = ready
  assert(Number.isFinite(Date.parse(synced_at)))
  assert.deepEqual(actual, ref)
  const dir = base + ref.path.slice(0, ref.path.lastIndexOf('/') + 1)
  const raw = get(dir + 'manifest.json')
  assert(raw.equals(get(site + ref.path)))
  assert(raw.equals(get(mirror + ref.path)))
  assert.deepEqual(signed(get(mirror + 'projects/' + id + '/latest.json')), ref)
  const manifest = signed(raw, ref.sha256)
  assert.equal(manifest.project, id)
  assert.equal(manifest.version, ref.version)
  assert.equal(manifest.revision, ref.revision)
  const primary = manifest.files.find(f => f.path === 'data.zip' || f.path === 'toolbox.exe')
    ?? manifest.files.find(f => f.size > 0 && f.size < 32 * 1024 * 1024)
    ?? manifest.files[0]
  assert(primary, id + ' 缺少可验证的文件')
  const samples = [primary]
  if (id === 'data') {
    for (const tier of ['thumb', 'standard', 'hd']) samples.push(manifest.files.find(f => f.archive && f.path.startsWith('images-' + tier + '/') && f.path.endsWith('.webp')))
    for (const path of ['json/manifest.json', 'json/assets/images.json', 'json/items/furniture.json']) samples.push(manifest.files.find(f => f.path === path))
  }
  for (const f of samples) {
    const url = dir + f.path.split('/').map(encodeURIComponent).join('/')
    const bytes = f.size <= 32 * 1024 * 1024 ? get(url) : null
    if (bytes) {
      assert.equal(bytes.length, f.size)
      assert.equal(hash(bytes), f.sha256)
    }
    const headers = get(url, '-I').toString()
    assert.match(headers, /^access-control-allow-origin:\s*(\*|https:\/\/cdn\.pid\.im)\s*$/im)
    assert.equal(Number(headers.match(/^content-length:\s*(\d+)/im)?.[1]), f.size)
    if (!f.size) {
      console.log(id, ref.version, f.path, 'empty, SHA-256, HEAD, CORS OK')
      continue
    }
    const ranged = get(url, '-r', '0-63', '-w', '%{http_code}')
    assert.equal(ranged.subarray(-3).toString(), '206')
    assert.equal(ranged.length - 3, Math.min(64, f.size))
    if (bytes) assert(ranged.subarray(0, -3).equals(bytes.subarray(0, 64)))
    console.log(id, ref.version, f.path, f.size, bytes ? 'SHA-256, HEAD, CORS, Range OK' : 'HEAD, CORS, Range OK')
  }
  console.log(id, manifest.files.length, 'files, status/latest/signed manifest OK')
}
