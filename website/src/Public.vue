<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from "vue"
import {
  ArrowUpRight,
  ArrowRight,
  ArrowLeft,
  Download,
  Package,
  Server,
  Activity,
  Search,
  BookOpen,
  Copy,
  FileArchive,
  AppWindow,
  Github,
  Layers3,
  Cloud,
  Check,
  ChevronRight,
  Files,
  Globe,
} from "lucide-vue-next"
import { base, catalog, metadata, releaseAsset, size, endpoint, labels } from "./catalog"
import { downloadSummary, downloadURL } from "./downloads"
import type { Config } from "./config"
defineProps<{ repo: string }>()
const { index, nodes, error, loading, refresh, probe, testing, cancel, result } = catalog()
const section = ref("projects")
const filter = ref("")
const family = ref("")
const project = ref("")
const current = ref<Config>()
const fileFilter = ref("")
const fileCount = ref(50)
const manifest = shallowRef<Config>()
const summaries = ref<Record<string, Config>>({})
const preferred = ref<Record<string, string>>({})
const message = ref("")
const busy = ref(false)
const activeProjects = computed<Config[]>(() =>
  index.value.projects.filter((p: Config) => p.enabled !== false),
)
const mirrors = computed(() =>
  nodes.value.filter((n) => n.enabled).sort((a, b) => a.priority - b.priority),
)
const routes = (n: Config) =>
  endpoint(n)
    .filter(([, u]) => u)
    .sort(([a], [b]) => ["dual", "ipv4", "ipv6"].indexOf(a) - ["dual", "ipv4", "ipv6"].indexOf(b))
const github = { id: "@github", name: "GitHub", type: "github" }
const icon = (n: Config) => (n.type === "github" ? Github : n.type === "s3" ? Cloud : Server)
const fileIcon = (f?: Config) =>
  f?.group === "installer" || /\.(exe|msi|apk|dmg)$/i.test(f?.path)
    ? AppWindow
    : /\.(zip|rar|7z|tar|gz)$/i.test(f?.path)
      ? FileArchive
      : Package
