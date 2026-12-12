# 项目结构总览

> 当前项目的目录结构、职责边界和层级索引以本文件为准。

## 总分层

```text
项目根目录/
├── 入口与协作层
├── 项目文档层
├── 外部参考层
├── 计划层
├── 应用源码层
└── 运行与产物层
```

## 入口与协作层

| 路径 | 职责 |
|---|---|
| `README.md` | 项目总览、快速启动和文档分流 |
| `AGENTS.md` | AI 助手协作入口、约束和项目不变量 |
| `.agent/rules/` | 项目级可自动加载规则 |

## 项目文档层

| 路径 | 职责 |
|---|---|
| `docs/README.md` | 当前项目文档总入口 |
| `docs/architecture/` | 架构、结构、边界和长期技术事实 |
| `docs/operations.md` | 运行、配置、部署和运维说明 |
| `docs/api.md` | API、接口、schema 和事件合同说明 |

## 外部参考层

| 路径 | 职责 |
|---|---|
| `references/README.md` | 外部资料总索引 |
| `references/external-docs/` | 外部文档、标准、教程和资料结构 |
| `references/external-repos/` | 外部仓库、参考实现和对比分析 |

外部参考只记录来源和可借鉴点。采纳后的当前项目事实应回写到 `docs/` 或源码，不应停留在 `references/`。

## 计划层

| 路径 | 职责 |
|---|---|
| `plans/` | 计划、设计草案、执行过程和验收状态 |

## 应用源码层

M1–M9 实际落地结构（M9 起宿主为 MyGo + Go）：

