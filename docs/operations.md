# 运行与部署说明

> 本文件维护项目如何启动、配置、构建、测试和部署。README 只保留最短入口。

## 前置依赖

| 依赖 | 用途 | 是否随应用打包 |
|---|---|---|
| Go 1.27+ | 桌面程序（MyGo）与全部后端逻辑 | 否（开发期） |
| Bun | 安装前端依赖、跑 Vite 与 `mygo-cli` | 否（开发期） |
| `cloudflared` | 穿透引擎，运行时由应用 spawn | **是**，用 `//go:embed` 内嵌进 `EasyPort.exe` |
| `dist-web/` | Web 远程控制台的前端产物 | **是**，用 `//go:embed` 内嵌 |

MyGo 不需要 cgo（`mygo` CLI 默认 `CGO_ENABLED=0`）；Windows 11 自带 WebView2，Windows 10 需另装 WebView2 Runtime。
MyGo CLI 以 `go tool` 方式锁在 `go.mod` 里（`tool github.com/egoist/mygo/cmd/mygo`），
`bun run dev` / `bun run build` 调用的是 `node_modules` 里同版本的 `mygo-cli`，无需全局安装。

### 构建前必须先产出 dist-web

```bash
bun run build:console    # 产出 dist-web/，约 11.6 KB gzip
```

`embed_web.go` 里的 `//go:embed all:dist-web` 在**编译期**读目录，缺了它 `go build` / `go vet` 直接失败——
这不是运行时才报的错。`bun run build`（即 `mygo build`）的 `buildCommand` 已包含这一步；
**只有单独跑 `bun run dev`、`go vet`、`go test` 前需要先手动执行一次**。`dist-web/` 是产物，**不入库**。

Web 端刻意 alias `react` → `preact/compat`：控制台要在手机上过公网加载，
桌面端那份 153 KB gzip 的包不合适，换 Preact 后降到 11.6 KB。

### 构建前必须先获取 cloudflared

二进制约 53 MB，**不入库**，构建前需先下载到 `binaries/`，脚本会接着压成 zstd（约 14 MB）供内嵌：

```bash
bun scripts/fetch-cloudflared.mjs           # 从 GitHub Releases 下载最新版
bun scripts/fetch-cloudflared.mjs 2026.9.0  # 指定版本
bun scripts/fetch-cloudflared.mjs --local   # 从本机已装的 cloudflared 复制
```

文件名按 Go 的平台命名：`binaries/cloudflared-<GOOS>-<GOARCH><ext>`（如 `cloudflared-windows-amd64.exe`），
编进程序的是同名加 `.zst` 的压缩版，与 `embed_engine_windows_amd64.go` 对应。
压缩由 `scripts/pack-engine.mjs` 完成（zstd 19 级，约 20 秒），源文件没变就跳过；
`bun run dev` 与 `bun run build` 都会先跑它，只换了原始二进制时也可以手动跑。
**文件缺失时编译直接失败**，报错形如
`pattern binaries/cloudflared-windows-amd64.exe.zst: no matching files found`——看到它就先跑上面的脚本。
目前只有 windows/amd64 内嵌引擎，其他平台自动按轻量版构建。

想构建不含引擎的轻量版时加构建标签 `noembed`：

```bash
CGO_ENABLED=0 go build -tags noembed .          # 只编程序
GOFLAGS=-tags=noembed bun run build              # 连同安装包（mygo build 会合并 GOFLAGS 里的 tags）
```

**运行时解析顺序**：应用数据目录的 `engine/cloudflared.exe`（首次运行时从内嵌数据解压释放，
按解压后大小比对决定是否跳过覆写）→ 主程序同级的 `cloudflared.exe` → 系统 PATH。
开发版（`bun run dev`）同样会释放内嵌副本；轻量版只剩后两条，因此开发机建议自备一份。

单文件自足性可这样验证：把 `EasyPort.exe` 单独拷到一个空目录，清空
`%APPDATA%\Easy Port\engine\`，运行后该目录应出现 53 MB 的 `cloudflared.exe`。

`cloudflared` 安装方式：

```bash
# Windows
winget install --id Cloudflare.cloudflared

