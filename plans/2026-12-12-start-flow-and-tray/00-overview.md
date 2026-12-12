# 建立流程加固、IPv6 回环探测与托盘

> 状态：`[partial]`：已实现并通过自动检查与真实 cloudflared 端到端测试，待用户在真实窗口验收
>
> 来源：2026-12-12 改进建议里用户选定的 4 条——「1\2\3 可以做；关窗是缩到托盘还是退出是一个设置项；4 OK」。
> 同日决定不做原生 UI。「state.json 损坏先备份」未选，不在本计划内。

## 目标

| # | 问题 | 改成 |
|---|---|---|
| 1 | `Establish` 先查端口再等 cloudflared（最长 30 秒）才登记，期间没有占位。桌面重连、启动自动重连、Web 控制台、域名重连四个入口撞同一端口时会起两个 cloudflared，后登记的覆盖前一个，前一个成了看不见、断不掉、链接仍公网可访问的孤儿进程 | 进入建立流程就在锁内占位，同端口的第二个请求直接拒绝 |
| 2 | 端口检查与站点探测只连 `127.0.0.1`。Node 程序 `listen("localhost")` 在 Windows 上只绑 `::1`（已实测），Vite 默认配置因此被误判为「没有服务」 | 依次试 `127.0.0.1` 与 `[::1]`，站点探测用连得上的那个地址 |
| 3 | 关窗即退出，所有映射断开 | 托盘图标常驻；设置项「关闭窗口时：缩到托盘 / 退出」，默认退出（保持现有行为）；再次启动程序时唤回已有窗口 |
| 4 | 点「映射」后要等链接到手条目才出现，等待中不能取消 | 条目立刻以「建立中」出现，可取消；结果以卡片状态和提示告知 |

## 设计

### 建立流程（#1 + #4）

- `Provider.Spawn` / `SpawnNamed` 增加 `context.Context`：`ctx` 取消时杀掉子进程并返回 `ErrCancelled`（不变量 5 不变：任何路径都回收进程）。
- 注册表把建立拆成两段：
  - `begin`：端口探测（锁外）→ 锁内检查同端口是否活跃（`starting` 也算）→ 放「建立中」占位（复用旧条目或新建），记下本次尝试与取消函数。
  - `complete`：`spawn(ctx)` → 锁内核对仍是本次尝试：是则转 `running` 并开始监视进程；尝试已作废（被断开、删除、标失败、退出）则杀掉刚拉起的进程、返回 `ErrCancelled`；`spawn` 失败则条目转 `failed` 并写明原因。
- `Establish` / `Create` 仍是阻塞语义（启动自动重连、Web 控制台、域名重连与测试沿用）；新增 `CreateInBackground` 供桌面「映射」按钮：`begin` 后立即返回建立中的条目，`complete` 在后台跑。
- `Stop` / `Remove` / `MarkFailed` / `ShutdownAll` / 解绑删除路径统一经 `stopLocked` 取消进行中的建立。
- 建立中的条目不能绑定 / 解绑域名（新错误 `ErrStarting`），否则云端形态与正在拉起的进程不一致。

### 前端（#4）

- `useCreateTunnel` 不再等链接：成功即刷新列表，并把条目 id 记入「待回报」集合；App 层监视列表，待回报的条目转 `running` 时提示「已映射」并附链接，转 `failed` 时提示原因，被取消或删除则静默移除。
- 列表里有建立中的条目时轮询从 3 秒提到 0.5 秒。
- 卡片：建立中显示递进的等待文案（原输入条下方那段移到卡片上）和常驻「取消」按钮；隐藏「断开」。

### 回环探测（#2）

- 新增 `loopbackHost(port)`：先 `127.0.0.1` 后 `::1`，返回连得上的主机；`isPortListening` 与 `ProbeSite` 共用。
- cloudflared 的 `--url http://localhost:<port>` 与云端转发规则不变：cloudflared 解析 `localhost` 会两个地址都试，拦住用户的只是我们自己的预检。
- 不变量 9 的措辞从「只请求 `127.0.0.1`」改为「只请求本机回环（`127.0.0.1` 或 `[::1]`）」——仍是回环，原意不变（用户 2026-12-12 确认）。

### 托盘（#3）

- 照 MyGo 文档与 vibe-atlas：`OnBeforeQuit` 置退出标记；主窗口 `OnClose` 在「缩到托盘」且非退出时 `PreventDefault` + `Hide`。
  **不注册 `OnWindowAllClosed`**：「退出」模式关窗仍走默认的「最后一个窗口关闭即退出」→ `OnBeforeQuit` → 清理，不变量 5 的路径不变。
