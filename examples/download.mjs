// Node.js 22+，按顺序添加参数即可查看目录、节点、文件并校验下载。
// node examples/download.mjs [项目ID [已批准的HTTPS节点入口 [文件相对路径]]]
import assert from 'node:assert/strict'
import { createHash, createPublicKey, verify } from 'node:crypto'

// 自建中心时同时替换地址和经独立渠道核对的公钥。
const center = 'https://cdn.pid.im/api/v1/'
const rawKey = Buffer.from('1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=', 'base64')
const key = createPublicKey({ format: 'jwk', key: {
  kty: 'OKP', crv: 'Ed25519', x: rawKey.toString('base64url')
} })
const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const parse = bytes => JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
const trim = url => url.replace(/\/+$/, '')

async function get(url, limit = 32 * 1024 * 1024) {
  assert(Number.isSafeInteger(limit) && limit >= 0 && limit <= 64 * 1024 * 1024, '超出示例大小限制')
  const response = await fetch(url, { redirect: 'error', signal: AbortSignal.timeout(45000) })
  assert.equal(response.status, 200, url + ' HTTP ' + response.status)
  const chunks = []
  let total = 0
  for await (const chunk of response.body) {
    total += chunk.length
    assert(total <= limit, '响应超出上限')
    chunks.push(chunk)
  }
  return Buffer.concat(chunks)
}

function signed(bytes, digest) {
  const env = parse(bytes)
  assert.equal(env.key_id, sha(rawKey).slice(0, 16))
  const payload = Buffer.from(env.payload, 'base64')
  assert(verify(null, payload, key, Buffer.from(env.signature, 'base64')), '签名无效')
  if (digest !== undefined) assert.equal(sha(payload), digest, '清单摘要不符')
  return parse(payload)
}

async function main(id, endpoint, path) {
  const catalog = signed(await get(center + 'projects.json'))
  assert.match(catalog.nodes_sha256, /^[a-f0-9]{64}$/)
  const nodes = signed(await get(center + 'nodes.json'), catalog.nodes_sha256)
  assert.equal(nodes.revision, catalog.revision, '目录正在切换，请重试')
  const projects = catalog.projects.filter(p => p.enabled && p.latest)
  if (!id) {
    for (const p of projects) console.log(p.id, p.latest.version)
    return
  }
  const ref = projects.find(p => p.id === id)?.latest
  assert(ref && ref.project === id, '找不到已发布的项目')
  assert.match(ref.sha256, /^[a-f0-9]{64}$/)
  assert.match(ref.path, /^projects\/[a-z][a-z0-9-]*\/(?:[a-z0-9][a-z0-9._+-]*|~[a-f0-9]{64})\/r[1-9][0-9]*\.json$/)
  const dir = ref.path.slice(0, ref.path.lastIndexOf('/') + 1)
  assert.equal(ref.path, 'projects/' + id + '/' + dir.split('/')[2] + '/r' + ref.revision + '.json')
  const candidates = nodes.nodes
    .filter(n => n.enabled && n.projects.includes(id))
    .sort((a, b) => a.priority - b.priority)
    .flatMap(n => Object.values(n.endpoints)
      .filter(url => url?.startsWith('https://'))
      .map(url => ({ id: n.id, root: trim(url) + '/' })))
  if (!endpoint) {
    for (const node of candidates) console.log(node.id, node.root)
    return
  }
  // 只连接调用者指定且签名目录中已登记的入口，保留子目录。
  const node = candidates.find(n => n.root === trim(endpoint) + '/')
  assert(node, '入口未登记或未绑定此项目')
  const status = parse(await get(node.root + 'status.json'))
  assert.equal(status.id, node.id)
  for (const k of ['project', 'version', 'revision', 'sha256', 'path'])
    assert.equal(status.projects?.[id]?.[k], ref[k], '节点未就绪，请换用其他入口')

  let bytes
  try {
    bytes = await get(node.root + dir + 'manifest.json')
  } catch {
    console.warn('节点清单读取失败，尝试中心的同一修订')
    bytes = await get(center + ref.path)
  }
  const manifest = signed(bytes, ref.sha256)
  for (const k of ['project', 'version', 'revision']) assert.equal(manifest[k], ref[k])
  if (!path) {
    for (const file of manifest.files) console.log(file.path, file.size)
    return
  }
  const file = manifest.files.find(f => f.path === path)
  assert(file, '该版本未分发此文件')
  const segments = file.path.split('/')
  assert(segments.every(s => s && !s.startsWith('.') && !s.includes('\\')), '非法路径')
  const url = node.root + dir + segments.map(encodeURIComponent).join('/')
  const content = await get(url, file.size)
  assert.equal(content.length, file.size)
  assert.equal(sha(content), file.sha256, '文件摘要不符')
  console.log('校验通过', id, ref.version, ref.revision, url, file.size, file.sha256)
}

await main(...process.argv.slice(2))
