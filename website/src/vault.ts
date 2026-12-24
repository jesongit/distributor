// Encrypt only on explicit opt-in. The password and derived key are never stored.
const encoder = new TextEncoder()
const encode = (b: Uint8Array) => btoa(String.fromCharCode(...b))
const decode = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
async function key(password: string, salt: Uint8Array<ArrayBuffer>) {
  const material = await crypto.subtle.importKey(
    "raw",
    encoder.encode(password),
    "PBKDF2",
    false,
    ["deriveKey"],
  )
  return crypto.subtle.deriveKey(
    { name: "PBKDF2", salt, iterations: 600000, hash: "SHA-256" },
    material,
    { name: "AES-GCM", length: 256 },
    false,
    ["encrypt", "decrypt"],
  )
}
export async function seal(token: string, password: string, scope: string) {
  if (password.length < 10) throw Error("本地密码至少需要 10 个字符")
  const salt = crypto.getRandomValues(new Uint8Array(16))
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const cipher = await crypto.subtle.encrypt(
    { name: "AES-GCM", iv, additionalData: encoder.encode(scope) },
    await key(password, salt),
    encoder.encode(token),
  )
  return JSON.stringify({
    v: 1,
    s: encode(salt),
    iv: encode(iv),
    data: encode(new Uint8Array(cipher)),
  })
}
export async function unseal(value: string, password: string, scope: string) {
  try {
    if (value.length > 2048) throw Error()
    const data = JSON.parse(value)
    const salt = decode(data.s),
      iv = decode(data.iv)
    if (data.v !== 1 || salt.length !== 16 || iv.length !== 12) throw Error()
    const plain = await crypto.subtle.decrypt(
      { name: "AES-GCM", iv, additionalData: encoder.encode(scope) },
      await key(password, salt),
      decode(data.data),
    )
    return new TextDecoder().decode(plain)
  } catch {
    throw Error("密码不正确或本地记录已损坏。可忘记令牌后重新连接。")
  }
}
