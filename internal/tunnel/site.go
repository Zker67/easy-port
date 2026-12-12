package tunnel

// 探测被映射的本机服务的站点信息（网页标题与 favicon）。
//
// 只访问本机回环（127.0.0.1 或 [::1]）上的 <port>，不碰公网链接（不变量 9）——公网请求会绕一圈 Cloudflare，
// 既慢又会在边缘留下访问记录。跳转与图标地址同样只允许本机回环。
//
// 拿不到就返回 nil：映射的目标未必是网页（可能是 API、WebSocket、静态文件服务），
// 探测失败是常态，不是错误，不应打扰用户。

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// dialTimeout 是探测端口是否有服务的连接超时。本机连接要么立刻成功，要么就是没有服务。
const dialTimeout = 300 * time.Millisecond

// loopbackHosts 是探测顺序：同时有服务时优先 IPv4。
var loopbackHosts = [...]string{"127.0.0.1", "::1"}

// loopbackHost 返回本机端口在哪个回环地址上有服务，都连不上时返回空串。
//
// 两个地址都要试：Node 程序 listen("localhost") 在 Windows 上只绑 ::1（Vite 默认配置就是这样），
// 只连 127.0.0.1 会把它误判成「没有服务」。两个地址并发连，最多等一个 dialTimeout。
// 这只决定预检与站点探测连哪里；cloudflared 的转发目标仍是 localhost，它自己会两个地址都试。
func loopbackHost(port uint16) string {
	var ok [len(loopbackHosts)]bool
	var wg sync.WaitGroup
	for i, host := range loopbackHosts {
		wg.Go(func() {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))), dialTimeout)
			if err == nil {
				c.Close()
				ok[i] = true
			}
		})
	}
	wg.Wait()
	for i, host := range loopbackHosts {
		if ok[i] {
			return host
		}
	}
	return ""
}

// probeTimeout 是单次探测的超时。本机请求应当很快，给足 2 秒已很宽松。
const probeTimeout = 2 * time.Second

// maxHTMLBytes：只读取响应前若干字节。<title> 必在 <head> 里，
// 没必要为一个标题下载整个页面（可能是几 MB 的 SPA）。
const maxHTMLBytes = 64 * 1024

// maxIconBytes：favicon 体积上限，超过就不内联（避免把大图塞进 IPC 与内存）。
const maxIconBytes = 128 * 1024

var (
	// (?is): 忽略大小写 + 让 . 匹配换行，标题常被格式化到多行
	titleRe    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	iconLinkRe = regexp.MustCompile(`(?is)<link[^>]+rel\s*=\s*["'][^"']*icon[^"']*["'][^>]*>`)
	hrefRe     = regexp.MustCompile(`(?is)href\s*=\s*["']([^"']+)["']`)
)

var htmlUnescaper = strings.NewReplacer(
	"&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ",
)

// isLoopback 报告 URL 是否指向本机回环。
func isLoopback(u *url.URL) bool {
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

var probeClient = &http.Client{
	Timeout: probeTimeout,
	Transport: &http.Transport{
		// 不走系统代理：代理会把 127.0.0.1 的请求转出去
		Proxy: nil,
		// 本机自签证书很常见，探测标题不值得为此失败
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if !isLoopback(req.URL) {
			return errors.New("站点探测只跟随本机跳转")
		}
		if len(via) >= 5 {
			return errors.New("跳转次数过多")
		}
		return nil
	},
}

// ProbeSite 探测指定本机端口上的站点信息。
//
// 任何失败都返回 nil——目标未必是网页，探测不到属正常情况。
func ProbeSite(port uint16) *SiteInfo {
	host := loopbackHost(port)
	if host == "" {
		return nil
	}
	base := "http://" + net.JoinHostPort(host, strconv.Itoa(int(port)))
	resp, err := probeClient.Get(base)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	// 非 HTML 就没有标题可言（API 服务等），直接放弃。
	if !strings.Contains(resp.Header.Get("Content-Type"), "html") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTMLBytes))
	if err != nil {
		return nil
	}
	head := string(body)

	var title *string
	if m := titleRe.FindStringSubmatch(head); m != nil {
		if s := strings.TrimSpace(htmlUnescaper.Replace(m[1])); s != "" {
			title = &s
		}
	}
	icon := fetchIcon(base, head)

	if title == nil && icon == nil {
		return nil
	}
	return &SiteInfo{Title: title, Icon: icon}
}

// declaredIcon 从 HTML 里提取 <link rel="...icon..." href="..."> 的 href。
func declaredIcon(head string) string {
	link := iconLinkRe.FindString(head)
	if link == "" {
		return ""
	}
	if m := hrefRe.FindStringSubmatch(link); m != nil {
		return m[1]
	}
	return ""
}

// fetchIcon 取 favicon 并编码为 data URI。先试 HTML 里声明的，再退回 /favicon.ico。
func fetchIcon(base, head string) *string {
	var candidates []string
	if href := declaredIcon(head); href != "" {
		// data: 开头的直接就是图标本身，无需再请求
		if strings.HasPrefix(href, "data:") {
			return &href
		}
		candidates = append(candidates, resolveURL(base, href))
	}
	candidates = append(candidates, base+"/favicon.ico")

	for _, raw := range candidates {
		u, err := url.Parse(raw)
		if err != nil || !isLoopback(u) {
			// 声明的图标若指向外部主机，跳过而不请求（不变量 9）
			continue
		}
		if icon := fetchOneIcon(raw); icon != nil {
			return icon
		}
	}
	return nil
}

func fetchOneIcon(raw string) *string {
	resp, err := probeClient.Get(raw)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil
	}
	mt := "image/x-icon"
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		if parsed, _, err := mime.ParseMediaType(ct); err == nil {
			mt = parsed
		}
	}
	// 多读一个字节以识别超限
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxIconBytes {
		return nil
	}
	s := "data:" + mt + ";base64," + base64.StdEncoding.EncodeToString(data)
	return &s
}

// resolveURL 把 href 解析为绝对 URL（只处理本机场景需要的三种形式）。
func resolveURL(base, href string) string {
	switch {
	case strings.HasPrefix(href, "http://"), strings.HasPrefix(href, "https://"):
		return href
	case strings.HasPrefix(href, "/"):
		return base + href
	default:
		return base + "/" + href
	}
}
