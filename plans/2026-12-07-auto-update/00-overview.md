# 检查更新与自动更新

> 状态：`[partial]`：已实现，等用户验收与首次发布
>
> 来源：用户 2026-12-07 要求「设置里面还要有 vibe-atlas 检查更新和自动更新等等更新类的同款功能和机制」。

## 目标

照搬 vibe-atlas（`C:\Vibe_Coding\Zker67\vibe-atlas\updates.go` 及其界面）的行为，不另起一套：

- 按设置自动检查：不自动检查 / 启动时检查（默认，启动约 3 秒后）/ 定时检查（每小时 / 每 6 小时 / 每天）。
- 发现新版本时右下角提示「发现新版本 x.y.z」，带「去更新」「稍后」；点「去更新」在提示里显示下载进度，装好后自动重新打开，没有单独的更新窗口。
- 失败时提示原因，带「重试」「去 GitHub」。
- 设置页「更新」：当前版本、检查更新 / 去更新、所有版本（GitHub）、自动检查更新的方式与间隔。
- 发布页只放安装版、便携版和自动更新必需的两个文件（`scripts/release.sh`）。

## easy-port 特有的地方

- **更新会重启应用**：重启走正常退出（`App.Relaunch` → `OnBeforeQuit` → `Registry.ShutdownAll`），子进程照常回收（不变量 5）。
  正在运行的映射会断开、重启后按「下次启动时自动映射」重建并分配**新链接**——提示里写明这一点。
- 偏好（外观、检查方式、间隔）存在 `state.json` 的 `prefs` 段，由 `Registry` 统一写盘（不变量 3）。
- 便携版就是单个 `EasyPort.exe`（不变量 4），发布时直接上传，不打 zip。

## 不变量

- 更新包必须用 `mygo keygen` 生成的私钥签名，程序只接受内置公钥能验证的包；私钥在 `%AppData%\mygo\update-keys\easy-port\mygo-update.key`，不进仓库。
- 只读取公开的 Release 文件，不上传任何数据。
- 开发版、不带签名打包的版本、放在不能写入的文件夹里的程序不检查（`mygo.Updater.Enabled()`）。

## 实现清单

| 位置 | 内容 |
|---|---|
| `mygo.config.ts` | `updates: { publicKey, github: "Zker67/easy-port", deltas: 0 }`，版本升到 0.4.0 |
| `updates.go` | 状态机、`updateChanged` 事件、后台按计划检查、重试与错误文案、`githubFeed`（避缓存 + 504 时改走 API）、测试用 `EASY_PORT_UPDATE_DIR` |
| `internal/store`、`internal/tunnel/registry.go` | `Prefs`：theme / updateCheck / updateInterval |
| `src/lib/updates.ts`、`src/components/update-toast.tsx` | 跟随事件的状态与右下角提示 |
| `src/components/pages/settings-page.tsx` | 「更新」分组 |
| `scripts/release.sh`、`CHANGELOG.md` | 带签名打包、建草稿 Release，只传四个文件 |

## 验收标准

1. `bun run typecheck && bun run lint`、`go vet ./...`、`go test ./...` 通过。
2. 带签名的 `bun run build` 生成 `update-windows-amd64.json` 与更新包。
3. 用户验收：设置里的「更新」、右下角提示的样子；首次发布 v0.4.0 后，下一个版本能从 0.4.0 自动更新过去。

## 回滚

去掉 `mygo.config.ts` 的 `updates`，删除 `updates.go` 与界面部分；`state.json` 多出的 `prefs` 段旧版本会忽略。
