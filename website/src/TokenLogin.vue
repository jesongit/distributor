<script setup lang="ts">
import { ref, watch, nextTick } from "vue"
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
        <p>连接已有的 GitHub 授权，保存配置和提交任务共用这一份令牌。请确认它有当前仓库的相应写入权限。</p>
        <label
          >已有 GitHub 令牌<input
            ref="token"
            type="password"
            required
            autocomplete="off"
            placeholder="粘贴已有令牌"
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
              ? "使用本机已保存的授权。刷新页面或闲置 15 分钟后自动锁定。"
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
