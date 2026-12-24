<script setup lang="ts">
import { ref, watch } from "vue"
import { LockKeyhole, ArrowRight, Github } from "lucide-vue-next"
import { checking, connect, forget, problem, remembered, repository } from "./pages-session"
const home = import.meta.env.BASE_URL.replace(/\/?$/, "/")
const token = ref<HTMLInputElement>()
const password = ref<HTMLInputElement>()
const remember = ref(true)
function clear() {
  if (token.value) token.value.value = ""
  if (password.value) password.value.value = ""
}
watch(remembered, clear)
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
  <main class="admin gate">
    <form class="panel" @submit.prevent="submit" autocomplete="off">
      <span class="tile"><LockKeyhole v-if="remembered" /><Github v-else /></span>
      <h1>{{ remembered ? "解锁控制台" : "连接 GitHub" }}</h1>
      <p class="repo">{{ repository }}</p>
      <template v-if="!remembered">
        <p>使用已有的个人访问令牌。验证仓库写入权限后即可进入控制台。</p>
        <label
          >已有 GitHub 令牌<input
            ref="token"
            type="password"
            required
            autocomplete="off"
            placeholder="粘贴已有令牌"
        /></label>
        <label class="remember"><input v-model="remember" type="checkbox" />在本机加密保存</label>
      </template>
      <div v-if="remembered || remember">
        <label
          >{{ remembered ? "本地密码" : "设置本地密码" }}
          <input
            ref="password"
            type="password"
            required
            minlength="10"
            autocomplete="off"
            placeholder="至少 10 个字符"
          />
        </label>
        <p class="sub">
          {{
            remembered
              ? "本机已保存 GitHub 授权，输入本地密码即可解锁。"
              : "请使用独立密码。共用设备请取消保存。"
          }}
        </p>
      </div>
      <p class="sub" v-else>仅本次使用，锁定后需重新连接。</p>
      <p role="alert" v-if="problem" class="alert">{{ problem }}</p>
      <button type="submit" class="primary" :disabled="checking">
        {{ checking ? "验证中…" : remembered ? "解锁" : "进入控制台" }}<ArrowRight />
      </button>
      <div class="actions">
        <a :href="home">返回首页</a>
        <button v-if="remembered" type="button" class="plain" :disabled="checking" @click="remove">
          忘记令牌
        </button>
      </div>
    </form>
  </main>
</template>
<style scoped>
.gate {
  max-width: 462px;
  padding-top: clamp(20px, 7vh, 84px);
}
.gate .panel {
  padding: clamp(20px, 5vw, 34px);
}
.gate .tile {
  width: 46px;
  height: 46px;
  border-radius: 14px;
}
.tile svg {
  width: 23px;
  height: 23px;
}
h1 {
  font-size: 26px;
  margin: 14px 0 2px;
}
p {
  font-size: 14px;
}
.repo {
  font-family: var(--site-code);
  margin: 4px 0 18px;
}
label {
  margin: 17px 0 8px;
}
.remember {
  display: flex;
  align-items: center;
  gap: 6px;
}
.primary {
  margin-top: 12px;
  min-height: 44px;
  width: 100%;
}
.actions {
  justify-content: space-between;
  margin-top: 18px;
}
</style>
