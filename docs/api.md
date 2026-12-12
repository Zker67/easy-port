# API 与接口说明

> 本文件维护项目 API、schema、事件合同和跨模块接口。
> 这里的「API」主要指前端与 Go 侧之间的 MyGo 绑定合同。
> Web 远程控制台另有一套内嵌 HTTP 接口，见文末「Web 控制台 HTTP 接口」。

## MyGo 绑定列表

Go 侧服务定义在根目录 `app.go`，由 `mygo.Bind` / `mygo.BindAs` 注册；`mygo generate`（`bun run dev` / `bun run build`
会自动执行）据此生成 `src/mygo.ts`（不入库）。组件不直接用生成文件，而是经 `src/lib/tunnel-api.ts`、
`src/lib/system.ts` 调用，类型与本表一一对应。可空参数在 Go 侧是指针，TS 侧是 `T | null`。

### `Tunnels`

| 方法 | 参数 | 返回 | 职责 |
|---|---|---|---|
| `checkEngine` | - | `EngineStatus` | 检测 cloudflared 是否可用及版本（随包内嵌优先，回退 PATH） |
| `startupWarning` | - | `string \| null` | 启动时读取配置产生的告警，供提示一次 |
| `urlTimeoutSecs` | - | `number` | 建立隧道的最长等待秒数，供前端等待提示引用 |
| `create` | `port`, `label \| null`, `expireMinutes \| null` | `Tunnel` | 建立映射；同端口已有历史记录时复用该条目。**校验通过即返回 `starting` 的条目**，cloudflared 在后台拉起，结果（`running` / `failed`）由 `list` 看到；端口没有服务、已在运行（`已在映射中`）或正在建立时同步报错。给定 `expireMinutes` 时在建立成功后设定定时关闭 |
| `setExpiry` | `id`, `minutes \| null` | `string \| null` | 设定/取消定时关闭，返回到期时刻；`null`/`0` 表示取消。仅对活跃映射有效 |
| `stop` | `id` | - | 断开并回收子进程，条目转为 `stopped`；对 `starting` 的条目即取消建立 |
| `remove` | `id` | - | 移除记录（同时回收进程）。绑定了自有域名的先删 Cloudflare 上的隧道与 DNS 记录，删不掉就保留记录（已断开）并报错 |
| `setAutoStart` | `id`, `enabled` | - | 设置该条是否在下次启动时自动重建 |
| `restore` | - | `RestoreOutcome[]` | 重建所有标记自动重连的条目 |
| `list` | - | `Tunnel[]` | 全部条目，按创建时间倒序 |
| `autoStartFlags` | - | `Record<string, boolean>` | 各条自动重连开关状态，键为隧道 id |
| `setLabel` | `id`, `label \| null` | - | 修改备注；`null` 或空串即清除。与运行状态无关，随时可改 |
| `setTags` | `id`, `tags: string[]` | - | 覆盖式设置标签；裁空白、去重（大小写不敏感）、超 5 个截断 |
| `allTags` | - | `string[]` | 当前用到的全部标签，按名称排序。从条目现算，无独立标签表 |
| `setFavorite` | `id`, `favorite` | - | 收藏/取消收藏；收藏的条目在映射页单独成区，且不参与「归档已关闭」 |
| `setArchived` | `id`, `archived` | - | 归档/取消归档单条；活跃映射不允许归档 |
| `archiveInactive` | - | `number` | 归档所有已断开/失败且未收藏的条目，返回归档条数 |
| `purgeArchived` | - | `number` | 彻底删除所有已归档记录，返回删除条数。绑定了自有域名的先删云端资源，删不掉的留在历史里并报错 |
| `bindDomain` | `id`, `zoneId`, `sub` | `Tunnel` | 绑定自有域名 `sub.<域名>`：建远程管理隧道 → 写转发规则 → 建代理 CNAME，失败回滚。`sub` 只能一段；主机名已有任何 DNS 记录时拒绝。运行中的会断开后用新域名重连；`starting` 时拒绝 |
| `unbindDomain` | `id` | `Tunnel` | 先停进程，再删 DNS 记录（仅当仍指向本隧道）与隧道；运行中的改回随机链接。删不掉时保留绑定，可重试；`starting` 时拒绝 |
| `metrics` | - | `Record<string, TunnelMetrics>` | 各活跃映射的访问统计，键为隧道 id。抓不到的条目缺席而非报错 |
| `counts` | - | `TunnelCounts` | 活跃数与历史累计数。**不含 Web 控制台**——那个数字的语义是「我暴露了几个自己的服务」 |

