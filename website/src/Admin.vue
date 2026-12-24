<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from "vue"
import {
  LayoutDashboard,
  Terminal,
  Package,
  Server,
  Grid2x2,
  Workflow,
  GitPullRequest,
  Settings,
  RefreshCw,
  ChevronRight,
  Plus,
  Search,
  CheckCircle2,
  CircleDashed,
  BookOpen,
  ArrowUpRight,
  Activity,
  X,
  Copy,
  ChevronDown,
  Menu,
  Box,
  Cloud,
  ArrowRight,
} from "lucide-vue-next"
import Deployment from "./Deployment.vue"
import Brand from "./Brand.vue"
import Editor from "./Editor.vue"
import { api, ApiError } from "./client"
import TokenLogin from "./TokenLogin.vue"
import {pages,actor,authorize,lock,forget,remembered,repository,startSession} from "./pages-session"
import { base, catalog, date, short, endpoint, labels } from "./catalog"
import { allProjects, projectIDs, read, serialize, type Config, type Kind, type Files } from "./config"
const tabs = [
  ["overview", "概览", LayoutDashboard],
  ["projects", "项目管理", Package],
  ["nodes", "节点管理", Server],
  ["deploy", "节点部署", Terminal],
  ["matrix", "分发矩阵", Grid2x2],
  ["jobs", "发布任务", Workflow],
  ["changes", "变更记录", GitPullRequest],
  ["system", "系统检查", Settings],
] as const
const tab = ref("overview"),
  menu = ref(false),
  busy = ref(false),
  err = ref(""),
  note = ref(""),
  status = ref(0),
  state = ref<Config>(),
  editor = ref<Config>(),
  existing = ref(false),
  drawer = ref<Config>(),
  pr = ref<Config>(),
  restore = ref<Config>(),
  query = ref(""),
  filter = ref(""),
  choice = ref(""),
  action = ref("check")
const { index, nodes: publishedNodes, states, refresh, probe, testing, cancel, result, error } =
  catalog()
const title = computed(() => tabs.find((t) => t[0] === tab.value)?.[1])
const useGitHubWorkflow = computed(() => pages && !actor.value && !remembered.value)
const publishWorkflow = `https://github.com/${repository}/actions/workflows/publish.yml`
const r2Workflow = "https://github.com/jesongit/planet-data/actions/workflows/distributor-r2.yml"
const delegatedR2 = (node: Config) =>
  state.value?.repo === "jesongit/distributor" &&
  node.type === "s3" && node.id === "xdata" && node.target === "xdata"
function entries(kind: string) {
  return Object.entries((state.value?.files || {}) as Files)
    .filter(([name]) => name.startsWith("registry/" + kind + "/"))
    .map(([, v]) => read(v))
}
const projects = computed(() => entries("projects")),
  nodes = computed(() => entries("nodes")),
  runs = computed<Config[]>(() => state.value?.runs || []),
  prs = computed<Config[]>(() => state.value?.prs || [])
const agents = computed(() => publishedNodes.value.filter(n => n.enabled && n.type === "agent"))
const selectedAgent = ref("")
const chosen = computed(() => agents.value.find(n => n.id === selectedAgent.value) || agents.value[0])
const deployed = computed(() => publishedNodes.value.find(n=>n.type==="agent" && n.enabled && n.id===drawer.value?.id))
const isProject = computed(() => tab.value === "projects")
const rows = computed(() =>
  (isProject.value ? projects.value : nodes.value).filter(
    (x) =>
      (x.id + x.name).includes(query.value) &&
      (!filter.value || String(x.enabled) === filter.value),
  ),
)
const latest = (id: string) =>
  index.value.projects.find((x: Config) => x.id === id)?.latest
