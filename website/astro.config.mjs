import { defineConfig } from "astro/config"
import vue from "@astrojs/vue"
import starlight from "@astrojs/starlight"
export default defineConfig({
  base: process.env.PUBLIC_BASE || "/",
  integrations: [
    vue(),
    starlight({
      title: "Distributor · 文档",
      favicon: "/distributor.svg",
      customCss: ["./src/docs.css"],
      components: {
        Header: "./src/DocsHeader.astro",
        Sidebar: "./src/DocsSidebar.astro",
        PageTitle: "./src/DocsTitle.astro",
      },
      defaultLocale: "root",
      locales: { root: { label: "简体中文", lang: "zh-CN" } },
      sidebar: [
        { label: "使用指南", items: ["docs", "docs/integration", "docs/api"] },
      ],
    }),
  ],
})
