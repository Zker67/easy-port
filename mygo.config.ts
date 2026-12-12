import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "EasyPort",
  identifier: "com.zker67.easyport",
  version: "0.6.0",
  publisher: "zker67",
  copyright: "Copyright © 2026 zker67. MIT License.",
  license: "MIT",
  windows: { displayName: "Easy Port" },
  // 带签名的更新，放在本仓库的 GitHub Releases（updates.go）。私钥不进仓库：
  // 打包时经 MYGO_UPDATER_PRIVATE_KEY 交给 mygo build（docs/operations.md「发布新版本」）。
  updates: {
    publicKey: "zmB30dyRv/vG10i/k897ZaFpmHm6SwV7FhJ0Tit6yRk=",
    github: "Zker67/easy-port",
    // 不做增量包：Release 只放安装版、便携版和自动更新的两个文件（scripts/release.sh）
    deltas: 0,
  },
  // 图标只用于生成程序与安装包图标，运行时用不到；托盘图标已 go:embed 进主程序（tray.go）。
  // 两者都不复制到程序旁边（单文件即可运行）
  resourcesExclude: ["icon.png", "tray.png"],
  // `mygo dev` 跑 devCommand 并加载 devUrl；`mygo build` 跑 buildCommand，
  // 再把 frontendDist 编进程序。buildCommand 同时产出 dist-web/（Web 控制台）。
  devUrl: "http://localhost:1420",
  devCommand: "bun run dev:ui",
  buildCommand: "bun run build:ui",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