# macOS
brew install cloudflared
```

应用启动时先尝试释放内嵌副本，再判断引擎可用性；所有路径都拿不到时界面进入引导态，不静默失败。
**「引擎」页**会显示本次用的是随包版本还是系统版本，并区分「轻量版本来就没内嵌」
与「内嵌了但释放失败」——后者是故障，需要查应用数据目录是否可写。

## 本地启动

```bash
bun install
bun scripts/fetch-cloudflared.mjs
bun run build:console
bun run dev
```

`bun run dev` 即 `mygo dev`：生成 `src/mygo.ts`（Go ↔ TS 绑定，生成文件不入库）、起 Vite（固定 1420 端口）、
编译并启动名为「Easy Port Dev」的开发版；改 Go 代码会自动重编重启。
开发版的应用数据目录与正式版分开（目录名带 ` Dev` 后缀），也**不允许设置开机自启**（程序是临时构建）。

## 配置

| 配置项 | 位置 | 说明 |
|---|---|---|
| 隧道配置与计数 | 应用数据目录下的 `state.json` | 由应用自动创建与维护，不入库；schema 见 [api.md](./api.md#持久化-schema) |
| 释放出的穿透引擎 | 应用数据目录下的 `engine/cloudflared.exe` | 首次运行时从内嵌数据写出，可安全删除（下次启动会重新释放） |
| Web 控制台配置 | `state.json` 的 `web` 段 | 端口、备注、自动开启开关与 **token 的 Argon2id 哈希**；明文 token 不落盘 |
| 应用身份 | `mygo.config.ts` | 名称、identifier、版本、安装包信息；版本号同步改 `package.json` |

`state.json` 只存端口、备注、自动重连开关与历史累计计数，采用「先写 `.tmp` 再 rename」的原子写。
**公网链接不落盘**：Quick Tunnel 域名随进程退出即失效，缓存无意义且违反不变量 6。

文件损坏、版本不认识或目录不可用时，应用退回空列表启动并在界面提示一次，不阻断使用。
注意 `state.json` 必须是**不带 BOM** 的 UTF-8，手工编辑时别用会加 BOM 的编辑器保存。

应用数据目录由 MyGo 按显示名决定：Windows 下为 `%APPDATA%\Easy Port\`。
2026-12-07 从 Tauri 迁到 MyGo 时**不迁移旧数据**（经用户确认）：旧版的 `%APPDATA%\com.zker67.easyport\`
不再读取，旧 token 需在桌面端重新生成；旧版写的开机自启项与安装目录需要时手动卸载旧版清理。

本项目不使用环境变量存放密钥。Quick Tunnel 模式无需 Cloudflare 账号或 token。

> 若未来接入 frp 等需要凭据的 provider，凭据只存放于应用数据目录并由操作系统权限保护，禁止写入仓库内任何文件。

## 测试与构建

```bash
bun run typecheck      # tsc --noEmit
bun run lint           # oxlint
bun run build          # mygo build：前端 + Web 控制台 + Go 程序 + NSIS 安装包

# Go 测试（先 bun run build:console，embed 需要 dist-web/）
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...

