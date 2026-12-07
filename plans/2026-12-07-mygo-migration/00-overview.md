# 从 Tauri 2 迁移到 MyGo 1.0 — 总览

> 状态：`[partial]`（代码与非视觉验证完成，界面待用户验收）
> 用户决定（2026-12-07）：换成 MyGo `v1.0.0-beta.2`；窗口用系统按钮；包管理器改用 bun；**不做旧数据迁移**。

## 背景

现在是 Tauri 2（Rust）+ React 19。Rust 后端约 3,500 行，集成测试约 900 行，前端通过 28 个 command 调用后端。
个人其他桌面项目（CuePad、vibe-atlas、appshelf、tavern-go）都已经用 Go + MyGo，
easy-port 跟着换，一是统一技术栈，二是不用再维护 Rust 工具链和动辄几十 GB 的 `target/` 缓存。

本轮只换宿主，**用户能感知到的功能保持不变**；React 界面除了标题栏和调用层以外不动。

## 范围

| 做 | 不做 |
|---|---|
| Rust 后端整体用 Go 重写，模块边界一一对应 | 新功能（托盘、单实例等另议，见「待确认」） |
| 前端调用层从 `@tauri-apps/*` 换到 MyGo 生成的客户端 | 重写或重新设计 React 页面 |
| 标题栏改用 MyGo 隐藏标题栏 + 系统窗口按钮 | MyGo 原生 `ui` 包 |
| npm → bun，`package-lock.json` → `bun.lock` | macOS / Linux 打包（代码保持可移植，不验证） |
| 所有 Rust 测试改写为 Go 测试，覆盖面不降 | 旧 `state.json`、旧 token 哈希、旧开机自启项、旧安装包的兼容与清理 |
| 删除 `src-tauri/`，同步 `AGENTS.md` / `README.md` / `docs/` | |

**不做旧数据迁移**的直接后果（用户已接受）：

- 配置目录从 `%APPDATA%\com.zker67.easyport\` 变成 MyGo 的 `%APPDATA%\EasyPort\`，旧记录不读。
- token 哈希格式不要求与 Rust `argon2` crate 兼容，升级后需在桌面端重新生成 token。
- Tauri 版写的开机自启 Run 项、旧安装目录不处理；需要时由用户手动卸载旧版。

## 技术对应

| 现在（Rust / Tauri） | 迁移后（Go / MyGo 1.0.0-beta.2） |
|---|---|
| `tauri::Builder` + `invoke_handler` | `mygo.Bind(...)` + `mygo.App.Run()`，生成 `src/mygo.ts` |
| `RunEvent::Exit` 清理 | `mygo.App.OnBeforeQuit`（最后一个窗口关闭也会走到这里） |
| `decorations: false` + 自绘三个按钮 | `TitleBarStyle: mygo.TitleBarHidden`、`TitleBarHeight: 40`，CSS `--app-region: drag` |
| `tauri-plugin-autostart` | `mygo.App.SetOpenAtLogin` / `OpenAtLogin` |
| `tauri-plugin-clipboard-manager` | `mygo.Clipboard.WriteText` |
| `tauri-plugin-opener` | `mygo.Shell.OpenExternal` |
| `getVersion()` | `mygo.App.Version()` |
| `app_data_dir()` | `mygo.App.Path(mygo.PathUserData)` |
| tokio + `Mutex` | goroutine + `sync.Mutex` |
| `tokio::process` + 读 stderr | `os/exec` + `bufio.Scanner` |
| `include_bytes!`（feature `embed-cloudflared`） | `//go:embed`，构建标签 `noembed` 关闭 |
| `include_dir!`（`dist-web/`） | `//go:embed`（`embed.FS`） |
| `windows-sys` Job Object | `golang.org/x/sys/windows` |
| axum | 标准库 `net/http` |
| `argon2` crate | `golang.org/x/crypto/argon2`，自己编码/解析 PHC 字符串 |
| `subtle` / `verify_password` | `crypto/subtle.ConstantTimeCompare` |
| `getrandom` | `crypto/rand` |
| reqwest（站点探测、指标） | `net/http` |
| `regex` / `serde_json` / `chrono` | `regexp` / `encoding/json` / `time` |
| `cargo test` | `CGO_ENABLED=0 go test ./...` |

## 目标目录结构

```text
easy-port/
├── main.go                 # 入口：Bind、窗口、生命周期
├── app.go                  # 绑定给前端的服务（Tunnels / WebConsole / System）
├── embed_engine.go         # //go:build !noembed，内嵌 cloudflared
├── embed_engine_none.go    # //go:build noembed
├── embed_web.go            # 内嵌 dist-web/
├── internal/
│   ├── store/              # state.json 原子读写
│   ├── tunnel/             # provider / cloudflared / job / metrics / site / registry
│   └── web/                # auth / console / server / assets
├── binaries/               # cloudflared 二进制，不入库
├── mygo.config.ts
├── resources/icon.png
├── src/                    # 桌面端 React（mygo.ts 为生成文件）
├── src-web/                # Web 控制台前端，不变
└── go.mod
```

`//go:embed` 不能引用包目录的上级，所以两个内嵌放在根目录的 `main` 包里，再把字节和 `fs.FS` 传给 `internal/`。

## 阶段

