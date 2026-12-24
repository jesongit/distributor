<script setup lang="ts">
import { ref, computed, watch } from "vue"
import {
  ArrowLeft,
  Plus,
  GitPullRequest,
  Copy,
  X,
  FileDiff,
} from "lucide-vue-next"
import {
  allProjects,
  projectIDs,
  serialize,
  read,
  validate,
  type Kind,
  type Config,
  type Files,
} from "./config"
import { api, copy, ApiError } from "./client"
import { settings } from "./deployment"
import { size } from "./catalog"
const props = defineProps<{
  kind: Kind
  initial: Config
  state: Config
  existing: boolean
}>()
const emit = defineEmits(["close", "saved"])
const model = ref<Config>(
    structuredClone(JSON.parse(JSON.stringify(props.initial))),
  ),
  raw = ref(""),
  error = ref(""),
  note = ref(""),
  busy = ref(false),
  preview = ref<any>(),
  conflict = ref(false),
  bind = ref<string[]>([])
const project = props.kind === "projects",
  source = computed(() => model.value.source)
const modeFor = (x:Config) => x.keep === 0 ? "all" : (x.keep ?? 1) === 1 ? "latest" : "recent"
const policy = ref(modeFor(model.value))
function changePolicy() {
  model.value.keep = policy.value==="all" ? 0 : policy.value==="latest" ? 1 : 3
}
const path = computed(
  () => "registry/" + props.kind + "/" + model.value.id + ".yaml",
)
const yaml = computed(() => serialize(model.value))
const all = (kind: Kind) =>
  Object.entries(props.state.files as Files)
    .filter(([k]) => k.startsWith("registry/" + kind + "/"))
    .map(([, v]) => read(v))
const nodes = computed(() => all("nodes")),
  projects = computed(() => all("projects"))
bind.value = nodes.value
  .filter((n) => allProjects(n) || n.projects.includes(model.value.id))
  .map((n) => n.id)
