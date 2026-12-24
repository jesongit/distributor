// Build small home-page cards from the same verified snapshot as the Pages API.
// The complete manifest is only needed when browsing individual files.
import { readFileSync, writeFileSync } from "node:fs"
import { join } from "node:path"
import { createHash } from "node:crypto"
import { downloadSummary } from "../src/downloads"
import type { Config } from "../src/config"

const dir = process.argv[2] || "dist"
function read(path: string, digest?: string) {
  const env = JSON.parse(readFileSync(join(dir, "api/v1", path), "utf8"))
  const payload = Buffer.from(env.payload, "base64")
  if (digest && createHash("sha256").update(payload).digest("hex") !== digest)
    throw Error("清单摘要不匹配 " + path)
  return JSON.parse(payload.toString("utf8"))
}
const entries = read("projects.json")
  .projects.filter((p: Config) => p.enabled && p.latest)
  .map((p: Config) => [p.id, downloadSummary(p, read(p.latest.path, p.latest.sha256))])
writeFileSync(join(dir, "downloads.json"), JSON.stringify(Object.fromEntries(entries)))
