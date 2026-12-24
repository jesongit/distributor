<script setup lang="ts">
import { ref, watch, nextTick, computed } from "vue"
import {
  checking,
  connect,
  dismiss,
  forget,
  problem,
  promptFor,
  remembered,
  repository,
} from "./pages-session"
const dialog = ref<HTMLDialogElement>()
const token = ref<HTMLInputElement>()
const password = ref<HTMLInputElement>()
const remember = ref(true)
const createLink = computed(() => {
  const query = new URLSearchParams({
    name: "Distributor",
    target_name: repository.split("/")[0],
    expires_in: "30",
    contents: "write",
  })
  if (promptFor.value === "提交任务") query.set("actions", "write")
  return "https://github.com/settings/personal-access-tokens/new?" + query
})
function clear() {
  if (token.value) token.value.value = ""
  if (password.value) password.value.value = ""
}
watch(promptFor, async (label) => {
  await nextTick()
  clear()
  if (label) {
    dialog.value?.showModal()
    ;(token.value || password.value)?.focus()
  } else dialog.value?.close()
})
function submit() {
  const pending = connect(
    token.value?.value.trim() || "",
    password.value?.value || "",
    remember.value,
  )
  clear()
  return pending
}
function remove() {
  if (confirm("删除此浏览器保存的令牌？GitHub 上的令牌仍然有效。")) forget()
}
</script>
<template>
  <dialog ref="dialog" aria-labelledby="login-title" @cancel.prevent="dismiss">
    <form @submit.prevent="submit" autocomplete="off">
      <div>
        <h2 id="login-title">{{ remembered ? "解锁后台" : "连接 GitHub" }}</h2>
        <p>{{ repository }} · main</p>
      </div>
      <template v-if="!remembered">
        <div>
          <a :href="createLink" target="_blank" rel="noopener noreferrer"
            >在 GitHub 创建令牌 ↗</a
          >
          <p>
            选择 Only select repositories，仅勾选 {{ repository }}。确认 Contents 为读写{{
              promptFor === "提交任务"
                ? "，Actions 为读写"
                : "，手动运行任务才需 Actions 读写"
            }}。
          </p>
        </div>
        <label
          >细粒度令牌<input
            ref="token"
            type="password"
            required
            autocomplete="off"
            placeholder="github_pat_…"
        /></label>
        <label class="remember"
          ><input v-model="remember" type="checkbox" />在本机加密保存</label
        >
      </template>
      <div v-if="remembered || remember">
        <label
          >{{ remembered ? "本地密码" : "设置本地密码"
          }}<input
            ref="password"
            type="password"
            required
            minlength="10"
            autocomplete="off"
            placeholder="至少 10 个字符"
        /></label>
        <p>
          {{
            remembered
              ? "刷新页面或闲置 15 分钟后自动锁定。"
              : "请使用独立密码，勿填 GitHub 密码。共用电脑请取消保存。"
          }}
        </p>
      </div>
      <p role="alert" v-if="problem" class="alert">{{ problem }}</p>
      <div class="actions">
        <button v-if="remembered" type="button" class="plain" @click="remove">
          忘记令牌
        </button>
        <span class="spacer"></span>
        <button type="button" @click="dismiss">取消</button>
        <button type="submit" class="primary" :disabled="checking">
          {{
            checking
              ? "验证中…"
              : (remembered ? "解锁" : "连接") +
                (promptFor === "连接"
                  ? ""
                  : "并" + promptFor.replace("保存并发布", "发布"))
          }}
        </button>
      </div>
    </form>
  </dialog>
</template>
<style scoped>
dialog {
  padding: 24px;
  border: 1px solid var(--line);
  border-radius: 16px;
  width: min(442px, 94vw);
  color: var(--ink);
  box-shadow: 0 18px 64px #0b293333;
}
dialog::backdrop {
  background: #10273366;
}
form {
  display: grid;
  gap: 16px;
}
p {
  font-size: 14px;
  overflow-wrap: anywhere;
  color: var(--muted);
}
a {
  color: var(--accent);
  font-weight: 600;
}
label {
  margin: 0;
  display: grid;
  gap: 5px;
  font-size: 14px;
}
.remember {
  display: flex;
  align-items: center;
  gap: 8px;
}
input[type="password"] {
  width: 100%;
}
.actions {
  gap: 8px;
}
</style>
