# 02 核心层：存储、引擎与注册表

> 状态：`[done]`

## 目标

把 `src-tauri/src/store.rs` 和 `tunnel/*` 用 Go 重写到 `internal/store` 与 `internal/tunnel`，
行为与现有 Rust 实现一致，现有单元测试和集成测试全部用 Go 改写并通过。

## 不变量

- 不变量 1：UI 和绑定层只依赖 `Provider` 接口与引擎无关的类型，不直接引用 cloudflared 的实现。
- 不变量 4：引擎来源按顺序找：内嵌释放 → 主程序同级 → PATH。PATH 回退不可删。
- 不变量 5：所有子进程都经 `cloudflared.Spawn` 启动，并加入 Job Object。
- 不变量 6：日志和错误里不出现隧道 URL。
- 不变量 9、10：站点探测只请求 `127.0.0.1`；站点信息落盘，启动时重新校验，不一致才覆盖，失败保留旧值。
- `state.json` 的 schema 和 `docs/api.md` 保持一致，`version` 仍为 1。只是不再读旧路径。

## 实现清单

### `internal/store`（对应 `store.rs`）

- 类型：`PersistedTunnel`、`PersistedState`、`StateStore`。
  - JSON 字段名用 camelCase，和现在的 schema 完全一致。
  - 新增字段缺失时按零值处理，对应 Rust 的 `serde(default)`。
- `Load()` 返回 `(PersistedState, warning string)`：
  - 文件不存在：返回默认值，不告警。
  - 文件损坏或版本不认识：返回默认值，并带一条告警。
- `Save()`：先写 `.tmp`，再 `os.Rename` 覆盖。Windows 上目标已存在时，`os.Rename` 也能替换，用测试确认。
- 路径为空时进入内存模式，不落盘。

### `internal/tunnel/provider.go`（对应 `provider.rs`）

- `TunnelStatus`：用 `{Kind string; Message string}` 加自定义 `MarshalJSON`，输出 `{"kind":"failed","message":"…"}`。`message` 只在 failed 时出现。
- `Tunnel`、`SiteInfo`、`EngineStatus`、`TunnelCounts`、`RestoreOutcome`：
  - 可空字段用指针，对应 TS 里的 `| null`。
  - 时间字段保持 RFC 3339 字符串。
  - `createdAt` 允许出现 `restored-NNNN` 这种非时间值，所以用 `string`，不用 `time.Time`。
- `TunnelError`：一组哨兵错误加带参数的错误类型。
  - 文案逐条照搬 Rust 版，每条都要告诉用户下一步该做什么。
  - `UrlTimeout` 的秒数从常量取，不写死在文案里。
- `Provider` 接口：`Spawn(port) (*Spawned, error)`、`CheckEngine() EngineStatus`。

### `internal/tunnel/cloudflared.go`（对应 `cloudflared.rs`）

- 内嵌字节由 `main` 包注入：`cloudflared.SetEmbedded([]byte)`。用 `noembed` 构建时注入 nil。
- `ExtractEmbedded(dir)`：已有文件体积一致就跳过，否则先写临时文件再 rename。
- 引擎路径解析：
  - 用一个只设置一次的路径（`sync.Once`）保存解析结果。
  - 没有解析结果时，回退成 `"cloudflared"`，交给 `exec.LookPath`。
- `Spawn(port)`：
  - 启动参数照搬现有实现：`tunnel --url http://localhost:<port> --no-autoupdate --metrics 127.0.0.1:0`。
  - 设 `SysProcAttr{HideWindow: true, CreationFlags: CREATE_NO_WINDOW}`。
  - `Start()` 之后立刻调用 `job.Assign(pid)`。
  - 逐行读 stderr，取公网链接和 metrics 端口，30 秒超时。
  - stdout 也要一直读，取到链接后 stderr 同样要继续读完，否则管道写满会把 cloudflared 卡住。
  - 找不到程序时返回 `EngineMissing`，其他启动失败返回 `SpawnFailed`。
- `CheckEngine()`：
  - 跑一次 `cloudflared --version`。
  - 填好 `bundled`、`embedded`、`embeddedSize`。这两个状态不能混为一谈（见 api.md）。

### `internal/tunnel/job_windows.go` / `job_other.go`（对应 `job.rs`）

