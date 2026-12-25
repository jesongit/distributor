// Node.js 22+，按顺序添加参数即可查看目录、节点、文件并校验下载。
// node examples/download.mjs [项目ID [已批准的HTTPS节点入口或 github [文件相对路径]]]
import assert from 'node:assert/strict'
import { createHash, createPublicKey, verify } from 'node:crypto'

// 初次连接使用官网或自选入口。node examples/download.mjs --entries 输出当前入口配置。
const config = process.env.DIST_BOOTSTRAP?.trim() || 'https://cdn.pid.im'
const entries = config.startsWith('{') ? JSON.parse(config).bootstrap : config.split(',')
assert(Array.isArray(entries) && entries.every(s => typeof s === 'string'), '请提供入口地址或 bootstrap 配置')
const roots = [...new Set(entries.map(s => s.trim()).filter(Boolean))]
const rawKey = Buffer.from('1F/dBB/QXKyfeOp6SrMnNMTTJ6qXBg2L6SdBTkp8OmQ=', 'base64')
const key = createPublicKey({ format: 'jwk', key: {
  kty: 'OKP', crv: 'Ed25519', x: rawKey.toString('base64url')
} })
const sha = bytes => createHash('sha256').update(bytes).digest('hex')
const parse = bytes => JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
const trim = url => url.replace(/\/+$/, '')

async function get(url, limit = 32 * 1024 * 1024, timeout = 45000, release = false) {
  assert(Number.isSafeInteger(limit) && limit >= 0 && limit <= 64 * 1024 * 1024, '超出示例大小限制')
  const signal = AbortSignal.timeout(timeout)
  let response = await fetch(url, { redirect: release ? 'manual' : 'error', signal, credentials: 'omit' })
  if (release && [301, 302, 303, 307, 308].includes(response.status)) {
    await response.body?.cancel()
    const target = new URL(response.headers.get('location'))
    assert(target.protocol === 'https:' && !target.username && !target.password && !target.port &&
      ['release-assets.githubusercontent.com', 'objects.githubusercontent.com'].includes(target.hostname),
      '非预期的 GitHub 附件地址')
    response = await fetch(target, { redirect: 'error', signal, credentials: 'omit' })
  }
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

async function discover(root) {
  const entry = new URL(root)
  assert(entry.protocol === 'https:' && !entry.username && !entry.password && !entry.search && !entry.hash)
  const center = trim(entry.href) + '/api/v1/'
  const [raw, peers] = await Promise.all(['projects.json', 'nodes.json'].map(
    name => get(center + name, undefined, 6000)))
  const catalog = signed(raw)
  assert(Number.isSafeInteger(catalog.revision) && catalog.revision > 0)
  assert.match(catalog.nodes_sha256, /^[a-f0-9]{64}$/)
  const nodes = signed(peers, catalog.nodes_sha256)
  assert.equal(nodes.family, 'all')
  assert.equal(nodes.revision, catalog.revision, '目录正在切换，请重试')
  return { catalog, nodes, center, digest: sha(Buffer.from(parse(raw).payload, 'base64')) }
}

function releaseURL(file) {
  if (file.archive) return
  return file.sources.find(url =>
    /^https:\/\/github\.com\/[a-zA-Z0-9-]+\/[\w.-]+\/releases\/download\/[^/?#\\\s]+\/[^/?#\\\s]+$/.test(url) &&
    url.split('/').slice(3).every(part => {
      const value = decodeURIComponent(part)
      return value !== '.' && value !== '..' && !/[\\/\x00-\x1f]/.test(value)
    }))
}

async function main(id, endpoint, path) {
  const attempts = await Promise.allSettled(roots.map(discover))
  const valid = attempts.filter(a => a.status === 'fulfilled').map(a => a.value)
    .sort((a, b) => b.catalog.revision - a.catalog.revision)
  assert(valid.length, '没有可用的签名目录，请检查网络或指定 DIST_BOOTSTRAP')
  const { catalog, nodes, center, digest } = valid[0]
  assert(valid.every(a => a.catalog.revision !== catalog.revision || a.digest === digest),
    '同一修订出现不同目录，拒绝更新')
  if (id === '--entries') {
    const entries = new Set()
    const add = value => {
      if (!value) return
      try {
        const u = new URL(value)
        if (u.protocol === 'https:' && !u.username && !u.password && !u.search && !u.hash)
          entries.add(trim(u.href))
      } catch { /* 跳过无效地址 */ }
    }
    // 保留本次已验证的初始地址，节点以当前目录为准。
    add(center.slice(0, -'api/v1/'.length))
    for (const n of nodes.nodes.filter(n => n.enabled).sort((a,b) => a.priority - b.priority)) {
      const ep = n.endpoints
      if (n.type === 'github') add(ep.raw)
      else if (n.type === 'agent' || n.type === 's3') [ep.dual, ep.ipv4, ep.ipv6].forEach(add)
    }
    console.log(JSON.stringify({ bootstrap: [...entries] }, null, 2))
    return
  }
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
  const sources = nodes.nodes.filter(n => n.enabled && n.projects.includes(id))
  const github = sources.find(n => n.type === 'github')
  const candidates = sources
    .filter(n => n.type !== 'github')
    .sort((a, b) => a.priority - b.priority)
    .flatMap(n => Object.values(n.endpoints)
      .filter(url => url?.startsWith('https://'))
      .map(url => ({ id: n.id, root: trim(url) + '/' })))
  if (!endpoint) {
    for (const node of candidates) console.log(node.id, node.root)
    if (github) console.log("github", github.name, "原始附件", github.endpoints.raw || "")
    return
  }
  // GitHub Raw 只提供目录，没有镜像状态接口。原始附件由签名清单决定。
  const native = endpoint === 'github' || endpoint === '@github'
  const node = candidates.find(n => n.root === trim(endpoint) + '/')
  let bytes
  if (native) {
    assert(github, '该项目没有绑定 GitHub 来源')
    bytes = await get(center + ref.path)
  } else {
    assert(node, '入口未登记或未绑定此项目')
    const status = parse(await get(node.root + 'status.json'))
    assert.equal(status.id, node.id)
    for (const k of ['project', 'version', 'revision', 'sha256', 'path'])
      assert.equal(status.projects?.[id]?.[k], ref[k], '节点未就绪，请换用其他入口')
    try {
      bytes = await get(node.root + dir + 'manifest.json')
    } catch {
      console.warn('节点清单读取失败，尝试目录入口的同一修订')
      bytes = await get(center + ref.path)
    }
  }
  const manifest = signed(bytes, ref.sha256)
  for (const k of ['project', 'version', 'revision']) assert.equal(manifest[k], ref[k])
  if (!path) {
    for (const file of manifest.files) if (!native || releaseURL(file)) console.log(file.path, file.size)
    return
  }
  const file = manifest.files.find(f => f.path === path)
  assert(file, '该版本未分发此文件')
  const segments = file.path.split('/')
  assert(segments.every(s => s && !s.startsWith('.') && !s.includes('\\')), '非法路径')
  const url = native ? releaseURL(file) : node.root + dir + segments.map(encodeURIComponent).join('/')
  assert(url, '该文件没有 GitHub 原始附件直链，请改用就绪镜像')
  const content = await get(url, file.size, 45000, native)
  assert.equal(content.length, file.size)
  assert.equal(sha(content), file.sha256, '文件摘要不符')
  console.log('校验通过', id, ref.version, ref.revision, url, file.size, file.sha256)
}

await main(...process.argv.slice(2))
