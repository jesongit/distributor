import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import { readFileSync, writeFileSync } from "node:fs"
import { join } from "node:path"
const dir = join(process.argv[2] || "dist", "admin")
const git = (...args) => execFileSync("git", args, { cwd: "..", encoding: "utf8" })
const base = git("rev-parse", "HEAD").trim()
const files = {},
  blobs = {}
for (const entry of git("ls-tree", "-r", base, "--", "registry").split("\n")) {
  const match =
    /^100644 blob ([a-f0-9]{40})\t(registry\/(?:nodes|projects)\/[a-z][a-z0-9-]{0,47}\.yaml)$/.exec(
      entry,
    )
  if (!match) continue
  const [, id, name] = match
  files[name] = git("cat-file", "blob", id)
  blobs[name] = id
}
writeFileSync(join(dir, "registry.json"), JSON.stringify({ base, files, blobs }))
const path = join(dir, "index.html")
const html = readFileSync(path, "utf8")
const hashes = [...html.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/gi)]
  .filter((m) => m[1])
  .map((m) => "'sha256-" + createHash("sha256").update(m[1]).digest("base64") + "'")
const origins = (process.env.PUBLIC_DIST_HOSTS || "")
  .split(",")
  .filter((h) => /^[a-z0-9.-]+$/i.test(h))
  .map((h) => "https://" + h)
const csp = [
  "default-src 'none'",
  "script-src 'self' " + hashes.join(" "),
  "style-src 'self' 'unsafe-inline'",
  "connect-src 'self' https://api.github.com " + origins.join(" "),
  "img-src 'self' data:",
  "font-src 'self'",
  "base-uri 'none'",
  "form-action 'none'",
  "object-src 'none'",
].join("; ")
if (!html.includes("<head>") || !hashes.length) throw Error("Check admin script policy")
writeFileSync(
  path,
  html.replace(
    "<head>",
    '<head><meta name="referrer" content="no-referrer"><meta http-equiv="Content-Security-Policy" content="' +
      csp +
      '">',
  ),
)