### `WebConsole`（Web 远程控制台，仅桌面端可调用）

| 方法 | 参数 | 返回 | 职责 |
|---|---|---|---|
| `status` | - | `WebConsoleView` | 配置与运行态；token 只回传「是否已设置」 |
| `setPort` | `port` | - | 改监听端口；运行中不允许改，与已有映射撞端口会被拒 |
| `setLabel` | `label \| null` | - | 改备注 |
| `regenerateToken` | - | `string` | 生成新 token，**明文只在此刻返回一次**；同时作废所有会话 |
| `setAutoStart` | `enabled` | - | 开机是否自动开启。**默认关闭** |
| `start` | - | `WebConsoleView` | 起 HTTP 服务并建立隧道 |
| `restore` | - | `boolean` | 启动时按 `autoStart` 决定是否自动开启，返回是否真的开了 |
| `stop` | - | - | 停服 + 杀隧道 + 作废会话 |

**Web 端调不到这些方法**：它走的是内嵌服务的 HTTP 接口，只能开关已有映射。
控制台不能改自己的配置——否则攻破一次即可把 token 改成攻击者的，永久驻留。

### `Cloudflare`（自有域名的账号配置，仅桌面端可调用）

| 方法 | 参数 | 返回 | 职责 |
|---|---|---|---|
| `status` | - | `CloudflareStatus` | `{ configured, bound, permissions }`；**Token 永不回传** |
| `setToken` | `token` | `Zone[]` | 只读校验（能列域名 + 对所在账号有隧道权限），通过后 DPAPI 加密落盘。已有绑定时新 Token 必须仍能看到那些域名 |
| `clearToken` | - | - | 移除 Token；仍有绑定时拒绝 |
| `zones` | - | `Zone[]` | 账号下的域名，按名称排序；`active` 为 false 的不能绑定 |
| `records` | `zoneId` | `CloudflareRecord[]` | 域名下占用主机名的 A / AAAA / CNAME 记录（`tunnel` 标出指向 Cloudflare Tunnel 的 CNAME），按名称排序。只读；「域名」页据 `Tunnel.hostname` 区分哪些是 Easy Port 建的 |

Token 需要的权限：Account · Cloudflare Tunnel · Edit；Zone · DNS · Edit；Zone · Zone · Read。
Web 控制台调不到这些方法，也不能绑定 / 解绑（不变量 11）。

### `System`（原由 Tauri 插件提供的系统能力）

| 方法 | 参数 | 返回 | 职责 |
|---|---|---|---|
| `version` | - | `string` | 应用版本号，取自 `mygo.config.ts` |
| `openAtLogin` | - | `boolean` | 是否已设置开机自启 |
| `setOpenAtLogin` | `on` | - | 开启 / 关闭开机自启（当前用户的 Run 项）；开发版拒绝 |
| `theme` | - | `"system" \| "light" \| "dark"` | 当前外观，未设置过为 `system` |
| `setTheme` | `theme` | - | 切换外观并落盘（`mygo.Theme.SetSource`）；页面经 `prefers-color-scheme` 跟随 |
| `closeAction` | - | `"tray" \| "quit"` | 关闭主窗口时的行为，未设置过为 `quit` |
| `setCloseAction` | `action` | - | `tray`：关窗只隐藏，映射继续运行，托盘图标单击打开、右键菜单退出；`quit`：关窗即退出。存进 `state.json` 的 `prefs`，下次关窗生效 |
| `openExternal` | `url` | - | 默认浏览器打开链接；只放行 `http` / `https` |
| `copyText` | `text` | - | 写入剪贴板 |

### `Updates`（检查更新与自动更新，`updates.go`）

| 方法 | 参数 | 返回 | 职责 |
|---|---|---|---|
| `state` | - | `UpdateState` | 当前更新状态 |
| `check` | - | `UpdateState` | 立即检查一次；失败时错误文本说明原因（404 / 限流 / 5xx / 超时 / 签名） |
| `install` | - | - | 下载找到的新版本，立即返回；进度经事件推送，装好后 `App.Relaunch` 重启 |
| `schedule` | - | `UpdateSchedule` | 自动检查方式与间隔 |
| `setSchedule` | `check`, `hours` | `UpdateSchedule` | `check` 为 `off` / `launch` / `interval`，`hours` 只能是 1 / 6 / 24；存进 `state.json` 的 `prefs` |

事件 `updateChanged`（`UpdateState`）在检查、下载进度、重启、失败的每一步广播。
`UpdateState`：`{ version, enabled, phase: "idle" | "checking" | "available" | "downloading" | "restarting" | "failed", available, progress, error }`。
`enabled` 为 `false` 时（开发版、不带签名打包、程序所在文件夹不可写）不检查。

