<script setup lang="ts">
import { base } from "./catalog"
import { Boxes } from "lucide-vue-next"
</script>
<template>
  <a class="brand" :href="base"
    ><span><Boxes :size="23" /></span>Distributor</a
  >
</template>