- 进程内只创建一个 Job Object（`sync.Once`），设置 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`。
- `Assign(pid)`：用 `OpenProcess` + `AssignProcessToJobObject` 把进程加进去。失败只记日志，不中断建隧道。
- 非 Windows 平台是空实现。

### `internal/tunnel/metrics.go`、`site.go`

- 正则、按名字取指标的规则、限额照搬：
  - 超时 2 秒。
  - HTML 最多读 64 KB，图标最多读 128 KB。
- 站点探测用专门的 `http.Client`：
  - 关闭代理（`Proxy: nil`），否则系统代理可能把 127.0.0.1 的请求转出去，违反不变量 9。
  - 跟随跳转时只允许 127.0.0.1。

### `internal/tunnel/registry.go`（对应 `registry.rs`，约 1,170 行，主体工作量在这里）

- 用一把 `sync.Mutex` 保护 `Inner`。持锁期间不做网络请求，也不等进程退出。
- 每条隧道起一个 goroutine 等 `cmd.Wait()`：
  - 用户主动 stop/remove 时，先设 `expectedExit`。
  - 非预期退出时，状态改为 `failed`。
  - Go 的 `Process.Kill()` 不需要拿着和 `Wait` 同一把锁，所以 Rust 里「存 pid 再发系统信号」的绕法可以去掉。改用 `*os.Process`。
- 定时关闭用 `time.AfterFunc`，每条记录保存它的 `*time.Timer`：
  - stop、remove、崩溃、复用条目这四条路径都必须 `Stop()` 它。
  - 计时器触发时要核对代数（generation）。否则旧计时器到点后，会误杀用同一个 id 重建的隧道。
- 其余方法逐一对应：
  - 增删改：`Insert`、`Stop`、`Remove`、`SetAutoStart`、`SetExpiry`、`SetLabel`、`SetTags`、`SetFavorite`、`SetArchived`。
  - 批量：`ArchiveInactive`、`PurgeArchived`。
  - 查询：`List`、`AllTags`、`AutoStartFlags`、`Counts`、`MetricsPorts`、`FindByPort`。
  - 站点：`SpawnSiteProbe`、`SpawnSiteRefresh`。
  - Web 快照：`WebSnapshot`、`SetWebSnapshot`。
  - 退出：`ShutdownAll(ctx)`。
- 业务规则照搬，每条都有对应测试：
  - 标签：去掉首尾空白，大小写不敏感去重，最多 5 个。
  - 备注：空串收敛为 null。
  - 活跃中的映射不能归档；「归档已关闭」跳过收藏项。
  - 恢复时复用同端口的已有条目，并自动取消归档。
  - 每次隧道变动都会落盘，落盘时 `web` 段不能被抹掉。

## 测试（Rust → Go 对照）

| Rust | Go |
|---|---|
| `store.rs` 7 项 | `internal/store/store_test.go` |
| `cloudflared.rs` 6 项 | `internal/tunnel/cloudflared_test.go` |
| `metrics.rs` 6 项、`site.rs` 4 项 | `metrics_test.go`、`site_test.go` |
| `registry.rs` 6 项 | `registry_test.go` |
| `tests/registry_lifecycle.rs` | `registry_lifecycle_test.go`：用一个假的子进程代替 cloudflared，测崩溃感知和落盘往返，不需外网 |
| `tests/job_object.rs` + `examples/job_orphan_probe.rs` | `job_windows_test.go`：测试二进制用 `TestMain` + 环境变量把自己当探针进程再启动一次，然后从外部强杀，断言孙进程不残留。**不能删** |
| `tests/tunnel_e2e.rs` | `tunnel_e2e_test.go`：需外网，条件不满足时 `t.Skip` |
| `tests/metrics_e2e.rs` | `metrics_e2e_test.go`：需外网，并且本机 3080 端口要有服务，条件不满足时 `t.Skip` |

测试名沿用中文语义。Go 允许中文标识符，写成 `Test落盘状态能恢复计数与条目` 这种形式即可。

## 验收标准

- `CGO_ENABLED=0 go vet ./internal/...`、`CGO_ENABLED=0 go test ./internal/...` 通过。
- `go test -race ./internal/tunnel/...` 无数据竞争。
- 强杀测试在 Windows 上真实通过，不是被跳过。
- `tunnel_e2e` 在有外网时通过。

## 回滚

`internal/` 是新增目录，删掉即可。本阶段不影响 Rust 版。
