<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from "vue"
import {
  Download,
  Package,
  Server,
  Activity,
  Search,
  BookOpen,
  Copy,
  Github,
  Cloud,
  Check,
  Network,
  Folder,
  LayoutGrid,
  FileText,
  X,
} from "lucide-vue-next"
import Globe from "./Globe.vue"
import DownloadLink from "./DownloadLink.vue"
import { base, catalog, metadata, releaseAsset, endpoint, labels } from "./catalog"
import { downloadSummary, downloadURL, fileIndexV2 } from "./downloads"
import type { Config } from "./config"
const props = defineProps<{ repo: string }>()
const { index, nodes, states, error, loading, refresh, probe, testing, cancel, result, elapsed } = catalog()
const size = (n: number) =>
  n >= 1e6 ? (n / 1e6).toFixed(2) + " MB" : n >= 1000 ? (n / 1000).toFixed(1) + " KB" : n + " B"
const section = ref("home")
const filter = ref("")
const category = ref("")
const family = ref("")
const project = ref("")
const current = ref<Config>()
const fileFilter = ref("")
const fileCount = ref(50)
const manifest = shallowRef<Config>()
const summaries = ref<Record<string, Config>>({})
const message = ref("")
const busy = ref(false)
const activeProjects = computed<Config[]>(() =>
  index.value.projects.filter((p: Config) => p.enabled !== false),
)
const mirrors = computed(() =>
  nodes.value.filter((n) => n.enabled && n.type !== "github").sort((a, b) => a.priority - b.priority),
)
const routes = (n: Config) =>
  endpoint(n)
    .filter(([, u]) => u)
    .sort(([a], [b]) => ["dual", "ipv4", "ipv6"].indexOf(a) - ["dual", "ipv4", "ipv6"].indexOf(b))
const sourceCount = computed(() => mirrors.value.length + Number(activeProjects.value.some(
  (p) => summaries.value[p.id]?.original && releaseAsset(summaries.value[p.id].original),
)))
const github = { id: "@github", name: "GitHub Releases", type: "github" }
const icon = (n: Config) => (n.type === "github" ? Github : n.type === "s3" ? Cloud : Server)
const bound = (p: Config) => mirrors.value.filter((n) => n.projects.includes(p.id))
const isApp = (p: Config) => {
  const f = summaries.value[p.id]?.main
  return f?.group === "installer" || /\.(exe|msi|apk|dmg|deb|pkg|rpm|appimage)$/i.test(f?.path)
}
const art = (p: Config) => base + (isApp(p) ? "application.svg" : "dataset.svg")
const descriptions: Record<string, string> =
  props.repo === "jesongit/distributor"
    ? {
        toolbox: "星布谷地桌面助手，支持图鉴查询、截图录入与市场报价。",
        data: "星布谷地游戏资料，包含物品、图鉴、友邻和图片资源索引。",
      }
    : {}
const describe = (p: Config) =>
  p.description || descriptions[p.id] || summaries.value[p.id]?.main?.path || p.id
