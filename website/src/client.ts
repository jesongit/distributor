import { ApiError, pages } from "./pages-session"
export { ApiError }
export async function api(action: string, data?: unknown) {
  if (pages)
    return (await import("./operations")).operation(action, data as Record<string, any>)
  const res = await fetch("/api/admin/" + action, {
    method: data ? "POST" : "GET",
    headers: { "content-type": "application/json", "x-distributor": "1" },
    body: data ? JSON.stringify(data) : undefined,
    cache: "no-store",
  })
  const result = await res
    .json()
    .catch(() => ({ error: "管理 API 不可用，请检查 Access 登录及部署配置" }))
  if (!res.ok || result.error)
    throw new ApiError(result.error || "管理请求失败", res.status)
  return result
}
export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    return "已复制"
  } catch {
    return "无法写入剪贴板，请手动复制"
  }
}
