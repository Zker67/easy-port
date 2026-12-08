# internal/cloudflare

自有域名绑定的云端部分：用 Cloudflare API v4 管理**远程管理的 Named Tunnel**、它的转发规则，以及指向它的 DNS CNAME 记录。
`Service` 实现 `tunnel.Domains`，注册表只通过这个接口调用（项目不变量 1、13）。只用标准库 `net/http`，不引入官方 SDK。

## 文件

| 文件 | 内容 |
|---|---|
| `client.go` | API 客户端：域名、隧道、转发规则、运行 Token、DNS 记录；错误转成用户能看懂的中文 |
| `service.go` | `Service`：Token 校验（`Verify`）、绑定（`Bind`，失败回滚）、解绑（`Unbind`）、取运行 Token（`RunToken`） |
| `fakeapi_test.go` | 有状态的假 Cloudflare API（`httptest`），可注入故障 |
| `service_test.go` | 集成测试：真实 Registry + 真实落盘 + 真实子进程，对接假 API |
| `e2e_test.go` | 真实账号端到端测试，同时校验假 API 与官方接口没有漂移；默认跳过 |

## 绑定流程

1. 规范化子域名前缀：小写、只能一段（`demo`，不能 `a.b`——免费证书只覆盖一级子域名）。
2. 域名必须已生效（`status == active`）。
3. 主机名上已有**任何**记录就拒绝，不覆盖用户已在用的服务。
4. 建隧道（`config_src: cloudflare`）→ 写转发规则 `hostname → http://localhost:<端口>`，兜底 `http_status:404` → 建代理 CNAME 指向 `<隧道 ID>.cfargotunnel.com`。任一步失败删掉刚建的隧道。

## 解绑流程

只在记录仍是指向本隧道的 CNAME 时删 DNS 记录；然后清理连接、删隧道（边缘上连接没断干净会被拒，重试几次）。已不存在的资源视为删除成功。

## Token 权限

Account · Cloudflare Tunnel · Edit；Zone · DNS · Edit；Zone · Zone · Read。界面文案引用 `PermissionsHint`。

## 测试

```bash
go test ./internal/cloudflare/

# 真实账号（会临时建 ep-e2e-xxxxxx.<域名>，结束时删除）
EASY_PORT_CF_E2E=1 EASY_PORT_CF_TOKEN=<token> EASY_PORT_CF_ZONE=example.com \
  go test ./internal/cloudflare/ -run E2E -v -timeout 5m
```