function changeScope(event: Event) {
  model.value.projects = (event.target as HTMLInputElement).checked
    ? ["*"]
    : projectIDs(model.value, projects.value)
}
watch(
  [yaml, bind],
  () => {
    preview.value = undefined
    error.value = ""
    note.value = ""
  },
  { deep: true },
)
const sample = ref(
  "toolbox.exe 102400\n资料-标准图.zip 204800\nupdate.json 480",
)
const matches = computed(() => {
  const result: string[] = [],
    paths = new Set<string>()
  for (const row of sample.value.split("\n")) {
    const [name, n] = row.split(/\s+/)
    if (!name) continue
    const rules = model.value.rules?.length
      ? model.value.rules
      : [{ match: "*" }]
    for (const r of rules) {
      const re = String(r.match)
        .split("*")
        .map((x) => x.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
        .join(".*")
      if (!new RegExp("^" + re + "$").test(name)) continue
      const dest = r.unzip
        ? (r.to || "") + "/[ZIP 成员]"
        : r.to
          ? r.to.endsWith("/")
            ? r.to + name
            : r.to
          : name
      result.push(
        name +
          " → " +
          dest +
          " · " +
          size(Number(n) || 0) +
          (paths.has(dest.toLowerCase()) ? " · 路径冲突" : ""),
      )
      paths.add(dest.toLowerCase())
    }
  }
  return result
})
const example = computed(
  () => `services:
  agent:
    image: ghcr.io/${props.state.repo.split("/")[0].toLowerCase()}/distributor:latest
    user: "10001:10001"
    read_only: true
    restart: unless-stopped
    ports: ["127.0.0.1:8080:8080"]
    volumes:
      - ./agent.yaml:/config/agent.yaml:ro
      - snapshots:/data
volumes:
  snapshots: {}
`,
)
function changeSource(e: Event) {
  const type = (e.target as HTMLSelectElement).value
  model.value.source = {
    type,
    ...(type === "github-release"
      ? { repo: "" }
      : type === "http"
        ? { url: "", version: "", sha256: "", path: "" }
        : { url: "", public_key: "" }),
  }
}
function imported() {
  try {
    const x = read(raw.value)
    if (props.existing && x.id !== props.initial.id)
      throw Error("不能修改现有 ID")
    validate(props.kind, x, props.state.hosts, props.state.local)
    model.value = x
    policy.value = modeFor(x)
    raw.value = ""
    bind.value = nodes.value
      .filter((n) => allProjects(n) || n.projects.includes(x.id))
      .map((n) => n.id)
  } catch (e) {
    error.value = String(e)
  }
}
function setDefault(key: string, e: Event) {
  const x = model.value
  const input = e.target as HTMLInputElement
  if (input.value === "") {
    if (x.defaults) {
      delete x.defaults[key]
      if (!Object.keys(x.defaults).length) delete x.defaults
    }
  } else {
    x.defaults ??= {}
    x.defaults[key] = input.valueAsNumber
  }
}
function changeNodeType() {
  if (model.value.type !== "agent") delete model.value.defaults
  if (model.value.type !== "s3") delete model.value.target
}
function optional(obj: Config, k: string, e: Event) {
  const v = (e.target as HTMLInputElement).value
  if (v) obj[k] = v
  else delete obj[k]
}
async function save(confirm = false) {
  busy.value = true
  error.value = ""
  conflict.value = false
  try {
    if (!props.existing && Object.hasOwn(props.state.files, path.value))
      throw Error("ID 已登记，请使用编辑入口")
    if (project && policy.value==="recent" && (!Number.isSafeInteger(model.value.keep) || model.value.keep<2))
      throw Error("请填写至少为 2 的整数")
    validate(props.kind, model.value, props.state.hosts, props.state.local)
    const changes: Files = { [path.value]: yaml.value }
    if (project)
      for (const n of all("nodes")) {
        if (allProjects(n)) continue
        const before = n.projects.includes(model.value.id),
          after = bind.value.includes(n.id)
        if (before === after) continue
        n.projects = after
          ? [...n.projects, model.value.id]
          : n.projects.filter((id: string) => id !== model.value.id)
        changes["registry/nodes/" + n.id + ".yaml"] = serialize(n)
      }
    if (confirm && props.state.direct) {
      emit("saved", await api("save", {changes,base:props.state.base}))
    } else if (confirm) {
      const pr = await api("create", {
        ...preview.value,
        base: props.state.base,
      })
      emit("saved", pr)
    } else
      preview.value = await api("preview", { changes, base: props.state.base })
  } catch (e) {
    error.value = (e as Error).message
    conflict.value = e instanceof ApiError && e.status === 409
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div>
    <button class="plain" :disabled="busy" @click="emit('close')"><ArrowLeft />返回列表</button>
    <h1>{{ existing ? "编辑" : "新增" }}{{ project ? "项目" : "节点" }}</h1>
    <div class="editor" :inert="busy">
      <section class="panel">
        <h3>基本信息</h3>
        <div class="grid">
          <label
            >ID<input
              aria-label="ID"
              v-model="model.id"
              :readonly="existing" /></label
          ><label>显示名称<input v-model="model.name" /></label>
        </div>
        <label>简介<textarea v-model="model.description" rows="2" /></label>
        <div class="actions">
          <label
            ><input
              type="checkbox"
              v-model="model.enabled"
              :disabled="model.archived"
            />
            启用</label
          ><label v-if="project"
            ><input
              type="checkbox"
              v-model="model.archived"
              @change="model.archived && (model.enabled = false)"
            />
            归档</label
          >
        </div>
        <p v-if="!model.enabled" class="warn">
          停用后从公开目录移除，影响
          {{
            project ? bind.length : projectIDs(model, projects).length
          }}
          项绑定。已有文件继续保留。
        </p>
        <template v-if="project">
          <h3>发布来源</h3>
          <label
            >来源类型<select :value="source.type" @change="changeSource">
              <option value="github-release">GitHub Release</option>
              <option value="http">固定 HTTP 文件</option>
              <option value="manifest">外部签名清单</option>
            </select></label
          >
          <template v-if="source.type === 'github-release'"
            ><label
              >仓库<input v-model="source.repo" placeholder="owner/repo"
            /></label>
            <label
              >固定标签<input
                :value="source.tag"
                @input="optional(source, 'tag', $event)"
                placeholder="留空取最新正式版"
            /></label>
            <label
              >协议适配<select
                :value="source.adapter || ''"
                @change="optional(source, 'adapter', $event)"
              >
                <option value="">普通附件</option>
                <option value="toolbox">工具箱</option>
                <option value="planet-data">资料分片</option>
              </select></label
            >
            <template v-if="source.adapter === 'planet-data'"
              ><div class="actions">
                <label v-for="t in ['thumb', 'standard', 'hd', 'original']"
                  ><input
                    type="checkbox"
                    :checked="source.tiers?.includes(t)"
                    @change="
                      source.tiers = source.tiers?.includes(t)
                        ? source.tiers.filter((v: string) => v !== t)
                        : [...(source.tiers || []), t]
                    "
                  />
                  {{ t }}</label
                >
              </div>
              <label
                ><input type="checkbox" v-model="source.extract_images" />
                展开在线图片</label>
              <label
                ><input type="checkbox" v-model="source.extract_json" />
                展开逐项 JSON 到 json/</label
              ></template
            ></template
          >
          <template v-else
            ><label>来源地址<input v-model="source.url" /></label
            ><template v-if="source.type === 'http'"
              ><div class="grid">
                <label>版本<input v-model="source.version" /></label
                ><label>文件路径<input v-model="source.path" /></label>
              </div>
              <label>SHA-256<input v-model="source.sha256" /></label></template
          ></template>
          <label v-if="source.adapter || source.type === 'manifest'"
            >上游公钥<input v-model="source.public_key"
          /></label>
          <label>版本保留策略
            <select v-model="policy" @change="changePolicy">
              <option value="latest">仅保留最新版（默认）</option>
              <option value="recent">保留最近 N 个版本</option>
              <option value="all">永久保留</option>
            </select>
          </label>
          <label v-if="policy==='recent'">保留数量（含最新版）
            <input type="number" min="2" step="1" v-model.number="model.keep" />
          </label>
          <p>官网只展示最新版。节点同步成功后会清理超出保留数量的旧版本。增加数量不会自动下载历史版本。</p>
          <template v-if="!source.adapter"
            ><h3>附件筛选与映射</h3>
            <div v-for="(r, i) in model.rules" :key="i" class="rule">
              <div class="grid">
                <label>匹配<input v-model="r.match" /></label
                ><label
                  >映射到<input
                    :value="r.to"
                    @input="optional(r, 'to', $event)"
                    placeholder="目录/ 或新文件名"
                /></label>
              </div>
              <label><input type="checkbox" v-model="r.unzip" /> 解压 ZIP</label
              ><label v-if="r.unzip"
                >成员筛选<input
                  :value="r.member"
                  @input="optional(r, 'member', $event)" /></label
              ><button @click="model.rules.splice(i, 1)">移除规则</button>
            </div>
            <button @click="(model.rules ||= []).push({ match: '*' })">
              <Plus />添加规则
            </button>
            <details>
              <summary>预览附件规则 · {{ matches.length }} 项命中</summary>
              <p>
                离线文件名和字节数，只模拟 *
                通配符。实际解压和冲突以试运行为准。
              </p>
              <textarea v-model="sample" />
              <p v-for="item in matches">{{ item }}</p>
            </details></template
          >
          <h3>绑定节点</h3>
          <label v-for="n in nodes"
            ><input type="checkbox" v-model="bind" :value="n.id" :disabled="allProjects(n)" />
            {{ n.name }} · {{ n.type }}<span v-if="allProjects(n)"> · 启用后自动加入</span></label
          >
          <p v-if="!nodes.length">
            请先登记节点，或在保存项目后添加绑定。
          </p></template
        >
        <template v-else
          ><h3>网络入口</h3>
          <label
            >节点类型<select
              v-model="model.type"
              @change="changeNodeType"
            >
              <option value="agent">Agent</option>
              <option value="s3">S3 / R2</option>
              <option value="http">HTTP</option>
            </select></label
          >
          <p v-if="model.type==='agent'">无域名可用公网 IP，IPv4 填 http://公网IPv4:8080，IPv6 填 http://[公网IPv6]:8080，双栈栏留空。IP 须预先加入批准主机。明文 HTTP 仅适合非敏感公开文件。</p>
          <label v-for="k in ['ipv4', 'ipv6', 'dual']"
            >{{ k === "dual" ? "双栈" : k.toUpperCase()
            }}<input
              :value="model.endpoints[k]"
              placeholder="https://..."
              @input="optional(model.endpoints, k, $event)"
          /></label>
          <div class="grid">
            <label
              >地域<input
                :value="model.region"
                @input="optional(model, 'region', $event)" /></label
            ><label
              >公开优先级<input type="number" v-model.number="model.priority"
            /></label>
          </div>
          <label v-if="model.type === 's3'"
            >存储别名<input v-model="model.target"
          /></label>
          <template v-if="model.type === 'agent'">
            <h3>服务器默认值</h3>
            <p>留空使用镜像默认值。发布后随同步生效，服务器可覆盖并设置硬上限。</p>
            <div class="grid">
              <label v-for="f in settings" :key="f.key">{{f.label}}
                <input type="number" :value="model.defaults?.[f.key]" :placeholder="String(f.value)" :min="f.min" :max="f.max" @input="setDefault(f.key,$event)"/>
              </label>
            </div>
            <p>默认本机上限为总带宽 150 Mbps、单请求 50 Mbps、存储 100 GiB、并发 8，同步间隔至少 30 秒。提高上限需在服务器上调整。</p>
          </template>
          <h3>同步项目</h3>
          <label><input type="checkbox" :checked="allProjects(model)" @change="changeScope" />
            全部启用项目（含后续新增）</label>
          <p v-if="allProjects(model)">当前覆盖 {{ projectIDs(model, projects).length }} 个项目。项目启用后自动加入，停用或归档后停止更新。</p>
          <template v-else>
            <label v-for="p in projects" :key="p.id"
              ><input type="checkbox" v-model="model.projects" :value="p.id" />
              {{ p.name }}</label
            >
          </template></template
        >
      </section>
      <aside>
        <section class="panel">
          <div class="title">
            <h3>YAML 预览</h3>
            <button @click="copy(yaml).then((v) => (note = v))">
              <Copy />复制
            </button>
          </div>
          <pre>{{ yaml }}</pre>
          <details>
            <summary>导入 YAML</summary>
            <textarea v-model="raw" rows="9" /><button @click="imported">
              应用到表单
            </button>
          </details>
        </section>
        <section v-if="model.type === 'agent'" class="panel">
          <h3>部署节点</h3>
          <p>发布成功后，在节点管理列表点击「部署命令」即可复制 docker run。</p>
          <details><summary>手动配置 Compose</summary>
          <p>先在 agent.yaml 中配置 ID、中心、公钥及本地权限。</p>
          <pre>{{ example }}</pre>
          <button @click="copy(example).then((v) => (note = v))">
            复制 Compose</button
          ><button
            @click="copy('docker compose up -d').then((v) => (note = v))"
          >
            复制启动命令
          </button></details>
        </section>
      </aside>
    </div>
    <section v-if="preview" class="panel">
      <h3>实际变更 · main / {{ state.base.slice(0, 8) }}</h3>
      <pre>{{ preview.diff }}</pre>
    </section>
    <div class="save">
      <p role="alert" v-if="error" class="alert">{{ error }}</p>
      <p v-if="note">{{ note }}</p>
      <button v-if="conflict" @click="copy(yaml).then(v=>v==='已复制'?emit('close'):note=v)">
        复制草稿并重新加载
      </button>
      <template v-if="state.direct">
        <button :disabled="busy" @click="save(false)"><FileDiff />预览差异</button>
        <button class="primary" :disabled="busy" @click="save(true)">{{busy?"处理中…":"保存并发布"}}</button>
      </template>
      <button v-else :disabled="busy" class="primary" @click="save(!!preview)">
        <GitPullRequest v-if="preview" /><FileDiff v-else />{{
          busy ? "处理中…" : preview ? "确认创建 PR" : "预览差异"
        }}
      </button>
    </div>
  </div>
</template>