const includes = (s: string) => s.toLowerCase().includes(filter.value.trim().toLowerCase())
const cards = computed(() =>
  activeProjects.value
    .filter(
      (p) =>
        (!category.value || category.value === (isApp(p) ? "应用" : "数据集")) &&
        includes([p.name, p.id, describe(p)].join(" ")),
    )
    .sort((a, b) => Number(isApp(b)) - Number(isApp(a))),
)
const stateKey = (u: string, p: Config) => p.latest?.protocol === 2 ? u.replace(/\/$/, "") + "/v2/ready/" + p.id + ".json" : u
function source(n: Config, p: Config, network = "", file?: Config) {
  const entries = routes(n).filter(([k]) => !network || network === k)
  const check = (u: string) => {
    const key = stateKey(u,p), state = result(n, key, p.id, p.latest)
    if (state === "已就绪" && p.latest?.protocol === 2 && file && !states.value[key].projects[p.id].groups.includes(file.group)) return "未同步此组"
    return state
  }
  const best = entries.find(([, u]) => check(u) === "已就绪")
  const status = best
    ? "已就绪"
    : testing.value
      ? "检测中"
      : entries.length
        ? check(entries[0][1])
        : "无此线路"
  return { n, url: best?.[1] || "", network: best?.[0], status }
}
function readyCount(p: Config) {
  return bound(p).filter((n) => source(n, p).url).length
}
const shown = computed(() =>
  activeProjects.value.filter((p) => !project.value || p.id === project.value),
)
const originals = computed(() =>
  shown.value.flatMap((p) => {
    const file = summaries.value[p.id]?.original
    const url = file && releaseAsset(file)
    return url ? [{ p, file, url, status: "原始附件" }] : []
  }),
)
const groups = computed(() =>
  mirrors.value
    .map((n) => {
      const addresses = routes(n).filter(([k]) => !family.value || k === family.value)
      const items = shown.value
        .filter((p) => n.projects.includes(p.id))
        .map((p) => {
          const file = summaries.value[p.id]?.main
          const s = source(n, p, family.value, file)
          return {
            p,
            file,
            url: s.url && file ? downloadURL(s.url, p.latest, file) : "",
            status: s.status,
          }
        })
      const ms = addresses.map(([, url]) => elapsed.value[url]).filter((v) => v != null)
      const ready = items.filter((t) => t.status === "已就绪").length
      const status = !items.length
        ? "暂无项目"
        : ready === items.length
          ? "已就绪"
          : testing.value
            ? "检测中"
            : ready
              ? "部分就绪"
              : items[0].status
      return { n, addresses, items, ms: ms.length ? Math.min(...ms) : null, status }
    })
    .filter(
      (g) =>
        g.addresses.length &&
        (!project.value || g.items.length) &&
        includes(
          [g.n.name, g.n.id, g.n.region, g.n.type, ...g.addresses.map((a) => a[1])].join(" "),
        ),
    ),
)
const rows = computed(() => {
  const list = groups.value.slice()
  if (!family.value && originals.value.length && includes(github.name))
    list.push({ n: github, addresses: [], items: originals.value, ms: null, status: "原始附件" })
  return list
})
type Row = (typeof rows.value)[number]
const markers = [
  [60, 60],
  [21, 11],
  [30, 80],
  [57, 24],
  [15, 55],
]
const dialog = ref<HTMLDialogElement>()
const detailId = ref("")
const nodeDetails = computed(() => rows.value.find((g) => g.n.id === detailId.value))
const item = shallowRef<{ p: Config; file: Config }>()
const preferred = ref("")
const routeChoice = ref("")
const options = computed(() => {
  if (!item.value) return []
  const { p, file } = item.value
  const list = bound(p).map((n) => {
    const s = source(n, p, routeChoice.value, file)
    return {
      n,
      url: s.url ? downloadURL(s.url, p.latest, file) : "",
      status: s.status,
      network: s.network ? labels[s.network] : "",
      ms: elapsed.value[stateKey(s.url,p)],
    }
  })
  const original = releaseAsset(file)
  if (original)
    list.push({ n: github, url: original, status: "原始附件", network: "原始附件", ms: 0 })
  return list
})
const selected = computed(
  () =>
    options.value.find((s) => s.n.id === preferred.value && s.url) ||
    options.value.find((s) => s.url),
)
function mirrorObject(project: Config, node: Config, file?: Config) {
  return project.latest?.protocol === 2 && node.type !== "github" ? file : undefined
}
function nodeInfo(g: Row) {
  item.value = undefined
  detailId.value = g.n.id
  dialog.value?.showModal()
}
function choose(p: Config, file: Config) {
  if (!file) return
  detailId.value = routeChoice.value = preferred.value = ""
  item.value = { p, file }
  dialog.value?.showModal()
}

