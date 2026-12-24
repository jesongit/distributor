import { existsSync, unlinkSync } from "node:fs"
import { local } from "./local"
const demo = await local()
console.log(
  "公开目录",
  demo.url,
  "管理员登录",
  demo.url + "/login",
  "节点",
  demo.edge + "/status.json",
)
console.log("样例", demo.url + "/fixture/catalog.json", demo.repo.hash)
for (const event of ["SIGINT", "SIGTERM"])
  process.once(event, async () => {
    await demo.close()
    process.exit(0)
  })
const sentinel = "../out/stop-demo"
setInterval(async () => {
  if (existsSync(sentinel)) {
    unlinkSync(sentinel)
    await demo.close()
    process.exit(0)
  }
}, 1000)
