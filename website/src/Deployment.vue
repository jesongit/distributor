<script setup lang="ts">
import { computed, ref, watch } from "vue"
import { Copy, Terminal } from "lucide-vue-next"
import { copy } from "./client"
import type { Config } from "./config"
import { command, settings } from "./deployment"

const props = defineProps<{ repo: string; node: Config; local?: boolean }>()
const directAddress = Object.values(props.node.endpoints)
  .map(String)
  .find((u) => u.startsWith("http://") && !u.startsWith("http://127."))
const registeredPort = directAddress ? Number(new URL(directAddress).port || 80) : 8080
const mode = ref(directAddress ? "direct" : "proxy"),
  port = ref(registeredPort),
  message = ref("")
const overrides = ref<Config>({})
const accelerate = ref(false)
const keys = (import.meta.env.PUBLIC_DIST_KEYS || "").trim().split(/\s+/)
const pub = keys.length === 1 ? keys[0] : ""
const result = computed(() => {
  try {
    return {
      text: command(
        props.repo,
        props.node,
        mode.value === "https",
        port.value,
        pub,
        overrides.value,
        mode.value === "direct",
        accelerate.value,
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
      >访问方式
      <select v-model="mode">
        <option value="proxy">已有反向代理</option>
        <option value="direct">公网 IP 直连（HTTP）</option>
        <option value="https">内置 Caddy 自动签发</option>
      </select>
    </label>
    <p v-if="mode === 'https'">
      先将 {{ Object.values(node.endpoints).join("、") }} 解析到服务器，确保 TCP
      80、443 空闲并对外开放。
    </p>
    <template v-else>
      <label
        >本机端口<input type="number" min="1" max="65535" v-model.number="port"
      /></label>
      <template v-if="mode === 'direct'">
        <p class="warn">
          将公开服务器 {{ port }} 端口，无需域名或证书。HTTP
          全程明文，请仅用于公开文件，下载后核对签名或摘要。
        </p>
        <p>
          公网访问使用 http://公网IPv4:{{ port }} 或 http://[公网IPv6]:{{
            port
          }}。请按需放行防火墙。HTTPS 页面可能拦截检测和下载。
        </p>
        <p v-if="!directAddress">
          这只改变启动命令。公开目录仍沿用已登记的地址，修改入口需另行发布。
        </p>
        <p v-else-if="registeredPort !== port">
          当前端口与已登记地址不同，请核对外部转发规则。
        </p>
      </template>
      <p v-else>宿主机反代转发至 http://127.0.0.1:{{ port }}</p>
    </template>
    <label><input type="checkbox" v-model="accelerate" /> 通过 gh.pid.im 加速 GitHub 下载</label>
    <p v-if="accelerate">第三方服务可见公开下载地址。节点校验签名和文件摘要，加速失败时会尝试直连。</p>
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