const checks = ref<Record<string, string>>({})
const copied = ref("")
async function head(url: string, file: Config) {
  checks.value[url] = "检测中"
  try {
    const res = await fetch(url, {
      method: "HEAD",
      signal: AbortSignal.timeout(5000),
      credentials: "omit",
      redirect: "error",
      cache: "no-store",
    })
    checks.value[url] =
      res.status === 404
        ? "缺少文件"
        : !res.ok
          ? "HTTP " + res.status
          : res.headers.get("content-length") === String(file.size)
            ? "长度一致"
            : "长度不符或未知"
  } catch {
    checks.value[url] = "无法读取，请检查网络或跨域权限"
  }
}
const files = computed<Config[]>(() => {
  const main = current.value && summaries.value[current.value.id]?.main?.path
  const rank = (f: Config) => (f.path === main ? 2 : f.github ? 1 : 0)
  return (manifest.value?.files || [])
    .map((f: Config) => ({ ...f, github: releaseAsset(f) }))
    .sort((a: Config, b: Config) => rank(b) - rank(a))
})
const matching = computed(() => {
  const q = fileFilter.value.trim().toLowerCase()
  return q ? files.value.filter((f) => f.path.toLowerCase().includes(q)) : files.value
})

const requests = new Map<string, Promise<Config>>()
function loadManifest(p: Config) {
  const path = p.latest.path
  if (!requests.has(path)) {
    requests.set(
      path,
      (p.latest.protocol === 2 ? fileIndexV2(p) : metadata(path))
        .then((m) => {
          summaries.value[p.id] = downloadSummary(p, m)
          return m
        })
        .finally(() => requests.delete(path)),
    )
  }
  return requests.get(path)!
}
async function previews() {
  let data: Record<string, Config> = {}
  if (import.meta.env.PUBLIC_STATIC_ONLY === "true") {
    try {
      const r = await fetch(base + "downloads.json", { cache: "no-cache" })
      if (r.ok) data = await r.json()
    } catch {
      /* Older deployments can still read individual manifests. */
    }
  }
  for (const p of activeProjects.value) {
    if (!p.latest) continue
    const cached = data[p.id]
    if (cached?.sha256 === p.latest.sha256 && cached?.main) summaries.value[p.id] = cached
    else {
      try {
        await loadManifest(p)
      } catch {
        summaries.value[p.id] = { error: true }
      }
    }
  }
}
async function copy(url: string) {
  try {
    await navigator.clipboard.writeText(url)
    copied.value = url
    setTimeout(() => {
      if (copied.value === url) copied.value = ""
    }, 2000)
  } catch {
    window.prompt("复制链接", url)
  }
}
function inspect() {
  const keys = new Map<string, string>()
  const urls = mirrors.value.flatMap((n) => routes(n).map(([, u]) => {
    for (const p of activeProjects.value) {
      if (p.latest?.protocol === 2 && n.projects.includes(p.id)) keys.set(stateKey(u,p),p.id)
    }
    return u
  })).reverse()
  return probe([...urls, ...keys.keys()], keys)
}
let requestId = 0
async function selectTab() {
  const turn = ++requestId
  const hash = location.hash.slice(1)
  if (hash === "deploy") {
    location.replace(base + "admin/#deploy")
    return
  }
  dialog.value?.close()
  category.value = project.value = filter.value = ""
  section.value =
    hash === "nodes"
      ? "nodes"
      : hash === "resources" || hash.startsWith("projects")
        ? "resources"
        : "home"
  current.value = hash.startsWith("projects/")
    ? activeProjects.value.find((p) => p.id === hash.slice(9))
    : undefined
  fileFilter.value = family.value = message.value = ""
  checks.value = {}
  manifest.value = undefined
  fileCount.value = 50
  busy.value = false
  window.scrollTo(0, 0)
  if (current.value) project.value = current.value.id
  if (!current.value?.latest) {
    if (current.value) message.value = "此项目暂未发布。"
    return
  }
  busy.value = true
  try {
    const m = await loadManifest(current.value)
    if (turn === requestId) manifest.value = m
  } catch {
    if (turn === requestId) message.value = "无法读取此版本的文件清单，请稍后重试。"
  } finally {
    if (turn === requestId) busy.value = false
  }
}
async function start() {
  await refresh()
  if (error.value) return
  try {
    const doc = await metadata("catalog.json",2)
    if (doc.protocol !== 2 || doc.kind !== "catalog") throw Error("v2 目录无效")
    const migrated = doc.projects
    const ids = new Set(migrated.map((p: Config) => p.id))
    const projects = index.value.projects.filter((p: Config) => !ids.has(p.id))
    index.value.projects = projects.concat(migrated.map((p: Config) => ({...p,latest:{...p.latest,protocol:2}})))
    for (const n of nodes.value) {
      const current = doc.nodes.find((other: Config) => other.id === n.id)
      n.projects = n.projects.filter((id: string) => !ids.has(id)).concat(current?.projects.filter((id: string) => ids.has(id)) || [])
    }
  } catch {
    // An existing site may serve only the original directory.
  }
  void previews()
  void inspect()
  void selectTab()
}
onMounted(() => {
  if (location.hash === "#deploy") return void selectTab()
  window.addEventListener("hashchange", selectTab)
  void start()
})
onUnmounted(() => {
  cancel()
  window.removeEventListener("hashchange", selectTab)
})
</script>

