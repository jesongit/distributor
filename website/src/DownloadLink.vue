<script setup lang="ts">
import { ref, shallowRef } from "vue"
import { Download, X } from "lucide-vue-next"
import type { Config } from "./config"

defineOptions({ inheritAttrs: false })
const props = defineProps<{ url: string; object?: Config }>()
const pending = shallowRef<AbortController>()
const error = ref("")

async function save(event: MouseEvent) {
  const { url, object } = props
  if (!object) return
  event.preventDefault()
  if (pending.value) return
  const controller = new AbortController()
  pending.value = controller
  error.value = ""
  try {
    // Cross-origin links ignore download. Save a local blob under the manifest name.
    const response = await fetch(url, {
      credentials: "omit",
      redirect: "error",
      signal: controller.signal,
    })
    if (response.status !== 200) {
      error.value = `下载失败（HTTP ${response.status}），请重试或切换节点。`
      return
    }
    const blob = await response.blob()
    if (blob.size !== object.size) {
      error.value = "文件大小不符，已停止保存，请切换节点重试。"
      return
    }
    const link = document.createElement("a")
    link.download = object.path.split("/").pop()
    link.href = URL.createObjectURL(blob)
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 60_000)
  } catch {
    if (!controller.signal.aborted) error.value = "下载失败，请检查网络或切换节点重试。"
  } finally {
    pending.value = undefined
  }
}
</script>

<template>
  <button v-if="pending" v-bind="$attrs" type="button" @click="pending.abort()">
    <X />取消下载
  </button>
  <a v-else v-bind="$attrs" :href="url" @click="save"><Download /><slot /></a>
  <span v-if="error" class="sub" role="alert">{{ error }}</span>
</template>
