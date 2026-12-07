import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "EasyPort",
  identifier: "com.zker67.easyport",
  version: "0.3.0",
  publisher: "zker67",
  copyright: "Copyright © 2026 zker67. MIT License.",
  license: "MIT",
  windows: { displayName: "Easy Port" },
  // 图标只用于生成程序与安装包图标，运行时用不到，不复制到程序旁边（单文件即可运行）
  resourcesExclude: ["icon.png"],
  // `mygo dev` 跑 devCommand 并加载 devUrl；`mygo build` 跑 buildCommand，
  // 再把 frontendDist 编进程序。buildCommand 同时产出 dist-web/（Web 控制台）。
  devUrl: "http://localhost:1420",
  devCommand: "bun run dev:ui",
  buildCommand: "bun run build:ui",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