# 真实公网端到端测试（需外网与本机 cloudflared，默认跳过）
EASY_PORT_E2E=1 CGO_ENABLED=0 go test ./internal/tunnel/ -run E2E -v
```

本机没有 C 编译器时 `-race` 不可用（它需要 cgo），并发正确性靠锁的设计与定向测试保证。

| 测试文件 | 覆盖 | 需要外网 |
|---|---|---|
| `internal/store/store_test.go` | 落盘往返、损坏 / 未知版本退回默认、链接不落盘、内存模式 | 否 |
| `internal/tunnel/cloudflared_test.go`、`metrics_test.go`、`site_test.go` | 链接与指标端口解析、内嵌释放、站点探测只走本机 | 否 |
| `internal/tunnel/registry_test.go` | 标签 / 备注 / 站点 / 归档规则；崩溃感知、主动停止不误报、定时关闭、复用条目作废旧定时器、建立路径（假引擎走真实 stderr 解析） | 否 |
| `internal/tunnel/job_windows_test.go` | 强杀父进程后子进程不残留（Job Object），**别删** | 否 |
| `internal/tunnel/e2e_test.go` | 真实 cloudflared 建隧道、公网回访、访问计数与请求数一致 | 是（`EASY_PORT_E2E=1`） |
| `internal/web/auth_test.go`、`web_test.go` | token / 会话 / 限速；真起 HTTP 服务验证未登录 401、cookie 属性、限速与认证失败不可区分、换 token 踢线、安全响应头、不允许的路由不存在、关闭后端口释放、超大请求体 | 否 |

测试里需要的子进程（代替 cloudflared 的长睡进程、假引擎、被强杀的探针）都由测试二进制按环境变量
`EASY_PORT_TEST_HELPER` 把自己再启动一次，不依赖本机装了 node 或其他工具（见 `internal/tunnel/helpers_test.go`）。

Web 控制台的测试是安全措施的回归证据，**删改前先读
[plans/2026-09-10-web-console/02-security.md](../plans/2026-09-10-web-console/02-security.md)。**

构建产物（默认内嵌 cloudflared）：

| 产物 | 路径 | 体积 |
|---|---|---|
| 安装包 | `build/windows-amd64/easyport-setup-<版本>-amd64.exe` | 约 18 MB |
| 免安装主程序 | `build/windows-amd64/EasyPort.exe` | 约 28 MB |

安装包按用户安装到 `%LOCALAPPDATA%\Programs\`，比主程序小是因为 NSIS 对内嵌的 cloudflared 做了压缩。免安装版可单文件拷走运行。

## 获取 shadcn 组件

```bash
bun scripts/fetch-shadcn.mjs <组件名>...
```

shadcn CLI 的 `add` 在 npm 11 下会执行畸形命令而必然失败，故改用只读的 `view` 取官方源码。

**取下来的源码必须人工检查后才能用**，registry 不保证与本项目环境兼容。已踩过两次：

| 组件 | 问题 | 后果 |
|---|---|---|
| `switch` | 用 `data-checked:` 变体，但 Radix 渲染的是 `data-state="checked"`；且具名 group 变体未生成 CSS | 开关完全不可用，只显示一个圆点 |
| `select` | 从 `@/app/(create)/components/icon-placeholder` 导入图标占位组件 | 路径不存在，构建直接失败 |
| `select` | `position` 默认 `item-aligned` + 硬性 `min-w-36` | 面板盖在触发器上且比它更宽，不像下拉菜单 |
| `tooltip` | 用 `data-open:` / `data-closed:` 变体，但 Radix 渲染的是 `data-state="open"` | 与 `switch` 同一个坑：动画完全不生效 |
| `tooltip` | 箭头（旋转 45° 的方块）要与气泡描边拼合，各 `side` 下都对齐很难 | 出现位置不对的小三角，已改为不渲染箭头 |

检查清单：`data-checked` / `data-unchecked` / `data-open` / `data-closed` 一律改为 `data-[state=…]`；非本项目的 import 路径需换成 `lucide-react`；Next.js 的 `"use client"` 指令可删除。
**注意 `tsc` 与 `oxlint` 发现不了第一类问题**——它编译通过但渲染不出来，必须在真实界面里确认。

一个不依赖界面的快速自查：构建后在编译产物里 grep 对应选择器，没生成规则就是踩了这个坑。

```bash
bun run build:ui && grep -c 'data-state=open' dist/assets/index-*.css
```

> grep 时注意 CSS 里的类名是**转义**的（`.group-hover\:bg-primary\/60`），
> 直接搜 `after:absolute` 这种原样写法会假阴性。搜属性值或用 Python 正则更可靠。

同一类坑不限于 registry 组件——自己写的 Tailwind 也会中招：

| 写法 | 问题 | 后果 |
|---|---|---|
| `after:absolute` 等 `after:` 变体 | 未配 `content-['']`，不生成 `::after` 规则 | 伪元素完全不渲染，界面上什么都看不到 |

侧栏拖拽把手的指示线最初就写成了 `after:`，编译产物里 `::after` 规则数为 0。
**改用真实子元素**，不依赖伪元素。

## Web 远程控制台

在「Web」页给应用自己开一个端口并映射出去，就能在手机等其他设备上开关本机的映射。

- **必须先设置访问 token 才能开启**，没有 token 时 `WebConsole.start` 直接拒绝。
- token 由 CSPRNG 生成（32 字节 → 43 字符 base64url），**明文只在生成时显示一次**，
  之后只剩 Argon2id 哈希；忘了就重新生成。
- 重新生成 token 会**立即作废所有已登录会话**，旧设备需重新输入。
- 该端口不出现在「映射」页，也不计入侧栏「映射」的运行数——它是应用自己的控制面，不是用户的服务。
- Web 端只能**开关已有映射**，不能新建、删除、改配置，更不能改控制台自身。

| 现象 | 排查方向 |
|---|---|
| 开启时报「无法监听本机 X 端口」 | 端口被占用，换一个（默认 17650） |
| 手机上打不开 | 隧道是否还在（cloudflared 挂了会连带停掉服务）；链接是否是最新的——每次开启都是新域名 |
| 反复输错 token 后正确 token 也进不去 | 触发了限速锁定（每来源 5 次失败锁 15 分钟），等待或重启应用 |
| 换了 token 后手机被登出 | 预期行为，重新输入新 token |

## 部署

本项目为本地桌面应用，通过 GitHub Releases 分发构建产物，无服务端部署环节。

### 发布新版本

做法照搬 vibe-atlas。更新包用 Ed25519 私钥签名，程序只接受内置公钥（`mygo.config.ts` 的 `updates.publicKey`）能验证的包。
私钥在本机 `%AppData%\mygo\update-keys\easy-port\mygo-update.key`，**不进仓库**，另外在密码管理器里留一份：
丢了它，已安装的程序就再也收不到更新；别人拿到它就能给用户推代码。同级的 `vibe-atlas\`、`cuepad\` 和上一层的 `mygo-update.key` 是别的项目的，不要用，也不要覆盖。

1. 改 `mygo.config.ts` 与 `package.json` 的 `version`，在 `CHANGELOG.md` 加同名小节（如 `## 0.4.1`），它就是更新说明。
2. 提交并推送，打上 `v<版本>` 标签并推送。
3. 运行 `bash scripts/release.sh`：检查工作区干净、标签在远端且是当前提交、有更新说明，然后带私钥打包，
   在 GitHub 上建草稿 Release，只上传四个文件：安装版 `EasyPort-<版本>-Setup.exe`、便携版 `EasyPort-<版本>-Portable.exe`，
   以及自动更新用的 `easyport-<版本>-windows-amd64.tar.gz`（更新包）和 `update-windows-amd64.json`（清单）。
   不用 `mygo build -upload`，它还会上传 `install.ps1` 和 `SHA256SUMS`。
