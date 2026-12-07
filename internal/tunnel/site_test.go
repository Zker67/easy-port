package tunnel

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func Test能提取标题并反转义(t *testing.T) {
	m := titleRe.FindStringSubmatch(`<html><head><title>My &amp; App</title></head>`)
	if m == nil || strings.TrimSpace(htmlUnescaper.Replace(m[1])) != "My & App" {
		t.Fatalf("got %v", m)
	}
}

func Test标题跨行也能提取(t *testing.T) {
	m := titleRe.FindStringSubmatch("<head><title>\n  Dev Server\n</title></head>")
	if m == nil || strings.TrimSpace(m[1]) != "Dev Server" {
		t.Fatalf("got %v", m)
	}
}

func Test能提取声明的图标地址(t *testing.T) {
	if got := declaredIcon(`<link rel="shortcut icon" href="/static/fav.png">`); got != "/static/fav.png" {
		t.Fatalf("got %q", got)
	}
}

func Test相对地址解析为绝对地址(t *testing.T) {
	base := "http://127.0.0.1:3000"
	if resolveURL(base, "/a.png") != base+"/a.png" || resolveURL(base, "a.png") != base+"/a.png" {
		t.Fatal("相对地址解析错误")
	}
	if resolveURL(base, "http://x/a.png") != "http://x/a.png" {
		t.Fatal("绝对地址应原样保留")
	}
}

// 起一个只监听 127.0.0.1 的真实 HTTP 服务，走完整探测路径。
func serveLocal(t *testing.T, h http.Handler) uint16 {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	var port uint16
	for _, c := range p {
		port = port*10 + uint16(c-'0')
	}
	return port
}

func Test探测本机网页能拿到标题与图标(t *testing.T) {
	port := serveLocal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<html><head><title>我的服务</title><link rel="icon" href="/i.png"></head></html>`))
		case "/i.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte{0x89, 'P', 'N', 'G'})
		default:
			http.NotFound(w, r)
		}
	}))
	site := ProbeSite(port)
	if site == nil || site.Title == nil || *site.Title != "我的服务" {
		t.Fatalf("标题错误：%+v", site)
	}
	if site.Icon == nil || !strings.HasPrefix(*site.Icon, "data:image/png;base64,") {
		t.Fatalf("图标错误：%+v", site.Icon)
	}
}

func Test非网页服务探测返回空(t *testing.T) {
	port := serveLocal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	if ProbeSite(port) != nil {
		t.Fatal("非 HTML 应返回 nil")
	}
}

func Test声明的外部图标不会被请求(t *testing.T) {
	hit := false
	port := serveLocal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			hit = true
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>x</title><link rel="icon" href="https://example.invalid/a.png">`))
	}))
	site := ProbeSite(port)
	if site == nil || site.Icon != nil {
		t.Fatalf("外部图标不应被内联：%+v", site)
	}
	if !hit {
		t.Fatal("跳过外部图标后应回退到本机 /favicon.ico")
	}
}
