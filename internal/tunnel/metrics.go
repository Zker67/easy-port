package tunnel

// 读取 cloudflared 的本地指标端口，得到「这条映射被访问了多少次」。
//
// cloudflared 用 --metrics 暴露一个 Prometheus 格式的端点。我们传
// 127.0.0.1:0 让系统分配端口——它默认只在 20241~20245 里挑，最多撑 5 条隧道。
// 实际端口由 cloudflared 打印在 stderr 上，且**端口行在链接行之后**。
//
// **只取计数，不取延迟**：cloudflared_proxy_connect_latency 统计的是
// TCP/WebSocket 代理连接，普通 HTTP 请求不计入，实测恒为 0，因此不采集。

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Metrics 是单条隧道的访问统计。
//
// 这些值是 **cloudflared 进程内累计**，隧道一重连就归零。
// 因此语义是「本次连接以来」，不是「这个端口历史总访问量」。
type Metrics struct {
	TotalRequests      uint64 `json:"totalRequests"`
	RequestErrors      uint64 `json:"requestErrors"`
	ConcurrentRequests uint64 `json:"concurrentRequests"`
	// Connections 是到 Cloudflare 边缘的连接数，0 表示这条隧道此刻其实是断的。
	Connections uint64 `json:"connections"`
}

var metricsPortRe = regexp.MustCompile(`metrics server on 127\.0\.0\.1:(\d{1,5})`)

// ParseMetricsPort 从 cloudflared 的 stderr 里解析出 metrics 端口。
//
// 目标行形如：INF Starting metrics server on 127.0.0.1:55216/metrics
func ParseMetricsPort(line string) (uint16, bool) {
	m := metricsPortRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	p, err := strconv.ParseUint(m[1], 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(p), true
}

// scrape 从 Prometheus 文本里取一个无标签指标的值。
//
// 只认行首完整匹配的名字，名字后必须紧跟空格，否则
// cloudflared_tunnel_total_requests 会被前缀相同或带标签的行干扰。
func scrape(text, name string) uint64 {
	for line := range strings.Lines(text) {
		rest, ok := strings.CutPrefix(line, name)
		if !ok || !strings.HasPrefix(rest, " ") {
			continue
		}
		// 指标是浮点文本（可能是 "3" 也可能是 "3.0"），截断取整
		v, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
		if err != nil {
			continue
		}
		return uint64(v)
	}
	return 0
}

// localClient 只用于请求本机回环：不走系统代理，否则 127.0.0.1 的请求可能被转出去。
var localClient = &http.Client{
	// 本机回环，正常是毫秒级；给足 2 秒避免偶发抖动误判为失败
	Timeout:   2 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

// FetchMetrics 抓一次指标。失败返回 nil——指标是锦上添花，拿不到不该影响隧道本身。
func FetchMetrics(port uint16) *Metrics {
	resp, err := localClient.Get(fmt.Sprintf("http://127.0.0.1:%d/metrics", port))
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	text := string(body)
	return &Metrics{
		TotalRequests:      scrape(text, "cloudflared_tunnel_total_requests"),
		RequestErrors:      scrape(text, "cloudflared_tunnel_request_errors"),
		ConcurrentRequests: scrape(text, "cloudflared_tunnel_concurrent_requests_per_tunnel"),
		Connections:        scrape(text, "cloudflared_tunnel_ha_connections"),
	}
}