const matrix = computed(() =>
  nodes.value.flatMap((n) =>
    endpoint(n).flatMap(([k, u]) =>
      projectIDs(n, projects.value).map((id: string) => {
        const v = states.value[u]?.projects?.[id],
          target = latest(id)
        return {
          n,
          k,
          u,
          id,
          v,
          target,
          status: projects.value.find((x) => x.id === id)?.enabled
            ? result(n, u, id, target)
            : "已停用",
        }
      }),
    ),
  ),
)
const visible = computed(() =>
  matrix.value.filter(
    (x) =>
      (x.id + x.n.name + x.n.id + x.u + (x.target?.version || "")).includes(
        query.value,
      ) &&
      (!filter.value || x.status === filter.value),
  ),
)
const metrics = computed(() => [
  {
    label: "启用项目",
    number: projects.value.filter((p) => p.enabled).length,
    icon: Package,
    to: "projects",
  },
  { label: "注册节点", number: nodes.value.length, icon: Server, to: "nodes" },
  {
    label: pages?"近期变更":"待合并变更",
    number: pages?(state.value?.history?.length||0):prs.value.filter((p) => p.state === "open").length,
    icon: GitPullRequest,
    to: "changes",
  },
  {
    label: "失败任务",
    number: runs.value.filter((p) => p.status === "failure").length,
    icon: Workflow,
    to: "jobs",
  },
])
function reset() {
  menu.value = false
  editor.value = undefined
  drawer.value = undefined
  pr.value = undefined
  restore.value = undefined
  filter.value = query.value = note.value = err.value = ""
}
function navigate() {
  reset()
  tab.value =
    tabs.find((t) => t[0] === location.hash.slice(1))?.[0] || "overview"
  window.scrollTo(0, 0)
}
function go(to: string) {
  location.hash = to
  navigate()
}
async function execute(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  err.value = note.value = ""
  try {
    await task()
  } catch (e) {
    err.value = (e as Error).message
    status.value = (e as ApiError).status
    if ([401, 403].includes(status.value) && !state.value)
      err.value += "，请检查登录和管理员授权。"
  } finally {
    busy.value = false
  }
}
async function load() {
  await Promise.all([
    refresh(),
    api("state").then((s) => {
      state.value = s
    }),
  ])
  if (!projects.value.some((p) => p.enabled && p.id === choice.value))
    choice.value = projects.value.find((p) => p.enabled)?.id || ""
}
function edit(x?: Config, copy = false) {
  drawer.value = undefined
  existing.value = !!x && !copy
  editor.value = x
    ? {
        ...x,
        ...(copy ? { id: "", name: x.name + " 副本", enabled: false } : {}),
      }
    : isProject.value
      ? {
          id: "",
          name: "",
          enabled: true,
          source: { type: "github-release", repo: "" },
          rules: [],
          keep: 1,
        }
      : {
          id: "",
          name: "",
          enabled: true,
          type: "agent",
          endpoints: {},
          priority: 10,
          projects: [],
        }
  window.scrollTo(0, 0)
}
function closeEditor(){reset();execute(load)}
function created(p: Config) {
  if(pages){
    reset()
    window.scrollTo(0,0)
    execute(async()=>{
      note.value="已提交 "+short(p.sha)+"。请在发布任务中查看发布结果。"
      await load()
    })
    return
  }
  go("changes")
  execute(async () => {
    await load()
    note.value = "已创建变更 #" + p.number + "，等待校验和审查"
  })
}
function details(n: number) {
  execute(async () => {
    pr.value = await api("detail", { number: n })
  })
}
function merge() {
  if (!confirm("确认合并已审查的配置到 main？")) return
  execute(async () => {
    await api("merge", { number: pr.value!.number, head: pr.value!.head })
    pr.value = undefined
    await load()
    note.value = "已合并，请在发布任务中查看后续进度"
  })
}
function rollback() {
  execute(async () => {
    const { files } = await api("restore", { number: pr.value!.number })
    restore.value = await api("preview", {
      base: state.value!.base,
      changes: files,
    })
    pr.value = undefined
  })
}
function restorePreview(sha:string){
  execute(async()=>{
    restore.value=undefined
    restore.value=await api("restore",{sha,base:state.value!.base})
    window.scrollTo(0,0)
  })
}
function restorePR() {
  if(pages){
    execute(async()=>{
      const r=await api("save",restore.value)
      restore.value=undefined
      note.value="已提交恢复配置 "+short(r.sha)+"，请查看发布任务。"
      await load()
    })
    return
  }
  execute(async () => {
    const r = await api("create", { base: state.value!.base, ...restore.value })
    restore.value = undefined
    await load()
    note.value = "已创建恢复 PR #" + r.number
  })
}
function submit() {
  execute(async () => {
    const r = await api("dispatch", {
      project: choice.value,
      action: action.value,
    })
    await load()
    note.value = "已提交 " + r.id + " · Agent 将在下次轮询时检查"
  })
}
let cleanup:(()=>void)|undefined
function login(){
  if(actor.value){lock();return}
  execute(async()=>{
    await authorize("连接")
    if(!editor.value)await load()
  })
}
function removeToken(){
  if(confirm("仅删除当前浏览器中的令牌？如需撤销，请前往 GitHub 设置。"))forget()
}
onMounted(() => {
  if(pages)cleanup=startSession()
  navigate()
  window.addEventListener("hashchange", navigate)
  execute(load)
})
onUnmounted(() => {
  cleanup?.()
  cancel()
  window.removeEventListener("hashchange", navigate)
})
</script>
<template>
  <div class="admin">
    <TokenLogin v-if="pages" />
    <aside class="side" :class="{ expanded: menu }">
      <Brand /><span class="cap">工作空间</span>
      <button
        v-for="[id, label, icon] in tabs"
        :key="id"
        :class="{ active: tab === id }"
        @click="go(id)"
      >
        <component :is="icon" />{{ label
        }}<span class="count" v-if="id === 'changes' && metrics[2].number">{{
          metrics[2].number
        }}</span>
      </button>
      <div class="bottom">
        <a :href="base+'docs/'"><BookOpen />使用文档 <ArrowUpRight /></a
        ><a :href="base"><Box />公开目录 <ArrowUpRight /></a>
        <div class="identity" v-if="state">
          <span class="tile">{{ (pages?actor||"访客":state.actor)[0].toUpperCase() }}</span>
          <div>
            {{pages&&!actor?"浏览模式":"管理员"}}<small>{{ pages?actor||state.repo:state.actor }}</small>
          </div>
        </div>
      </div>
    </aside>
    <div class="workspace">
      <div class="top">
        <button class="mobile" @click="menu = !menu"><Menu /></button><span class="crumb">管理工作台</span>
        <ChevronRight class="crumb" /> <strong>{{ title }}</strong><span class="spacer"></span
        ><span v-if="state" class="badge neutral"
          >{{ state.local ? "本地沙箱" : "main" }} ·
          {{ short(state.base) }}</span
        ><button v-if="pages" :disabled="busy&&!actor" @click="login">{{actor?"锁定":remembered?"解锁":"连接 GitHub"}}</button><button v-if="!editor" @click="execute(load)" :disabled="busy">
          <RefreshCw />刷新
        </button>
      </div>
      <main>
        <p class="alert" v-if="err" role="alert">
          {{ err }} <button @click="execute(load)">重新加载</button>
        </p>
        <p class="success" role="status" v-if="note">{{ note }}</p>
        <p class="warn" v-if="state?.warning">{{state.warning}}</p>
        <p v-if="busy && !state">正在读取 main…</p>
        <template v-if="state">
          <Editor
            v-if="editor"
            :kind="tab as Kind"
            :initial="editor"
            :existing="existing"
            :state="state"
            @close="closeEditor"
            @saved="created"
          />
          <template v-else>
            <div class="title">
              <div>
                <h1>{{ title }}</h1>
                <p class="sub">
                  {{ state.repo }}　/　main　·　读取于 {{ date(state.now) }}
                </p>
              </div>
              <button
                class="primary"
                v-if="isProject || tab === 'nodes'"
                @click="edit()"
              >
                <Plus />新增{{ isProject ? "项目" : "节点" }}</button
              ><button
                class="primary"
                v-if="tab === 'overview'"
                @click="go('jobs')"
              >
                <Workflow />发布任务
              </button>
              <button
                class="primary"
                v-if="tab === 'matrix'"
                @click="
                  testing
                    ? cancel()
                    : probe(visible.filter((x) => x.n.enabled).map((x) => x.u))
                "
              >
                <Activity />{{ testing ? "取消检测" : "检测节点" }}
              </button>
            </div>
            <p class="warn" v-if="error">{{ error }} · 无法确认最新发布</p>
            <section v-if="tab === 'deploy' && !error" class="panel">
              <h3>部署已登记的节点</h3>
              <template v-if="chosen">
                <label>已发布的 Agent
                  <select :value="chosen.id" @change="selectedAgent = ($event.target as HTMLSelectElement).value">
                    <option v-for="n in agents" :value="n.id" :key="n.id">{{ n.name }} · {{ n.id }}</option>
                  </select>
                </label>
                <Deployment :key="chosen.id" :node="chosen" :repo="state.repo" :local="state.local" />
                <a :href="'https://github.com/' + state.repo + '/blob/main/registry/nodes/' + chosen.id + '.yaml'">
                  查看节点配置 <ArrowUpRight />
                </a>
              </template>
              <p v-else>暂无已发布的 Agent。请先在节点管理中登记并发布节点。</p>
            </section>
            <template v-if="tab === 'overview'">
              <div class="metrics">
                <button v-for="m in metrics" @click="go(m.to)">
                  <span class="tile"><component :is="m.icon" /></span
                  >{{ m.label }}<b>{{ m.number }}</b
                  ><ChevronRight />
                </button>
              </div>
              <section class="panel">
                <div class="title">
                  <h3>最近发布</h3>
                  <span class="badge neutral"
                    >静态目录 /
                    {{ index.revision ? "r" + index.revision : "未发布" }}</span
                  >
                </div>
                <div class="item" v-for="x in index.projects">
                  <Package /><strong>{{ x.name }}</strong
                  ><span>{{ x.latest?.version || "待发布" }}</span
                  ><small>{{ short(x.latest?.sha256) }}</small
                  ><button class="plain" @click="go('matrix')">
                    分发矩阵 <ArrowRight />
                  </button>
                </div>
                <p class="empty" v-if="!index.projects.length">暂无公开版本</p>
              </section>
              <div class="grid">
                <section class="panel">
                  <h3>节点观测</h3>
                  <p>
                    已检测 {{ Object.keys(states).length }} 个入口 ·
                    {{
                      matrix.filter((x) => x.status === "版本落后").length
                    }}
                    项已知落后
                  </p>
                  <button @click="go('matrix')">
                    查看并检测 <ArrowRight />
                  </button>
                </section>
                <section class="panel">
                  <h3>近期任务 · Actions</h3>
                  <p v-for="r in runs.slice(0, 3)">
                    {{ r.title }} · {{ labels[r.status] || r.status }}
                  </p>
                  <p v-if="!runs.length">暂无运行记录</p>
                </section>
              </div>
            </template>
            <template v-if="['projects', 'nodes', 'matrix'].includes(tab)">
              <div class="actions tools">
                <label class="search"
                  ><Search /><input
                    v-model="query"
                    :placeholder="
                      tab === 'matrix'
                        ? '搜索项目、节点或版本'
                        : '搜索名称或 ID'
                    "
                /></label>
                <select v-model="filter" aria-label="状态筛选">
                  <option value="">全部状态</option>
                  <template v-if="tab === 'matrix'"
                    ><option
                      v-for="v in [...new Set(matrix.map((x) => x.status))]"
                    >
                      {{ v }}
                    </option></template
                  ><template v-else
                    ><option value="true">已启用</option>
                    <option value="false">已停用</option></template
                  >
                </select>
              </div>
              <section class="table registry" v-if="tab !== 'matrix'">
                <table>
                  <thead>
                    <tr>
                      <th>名称 / ID</th>
                      <th>{{ isProject ? "来源" : "类型" }}</th>
                      <th>登记状态</th>
                      <th>{{ isProject ? "绑定节点" : "同步范围" }}</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="x in rows" :key="x.id">
                      <td>
                        <button class="plain" @click="drawer = x">
                          <span class="tile"
                            ><Package v-if="isProject" /><Server v-else /></span
                          >{{ x.name }}</button
                        ><small>{{ x.id }}</small>
                      </td>
                      <td>{{ labels[x.type || x.source.type] }}</td>
                      <td>
                        <span class="badge" :class="{ neutral: !x.enabled }"
                          ><CheckCircle2 v-if="x.enabled" /><CircleDashed
                            v-else
                          />{{
                            x.archived
                              ? "已归档"
                              : x.enabled
                                ? "已启用"
                                : "已停用"
                          }}</span
                        >
                      </td>
                      <td>
                        {{
                          isProject
                            ? nodes.filter((n) => allProjects(n) ? x.enabled && !x.archived : n.projects.includes(x.id))
                                .length
                            : allProjects(x) ? "全部启用项目（含后续新增）" : x.projects.join(", ") || "无"
                        }}
                      </td>
                      <td>
                        <button @click="edit(x)">编辑</button>
                        <button class="plain" v-if="!isProject && x.type==='agent' && x.enabled" @click="drawer=x">部署命令</button>
                        <a v-if="!isProject && delegatedR2(x)" :href="r2Workflow" target="_blank" rel="noopener noreferrer">R2 任务 <ArrowUpRight /></a>
                        <button
                          class="plain"
                          v-if="isProject"
                          @click="edit(x, true)"
                        >
                          复制
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
                <div class="empty" v-if="!rows.length">
                  <Package />暂无匹配记录
                </div>
              </section>
              <template v-else
                ><section class="table matrix">
                  <table>
                    <thead>
                      <tr>
                        <th>项目 / 节点</th>
                        <th>网络入口</th>
                        <th>目标版本</th>
                        <th>实际版本</th>
                        <th>检测结果</th>
                        <th>最后同步</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr v-for="x in visible">
                        <td>
                          <strong>{{ x.id }}</strong
                          ><small
                            >{{ x.n.name }} · {{ labels[x.n.type] }}</small
                          >
                        </td>
                        <td>
                          {{ labels[x.k] }}<small>{{ x.u }}</small>
                        </td>
                        <td>
                          {{ x.target?.version || "—"
                          }}<small>{{ short(x.target?.sha256) }}</small>
                        </td>
                        <td>
                          {{ x.v?.version || "未知"
                          }}<small>{{ short(x.v?.sha256) }}</small>
                        </td>
                        <td>
                          <span
                            class="badge"
                            :class="{ neutral: x.status !== '已就绪' }"
                            ><CheckCircle2
                              v-if="x.status === '已就绪'"
                            /><CircleDashed v-else />{{ x.status }}</span
                          >
                        </td>
                        <td>{{ date(x.v?.synced_at) }}</td>
                      </tr>
                    </tbody>
                  </table>
                  <p v-if="!visible.length" class="empty">暂无绑定</p>
                </section>
                <p>
                  检测来自当前浏览器，仅核对节点报告的就绪清单。双栈入口无法单独证明
                  IPv6 可达。
                </p></template
              >
            </template>
            <template v-if="tab === 'jobs'"
              ><section class="panel">
                <h3>手动任务</h3>
                <div class="actions">
                  <select aria-label="项目" v-model="choice">
                    <option
                      v-for="p in projects.filter((x) => x.enabled)"
                      :value="p.id"
                    >
                      {{ p.name }}
                    </option></select
                  ><select v-model="action" aria-label="操作">
                    <option value="check">检查并发布</option>
                    <option value="dry-run">试运行</option>
                    <option value="sync">请求同步</option>
                    <option value="republish">重新发布</option></select
                  >
                  <a
                    v-if="useGitHubWorkflow && choice"
                    class="btn primary"
                    :href="publishWorkflow"
                    target="_blank"
                    rel="noopener noreferrer"
                  >到 GitHub 运行 <ArrowUpRight /></a>
                  <button
                    v-else
                    class="primary"
                    :disabled="busy || !choice"
                    @click="submit"
                  >
                    提交任务 <ArrowRight />
                  </button>
                </div>
                <p v-if="!choice">暂无启用的项目。</p>
                <p v-else-if="useGitHubWorkflow">
                  本机未保存授权，可直接用 GitHub 账号运行。打开 Run workflow，选择
                  <strong>main</strong>，将 action 设为 <code>{{ action }}</code>，
                  project 填 <code>{{ choice }}</code>，request_id 留空，再确认运行。
                </p>
                <p v-else-if="pages">
                  {{ actor ? "将使用已连接的 GitHub 账号 " + actor + " 提交任务。" : "已保存 GitHub 授权，提交时只需输入本地密码。" }}
                </p>
                <p>
                  中心每 5 分钟检查一次 GitHub 正式版，任务可能排队。需要提前检查时请选择「检查并发布」。Agent 自主轮询。
                </p>
                <p v-if="nodes.some(delegatedR2)">
                  配置跨仓库授权后，发布成功会通知 R2 同步。R2 也会每小时检查一次。如需手动执行，请在
                  <a :href="r2Workflow" target="_blank" rel="noopener noreferrer">R2 任务 <ArrowUpRight /></a>
                  中选择 main 分支并点击 Run workflow。
                </p>
              </section>
              <section class="panel">
                <h3>执行记录</h3>
                <div v-for="r in runs" class="item">
                  <Workflow /><span
                    >{{ r.title
                    }}<small
                      >{{ date(r.time) }} · {{ short(r.sha) }}</small
                    ></span
                  ><span
                    class="badge"
                    :class="{ neutral: r.status !== 'success' }"
                    >{{ labels[r.status] || r.status }}</span
                  ><span v-if="r.status === 'failure'">{{
                    r.error || "工作流失败，查看运行日志"
                  }}</span
                  ><a v-if="r.url" :href="r.url">原始运行 <ArrowUpRight /></a>
                </div>
                <p class="empty" v-if="!runs.length">暂无任务</p>
              </section></template
            >
            <template v-if="tab === 'changes'"
              ><section class="panel" v-if="restore">
                <h3>恢复配置差异</h3>
                <pre>{{ restore.diff }}</pre>
                <button class="primary" :disabled="busy" @click="restorePR">
                  {{pages?"确认恢复并发布":"确认建立恢复 PR"}}
                </button>
              </section>
              <section v-if="pages" class="panel">
                <h3>近期配置变更</h3>
                <p>恢复会创建新提交。新增项目或节点会改为停用，后续被改动的文件需手动核对。</p>
                <div class="item" v-for="p in state.history" :key="p.sha">
                  <strong>{{short(p.sha)}}</strong><span>{{p.title}}<small>{{date(p.time)}}</small></span>
                  <button v-if="p.canRestore" :disabled="busy" @click="restorePreview(p.sha)">预览恢复</button>
                  <a :href="p.url" rel="noopener noreferrer" target="_blank">GitHub <ArrowUpRight /></a>
                </div>
                <p v-if="!state.history.length" class="empty">暂无变更记录</p>
              </section>
              <section v-else class="panel">
                <div class="item" v-for="p in prs">
                  <GitPullRequest /><strong>#{{ p.number }}</strong
                  ><span
                    >{{ p.actor }}<small>{{ date(p.time) }}</small></span
                  ><span class="badge neutral">{{ labels[p.state] }}</span
                  ><button @click="details(p.number)">查看差异</button
                  ><a v-if="p.url" :href="p.url">GitHub <ArrowUpRight /></a>
                </div>
                <p v-if="!prs.length" class="empty">暂无变更记录</p>
              </section></template
            >
            <section class="panel" v-if="tab === 'system'">
              <h3>运行环境</h3>
              <p>站点 v1 · 静态修订 {{ index.revision || "未知" }}</p>
              <p>main　{{ state.base }}</p>
              <p v-if="!pages">GitHub 已连接 · {{ state.repo }}</p>
              <p v-for="(v, k) in state.configured">
                {{ k }}　{{ v ? "已配置" : "缺失" }}
              </p>
              <template v-if="pages">
                <p>{{actor?"已连接 · "+actor:"浏览模式"}} · {{state.repo}}</p>
                <p>保存配置需要 Contents 读写权限，手动提交任务还需要 Actions 读写权限。</p>
                <p>刷新或闲置 15 分钟会锁定后台。浏览器仅保存加密后的令牌。</p>
                <button v-if="remembered" @click="removeToken">忘记令牌</button>
              </template>
              <p v-if="!pages">合并权限　{{ state.canMerge ? "在允许名单" : "无" }}</p>
              <p v-if="!pages">
                仓库权限　{{
                  Object.keys(state.permissions || {})
                    .filter((k) => state!.permissions[k])
                    .join(" / ") || "未报告"
                }}
              </p>
              <p>批准主机　{{ state.hosts.join(" · ") }}</p>
              <p v-if="state.local" class="warn">
                本地使用临时 Git 仓库、独立测试身份和模拟审查。
              </p>
            </section>
          </template></template
        >
      </main>
    </div>
    <template v-if="pr || drawer"
      ><div class="shade" @click="drawer = pr = undefined"></div>
      <aside
        class="drawer"
        role="dialog"
        aria-label="详情"
        @keydown.esc="drawer = pr = undefined"
      >
        <button autofocus @click="drawer = pr = undefined"><X />关闭</button>
        <p class="alert" v-if="err">{{ err }}</p>
        <template v-if="pr"
          ><h2>变更 #{{ pr.number }}</h2>
          <p>{{ pr.actor }} · {{ short(pr.head) }}</p>
          <p>
            校验 {{ pr.passed ? "通过" : "未通过" }}　审查
            {{ pr.approved ? "通过" : "待审查" }}
          </p>
          <a v-if="pr.url" :href="pr.url">GitHub 审查 <ArrowUpRight /></a>
          <pre>{{ pr.diff }}</pre>
          <button
            v-if="pr.state === 'open'"
            :disabled="busy"
            class="primary"
            @click="merge"
          >
            确认合并</button
          ><button v-if="pr.state === 'merged'" @click="rollback">
            预览恢复 PR
          </button></template
        ><template v-if="drawer"
          ><h2>{{ drawer.name }}</h2>
          <template v-if="drawer.type==='agent' && drawer.enabled">
            <Deployment v-if="deployed && !error" :key="drawer.id" :node="deployed" :repo="state!.repo" :local="state!.local" />
            <p v-else class="warn">等待签名目录发布此节点或刷新后再试。</p>
          </template>
          <template v-else-if="delegatedR2(drawer)">
            <p v-if="allProjects(drawer)">R2 自动分发所有启用的项目，后续新增的项目也会加入。</p>
            <p>上传任务在 planet-data 仓库使用已有的存储授权，同步范围由本节点设置决定。配置跨仓库授权后，发布成功会通知 r2.pid.im 同步。每小时也会自动检查。</p>
            <a :href="r2Workflow" target="_blank" rel="noopener noreferrer">查看或运行 R2 任务 <ArrowUpRight /></a>
          </template>
          <pre>{{ serialize(drawer) }}</pre>
          <button @click="edit(drawer)">编辑配置</button></template
        >
      </aside></template
    >
  </div>
</template>