<template>
  <main>
    <section v-if="section === 'home'" class="hero">
      <div class="wrap">
        <div class="intro">
          <div class="state">
            <i class="dot"></i>{{ sourceCount }} 个分发节点<b></b
            ><a href="#nodes" class="sub">实时状态</a>
          </div>
          <h1>
            让资源分发<span
              >更简单<svg viewBox="0 0 170 12" preserveAspectRatio="none">
                <path d="M1 9Q75 -3 168 6Q89 3 2 12Z" fill="#6493ff" opacity=".68" /></svg
            ></span>
          </h1>
          <p class="lead">
            轻量、开源的多节点资源分发平台。一次发布，让应用、数据集与静态文件在多个镜像间自动同步。
          </p>
          <div class="actions">
            <a href="#resources" class="btn primary"><Package />浏览资源</a>
            <a :href="base + 'docs/integration/'" class="btn"><BookOpen />接入指南</a>
          </div>
        </div>
        <div class="network">
          <Globe />
          <button
            v-for="(g, i) in rows.slice(0, markers.length)"
            :key="g.n.id"
            class="nodeflag"
            :style="{ left: markers[i][0] + '%', top: markers[i][1] + '%' }"
            @click="nodeInfo(g)"
          >
            <i class="dot" :class="{ unknown: g.ms === null }"></i
            >{{ g.n.type === "github" ? "GitHub" : g.n.name }}
            <span>{{ g.ms != null ? g.ms + " ms" : g.status }}</span>
          </button>
        </div>
      </div>
    </section>
    <div class="wrap" :class="{ page: section !== 'home' }">
      <div v-if="error" class="notice">
        {{ error }} <button class="blue" @click="start">重试</button>
      </div>
      <p v-else-if="loading" class="sub space">正在读取资源目录…</p>
      <template v-else>
        <template v-if="current">
          <div class="crumb"><a href="#resources">资源中心</a> / {{ current.id }}</div>
          <div class="detailtop">
            <img class="projecticon" :src="art(current)" alt="" />
            <div>
              <h1>{{ current.name }}</h1>
              <p class="muted">{{ describe(current) }}</p>
            </div>
          </div>
          <section class="panel pad">
            <div class="row wrapline">
              <div class="flex wrapline">
                <h3>发布文件</h3>
                <span class="tag" v-if="current.latest">最新版 · {{ current.latest.version }}</span>
              </div>
              <button class="btn small" @click="inspect" :disabled="testing">
                <Activity />检查绑定节点
              </button>
            </div>
            <div class="filter">
              <p class="sub">
                {{ readyCount(current) }} 个可用节点 · {{ matching.length.toLocaleString() }} 个文件
              </p>
              <label class="search"
                ><Search /><input
                  type="search"
                  v-model="fileFilter"
                  @input="fileCount = 50"
                  placeholder="搜索文件路径"
              /></label>
            </div>
            <p v-if="busy" class="sub">正在读取文件清单…</p>
            <p v-if="message" role="alert">
              {{ message }}
              <button v-if="current.latest" class="blue" @click="selectTab">重试</button>
            </p>
            <div
              class="row listline file-entry"
              v-for="f in matching.slice(0, fileCount)"
              :key="f.path"
            >
              <div class="flex wraptext">
                <FileText /><strong>{{ f.path }}</strong>
              </div>
              <div class="flex gap">
                <span class="mono dim">{{ size(f.size) }}</span>
                <button class="btn small" @click="choose(current, f)">选择镜像</button>
              </div>
            </div>
            <p v-if="!busy && manifest && !matching.length" class="empty">没有匹配的文件</p>
            <button
              v-if="matching.length > fileCount"
              class="btn small space"
              @click="fileCount += 50"
            >
              显示更多文件
            </button>
          </section>
        </template>
        <section v-else-if="section !== 'nodes'" :class="{ section: section === 'home' }">
          <div class="row sectionhead" v-if="section === 'home'">
            <div class="flex">
              <h2>分发资源</h2>
              <span class="tag">{{ activeProjects.length }}</span>
            </div>
            <a class="link blue" href="#resources"><LayoutGrid />全部资源</a>
          </div>
          <template v-else>
            <h1 class="title">资源中心</h1>
            <p class="introtext">浏览应用与数据集，下载最新版本或查看全部文件。</p>
            <div class="filter">
              <div class="tabs">
                <button
                  v-for="t in ['', '应用', '数据集']"
                  :key="t"
                  class="tab"
                  :class="{ on: category === t }"
                  @click="category = t"
                >
                  {{ t || "全部" }}
                </button>
              </div>
              <label class="search"
                ><Search /><input v-model="filter" type="search" placeholder="搜索项目名称或 ID"
              /></label>
            </div>
          </template>
          <div class="cards">
            <div v-for="p in cards" :key="p.id" class="card">
              <div class="top">
                <img :src="art(p)" alt="" class="projecticon" />
                <div class="grow">
                  <div class="flex wrapline">
                    <h3>
                      <a class="all-files" :href="'#projects/' + p.id">{{ p.name }}</a>
                    </h3>
                    <span class="tag">{{ p.latest?.version || "待发布" }}</span>
                  </div>
                  <p class="desc">{{ describe(p) }}</p>
                </div>
              </div>
              <div class="bottom">
                <div class="meta">
                  <span><Network />{{ readyCount(p) }} 个节点</span>
                  <span v-if="summaries[p.id]?.main"
                    ><Package />{{ size(summaries[p.id].main.size) }}</span
                  >
                </div>
                <button
                  v-if="summaries[p.id]?.main"
                  class="btn small"
                  @click="choose(p, summaries[p.id].main)"
                >
                  <Download />下载
                </button>
                <a v-else-if="p.latest" class="btn small" :href="'#projects/' + p.id"
                  ><Folder />查看文件</a
                >
              </div>
            </div>
            <div v-if="!cards.length" class="empty">未找到匹配的资源。请换一个名称或分类。</div>
          </div>
        </section>
        <section
          v-if="section !== 'resources' || current"
          :class="{ section: section !== 'nodes' }"
        >
          <template v-if="section === 'nodes'">
            <h1 class="title">分发节点</h1>
            <p class="introtext">选择节点查看绑定项目和下载地址。响应时间由当前浏览器测得。</p>
            <div class="filter">
              <div class="tabs">
                <button
                  class="tab"
                  v-for="t in ['', 'ipv4', 'ipv6', 'dual']"
                  :key="t"
                  :class="{ on: t === family }"
                  @click="family = t"
                >
                  {{ labels[t] || "全部" }}
                </button>
              </div>
              <select class="field" v-model="project" aria-label="选择项目">
                <option value="">全部项目</option>
                <option v-for="p in activeProjects" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
              <label class="search"
                ><Search /><input type="search" v-model="filter" placeholder="搜索节点或域名"
              /></label>
              <button class="btn small" @click="testing ? cancel() : inspect()">
                <Activity />{{ testing ? "取消检测" : "重新检测" }}
              </button>
            </div>
          </template>
          <div class="row sectionhead" v-else>
            <div class="flex">
              <h2>{{ current ? "下载来源" : "分发节点" }}</h2>
              <span class="tag">{{ groups.length }}</span>
            </div>
            <a class="link blue" href="#nodes"><Activity />查看节点</a>
          </div>
          <div class="panel tablebox">
            <table>
              <thead>
                <tr>
                  <th>节点名称</th>
                  <th class="hide-sm">类型</th>
                  <th>网络协议</th>
                  <th>同步状态</th>
                  <th class="hide-xs">响应时间</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr class="node-block" v-for="g in rows" :key="g.n.id">
                  <td>
                    <button class="cellname" @click="nodeInfo(g)">
                      <span class="servericon"><component :is="icon(g.n)" /></span>{{ g.n.name }}
                      <span class="hide-xs" v-if="g.n.region">{{ g.n.region }}</span>
                    </button>
                  </td>
                  <td class="hide-sm muted">{{ labels[g.n.type] || "GitHub" }}</td>
                  <td>
                    <div class="flex protocols">
                      <span v-if="!g.addresses.length" class="tag gray">HTTPS</span>
                      <span v-for="[k] in g.addresses" class="tag" :key="k">{{ labels[k] }}</span>
                    </div>
                  </td>
                  <td>
                    <span
                      class="state"
                      :class="{
                        paused: g.n.type === 'github',
                        pending: g.status !== '已就绪' && g.n.type !== 'github',
                      }"
                      ><i class="dot"></i>{{ g.status }}</span
                    >
                  </td>
                  <td class="hide-xs">
                    <div class="flex mono" v-if="g.ms !== null">
                      <div class="meter">
                        <i
                          :style="{
                            width: Math.max(10, 100 - g.ms * 0.15) + '%',
                            background: g.ms > 500 ? '#edac44' : 'var(--green)',
                          }"
                        ></i>
                      </div>
                      {{ g.ms }} ms
                    </div>
                    <span v-else>—</span>
                  </td>
                  <td><button class="blue" @click="nodeInfo(g)">详情</button></td>
                </tr>
              </tbody>
            </table>
            <div class="empty" v-if="!rows.length">暂时没有符合条件的节点</div>
          </div>
        </section>
      </template>
    </div>
  </main>
  <footer>
    <div class="wrap row">
      <div class="flex gap">
        <a class="brand" :href="base"
          ><img :src="base + 'distributor.svg'" alt="" width="26" height="26" />Distributor</a
        >
        <span class="tiny">目录版本 {{ index.revision ? "r" + index.revision : "—" }}</span>
      </div>
      <div class="flex hgap">
        <a :href="base + 'docs/'">使用文档</a><a :href="base + 'docs/api/'">静态 API</a
        ><a :href="'https://github.com/' + repo">GitHub</a>
      </div>
    </div>
  </footer>
  <dialog ref="dialog" aria-labelledby="modal-title" @click.self="dialog?.close()">
    <div class="row modalheader">
      <h2 id="modal-title">{{ item ? item.p.name + " · 选择镜像" : nodeDetails?.n.name }}</h2>
      <button class="icon" aria-label="关闭" @click="dialog?.close()"><X /></button>
    </div>
    <div v-if="item" class="modalbody">
      <div class="flex gap">
        <img class="projecticon" :src="art(item.p)" alt="" />
        <div class="grow">
          <strong class="wraptext">{{ item.file.path }}</strong>
          <p class="sub">{{ item.p.latest.version }} · {{ size(item.file.size) }}</p>
        </div>
      </div>
      <div class="row space">
        <strong>下载来源</strong>
        <select v-model="routeChoice" class="field" aria-label="下载线路">
          <option value="">自动选择线路</option>
          <option value="dual">双栈</option>
          <option value="ipv4">IPv4</option>
          <option value="ipv6">IPv6</option>
        </select>
      </div>
      <label class="row listline choice" v-for="s in options" :key="s.n.id">
        <span class="flex"
          ><input
            type="radio"
            name="source"
            :disabled="!s.url"
            :checked="selected?.n.id === s.n.id"
            @change="preferred = s.n.id"
          />{{ s.n.name }}</span
        >
        <span class="sub">{{ s.network || s.status }} {{ s.ms ? s.ms + " ms" : "" }}</span>
      </label>
      <template v-if="selected">
        <div class="row code">
          <pre>{{ selected.url }}</pre>
          <button
            :aria-label="copied === selected.url ? '已复制' : '复制直链'"
            class="icon"
            @click="copy(selected.url)"
          >
            <Check v-if="copied === selected.url" /><Copy v-else />
          </button>
        </div>
        <div class="row file-tools">
          <details>
            <summary>SHA-256</summary>
            <code>{{ item.file.sha256 }}</code>
          </details>
          <button
            v-if="selected.n.type !== 'github'"
            class="link blue"
            @click="head(selected.url, item.file)"
          >
            检测文件
          </button>
        </div>
        <p class="sub" role="status">
          {{ checks[selected.url] }}
          <span v-if="copied === selected.url && mirrorObject(item.p, selected.n, item.file)">
            直链以摘要结尾。点击「下载最新版」可保留文件名。
          </span>
        </p>
        <DownloadLink
          v-if="!['缺少文件', '长度不符或未知'].includes(checks[selected.url])"
          :key="selected.url"
          :url="selected.url"
          :object="mirrorObject(item.p, selected.n, item.file)"
          class="btn primary space"
          >下载最新版</DownloadLink
        >
      </template>
      <div v-else class="notice">
        {{ testing ? "正在检测节点…" : "当前线路暂无可用来源，请切换线路或稍后重试。" }}
      </div>
      <a class="link blue more" :href="'#projects/' + item.p.id" @click="dialog?.close()"
        ><Folder />查看全部文件</a
      >
    </div>
    <div class="modalbody" v-else-if="nodeDetails">
      <p class="sub" v-if="nodeDetails.n.type === 'github'">
        仅提供 GitHub Releases 原始附件，解压后的文件请从分发节点下载。
      </p>
      <div class="row listline" v-for="[k, u] in nodeDetails.addresses" :key="k">
        <span class="tag">{{ labels[k] }}</span><span class="mono wraptext">{{ u }}</span>
        <span class="sub">{{ elapsed[u] != null ? elapsed[u] + " ms" : "—" }}</span>
      </div>
      <h3 class="space">绑定项目</h3>
      <div class="row listline node-row" v-for="v in nodeDetails.items" :key="v.p.id">
        <div class="grow">
          <a class="blue" @click="dialog?.close()" :href="'#projects/' + v.p.id">{{ v.p.name }}</a>
          <div class="sub wraptext">{{ v.p.latest?.version }} · {{ v.file?.path || v.status }}</div>
        </div>
        <DownloadLink
          v-if="v.url"
          :key="v.url"
          :url="v.url"
          :object="mirrorObject(v.p, nodeDetails.n, v.file)"
          class="btn small"
          >下载</DownloadLink
        >
        <span v-else class="sub">{{ v.status }}</span>
      </div>
      <p v-if="!nodeDetails.items.length" class="sub">暂无绑定项目</p>
    </div>
  </dialog>
</template>