- 托盘：单击打开主窗口；右键菜单「打开 Easy Port」「退出」。退出走 `mygo.App.Quit()`。
- 单实例：`RequestSingleInstanceLock`，第二次启动时唤回已有窗口（缩在托盘时尤其需要，否则会起第二个进程争同一份 `state.json`）。
- 设置存 `Prefs.CloseAction`（`tray` / `quit`，缺省按 `quit`），字段 `omitempty`，不升配置版本。
- 托盘图标 `resources/tray.png`（32×32，由 `resources/icon.png` 缩小），`//go:embed` 进主程序，并加入 `resourcesExclude`，保持单文件（不变量 4）。

## 实现清单

| 位置 | 内容 |
|---|---|
| `internal/tunnel/provider.go`、`cloudflared.go` | `Provider` 加 `ctx`；`spawnWith` 响应取消；`ErrCancelled`、`ErrStarting`；`ErrPortNotListening` 文案 |
| `internal/tunnel/registry.go`、`domain.go` | `begin` / `complete`、`CreateInBackground`、取消贯穿各停止路径、`loopbackHost` |
| `internal/tunnel/site.go` | 探测地址用 `loopbackHost` |
| `internal/web/console.go` 及各测试替身 | 跟随 `Provider` 签名 |
| `internal/store/store.go` | `Prefs.CloseAction` |
| `main.go`、`app.go`、`tray.go` | 托盘、关窗行为、单实例、`System.CloseAction` / `SetCloseAction`；`Tunnels.Create` 改调 `CreateInBackground` |
| `src/hooks/use-tunnels.ts`、`tunnel-card.tsx`、`create-tunnel-form.tsx`、`App.tsx` | 建立中占位、取消、结果提示、动态轮询 |
| `src/lib/system.ts`、`src/hooks/use-close-action.ts`、`settings-page.tsx` | 「关闭窗口时」设置 |
| `AGENTS.md`、`README.md`、`docs/api.md`、`docs/architecture/project-structure.md`、`docs/operations.md` | 不变量 5 / 9 措辞、功能说明、接口合同、排障 |

## 验收标准

1. 自动检查：`bun run typecheck && bun run lint`、`CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...` 通过。
2. 新增测试：
   - 并发对同一端口建立两次，只有一个成功、只剩一个 cloudflared 进程；
   - 建立中取消（断开 / 删除），进程被回收、`Establish` 返回 `ErrCancelled`；
   - `CreateInBackground` 立即返回 `starting`，随后转 `running`；失败时转 `failed`；
   - 只监听 `[::1]` 的端口能通过端口检查、读到网页标题；
   - `Prefs.CloseAction` 往返落盘。
3. 用户验收（真实窗口）：建立中卡片与「取消」、托盘图标与菜单、「关闭窗口时」两种模式、托盘状态下再次双击程序唤回窗口、Vite 默认配置的端口能映射。

## 回滚

逐条可独立回退：托盘部分删 `tray.go` 与 `main.go` 的钩子、去掉设置项（`prefs.closeAction` 旧版本会忽略）；建立流程回退到 `Establish` 一段式即恢复原行为；回环探测回退 `loopbackHost` 即可。

## 实施记录（2026-12-12）

- 与计划一致的部分：上面「实现清单」全部落地；测试新增在 `internal/tunnel/start_test.go`、`site_test.go`、`e2e_test.go`、`tray_test.go`。
- 偏离与补充：
  - 后台建立在拉起 cloudflared 时失败（找不到引擎、超时、提前退出），条目**留下并转为失败态**写明原因，不再像以前那样不留记录——
    新流程下输入框在占位时就清空了，留着失败卡片才能一键重试。原测试「失败不应登记」相应改为「留下失败态」。
  - 原 `Registry.Insert` 只剩测试在用，移到测试辅助 `insertRunning`；复用条目的语义（保留收藏、标签，取消归档，作废旧定时器）改由 `begin` 承担，两条相关测试改走真实的 `Establish`。
  - 启动时自动重连、域名重连遇到「已被别的路径接手」（取消 / 正在建立 / 已在运行）时不再把条目标成失败（`superseded`）。
  - 随 0.7.0 发布（用户 2026-12-12 要求「都完成后提交推送发布」），`CHANGELOG.md` 的 `## 0.7.0` 即更新说明。
- 自动检查：`go vet ./...`、`go test ./...`、`bun run typecheck`、`bun run lint` 通过；
  `EASY_PORT_E2E=1` 的两条真实 cloudflared 测试通过（含「只监听 `::1` 的服务经隧道可达」）；`mygo build -skip-installer` 到临时目录成功，产物仍是单个 `EasyPort.exe`。
- 未做：没有启动程序看窗口。MyGo 没有覆盖数据目录的办法，一启动会读真实的 `state.json` 并自动重连映射、生成公网链接，留给用户验收。