4. 检查草稿里的文件，再正式发布：`gh release edit v<版本> --repo Zker67/easy-port --draft=false --latest`。
   发布后它成为 latest，已安装的程序读 `releases/latest/download/update-windows-amd64.json` 发现它。

撤回某个版本：把它的 Release 删除或改回草稿。增量包已关掉（`updates.deltas: 0`），每次下载完整更新包（约 20 MB）。

程序侧：按设置 → 更新 里的「自动检查更新」检查（默认启动约 3 秒后检查一次；定时检查时之后按间隔检查），
取清单时地址带随机参数（`?t=`）避开中间缓存的旧跳转；github.com 6 秒内不响应或出错时改走 GitHub API；
网络问题或 5xx 自动重试；点「去更新」下载更新包，校验签名后替换程序所在文件夹里的文件，再自动重启。
**重启会断开所有映射**，标了「下次启动时自动映射」的会重建，但链接是新的；有映射在跑时，更新提示里会写明。

### 本地验证更新

不发 Release 也能走一遍完整流程：`EASY_PORT_UPDATE_DIR` 让程序从本地文件夹读更新（签名照样校验）。

```bash
KEY="$APPDATA/mygo/update-keys/easy-port/mygo-update.key"
MYGO_UPDATER_PRIVATE_KEY="$(cat "$KEY")" bun run build                          # 旧版本，如 0.4.0
MYGO_UPDATER_PRIVATE_KEY="$(cat "$KEY")" bunx mygo build -version 0.4.1 -skip-installer -o <临时目录>/new
cp build/windows-amd64/EasyPort.exe <临时目录>/old/
EASY_PORT_UPDATE_DIR='<临时目录>\new\windows-amd64' '<临时目录>\old\EasyPort.exe'
```

