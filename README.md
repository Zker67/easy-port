# Easy Port

> **AI 助手**：请先阅读 [AGENTS.md](./AGENTS.md)，再开始任何操作。

## 项目简介

把本机任意端口一键映射到一条公网 HTTPS 链接，供其他机器访问；随时断开，并实时显示当前活跃映射数量。

## 目录

- [下载安装](#下载安装)
- [需求概述](#需求概述)
- [功能特性](#功能特性)
- [使用方法](#使用方法)
- [配置说明](#配置说明)
- [文档结构](#文档结构)
- [开发路线](#开发路线)

## 需求概述

### 核心需求

- [x] **映射**：输入本机端口（如 `3000`），生成一条外网可访问的 HTTPS 链接。
- [x] **断开**：随时终止任意一条映射，释放对应隧道。
- [x] **计数**：界面实时显示当前活跃映射数量与历史累计数量。

### 技术选型

| 层级 | 技术 | 说明 |
|---|---|---|
| 前端 | React 19 + TypeScript + Vite | 桌面端 WebView 界面 |
| 样式 | Tailwind CSS 4 + shadcn/ui + Motion | 组件与设计系统；Motion 只用于映射列表的换位与进出场动画 |
| 状态 | Zustand（客户端）+ TanStack Query（隧道状态轮询） | 客户端 UI 状态与 Go 侧数据分离 |
| 桌面容器 | MyGo 1.0.0-beta.4 | 窗口（系统标题栏按钮）、Go ↔ TypeScript 绑定、开机自启、剪贴板、打包 |
| 后端 | Go 1.27 | 子进程生命周期管理、stderr 解析、Job Object 兜底 |
| Web 控制台 | Go `net/http`（进程内）+ Preact | 手机端远程开关映射，独立打包为 11.6 KB gzip |
| 穿透引擎 | cloudflared Quick Tunnel | 免服务器、免注册，自动分配 `*.trycloudflare.com` 域名 |
| 数据存储 | 本地 JSON 文件（应用数据目录下的 `state.json`） | 仅存隧道配置与计数，数据量小，不引入数据库 |
| 自动化 | `tsc` 类型检查 + `oxlint` + `go vet` + `go test` | 详见 [docs/operations.md](./docs/operations.md) |

> **不引入的依赖**：独立后端进程（进程管理在 Go 侧，不额外拉 Node；Web 控制台是进程内的 `net/http` 服务）、SQLite/Drizzle（持久化数据量极小，JSON 足够）。见 [AGENTS.md](./AGENTS.md) 的项目不变量。

## 功能特性

- **一键映射**：输入本机端口，几秒内拿到 `https://xxx.trycloudflare.com` 公网链接。
- **自有域名**：在「域名」页填一次 Cloudflare API Token，就能把映射绑到自己的域名（如 `demo.example.com`），重启后链接不变；解绑或删除时自动清掉 Cloudflare 上的隧道与 DNS 记录，不会覆盖已有记录。
- **随时断开**：单条隧道独立停止，进程即时回收。
- **实时计数**：界面显示当前活跃映射数与本次启动累计创建数。
- **访问统计**：每条运行中的映射显示被访问了多少次、有几次出错，看得出这条链接到底有没有人在用。
- **复制 / 打开**：一键复制链接，或直接点击卡片上的链接在浏览器打开。
- **认得出是哪个服务**：自动读取本机服务的网页标题与图标显示在卡片上，不用靠端口号硬记。
- **分区与筛选**：映射页分收藏 / 已开启 / 已关闭三区，可按状态或标签筛选，也能搜端口、备注、标签、网页标题。
- **备注与标签**：备注是每个端口一句话说明，标签是可跨端口复用的分类；两者随时可改，输入即创建标签。
- **单文件即可运行**：cloudflared 内嵌在主程序里，免安装版拷走一个 exe 就能用；找不到时自动回退到系统已装版本。
- **引擎守卫**：随包与系统版本都不可用时给出可复制的安装命令，不静默失败。
- **进程不泄漏**：应用退出时兜底清理所有子进程。
- **配置持久化**：端口、备注与累计计数跨重启保留。
- **自动重连**：为常用端口开启开关，下次启动应用时自动重新建立映射。
- **失效可见**：cloudflared 进程意外退出时条目立即转为失败态，不会挂着一条打不开的死链。
- **定时关闭**：建立时可选 15 分钟 ~ 8 小时，到点自动断开；卡片上实时倒计时，随时可改期或取消。
- **手机上也能开关**：Web 页给应用自己映射一条链接，输入访问 token 后即可在手机等设备上开关本机映射；该端口不占用映射列表，也不计入活跃数量。
- **侧栏分区**：映射（工作台，含已断开的，便于一键重连）/ 历史（全部记录，可恢复）/ 域名（每个域名下 Easy Port 的绑定与已占用的子域名）/ Web / 引擎，设置在左下角。
- **引擎透明可查**：独立的「引擎」页说明本次用的是内置副本还是系统版本、内嵌体积多大、Quick Tunnel 为何每次换链接；引擎缺失时的安装引导也在这里。
- **归档而非删除**：断开的映射留在映射页，归档后才移入历史；历史里随时能恢复回来。
- **开机自启**：可选让 Windows 登录后自动启动应用；与「下次启动时自动映射」叠加即可开机即映射。
- **自动更新**：可选不自动检查、启动时检查或定时检查；发现新版本时右下角提示，点「去更新」后台下载、校验签名并自动重新打开。

> **两个「自动」的区别**：设置页的**开机自启**决定「Windows 开机后是否拉起 Easy Port」；
> 每条映射上的**下次启动时自动映射**决定「Easy Port 启动后是否重建该映射」。两者都开才是开机即映射。

> **关于 Web 控制台的安全**：公网链接**不是密码**——它会出现在 Cloudflare 的边缘日志里，
> 也常被随手截图分享。真正的凭据是访问 token：CSPRNG 生成、只存 Argon2id 哈希、
> 明文仅在生成时显示一次。Web 端只能开关**已有**映射，不能新建、删除或修改控制台自身。

> **关于链接**：cloudflared Quick Tunnel 的域名在进程存活期间临时分配，进程退出即失效。
> 因此「自动重连」重建的是**隧道**，每次都会得到一条**新链接**，旧链接无法恢复，也不会被存盘。
> 想要固定链接就绑定自有域名：需要一个托管在 Cloudflare 的域名，以及一个有
> 「Cloudflare Tunnel 编辑、DNS 编辑、Zone 读取」权限的 API Token（加密保存在本机）。子域名只能一段，
> 因为 Cloudflare 免费证书只覆盖一级子域名。

## 使用方法

### 下载安装

从 [Releases](https://github.com/Zker67/easy-port/releases) 下载，两种形态任选：

| 形态 | 文件 | 体积 | 说明 |
|---|---|---|---|
| 安装版 | `EasyPort-<版本>-Setup.exe` | 约 19 MB | 按用户安装，带开始菜单项与卸载入口，可自动更新 |
| 免安装版 | `EasyPort-<版本>-Portable.exe` | 约 28 MB | 单文件，拷到哪都能直接双击运行 |

两者都**已内置 `cloudflared`**，下载即用，无需任何额外步骤。

### 前置依赖

**无需额外安装**：`cloudflared` 已编进主程序，首次运行时自动释放到应用数据目录。

若因故释放失败，应用会自动回退到系统 PATH 上的 `cloudflared`；两者都没有时，
界面会给出安装引导：

```bash
# Windows 安装 cloudflared
winget install --id Cloudflare.cloudflared
```

> 当前引擎来源可在**「引擎」页**中查看。

### 开发

需要 Go 1.27+ 与 Bun。完整命令与构建顺序见 [docs/operations.md](./docs/operations.md)。

```bash
# 安装依赖
bun install

# 获取穿透引擎二进制（不入库，构建前必跑一次）
bun scripts/fetch-cloudflared.mjs

# 产出 Web 控制台前端（不入库；编译期就要用到，缺了 dist-web/ 直接编译失败）
bun run build:console

# 启动开发环境（起 Vite、生成 src/mygo.ts、编译并启动开发版）
bun run dev

# 类型检查、lint 与 Go 测试
bun run typecheck
bun run lint
CGO_ENABLED=0 go vet ./... && CGO_ENABLED=0 go test ./...

# 构建产物（build/windows-amd64/ 下的 exe 与安装包）
bun run build
```

## 配置说明

### AI 行为配置

- **协作入口**：`AGENTS.md`，AI 首次进入项目时先读取。
- **规则文件**：`.agent/rules/*.md`，使用 YAML frontmatter + Markdown。
- **目录说明**：`.agent/README.md`，说明 `.agent/` 的组织方式与规则写法。

### 项目文档

`docs/` 承载当前代码和程序的长期文档。`README.md` 只做项目总览和入口分流，`AGENTS.md` 只做 AI 协作约束；同一类信息的主维护位置以 `docs/architecture/source-of-truth.md` 为准。

### 外部参考

`references/` 用于记录可参考的外部文档和外部仓库。重要来源可以按自身结构建立子目录，记录上游目录、版本、commit、许可、借鉴点和采纳结论；采纳后的当前项目事实应回写到 `docs/` 或源码。

## 文档结构

```text
项目根目录/
├── AGENTS.md                 # AI 协作入口
├── README.md                 # 项目说明
├── docs/                     # 当前代码和程序的长期文档
│   ├── README.md
│   ├── api.md
│   ├── operations.md
│   └── architecture/
│       ├── README.md
│       ├── source-of-truth.md
│       └── project-structure.md
├── references/               # 外部文档和外部仓库参考
│   ├── README.md
│   ├── external-docs/
│   │   └── README.md
│   └── external-repos/
│       └── README.md
├── plans/                    # 计划、设计和改进追踪
│   └── README.md
└── .agent/                   # AI 项目规则
    ├── README.md
    └── rules/
```

## 开发路线

| 阶段 | 目标 | 状态 |
|---|---|---|
| M0 | 文档骨架与技术选型定稿 | ✅ |
| M1 | 桌面 + React 工程初始化，`cloudflared` 可用性检测 | ✅ |
| M2 | 单条隧道：创建 / 解析链接 / 断开 | ✅ |
| M3 | 多隧道并发管理 + 活跃数量与累计计数 | ✅ |
| M4 | 配置持久化、开机恢复、错误态处理 | ✅ |
| M5 | 打包与开源发布 | ✅ |
| M6 | 界面外壳重构：自建标题栏 / 侧栏 / tooltip，引擎内嵌进单文件 | ✅ |
| M7 | 端口成为持久单位：备注与标签、分区筛选、站点识别 | ✅ |
| M8 | Web 远程控制台：内嵌 HTTP 服务 + token 鉴权，手机端开关映射 | ✅ |
| M9 | 宿主从 Tauri 2（Rust）迁移到 MyGo 1.0（Go），窗口改用系统标题栏按钮 | 待验收 |

详见 [plans/README.md](./plans/README.md)。
