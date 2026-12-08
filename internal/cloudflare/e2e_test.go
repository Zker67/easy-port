package cloudflare

// 真实环境端到端测试：真实 Cloudflare 账号 + 真实 cloudflared + 公网访问。
// 同时是假 API（fakeapi_test.go）的契约校验：假 API 能过、真 API 过不了，说明假 API 跟官方漂移了。
//
// 会在你的域名下临时建一个 ep-e2e-xxxxxx 子域名与一条隧道，结束时删掉。默认不跑：
//
//	EASY_PORT_CF_E2E=1 EASY_PORT_CF_TOKEN=<token> EASY_PORT_CF_ZONE=example.com \
//	  go test ./internal/cloudflare/ -run E2E -v -timeout 5m

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

// publicGet 绕开系统 DNS 缓存直接问 1.1.1.1：新建的记录生效前被查一次，
// Windows 会把「不存在」缓存几分钟。
func publicGet(u string) (string, bool) {
	c := &http.Client{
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
	resp, err := c.Get(u)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return string(b), resp.StatusCode == 200
}

func TestE2E真实账号绑定可访问且解绑后不留资源(t *testing.T) {
	token, zoneName := os.Getenv("EASY_PORT_CF_TOKEN"), os.Getenv("EASY_PORT_CF_ZONE")
	if os.Getenv("EASY_PORT_CF_E2E") == "" || token == "" || zoneName == "" {
		t.Skip("需真实账号：设 EASY_PORT_CF_E2E=1、EASY_PORT_CF_TOKEN、EASY_PORT_CF_ZONE 运行")
	}
	// 优先用仓库里取来的 cloudflared，没有就回退 PATH
	tunnel.SetSidecar(filepath.Join("..", "..", "binaries", "cloudflared-windows-amd64.exe"))
	if !(tunnel.Cloudflared{}).CheckEngine().Available {
		t.Skip("本机没有 cloudflared")
	}

	svc := NewService("")
	zones, err := svc.Verify(token)
	if err != nil {
		t.Fatalf("Token 校验失败：%v", err)
	}
	var zoneID string
	for _, z := range zones {
		if z.Name == zoneName && z.Active {
			zoneID = z.ID
		}
	}
	if zoneID == "" {
		t.Fatalf("Token 看不到已生效的域名 %s", zoneName)
	}
	svc.Use(token)

	var rb [3]byte
	rand.Read(rb[:])
	sub := "ep-e2e-" + hex.EncodeToString(rb[:])
	body := "easy-port-cf-e2e-" + sub
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, body) }))
	defer local.Close()
	_, ps, _ := net.SplitHostPort(strings.TrimPrefix(local.URL, "http://"))
	pn, _ := strconv.Atoi(ps)
	port := uint16(pn)

	reg, _ := tunnel.NewRegistry(store.InDir(t.TempDir()), tunnel.Cloudflared{})
	reg.SetDomains(svc)
	defer reg.ShutdownAll()

	created, err := reg.Create(port, nil, nil)
	if err != nil {
		t.Fatalf("建立随机链接失败：%v", err)
	}
	bound, err := reg.BindDomain(created.ID, zoneID, sub)
	if err != nil {
		t.Fatalf("绑定失败：%v", err)
	}
	// 中途失败也尽量清掉云端资源
	cleaned := false
	defer func() {
		if !cleaned {
			if err := reg.Remove(created.ID); err != nil {
				t.Errorf("兜底清理失败，请到 Cloudflare 手动删除 %s.%s 的记录与隧道：%v", sub, zoneName, err)
			}
		}
	}()
	want := "https://" + sub + "." + zoneName
	if bound.PublicURL == nil || *bound.PublicURL != want {
		t.Fatalf("链接应为 %s，得到 %v", want, bound.PublicURL)
	}

	ok := false
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(3 * time.Second) {
		if got, ok200 := publicGet(want); ok200 && got == body {
			ok = true
			break
		}
	}
	if !ok {
		t.Fatal("90 秒内公网仍访问不到自有域名")
	}

	// 直接问 API 确认资源存在，删除后再确认不存在
	c := svc.clientFor(token)
	recs, err := c.recordsNamed(zoneID, sub+"."+zoneName)
	if err != nil || len(recs) != 1 || !strings.HasSuffix(recs[0].Content, ".cfargotunnel.com") {
		t.Fatalf("应有一条指向隧道的 CNAME：%+v %v", recs, err)
	}
	tunnelID := strings.TrimSuffix(recs[0].Content, ".cfargotunnel.com")

	if err := reg.Remove(created.ID); err != nil {
		t.Fatalf("删除映射时清理云端失败：%v", err)
	}
	cleaned = true
	if recs, err := c.recordsNamed(zoneID, sub+"."+zoneName); err != nil || len(recs) != 0 {
		t.Fatalf("DNS 记录应已删除：%+v %v", recs, err)
	}
	var acct string
	for _, z := range mustZones(t, c) {
		if z.ID == zoneID {
			acct = z.Account.ID
		}
	}
	if _, err := c.tunnelToken(acct, tunnelID); err == nil {
		// 已删除的隧道可能仍能查到但带 deleted_at；取 Token 应失败
		t.Fatal("隧道应已删除")
	}
}

func mustZones(t *testing.T, c *client) []zone {
	t.Helper()
	zs, err := c.zones()
	if err != nil {
		t.Fatal(err)
	}
	return zs
}