打新版本前 `CHANGELOG.md` 里要有对应小节（`## 0.4.1`），否则 `mygo build` 拒绝打包；只为本地验证时临时加一节，打完还原。

约 3 秒后右下角提示「发现新版本 0.4.1」，点「去更新」后应显示进度、自动重新打开，设置 → 更新 里版本变成 0.4.1。
连 GitHub 测试取清单：`EASY_PORT_LIVE=1 go test -run GithubFeedLive .`。

## 故障排查

| 现象 | 排查方向 |
|---|---|
| 界面提示 cloudflared 不可用 | 先看引擎页显示的来源。随包版本失败时检查应用数据目录的 `engine/` 是否可写（被安全软件拦截、磁盘满）；回退到系统版本时确认 `cloudflared --version` 在终端可执行、PATH 对 GUI 进程生效（Windows 下需重启应用或注销重登） |
| 首次启动比平时慢几秒 | 正在把内嵌引擎解压成 53 MB 的 `cloudflared.exe` 释放到 `engine/`，只发生一次；之后按大小比对跳过 |
| 映射卡片不显示网页名字和图标 | 目标端口不是网页、2 秒内没响应、或页面没有 `<title>`。探测失败不影响隧道本身 |
| 隧道创建后拿不到链接 | cloudflared 的链接输出在 stderr 而非 stdout，确认两路输出都被捕获 |
| 应用退出后隧道仍存活 | 先看设置「关闭窗口时」是否为「缩到托盘」——那样关窗本就不退出，右键托盘图标「退出」才会断开；正常退出看 `main.go` 的 `OnBeforeQuit`（注意别注册 `OnWindowAllClosed`，否则关窗不退出）；**强制结束**看 Job Object 是否生效（`internal/tunnel/job_windows.go`，创建失败会打日志）。排查残留：`Get-Process cloudflared` |
| 链接可打开但页面报错 | 确认本机目标端口确有服务在监听，且监听地址不是仅 `127.0.0.1` 之外的受限接口 |
| 窗口拖不动 | 标题栏缺 `.app-titlebar`（`--app-region: drag`），或被设了 `--app-region: no-drag` 的子元素占满 |
| 标题栏内容被右上角按钮盖住 | 右侧没留 `--mygo-titlebar-inset-right`；窗口按钮是系统画的，页面只能让位 |
| 条目显示「隧道进程意外退出」 | cloudflared 自行退出（网络中断、被安全软件结束）。重新点击映射即可，会分配新链接 |
| 重启后链接变了 | 预期行为。Quick Tunnel 每次分配的域名都是新的，无法保留旧链接 |
| 重启后配置丢失 | 检查界面启动提示；`state.json` 损坏时会退回空列表并给出告警 |
| 一直不提示新版本 | 先看设置 → 更新 是不是选了「不自动检查」，再手动检查。提示「不能自动更新」：开发版、不带签名打包的版本，或程序所在文件夹不能写入。提示 504：多半是本机代理转发 GitHub 下载超时，程序会自动改走 GitHub API；403：这个 IP 一小时内调 GitHub API 超过 60 次，过会儿再试。也可以到 GitHub Releases 下载新版覆盖 |
