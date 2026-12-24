<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from "vue"
import {
  ArrowUpRight,
  ArrowRight,
  Download,
  Package,
  Server,
  Activity,
  Search,
  BookOpen,
  Copy,
  ChevronRight,
  Database,
  BriefcaseBusiness,
  Tag,
  Terminal,
  Github,
  Layers3,
  Cloud,
} from "lucide-vue-next"
import Deployment from "./Deployment.vue"
import { base, catalog, metadata, releaseAsset, size, endpoint, route, labels } from "./catalog"
import type { Config } from "./config"
defineProps<{ repo: string }>()
const staticOnly = import.meta.env.PUBLIC_STATIC_ONLY === "true"
const { index, nodes, error, loading, refresh, states, probe, testing, cancel, result } = catalog()
const section = ref("projects"),
  filter = ref(""),
  family = ref(""),
  project = ref(""),
  current = ref<Config>(),
  fileFilter = ref(""),
  fileCount = ref(50),
  manifest = ref<Config>(),
  target = ref<Config>(),
  message = ref(""),
  busy = ref(false)
const projects = computed(() =>
  index.value.projects.filter((x: Config) => (x.name + x.id).includes(filter.value)),
)
const projectById = computed(
  () => new Map<string, Config>(index.value.projects.map((p: Config) => [p.id, p])),
)
const entries = computed(() =>
  nodes.value
    .flatMap((n) =>
      endpoint(n)
        .filter(([k]) => !family.value || family.value === k)
        .map(([k, u]) => ({ n, k, u })),
    )
    .filter((v) => !project.value || v.n.projects.includes(project.value))
    .sort((a, b) => a.n.priority - b.n.priority),
)
const bound = computed(() => entries.value.filter((v) => v.n.projects.includes(current.value?.id)))
const ready = computed(() =>
  bound.value.filter((v) => result(v.n, v.u, current.value!.id, target.value) === "已就绪"),
)
const checks = ref<Record<string, string>>({})
async function head(url: string, file: Config) {
  if (busy.value) return
  busy.value = true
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
  } finally {
    busy.value = false
  }
}
const files = computed<Config[]>(() =>
  (manifest.value?.files || [])
    .map((f: Config) => ({ ...f, github: releaseAsset(f) }))
    .sort((a: Config, b: Config) => Number(!!b.github) - Number(!!a.github)),
)
const matching = computed(() =>
  files.value.filter((f) => f.path.toLowerCase().includes(fileFilter.value.trim().toLowerCase())),
)
let requestId = 0
async function open(p: Config) {
  const turn = ++requestId
  window.scrollTo(0, 0)
  current.value = p
  target.value = p.latest
  manifest.value = undefined
  fileFilter.value = ""
  fileCount.value = 50
  message.value = family.value = project.value = ""
  checks.value = {}
  busy.value = !!p.latest
  if (!p.latest) return
  try {
    const data = await metadata(p.latest.path)
    if (
      data.project !== p.id ||
      data.version !== p.latest.version ||
      data.revision !== p.latest.revision
    )
      throw Error("版本不匹配")
    if (turn === requestId) manifest.value = data
  } catch {
    if (turn === requestId) message.value = "无法读取清单"
  } finally {
    if (turn === requestId) busy.value = false
  }
}
function link(url: string, file: string) {
  return (
    url.replace(/\/$/, "") +
    "/" +
    target.value!.path.split("/").slice(0, -1).join("/") +
    "/" +
    route(file)
  )
}
async function copy(v: string) {
  try {
    await navigator.clipboard.writeText(v)
    message.value = "已复制直链"
  } catch {
    message.value = v
  }
}
function selectTab() {
  const next = location.hash.slice(1)
  section.value = next === "nodes" || (staticOnly && next === "deploy") ? next : "projects"
  current.value = undefined
  message.value = ""
  requestId++
  busy.value = false
  cancel()
  window.scrollTo(0, 0)
}
function tab(s: string) {
  if (location.hash === "#" + s) selectTab()
  else location.hash = s
}
function repeatTab(event: MouseEvent) {
  const link = (event.target as Element)?.closest<HTMLAnchorElement>("a[data-route]")
  if (link && link.hash === location.hash) selectTab()
}
const agents = computed(() => nodes.value.filter((n) => n.enabled && n.type === "agent"))
const selected = ref("")
const chosen = computed(() => agents.value.find((n) => n.id === selected.value) || agents.value[0])
onMounted(() => {
  selectTab()
  window.addEventListener("hashchange", selectTab)
  document.querySelector(".site-tabs")?.addEventListener("click", repeatTab as EventListener)
  refresh()
})
onUnmounted(() => {
  window.removeEventListener("hashchange", selectTab)
  document.querySelector(".site-tabs")?.removeEventListener("click", repeatTab as EventListener)
})
</script>
<template>
  <main class="wrap public">
    <section class="mast" v-if="!current && section === 'projects'">
      <div class="mast-text">
        <div class="kicker"><Layers3 /> 资源分发中心</div>
        <h1>下载最新资源</h1>
        <p>查看项目最新版本，选择已就绪的镜像节点下载文件。</p>
        <div class="actions">
          <a class="btn guide" :href="base + 'docs/integration/'"><BookOpen />接入指南<ArrowRight /></a>
          <button v-if="staticOnly" class="btn deploy" @click="tab('deploy')">
            <Terminal />部署节点
          </button>
          <a v-else class="btn deploy" :href="base + 'docs/#部署节点'"><Terminal />部署节点</a>
        </div>
      </div>
      <img class="network-art" :src="base + 'network.svg'" alt="" width="560" height="300" />
    </section>
    <div v-if="error" class="alert">{{ error }} <button @click="refresh">重试</button></div>
    <p v-if="loading">正在读取公开目录…</p>
    <div v-else-if="current" class="file-view">
      <button class="plain" @click="tab('projects')">项目目录 <ChevronRight /> {{ current.id }}</button>
      <h1>{{ current.name }}</h1>
      <p>{{ current.description }}</p>
      <div class="actions">
        <span class="badge" v-if="target">最新版 · {{ target.version }}</span>
        <span v-else>待发布</span>
        <button @click="testing ? cancel() : probe(bound.map((v) => v.u))">
          <Activity />{{ testing ? "取消" : "检查绑定节点" }}
        </button>
      </div>
      <p v-for="v in bound" :key="v.u">
        {{ v.n.name }} · {{ labels[v.k] }} · {{ v.u }}　{{ result(v.n, v.u, current.id, target) }}
      </p>
      <p v-if="!ready.length">
        请先检查绑定节点，已就绪的节点会优先显示。带有 GitHub 备用链接的原始附件可直接下载。
      </p>
      <p v-if="busy">读取文件中…</p>
      <p role="status">{{ message }}</p>
      <div class="actions tools" v-if="files.length > 50">
        <label class="search"
          ><Search /><input v-model="fileFilter" @input="fileCount = 50" placeholder="搜索文件路径"
        /></label>
        <span>{{ matching.length }} 个文件</span>
      </div>
      <section class="panel" v-for="f in matching.slice(0, fileCount)" :key="f.path">
        <strong>{{ f.path }}</strong> · {{ size(f.size) }} ·
        {{ f.group || "文件" }}
        <p class="mono">SHA-256　{{ f.sha256 }}</p>
        <div class="actions" v-for="v in ready" :key="v.u">
          <template v-if="!['缺少文件', '长度不符或未知'].includes(checks[link(v.u, f.path)])"
            ><a :href="link(v.u, f.path)"><Download /> {{ v.n.name }} · {{ labels[v.k] }}</a
            ><button @click="copy(link(v.u, f.path))"><Copy />复制直链</button></template
          ><button :disabled="busy" @click="head(link(v.u, f.path), f)">检测文件</button
          ><small>{{ checks[link(v.u, f.path)] }}</small>
        </div>
        <div class="actions" v-if="f.github">
          <a :href="f.github" target="_blank" rel="noopener noreferrer"
            >GitHub 备用下载 <ArrowUpRight
          /></a>
          <button class="plain" @click="copy(f.github)"><Copy />复制备用直链</button>
        </div>
      </section>
      <button v-if="matching.length > fileCount" @click="fileCount += 50">显示更多文件</button>
    </div>
    <section v-else-if="section === 'deploy' && staticOnly" class="deploy-view">
      <h1>部署已登记的节点</h1>
      <p>仅供节点维护者使用。这里的命令从已发布的目录生成，不会向仓库写入数据。</p>
      <template v-if="chosen">
        <label
          >已发布的 Agent<select
            :value="chosen.id"
            @change="selected = ($event.target as HTMLSelectElement).value"
          >
            <option v-for="n in agents" :value="n.id" :key="n.id">{{ n.name }} · {{ n.id }}</option>
          </select></label
        >
        <Deployment :key="chosen.id" :repo="repo" :node="chosen" />
        <a :href="'https://github.com/' + repo + '/blob/main/registry/nodes/' + chosen.id + '.yaml'"
          >查看节点配置 <ArrowUpRight
        /></a>
      </template>
      <p v-else>暂无已启用的 Agent 节点</p>
    </section>
    <template v-else-if="section === 'projects'"
      ><div class="title projects-title">
        <h2>
          项目目录 <small>{{ projects.length }}</small>
        </h2>
        <label class="search"
          ><Search /><input v-model="filter" placeholder="搜索项目或 ID" aria-label="搜索项目名称或 ID"
        /></label>
      </div>
      <section class="table projects-table">
        <table>
          <thead>
            <tr>
              <th>项目</th>
              <th>上游来源</th>
              <th>最新发布</th>
              <th>绑定节点</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="x in projects" :key="x.id">
              <td>
                <button class="plain" @click="open(x)">
                  <span class="tile" :class="{ blue: x.id === 'toolbox' }">
                    <Database v-if="x.id === 'data'" /><BriefcaseBusiness
                      v-else-if="x.id === 'toolbox'"
                    /><Package v-else /> </span
                  ><span
                    >{{ x.name }}<small>{{ x.id }}</small></span
                  >
                </button>
              </td>
              <td>
                <span class="source-type"
                  ><Github v-if="x.type === 'github-release'" /><Package v-else />{{
                    labels[x.type]
                  }}</span
                >
              </td>
              <td>
                <span class="badge"><Tag />{{ x.latest?.version || "待发布" }}</span>
              </td>
              <td>
                <span class="node-total"
                  ><Server />{{ nodes.filter((n) => n.projects.includes(x.id)).length }} 个节点</span
                >
              </td>
              <td>
                <button class="files-btn" @click="open(x)">版本与文件 <ChevronRight /></button>
              </td>
            </tr>
          </tbody>
        </table>
        <div class="empty" v-if="!projects.length"><Package /> 无匹配项目</div>
      </section></template
    >
    <section v-else class="mirrors">
      <div class="title">
        <h1>镜像节点</h1>
        <button class="primary" @click="testing ? cancel() : probe(entries.map((v) => v.u))">
          <Activity />{{ testing ? "取消检测" : "检测所列入口" }}
        </button>
      </div>
      <p>只检测当前浏览器到节点的连接。双栈成功无法确认使用了 IPv6。</p>
      <div class="actions">
        <select aria-label="网络类型" v-model="family">
          <option value="">全部网络</option>
          <option value="ipv4">IPv4</option>
          <option value="ipv6">IPv6</option>
          <option value="dual">双栈</option></select
        ><select aria-label="选择项目" v-model="project">
          <option value="">全部项目</option>
          <option v-for="p in index.projects" :value="p.id">
            {{ p.name }}
          </option>
        </select>
      </div>
      <div class="node-grid">
        <div class="panel node-block" v-for="v in entries" :key="v.u + v.k">
          <div class="title">
            <strong
              ><span class="tile"><Cloud v-if="v.n.type === 's3'" /><Server v-else /></span>
              {{ v.n.name }}</strong
            ><span class="badge">{{ labels[v.k] }}</span>
          </div>
          <p class="node-url">
            {{ v.u }} <span v-if="v.n.region">· {{ v.n.region }}</span>
          </p>
          <div class="node-row" v-for="id in v.n.projects" :key="id">
            <span>{{ projectById.get(id)?.name || id }}</span>
            <small>{{ projectById.get(id)?.latest?.version || "—" }}</small>
            <span :class="{ online: result(v.n, v.u, id, projectById.get(id)?.latest) === '已就绪' }">{{
              result(v.n, v.u, id, projectById.get(id)?.latest)
            }}</span>
          </div>
        </div>
      </div>
      <p class="empty" v-if="!entries.length">此范围未配置独立入口</p>
    </section>
    <footer>
      <span
        >Distributor <span class="foot-sep">/</span> 目录版本
        {{ index.revision ? "r" + index.revision : "—" }}</span
      >
      <div>
        <a :href="'https://github.com/' + repo + '/pkgs/container/distributor'"
          ><Download />下载 Agent</a
        >
        <a v-if="staticOnly" :href="'https://github.com/' + repo + '/tree/main/registry'"
          >项目配置 <ArrowUpRight
        /></a>
        <a v-else :href="base + 'admin/#projects'">注册项目 <ArrowRight /></a>
        <a :href="base + 'docs/api/'">API 参考 <ArrowUpRight /></a>
      </div>
    </footer>
  </main>
</template>
