import { base, digest, metadata, releaseAsset } from "./catalog"
import type { Config } from "./config"

// Keep the order of the manifest for ties. A direct package outranks metadata and ZIP members.
export function downloadSummary(project: Config, manifest: Config) {
  const ref = project.latest
  if (
    manifest.project !== project.id ||
    manifest.version !== ref.version ||
    manifest.revision !== ref.revision ||
    !Array.isArray(manifest.files)
  )
    throw Error("版本不匹配")
  const rank = (file: Config) => {
    if (file.archive) return 0
    if (file.group === "metadata") return 1
    if (file.group === "installer") return 6
    if (file.path.split(".")[0] === project.id) return 5
    if (/\.(exe|dmg|msi|apk|deb|rpm|appimage|pkg|zip|7z|tar\.gz)$/i.test(file.path)) return 4
    return 2
  }
  let main: Config | undefined, original: Config | undefined
  for (const file of manifest.files as Config[]) {
    if (!main || rank(file) > rank(main)) main = file
    if ((!original || rank(file) > rank(original)) && releaseAsset(file)) original = file
  }
  return { sha256: ref.sha256, count: manifest.files.length, main, original }
}

export function downloadURL(endpoint: string, ref: Config, file: Config) {
  if (ref.protocol === 2) {
    if (!/^[a-z][a-z0-9-]{0,47}$/.test(ref.project) || !/^[0-9a-f]{64}$/.test(file.sha256)) return ""
    return endpoint.replace(/\/+$/, "") + "/v2/objects/" + ref.project + "/sha256/" + file.sha256.slice(0, 2) + "/" + file.sha256
  }
  const dir = ref.path.split("/").slice(0, -1)
  const parts = [...dir, ...file.path.split("/")]
  if (parts.some((p) => !p || p.startsWith(".") || p.includes("\\"))) return ""
  return endpoint.replace(/\/+$/, "") + "/" + parts.map(encodeURIComponent).join("/")
}

export async function fileIndexV2(project: Config) {
  const ref = project.latest
  const prefix = "projects/" + project.id + "/"
  if (!/^[a-z][a-z0-9-]{0,47}$/.test(project.id) || !Number.isSafeInteger(ref.revision) ||
      ref.path !== prefix + "releases/" + ref.revision + ".json") throw Error("无效的 v2 引用")
  const release = await metadata(ref.path, 2, ref.sha256)
  if (release.kind !== "release" || release.protocol !== 2 || release.project !== project.id ||
      release.version !== ref.version || release.revision !== ref.revision) throw Error("版本不匹配")
  const queue = release.groups.flatMap((g: Config) => g.indexes.map((part: Config) => ({group:g.id, part})))
  const files: Config[] = []
  await Promise.all(Array.from({length: 4}, async () => {
    while (queue.length) {
      const {group, part} = queue.pop()
      if (!/^[a-f0-9]{64}$/.test(part.sha256) || !(part.size > 0 && part.size <= 524288)) throw Error("分片引用无效")
      const r = await fetch(base + "api/v2/" + prefix + "index/" + part.sha256 + ".json", {redirect:"error"})
      if (!r.ok) throw Error("无法读取文件索引")
      const bytes = await r.arrayBuffer()
      if (bytes.byteLength !== part.size || await digest(bytes) !== part.sha256) throw Error("分片校验失败")
      for (const row of JSON.parse(new TextDecoder().decode(bytes))) files.push({...row, group})
    }
  }))
  files.sort((a,b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0)
  return {...release, files}
}
