package main

// 绑定给前端的服务。前端通过 MyGo 生成的 src/mygo.ts 调用，
// 封装在 src/lib/tunnel-api.ts 与 src/lib/system.ts，合同见 docs/api.md。
//
// 本层只依赖 tunnel 包的抽象与 Registry（不变量 1），不直接引用 cloudflared 的实现细节。
// 错误统一以 error 返回，文本是已本地化的用户可读文案；前端调用层取出文本再展示。

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo"

	"github.com/Zker67/easy-port/internal/cloudflare"
	"github.com/Zker67/easy-port/internal/secret"
	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
	"github.com/Zker67/easy-port/internal/web"
)

// Tunnels 是隧道相关的操作。
type Tunnels struct{ a *app }

// CheckEngine 检查本机 cloudflared 是否可用（随包内嵌优先，回退 PATH）。
func (t *Tunnels) CheckEngine() tunnel.EngineStatus { return tunnel.Cloudflared{}.CheckEngine() }

// StartupWarning 返回启动时读取配置产生的告警，无告警时为 null。
func (t *Tunnels) StartupWarning() *string {
	if t.a.startupWarning == "" {
		return nil
	}
	w := t.a.startupWarning
	return &w
}

// URLTimeoutSecs 返回建立隧道的最长等待秒数，供前端等待提示引用，避免两处硬编码漂移。
func (t *Tunnels) URLTimeoutSecs() int { return tunnel.URLTimeoutSecs }

// Create 为指定本机端口创建一条公网映射；给定 expireMinutes 时同时设定定时关闭。
//
// 校验通过即返回建立中（starting）的条目，cloudflared 在后台拉起；
// 结果（运行中 / 失败）由列表轮询看到。建立中调 Stop 即取消。
func (t *Tunnels) Create(port uint16, label *string, expireMinutes *uint32) (tunnel.Tunnel, error) {
	return t.a.registry.CreateInBackground(port, label, expireMinutes)
}

// SetExpiry 设定或取消定时关闭；minutes 为 null / 0 表示取消。返回到期时刻。
func (t *Tunnels) SetExpiry(id string, minutes *uint32) (*string, error) {
	return t.a.registry.SetExpiry(id, minutes)
}

// Stop 断开一条映射。
func (t *Tunnels) Stop(id string) error { return t.a.registry.Stop(id) }

// Remove 从列表中移除一条映射记录（同时回收进程）。
func (t *Tunnels) Remove(id string) error { return t.a.registry.Remove(id) }

// SetAutoStart 设置某条映射是否在下次启动时自动重建。
func (t *Tunnels) SetAutoStart(id string, enabled bool) error {
	return t.a.registry.SetAutoStart(id, enabled)
}

// Restore 启动时重建所有标记了自动重连的隧道，逐条回报结果。
func (t *Tunnels) Restore() []tunnel.RestoreOutcome { return t.a.registry.Restore() }

// List 列出全部映射，按创建时间倒序。
func (t *Tunnels) List() []tunnel.Tunnel { return t.a.registry.List() }

// AutoStartFlags 返回各条映射的自动重连开关状态，键为隧道 id。
func (t *Tunnels) AutoStartFlags() map[string]bool { return t.a.registry.AutoStartFlags() }

// SetLabel 设置备注；null 或空串即清除。
func (t *Tunnels) SetLabel(id string, label *string) error { return t.a.registry.SetLabel(id, label) }

// SetTags 覆盖式设置标签；裁空白、去重（大小写不敏感）、超 5 个截断。
func (t *Tunnels) SetTags(id string, tags []string) error { return t.a.registry.SetTags(id, tags) }

// AllTags 返回当前用到的全部标签，按名称排序。
func (t *Tunnels) AllTags() []string { return t.a.registry.AllTags() }

// SetFavorite 收藏 / 取消收藏。
func (t *Tunnels) SetFavorite(id string, favorite bool) error {
	return t.a.registry.SetFavorite(id, favorite)
}

// SetArchived 归档 / 取消归档单条；活跃映射不允许归档。
func (t *Tunnels) SetArchived(id string, archived bool) error {
	return t.a.registry.SetArchived(id, archived)
}

