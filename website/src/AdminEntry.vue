<script setup lang="ts">
import { defineAsyncComponent, onUnmounted } from "vue"
import { actor, pages, startSession } from "./pages-session"
import TokenLogin from "./TokenLogin.vue"

const Admin = defineAsyncComponent(() => import("./Admin.vue"))
if (pages) onUnmounted(startSession())
</script>
<template>
  <TokenLogin v-if="pages && !actor" />
  <Admin v-else />
</template>