### 错误处理

Go 方法返回的 `error` 文本是已本地化的用户可读文案（源自 `tunnel.Error` 等）。MyGo 把它包成 `CallError` 让 Promise 失败，
`src/lib/ipc.ts` 的 `call()` 在调用层统一取出 `message` 再以纯文本抛出——各 hook 的 `onError: String(err)` 因此照常显示，
界面上不会出现 `CallError:` 前缀或方法名。

**错误文案约定**：每条错误都应回答「我现在该做什么」。只陈述现象而不给出下一步动作的文案视为缺陷。
`ErrURLTimeout` 携带秒数而非硬编码在文案里，避免与 `tunnel.URLTimeoutSecs` 漂移（有单元测试守护）。

## 数据结构

```ts
type TunnelStatus =
  | { kind: "starting" }
  | { kind: "running" }
  | { kind: "stopped" }
  | { kind: "failed"; message: string };

interface Tunnel {
  id: string;              // 每次运行重新生成，不持久化
  port: number;
  label: string | null;    // 备注，随时可通过 set_label 修改；空串会收敛为 null
  publicUrl: string | null; // 仅 running 时为非空（starting 是已占住端口、还在等 cloudflared 给链接）
  hostname: string | null;  // 绑定的自有域名；null 为随机链接。断开时也在，重连后链接不变
  status: TunnelStatus;
  createdAt: string;        // RFC 3339；恢复出的条目为 restored-NNNN
  expiresAt: string | null; // 定时关闭到期时刻；纯运行态，不落盘
  archived: boolean;        // 已归档：从「映射」页隐藏，仍在「历史」页
  favorite: boolean;        // 收藏：在「映射」页独立成区
  site: SiteInfo | null;    // 本机服务的站点信息；探测不到为 null
  tags: string[];           // 人工分类标签，可多个、跨端口复用
}

interface SiteInfo {
  title: string | null;  // 网页 <title>
  icon: string | null;   // favicon 的 data URI
}

interface TunnelCounts {
  active: number;       // starting + running
  totalCreated: number; // 历史累计，跨重启保留
}

interface RestoreOutcome {
  port: number;
  ok: boolean;
  error: string | null;
}

interface WebConsoleView {
  port: number;
  label: string | null;
  hasToken: boolean;      // 只回传是否已设置，绝不回传哈希
  status: WebStatus;
  publicUrl: string | null; // 仅运行时非空，不落盘
  autoStart: boolean;
}

type WebStatus =
  | { kind: "stopped" }
  | { kind: "starting" }
  | { kind: "running" }
  | { kind: "failed"; message: string };

/**
 * 访问统计。值是 cloudflared **进程内累计**，隧道一重连就归零——
 * 语义是「本次连接以来」，不是该端口的历史总访问量。
 */
interface TunnelMetrics {
  totalRequests: number;
  requestErrors: number;
  concurrentRequests: number;
  connections: number;  // 到 CF 边缘的连接数，0 表示此刻其实是断的
}

interface EngineStatus {
  available: boolean;
  version: string | null;
  engine: string;              // 恒为 "cloudflared"
  path: string | null;         // 可执行文件位置，供引擎页展示
  bundled: boolean;            // 本次运行是否用的是内嵌释放出的副本
  embedded: boolean;           // 这个构建里有没有编进 cloudflared（编译期事实）
  embeddedSize: number | null; // 内嵌副本字节数，未内嵌为 null
}
```

#### `bundled` 与 `embedded` 不能混为一谈

`bundled === false` 有两种成因，对用户的含义完全不同：

| `embedded` | `bundled` | 处境 | 该怎么办 |
|---|---|---|---|
| `true` | `true` | 一体版，正常 | 单文件自足成立，什么都不用做 |
| `true` | `false` | 一体版但**释放失败**，已回退 PATH | 这是故障：查 app data 是否可写、是否被安全软件拦 |
| `false` | `false` | 轻量版构建（关了 `embed-cloudflared`） | 本来就该自行安装，不是故障 |

只有一个 `bundled` 布尔值时，后两行在界面上是同一句话。引擎页靠 `embedded` 才能
把「你需要装一下」和「本该自带却没成」分开讲。回归测试见
`internal/tunnel/cloudflared_test.go` 的 `Test内嵌与本次是否用上是两回事`。

#### 为什么没有「请求延迟」

