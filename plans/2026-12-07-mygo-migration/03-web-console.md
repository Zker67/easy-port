# 03 Web 远程控制台

> 状态：`[done]`

## 目标

把 `src-tauri/src/web/*` 用 Go 重写到 `internal/web`。
[2026-09-10-web-console/02-security.md](../2026-09-10-web-console/02-security.md) 的验收清单**逐条保留**。
`src-web/` 前端和 HTTP 接口合同都不变。

## 不变量

- 不变量 11 全部条目。**改动其中任何一条之前，先读 02-security.md。**
- 服务只监听 `127.0.0.1`，对外暴露全部交给 cloudflared。
- 控制台不在注册表里。它不计入活跃数，也不受「归档全部」影响。它的配置跟着 `state.json` 一起落盘。
- `WebTunnelView` 由 `Tunnel` 显式转换得到，不直接序列化 `Tunnel`。它不含 favicon。

## 实现清单

### `auth.go`（对应 `auth.rs`）

- `GenerateSecret()`：用 `crypto/rand` 取 32 字节，再转成无填充的 base64url，共 43 个字符。
- `HashToken` / `VerifyToken`：用 `golang.org/x/crypto/argon2.IDKey`。
  - 现在的 Rust 实现用的是 `Argon2::default()`。
  - Go 版参数显式写成 `m=19456, t=2, p=1`，盐取 16 字节，输出 32 字节。这组参数是 OWASP 推荐值，也是 argon2 crate 的默认值。写代码时先打印一个 Rust 版生成的哈希串，核对一遍。
  - 自己编码和解析 PHC 字符串：`$argon2id$v=19$m=…,t=…,p=…$salt$hash`。
  - 比对用 `subtle.ConstantTimeCompare`。
  - 哈希损坏时一律判为不匹配，不 panic。
  - 不需要能读 Rust 版存下的哈希，用户已确认不迁移旧数据。
- `AuthState`：
  - 会话存在内存里，TTL 12 小时。
  - 同一 IP 连续失败 5 次，锁定 15 分钟。
  - 全局兜底：每分钟最多 30 次。
  - `RevokeAll` 作废全部会话。
  - 由调用方加锁，或者内部自带一把 `sync.Mutex`，二选一并在注释里写明。

### `console.go`（对应 `console.rs`）

- `WebConsole`：持有配置、运行状态、隧道进程、HTTP server 和 `AuthState`。
- `PersistedWebConsole`：只落盘 `port`、`label`、`tokenHash`、`autoStart`。默认端口是 17650。
- `WebConsoleView`：只回传 `hasToken`，绝不回传哈希。

### `server.go`（对应 `server.rs`）

- 用 `net/http` 的 `ServeMux`，按 Go 1.22 起支持的「方法 + 路径模式」写法注册路由：
  - `POST /api/login`
  - `POST /api/logout`
  - `GET /api/tunnels`
  - `POST /api/tunnels/{id}/start`
  - `POST /api/tunnels/{id}/stop`
  - `GET /`：静态资源
- 「不允许」清单里的操作不注册路由，访问时自然返回 404。
- 中间件：
  - 鉴权：读会话 cookie。
  - 安全响应头：`CSP default-src 'self'`、`nosniff`、`Referrer-Policy: no-referrer`、`X-Frame-Options: DENY`。
  - 登录请求体用 `http.MaxBytesReader` 限制在 1 KB。
- 客户端 IP：优先取 `CF-Connecting-IP`，取不到再用 `RemoteAddr`。全局兜底计数不依赖任何请求头。
- 所有失败响应都固定为 401 + `{"error":"认证失败"}`，不区分 token 错误和被限速。
- Cookie：`HttpOnly`、`Secure`、`SameSite=Strict`、`Max-Age=43200`、`Path=/`。
- 关闭：调用 `http.Server.Shutdown(ctx)`，同时杀掉控制台的隧道、作废全部会话。关闭后端口立即释放。

### `assets.go`（对应 `assets.rs`）

- 从 `main` 包注入 `fs.FS`，内容是 `dist-web/`。
- 只按固定映射取文件：先用 `fs.ValidPath` 校验路径，再 `fs.ReadFile`，不拼接文件系统路径。
- MIME 按扩展名查表，和现有实现一致。

### `web.go`（对应 `web/mod.rs`）

- 监视控制台隧道进程；进程意外退出时，把状态改为 failed。
- 统一的关闭入口 `ShutdownConsole(ctx)`，退出流程会调用它（见 05）。

## 测试（Rust → Go 对照）

| Rust | Go |
|---|---|
| `auth.rs` 9 项 | `internal/web/auth_test.go` |
| `assets.rs` 3 项：MIME、路径穿越、入口页存在 | `assets_test.go`：入口页测试读真实的 `dist-web/` |
| `console.rs`：落盘不含 token 明文 | `console_test.go` |
| `tests/web_console.rs` 8 项 | `server_test.go`：用 `httptest`，并通过注入回调绕开 cloudflared，不需外网。逐项对应：未登录 401、cookie 属性、错误 token 与限速不可区分、限速期间正确 token 也被拒、换 token 踢线、安全响应头、关闭后端口释放、超大请求体被拒 |

## 验收标准

- `CGO_ENABLED=0 go test ./internal/web/...` 通过。
- 02-security.md「验收标准」里的每一条都在 Go 测试中有对应用例，测试名和该文档逐条对得上。
- `grep` 确认 `log.` / `slog.` 调用里不带 token、session id、公网 URL。

## 回滚

`internal/web/` 是新增目录，删掉即可。
