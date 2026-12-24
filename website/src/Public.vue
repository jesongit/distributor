<script setup lang="ts">
import { computed, onMounted, ref } from "vue"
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
  Network,
  CheckCircle2,
} from "lucide-vue-next"
import Deployment from "./Deployment.vue"
import Brand from "./Brand.vue"
import { base, catalog, metadata, size, endpoint, route, labels } from "./catalog"
import type { Config } from "./config"
defineProps<{ repo: string }>()
const staticOnly = import.meta.env.PUBLIC_STATIC_ONLY === "true"
const {
  index,
  nodes,
  error,
  loading,
  refresh,
  states,
  probe,
  testing,
  cancel,
  result,
} = catalog()
const section = ref("projects"),
  filter = ref(""),
  family = ref(""),
  project = ref(""),
  current = ref<Config>(),
  history = ref<Config[]>([]),
  manifest = ref<Config>(),
  target = ref<Config>(),
  message = ref(""),
  busy = ref(false)
const projects = computed(() =>
  index.value.projects.filter((x: Config) =>
    (x.name + x.id).includes(filter.value),
  ),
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
const bound = computed(() =>
  entries.value.filter((v) => v.n.projects.includes(current.value?.id)),
)
const ready = computed(() =>
  bound.value.filter(
    (v) => result(v.n, v.u, current.value!.id, target.value) === "已就绪",
  ),
)
const checks = ref<Record<string,string>>({})
async function head(url:string, file:Config){
 if(busy.value)return
 busy.value=true
 try{
 const res=await fetch(url,{method:"HEAD",signal:AbortSignal.timeout(5000),credentials:"omit",redirect:"error",cache:"no-store"})
 checks.value[url]=res.status===404?"缺少文件":!res.ok?"HTTP "+res.status:res.headers.get("content-length")===String(file.size)?"长度一致":"长度不符或未知"
 }catch{checks.value[url]="无法读取，请检查网络或跨域权限"}finally{busy.value=false}
}
let requestId=0
async function open(p: Config) {
  target.value=undefined
  const turn=++requestId
  current.value = p
  history.value = []
  manifest.value = undefined
  family.value = ""
  project.value = ""
  if (!p.latest) return
  try {
    const h=await metadata("projects/" + p.id + "/versions.json")
    if(turn!==requestId)return
    history.value=h.versions.reverse()
    await version(p.latest)
  } catch {
    message.value = "版本目录不可读"
  }
}
async function version(r: Config) {
  const turn=++requestId
  target.value = r
  manifest.value = undefined
  busy.value = true
  message.value = ""
  try {
    const data=await metadata(r.path)
    if(turn===requestId)manifest.value=data
  } catch {
    message.value = "无法读取清单"
  } finally {
    busy.value = false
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
function tab(s: string) {
  if (staticOnly && (s === 'deploy' || location.hash === '#deploy'))
    window.history.replaceState(null, "", s === 'deploy' ? '#deploy' : location.pathname + location.search)
  section.value = s
  current.value = undefined
  message.value = ""
}
const agents = computed(() => nodes.value.filter(n => n.enabled && n.type === "agent"))
const selected = ref("")
const chosen = computed(() => agents.value.find(n=>n.id===selected.value) || agents.value[0])
onMounted(() => {
  if (staticOnly && location.hash === "#deploy") tab("deploy")
  refresh()
})
</script>
<template>
  <header>
    <div class="wrap bar">
      <Brand />
      <nav>
        <button
          :class="{ active: section === 'projects' }"
          @click="tab('projects')"
        >
          项目</button
        ><button :class="{ active: section === 'nodes' }" @click="tab('nodes')">
          节点</button
        ><button v-if="staticOnly" :class="{active:section==='deploy'}" @click="tab('deploy')">部署</button>
        <a :href="base + 'docs/'"><BookOpen />文档</a>
      </nav>
      <a v-if="staticOnly" :href="'https://github.com/' + repo + '/actions'" class="btn">发布记录 <ArrowUpRight /></a>
      <a v-else href="/admin/" class="btn">管理后台 <ArrowUpRight /></a>
    </div>
  </header>
  <main class="wrap public">
    <section class="hero" v-if="!current && section === 'projects'">
      <div>
        <span class="overline">DISTRIBUTOR　 /　资源目录</span>
        <h1>公开资源，按版本获取</h1>
        <p>查阅发布历史，核对文件摘要，选择已就绪的镜像节点。</p>
        <div class="actions">
          <a
            class="btn primary"
            :href="'https://github.com/' + repo + '/pkgs/container/distributor'"
            ><Download />下载 Agent</a
          ><button v-if="staticOnly" class="btn" @click="tab('deploy')">部署节点 <ArrowUpRight /></button><a v-else class="btn" :href="base + 'docs/#部署节点'">部署节点 <ArrowUpRight /></a
          ><a v-if="staticOnly" class="plain" :href="'https://github.com/' + repo + '/tree/main/registry'">项目配置 <ArrowRight /></a>
          <a v-else class="plain" href="/admin/#projects">注册项目 <ArrowRight /></a>
        </div>
      </div>
      <svg class="graph" viewBox="0 0 360 200" fill="none" aria-hidden="true">
        <defs>
          <pattern
            id="grid"
            width="16"
            height="16"
            patternUnits="userSpaceOnUse"
          >
            <circle cx="1" cy="1" r="1" fill="#208a7e" opacity=".23" />
          </pattern>
        </defs>
        <rect width="360" height="200" fill="url(#grid)" />
        <path
          d="M62 56L180 120 298 56M180 30V120L62 174M180 120L298 174"
          stroke="#289e8c"
          stroke-width="2"
          stroke-dasharray="4 5"
        />
        <g
          v-for="([x, y], i) in [
            [62, 50],
            [298, 50],
            [62, 158],
            [298, 158],
            [180, 93],
          ]"
          :key="i"
          :transform="
            'translate(' +
            x +
            ' ' +
            y +
            ') scale(' +
            (i === 4 ? 1.55 : 0.85) +
            ')'
          "
        >
          <path
            d="M-30 0L0 16L30 0V10L0 26L-30 10Z"
            fill="#95d7c7"
            stroke="#188374"
          />
          <path d="M0 -16L30 0L0 16L-30 0Z" fill="white" stroke="#188374" />
          <g
            v-if="i === 4"
            v-for="d in [1, 2]"
            :key="d"
            :transform="'translate(0 -' + d * 15 + ')'"
          >
            <path
              d="M-30 0L0 16L30 0V10L0 26L-30 10Z"
              fill="#087469"
              stroke="#075950"
            />
            <path d="M0 -16L30 0L0 16L-30 0Z" fill="#44c5a8" stroke="#075950" />
            <circle cx="-21" cy="10" r="1.5" fill="white" />
          </g>
          <circle v-else r="5" fill="#128477" />
        </g>
      </svg>
    </section>
    <div v-if="error" class="alert">
      {{ error }} <button @click="refresh">重试</button>
    </div>
    <p v-if="loading">正在读取公开目录…</p>
    <div v-else-if="current">
      <button class="plain" @click="tab('projects')">
        项目目录 <ChevronRight /> {{ current.id }}
      </button>
      <h1>{{ current.name }}</h1>
      <p>{{ current.description }}</p>
      <div class="actions">
        <label
          >历史版本
          <select
            :value="target?.revision"
            @change="
              version(
                history.find(
                  (r) =>
                    r.revision ===
                    Number(($event.target as HTMLSelectElement).value),
                )!,
              )
            "
          >
            <option v-for="r in history" :key="r.revision" :value="r.revision">
              {{ r.version }} · r{{ r.revision }}
            </option>
          </select></label
        >
        <button @click="testing ? cancel() : probe(bound.map((v) => v.u))">
          <Activity />{{ testing ? "取消" : "检查绑定节点" }}
        </button>
      </div>
      <p v-for="v in bound" :key="v.u">
        {{ v.n.name }} · {{ labels[v.k] }} · {{ v.u }}　{{
          result(v.n, v.u, current.id, target)
        }}
        · 实际 {{ states[v.u]?.projects?.[current.id]?.version || "未知" }}
      </p>
      <p v-if="!ready.length">
        尚无已确认的下载入口。请检查节点，或核对节点 /status.json 的清单摘要。
      </p>
      <p v-if="busy">读取文件中…</p>
      <p role="status">{{ message }}</p>
      <section class="panel" v-for="f in manifest?.files" :key="f.path">
        <strong>{{ f.path }}</strong> · {{ size(f.size) }} ·
        {{ f.group || "文件" }}
        <p class="mono">SHA-256　{{ f.sha256 }}</p>
        <div class="actions" v-for="v in ready" :key="v.u">
          <template v-if="!['缺少文件','长度不符或未知'].includes(checks[link(v.u,f.path)])"><a :href="link(v.u, f.path)"
            ><Download /> {{ v.n.name }} · {{ labels[v.k] }}</a
          ><button @click="copy(link(v.u, f.path))"><Copy />复制直链</button></template><button :disabled="busy" @click="head(link(v.u,f.path),f)">检测文件</button><small>{{checks[link(v.u,f.path)]}}</small>
        </div>
      </section>
    </div>
    <section v-else-if="section==='deploy' && staticOnly" style="max-width:760px;margin:32px auto">
      <h1>部署已登记的节点</h1>
      <p>仅供节点维护者使用。这里的命令从已发布的目录生成，不会向仓库写入数据。</p>
      <template v-if="chosen">
        <label>已发布的 Agent<select :value="chosen.id" @change="selected=($event.target as HTMLSelectElement).value">
          <option v-for="n in agents" :value="n.id" :key="n.id">{{n.name}} · {{n.id}}</option>
        </select></label>
        <Deployment :key="chosen.id" :repo="repo" :node="chosen"/>
        <a :href="'https://github.com/' + repo + '/blob/main/registry/nodes/' + chosen.id + '.yaml'">查看节点配置 <ArrowUpRight/></a>
      </template>
      <p v-else>暂无已启用的 Agent 节点</p>
    </section>
    <template v-else-if="section === 'projects'"
      ><div class="title">
        <h2>
          项目目录 <small>{{ projects.length }}</small>
        </h2>
        <label class="search"
          ><Search /><input v-model="filter" placeholder="搜索项目名称或 ID"
        /></label>
      </div>
      <section class="table">
        <table>
          <thead>
            <tr>
              <th>项目</th>
              <th>上游来源</th>
              <th>最新发布</th>
              <th>绑定节点</th>
              <th>查看</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="x in projects" :key="x.id">
              <td>
                <button class="plain" @click="open(x)">
                  <span class="tile"><Package /></span>{{ x.name }}</button
                ><small>{{ x.id }}</small>
              </td>
              <td>{{ labels[x.type] }}</td>
              <td>
                <span class="badge">{{ x.latest?.version || "待发布" }}</span>
              </td>
              <td>
                {{ nodes.filter((n) => n.projects.includes(x.id)).length }}
              </td>
              <td>
                <button class="plain" @click="open(x)">
                  版本与文件 <ChevronRight />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div class="empty" v-if="!projects.length"><Package /> 无匹配项目</div>
      </section></template
    >
    <template v-else
      ><div class="title">
        <h2>镜像节点</h2>
        <button @click="testing ? cancel() : probe(entries.map((v) => v.u))">
          <Activity />{{ testing ? "取消检测" : "检测所列入口" }}
        </button>
      </div>
      <p>只检测当前浏览器到节点的连接。双栈成功无法确认使用了 IPv6。</p>
      <div class="actions">
        <select v-model="family">
          <option value="">全部网络</option>
          <option value="ipv4">IPv4</option>
          <option value="ipv6">IPv6</option>
          <option value="dual">双栈</option></select
        ><select v-model="project">
          <option value="">全部项目</option>
          <option v-for="p in index.projects" :value="p.id">
            {{ p.name }}
          </option>
        </select>
      </div>
      <div class="panel" v-for="v in entries" :key="v.u + v.k">
        <div class="title">
          <strong><Server /> {{ v.n.name }} · {{ labels[v.n.type] }}</strong
          ><span class="badge">{{ labels[v.k] }}</span>
        </div>
        <p>{{ v.u }} · {{ v.n.region || "地域未标注" }}</p>
        <p v-for="id in v.n.projects">
          {{ id }}　目标
          {{
            index.projects.find((p: Config) => p.id === id)?.latest?.version ||
            "—"
          }}　实际 {{ states[v.u]?.projects?.[id]?.version || "未知" }} ·
          {{
            result(
              v.n,
              v.u,
              id,
              index.projects.find((p: Config) => p.id === id)?.latest,
            )
          }}
        </p>
      </div>
      <p class="empty" v-if="!entries.length">此范围未配置独立入口</p></template
    >
    <footer>
      Distributor　 /　静态目录
      {{ index.revision ? "r" + index.revision : "未发布" }}
      <a :href="base + 'docs/api/'">API 参考 <ArrowUpRight /></a>
    </footer>
  </main>
</template>