const bound = (p: Config) => mirrors.value.filter((n) => n.projects.includes(p.id))
function source(n: Config, p: Config, network = "") {
  const entries = routes(n).filter(([k]) => !network || network === k)
  const best = entries.find(([, u]) => result(n, u, p.id, p.latest) === "已就绪")
  const status = best
    ? "已就绪"
    : testing.value
      ? "检测中"
      : entries.length
        ? result(n, entries[0][1], p.id, p.latest)
        : "无此线路"
  return { n, url: best?.[1] || "", network: best?.[0], status }
}
const cards = computed(() =>
  activeProjects.value
    .filter((p) => (p.name + p.id).toLowerCase().includes(filter.value.trim().toLowerCase()))
    .map((p) => {
      const summary = summaries.value[p.id]
      const file = summary?.main
      const choices = bound(p).map((n) => {
        const s = source(n, p)
        return { n, status: s.status, url: file && s.url ? downloadURL(s.url, p.latest, file) : "" }
      })
      const original = file && releaseAsset(file)
      if (original) choices.push({ n: github, status: "原始附件", url: original })
      const selected =
        choices.find((s) => s.url && s.n.id === preferred.value[p.id]) || choices.find((s) => s.url)
      return { p, file, choices, selected, count: summary?.count }
    }),
)
const shown = computed(() =>
  activeProjects.value.filter((p) => !project.value || p.id === project.value),
)
const groups = computed(() =>
  mirrors.value
    .map((n) => {
      const addresses = routes(n).filter(([k]) => !family.value || k === family.value)
      const items = shown.value
        .filter((p) => n.projects.includes(p.id))
        .map((p) => {
          const s = source(n, p, family.value)
          const file = summaries.value[p.id]?.main
          return {
            p,
            file,
            url: s.url && file ? downloadURL(s.url, p.latest, file) : "",
            status: s.status,
          }
        })
      return { n, addresses, items }
    })
    .filter((g) => g.addresses.length && (!project.value || g.items.length)),
)
const originals = computed(() =>
  shown.value.flatMap((p) => {
    const file = summaries.value[p.id]?.original
    const url = file && releaseAsset(file)
    return url ? [{ p, file, url }] : []
  }),
)
const connections = computed(() =>
  current.value ? bound(current.value).map((n) => source(n, current.value!, family.value)) : [],
)
const ready = computed(() => connections.value.filter((s) => s.url))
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
const visibleFiles = computed<Config[]>(() =>
  matching.value.slice(0, fileCount.value).map((f) => ({
    ...f,
    mirrors: ready.value.map((s) => ({ ...s, href: downloadURL(s.url, current.value!.latest, f) })),
  })),
)
const requests = new Map<string, Promise<Config>>()
function loadManifest(p: Config) {
  const path = p.latest.path
  if (!requests.has(path)) {
    requests.set(
      path,
      metadata(path)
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
const inspect = () => probe(mirrors.value.flatMap((n) => routes(n).map(([, u]) => u)).reverse())
let requestId = 0
async function selectTab() {
  const turn = ++requestId
  const hash = location.hash.slice(1)
  if (hash === "deploy") {
    location.replace(base + "admin/#deploy")
    return
  }
  section.value = hash === "nodes" ? "nodes" : "projects"
  current.value = hash.startsWith("projects/")
    ? activeProjects.value.find((p) => p.id === hash.slice(9))
    : undefined
  fileFilter.value = family.value = message.value = ""
  checks.value = {}
  manifest.value = undefined
  fileCount.value = 50
  busy.value = false
  window.scrollTo(0, 0)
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
  <main class="wrap public">
    <section class="mast" v-if="!current && section === 'projects'">
      <div class="mast-text">
        <div class="kicker"><Layers3 /> 资源分发中心</div>
        <h1>下载最新版本</h1>
        <p>自动选择就绪节点，也可手动切换下载来源。</p>
        <div class="actions">
          <a href="#nodes" class="btn guide"><Globe />查看节点<ArrowRight /></a>
          <a class="btn manual" :href="base + 'docs/integration/'"><BookOpen />接入指南</a>
        </div>
      </div>
      <img class="network-art" :src="base + 'network.svg'" alt="" width="560" height="300" />
    </section>
    <div v-if="error" class="alert">{{ error }} <button @click="start">重试</button></div>
    <p v-else-if="loading">正在读取公开目录…</p>
    <div v-else-if="current" class="file-view">
      <a href="#projects"><ArrowLeft />项目下载</a>
      <div class="title">
        <h1>{{ current.name }}</h1>
        <span class="badge" v-if="current.latest">最新版 · {{ current.latest.version }}</span>
      </div>
      <p v-if="current.description">{{ current.description }}</p>
      <div class="actions">
        <select aria-label="下载线路" v-model="family">
          <option value="">自动选择线路</option>
          <option value="dual">双栈</option>
          <option value="ipv4">IPv4</option>
          <option value="ipv6">IPv6</option>
        </select>
        <button :disabled="testing" @click="inspect"><Activity />检查绑定节点</button>
      </div>
      <div class="connections">
        <span v-for="s in connections" :key="s.n.id" :class="{ online: s.url }">
          <component :is="icon(s.n)" />{{ s.n.name }} ·
          {{ s.network ? labels[s.network] : s.status }}
        </span>
        <span v-if="summaries[current.id]?.original"><Github />GitHub · 原始附件</span>
      </div>
      <p v-if="busy">正在读取文件清单…</p>
      <p v-if="message" role="alert">{{ message }} <button @click="selectTab">重试</button></p>
      <div class="title tools" v-if="manifest">
        <h2>
          全部文件 <small>{{ matching.length.toLocaleString() }}</small>
        </h2>
        <label class="search"
          ><Search /><input v-model="fileFilter" @input="fileCount = 50" placeholder="搜索文件路径"
        /></label>
      </div>
      <section class="panel file-list" v-if="manifest">
        <details v-for="(f, i) in visibleFiles" :key="f.path" :open="i === 0">
          <summary>
            <ChevronRight /><strong>{{ f.path }}</strong
            ><span>{{ size(f.size) }}</span>
          </summary>
          <div class="digest">SHA-256　{{ f.sha256 }}</div>
          <div class="file-actions" v-for="s in f.mirrors" :key="s.n.id">
            <a v-if="!['缺少文件', '长度不符或未知'].includes(checks[s.href])" :href="s.href">
              <Download /> {{ s.n.name }} · {{ labels[s.network!] }}
            </a>
            <button class="plain" @click="copy(s.href)">
              <Copy />{{ copied === s.href ? "已复制" : "复制直链" }}
            </button>
            <button class="plain" @click="head(s.href, f)">检测文件</button>
            <small>{{ checks[s.href] }}</small>
          </div>
          <div class="file-actions" v-if="f.github">
            <a :href="f.github" target="_blank" rel="noopener noreferrer"
              ><Github />GitHub 备用下载<ArrowUpRight
            /></a>
            <button class="plain" @click="copy(f.github)">
              <Copy />{{ copied === f.github ? "已复制" : "复制备用直链" }}
            </button>
          </div>
          <p v-if="!f.github && !f.mirrors.length">
            {{ testing ? "正在检测节点…" : "暂无就绪的下载入口，请切换线路或稍后重试。" }}
          </p>
        </details>
        <div class="empty" v-if="!matching.length">没有匹配的文件</div>
      </section>
      <button v-if="matching.length > fileCount" @click="fileCount += 50">显示更多文件</button>
    </div>
    <template v-else-if="section === 'projects'">
      <div class="title projects-title">
        <h2>
          项目下载 <small>{{ cards.length }}</small>
        </h2>
        <label class="search"
          ><Search /><input
            v-model="filter"
            placeholder="搜索项目或 ID"
            aria-label="搜索项目名称或 ID"
        /></label>
      </div>
      <div class="release-grid">
        <article
          class="panel release"
          v-for="{ p, file, choices, selected, count } in cards"
          :key="p.id"
        >
          <div class="app-head">
            <span class="app-icon" :class="{ blue: fileIcon(file) === AppWindow }"
              ><component :is="fileIcon(file)"
            /></span>
            <div class="app-info">
              <h3>{{ p.name }}</h3>
              <div class="file-name" v-if="file">
                {{ file.path }} <span>·</span> {{ size(file.size) }}
              </div>
              <small v-else>{{
                p.latest ? (summaries[p.id] ? "暂无文件信息" : "正在获取文件信息…") : "待发布"
              }}</small>
            </div>
            <span class="badge" v-if="p.latest">{{ p.latest.version }}</span>
          </div>
          <p v-if="p.description">{{ p.description }}</p>
          <div class="source-label">下载来源</div>
          <div class="sources">
            <button
              v-for="s in choices"
              :key="s.n.id"
              :aria-pressed="selected?.n.id === s.n.id"
              :disabled="!s.url"
              :title="s.status"
              @click="preferred[p.id] = s.n.id"
            >
              <component :is="icon(s.n)" />{{ s.n.name }}<Check v-if="selected?.n.id === s.n.id" />
            </button>
          </div>
          <div class="card-actions">
            <a v-if="selected" class="btn primary" :href="selected.url" :title="file.path"
              ><Download />下载最新版</a
            >
            <button v-else disabled>{{ testing ? "检测中…" : "暂无可用下载" }}</button>
            <button
              v-if="selected"
              class="copy-btn"
              aria-label="复制下载链接"
              :title="copied === selected.url ? '已复制' : '复制下载链接'"
              @click="copy(selected.url)"
            >
              <Check v-if="copied === selected.url" /><Copy v-else />
            </button>
            <a v-if="p.latest" class="all-files" :href="'#projects/' + p.id"
              ><Files />全部文件{{ count ? " (" + count.toLocaleString() + ")" : "" }}
              <ChevronRight
            /></a>
          </div>
        </article>
      </div>
      <div class="empty" v-if="!cards.length">无匹配项目</div>
    </template>
    <section v-else class="mirrors">
      <div class="title">
        <h1>分发节点</h1>
        <button class="primary" @click="testing ? cancel() : inspect()">
          <Activity />{{ testing ? "取消检测" : "重新检测" }}
        </button>
      </div>
      <p>每个节点按项目显示可下载的最新版。切换网络可查看指定线路的就绪情况。</p>
      <div class="actions">
        <select aria-label="网络类型" v-model="family">
          <option value="">全部网络</option>
          <option value="dual">双栈</option>
          <option value="ipv4">IPv4</option>
          <option value="ipv6">IPv6</option>
        </select>
        <select aria-label="选择项目" v-model="project">
          <option value="">全部项目</option>
          <option v-for="p in activeProjects" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
      </div>
      <div class="node-grid">
        <article class="panel node-block" v-for="{ n, addresses, items } in groups" :key="n.id">
          <div class="app-head">
            <span class="app-icon"><component :is="icon(n)" /></span>
            <h3>{{ n.name }}</h3>
            <span class="badge">{{ n.region || labels[n.type] }}</span>
          </div>
          <div class="addresses">
            <div v-for="[k, u] in addresses" :key="k">
              <span>{{ labels[k] }}</span
              >{{ u }}
            </div>
          </div>
          <div v-for="{ p, file, url, status } in items" :key="p.id" class="node-row">
            <div>
              <a :href="'#projects/' + p.id">{{ p.name }}</a
              ><small>{{ p.latest?.version }} · {{ status }}</small>
            </div>
            <a v-if="url" class="btn" :href="url" :title="file.path"><Download />下载</a>
            <a v-else-if="p.latest" :href="'#projects/' + p.id">其他来源<ChevronRight /></a>
          </div>
          <p v-if="!items.length">暂无绑定项目</p>
        </article>
        <article class="panel node-block originals" v-if="originals.length && !family">
          <div class="app-head">
            <span class="app-icon"><Github /></span>
            <h3>GitHub Releases</h3>
            <span class="badge">原始来源</span>
          </div>
          <p class="addresses">提供项目发布时上传的原始附件。解压后的单个文件请从分发节点下载。</p>
          <div class="node-row" v-for="{ p, file, url } in originals" :key="p.id">
            <div>
              <a :href="'#projects/' + p.id">{{ p.name }}</a
              ><small>{{ p.latest.version }} · {{ file.path }}</small>
            </div>
            <a class="btn" :href="url"><Download />下载</a>
          </div>
        </article>
      </div>
      <p class="empty" v-if="!groups.length && (family || !originals.length)">此范围暂无可用入口</p>
    </section>
    <footer>
      <span
        >Distributor <span class="foot-sep">/</span> 目录版本
        {{ index.revision ? "r" + index.revision : "—" }}</span
      >
      <div>
        <a :href="'https://github.com/' + repo"><Github />GitHub</a>
        <a :href="base + 'docs/integration/'">项目接入 <ArrowUpRight /></a>
        <a :href="base + 'docs/api/'">API 参考 <ArrowUpRight /></a>
      </div>
    </footer>
  </main>
</template>
