import { validID } from "./config"

export function suggestedID(name: string, kind: "project" | "node") {
  if (!name) return ""
  let id = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
  if (!id) return ""
  if (!/^[a-z]/.test(id) || !validID(id.slice(0, 48))) id = kind + "-" + id
  return id.slice(0, 48).replace(/-+$/, "")
}

export function repositoryName(text: string) {
  return text
    .trim()
    .replace(/^https:\/\/github\.com\//i, "")
    .replace(/\/$/, "")
    .replace(/\.git$/i, "")
}

export function nodeAddress(text: string) {
  const value = text.trim()
  if (!value) return { url: "", family: "dual", name: "" }
  let url = value
  if (!value.includes("://")) {
    const bare = value.replace(/\/$/, "")
    const ip = /^(?:\d+\.){3}\d+(:\d+)?$/.test(bare) || /^\[[\da-f:]+\](:\d+)?$/i.test(bare)
    url = ip
      ? "http://" + bare + (/^(?:[\d.]+|\[.+\]):\d+$/.test(bare) ? "" : ":8080")
      : "https://" + value
  }
  try {
    const u = new URL(url)
    const host = u.hostname
    const family = host.startsWith("[") ? "ipv6" : /^\d+(\.\d+){3}$/.test(host) ? "ipv4" : "dual"
    return { url, family, name: host }
  } catch {
    return { url, family: "dual", name: "" }
  }
}
