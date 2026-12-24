import { releaseAsset } from "./catalog"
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
  const dir = ref.path.split("/").slice(0, -1)
  const parts = [...dir, ...file.path.split("/")]
  if (parts.some((p) => !p || p.startsWith(".") || p.includes("\\"))) return ""
  return endpoint.replace(/\/+$/, "") + "/" + parts.map(encodeURIComponent).join("/")
}
