# 01 骨架与工具链

> 状态：`[done]`

## 目标

在不动后端逻辑的前提下，让 MyGo 1.0.0-beta.2 + bun 的「开发 → 构建 → 打包」流水线先跑通：
`bun run dev` 能打开现有界面（调用会失败，属预期），`mygo build` 能产出 exe 和安装包。

## 不变量

- `src-tauri/` 本阶段原样保留，Rust 版仍可构建（回滚路径）。
- `src/`、`src-web/` 的业务代码本阶段不改。

## 实现清单

### 包管理器：npm → bun

- 删 `package-lock.json` 与 `node_modules/`，`bun install` 生成 `bun.lock`。
- 依赖：
  - 新增：`mygo-runtime@1.0.0-beta.2`，开发依赖 `mygo-cli@1.0.0-beta.2`。
  - 移除：`@tauri-apps/api`、`@tauri-apps/cli`、三个 `@tauri-apps/plugin-*`。这一步放到 04，本阶段先留着，保证现有代码能编译。
- `package.json` scripts：

  | script | 命令 | 说明 |
  |---|---|---|
  | `dev` | `mygo dev` | 起 Vite、生成绑定、编译并启动开发版 |
  | `build` | `mygo build` | 构建 exe + NSIS 安装包 |
  | `generate` | `mygo generate` | 只重新生成 `src/mygo.ts` |
  | `dev:ui` | `vite --host 127.0.0.1 --port 1420 --strictPort` | 给 `devCommand` 用 |
  | `build:ui` | `tsc --noEmit && vite build && bun run build:console` | 给 `buildCommand` 用 |
  | `build:console` | `vite build --config vite.web.config.ts` | Web 控制台产物，原 `build:web` 改名 |
  | `lint` | `oxlint --ignore-pattern dist-web .` | 不变 |

  原 `build:web` 改名为 `build:console`，因为 MyGo 习惯里 `web` 指桌面端页面，容易混淆。

### MyGo 配置

`mygo.config.ts`：

```ts
import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "EasyPort",
  identifier: "com.zker67.easyport",
  version: "0.3.0",
  windows: { displayName: "Easy Port" },
  devUrl: "http://127.0.0.1:1420",
  devCommand: "bun run dev:ui",
  buildCommand: "bun run build:ui",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
```

- 版本号从 0.2.0 升到 0.3.0，标记换宿主。
- 字段名以 beta.2 的 `cmd/mygo/config.go` 为准，写配置前再核对一次。

### Go 模块

- 运行 `go mod init github.com/Zker67/easy-port`，再 `go get github.com/egoist/mygo@v1.0.0-beta.2`。
- `go.mod` 里加 `tool github.com/egoist/mygo/cmd/mygo`，和 appshelf 的做法一致，这样不依赖全局装的 CLI。
- `main.go` 先写一个最小版本：

  ```go
  mygo.App.WhenReady(func() {
      mygo.NewWindow(mygo.WindowOptions{
          URL: "/", Title: "Easy Port",
          Width: 960, Height: 680, MinWidth: 720, MinHeight: 520,
          TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 40,
      })
  })
  ```

  - 尺寸沿用 `tauri.conf.json`。
  - 标题栏高度 40 和现在 `titlebar.tsx` 的 `h-10` 对齐。
- `embed_web.go` 内嵌 `dist-web/`。它在**编译期**就需要这个目录，所以 `dev` 之前必须先 `bun run build:console` 一次。`operations.md` 要写明，延续现有约定。

### 图标与资源

- 用现有 `src-tauri/icons/` 里最大的 PNG 作为 `resources/icon.png`（1024×1024 优先）。
- 不重新生成图标。

### Vite

- `vite.config.ts`：
  - 去掉 `TAURI_DEV_HOST` 相关的 HMR 配置。
  - `watch.ignored` 改为 `["**/.mygo/**", "**/build/**", "**/internal/**"]`。
- `vite.web.config.ts`：只改注释里的 Rust 措辞，`outDir` 仍是 `dist-web/`。

### .gitignore

- 新增：`build/`、`.mygo/`、`binaries/`、`src/mygo.ts`。
  - `src/mygo.ts` 要不要入库，先看 vibe-atlas 的做法，跟它保持一致。
- `src-tauri/*` 相关条目放到 05 删除 Rust 时一起清理。

## 验收标准

- `bun install` 成功，生成 `bun.lock`，没有 `package-lock.json`。
- `bun run build:console && go build ./...` 通过。
- `bun run dev` 打开窗口：
  - 右上角是系统的最小化、最大化、关闭按钮。
  - 页面显示现有界面。
  - 后端调用报错属于预期，04 之前不处理。
- `bun run build` 在 `build/windows-amd64/` 产出 `EasyPort.exe` 和安装包。

## 回滚

删掉新增的 Go 文件、`mygo.config.ts`、`bun.lock`，然后恢复 `package.json` 和 `package-lock.json`。