`cloudflared_proxy_connect_latency` 统计的是 TCP/WebSocket 代理连接，
普通 HTTP 请求不计入，**实测恒为 0**。唯一有值的延迟是 cloudflared 注册到
边缘的耗时，只在建立连接时记一次，对「这条映射用得多不多」没有意义。
因此刻意不采集，免得界面上显示一个看着像真的的 0ms。

指标端口用 `--metrics 127.0.0.1:0` 让系统分配：cloudflared 默认只在
20241~20245 里挑，撑不住 5 条以上映射。实际端口由它打印在 stderr 上，
与公网链接同一路输出，解析时顺带取出（`tunnel.ParseMetricsPort`）。

### 备注（`label`）与标签（`tags`）是两种东西

不要合并，也不要把其中一个当成另一个的简写：

| | 备注 `label` | 标签 `tags` |
|---|---|---|
| 基数 | 每个端口**一条** | 每个端口**多个**（上限 5） |
| 复用 | 不跨端口 | **跨端口复用**，同名即同一分类 |
| 用途 | 自由文本，说明这个端口是干什么的 | 人工分类，用于筛选 |
| 命令 | `set_label` | `set_tags`（覆盖式） |

标签走**「随用随建」**：没有独立的标签表，`all_tags` 从现有条目现算。
因此某标签的最后一个端口移除它后，该标签自然从筛选栏消失，不需要额外的清理逻辑。

去重是**大小写不敏感**的（`Dev` 与 `dev` 视为同一个，保留首次出现的写法）——
否则筛选栏会出现一眼看去重复的标签。

前端筛选取**并集**：选中多个标签时命中任一即显示。
交集在标签数量少时几乎选不出东西，不符合「点几个标签看看这几类」的直觉。

### 站点探测

进入建立流程（条目转为 `starting`）时 Go 侧起一个 goroutine 探测一次，**只请求本机回环 `http://127.0.0.1:<port>` 或 `http://[::1]:<port>`**（哪个连得上用哪个，同时有服务时优先 IPv4）
（见不变量 9），解析 `<title>` 与 favicon 并把图标转成 data URI 写回条目。
超时 2 秒、HTML 最多读 64 KB、图标最多 128 KB；任一环节失败都返回 `nil`；跳转与页面声明的图标地址只跟随本机回环，指向外部主机的一律跳过，
不影响隧道本身——被映射的目标本来就不一定是网页。

探测是异步的，因此 `create_tunnel` 返回时 `site` 可能还是上次的值（或 `null`），
前端靠 `list_tunnels` 的轮询拿到后续结果。

#### 落盘与校验规则

`site` 会落盘，但**每次启动都重新校验**，三条规则缺一不可：

| 时机 | 行为 |
|---|---|
| 启动加载 | 直接沿用落盘值，列表立刻有名字和图标可认，不必等探测 |
| 启动后校验 | `restore_tunnels` 顺带触发 `spawn_site_refresh`，对每条**存有站点信息**的条目重新探测 |
| 拿到新结果 | 与旧值 `!=` 才覆盖并落盘；相同则不写盘，避免每次启动都改写 `state.json` |

**探测失败时保留旧值**，不清空。目标服务可能只是还没起来或响应慢，
此时把标题清成空白会让列表退化成一排端口号——显示一个可能过时的名字是更好的失败模式。

这与 `publicUrl` 的处理刻意不同：链接失效后是**死链**（点了会报错，有害），
而旧标题最多是**过时**（还能认出是哪个服务，无害且有用）。
不要因为两者都是「运行态派生数据」就套用同一套规则。

开机自启由 `System.openAtLogin` / `System.setOpenAtLogin`（MyGo 的 `App.SetOpenAtLogin`）提供，
封装在 `src/hooks/use-autostart.ts`。

Go 侧结构体用 camelCase 的 `json` 标签；状态是 `{ kind, message? }`（`message` 只在 failed 时出现）。
生成的 TS 类型里 `message` 是可选字段，`tunnel-api.ts` 把它显式转成前端的判别联合（failed 必带 `message`），
组件里 `status.kind === "failed"` 的收窄照常可用。

## 持久化 schema

