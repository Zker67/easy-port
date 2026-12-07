package web

// 内嵌 HTTP 服务：路由、鉴权中间件与暴露面收敛。

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"

	"github.com/Zker67/easy-port/internal/tunnel"
)

const (
	// CookieName 是会话 cookie 名。
	CookieName = "easyport_session"
	// cookieMaxAge 是会话有效期（秒），与 SessionTTL 对应。
	cookieMaxAge = int(SessionTTL / 1e9)
	// loginBodyLimit：43 字符的 token 加 JSON 外壳远不到 1 KB。
	loginBodyLimit = 1024
	// csp：全部资源同源，禁止外部加载。
	csp = "default-src 'self'; style-src 'self' 'unsafe-inline'; base-uri 'none'; form-action 'self'"
)

// TunnelView 是 Web 端可见的映射视图。
//
// **刻意不直接序列化 tunnel.Tunnel**：显式转换是一道闸，
// 将来给 Tunnel 加敏感字段时，不会因为忘记收敛而自动外泄。
type TunnelView struct {
	ID        string        `json:"id"`
	Port      uint16        `json:"port"`
	Label     *string       `json:"label"`
	PublicURL *string       `json:"publicUrl"`
	Status    tunnel.Status `json:"status"`
	SiteTitle *string       `json:"siteTitle"`
	Tags      []string      `json:"tags"`
}

// toView 只带标题不带图标：favicon 的 data URI 可能上百 KB，手机端列表不值得为它多传这些字节。
func toView(t tunnel.Tunnel) TunnelView {
	v := TunnelView{ID: t.ID, Port: t.Port, Label: t.Label, PublicURL: t.PublicURL, Status: t.Status, Tags: t.Tags}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	if t.Site != nil {
		v.SiteTitle = t.Site.Title
	}
	return v
}

type handler struct {
	console  *Console
	registry *tunnel.Registry
	assets   fs.FS
}

// NewHandler 构建路由表。
//
// 暴露面刻意收敛（见 02-security）：只读 + 开关**已有**映射。
// 不提供新建、删除、改配置——尤其不能改控制台自身，
// 否则攻破一次即可把 token 改成攻击者的，永久驻留。
// 这些操作的路由根本不存在，访问即 404，不是靠运行时判断拦的。
func NewHandler(c *Console, r *tunnel.Registry, assets fs.FS) http.Handler {
	h := &handler{console: c, registry: r, assets: assets}

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/tunnels", h.listTunnels)
	protected.HandleFunc("POST /api/tunnels/{id}/start", h.startTunnel)
	protected.HandleFunc("POST /api/tunnels/{id}/stop", h.stopTunnel)
	protected.HandleFunc("POST /api/logout", h.logout)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", h.login)
	// /api/ 下除登录外一律先过鉴权，未登录时无论方法与路径都只看到 401
	mux.Handle("/api/", h.requireSession(protected))
	// 静态资源来自内嵌文件，不做文件系统路径拼接（杜绝路径穿越）
	mux.Handle("/", serveAssets(assets))
	return securityHeaders(mux)
}

// securityHeaders 统一的安全响应头。
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// sourceOf 从请求头取来源标识，用于按来源限速。
//
// 经 cloudflared 转发后，socket 地址恒为本机，真实来源在 CF-Connecting-IP。
// **但该头可被伪造**（有人直接访问本机端口时），所以它只用于「按来源锁定」这一层，
// 真正兜底的是 AuthState 里不依赖任何请求头的全局窗口计数。
func sourceOf(r *http.Request) string {
	if v := r.Header.Get("CF-Connecting-IP"); v != "" {
		return v
	}
	return "unknown"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// unauthorized 是统一的拒绝响应。文案固定，不透露任何区分信息。
func unauthorized(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "认证失败"})
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	source := sourceOf(r)
	// 请求体上限：避免有人用超大 body 拖垮服务
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, loginBodyLimit))
	if err != nil {
		unauthorized(w)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(raw, &body) != nil {
		unauthorized(w)
		return
	}

	a := h.console.Auth
	if a.IsRateLimited(source) {
		// 与「token 错误」返回完全相同的响应：区分了等于告诉攻击者
		// 「换个 IP 继续」或「这个前缀对了」
		unauthorized(w)
		return
	}
	a.RecordAttempt()

	hash := h.console.TokenHash()
	if hash == nil || !VerifyToken(body.Token, *hash) {
		a.RecordFailure(source)
		unauthorized(w)
		return
	}
	a.RecordSuccess(source)
	session, err := a.CreateSession()
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	// cookie 属性一个都不能少：
	// HttpOnly 挡 XSS 窃取、Secure 只走 HTTPS、SameSite=Strict 挡 CSRF
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: session, Path: "/", MaxAge: cookieMaxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		h.console.Auth.RevokeSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusOK)
}

// requireSession 鉴权中间件：无有效会话一律 401。
func (h *handler) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || !h.console.Auth.IsValidSession(c.Value) {
			unauthorized(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) listTunnels(w http.ResponseWriter, _ *http.Request) {
	items := []TunnelView{}
	for _, t := range h.registry.List() {
		// 已归档的不给 Web 端：它们在桌面端已被主动收起
		if !t.Archived {
			items = append(items, toView(t))
		}
	}
	writeJSON(w, http.StatusOK, items)
}

// startTunnel 开启**已有**映射。
//
// 只接受已存在条目的 id——Web 端不能凭端口号新建映射（02-security 的暴露面收敛）。
// 走与桌面端相同的 Establish，端口校验等前置条件一并复用。
func (h *handler) startTunnel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	port, label, ok := h.registry.FindPortByID(id)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if _, err := h.registry.Establish(port, label, id); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *handler) stopTunnel(w http.ResponseWriter, r *http.Request) {
	if err := h.registry.Stop(r.PathValue("id")); err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
}
