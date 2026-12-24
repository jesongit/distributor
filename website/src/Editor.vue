<script setup lang="ts">
import { ref, computed, watch } from "vue"
import { ArrowLeft, Plus, GitPullRequest, Copy, X, FileDiff } from "lucide-vue-next"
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
import { suggestedID, repositoryName, nodeAddress } from "./quick"
import { size } from "./catalog"
const props = defineProps<{
  kind: Kind
  initial: Config
  state: Config
  existing: boolean
}>()
const emit = defineEmits(["close", "saved"])
const model = ref<Config>(structuredClone(JSON.parse(JSON.stringify(props.initial)))),
  raw = ref(""),
  error = ref(""),
  note = ref(""),
  busy = ref(false),
  preview = ref<any>(),
  conflict = ref(false),
  bind = ref<string[]>([])
const project = props.kind === "projects",
  source = computed(() => model.value.source)
const modeFor = (x: Config) => (x.keep === 0 ? "all" : (x.keep ?? 1) === 1 ? "latest" : "recent")
const policy = ref(modeFor(model.value))
function changePolicy() {
  model.value.keep = policy.value === "all" ? 0 : policy.value === "latest" ? 1 : 3
}
const path = computed(() => "registry/" + props.kind + "/" + model.value.id + ".yaml")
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
const automatic = ref({
  id: !props.existing && !model.value.id,
  name: !props.existing && !model.value.name,
})
const firstFamily = (x: Config) => ["dual", "ipv4", "ipv6"].find((k) => x.endpoints?.[k]) || "dual"
const primary = ref(firstFamily(model.value))
const address = ref(model.value.endpoints?.[primary.value] || "")
const extras = computed(() => ["dual", "ipv4", "ipv6"].filter((k) => k !== primary.value))
const activeBindings = computed(() =>
  nodes.value.filter((n) => n.enabled && (allProjects(n) || bind.value.includes(n.id))),
)
const scopeText = computed(() =>
  project
    ? activeBindings.value.map((n) => n.name).join("、") || "暂无绑定节点"
    : allProjects(model.value)
      ? "全部启用项目（含后续新增）"
      : model.value.projects.join("、") || "暂无绑定项目",
)
function suggest(name: string) {
  if (automatic.value.name) model.value.name = name
  if (automatic.value.id) model.value.id = suggestedID(name, project ? "project" : "node")
}
function inputRepo(event: Event) {
  const repo = repositoryName((event.target as HTMLInputElement).value)
  source.value.repo = repo
  suggest(repo.split("/")[1] || "")
}
function inputAddress(event: Event) {
  address.value = (event.target as HTMLInputElement).value
  const entry = nodeAddress(address.value)
  const endpoints = model.value.endpoints
  if (!props.existing && entry.family !== primary.value && !endpoints[entry.family]) {
    delete endpoints[primary.value]
    primary.value = entry.family
  }
  if (entry.url) endpoints[primary.value] = entry.url
  else delete endpoints[primary.value]
  suggest(entry.name)
}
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
const sample = ref("toolbox.exe 102400\n资料-标准图.zip 204800\nupdate.json 480")
const matches = computed(() => {
  const result: string[] = [],
    paths = new Set<string>()
  for (const row of sample.value.split("\n")) {
    const [name, n] = row.split(/\s+/)
    if (!name) continue
    const rules = model.value.rules?.length ? model.value.rules : [{ match: "*" }]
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
    if (props.existing && x.id !== props.initial.id) throw Error("不能修改现有 ID")
    validate(props.kind, x, props.state.hosts, props.state.local)
    automatic.value = { name: false, id: false }
    primary.value = firstFamily(x)
    address.value = x.endpoints?.[primary.value] || ""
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
    if (
      project &&
      source.value.type === "github-release" &&
      !/^[A-Za-z0-9_-]+\/[A-Za-z0-9_.-]+$/.test(source.value.repo)
    )
      throw Error("请填写 GitHub 仓库地址或 owner/repo")
    if (!project && !Object.keys(model.value.endpoints).length) throw Error("请填写节点访问地址")
    if (!model.value.id || !model.value.name?.trim()) throw Error("请补全显示名称和 ID")
    if (!props.existing && Object.hasOwn(props.state.files, path.value))
      throw Error("ID 已登记，请更换 ID 或编辑已有配置")
    if (
      project &&
      policy.value === "recent" &&
      (!Number.isSafeInteger(model.value.keep) || model.value.keep < 2)
    )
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
      emit("saved", await api("save", { changes, base: props.state.base }))
    } else if (confirm) {
      const pr = await api("create", {
        ...preview.value,
        base: props.state.base,
      })
      emit("saved", pr)
    } else preview.value = await api("preview", { changes, base: props.state.base })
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
    <div class="quick-editor" :inert="busy">
      <section class="panel">
        <div class="title">
          <h3>{{ project ? "发布来源" : "节点入口" }}</h3>
          <label class="switch-enable"
            ><input type="checkbox" v-model="model.enabled" :disabled="model.archived" />启用</label
          >
        </div>
        <template v-if="project">
          <div class="source-grid">
            <label
              >来源类型<select :value="source.type" @change="changeSource">
                <option value="github-release">GitHub Release</option>
                <option value="http">固定 HTTP 文件</option>
                <option value="manifest">外部签名清单</option>
              </select></label
            >
            <label v-if="source.type === 'github-release'"
              >GitHub 仓库
              <input
                :value="source.repo"
                @input="inputRepo"
                placeholder="owner/repo 或 https://github.com/owner/repo"
              />
            </label>
            <label v-else>来源地址<input v-model="source.url" placeholder="https://…" /></label>
          </div>
          <template v-if="source.type === 'http'">
            <div class="grid">
              <label>版本<input v-model="source.version" /></label>
              <label>文件路径<input v-model="source.path" /></label>
            </div>
            <label>SHA-256<input v-model="source.sha256" /></label>
          </template>
          <label v-if="source.adapter || source.type === 'manifest'"
            >上游公钥<input v-model="source.public_key"
          /></label>
          <p class="sub" v-if="source.type === 'github-release' && !existing">
            填入有正式发布附件的公开仓库即可。默认分发最新正式版的全部附件，仅保留最新版。
          </p>
        </template>
        <template v-else>
          <div class="source-grid">
            <label
              >节点类型<select v-model="model.type" @change="changeNodeType">
                <option value="agent">Agent</option>
                <option value="s3">S3 / R2</option>
                <option value="http">HTTP</option>
              </select></label
            >
            <label
              >访问地址 · {{ primary === "dual" ? "双栈" : primary.toUpperCase() }}
              <input
                aria-label="访问地址"
                :value="address"
                @input="inputAddress"
                placeholder="cdn.example.com 或 https://cdn.example.com"
              />
            </label>
          </div>
          <label v-if="model.type === 's3'">存储别名<input v-model="model.target" /></label>
          <p class="sub" v-if="model.type === 'agent'">
            使用已批准的域名或公网 IP。域名默认 HTTPS，直接填 IP 默认 HTTP 8080，IPv6
            请加方括号。发布后到「节点部署」复制启动命令。
          </p>
        </template>
        <div class="grid">
          <label
            >显示名称<input
              v-model="model.name"
              @input="automatic.name = false"
              placeholder="自动生成，可修改"
          /></label>
          <label
            >ID<input
              aria-label="ID"
              v-model="model.id"
              @input="automatic.id = false"
              :readonly="existing"
              placeholder="自动生成，可修改"
          /></label>
        </div>
        <div class="quick-info" v-if="model.enabled">
          <span v-if="project"
            >{{
              source.tag ||
              (source.type === "github-release" ? "最新正式版" : source.version || "上游版本")
            }}
            ·
            {{
              policy === "latest"
                ? "仅保留最新版"
                : policy === "all"
                  ? "永久保留"
                  : "保留最近 " + model.keep + " 个版本"
            }}</span
          >
          <span v-else-if="model.endpoints[primary]">{{ model.endpoints[primary] }}</span>
          <span>{{ project ? "绑定节点" : "同步范围" }} · {{ scopeText }}</span>
        </div>
        <p v-else class="warn">
          {{
            model.archived
              ? "项目已归档，取消归档后可重新启用。"
              : "已停用，发布后将从公开目录移除。"
          }}已有文件不主动删除。
        </p>
      </section>
      <details class="panel advanced">
        <summary>
          高级设置
          <span>{{
            project ? "简介、版本、附件、节点与归档" : "简介、网络线路、限速与同步范围"
          }}</span>
        </summary>
        <label>简介<textarea v-model="model.description" rows="2" /></label>
        <template v-if="project">
          <template v-if="source.type === 'github-release'">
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
              <label><input type="checkbox" v-model="source.extract_images" /> 展开在线图片</label>
              <label
                ><input type="checkbox" v-model="source.extract_json" /> 展开逐项 JSON 到
                json/</label
              ></template
            ></template
          >
          <label
            >版本保留策略
            <select v-model="policy" @change="changePolicy">
              <option value="latest">仅保留最新版（默认）</option>
              <option value="recent">保留最近 N 个版本</option>
              <option value="all">永久保留</option>
            </select>
          </label>
          <label v-if="policy === 'recent'"
            >保留数量（含最新版）
            <input type="number" min="2" step="1" v-model.number="model.keep" />
          </label>
          <p>
            官网只展示最新版。节点同步成功后会清理超出保留数量的旧版本。增加数量不会自动下载历史版本。
          </p>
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
                >成员筛选<input :value="r.member" @input="optional(r, 'member', $event)" /></label
              ><button @click="model.rules.splice(i, 1)">移除规则</button>
            </div>
            <button @click="(model.rules ||= []).push({ match: '*' })"><Plus />添加规则</button>
            <details>
              <summary>预览附件规则 · {{ matches.length }} 项命中</summary>
              <p>离线文件名和字节数，只模拟 * 通配符。实际解压和冲突以试运行为准。</p>
              <textarea v-model="sample" />
              <p v-for="item in matches">{{ item }}</p>
            </details></template
          >
          <h3>绑定节点</h3>
          <label v-for="n in nodes"
            ><input type="checkbox" v-model="bind" :value="n.id" :disabled="allProjects(n)" />
            {{ n.name }} · {{ n.type }}<span v-if="allProjects(n)"> · 启用后自动加入</span></label
          >
          <p v-if="!nodes.length">请先登记节点，或在保存项目后添加绑定。</p>
          <template v-if="existing || model.archived">
            <h3>项目状态</h3>
            <label
              ><input
                type="checkbox"
                v-model="model.archived"
                @change="model.archived && (model.enabled = false)"
              />
              归档项目</label
            >
            <p class="sub">
              归档会停用项目。发布后从公开目录下架并停止更新，配置和已分发文件保留，旧链接可能仍可访问。恢复时取消归档、重新启用并发布。
            </p>
          </template>
        </template>
        <template v-else>
          <h3>其他网络入口</h3>
          <div class="grid">
            <label v-for="k in extras" :key="k"
              >{{ k === "dual" ? "双栈" : k.toUpperCase() }}
              <input
                :value="model.endpoints[k]"
                placeholder="https://..."
                @input="optional(model.endpoints, k, $event)"
              />
            </label>
          </div>
          <div class="grid">
            <label
              >地域<input :value="model.region" @input="optional(model, 'region', $event)" /></label
            ><label>公开优先级<input type="number" v-model.number="model.priority" /></label>
          </div>
          <template v-if="model.type === 'agent'">
            <h3>服务器默认值</h3>
            <p>留空使用镜像默认值。发布后随同步生效，服务器可覆盖并设置硬上限。</p>
            <div class="grid">
              <label v-for="f in settings" :key="f.key"
                >{{ f.label }}
                <input
                  type="number"
                  :value="model.defaults?.[f.key]"
                  :placeholder="String(f.value)"
                  :min="f.min"
                  :max="f.max"
                  @input="setDefault(f.key, $event)"
                />
              </label>
            </div>
            <p>
              默认本机上限为总带宽 150 Mbps、单请求 50 Mbps、存储 100 GiB、并发 8，同步间隔至少 30
              秒。提高上限需在服务器上调整。
            </p>
          </template>
          <h3>同步项目</h3>
          <label
            ><input type="checkbox" :checked="allProjects(model)" @change="changeScope" />
            全部启用项目（含后续新增）</label
          >
          <p v-if="allProjects(model)">
            当前覆盖
            {{
              projectIDs(model, projects).length
            }}
            个项目。项目启用后自动加入，停用或归档后停止更新。
          </p>
          <template v-else>
            <label v-for="p in projects" :key="p.id"
              ><input type="checkbox" v-model="model.projects" :value="p.id" /> {{ p.name }}</label
            >
          </template></template
        >
      </details>
      <details class="panel advanced">
        <summary>YAML 配置 <span>预览与导入</span></summary>
        <div class="title">
          <h3>YAML 预览</h3>
          <button @click="copy(yaml).then((v) => (note = v))"><Copy />复制</button>
        </div>
        <pre>{{ yaml }}</pre>
        <details>
          <summary>导入 YAML</summary>
          <textarea v-model="raw" rows="9" /><button @click="imported">应用到表单</button>
        </details>
      </details>
      <details v-if="model.type === 'agent'" class="panel advanced">
        <summary>手动部署 <span>Compose 示例</span></summary>
        <p>先在 agent.yaml 中配置 ID、中心、公钥及本地权限。</p>
        <pre>{{ example }}</pre>
        <button @click="copy(example).then((v) => (note = v))">复制 Compose</button
        ><button @click="copy('docker compose up -d').then((v) => (note = v))">复制启动命令</button>
      </details>
    </div>
    <section v-if="preview" class="panel">
      <h3>实际变更 · main / {{ state.base.slice(0, 8) }}</h3>
      <pre>{{ preview.diff }}</pre>
    </section>
    <div class="save">
      <p role="alert" v-if="error" class="alert">{{ error }}</p>
      <p v-if="note">{{ note }}</p>
      <button
        v-if="conflict"
        @click="copy(yaml).then((v) => (v === '已复制' ? emit('close') : (note = v)))"
      >
        复制草稿并重新加载
      </button>
      <template v-if="state.direct">
        <button :disabled="busy" @click="save(false)"><FileDiff />预览差异</button>
        <button class="primary" :disabled="busy" @click="save(true)">
          {{ busy ? "处理中…" : "保存并发布" }}
        </button>
      </template>
      <button v-else :disabled="busy" class="primary" @click="save(!!preview)">
        <GitPullRequest v-if="preview" /><FileDiff v-else />{{
          busy ? "处理中…" : preview ? "确认创建 PR" : "预览差异"
        }}
      </button>
    </div>
  </div>
</template>
<style scoped>
.quick-editor {
  max-width: 860px;
}
.quick-editor .panel {
  margin: 14px 0;
}
.quick-editor .title {
  margin-bottom: 12px;
}
.switch-enable {
  margin: 0;
}
.source-grid {
  display: grid;
  grid-template-columns: minmax(150px, 1fr) minmax(0, 2.2fr);
  gap: 18px;
}
.source-grid label {
  margin: 0;
}
.quick-info {
  margin-top: 10px;
  padding: 12px 15px;
  display: grid;
  gap: 4px;
  border-radius: 10px;
  background: var(--pale);
  color: var(--text);
  font-size: 14px;
}
.advanced {
  padding: 17px 22px;
}
.advanced > summary {
  font-size: 15px;
  font-weight: 600;
  color: var(--text);
}
.advanced > summary span {
  font-size: 13px;
  font-weight: 400;
  color: var(--muted);
  margin-left: 10px;
}
.advanced[open] > summary {
  padding-bottom: 14px;
  border-bottom: 1px solid var(--line);
}
.advanced h3 {
  margin-top: 20px;
}
.save {
  max-width: 860px;
}
@media (max-width: 650px) {
  .source-grid {
    grid-template-columns: 1fr;
    gap: 12px;
  }
  .advanced > summary span {
    display: block;
    margin: 4px 0 0 16px;
  }
  .advanced {
    padding: 15px;
  }
  .quick-editor .grid {
    gap: 0;
  }
}
</style>
