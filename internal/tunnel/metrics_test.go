package tunnel

import "testing"

func Test能从日志行解析出metrics端口(t *testing.T) {
	p, ok := ParseMetricsPort("2026-09-11T06:46:26Z INF Starting metrics server on 127.0.0.1:55216/metrics")
	if !ok || p != 55216 {
		t.Fatalf("got %d %v", p, ok)
	}
}

func Test无关日志行不会误判为端口(t *testing.T) {
	// 这一行也含 "metrics" 字样，但不是启动行，不能匹配
	if _, ok := ParseMetricsPort("INF Settings: map[metrics:127.0.0.1:0 url:http://localhost:3080]"); ok {
		t.Fatal("误判")
	}
	if _, ok := ParseMetricsPort("INF Registered tunnel connection"); ok {
		t.Fatal("误判")
	}
}

func Test按整行名字取值不被同前缀指标干扰(t *testing.T) {
	// 真实端点里确实同时存在这两个名字，前缀完全相同
	text := "cloudflared_tunnel_total_requests 3\ncloudflared_tunnel_request_errors 0\n"
	if scrape(text, "cloudflared_tunnel_total_requests") != 3 || scrape(text, "cloudflared_tunnel_request_errors") != 0 {
		t.Fatal("取值错误")
	}
}

func Test带标签的指标不参与无标签取值(t *testing.T) {
	text := "cloudflared_tunnel_response_by_code{status_code=\"200\"} 7\ncloudflared_tunnel_total_requests 3\n"
	if got := scrape(text, "cloudflared_tunnel_total_requests"); got != 3 {
		t.Fatalf("got %d", got)
	}
}

func Test缺失的指标按零处理(t *testing.T) {
	if scrape("", "cloudflared_tunnel_total_requests") != 0 {
		t.Fatal("应为 0")
	}
}

func Test浮点写法能取整(t *testing.T) {
	if scrape("cloudflared_tunnel_ha_connections 1.0", "cloudflared_tunnel_ha_connections") != 1 {
		t.Fatal("应为 1")
	}
}
