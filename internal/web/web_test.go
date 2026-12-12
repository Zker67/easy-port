package web

// Web 控制台测试：真的起一个 HTTP 服务，用真实请求验证鉴权。
//
// 这些是 02-security 里安全措施的回归测试。**删改任何一条前先看那份文档**：
// 它们不是「覆盖率」，而是「这个功能凭什么敢挂到公网上」的证据。

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

type noEngine struct{}

func (noEngine) Spawn(context.Context, uint16) (*tunnel.Spawned, error) {
	return nil, &tunnel.Error{Kind: tunnel.ErrEngineMissing}
}
func (noEngine) SpawnNamed(context.Context, string, string) (*tunnel.Spawned, error) {
	return nil, &tunnel.Error{Kind: tunnel.ErrEngineMissing}
}
func (noEngine) CheckEngine() tunnel.EngineStatus { return tunnel.EngineStatus{} }

var testAssets = fstest.MapFS{
	"index.html":    {Data: []byte("<!doctype html><title>console</title>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

type testServer struct {
	base    string
	token   string
	console *Console
	srv     *http.Server
	port    string
}

// startServer 起一个监听随机端口的控制台。
func startServer(t *testing.T) *testServer {
	t.Helper()
	reg, _ := tunnel.NewRegistry(store.New(""), noEngine{})
	c := NewConsole(store.WebConsole{})
	token, _ := GenerateSecret()
	hash, _ := HashToken(token)
	c.SetTokenHash(hash)

	// 端口 0 让系统分配空闲端口，直接把 listener 交给服务，不走「探测再重来」
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := ServeOn(ln, NewHandler(c, reg, testAssets))
	t.Cleanup(func() { srv.Close() })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return &testServer{base: "http://127.0.0.1:" + port, token: token, console: c, srv: srv, port: port}
}

// client 不自动跟随重定向，也不自动存 cookie：cookie 由测试显式控制。
var client = &http.Client{
	Timeout:       10 * time.Second,
	Transport:     &http.Transport{Proxy: nil},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func do(t *testing.T, method, url, body string, header map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func login(t *testing.T, base, token string, header map[string]string) *http.Response {
	b, _ := json.Marshal(map[string]string{"token": token})
	return do(t, "POST", base+"/api/login", string(b), header)
}

func readBody(r *http.Response) string {
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func sessionCookie(t *testing.T, r *http.Response) string {
	t.Helper()
	for _, c := range r.Cookies() {
		if c.Name == CookieName {
			return CookieName + "=" + c.Value
		}
	}
	t.Fatal("登录响应里没有会话 cookie")
	return ""
}

func Test未登录访问受保护接口一律401(t *testing.T) {
	s := startServer(t)
	for _, path := range []string{"/api/tunnels", "/api/logout", "/api/whatever"} {
		if r := do(t, "GET", s.base+path, "", nil); r.StatusCode != 401 {
			t.Fatalf("%s 应为 401，实际 %d", path, r.StatusCode)
		}
	}
	if r := do(t, "POST", s.base+"/api/tunnels/x/start", "", nil); r.StatusCode != 401 {
		t.Fatalf("开启映射未登录应为 401，实际 %d", r.StatusCode)
	}
}

func Test正确token能登录且cookie属性齐全(t *testing.T) {
	s := startServer(t)
	r := login(t, s.base, s.token, nil)
	if r.StatusCode != 200 {
		t.Fatalf("登录失败：%d", r.StatusCode)
	}
	raw := r.Header.Get("Set-Cookie")
	for _, attr := range []string{"HttpOnly", "Secure", "SameSite=Strict", "Path=/", "Max-Age=43200"} {
		if !strings.Contains(raw, attr) {
			t.Fatalf("cookie 缺 %s：%s", attr, raw)
		}
	}
	list := do(t, "GET", s.base+"/api/tunnels", "", map[string]string{"Cookie": sessionCookie(t, r)})
	if list.StatusCode != 200 || strings.TrimSpace(readBody(list)) != "[]" {
		t.Fatal("登录后应能列出映射")
	}
}

func Test错误token被拒且响应与限速不可区分(t *testing.T) {
	s := startServer(t)
	h := map[string]string{"CF-Connecting-IP": "1.2.3.4"}
	first := login(t, s.base, "wrong", h)
	firstBody := readBody(first)
	for range maxFailuresPerSource {
		login(t, s.base, "wrong", h)
	}
	// 此时已被锁定：响应必须与「token 错误」完全一致
	limited := login(t, s.base, "wrong", h)
	if first.StatusCode != 401 || limited.StatusCode != 401 || readBody(limited) != firstBody {
		t.Fatalf("响应可区分：%d %q / %d", first.StatusCode, firstBody, limited.StatusCode)
	}
	if !strings.Contains(firstBody, "认证失败") {
		t.Fatalf("失败文案应固定：%s", firstBody)
	}
	// 失败响应里不回显提交的 token
	if strings.Contains(firstBody, "wrong") {
		t.Fatal("错误响应不得回显 token")
	}
}

func Test限速期间即使token正确也不放行(t *testing.T) {
	s := startServer(t)
	h := map[string]string{"CF-Connecting-IP": "9.9.9.9"}
	for range maxFailuresPerSource {
		login(t, s.base, "wrong", h)
	}
	if r := login(t, s.base, s.token, h); r.StatusCode != 401 {
		t.Fatalf("锁定期间正确 token 也应被拒，实际 %d", r.StatusCode)
	}
}

func Test重新生成token后旧会话立即失效(t *testing.T) {
	s := startServer(t)
	cookie := sessionCookie(t, login(t, s.base, s.token, nil))
	if r := do(t, "GET", s.base+"/api/tunnels", "", map[string]string{"Cookie": cookie}); r.StatusCode != 200 {
		t.Fatal("前提：登录后可访问")
	}
	newToken, _ := GenerateSecret()
	hash, _ := HashToken(newToken)
	s.console.SetTokenHash(hash)
	if r := do(t, "GET", s.base+"/api/tunnels", "", map[string]string{"Cookie": cookie}); r.StatusCode != 401 {
		t.Fatal("换 token 后旧设备必须被踢下线，否则换 token 没有意义")
	}
}

func Test退出登录后会话失效(t *testing.T) {
	s := startServer(t)
	cookie := sessionCookie(t, login(t, s.base, s.token, nil))
	do(t, "POST", s.base+"/api/logout", "", map[string]string{"Cookie": cookie})
	if r := do(t, "GET", s.base+"/api/tunnels", "", map[string]string{"Cookie": cookie}); r.StatusCode != 401 {
		t.Fatal("退出后会话应失效")
	}
}

func Test不允许的操作路由不存在(t *testing.T) {
	s := startServer(t)
	cookie := map[string]string{"Cookie": sessionCookie(t, login(t, s.base, s.token, nil))}
	// 新建、删除、改控制台配置：这些路由根本不存在
	for _, p := range []string{"/api/tunnels/create", "/api/tunnels/x/remove", "/api/console/token", "/api/console/port"} {
		if r := do(t, "POST", s.base+p, "{}", cookie); r.StatusCode != 404 {
			t.Fatalf("%s 应为 404，实际 %d", p, r.StatusCode)
		}
	}
	// 开启不存在的映射：只能操作已有条目
	if r := do(t, "POST", s.base+"/api/tunnels/no-such-id/start", "", cookie); r.StatusCode != 404 {
		t.Fatalf("开启不存在的映射应为 404，实际 %d", r.StatusCode)
	}
}

func Test安全响应头齐全(t *testing.T) {
	s := startServer(t)
	r := do(t, "GET", s.base+"/", "", nil)
	h := r.Header
	if h.Get("Content-Security-Policy") == "" {
		t.Fatal("缺 CSP")
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("安全头不全：%v", h)
	}
}

func Test关闭后端口立即释放(t *testing.T) {
	s := startServer(t)
	do(t, "GET", s.base+"/", "", nil)
	s.srv.Close()
	time.Sleep(100 * time.Millisecond)
	// 同一端口应能重新 bind——否则说明监听没释放，用户改端口再开会莫名失败
	ln, err := net.Listen("tcp", "127.0.0.1:"+s.port)
	if err != nil {
		t.Fatalf("关闭后端口未释放：%v", err)
	}
	ln.Close()
}

func Test超大登录请求体被拒绝(t *testing.T) {
	s := startServer(t)
	// 远超 1 KB 上限：不该被完整读进内存
	if r := login(t, s.base, strings.Repeat("x", 64*1024), nil); r.StatusCode != 401 {
		t.Fatalf("超限请求应被拒绝，实际 %d", r.StatusCode)
	}
}

func Test静态资源单页回退且MIME正确(t *testing.T) {
	s := startServer(t)
	if r := do(t, "GET", s.base+"/assets/app.js", "", nil); r.Header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("MIME 错误：%s", r.Header.Get("Content-Type"))
	}
	r := do(t, "GET", s.base+"/some/spa/route", "", nil)
	if r.StatusCode != 200 || !strings.Contains(readBody(r), "console") {
		t.Fatal("未命中的路径应回退到 index.html")
	}
}

func Test按扩展名给出正确的MIME(t *testing.T) {
	cases := map[string]string{
		"index.html": "text/html; charset=utf-8", "assets/app.js": "text/javascript; charset=utf-8",
		"assets/app.css": "text/css; charset=utf-8",
		// 未知扩展名不猜测，交给 nosniff 兜底
		"weird.xyz": "application/octet-stream", "noext": "application/octet-stream",
	}
	for p, want := range cases {
		if got := ContentType(p); got != want {
			t.Fatalf("%s: got %s", p, got)
		}
	}
}

func Test路径穿越取不到任何东西(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret"), 0o644)
	sub := filepath.Join(dir, "dist")
	os.Mkdir(sub, 0o755)
	assets := os.DirFS(sub)
	for _, p := range []string{"../secret.txt", "../../../etc/passwd", "/etc/passwd", "..\\secret.txt"} {
		if _, ok := readAsset(assets, p); ok {
			t.Fatalf("路径穿越命中：%s", p)
		}
	}
}

func Test打包进来的资源里有入口页(t *testing.T) {
	// 读真实的 dist-web/：main 包就是把它原样编进程序
	if _, ok := readAsset(os.DirFS(filepath.Join("..", "..", "dist-web")), "index.html"); !ok {
		t.Fatal("dist-web 未构建或缺少 index.html：先跑 bun run build:console")
	}
}

// ---- 控制台状态（对应原 console.rs 单元测试） ----

func Test视图不泄漏token哈希(t *testing.T) {
	c := NewConsole(store.WebConsole{})
	c.SetTokenHash("$argon2id$v=19$fake")
	v := c.View()
	if !v.HasToken {
		t.Fatal("应告知已设置")
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "argon2") || strings.Contains(string(b), "tokenHash") {
		t.Fatalf("视图不得携带哈希：%s", b)
	}
}

func Test运行中不允许改端口(t *testing.T) {
	c := NewConsole(store.WebConsole{})
	if err := c.SetPort(18000); err != nil || c.Port() != 18000 {
		t.Fatal("停止时应可改端口")
	}
	c.setStatus(Status{Kind: StatusRunning})
	if c.SetPort(19000) == nil || c.Port() != 18000 {
		t.Fatal("运行中改端口应被拒绝")
	}
}

func Test重设token会作废所有会话(t *testing.T) {
	c := NewConsole(store.WebConsole{})
	id, _ := c.Auth.CreateSession()
	c.SetTokenHash("$argon2id$new")
	if c.Auth.IsValidSession(id) {
		t.Fatal("换 token 后旧会话必须失效")
	}
}

func Test离开运行态会清掉公网链接(t *testing.T) {
	c := NewConsole(store.WebConsole{})
	u := "https://example.trycloudflare.com"
	c.mu.Lock()
	c.publicURL, c.status = &u, Status{Kind: StatusRunning}
	c.mu.Unlock()
	c.setStatus(Status{Kind: StatusStopped})
	if c.View().PublicURL != nil {
		t.Fatal("停止后不该留下打不开的死链")
	}
}

func Test落盘快照不含运行态且默认不自启(t *testing.T) {
	c := NewConsole(store.WebConsole{})
	c.SetTokenHash("$argon2id$v=19$x")
	u := "https://example.trycloudflare.com"
	c.mu.Lock()
	c.publicURL, c.status = &u, Status{Kind: StatusRunning}
	c.mu.Unlock()
	snap := c.Snapshot()
	if snap.AutoStart || snap.TokenHash == nil || *snap.Port != DefaultPort {
		t.Fatalf("快照错误：%+v", snap)
	}
	b, _ := json.Marshal(snap)
	if strings.Contains(string(b), "trycloudflare") {
		t.Fatalf("链接不得落盘：%s", b)
	}
}

func TestWeb视图不含站点图标(t *testing.T) {
	title, icon := "标题", "data:image/png;base64,AAAA"
	v := toView(tunnel.Tunnel{ID: "x", Port: 3000, Status: tunnel.Stopped, Site: &tunnel.SiteInfo{Title: &title, Icon: &icon}})
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), "标题") || strings.Contains(string(b), "base64") {
		t.Fatalf("不该把图标传给 Web 端：%s", b)
	}
}

func Test没有token时拒绝开启控制台(t *testing.T) {
	reg, _ := tunnel.NewRegistry(store.New(""), noEngine{})
	s := NewService(reg, noEngine{}, testAssets)
	if _, err := s.Start(); err == nil {
		t.Fatal("没有 token 不应能开启")
	}
}

func Test隧道建立失败时服务被停掉且端口释放(t *testing.T) {
	reg, _ := tunnel.NewRegistry(store.New(""), noEngine{})
	s := NewService(reg, noEngine{}, testAssets)
	s.RegenerateToken()
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	_, p, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	var port uint16
	for _, ch := range p {
		port = port*10 + uint16(ch-'0')
	}
	s.SetPort(port)

	if _, err := s.Start(); err == nil {
		t.Fatal("引擎不可用时开启应失败")
	}
	if v := s.Console.View(); v.Status.Kind != StatusFailed || v.PublicURL != nil {
		t.Fatalf("应为失败态：%+v", v)
	}
	// 不能留下「监听着但外部访问不到」的半死服务
	ln2, err := net.Listen("tcp", "127.0.0.1:"+p)
	if err != nil {
		t.Fatalf("失败后端口未释放：%v", err)
	}
	ln2.Close()
}

func Test端口与映射冲突时拒绝修改(t *testing.T) {
	dir := t.TempDir()
	store.InDir(dir).Save(store.State{Version: store.Version, Tunnels: []store.Tunnel{{Port: 3000}}})
	reg, _ := tunnel.NewRegistry(store.InDir(dir), noEngine{})
	s := NewService(reg, noEngine{}, testAssets)
	if s.SetPort(3000) == nil {
		t.Fatal("与已有映射撞端口应被拒")
	}
	if s.SetPort(0) == nil {
		t.Fatal("端口 0 应被拒")
	}
	// 配置落盘与隧道段共存
	s.SetPort(18888)
	s.RegenerateToken()
	st, _ := store.InDir(dir).Load()
	if st.Web.Port == nil || *st.Web.Port != 18888 || st.Web.TokenHash == nil || len(st.Tunnels) != 1 {
		t.Fatalf("落盘错误：%+v", st)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, store.FileName))
	if strings.Count(string(raw), "argon2id") != 1 {
		t.Fatal("只应存一份哈希")
	}
}
