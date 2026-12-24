<script setup lang="ts">
import { computed, ref, watch } from "vue"
import { Copy, Terminal } from "lucide-vue-next"
import { copy } from "./client"
import type { Config } from "./config"
import { command, settings } from "./deployment"

const props = defineProps<{ repo: string; node: Config; local?: boolean }>()
const https = ref(false),
  port = ref(8080),
  message = ref("")
const overrides = ref<Config>({})
const keys = (import.meta.env.PUBLIC_DIST_KEYS || "").trim().split(/\s+/)
const pub = keys.length === 1 ? keys[0] : ""
const result = computed(() => {
  try {
    return {
      text: command(
        props.repo,
        props.node,
        https.value,
        port.value,
        pub,
        overrides.value,
      ),
    }
  } catch (e) {
    return { error: (e as Error).message }
  }
})
watch(result, () => {
  message.value = ""
})
</script>
<template>
  <section class="panel deployment">
    <h3><Terminal :size="19" /> Docker 一键部署</h3>
    <p>{{ repo }} · {{ node.id }}</p>
    <p v-if="local" class="warn">本地演示命令，测试仓库未发布到 GitHub。</p>
    <label
      >HTTPS 方式
      <select v-model="https">
        <option :value="false">已有反向代理</option>
        <option :value="true">内置 Caddy 自动签发</option>
      </select>
    </label>
    <p v-if="https">
      先将 {{ Object.values(node.endpoints).join("、") }} 解析到服务器，确保 TCP
      80、443 空闲并对外开放。
    </p>
    <template v-else>
      <label
        >本机端口<input type="number" min="1" max="65535" v-model.number="port"
      /></label>
      <p>宿主机反代转发至 http://127.0.0.1:{{ port }}</p>
    </template>
    <details>
      <summary>本机覆盖参数（选填）</summary>
      <p>
        留空跟随已发布的节点设置。默认本机上限为总带宽 150 Mbps、单请求 50
        Mbps、存储 100 GiB、并发 8，同步间隔至少 30 秒。填写后优先使用本机值。
      </p>
      <div class="grid">
        <label v-for="f in settings" :key="f.key"
          >{{ f.label }}
          <input
            type="number"
            :min="f.min"
            :max="f.max"
            :placeholder="String(node.defaults?.[f.key] ?? f.value)"
            v-model.number="overrides[f.key]"
          />
        </label>
      </div>
    </details>
    <p v-if="result.error" role="alert" class="alert">{{ result.error }}</p>
    <template v-else-if="result.text">
      <pre>{{ result.text }}</pre>
      <div class="actions">
        <button
          class="primary"
          @click="copy(result.text!).then((v) => (message = v))"
        >
          <Copy />复制 docker run
        </button>
        <span role="status">{{ message }}</span>
      </div>
      <p>
        {{
          pub ? "命令已包含发布公钥。" : "首次接入将从指定仓库获取并固定公钥。"
        }}在服务器上粘贴执行。已有同一节点时先停旧实例，迁移时沿用原数据卷。
      </p>
    </template>
  </section>
</template>
<style scoped>
.deployment h3 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
}
.deployment pre {
  background: #122532;
  color: #edf7f5;
  user-select: all;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.deployment p {
  font-size: 14px;
  line-height: 1.65;
}
.deployment summary {
  cursor: pointer;
}
</style>
