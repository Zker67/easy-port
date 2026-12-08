# 自有域名绑定（Cloudflare Named Tunnel）

> 状态：`[partial]`：已实现，待用户用真实 Token 验收
>
> 来源：用户 2026-12-07 要求「easy-port 增加自我域名绑定能力：有自己在 Cloudflare 的域名时，不用随机链接，自选域名」；
> 经比较「浏览器登录授权」与「API Token」两种接入后选定 **API Token**（要域名列表、换子域名不重新授权、解绑能清干净）。

## 目标

- 「域名」页填一次 Cloudflare API Token，之后列出账号下所有域名；每个域名下分开显示 Easy Port 的绑定（可绑 / 解绑）与已占用子域名的其他记录（只读）。
- 任意映射可「绑定域名」：选域名 + 填一段子域名前缀，链接变成 `https://<前缀>.<域名>`，重启后不变。
- 解绑或删除映射时，把 Easy Port 在 Cloudflare 上建的隧道与 DNS 记录一并删掉。
- 随机链接（Quick Tunnel）仍是默认，免注册的主路径不变。

## 设计

| 项 | 决定 |
|---|---|
| 隧道形态 | 每条绑定一条**远程管理**的 Named Tunnel（`config_src=cloudflare`），一条映射一个 cloudflared 进程，沿用现有进程模型 |
| 运行方式 | `cloudflared tunnel --no-autoupdate --metrics 127.0.0.1:0 run`，运行 Token 经环境变量 `TUNNEL_TOKEN` 传入，不出现在命令行 |
| 就绪判定 | stderr 出现 `Registered tunnel connection`；链接为 `https://<hostname>` |
| 运行 Token | 每次建立时用 API 现取（`GET …/cfd_tunnel/{id}/token`），不落盘 |
| API Token | Windows DPAPI（当前用户）加密后存 `state.json` 的 `cloudflare.tokenEnc`；明文只在内存；界面不回显 |
| 绑定信息 | `state.json` 每条映射的 `domain`：hostname / zoneId / accountId / tunnelId / dnsRecordId，**持久化**（用户确认） |
| 子域名 | 只允许一段（`demo`，不允许 `a.b`）：免费的 Universal SSL 只覆盖一级子域名 |
| 防覆盖 | 绑定前查该主机名是否已有任何 DNS 记录，有就拒绝；解绑时只删记录 ID 对得上、且仍指向本隧道的那条 |
| 回滚 | 建隧道 → 写转发规则 → 建 CNAME，任一步失败删掉已建的隧道 |
| 移除 Token | 仍有绑定时拒绝，避免留下删不掉的云端资源 |
| Web 控制台 | 只能开关已有映射（含已绑定的），不能绑定 / 解绑，不能改 Token（不变量 11） |

Token 需要的权限：Account · Cloudflare Tunnel · Edit；Zone · DNS · Edit；Zone · Zone · Read。

## 实现清单

| 位置 | 内容 |
|---|---|
| `internal/secret/` | DPAPI 加解密（非 Windows 明确报不支持） |
| `internal/cloudflare/` | API 客户端 + `Service`（实现 `tunnel.Domains`） |
| `internal/store` | `Tunnel.Domain`、`State.Cloudflare` |
| `internal/tunnel` | `Provider.SpawnNamed`、`Domains` 接口、注册表 `BindDomain` / `UnbindDomain`、删除时清云端 |
| `app.go` | `Cloudflare` 绑定（状态 / 保存 Token / 移除 Token / 域名列表），`Tunnels.BindDomain` / `UnbindDomain` |
| 前端 | 侧栏「域名」页（2026-12-07 用户要求从设置页独立出来）、卡片上的绑定 / 解绑、自有域名卡片文案（链接不变） |

## 验收标准

1. `go test ./...`、`bun run typecheck`、`bun run lint` 通过。
2. 用假 Cloudflare API（`httptest`）跑通：保存 Token → 列域名 → 绑定 → 冲突拒绝 → 解绑清记录 → 删除映射清记录 → 失败回滚。
3. 真实环境（需用户提供 Token，`EASY_PORT_CF_E2E=1`）：绑定后公网可访问，解绑后 Cloudflare 上不留隧道与 DNS 记录。

## 回滚说明

功能是增量的：不填 Token 就不会走任何新路径。旧 `state.json` 缺 `domain` / `cloudflare` 字段时按零值读取，不需迁移。