```text
src/                            # React 前端
├── App.tsx                     # 应用外壳：标题栏 + 侧栏 + 内容区
├── main.tsx                    # 入口，挂载 QueryClient 与 Toaster
├── index.css                   # Tailwind 4 主题（中性灰 + 隧道状态色 + 侧栏底色 + 弹簧曲线 --spring-pop）
├── components/
│   ├── titlebar.tsx            # 标题栏内容区（拖拽区 + 收起侧栏 + 外观切换 + 给系统窗口按钮让位，不变量 8）
│   ├── sidebar.tsx             # 侧栏导航：映射 / 历史 / 域名 / Web / 引擎，左下角设置；可收起为图标态、可拖拽
│   ├── nav-icons.tsx / .css    # 侧栏自绘 SVG 图标：悬停播一次（h-*）、选中时循环（l-*）
│   ├── pages/
│   │   ├── mappings-page.tsx   # 工作台：收藏 / 已开启 / 已关闭分区 + 筛选搜索 + 创建表单
│   │   ├── history-page.tsx    # 档案：全部记录（含运行中），可恢复 / 删除
│   │   ├── domains-page.tsx    # 自有域名：Cloudflare Token + 每个域名的 Easy Port 绑定（可绑 / 解绑）与已有记录（只读）
│   │   ├── web-page.tsx        # Web 远程控制台：风险提示 + token + 端口配置 + 开关
│   │   ├── engine-page.tsx     # 穿透引擎：来源判定、内嵌体积、工作模式与安装引导
│   │   └── settings-page.tsx   # 常规（开机自启）+ 更新（检查 / 去更新 / 自动检查方式）
│   ├── engine-guard.tsx        # cloudflared 缺失时的安装引导
│   ├── create-tunnel-form.tsx  # 端口输入与创建
│   ├── port-badge.tsx          # 端口号专用渲染（纯数字，无 localhost: 与 : 前缀）
│   ├── label-editor.tsx        # 就地编辑备注（每端口一条自由文本）
│   ├── tag-editor.tsx          # 标签增删（人工分类，跨端口复用，用于筛选）
│   ├── domain-editor.tsx       # 卡片上的绑定自有域名入口 + 共用的解绑按钮
│   ├── tunnel-card.tsx         # 单条展示：两行信息（端口与站点 / 链接、备注、标签）+ 操作区，低频操作悬停浮现
│   ├── update-toast.tsx        # 右下角新版本提示：去更新 / 进度 / 重启 / 失败重试
│   └── ui/                     # shadcn 组件源码 + 自建 number-field / tooltip（替代原生控件与 title）
├── hooks/
│   ├── use-tunnels.ts          # TanStack Query 封装 + 启动时自动重连
│   ├── use-autostart.ts        # 系统开机自启（Go 侧 System.setOpenAtLogin）
│   ├── use-theme.ts            # 外观切换（Go 侧 System.setTheme，存 state.json）
│   └── use-update-schedule.ts  # 自动检查更新的方式与间隔（Go 侧 Updates.setSchedule）
└── lib/
    ├── tunnel-types.ts         # 桌面端与 Web 端共享的类型定义
    ├── ipc.ts                  # 调用 Go 的统一出口：CallError 收敛为纯文本
    ├── tunnel-api.ts           # 隧道与控制台的调用封装，对齐 Go 侧（经生成的 mygo.ts）
    ├── system.ts               # 打开链接、剪贴板、版本、开机自启、外观
    ├── updates.ts              # 更新状态（跟随 updateChanged 事件，zustand）与操作
    ├── ui-store.ts             # 纯客户端 UI 偏好（侧栏收起态），zustand + localStorage
    ├── motion.tsx              # 动效：滑动选中高亮 Glide、切页淡入 useEntrance（照 vibe-atlas）
    ├── segmented.ts            # 分段选择（映射页筛选、设置页选项）共用的一套样式
    └── utils.ts                # cn()

src-web/                        # Web 远程控制台前端，独立打包为 dist-web/
├── index.html                  # 独立入口，不复用桌面端的 index.html
├── main.tsx                    # 挂载，无 router
├── App.tsx                     # 登录页 + 映射列表两个态
├── api.ts                      # fetch 封装，走 cookie 会话
└── styles.css                  # 手写约 100 行：oklch + 深浅色 + 44px 触控目标

main.go                         # 入口：单实例、Bind 服务、建窗口（隐藏标题栏 + 系统按钮）、OnBeforeQuit 清理
tray.go                         # 托盘图标与「关闭窗口时」（缩到托盘 = 隐藏窗口，不注册 OnWindowAllClosed，不变量 5）
app.go                          # 绑定给前端的服务：Tunnels / WebConsole / System，见 docs/api.md
updates.go                      # 检查更新与自动更新（Updates 服务 + updateChanged 事件），照搬 vibe-atlas
embed_engine_windows_amd64.go   # //go:embed 内嵌 cloudflared（构建标签 noembed 可关闭，不变量 4）
embed_engine_none.go            # 轻量版 / 其他平台：不内嵌
embed_web.go                    # //go:embed 内嵌 dist-web/（Web 控制台前端）
mygo.config.ts                  # 应用身份、开发与构建命令、绑定输出路径、签名更新（updates）
CHANGELOG.md                    # 各版本更新说明，mygo build 写进更新清单
resources/icon.png              # 程序与安装包图标（不随程序复制）
resources/tray.png              # 托盘图标 32×32，由 icon.png 缩成，go:embed 进主程序（不随程序复制）
binaries/                       # cloudflared 二进制，不入库，由 fetch 脚本获取

internal/
├── store/                      # state.json 原子读写（不变量 3、6）
├── secret/                     # DPAPI 加解密，保存 Cloudflare API Token（非 Windows 明确报不支持）
├── cloudflare/                 # 自有域名：Cloudflare API 客户端 + Service（实现 tunnel.Domains）
├── tunnel/                     # 隧道领域逻辑
│   ├── provider.go             # 引擎无关类型、Provider 接口与错误（不变量 1）
│   ├── cloudflared.go          # 内嵌释放 / spawn / 抓 stderr 取链接与指标端口
│   ├── job_windows.go          # Windows Job Object：强杀应用时由内核连带清理子进程
│   ├── metrics.go              # 读 cloudflared 指标端口，得到访问计数
│   ├── site.go                 # 本机站点探测：标题与 favicon（不变量 9、10）
│   ├── domain.go               # 自有域名接口 Domains 与绑定 / 解绑 / 云端清理（不变量 13）
│   └── registry.go             # 注册表、计数、进程监视、定时关闭与落盘
└── web/                        # Web 远程控制台（不变量 11）
    ├── auth.go                 # token 生成 / Argon2id 哈希 / 会话 / 两级限速
    ├── console.go              # 控制台状态、开启关闭与隧道监视（Service）
    ├── server.go               # net/http 路由、鉴权中间件、暴露面收敛
    └── assets.go               # 内嵌静态资源（fs.ValidPath，结构上杜绝路径穿越）

scripts/
├── fetch-cloudflared.mjs       # 取穿透引擎二进制到 binaries/（构建前必跑）
├── pack-engine.mjs             # 把引擎压成 .zst 供内嵌（dev / build 前自动跑）
├── release.sh                  # 带签名打包并建草稿 Release，只传四个文件
└── fetch-shadcn.mjs            # 从 registry 取 shadcn 组件源码
```

