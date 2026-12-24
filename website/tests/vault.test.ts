import { test } from "node:test"
import assert from "node:assert/strict"
import { seal, unseal } from "../src/vault"
test("浏览器令牌加密、随机化、密码和站点隔离", async () => {
  const value = "test-only-value"
  const password = "example-local-password"
  const a = await seal(value, password, "one")
  assert.ok(!a.includes(value) && !a.includes(password))
  assert.notEqual(a, await seal(value, password, "one"))
  assert.equal(await unseal(a, password, "one"), value)
  await assert.rejects(unseal(a, password, "two"))
  await assert.rejects(unseal(a, password + "2", "one"))
  await assert.rejects(unseal("{}", password, "one"))
  await assert.rejects(seal(value, "short", "one"))
})
