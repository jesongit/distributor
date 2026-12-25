import { execFileSync } from "node:child_process"
import { generateKeyPairSync, createHash } from "node:crypto"
import { readFileSync, mkdirSync, writeFileSync, mkdtempSync, rmSync } from "node:fs"
import { join, resolve } from "node:path"
import { createServer } from "node:http"
import { setTimeout as delay } from "node:timers/promises"
import assert from "node:assert/strict"
const work = mkdtempSync(resolve("out/docker-")),
  id = "dist-test-" + process.pid
const { privateKey, publicKey } = generateKeyPairSync("ed25519")
const pub = publicKey.export({ format: "jwk" }).x
const url = "http://127.0.0.1:18782",
  env = {
    ...process.env,
    DIST_CONFIG: join(work, "agent.yaml"),
    DIST_PORT: "18783",
    DIST_SIGN_SEED: Buffer.from(
      privateKey.export({ format: "jwk" }).d,
      "base64url",
    ).toString("base64"),
    DIST_HOSTS: "127.0.0.1",
  }
const docker = (...args) =>
  execFileSync("docker", args, { encoding: "utf8", timeout: 90000 }).trim()
const compose = (...args) =>
  execFileSync("docker", ["compose", "-p", id, ...args], {
    env: {
      ...process.env,
      DIST_CONFIG: env.DIST_CONFIG,
      DIST_PORT: env.DIST_PORT,
    },
    encoding: "utf8",
    timeout: 90000,
  }).trim()
const file = Buffer.from("docker fixture")
const server = createServer((req, res) => res.end(file))
await new Promise((yes, no) =>
  server.once("error", no).listen(18782, "127.0.0.1", yes),
)
let started = false
try {
  for (const dir of ["projects", "nodes", "www"]) mkdirSync(join(work, dir))
  writeFileSync(
    join(work, "projects/demo.yaml"),
    JSON.stringify({
      id: "demo",
      name: "容器测试",
      enabled: true,
      source: {
        type: "http",
        url: url + "/data",
        path: "content",
        sha256: createHash("sha256").update(file).digest("hex"),
        version: "v1",
      },
    }),
  )
  writeFileSync(join(work, "www/data"), file)
  writeFileSync(
    env.DIST_CONFIG,
    JSON.stringify({
      id: "edge",
      private: true,
      projects: ["demo"],
      hosts: ["127.0.0.1"],
      roots: [url],
      test_loopback: true,
      listen4: "0.0.0.0:8080",
      listen6: "[::]:8080",
      keys: [Buffer.from(pub, "base64url").toString("base64")],
      data: "/data",
      interval_seconds: 10,
    }),
  )
  const { execFile } = await import("node:child_process")
  await new Promise((yes, no) =>
    execFile(
      resolve(
        process.platform === "win32"
          ? "out/distributor.exe"
          : "out/distributor",
      ),
      [
        "publish",
        "--test-loopback",
        "--init",
        "--registry",
        work,
        "--out",
        join(work, "www/api/v1"),
      ],
      { env },
      (err) => (err ? no(err) : yes()),
    ),
  )
  server.close()
  compose("config", "--quiet")
  compose("up", "-d", "--no-build")
  const container = compose("ps", "-q", "agent")
  docker(
    "run",
    "-d",
    "--rm",
    "--name",
    id,
    "--network",
    "container:" + container,
    "-v",
    join(work, "www") + ":/srv:ro",
    "busybox:1.37",
    "httpd",
    "-f",
    "-p",
    "127.0.0.1:18782",
    "-h",
    "/srv",
  )
  started = true
  const check = async () => {
    for (let i = 0; i < 30; i++) {
      const r = await fetch(
        "http://127.0.0.1:18783/projects/demo/v1/content",
      ).catch(() => null)
      if (r?.ok) {
        assert.deepEqual(Buffer.from(await r.arrayBuffer()), file)
        const api = "http://127.0.0.1:18783/api/v1/"
        const list = await fetch(api + "projects.json")
        if (list.ok) {
          for (const name of ["projects.json", "nodes.json", "projects/demo/latest.json", "projects/demo/v1/r1.json"]) {
            const response = name === "projects.json" ? list : await fetch(api + name)
            assert.equal(response.status, 200)
            assert.deepEqual(Buffer.from(await response.arrayBuffer()), readFileSync(join(work, "www/api/v1", name)))
          }
          return
        }
      }
      await delay(1000)
    }
    throw Error("容器未就绪")
  }
  await check()
  compose("exec", "-T", "agent", "/distributor", "health")
  compose(
    "exec",
    "-T",
    "agent",
    "/distributor",
    "health",
    "--health-url",
    "http://[::1]:8080/healthz",
  )
  docker("stop", id)
  started = false
  compose("up", "-d", "--no-build", "--force-recreate")
  await check()
  console.log("容器同步、双栈存活、离线重建通过")
} finally {
  server.close()
  console.log(compose("logs", "--tail", "5"))
  if (started) docker("stop", id)
  compose("down", "-v")
  rmSync(work, { recursive: true, force: true })
}