### 关键边界

- **provider 抽象**：`internal/tunnel/provider.go` 定义引擎无关的类型与 `Provider` 接口，UI 层与 `app.go` 只依赖该抽象和 `Registry`，不得直接引用 cloudflared 的实现细节。
- **计数唯一来源**：活跃映射数量由 `internal/tunnel/registry.go` 持有，前端只读展示，不在 UI 层维护第二份计数。
- **进程清理有两层**：正常退出（含关掉最后一个窗口）由 `OnBeforeQuit` 遍历注册表与控制台清理；
  强杀时没有任何 Go 代码能执行，改由 Windows Job Object 在内核层兜底
  （`internal/tunnel/job_windows.go`，`spawn` 时立即绑定）。只有第一层时，用户用任务管理器
  结束应用会留下仍在公网挂着隧道的孤儿进程——这是实测出来的缺陷。
- **持久化只存意图**：`internal/store` 只落盘端口、备注、自动重连开关与累计计数；
  `publicUrl` / `status` / `id` 一律不落盘。Quick Tunnel 链接随进程退出即失效，
  缓存下来只是死链，同时不变量 6 要求链接不留存。**「自动重连」重建隧道并拿新链接，不是恢复旧链接。**
  例外是绑定的自有域名（`domain`）：用户选定、跨重启有效，落盘，重连后不变。
- **自有域名不留孤儿资源**：绑定失败回滚已建隧道；解绑、删除映射、清空历史都先删云端隧道与 DNS 记录，
  删不掉就保留本地记录供重试；仍有绑定时不允许移除 Token。
- **映射页与历史页的分工**：映射页是工作台，展示所有 `archived == false` 的条目——
  **包括已断开的**，因为用户断开后往往要立刻重连，让它消失会导致「刚断开就找不到」。
  只有主动「归档」才移出映射页。历史页是档案，展示**全部**记录（含运行中）。
  归档 ≠ 删除：归档只改可见性，记录仍在历史页；`purge_archived` 才是真删除。
  历史页刻意**不提供**「下次启动时自动映射」开关——那是映射面板的属性，
  放在历史里会让人以为归档的记录也会被自动拉起。
  从历史「恢复」走的是 `Tunnels.create` 复用同 id 条目的路径，`Insert` 会自动取消归档。
- **进程监视**：注册表为每条隧道起一个 goroutine 等 `cmd.Wait()`，进程非预期退出时把状态改为
  `failed`，避免 UI 上留下「运行中」的死链。用户主动 stop / remove 会先置 `expected`
  标记以区分崩溃；Go 的 `Process.Kill` 与 `Wait` 可并发调用，不需要额外的 pid 绕法。
  stderr 用自建的 `os.Pipe` 而不是 `StderrPipe`：后者会在 `Wait` 时被关闭，与读取 goroutine 抢。
- **映射页的分区规则**：收藏 → 已开启 → 已关闭，且**收藏优先于运行状态**——
  收藏的条目即使已断开也留在收藏区。这是刻意的：否则一条收藏的映射会在开关时
  在两个分区之间跳来跳去，用户找不到它。同理「归档已关闭」跳过收藏项。
