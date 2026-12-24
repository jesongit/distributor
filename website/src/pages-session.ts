import { ref } from "vue"
import { seal, unseal } from "./vault"

export const repository = import.meta.env?.PUBLIC_REPO || "jesongit/distributor"
export const pages = import.meta.env?.PUBLIC_STATIC_ONLY === "true"
export const actor = ref("")
export const promptFor = ref("")
export const remembered = ref(false)
export const checking = ref(false)
export const problem = ref("")
const slot = "distributor:github:v1:" + repository
let session: { token: string; controller: AbortController } | undefined
let attempt: AbortController | undefined
let pending: ((value: boolean) => void) | undefined
let timer: number | undefined
const scope = () => location.origin + ":" + slot
const read = () => {
  try {
    return localStorage.getItem(slot)
  } catch {
    return null
  }
}

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message)
  }
}

export function dismiss() {
  attempt?.abort()
  attempt = undefined
  checking.value = false
  promptFor.value = ""
  problem.value = ""
  pending?.(false)
  pending = undefined
}
export function lock() {
  dismiss()
  clearTimeout(timer)
  session?.controller.abort()
  actor.value = ""
  session = undefined
}
export function forget() {
  try {
    localStorage.removeItem(slot)
  } catch {
    problem.value = "请在浏览器中清除此网站的数据"
    return
  }
  remembered.value = false
  lock()
}
function activity() {
  if (!session) return
  clearTimeout(timer)
  timer = window.setTimeout(lock, 15 * 60 * 1000)
}
export function startSession() {
  remembered.value = !!read()
  window.addEventListener("pagehide", lock)
  window.addEventListener("keydown", activity)
  window.addEventListener("pointerdown", activity)
  window.addEventListener("storage", onStorage)
  return () => {
    lock()
    window.removeEventListener("pagehide", lock)
    window.removeEventListener("keydown", activity)
    window.removeEventListener("pointerdown", activity)
    window.removeEventListener("storage", onStorage)
  }
}
function onStorage(e: StorageEvent) {
  if (!e.key || e.key === slot) {
    lock()
    remembered.value = !!read()
  }
}

export async function authorize(label: string) {
  if (session) return
  if (pending) throw new ApiError("请先完成当前操作", 409)
  if (!window.isSecureContext || window.self !== window.top)
    throw new ApiError("请直接在独立 HTTPS 页面打开后台", 403)
  remembered.value = !!read()
  problem.value = ""
  promptFor.value = label
  const ok = await new Promise<boolean>((resolve) => {
    pending = resolve
  })
  if (!ok) throw new ApiError("操作已取消，未写入仓库", 0)
}

export async function connect(token: string, password: string, remember: boolean) {
  if (!pending || checking.value) return
  checking.value = true
  problem.value = ""
  const controller = (attempt = new AbortController())
  try {
    const saved = remembered.value ? read() : null
    if (remembered.value && !saved)
      throw new ApiError("无法读取本机授权，请取消后重新连接", 400)
    if (saved) token = await unseal(saved, password, scope())
    if (!/^(?:github_pat_[a-zA-Z0-9_]{30,240}|ghp_[a-zA-Z0-9]{36})$/.test(token))
      throw new ApiError("请核对 GitHub 个人访问令牌是否完整", 400)
    if (!saved && remember && password.length < 10)
      throw new ApiError("本地密码至少需要 10 个字符", 400)
    const candidate = { token, controller }
    const user = await request("/user", "GET", undefined, candidate)
    const info = await request("/repos/" + repository, "GET", undefined, candidate)
    if (
      !user.login ||
      !info.permissions?.push ||
      info.full_name?.toLowerCase() !== repository.toLowerCase()
    )
      throw new ApiError("当前账号没有此仓库的写入权限，请核对仓库和令牌授权", 403)
    if (!saved && remember) {
      const encrypted = await seal(token, password, scope())
      if (controller.signal.aborted) return
      try {
        localStorage.setItem(slot, encrypted)
      } catch {
        throw new ApiError("无法保存到此浏览器，请取消勾选后重试", 400)
      }
      remembered.value = true
    }
    if (controller.signal.aborted) return
    session = candidate
    actor.value = user.login
    activity()
    pending?.(true)
    pending = undefined
    promptFor.value = ""
  } catch (e) {
    if (!controller.signal.aborted)
      problem.value =
        e instanceof ApiError || (remembered.value && e instanceof Error)
          ? e.message
          : "连接失败，请检查网络后重试"
  } finally {
    if (attempt === controller) {
      attempt = undefined
      checking.value = false
    }
  }
}

async function request(
  path: string,
  method: string,
  body: unknown,
  auth?: typeof session,
): Promise<any> {
  if (!auth && method !== "GET") throw new ApiError("请先连接 GitHub", 401)
  let r: Response
  try {
    r = await fetch("https://api.github.com" + path, {
      method,
      redirect: "error",
      credentials: "omit",
      referrerPolicy: "no-referrer",
      cache: "no-store",
      signal: AbortSignal.any([
        AbortSignal.timeout(15000),
        ...(auth ? [auth.controller.signal] : []),
      ]),
      headers: {
        Accept: "application/vnd.github+json",
        ...(auth ? { Authorization: "Bearer " + auth.token } : {}),
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new ApiError("GitHub 请求中断。提交时遇到此提示，请先检查变更记录。", 502)
  }
  if (!r.ok) {
    if (r.status === 401 && session && session === auth) lock()
    throw new ApiError(
      r.status === 401
        ? "令牌无效或已过期，请重新连接"
        : r.status === 409 || r.status === 422
          ? "提交冲突或分支规则拒绝了写入，请核对 main 最新版本"
          : r.status === 403 || r.status === 404
            ? path.endsWith("/dispatches")
              ? "提交任务需要此仓库的 Actions 读写权限，请检查令牌设置"
              : method !== "GET"
                ? "请确认令牌已选中此仓库、Contents 可读写，且允许直接提交 main"
                : "请检查 GitHub 限额、分支规则和令牌的仓库权限"
            : "GitHub 请求失败（" + r.status + "）",
      r.status === 422 ? 409 : r.status,
    )
  }
  return r.status === 204 ? {} : r.json()
}

// Capture the same session for every step of a save. A lock aborts pending calls.
export function requests() {
  const auth = session
  return (path: string, method = "GET", body?: unknown) => {
    if (
      !/^[-A-Za-z0-9]+\/[A-Za-z0-9._-]+$/.test(repository) ||
      repository.endsWith(".") ||
      !path.startsWith("/") ||
      path.includes("..") ||
      /[\\#%]/.test(path)
    )
      throw new ApiError("仓库路径无效", 400)
    return request("/repos/" + repository + path, method, body, auth)
  }
}
