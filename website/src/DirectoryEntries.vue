<script setup lang="ts">
import { onMounted, ref } from "vue"
import { Copy, RefreshCw } from "lucide-vue-next"
import { base } from "./catalog"
import { directory, type Group } from "./discovery"

const groups = ref<Group[]>([])
const revision = ref(0)
let digest = ""
const pending = ref(false)
const problem = ref("")
const copied = ref("")
const keys = (import.meta.env.PUBLIC_DIST_KEYS || "").trim().split(/\s+/).filter(Boolean)
async function refresh() {
  if (pending.value) return
  pending.value = true
  problem.value = copied.value = ""
  try {
    const site = new URL(base, location.origin)
    const read = async (file: string) => {
      const res = await fetch(new URL("api/v1/" + file, site), {
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      })
      if (!res.ok) throw Error()
      return res.json()
    }
    const [projects, nodes] = await Promise.all([read("projects.json"), read("nodes.json")])
    const next = await directory(projects, nodes, keys, site.href)
    if (
      next.revision < revision.value ||
      (next.revision === revision.value && next.digest !== digest)
    )
      throw Error()
    digest = next.digest
    groups.value = next.groups
    revision.value = next.revision
  } catch {
    problem.value = revision.value
      ? "刷新失败，保留上次验证的入口。"
      : "暂时无法验证入口，请稍后重试。"
  } finally {
    pending.value = false
  }
}
async function copy() {
  const roots = groups.value.flatMap((group) => group.entries.map((entry) => entry.root))
  try {
    await navigator.clipboard.writeText(JSON.stringify({ bootstrap: roots }, null, 2))
    copied.value = "已复制 JSON"
  } catch {
    copied.value = "请手动复制下方地址"
  }
}
onMounted(refresh)
</script>

<template>
  <section id="entries" aria-label="当前目录入口" :aria-busy="pending">
    <div class="toolbar">
      <strong>当前目录入口</strong>
      <span v-if="revision">已验签 · 修订 {{ revision }}</span>
      <span v-else-if="pending">读取中…</span>
      <button :disabled="pending" @click="refresh" aria-label="刷新入口">
        <RefreshCw :size="14" />
      </button>
      <button v-if="groups.length" @click="copy"><Copy :size="14" />复制入口配置</button>
    </div>
    <div v-if="problem || copied" role="status">{{ problem || copied }}</div>
    <div class="entry" v-for="group in groups" :key="group.entries[0].root">
      <b>{{ group.name }}</b>
      <div>
        <div class="address" v-for="entry in group.entries" :key="entry.root">
          <span>{{ entry.family }}</span><a
            :href="entry.root + '/api/v1/nodes.json'"
            target="_blank"
            rel="noreferrer"
            >{{ entry.root }}</a
          >
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
#entries {
  border: 1px solid var(--stroke);
  border-radius: 14px;
  overflow: hidden;
  margin-top: 1.25rem;
  font: 14px/1.6 var(--site-font);
  color: var(--text);
  scroll-margin-top: 6rem;
}
.toolbar,
.entry,
[role="status"] {
  padding: 10px 16px;
}
.toolbar,
button,
.address {
  display: flex;
  gap: 8px;
  align-items: center;
}
.toolbar {
  background: var(--wash);
  flex-wrap: wrap;
}
.toolbar strong {
  margin-right: auto;
}
span,
[role="status"] {
  color: var(--subtle);
  font-size: 12px;
}
button {
  color: var(--blue);
  cursor: pointer;
  font: inherit;
  font-size: 13px;
  padding: 5px 7px;
  border: 0;
  background: none;
  border-radius: 6px;
}
button:hover {
  background: var(--pale);
}
button:disabled {
  opacity: 0.5;
}
.entry {
  display: grid;
  gap: 6px;
  grid-template-columns: minmax(7rem, 25%) minmax(0, 1fr);
  border-top: 1px solid var(--stroke);
}
.entry b {
  font-weight: 550;
  overflow-wrap: anywhere;
}
.address {
  align-items: baseline;
}
.address + .address {
  margin-top: 4px;
}
.address span {
  width: 3rem;
  flex: none;
}
a {
  color: var(--blue);
  font: 13px/1.6 var(--site-code);
  overflow-wrap: anywhere;
  text-decoration: none;
}
a:hover {
  text-decoration: underline;
}
@media (max-width: 42rem) {
  .entry {
    grid-template-columns: minmax(0, 1fr);
  }
  .toolbar,
  .entry {
    padding: 10px 12px;
  }
}
</style>
