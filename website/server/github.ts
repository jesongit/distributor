import {
  type Env,
  type Snapshot,
  type Repo,
  type PR,
  type Details,
  fail,
} from "./api"
import { validPath, type Files } from "../src/config"
const enc = new TextEncoder()
const decode = (s: string) =>
  new TextDecoder().decode(Uint8Array.from(atob(s), (c) => c.charCodeAt(0)))
const hex = (b: ArrayBuffer) =>
  Array.from(new Uint8Array(b), (v) => v.toString(16).padStart(2, "0")).join("")
export class GitHub implements Repo {
  constructor(private env: Env) {}
  async call(path: string, method = "GET", body?: any): Promise<any> {
    const { GH_TOKEN, REPO } = this.env
    if (!GH_TOKEN || !/^[-\w.]+\/[-\w.]+$/.test(REPO))
      return fail(503, "GitHub 未配置")
    const r = await fetch("https://api.github.com/repos/" + REPO + path, {
      method,
      redirect: "error",
      headers: {
        Authorization: "Bearer " + GH_TOKEN,
        "User-Agent": "distributor-pages",
        "Content-Type": "application/json",
        Accept: "application/vnd.github+json",
      },
      body: body ? JSON.stringify(body) : undefined,
    })
    if (!r.ok)
      return fail(
        r.status === 422 ? 409 : r.status,
        r.status === 403
          ? "GitHub 拒绝，请检查仓库授权、分支规则和限额"
          : "GitHub 请求失败 " + r.status,
      )
    return r.status === 204 ? {} : r.json()
  }
  async snapshot(ref = "main") {
    if (ref !== "main" && !/^[a-f0-9]{40}$/.test(ref))
      return fail(400, "无效修订")
    const commit = await this.call("/commits/" + ref)
    const tree = await this.call(
      "/git/trees/" + commit.commit.tree.sha + "?recursive=1",
    )
    if (tree.truncated) return fail(413, "仓库目录过大")
    const files: Files = {}
    const list = tree.tree.filter((v: any) => validPath(v.path))
    for (let i = 0; i < list.length; i += 5)
      await Promise.all(
        list.slice(i, i + 5).map(async (v: any) => {
          if (v.type !== "blob" || v.mode !== "100644" || v.size > 65536)
            return fail(422, "注册表包含不支持的文件")
          files[v.path] = decode(
            (await this.call("/git/blobs/" + v.sha)).content,
          )
        }),
      )
    return { base: commit.sha, files }
  }
  summary(p: any): PR {
    return {
      number: p.number,
      head: p.head.sha,
      branch: p.head.ref,
      base: p.base.sha,
      state: p.merged_at ? "merged" : p.state,
      actor: p.user.login,
      time: p.created_at,
      url: p.html_url,
    }
  }
  async overview() {
    const [info, prs, runs] = await Promise.all([
      this.call(""),
      this.call("/pulls?state=all&per_page=30"),
      this.call("/actions/workflows/publish.yml/runs?per_page=20"),
    ])
    return {
      permissions: info.permissions,
      prs: prs
        .filter((p: any) => p.head.ref.startsWith("distributor/"))
        .map((p: any) => this.summary(p)),
      runs: runs.workflow_runs.map((r: any) => ({
        id: r.id,
        title: r.display_title,
        time: r.created_at,
        status: r.conclusion || r.status,
        url: r.html_url,
        sha: r.head_sha,
      })),
    }
  }
  // 用仅服务端可用的密钥绑定分支、父提交和树，拒绝外部伪造或追加提交。
  async proof(text: string) {
    const key = await crypto.subtle.importKey(
      "raw",
      enc.encode(this.env.GH_TOKEN),
      { name: "HMAC", hash: "SHA-256" },
      false,
      ["sign"],
    )
    return hex(
      await crypto.subtle.sign(
        "HMAC",
        key,
        enc.encode("distributor/v1/" + text),
      ),
    )
  }
  async create(s: Snapshot, changes: Files, actor: string) {
    const tree = await this.call("/git/trees", "POST", {
      base_tree: (await this.call("/git/commits/" + s.base)).tree.sha,
      tree: Object.keys(changes)
        .sort()
        .map((path) => ({
          path,
          mode: "100644",
          type: "blob",
          content: changes[path],
        })),
    })
    const branch =
      "distributor/" +
      (await this.proof(s.base + tree.sha + actor)).slice(0, 32)
    const find = async () =>
      (
        await this.call(
          "/pulls?state=all&head=" +
            encodeURIComponent(this.env.REPO.split("/")[0] + ":" + branch),
        )
      )[0]
    const found = await find()
    if (found) return this.summary(found)
    const commit = await this.call("/git/commits", "POST", {
      message: "配置变更 · " + actor,
      tree: tree.sha,
      parents: [s.base],
    })
    if ((await this.call("/commits/main")).sha !== s.base)
      return fail(409, "main 已变化")
    try {
      await this.call("/git/refs", "POST", {
        ref: "refs/heads/" + branch,
        sha: commit.sha,
      })
    } catch (e) {
      const old = await this.call("/commits/" + branch).then((r) => ({
        ...r.commit,
        parents: r.parents,
      }))
      if (
        old.tree.sha !== tree.sha ||
        old.parents[0]?.sha !== s.base ||
        old.message !== commit.message
      )
        throw e
    }
    try {
      return this.summary(
        await this.call("/pulls", "POST", {
          head: branch,
          base: "main",
          title: "登记变更 · " + actor,
          body: "请核对配置、允许主机和附件规则。",
        }),
      )
    } catch (e) {
      const retry = await find()
      if (retry) return this.summary(retry)
      throw e
    }
  }
  async details(number: number): Promise<Details> {
    const root = "/pulls/" + number,
      p = await this.call(root)
    if (
      p.head.repo?.full_name !== this.env.REPO ||
      p.base.ref !== "main" ||
      !/^distributor\/[a-f0-9]{32}$/.test(p.head.ref)
    )
      return fail(403, "非本系统 PR")
    const head = p.head.sha
    const [commit, files, reviews, checks] = await Promise.all([
      this.call("/git/commits/" + head),
      this.call(root + "/files?per_page=100"),
      this.call(root + "/reviews?per_page=100"),
      this.call("/commits/" + head + "/check-runs?per_page=100"),
    ])
    const base = commit.parents[0].sha,
      actor = commit.message.split(" · ")[1] || ""
    const verified =
      commit.parents.length === 1 &&
      files.length === p.changed_files &&
      files.every(
        (f: any) =>
          validPath(f.filename) && ["added", "modified"].includes(f.status),
      ) &&
      "distributor/" +
        (await this.proof(base + commit.tree.sha + actor)).slice(0, 32) ===
        p.head.ref
    if (!verified) return fail(403, "提交来源或变更范围不可信")
    const decisions = new Map<string, string>()
    for (const review of reviews)
      if (
        review.commit_id === head &&
        review.user.login !== p.user.login &&
        review.state !== "COMMENTED"
      )
        decisions.set(review.user.login, review.state)
    const passed =
      checks.total_count === checks.check_runs.length &&
      checks.check_runs.some(
        (x: any) => x.name === "validate" && x.app?.slug === "github-actions",
      ) &&
      checks.check_runs.every((x: any) => x.conclusion === "success")
    return {
      ...this.summary(p),
      actor,
      base,
      verified,
      passed,
      approved:
        reviews.length < 100 &&
        [...decisions.values()].includes("APPROVED") &&
        ![...decisions.values()].includes("CHANGES_REQUESTED"),
      diff: files
        .map(
          (f: any) =>
            f.filename + "\n" + (f.patch || "差异过长，请在 GitHub 查看"),
        )
        .join("\n"),
      changed: files.map((f: any) => f.filename),
    }
  }
  async merge(pr: Details, actor: string) {
    const r = await this.call("/pulls/" + pr.number + "/merge", "PUT", {
      sha: pr.head,
      merge_method: "squash",
      commit_title: "合并 #" + pr.number + " · " + actor,
    })
    if (!r.merged) return fail(409, "仓库拒绝合并，请检查审查和分支规则")
  }
  async dispatch(project: string, action: string, id: string) {
    await this.call("/actions/workflows/publish.yml/dispatches", "POST", {
      ref: "main",
      inputs: { project, action, request_id: id },
    })
  }
}