// ArchiveInactive 归档所有已断开 / 失败的条目，返回归档条数。
func (t *Tunnels) ArchiveInactive() int { return t.a.registry.ArchiveInactive() }

// PurgeArchived 彻底删除所有已归档记录，返回删除条数。
// 绑定了自有域名的会先删云端资源，删不掉的留在历史里并返回错误。
func (t *Tunnels) PurgeArchived() (int, error) { return t.a.registry.PurgeArchived() }

// BindDomain 给映射绑定自有域名 sub.<域名>；运行中的会切换到新域名重连。
func (t *Tunnels) BindDomain(id, zoneID, sub string) (tunnel.Tunnel, error) {
	return t.a.registry.BindDomain(id, zoneID, sub)
}

// UnbindDomain 解绑自有域名并删掉 Cloudflare 上对应的隧道与 DNS 记录；运行中的改回随机链接。
func (t *Tunnels) UnbindDomain(id string) (tunnel.Tunnel, error) {
	return t.a.registry.UnbindDomain(id)
}

// Counts 返回活跃数与历史累计数。**不含 Web 控制台**。
func (t *Tunnels) Counts() tunnel.Counts { return t.a.registry.Counts() }

// Metrics 返回各活跃映射的访问统计，键为隧道 id。抓不到的条目缺席而非报错。
func (t *Tunnels) Metrics() map[string]tunnel.Metrics { return t.a.registry.AllMetrics() }

// WebConsole 是 Web 远程控制台的桌面端操作。
//
// **Web 端调不到这些方法**：它走的是内嵌服务的 HTTP 接口，只能开关已有映射。
// 控制台不能改自己的配置——否则攻破一次即可把 token 改成攻击者的，永久驻留。
type WebConsole struct{ a *app }

// Status 返回配置与运行态；token 只回传「是否已设置」。
func (w *WebConsole) Status() web.View { return w.a.console.Console.View() }

// SetPort 改监听端口；运行中不允许改，与已有映射撞端口会被拒。
func (w *WebConsole) SetPort(port uint16) error { return w.a.console.SetPort(port) }

// SetLabel 改备注。
func (w *WebConsole) SetLabel(label *string) { w.a.console.SetLabel(label) }

// RegenerateToken 生成新 token，**明文只在此刻返回一次**；同时作废所有会话。
func (w *WebConsole) RegenerateToken() (string, error) { return w.a.console.RegenerateToken() }

// SetAutoStart 设置开机是否自动开启。**默认关闭**。
func (w *WebConsole) SetAutoStart(enabled bool) { w.a.console.SetAutoStart(enabled) }

// Start 起 HTTP 服务并建立隧道。
func (w *WebConsole) Start() (web.View, error) { return w.a.console.Start() }

// Restore 启动时按 autoStart 决定是否自动开启，返回是否真的开了。
func (w *WebConsole) Restore() bool { return w.a.console.Restore() }

// Stop 停服 + 杀隧道 + 作废会话。
func (w *WebConsole) Stop() { w.a.console.Stop() }

// Cloudflare 是自有域名功能的账号配置。与 WebConsole 一样**只在桌面端可用**。
type Cloudflare struct{ a *app }

// CloudflareStatus 是账号配置的状态。Token 本身永不回传。
type CloudflareStatus struct {
	Configured bool `json:"configured"`
	// Bound 是绑定了自有域名的映射数；大于 0 时不允许移除 Token。
	Bound int `json:"bound"`
	// Permissions 是 Token 需要的权限，界面说明直接引用，避免两处文案漂移。
	Permissions string `json:"permissions"`
}

// Status 返回是否已配置 Token 等信息。
func (c *Cloudflare) Status() CloudflareStatus {
	return CloudflareStatus{
		Configured:  c.a.domains.Configured(),
		Bound:       c.a.registry.BoundCount(),
		Permissions: cloudflare.PermissionsHint,
	}
}

