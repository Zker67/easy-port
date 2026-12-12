package cloudflare

// 集成测试：真实的 Registry + 真实落盘 + 真实子进程（测试二进制自身假扮 cloudflared），
// 对面是有状态的假 Cloudflare API（fakeapi_test.go）。覆盖 绑定 / 冲突 / 回滚 / 重启后保持 /
// 解绑清理 / 删除清理 / 清理失败保留 等路径。

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Zker67/easy-port/internal/secret"
	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

const helperEnv = "EASY_PORT_CF_TEST_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "sleep" {
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// engine 是假引擎：起一个真实子进程，记录每次 SpawnNamed 拿到的运行 Token。
type engine struct {
	t      *testing.T
	mu     sync.Mutex
	tokens []string
}

func (e *engine) start(u string) (*tunnel.Spawned, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"=sleep")
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	e.t.Cleanup(func() { cmd.Process.Kill() })
	return &tunnel.Spawned{Cmd: cmd, PublicURL: u}, nil
}

func (e *engine) Spawn(context.Context, uint16) (*tunnel.Spawned, error) {
	return e.start("https://random-words.trycloudflare.com")
}

func (e *engine) SpawnNamed(_ context.Context, token, hostname string) (*tunnel.Spawned, error) {
	e.mu.Lock()
	e.tokens = append(e.tokens, token)
	e.mu.Unlock()
	return e.start("https://" + hostname)
}

func (*engine) CheckEngine() tunnel.EngineStatus { return tunnel.EngineStatus{Available: true} }

// localPort 起一个本机服务，返回端口（注册表建立前会探测端口是否在监听）。
func localPort(t *testing.T) uint16 {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	t.Cleanup(srv.Close)
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	n, _ := strconv.Atoi(p)
	return uint16(n)
}

type fixture struct {
	api *fakeAPI
	svc *Service
	reg *tunnel.Registry
	eng *engine
	dir string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	api, srv := newFakeAPI(t)
	svc := NewService(srv.URL)
	svc.retryDelay = 10 * time.Millisecond
	svc.Use(goodToken)
	dir := t.TempDir()
	eng := &engine{t: t}
	reg, _ := tunnel.NewRegistry(store.InDir(dir), eng)
	reg.SetDomains(svc)
	t.Cleanup(reg.ShutdownAll)
	return &fixture{api: api, svc: svc, reg: reg, eng: eng, dir: dir}
}

func TestVerify区分有效无效与缺隧道权限(t *testing.T) {
	_, srv := newFakeAPI(t)
	svc := NewService(srv.URL)

	zs, err := svc.Verify("  " + goodToken + "  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 3 || zs[0].Name != "example.com" || !zs[0].Active || zs[1].Active {
		t.Fatalf("域名应按名称排序并标出未生效的：%+v", zs)
	}
	if _, err := svc.Verify("wrong"); err == nil || !strings.Contains(err.Error(), "Token 无效或权限不足") {
		t.Fatalf("无效 Token 应说明原因：%v", err)
	}
	if _, err := svc.Verify(noTunnelTok); err == nil || !strings.Contains(err.Error(), "Cloudflare Tunnel 编辑") {
		t.Fatalf("缺隧道权限应点名缺哪项：%v", err)
	}
	if _, err := svc.Verify(""); err == nil {
		t.Fatal("空 Token 应拒绝")
	}
	if svc.Configured() {
		t.Fatal("Verify 只校验，不应启用 Token")
	}
}

func TestNormalizeSub只允许单段(t *testing.T) {
	if s, err := NormalizeSub("  Demo-1 "); err != nil || s != "demo-1" {
		t.Fatalf("应转小写并去空白：%q %v", s, err)
	}
	for _, bad := range []string{"", "a.b", "-x", "x-", "中文", "a_b", strings.Repeat("a", 64)} {
		if _, err := NormalizeSub(bad); err == nil {
			t.Fatalf("%q 应被拒绝", bad)
		}
	}
}

