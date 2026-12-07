import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],

  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "./src"),
    },
  },

  clearScreen: false,
  server: {
    // `mygo dev` 加载这个地址（mygo.config.ts 的 devUrl），端口必须固定
    port: 1420,
    strictPort: true,
    // 开发版程序、打包产物与 Go 源码都不是页面的一部分
    watch: { ignored: ["**/.mygo/**", "**/build/**", "**/internal/**", "**/binaries/**"] },
  },
});
