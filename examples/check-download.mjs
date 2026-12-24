// Node.js 22+ 联调示例。仅读取和校验，不写文件、不安装、不切换本地版本。
// node examples/check-download.mjs main-server toolbox
// node examples/check-download.mjs xdata data
import assert from 'node:assert/strict'
import { createHash, createPublicKey, verify } from 'node:crypto'

const [nodeId, id] = process.argv.slice(2)
assert(['main-server', 'xdata'].includes(nodeId) && ['data', 'toolbox'].includes(id),
  '用法：node examples/check-download.mjs <main-server|xdata> <data|toolbox>')
const center = 'https://cdn.pid.im/api/v1/'
const permitted = { 'main-server': 'https://cdn.posase.net', xdata: 'https://r2.pid.im' }
const keys = {
  distributor: '1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=',
  data: 'yIvBUisw3jJfuzUWl13c2rjTF/UctmoLE+5+nHfs+WM=',
  toolbox: 'CalBSo+bknlqXMTp1/dYV4u3KdZQE0lJSB1O+mhvXK0=',
}
const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const parse = bytes => JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))

async function get(url, limit) {
  assert(Number.isSafeInteger(limit) && limit > 0 && limit <= 64 * 1024 * 1024)
  const r = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(45000) })
  assert.equal(r.status, 200, url + ' HTTP ' + r.status)
  const parts = []
  let length = 0
  for await (const part of r.body) {
    length += part.length
    assert(length <= limit, '响应超出上限')
    parts.push(part)
  }
  return Buffer.concat(parts)
}

function signed(bytes, issuer, digest) {
  const env = parse(bytes)
  const raw = Buffer.from(keys[issuer], 'base64')
  if (issuer === 'distributor') assert.equal(env.key_id, sha(raw).slice(0, 16))
  const key = createPublicKey({ format: 'jwk', key: {
    kty: 'OKP', crv: 'Ed25519', x: raw.toString('base64url')
  } })
  const payload = Buffer.from(env.payload, 'base64')
  assert(verify(null, payload, key, Buffer.from(env.signature, 'base64')), issuer + ' 签名无效')
  if (digest !== undefined) assert.equal(sha(payload), digest)
  return parse(payload)
}

const meta = path => get(center + path, 32 * 1024 * 1024)
const catalog = signed(await meta('projects.json'), 'distributor')
assert.match(catalog.nodes_sha256, /^[a-f0-9]{64}$/)
const nodes = signed(await meta('nodes.json'), 'distributor', catalog.nodes_sha256)
assert.equal(nodes.revision, catalog.revision)
const ref = catalog.projects.find(p => p.id === id && p.enabled)?.latest
assert(ref && ref.project === id, '项目未发布')
assert.match(ref.sha256, /^[a-f0-9]{64}$/)
assert.match(ref.path, /^projects\/[a-z0-9-]+\/[a-z0-9~][a-z0-9~._+-]*\/r[1-9][0-9]*\.json$/)
const dir = ref.path.slice(0, ref.path.lastIndexOf('/') + 1)
assert.equal(ref.path, 'projects/' + id + '/' + dir.split('/')[2] + '/r' + ref.revision + '.json')
const node = nodes.nodes.find(n => n.id === nodeId && n.enabled && n.projects.includes(id))
assert.equal(node?.endpoints.dual, permitted[nodeId], '入口未登记或已变更')
const root = node.endpoints.dual + '/'
const status = parse(await get(root + 'status.json', 1024 * 1024))
assert.equal(status.id, nodeId)
for (const k of ['project', 'version', 'revision', 'sha256', 'path'])
  assert.equal(status.projects?.[id]?.[k], ref[k], '节点未就绪或版本不匹配')
// Prefer the selected node for the large manifest. Both copies must match the
// exact digest pinned by the signed catalog, even when one endpoint is stale.
let rawManifest
try {
  rawManifest = await get(root + dir + 'manifest.json', 32 * 1024 * 1024)
} catch {
  console.warn('节点清单读取失败，改用中心同修订清单')
  rawManifest = await meta(ref.path)
}
const manifest = signed(rawManifest, 'distributor', ref.sha256)
for (const k of ['project', 'version', 'revision']) assert.equal(manifest[k], ref[k])

async function file(name, business) {
  const f = manifest.files.find(item => item.path === name)
  assert(f, '清单缺少 ' + name)
  if (business) {
    assert.equal(f.size, business.size)
    assert.equal(f.sha256, business.sha256)
  }
  const url = root + dir + name
  const bytes = await get(url, f.size)
  assert.equal(bytes.length, f.size)
  assert.equal(sha(bytes), f.sha256)
  console.log(url, f.size, f.sha256)
  return bytes
}

if (id === 'toolbox') {
  const release = signed(await file('update.json'), 'toolbox')
  assert.equal('v' + release.version, ref.version)
  assert.equal(release.url, 'https://github.com/jesongit/planet-toolbox/releases/download/' + ref.version + '/toolbox.exe')
  await file('toolbox.exe', release)
} else {
  const entry = signed(await file('planet-data.json'), 'data')
  assert.equal('data-' + entry.sequence, ref.version)
  assert.equal(entry.packages.name, 'index-packages.json')
  const index = parse(await file('index-packages.json', entry.packages))
  assert.equal(index.files['data.zip'].name, 'data.zip')
  await file('data.zip', index.files['data.zip'])
}
console.log('分发签名、业务签名、版本和文件校验通过', nodeId, id, ref.version)