func TestBind运行中切到自有域名且重启后保持再解绑清干净(t *testing.T) {
	f := setup(t)
	port := localPort(t)

	created, err := f.reg.Create(port, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.reg.SetAutoStart(created.ID, true); err != nil {
		t.Fatal(err)
	}

	bound, err := f.reg.BindDomain(created.ID, "z1", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	if bound.PublicURL == nil || *bound.PublicURL != "https://demo.example.com" || bound.Status.Kind != tunnel.StatusRunning {
		t.Fatalf("绑定后应以自有域名运行：%+v", bound)
	}
	if bound.Hostname == nil || *bound.Hostname != "demo.example.com" {
		t.Fatal("Hostname 应对外可见")
	}
	if c := f.reg.Counts(); c.Active != 1 {
		t.Fatalf("切换不应多出一条活跃映射：%+v", c)
	}

	// 云端：一条隧道（转发到本机端口）+ 一条代理的 CNAME 指向它
	tunnels, records := f.api.counts()
	if tunnels != 1 || records != 1 {
		t.Fatalf("云端应有 1 隧道 1 记录，实际 %d %d", tunnels, records)
	}
	var tunID string
	for id, tun := range f.api.tunnels {
		tunID = id
		if tun.ingress[0]["service"] != "http://localhost:"+strconv.Itoa(int(port)) || tun.ingress[0]["hostname"] != "demo.example.com" {
			t.Fatalf("转发规则不对：%+v", tun.ingress)
		}
		if tun.ingress[1]["service"] != "http_status:404" {
			t.Fatal("必须有兜底的 404 规则")
		}
	}
	for _, rec := range f.api.records["z1"] {
		if rec.Content != tunID+".cfargotunnel.com" {
			t.Fatalf("CNAME 应指向隧道：%+v", rec)
		}
	}
	if len(f.eng.tokens) != 1 || f.eng.tokens[0] != "run-"+tunID {
		t.Fatalf("应以云端取来的运行 Token 启动：%v", f.eng.tokens)
	}

	// 落盘：绑定信息在，运行 Token 与 API Token 都不在
	raw, _ := os.ReadFile(filepath.Join(f.dir, store.FileName))
	if !strings.Contains(string(raw), `"hostname": "demo.example.com"`) || !strings.Contains(string(raw), tunID) {
		t.Fatalf("绑定信息应落盘：%s", raw)
	}
	if strings.Contains(string(raw), "run-"+tunID) || strings.Contains(string(raw), goodToken) {
		t.Fatal("Token 不得明文落盘")
	}

	// 模拟重启：从磁盘恢复，自动重连仍是同一个域名
	f.reg.ShutdownAll()
	reg2, _ := tunnel.NewRegistry(store.InDir(f.dir), f.eng)
	reg2.SetDomains(f.svc)
	t.Cleanup(reg2.ShutdownAll)
	list := reg2.List()
	if len(list) != 1 || list[0].Hostname == nil || *list[0].Hostname != "demo.example.com" {
		t.Fatalf("重启后断开态也应显示绑定的域名：%+v", list)
	}
	outcomes := reg2.Restore()
	if len(outcomes) != 1 || !outcomes[0].OK {
		t.Fatalf("自动重连失败：%+v", outcomes)
	}
	id := reg2.List()[0].ID
	if u := reg2.List()[0].PublicURL; u == nil || *u != "https://demo.example.com" {
		t.Fatal("重启后链接应不变")
	}

	// 解绑：云端清空，改回随机链接继续运行
	after, err := reg2.UnbindDomain(id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Hostname != nil || after.PublicURL == nil || !strings.HasSuffix(*after.PublicURL, ".trycloudflare.com") {
		t.Fatalf("解绑后应改回随机链接：%+v", after)
	}
	if tunnels, records := f.api.counts(); tunnels != 0 || records != 0 {
		t.Fatalf("解绑后云端应清空，剩 %d 隧道 %d 记录", tunnels, records)
	}
	raw, _ = os.ReadFile(filepath.Join(f.dir, store.FileName))
	if strings.Contains(string(raw), "demo.example.com") {
		t.Fatal("解绑后落盘里不应再有域名")
	}
}

func TestBind已有记录时拒绝且不动云端(t *testing.T) {
	f := setup(t)
	recID := f.api.addRecord("z1", "A", "bot.example.com", "192.0.2.10")
	id, _ := f.reg.Create(localPort(t), nil, nil)

	_, err := f.reg.BindDomain(id.ID, "z1", "bot")
	if err == nil || !strings.Contains(err.Error(), "已有一条 A 记录") {
		t.Fatalf("应拒绝覆盖已有记录：%v", err)
	}
	if tunnels, records := f.api.counts(); tunnels != 0 || records != 1 {
		t.Fatalf("拒绝时不应建隧道或动记录：%d %d", tunnels, records)
	}
	if _, ok := f.api.records["z1"][recID]; !ok {
		t.Fatal("已有记录被动了")
	}
	if got := f.reg.List()[0]; got.Hostname != nil || got.PublicURL == nil {
		t.Fatal("失败的绑定不应改变映射")
	}
}

func TestBind建记录失败时回滚隧道(t *testing.T) {
	f := setup(t)
	f.api.set(func(f *fakeAPI) { f.failCNAME = true })
	tun, _ := f.reg.Create(localPort(t), nil, nil)

	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err == nil {
		t.Fatal("应失败")
	}
	if tunnels, _ := f.api.counts(); tunnels != 0 || len(f.api.deletedTunnels) != 1 {
		t.Fatal("建好的隧道应被回滚删除")
	}
	if f.reg.BoundCount() != 0 {
		t.Fatal("失败的绑定不应留在条目上")
	}
}

func TestBind未生效域名与未配置Token(t *testing.T) {
	f := setup(t)
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(tun.ID, "z3", "demo"); err == nil || !strings.Contains(err.Error(), "还没在 Cloudflare 生效") {
		t.Fatalf("未生效的域名应拒绝：%v", err)
	}
	f.svc.Clear()
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); tunnel.KindOf(err) != tunnel.ErrDomainsNotConfigured {
		t.Fatalf("没填 Token 应提示去设置：%v", err)
	}
}

func TestUnbind不删已被改作他用的记录(t *testing.T) {
	f := setup(t)
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	f.reg.Stop(tun.ID)
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err != nil {
		t.Fatal(err)
	}
	if got := f.reg.List()[0]; got.Status.Kind != tunnel.StatusStopped || got.Hostname == nil {
		t.Fatal("已断开的映射绑定后仍保持断开，只记下域名")
	}
	// 用户在 Cloudflare 后台把记录改指别处
	f.api.set(func(f *fakeAPI) {
		for id, rec := range f.records["z1"] {
			rec.Content = "elsewhere.example.net"
			f.records["z1"][id] = rec
		}
	})
	if _, err := f.reg.UnbindDomain(tun.ID); err != nil {
		t.Fatal(err)
	}
	if tunnels, records := f.api.counts(); tunnels != 0 || records != 1 {
		t.Fatalf("隧道应删、被改作他用的记录应保留：%d %d", tunnels, records)
	}
}

func TestUnbind删隧道遇活动连接会清理后重试(t *testing.T) {
	f := setup(t)
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err != nil {
		t.Fatal(err)
	}
	f.api.set(func(f *fakeAPI) { f.deleteBusy = 2 })
	if _, err := f.reg.UnbindDomain(tun.ID); err != nil {
		t.Fatal(err)
	}
	if tunnels, _ := f.api.counts(); tunnels != 0 || f.api.cleanupCalls < 3 {
		t.Fatalf("应清理连接并重试到删掉：剩 %d，清理 %d 次", tunnels, f.api.cleanupCalls)
	}
}

func TestRemove清理云端失败时保留记录(t *testing.T) {
	f := setup(t)
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err != nil {
		t.Fatal(err)
	}

	f.api.set(func(f *fakeAPI) { f.failAll = true })
	err := f.reg.Remove(tun.ID)
	if tunnel.KindOf(err) != tunnel.ErrDomainCleanup {
		t.Fatalf("应报云端清理失败：%v", err)
	}
	list := f.reg.List()
	if len(list) != 1 || list[0].Status.Kind != tunnel.StatusStopped || list[0].Hostname == nil {
		t.Fatalf("记录与绑定应保留、进程应已停：%+v", list)
	}
	if f.reg.Counts().Active != 0 {
		t.Fatal("进程应已停")
	}

	f.api.set(func(f *fakeAPI) { f.failAll = false })
	if err := f.reg.Remove(tun.ID); err != nil {
		t.Fatal(err)
	}
	if tunnels, records := f.api.counts(); tunnels != 0 || records != 0 || len(f.reg.List()) != 0 {
		t.Fatal("重试删除后云端与本地都应清空")
	}
}

func TestPurgeArchived一并清理已绑定的(t *testing.T) {
	f := setup(t)
	a, _ := f.reg.Create(localPort(t), nil, nil)
	b, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(a.ID, "z1", "a"); err != nil {
		t.Fatal(err)
	}
	f.reg.Stop(a.ID)
	f.reg.Stop(b.ID)
	if n := f.reg.ArchiveInactive(); n != 2 {
		t.Fatalf("应归档 2 条，实际 %d", n)
	}
	n, err := f.reg.PurgeArchived()
	if err != nil || n != 2 {
		t.Fatalf("应删 2 条：%d %v", n, err)
	}
	if tunnels, records := f.api.counts(); tunnels != 0 || records != 0 {
		t.Fatal("绑定的云端资源应一并删掉")
	}
}

func TestRunToken隧道在后台被删时给出下一步(t *testing.T) {
	f := setup(t)
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err != nil {
		t.Fatal(err)
	}
	f.reg.Stop(tun.ID)
	f.api.set(func(f *fakeAPI) { f.tunnels = map[string]*fakeTunnel{} })
	_, err := f.reg.Create(f.reg.List()[0].Port, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "请解绑后重新绑定") {
		t.Fatalf("应提示解绑重绑：%v", err)
	}
	// 隧道已不在，解绑仍应成功（视为已删除）
	if _, err := f.reg.UnbindDomain(tun.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRecords只列占用主机名的记录并标出隧道(t *testing.T) {
	f := setup(t)
	f.api.addRecord("z1", "A", "bot.example.com", "192.0.2.10")
	f.api.addRecord("z1", "TXT", "example.com", "v=spf1 -all")
	f.api.addRecord("z1", "MX", "example.com", "mail.example.com")
	f.api.addRecord("z1", "CNAME", "other.example.com", "abc.cfargotunnel.com")
	tun, _ := f.reg.Create(localPort(t), nil, nil)
	if _, err := f.reg.BindDomain(tun.ID, "z1", "demo"); err != nil {
		t.Fatal(err)
	}

	recs, err := f.svc.Records("z1")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range recs {
		names = append(names, r.Type+" "+r.Name)
		if r.Name == "bot.example.com" && r.Tunnel {
			t.Fatal("A 记录不是隧道")
		}
		if (r.Name == "other.example.com" || r.Name == "demo.example.com") && !r.Tunnel {
			t.Fatalf("指向 cfargotunnel.com 的 CNAME 应标为隧道：%+v", r)
		}
	}
	want := "A bot.example.com,CNAME demo.example.com,CNAME other.example.com"
	if got := strings.Join(names, ","); got != want {
		t.Fatalf("应只列 A/AAAA/CNAME 并按名称排序：得到 %s，期望 %s", got, want)
	}

	f.svc.Clear()
	if _, err := f.svc.Records("z1"); tunnel.KindOf(err) != tunnel.ErrDomainsNotConfigured {
		t.Fatal("未配置时应提示去填 Token")
	}
}

func TestToken经DPAPI落盘可还原(t *testing.T) {
	enc, err := secret.Protect(goodToken)
	if err == secret.ErrUnsupported {
		t.Skip("当前系统没有 DPAPI")
	}
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	reg, _ := tunnel.NewRegistry(store.InDir(dir), &engine{t: t})
	reg.SetCloudflareSnapshot(store.Cloudflare{TokenEnc: &enc})
	raw, _ := os.ReadFile(filepath.Join(dir, store.FileName))
	if strings.Contains(string(raw), goodToken) {
		t.Fatal("落盘里出现了明文 Token")
	}
	reg2, _ := tunnel.NewRegistry(store.InDir(dir), &engine{t: t})
	snap := reg2.CloudflareSnapshot()
	if snap.TokenEnc == nil {
		t.Fatal("密文应能读回")
	}
	if got, err := secret.Unprotect(*snap.TokenEnc); err != nil || got != goodToken {
		t.Fatalf("还原失败：%v", err)
	}
}
