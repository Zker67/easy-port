package tunnel

// 真实公网端到端测试（对应原 tests/tunnel_e2e.rs 与 tests/metrics_e2e.rs）。
//
// 需要外网与本机 cloudflared，单次约 20~60 秒，因此默认不跑：
//
//	EASY_PORT_E2E=1 go test ./internal/tunnel/ -run E2E -v
//
// 条件不满足（没装 cloudflared、无外网、隧道迟迟未在边缘生效）时跳过而非失败，
// 否则网络一抖就误报。

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// publicClient 绕开系统 DNS 缓存直接问 1.1.1.1：新分配的 trycloudflare 域名
// 生效前被查一次，Windows 会把「不存在」缓存几分钟，后续重试全部白费。
var publicClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{Resolver: &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, "1.1.1.1:53")
			},
		}}).DialContext,
	},
}

func get(url string) (string, bool) {
	resp, err := publicClient.Get(url)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return string(b), resp.StatusCode == 200
}

func TestE2E隧道公网可达且计数与请求一致(t *testing.T) {
	if os.Getenv("EASY_PORT_E2E") == "" {
		t.Skip("需外网：设 EASY_PORT_E2E=1 运行")
	}
	SetSidecar("")
	engine := Cloudflared{}.CheckEngine()
	if !engine.Available {
		t.Skip("本机未安装 cloudflared")
	}
	t.Logf("cloudflared 版本 %v", *engine.Version)

	const body = "easy-port-e2e-ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	}))
	defer srv.Close()
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	var port uint16
	for _, c := range p {
		port = port*10 + uint16(c-'0')
	}

	sp, err := Cloudflared{}.Spawn(context.Background(), port)
	if err != nil {
		t.Skipf("建立隧道失败（可能无外网）：%v", err)
	}
	defer func() { sp.Cmd.Process.Kill(); sp.Cmd.Wait() }()

	// 不变量 6：日志里不打印链接本身
	if !strings.HasPrefix(sp.PublicURL, "https://") || !strings.HasSuffix(sp.PublicURL, ".trycloudflare.com") {
		t.Fatal("链接格式不符合预期")
	}
	if sp.MetricsPort == 0 {
		t.Fatal("必须解析出 metrics 端口")
	}

	// 边缘生效需要时间：轮询直到内容匹配
	reached := false
	for attempt := 1; attempt <= 15; attempt++ {
		if text, ok := get(sp.PublicURL); ok && strings.Contains(text, body) {
			t.Logf("第 %d 次尝试：公网可达，内容匹配", attempt)
			reached = true
			break
		}
		time.Sleep(3 * time.Second)
	}
	if !reached {
		t.Skip("隧道 45 秒内未在边缘生效，无法验证")
	}

	base := FetchMetrics(sp.MetricsPort)
	if base == nil {
		t.Fatal("应能抓到指标")
	}
	sent := uint64(0)
	for range 3 {
		if _, ok := get(sp.PublicURL); ok {
			sent++
		}
	}
	if sent == 0 {
		t.Fatal("预热已通过但正式请求全失败，说明隧道中途断了")
	}
	time.Sleep(2 * time.Second)
	after := FetchMetrics(sp.MetricsPort)
	if after == nil || after.TotalRequests < base.TotalRequests+sent {
		t.Fatalf("计数没跟上：基线 %d + 发出 %d，实际 %+v", base.TotalRequests, sent, after)
	}
	if after.Connections == 0 {
		t.Fatal("应至少有一条到边缘的连接")
	}

	// 断开后进程必须被回收（不变量 5）
	sp.Cmd.Process.Kill()
	done := make(chan struct{})
	go func() { sp.Cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("kill 后进程未退出")
	}
}

// Vite 这类只监听 [::1] 的服务：预检放行之后，cloudflared 的 --url http://localhost:<port>
// 也必须真的连得上它，否则拿到的链接一打开就是 502。
func TestE2E只监听IPv6回环的服务经隧道可达(t *testing.T) {
	if os.Getenv("EASY_PORT_E2E") == "" {
		t.Skip("需外网：设 EASY_PORT_E2E=1 运行")
	}
	SetSidecar("")
	if !(Cloudflared{}).CheckEngine().Available {
		t.Skip("本机未安装 cloudflared")
	}
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("本机没有 IPv6 回环：%v", err)
	}
	const body = "easy-port-e2e-ipv6-ok"
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)
	if loopbackHost(port) != "::1" {
		t.Fatal("前提不成立：服务应只在 ::1 上")
	}

	sp, err := Cloudflared{}.Spawn(context.Background(), port)
	if err != nil {
		t.Skipf("建立隧道失败（可能无外网）：%v", err)
	}
	defer func() { sp.Cmd.Process.Kill(); sp.Cmd.Wait() }()

	for attempt := 1; attempt <= 15; attempt++ {
		if text, ok := get(sp.PublicURL); ok && strings.Contains(text, body) {
			t.Logf("第 %d 次尝试：经隧道读到了只监听 ::1 的服务", attempt)
			return
		}
		time.Sleep(3 * time.Second)
	}
	t.Skip("隧道 45 秒内未在边缘生效，无法验证")
}