// SetToken 校验并保存 API Token（DPAPI 加密落盘），返回账号下的域名。
//
// 已有绑定时，新 Token 必须仍能看到那些域名——否则那些云端资源就再也删不掉了。
func (c *Cloudflare) SetToken(token string) ([]tunnel.Zone, error) {
	token = strings.TrimSpace(token)
	zones, err := c.a.domains.Verify(token)
	if err != nil {
		return nil, err
	}
	for _, id := range c.a.registry.BoundZoneIDs() {
		if !slices.ContainsFunc(zones, func(z tunnel.Zone) bool { return z.ID == id }) {
			return nil, errors.New("新 Token 看不到已绑定映射所在的域名。请换一个包含这些域名的 Token，或先解绑")
		}
	}
	enc, err := secret.Protect(token)
	if err != nil {
		return nil, fmt.Errorf("无法安全保存 Token：%v", err)
	}
	c.a.registry.SetCloudflareSnapshot(store.Cloudflare{TokenEnc: &enc})
	c.a.domains.Use(token)
	return zones, nil
}

// ClearToken 移除 Token。仍有绑定时拒绝：没了凭据，云端那些隧道和 DNS 记录就删不掉了。
func (c *Cloudflare) ClearToken() error {
	if n := c.a.registry.BoundCount(); n > 0 {
		return fmt.Errorf("还有 %d 条映射绑定了自有域名，先解绑再移除 Token", n)
	}
	c.a.registry.SetCloudflareSnapshot(store.Cloudflare{})
	c.a.domains.Clear()
	return nil
}

// Zones 列出账号下的域名。
func (c *Cloudflare) Zones() ([]tunnel.Zone, error) { return c.a.domains.Zones() }

// Records 列出域名下占用主机名的 A / AAAA / CNAME 记录（含 Easy Port 建的，由前端区分）。只读。
func (c *Cloudflare) Records(zoneID string) ([]cloudflare.Record, error) {
	return c.a.domains.Records(zoneID)
}

// System 是原本由 Tauri 插件提供的系统能力。
type System struct{ a *app }

// Version 返回应用版本号。
func (System) Version() string { return mygo.App.Version() }

// OpenAtLogin 报告是否已设置开机自启。
func (System) OpenAtLogin() bool { return mygo.App.OpenAtLogin() }

// SetOpenAtLogin 开启或关闭开机自启（Windows 为当前用户的 Run 项）。
//
// 开发版（mygo dev）的程序是临时构建，不允许写进 Run 项。
// 注意与映射的「下次启动时自动映射」是两件事，两者叠加才是开机即映射。
func (System) SetOpenAtLogin(on bool) error {
	if mygo.IsDev() {
		return errors.New("开发版本不能设置开机自启")
	}
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		return errors.New("设置开机自启失败：" + err.Error())
	}
	return nil
}

// Theme 返回外观：system / light / dark，未设置过时为 system。
func (s System) Theme() string { return normalizeTheme(s.a.registry.Prefs().Theme) }

// SetTheme 切换外观并落盘。页面经 prefers-color-scheme 跟随，系统窗口按钮也一起变。
func (s System) SetTheme(theme string) error {
	if normalizeTheme(theme) != theme {
		return errors.New("未知的外观：" + theme)
	}
	mygo.Theme.SetSource(mygo.ThemeSource(theme))
	s.a.registry.UpdatePrefs(func(p *store.Prefs) { p.Theme = theme })
	return nil
}

// CloseAction 返回关闭主窗口时的行为：tray / quit，未设置过时为 quit。
func (s System) CloseAction() string { return normalizeCloseAction(s.a.registry.Prefs().CloseAction) }

// SetCloseAction 设置关闭主窗口时是缩到托盘还是退出，并落盘。下次关窗即生效。
func (s System) SetCloseAction(action string) error {
	if normalizeCloseAction(action) != action {
		return errors.New("未知的关闭行为：" + action)
	}
	s.a.registry.UpdatePrefs(func(p *store.Prefs) { p.CloseAction = action })
	return nil
}

// normalizeTheme 把落盘值收敛到三种外观之一，认不出的一律按跟随系统处理。
func normalizeTheme(theme string) string {
	switch theme {
	case string(mygo.ThemeLight), string(mygo.ThemeDark):
		return theme
	default:
		return string(mygo.ThemeSystem)
	}
}

// OpenExternal 用默认浏览器打开链接。只放行 http / https——外部输入在边界处校验。
func (System) OpenExternal(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("只能打开 http / https 链接")
	}
	return mygo.Shell.OpenExternal(u.String())
}

// CopyText 把文本写入剪贴板。
func (System) CopyText(text string) { mygo.Clipboard.WriteText(text) }