- **端口是主体单位**：一条映射就是「某个端口对外的一扇门」，端口号因此排在卡片最前
  并用 `port-badge.tsx` 专门渲染，**只显示数字**（既无 `localhost:` 也无 `:`）——
  本应用映射的永远是本机端口，这些前缀对每条都相同、不携带信息，胶囊样式本身已表明是端口。
  备注同理属于端口而非某次创建，
  用 `label-editor.tsx` 就地编辑，不必重建映射（`Tunnels.setLabel`）。
- **卡片的两行结构**：`tunnel-card.tsx` 的信息区固定两行——
  ① 状态点 + 端口 + 站点图标标题 + 状态徽章，② 公网 URL，后接已有的备注、标签与域名标记。
  **URL 行未运行时也占位**（显示「未运行，无公网链接」），否则状态一变卡片高度会跳。
  低频操作平时透明、悬停卡片（或键盘焦点进入卡片）才浮现（`REVEAL` 常量，用 opacity 不用 display，
  占位不变、悬停不跳）：空的「添加备注」「+ 标签」「绑定自有域名」，以及删除 / 归档 → 断开 → 定时 → 收藏。
  常驻贴右的只有主操作：重连 / 恢复，或复制 → 浏览器打开；自动映射开启时也常驻（那是状态），
  它排在两组交界处，常驻时紧挨主操作，不留空洞。
  已断开的卡片整体 `opacity-65`，悬停恢复，让运行中的一眼跳出来；出错的不降权（要看见错误）。
  自动映射用 `Repeat` 图标而非 `Power`／时钟类——前者会和断开撞语义，后者会和定时关闭撞。
- **只有一个高对比按钮**：「映射」提交按钮用前景色实心（深色主题白底黑字），带 `↵` 提示；
  其余选中态都不用实心主题色，避免和主按钮抢视线，也**不用左竖线**（个人风格约定）。
  - 侧栏：选中底色由 `Glide` 画，切换时滑过去；文字加粗。浅色主题侧栏铺 `--sidebar` 浅灰，
    选中是浮起的白卡片（细描边 + 轻阴影）；深色是 `bg-foreground/10` 加极细内描边。
    黑色叠底在浅色下发灰难看、完全不铺底又太弱，这两种都试过被否了。
  - 映射页筛选与设置页选项是同一个分段控件样式（`lib/segmented.ts`）：淡灰底座 + 滑动的「抬起药丸」。
- **侧栏自绘图标**（`nav-icons.tsx`，做法照 lol-material-tool 的 `icons.css`）：悬停播一次 `h-*`、
  选中时循环 `l-*`，两种挂在不同部件或嵌套的 `<g>` 上；一次性动作终点即静止态、循环首尾无缝，
  中途打断不跳。动作顺着图形意象：连线描出与光流、指针倒拨、链环分合、手机滑入、闪电落下、齿轮转动。
- **动效的手感统一**：`index.css` 的 `--spring-pop`（380ms、轻微回弹，与 vibe-atlas 同一条）
  驱动 `Glide` 滑动与下拉面板弹出；映射列表的 `motion` 弹簧也调成同一节奏（`visualDuration: 0.38`）。
  切页走 `useEntrance` 淡入。
- **颜色只有三种语义**：白（前景色，主按钮与选中）、绿（`status-online`，运行中：状态灯、运行中端口的细边）、
  红 / 黄（出错、断开、公开提示）。主题蓝只留给焦点环、开关、更新进度条这类控件反馈，
  标签、链接悬停、定时 / 自动映射的开启态都用前景色，不再用蓝。
  深浅色主题的中性色彩度压到接近 0（`index.css`），避免大面积蓝调。