落盘文件：应用数据目录（`%APPDATA%\Easy Port\`）下的 `state.json`，由 `internal/store/store.go` 维护。

```jsonc
{
  "version": 1,          // 格式版本，不匹配时退回默认值
  "totalCreated": 12,    // 历史累计创建数
  "tunnels": [
    {
      "port": 3000,
      "label": "dev",
      "autoStart": true,
      "archived": false,
      "favorite": false,
      "site": { "title": "我的开发服务器", "icon": "data:image/png;base64,…" },
      "tags": ["前端", "常用"],
      "domain": {          // 绑定的自有域名，没绑定时整段省略
        "hostname": "demo.example.com",
        "zoneId": "…", "accountId": "…", "tunnelId": "…", "dnsRecordId": "…"
      }
    }
  ],
  "web": {                 // Web 控制台配置；缺这一段也能读（按零值处理）
    "port": 17650,
    "label": "家里的电脑",
    "tokenHash": "$argon2id$v=19$...",  // 只存哈希，绝不存明文
    "autoStart": false
  },
  "prefs": {               // 应用级偏好；缺这一段也能读，各项缺省按默认
    "theme": "dark",                // 外观：system / light / dark，缺省 system
    "updateCheck": "launch",        // 自动检查更新：off / launch / interval，缺省 launch
    "updateInterval": 24,           // 定时检查的间隔小时：1 / 6 / 24，缺省 24
    "closeAction": "tray"           // 关闭主窗口时：tray（缩到托盘）/ quit（退出），缺省 quit
  },
  "cloudflare": {          // 自有域名的账号配置；缺这一段也能读
    "tokenEnc": "AQAAANCMnd8B…"     // DPAPI（当前 Windows 用户）加密的 API Token，绝不存明文
  }
}
```

`archived`、`favorite`、`site` 与 `tags` 缺失时都按零值读取，因此**新增这些字段都没有递增 version**：
旧 state.json 缺字段时按 `false` / `null` 处理，可直接读取。后续加字段沿用这个做法。

**刻意不持久化的字段**：`id`（每次运行重新生成）、`publicUrl`、`status`、`expiresAt`。

`site` 落盘的目的是**启动即有名字可认**，不是长期缓存——见下方「站点探测」的校验规则。

`expiresAt` 不落盘的原因与链接同理：隧道随进程退出即失效，跨重启保留一个到期时间没有意义。
定时任务由 Go 侧 `time.AfterFunc` 持有，并带一个递增的代数（generation）；stop / remove / 崩溃 / 复用条目
四条路径都必须作废它（`entry.cancelExpiry()`），否则旧定时器会在到点时误杀重建后的同 id 隧道。

`publicUrl` 不落盘是硬性约束，原因有二：

1. Quick Tunnel 域名由边缘在进程存活期间临时分配，进程退出即失效，存下来只是死链。
2. 不变量 6 要求链接不留存于任何文件。

因此**「自动重连」重建的是隧道，不是旧链接**——每次都会分配新链接。

**自有域名是例外**：`domain.hostname` 是用户选定、跨重启有效的地址，属于用户意图，落盘（2026-12-07 用户确认）；
重连后链接不变。隧道的运行 Token 不落盘，每次建立时用 API 现取。

## Web 控制台 HTTP 接口

内嵌服务只监听 `127.0.0.1`，对外暴露完全交给 cloudflared——
绑 `0.0.0.0` 会让同局域网的任何人直接摸到控制台。

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `POST` | `/api/login` | 否 | body `{token}`，成功下发 HttpOnly 会话 cookie |
| `POST` | `/api/logout` | 是 | 作废当前会话 |
| `GET` | `/api/tunnels` | 是 | 列出未归档映射（`WebTunnelView`） |
| `POST` | `/api/tunnels/:id/start` | 是 | 开启**已有**映射 |
| `POST` | `/api/tunnels/:id/stop` | 是 | 断开 |
| `GET` | `/*` | 否 | 静态资源，来自 `//go:embed` 的 `dist-web/`，不做文件系统路径拼接 |

**暴露面刻意收敛**：没有新建、删除、改配置的接口，更没有改控制台自身的接口。
`WebTunnelView` 是显式转换而非直接序列化 `Tunnel`——这是一道闸，
将来给 `Tunnel` 加敏感字段时不会因为忘记收敛而自动外泄（也因此不含 favicon）。

安全措施清单（token / 会话 / 限速 / 响应头）见
[plans/2026-09-10-web-console/02-security.md](../plans/2026-09-10-web-console/02-security.md)，
回归测试在 `internal/web/web_test.go` 与 `auth_test.go`。

## 变更规则

- 增删绑定方法时同步更新本表与 `src/lib/tunnel-api.ts` / `src/lib/system.ts`。
- 改动落盘 schema 必须递增 `version`，并在 `internal/store/store.go` 处理旧版本（当前策略：不认识则退回默认值）。
- API 或 schema 变更应写清兼容性影响；计划阶段草案写入 `plans/`，定稿后同步到本文件。
