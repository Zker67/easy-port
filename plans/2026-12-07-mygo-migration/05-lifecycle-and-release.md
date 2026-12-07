# 05 生命周期、打包与收尾

> 状态：`[partial]`（代码与非视觉验证完成，界面待用户验收）

## 目标

- 退出时不泄漏进程（不变量 5）。
- 单个 exe 即可运行（不变量 4）。
- 删掉 Rust，文档全部改成新事实。

## 不变量

- 不变量 4、5、6。
- 回滚点：删除 `src-tauri/` 是本阶段**最后一步**，在此之前 Rust 版始终能构建。

## 实现清单

### 退出清理

- `mygo.App.OnBeforeQuit` 里依次调用：
  1. `registry.ShutdownAll(ctx)`
  2. `web.ShutdownConsole(ctx)`
- `ctx` 设 2 秒超时。原因：
  - 监听器在主线程上运行，阻塞会冻住界面。
  - MyGo 在退出流程结束后最多再等 3 秒就会强制 `os.Exit`。
  - 超时没清完的进程由 Job Object 在进程退出时兜底。
- 关闭最后一个窗口时，没有注册 `OnWindowAllClosed`，会走 `App.Quit()`，从而触发上面的清理。**不要注册 `OnWindowAllClosed`**；以后要加托盘时，必须同时改这里。
- 注销或关机时（`SessionEnding=true`），同一个监听器同样会被调用。清理必须同步完成，不能另起 goroutine 再返回。

### 启动流程（`main.go` 的 `WhenReady`）

1. 释放内嵌引擎到 `App.Path(PathUserData)/engine/`。失败不阻断启动，退回到「主程序同级目录 → PATH」继续找。
2. 加载 `state.json`。如果目录不可用，降级为内存模式，并记录一条告警。
3. 建立注册表和 Web 控制台，然后创建窗口。
4. 自动映射和控制台的自动开启，仍由前端启动时调用 `Tunnels.restore` 和 `WebConsole.restore` 触发，和现在的流程一致。

### 构建与内嵌

- `scripts/fetch-cloudflared.mjs`：
  - 输出路径改为 `binaries/cloudflared-windows-amd64.exe`。
  - 用 `bun scripts/fetch-cloudflared.mjs` 运行。
  - 三种参数（最新版、指定版本、`--local`）都保留。
- `embed_engine.go`（构建标签 `!noembed`）：`//go:embed binaries/cloudflared-windows-amd64.exe`。
  - 文件不存在时编译直接失败，和现在 `build.rs` 的行为一致。
  - 编译错误不够直白，在 `operations.md` 里写明：遇到这个错先跑 fetch 脚本。
- 轻量版：`go build -tags noembed`，或者在 `mygo build` 里通过 Go 构建参数传入 `-tags noembed`，具体用法先查 `cli.md` 确认。
- `mygo build` 的产物：`build/windows-amd64/EasyPort.exe`，以及 NSIS 安装包（按用户安装到 `%LOCALAPPDATA%\Programs\`）。

### 单文件自足性验证

1. 把 `EasyPort.exe` 单独拷到一个空目录。
2. 清空 `%APPDATA%\EasyPort\engine\`。
3. 运行程序，确认该目录下出现约 53 MB 的 `cloudflared.exe`，并且隧道能建立。
4. 引擎页显示 `embedded = true`、`bundled = true`。

### 进程不泄漏验证

- 正常关闭窗口后，任务管理器里没有残留的 `cloudflared.exe`。
- 用 `taskkill /F` 强杀 `EasyPort.exe` 后，同样没有残留。这条和 02 的 `job_windows_test.go` 互相印证。
- Web 控制台开启时退出，控制台的隧道也被回收。

### 删除 Rust 与清理

- 删除 `src-tauri/` 整个目录。注意 D 盘原项目里那 33 GB 的 `target/` 不在这里，C 盘副本没有拷它。
- `.gitignore`：去掉 `src-tauri/*` 相关条目。
- `README.md` 的技术选型表、`components.json` 等里的 Tauri 字样同步修改。`components.json` 是 shadcn 配置，大概率不用动，确认后再决定。
- `.vscode/extensions.json`：去掉 rust-analyzer、tauri 推荐，加上 Go 扩展。

### 文档同步

| 文件 | 改什么 |
|---|---|
| `AGENTS.md` | 项目定位、技术栈；按总览里的表改写不变量 2、4、5、8 |
| `README.md` | 技术选型、开发和构建命令、下载产物名 |
| `docs/operations.md` | 前置依赖（Go 1.27、bun）、构建顺序（fetch → build:console → dev/build）、测试命令、配置目录改为 `%APPDATA%\EasyPort\` |
| `docs/api.md` | 「Tauri command」改为「MyGo 绑定」，方法名对照表；错误处理方式改为 CallError 加调用层统一取出文本；开机自启改由 Go 提供 |
| `docs/architecture/project-structure.md` | 源码层目录树改为 Go 结构；「关键边界」里的 Rust 专有说法（pid 绕法、`OnceLock`、`AbortHandle`）换成 Go 的对应说法 |
| `plans/README.md` | 本计划各阶段的状态 |

## 验收标准

- 单文件自足性、进程不泄漏三项全部通过。
- `CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...`、`tsc --noEmit`、`bun run lint` 全部通过。
- `git grep -i "tauri\|cargo\|src-tauri"` 只在 `plans/` 的历史计划里出现。
- 用户在真实窗口里验收界面和交互。

## 回滚

删除 `src-tauri/` 之前：`git checkout` 即可。
删除之后：从当前 `main` 的提交 `6d4d03c` 恢复 `src-tauri/` 和 `package-lock.json`。
