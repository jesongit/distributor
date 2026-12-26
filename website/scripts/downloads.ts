// Build small home-page cards from the same verified snapshot as the Pages API.
// The complete manifest is only needed when browsing individual files.
import { existsSync, readFileSync, writeFileSync } from "node:fs"
import { join } from "node:path"
import { createHash } from "node:crypto"
import { downloadSummary } from "../src/downloads"
import type { Config } from "../src/config"

const dir = process.argv[2] || "dist"
function read(path: string, digest?: string, protocol = "v1") {
  const env = JSON.parse(readFileSync(join(dir, "api", protocol, path), "utf8"))
  const payload = Buffer.from(env.payload, "base64")
  if (digest && createHash("sha256").update(payload).digest("hex") !== digest)
    throw Error("清单摘要不匹配 " + path)
  return JSON.parse(payload.toString("utf8"))
}
const entries = read("projects.json")
  .projects.filter((p: Config) => p.enabled && p.latest)
  .map((p: Config) => [p.id, downloadSummary(p, read(p.latest.path, p.latest.sha256))])
const summaries = Object.fromEntries(entries)
if (existsSync(join(dir, "api/v2/catalog.json"))) {
  const catalog = read("catalog.json", undefined, "v2")
  for (const p of catalog.projects) {
    const release = read(p.latest.path, p.latest.sha256, "v2")
    const files: Config[] = []
    for (const group of release.groups) {
      for (const part of group.indexes) {
        const data = readFileSync(join(dir, "api/v2/projects", p.id, "index", part.sha256 + ".json"))
        if (data.length !== part.size || createHash("sha256").update(data).digest("hex") !== part.sha256)
          throw Error("v2 文件分片不匹配")
        for (const row of JSON.parse(data.toString("utf8"))) files.push({...row, group: group.id})
      }
    }
    files.sort((a,b) => a.path < b.path ? -1 : a.path > b.path ? 1 : 0)
    summaries[p.id] = downloadSummary(p, {...release, files})
  }
}
writeFileSync(join(dir, "downloads.json"), JSON.stringify(summaries))