| 阶段 | 内容 | 状态 |
|---|---|---|
| [01-skeleton](./01-skeleton.md) | bun、MyGo 骨架、窗口、构建流水线跑通 | `[done]` |
| [02-core](./02-core.md) | 存储、引擎、Job Object、指标、站点探测、注册表 + 测试 | `[done]` |
| [03-web-console](./03-web-console.md) | Web 控制台：认证、限速、HTTP 服务、静态资源 + 测试 | `[done]` |
| [04-bindings-and-frontend](./04-bindings-and-frontend.md) | 绑定层、前端调用层、标题栏、系统能力 | `[done]`（标题栏观感待验收） |
| [05-lifecycle-and-release](./05-lifecycle-and-release.md) | 退出清理、打包、单文件验证、删除 Rust、文档同步 | `[partial]` |

顺序依赖：01 → 02 → 03 → 04 → 05。02、03 完成后后端可以独立用 `go test` 验证，不依赖界面。

## 不变量变更（在 05 落到 AGENTS.md）

| 不变量 | 变更 |
|---|---|
| 1 引擎抽象 | 不变；Go 里用 `Provider` 接口表达 |
| 2 不引入独立后端进程 | 「Rust 侧职责」改为「Go 侧职责」，内嵌服务从 axum 改为 `net/http` |
| 3 不引入数据库 | 不变 |
| 4 cloudflared 内嵌 | `include_bytes!` + cargo feature 改为 `//go:embed` + 构建标签 `noembed`；回退 PATH 的路径仍不可删 |
| 5 进程不可泄漏 | `RunEvent::Exit` 改为 `OnBeforeQuit`；Job Object 兜底与强杀回归测试保留 |
| 6、9、10、11 | 不变 |
| 7 不使用原生控件 | 不变；滚动条说明里的 WebView2 仍成立 |
| 8 自建标题栏 | **改写**：改用 MyGo 隐藏标题栏，窗口按钮由系统绘制；页面负责拖拽区与右侧留白 |

## 待确认（不阻塞开工，默认按「不做」执行）

1. **单实例**：Tauri 版没有单实例，双开会让两个进程各自恢复自动映射。MyGo 的 `RequestSingleInstanceLock` 一行就能加。默认不做；需要时在 04 顺手加上。

## 验证总则

- 后端：每个阶段结束时 `CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...` 通过；需外网的测试在条件不满足时跳过而非失败（沿用现有约定）。
- 前端：`bun run build:web`、`tsc --noEmit`、`bun run lint` 通过。
- 打包：`mygo build` 产出 exe 与 NSIS 安装包；单文件自足性按 05 验证。
- 界面观感、拖拽、窗口按钮、复制与打开链接由用户在真实窗口里验收。

## 回滚

迁移在 `src-tauri/` 被删之前，Rust 版始终可构建。删除放在 05 的最后一步，
此前任何阶段失败都可以直接 `git checkout` 回到当前 `main`。

## 执行记录（2026-12-07）

已全部实施；以下是与计划不同、或计划里没写到的地方：

| 项目 | 实际情况 |
|---|---|
| 应用数据目录 | MyGo 按显示名取名：`%APPDATA%\Easy Port\`（不是计划里写的 `EasyPort`） |
| 程序旁的资源 | `mygo build` 默认把 `resources/` 复制到程序旁边；用 `resourcesExclude: ["icon.png"]` 关掉，保持单文件 |
| `-race` | 本机没有 C 编译器，`go test -race` 不可用；并发正确性靠锁设计与定向测试 |
| 真实公网测试 | 原 `tunnel_e2e` 与 `metrics_e2e` 合并为 `TestE2E…`，默认跳过，`EASY_PORT_E2E=1` 开启；用本机 `httptest` 服务代替 3080 端口，已实测通过 |
| 测试辅助进程 | 不再依赖 node / example 程序：测试二进制按 `EASY_PORT_TEST_HELPER` 把自己再启动一次，充当长睡进程、假引擎、被强杀的探针 |
| 站点探测 | 新增：跳转与页面声明的图标只跟随本机回环，外部主机一律跳过（原 Rust 版会请求外部图标地址，与不变量 9 不符） |
| 「归档已关闭」与收藏 | 文档写的是「跳过收藏项」，但 Rust 代码并没有跳过；经用户确认以文档为准，Go 版跳过收藏项，有回归测试 |
| 控制台隧道监视 | 用 `expected` 标记区分主动关闭与崩溃，修掉 Rust 版「停止后监视任务可能把状态改成失败」的竞态 |
| 单实例 | 按默认不做 |

### 非视觉验证结果

- `CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test ./...`：store / tunnel / web 三个包全部通过；强杀测试真实运行通过。
- `EASY_PORT_E2E=1` 的真实公网测试通过（隧道可达、访问计数与请求数一致）。
- `bun run typecheck`、`bun run lint`、`bun run build` 通过，产出 `EasyPort.exe`（约 66 MB）与安装包（约 18 MB）。
- 打包后的 exe 冒烟：
  - 单独拷到空目录运行，`%APPDATA%\Easy Port\engine\` 释放出 54,967,280 字节的 cloudflared。
  - 自动映射约 2 秒内拉起 cloudflared。
  - `taskkill /F` 强杀后无残留。
  - 正常关闭（WM_CLOSE）后程序退出且无残留。
  - `state.json` 不含链接。

### 待用户验收

- 标题栏：拖拽、双击最大化、系统按钮与贴靠布局、右侧不被按钮盖住、深浅色观感。
- 复制链接、浏览器打开、开机自启开关（正式版）、Web 控制台手机端登录与开关。
