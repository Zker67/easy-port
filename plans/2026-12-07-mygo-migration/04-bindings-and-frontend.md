# 04 绑定层与前端接入

> 状态：`[done]`

## 目标

- 把 28 个 Tauri command 改成 MyGo 绑定。
- 前端不再依赖任何 `@tauri-apps/*` 包。
- 标题栏改用系统窗口按钮。

完成后，桌面端所有功能都通过 Go 后端跑通。

## 不变量

- 前端拿到的数据形状和 `docs/api.md`、`src/lib/tunnel-types.ts` 一致。`src-web/` 也在用这些类型，所以不改。
- 错误文案仍是 Go 侧给出的本地化文本。界面上不能出现 `CallError:`、`Error:` 这类前缀，也不能出现方法名。
- 不变量 7（不用原生控件、不用 `title` 属性）继续有效。

## 实现清单

### Go 绑定（`app.go`）

按职责分成三个服务，分别用 `mygo.Bind` 注册：

| 服务 | 方法（TS 侧名称） | 对应原 command |
|---|---|---|
| `Tunnels` | `checkEngine`、`startupWarning`、`urlTimeoutSecs`、`create`、`stop`、`remove`、`setAutoStart`、`setExpiry`、`restore`、`list`、`autoStartFlags`、`setLabel`、`setTags`、`allTags`、`setFavorite`、`setArchived`、`archiveInactive`、`purgeArchived`、`counts`、`metrics` | 20 个隧道 command |
| `WebConsole` | `status`、`setPort`、`setLabel`、`regenerateToken`、`setAutoStart`、`start`、`restore`、`stop` | 8 个 Web 控制台 command |
| `System` | `version`、`openAtLogin`、`setOpenAtLogin`、`openExternal`、`copyText` | 原来由 Tauri 插件提供的能力 |

- 可选参数用指针，例如 `create(port, label *string, expireMinutes *uint32)`，生成到 TS 里是 `T | null`。
- `System.openExternal` 只允许 `http:` / `https:`，其他协议直接拒绝。外部输入要在边界处校验。
- `System.setOpenAtLogin` 在开发版（`mygo dev`）里直接返回提示、不生效，避免开发版写进 Run 项。具体判断方式参照 vibe-atlas 的做法。
- 启动期的副作用（释放引擎、加载 `state.json`）放在 `WhenReady` 里执行。`mygo generate` 运行时不能有这些副作用。

### 前端调用层

- `src/lib/tunnel-api.ts`：
  - 函数签名保持不变，内部从 `invoke("xxx")` 改为调用生成的客户端。
  - 生成的类型和 `tunnel-types.ts` 在调用层对齐，类型不一致就让 `tsc` 报错，不用 `as any` 绕过。
- 在这一层统一处理错误：用 `isCallError(e)` 判断，取出 `e.message` 后再抛出纯文本。
  - 所有 hook 里的 `onError: (err: string)` 和 `String(err)` 都不用改，显示效果和 Tauri 版一样。
- `src/hooks/use-web-console.ts`：同样换到生成的客户端。
- `src/hooks/use-autostart.ts`：改用 `System.openAtLogin` / `setOpenAtLogin`。
- `src/hooks/use-app-version.ts`：改用 `System.version`。
- `openUrl`、`writeText` 的 4 处调用（engine-guard、engine-page、web-page、tunnel-card）都改为调用 `System.openExternal` / `System.copyText`。
  - 新增一个 `src/lib/system.ts` 做薄封装，让组件不直接依赖生成文件。
- 卸载 `@tauri-apps/api`、`@tauri-apps/cli`、`@tauri-apps/plugin-autostart`、`@tauri-apps/plugin-clipboard-manager`、`@tauri-apps/plugin-opener`。
- 用 `grep -r "@tauri-apps" src src-web` 确认没有残留引用。

### 标题栏（不变量 8 改写）

- `titlebar.tsx`：
  - 删掉最小化、最大化、关闭三个按钮，以及 `isMaximized` / `onResized` 的状态跟随。
  - 整条标题栏设 `--app-region: drag`。里面需要点击的元素设 `no-drag`；按 MyGo 的文档，按钮和输入框默认就能点，实际以测试为准。
  - 右侧留出 `var(--mygo-titlebar-inset-right)` 的宽度，左侧对应留出 `--mygo-titlebar-inset-left`，避免盖住系统按钮。
  - 高度仍为 40，和 `TitleBarHeight: 40` 对齐。
- 删除 `data-tauri-drag-region` 的所有用法。
- `src-tauri/capabilities/` 里的窗口权限不再需要，在 05 随 Rust 一起删。

### 定时刷新

现在靠 TanStack Query 轮询 `list_tunnels` 等接口，前端没有监听后端事件。本轮**不引入** MyGo 事件，保持轮询，避免顺带改变行为。

## 验收标准

- `tsc --noEmit`、`bun run lint`、`bun run build:ui` 通过。
- `grep -r "@tauri-apps\|data-tauri" src src-web` 无结果。
- 手动冒烟测试（开发者自测，非视觉项）：
  - 新建一条映射，拿到链接。
  - 断开后重连。
  - 设定时关闭，到点后自动断开。
  - 改备注、标签、收藏，归档后在历史页能恢复。
  - Web 控制台：生成 token，开启，用手机登录后开关一条映射，再关闭。
  - 打开链接、复制链接。
  - 打开开机自启开关后，注册表 Run 项出现；关闭后消失。
- 用户验收：
  - 标题栏拖拽、双击最大化、系统按钮和贴靠布局正常。
  - 右侧按钮不盖住页面内容。
  - 深浅色主题下标题栏观感一致。

## 回滚

前端改动集中在 `src/lib/`、`src/hooks/`、`titlebar.tsx` 和 4 个组件里，可以按文件 `git checkout` 恢复。