- **映射列表的动画**（`mappings-page.tsx`，依赖 `motion`）：分组标题和卡片拍平成一个列表交给
  `AnimatePresence mode="popLayout"`，卡片换分组时 key 不变、不重新挂载，`layout="position"` 把它平滑移过去；
  入场与退场互为镜像（`CARD_HIDDEN`）；
  只动位置不动尺寸，否则卡片变高时文字会被 scale 拉伸。`initial={false}` 避免切页时整列重放入场，
  `MotionConfig reducedMotion="user"` 跟随系统「减少动态效果」。
- **键盘**：映射页按 `/` 聚焦搜索框（正在输入时不抢，端口框例外，靠 `data-slash-search` 放行），
  搜索框里 Esc 先清空、再按一次离开。
- **备注与标签不是一回事**：备注是每端口一条的自由文本，标签是跨端口复用的人工分类。
  标签走「随用随建」——没有独立标签表，`Tunnels.allTags` 从现有条目现算，
  最后一个端口移除某标签后它自然消失。筛选取并集，详见 [api.md](../api.md)。
- **两套「状态」不要混**：Go 侧的数据走 TanStack Query + `state.json`；
  纯界面偏好（侧栏收起态）走 `lib/ui-store.ts` 的 zustand + localStorage。
  界面偏好不该进 `state.json`——它既不需要 Go 侧知道，也不该混进隧道配置。
- **站点信息的存活期**：`site` 与 `publicUrl` 的处理刻意不同——链接不落盘（旧的是死链），
  站点标题与图标**落盘**（旧的只是过时，仍能认出是哪个服务）。
  启动时先用落盘值填上，再由 `SpawnSiteRefresh` 重新探测；不一致才覆盖，
  探测失败保留旧值。改这里前先读不变量 10，别把两者当成同一类数据。
- **Web 控制台在注册表之外**：`web.Console` 不是 `tunnel.Registry` 里的一条隧道——
  它是应用自己的控制面，不该出现在映射页、不计入活跃数量、不被「归档全部」波及。
  放进注册表会让每个消费者都长出「除非是那条特殊的」分支。
  但它的配置**要跟着 `state.json` 一起落盘**，所以注册表持有一份 `web` 快照，
  否则任何一次隧道变动的落盘都会把控制台配置抹掉（已有回归测试守着）。
- **Web 端暴露面是显式收敛的**：`web.TunnelView` 是从 `Tunnel` 显式转换而非直接序列化，
  将来给 `Tunnel` 加敏感字段时不会自动外泄（也因此不含 favicon——上百 KB 的 data URI
  不值得让手机端过公网拉）。接口只有「列出 + 开 + 关」，没有新建、删除、改配置。
- **明文 token 只存在一瞬**：生成时返回给界面显示一次，落盘的只有 Argon2id 哈希。
  `SetTokenHash` 同时 `RevokeAll()`——换了 token 却让旧会话继续用，换 token 就没意义了。
- **引擎页与设置页都在引擎守卫之前**：`App.tsx` 的 `renderPage` 里这两页先于
  `EngineGuard` 返回。引擎页承载安装命令与「重新检测」，把它挡在守卫后面等于
  「要先有引擎才能去装引擎」。改动路由顺序时别把这两个分支挪到守卫下面。
- **引擎解析**：`cloudflared.go` 用包级变量（读写锁保护）存释放出的路径，
  `main.go` 在 `WhenReady` 里调 `ExtractEmbedded` 并 `SetSidecar` 写入；未设或释放失败时
  `program()` 退回字符串 `"cloudflared"` 交给系统 PATH 解析（不变量 4 的回退路径）。
  启动期副作用都放在 `WhenReady`：`mygo generate` 只跑到 `App.Run` 就返回，不该碰用户数据。
  内嵌的是 zstd 压缩版，释放时边解压边写；按解压后大小（zstd 帧头）比对决定是否跳过，避免每次启动都写 53 MB。

新增源码目录后，应在本文件补充职责说明；如果子目录超过两个稳定模块，建议在该目录内新增 `README.md`。

## 运行与产物层

运行脚本、构建配置、部署文件和生成产物按项目实际情况补充。构建产物、缓存、日志、数据库、真实配置和本地路径默认不入库。
