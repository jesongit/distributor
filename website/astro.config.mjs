import { defineConfig } from "astro/config"
import vue from "@astrojs/vue"
import starlight from "@astrojs/starlight"
export default defineConfig({
  integrations: [
    vue(),
    starlight({
      title: "Distributor · 文档",
      defaultLocale: "root",
      locales: { root: { label: "简体中文", lang: "zh-CN" } },
      sidebar: [
        { label: "使用指南", items: [{ autogenerate: { directory: "docs" } }] },
      ],
    }),
  ],
})
