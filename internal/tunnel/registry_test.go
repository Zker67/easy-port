package tunnel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zker67/easy-port/internal/store"
)

func ptr[T any](v T) *T { return &v }

func Test落盘状态能恢复计数与条目(t *testing.T) {
	dir := t.TempDir()
	store.InDir(dir).Save(store.State{
		Version: store.Version, TotalCreated: 12,
		Tunnels: []store.Tunnel{{
			Port: 3000, Label: ptr("dev"), AutoStart: true,
			Site: &SiteInfo{Title: ptr("上次看到的标题")},
		}},
	})

	r, warning := NewRegistry(store.InDir(dir), fakeProvider{})
	if warning != "" {
		t.Fatal(warning)
	}
	c := r.Counts()
	if c.TotalCreated != 12 {
		t.Fatal("历史累计应跨重启保留")
	}
	if c.Active != 0 {
		t.Fatal("恢复出来的条目不算活跃")
	}
	list := r.List()
	if len(list) != 1 || list[0].Port != 3000 || list[0].PublicURL != nil {
		t.Fatalf("恢复错误：%+v", list)
	}
	// 站点信息与链接不同：它可恢复，启动即有名字可认，之后再探测校正。
	if list[0].Site == nil || *list[0].Site.Title != "上次看到的标题" {
		t.Fatal("站点标题应沿用上次探测结果")
	}
	if ts := r.autoStartTargets(); len(ts) != 1 || ts[0].port != 3000 {
		t.Fatalf("自动重连目标错误：%+v", ts)
	}
}

func Test隧道变动不会抹掉web控制台配置(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	r.SetWebSnapshot(store.WebConsole{Port: ptr(uint16(18888)), Label: ptr("远程"), TokenHash: ptr("$argon2id$v=19$x")})

	// 再触发一次隧道侧的落盘。Save 会重写整个文件，
	// 如果快照不带上 web 段，这里就会把它抹掉。
	addStopped(r, 3000, "2026-01-01T00:00:00Z")
	r.persist()

	restored := newTestRegistry(t, dir)
	w := restored.WebSnapshot()
	if w.Port == nil || *w.Port != 18888 || w.Label == nil || *w.Label != "远程" || w.TokenHash == nil {
		t.Fatalf("控制台配置被隧道落盘冲掉：%+v", w)
	}
}

func Test偏好跨重启保留且不被隧道落盘冲掉(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	if got := r.Prefs(); got != (store.Prefs{}) {
		t.Fatalf("新配置不该带偏好，得到 %+v", got)
	}
	r.UpdatePrefs(func(p *store.Prefs) {
		p.Theme, p.UpdateCheck, p.UpdateInterval = "dark", "interval", 6
	})

	addStopped(r, 3000, "2026-01-01T00:00:00Z")
	r.persist()

	want := store.Prefs{Theme: "dark", UpdateCheck: "interval", UpdateInterval: 6}
	if got := newTestRegistry(t, dir).Prefs(); got != want {
		t.Fatalf("偏好没有跨重启保留：%+v", got)
	}
}

func Test标签去重裁空白且可跨端口聚合(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	a := addStopped(r, 3000, "2026-01-01T00:00:00Z")
	b := addStopped(r, 5173, "2026-01-02T00:00:00Z")

	// 裁空白、丢空串、大小写不敏感去重（保留首次出现的写法）
	r.SetTags(a, []string{"  前端  ", "", "Dev", "dev", "   "})
	tags := func(id string) []string {
		for _, x := range r.List() {
			if x.ID == id {
				return x.Tags
			}
		}
		return nil
	}
	if got := tags(a); !slices.Equal(got, []string{"前端", "Dev"}) {
		t.Fatalf("got %v", got)
	}

	// 另一个端口复用同名标签（写法不同），聚合时应只出现一次
	r.SetTags(b, []string{"dev", "后端"})
	all := r.AllTags()
	if len(all) != 3 || !slices.Contains(all, "后端") {
		t.Fatalf("Dev/dev 应聚合为一个，实际：%v", all)
	}

	// 超出上限的部分被截断，不至于把卡片撑爆
	var many []string
	for i := 1; i <= 10; i++ {
		many = append(many, "标签"+itoa(i))
	}
	r.SetTags(a, many)
	if len(tags(a)) != MaxTagsPerTunnel {
		t.Fatal("应截断到上限")
	}

	// 跨重启保留
	if got := newTestRegistry(t, dir).AllTags(); len(got) != MaxTagsPerTunnel+2 {
		t.Fatalf("got %v", got)
	}

	// 清空后该标签从聚合列表消失——「随用随建」没有独立标签表
	r.SetTags(a, nil)
	r.SetTags(b, nil)
	if len(r.AllTags()) != 0 {
		t.Fatal("应为空")
	}
}

func Test备注可随时修改且空串收敛为无备注(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	id := addStopped(r, 3000, "2026-01-01T00:00:00Z")

	// 已断开 / 未运行的条目同样可以改备注
	r.SetLabel(id, ptr("  开发服务器  "))
	if l := r.List()[0].Label; l == nil || *l != "开发服务器" {
		t.Fatal("首尾空白应被裁掉")
	}
	if l := newTestRegistry(t, dir).List()[0].Label; l == nil || *l != "开发服务器" {
		t.Fatal("应跨重启保留")
	}
	// 空串等同于清除，不该留下 ""
	r.SetLabel(id, ptr("   "))
	if r.List()[0].Label != nil {
		t.Fatal("全空白应收敛为无备注")
	}
	if err := r.SetLabel("不存在的-id", nil); KindOf(err) != ErrTunnelNotFound {
		t.Fatalf("got %v", err)
	}
}

func Test站点信息变化才落盘且能跨重启保留(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	id := addStopped(r, 5173, "2026-01-01T00:00:00Z")

	first := &SiteInfo{Title: ptr("旧标题")}
	if !r.SetSite(id, first) {
		t.Fatal("首次写入应视为变化")
	}
	if r.SetSite(id, &SiteInfo{Title: ptr("旧标题")}) {
		t.Fatal("相同结果不应重复落盘")
	}
	// 端口上换了服务：新标题必须覆盖旧的。
	if !r.SetSite(id, &SiteInfo{Title: ptr("新标题")}) {
		t.Fatal("不一致时应更新")
	}
	if s := newTestRegistry(t, dir).List()[0].Site; s == nil || *s.Title != "新标题" {
		t.Fatal("重启后应是新标题")
	}
}

func Test设置自动重连会落盘(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	id := addStopped(r, 8080, "2026-01-01T00:00:00Z")
	r.SetAutoStart(id, true)
	if len(newTestRegistry(t, dir).autoStartTargets()) != 1 {
		t.Fatal("自动重连应跨重启保留")
	}
}

// ---- 进程生命周期（对应原 tests/registry_lifecycle.rs，不需要外网） ----

// 进程被外部杀死时，注册表必须把状态改为失败态，
// 否则 UI 会一直显示「运行中」并挂着一条已失效的死链。
func Test进程意外退出会被标记为失败态(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	sp := spawnDummy(t)
	ins := insertRunning(r, runningTunnel(19001, nowText()), sp)
	if ins.Status.Kind != StatusRunning {
		t.Fatal("应为 running")
	}
	// 从外部杀掉进程，模拟 cloudflared 自行崩溃（不经 Stop，不置 expected）。
	sp.Cmd.Process.Kill()

	ok := waitFor(t, 4*time.Second, func() bool { return r.List()[0].Status.Kind == StatusFailed })
	if !ok {
		t.Fatal("进程已退出但状态未被标记为失败")
	}
	if r.List()[0].PublicURL != nil {
		t.Fatal("失败后必须清空链接")
	}
	if r.Counts().Active != 0 {
		t.Fatal("失败的条目不应计入活跃")
	}
}

// 用户主动断开时，监视 goroutine 不能把它误报成崩溃。
func Test主动停止不会被误报为崩溃(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	ins := insertRunning(r, runningTunnel(19002, nowText()), spawnDummy(t))
	if err := r.Stop(ins.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if k := r.List()[0].Status.Kind; k != StatusStopped {
		t.Fatalf("主动停止应保持 stopped，实际为 %s", k)
	}
	if r.Counts().Active != 0 {
		t.Fatal("不应计入活跃")
	}
}

// 端口、备注、自动重连开关与累计计数必须跨重启保留，且链接不落盘。
func Test配置与计数跨重启保留且链接不落盘(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	ins := insertRunning(r, runningTunnel(19003, nowText()), spawnDummy(t))
	r.SetAutoStart(ins.ID, true)
	r.ShutdownAll()

	// 落盘文件里不得出现任何公网链接（不变量 6）。
	raw, _ := os.ReadFile(filepath.Join(dir, store.FileName))
	if strings.Contains(string(raw), "trycloudflare") {
		t.Fatalf("落盘内容含链接：%s", raw)
	}
	re := newTestRegistry(t, dir)
	list := re.List()
	if len(list) != 1 || list[0].Port != 19003 || *list[0].Label != "it" || list[0].PublicURL != nil {
		t.Fatalf("恢复错误：%+v", list)
	}
	if re.Counts().TotalCreated != 1 || len(re.autoStartTargets()) != 1 {
		t.Fatal("计数与自动重连应跨重启保留")
	}
}

// 定时关闭到点后应断开隧道，且状态是「已断开」而非「意外退出」。
func Test定时关闭到点后断开且不误报为崩溃(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	ins := insertRunning(r, runningTunnel(19004, nowText()), spawnDummy(t))
	deadline, err := r.SetExpiryAfter(ins.ID, 300*time.Millisecond)
	if err != nil || deadline == nil {
		t.Fatal(err)
	}
	if r.List()[0].ExpiresAt == nil {
		t.Fatal("设定后应带到期时刻")
	}
	if !waitFor(t, 3*time.Second, func() bool { return r.List()[0].Status.Kind == StatusStopped }) {
		t.Fatalf("到点后应断开，实际为 %+v", r.List()[0].Status)
	}
	time.Sleep(500 * time.Millisecond)
	got := r.List()[0]
	if got.Status.Kind != StatusStopped || got.ExpiresAt != nil {
		t.Fatalf("应为已断开且清掉到期时刻：%+v", got)
	}
}

// 取消定时后不应再保留到期时刻，旧定时器也不会再触发。
func Test取消定时会清掉到期时刻(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	ins := insertRunning(r, runningTunnel(19005, nowText()), spawnDummy(t))
	r.SetExpiryAfter(ins.ID, 300*time.Millisecond)
	if d, err := r.SetExpiry(ins.ID, nil); err != nil || d != nil {
		t.Fatal("取消应返回 nil")
	}
	if r.List()[0].ExpiresAt != nil {
		t.Fatal("取消后应无到期时刻")
	}
	time.Sleep(700 * time.Millisecond)
	if r.List()[0].Status.Kind != StatusRunning {
		t.Fatal("取消后旧定时器不应再断开隧道")
	}
	r.ShutdownAll()
}

// 复用同 id 重建后，旧定时器到点不能误杀新隧道。
func Test复用条目会作废旧定时器(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	ins := insertRunning(r, runningTunnel(19011, nowText()), spawnDummy(t))
	r.SetExpiryAfter(ins.ID, 300*time.Millisecond)
	r.Stop(ins.ID)
	if _, err := r.Establish(19011, nil, ins.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	if k := r.List()[0].Status.Kind; k != StatusRunning {
		t.Fatalf("旧定时器误杀了重建的隧道：%s", k)
	}
	r.ShutdownAll()
}

// 已断开的隧道不能设定定时关闭。
func Test非活跃隧道不能设定定时(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	id := addStopped(r, 19006, nowText())
	if _, err := r.SetExpiry(id, ptr(uint32(5))); KindOf(err) != ErrTunnelNotActive {
		t.Fatalf("got %v", err)
	}
}

// 归档只影响非活跃条目；归档后记录仍在（历史页可见），不是删除。
func Test归档保留运行中的映射且不删除记录(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	running := insertRunning(r, runningTunnel(19007, "2026-01-02T00:00:00Z"), spawnDummy(t))
	stopped := addStopped(r, 19008, "2026-01-01T00:00:00Z")

	if n := r.ArchiveInactive(); n != 1 {
		t.Fatalf("应只归档 1 条，实际 %d", n)
	}
	list := r.List()
	if len(list) != 2 {
		t.Fatal("归档不是删除，记录应仍在")
	}
	for _, x := range list {
		if x.ID == running.ID && x.Archived {
			t.Fatal("运行中的映射不应被归档")
		}
		if x.ID == stopped && !x.Archived {
			t.Fatal("已断开的映射应被归档")
		}
	}
	if n, err := r.PurgeArchived(); err != nil || n != 1 || len(r.List()) != 1 {
		t.Fatal("清空历史只删已归档的")
	}
	r.ShutdownAll()
}

// 活跃映射不允许单独归档：它还在跑，藏起来会让用户失去断开入口。
// 「归档已关闭」跳过收藏项：收藏的映射即使断开也留在收藏区。
func Test归档已关闭跳过收藏项(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	fav := addStopped(r, 19013, "2026-01-01T00:00:00Z")
	addStopped(r, 19014, "2026-01-02T00:00:00Z")
	r.SetFavorite(fav, true)

	if n := r.ArchiveInactive(); n != 1 {
		t.Fatalf("应只归档 1 条，实际 %d", n)
	}
	for _, x := range newTestRegistry(t, dir).List() {
		if x.Port == 19013 && x.Archived {
			t.Fatal("收藏的映射不应被归档")
		}
		if x.Port == 19014 && !x.Archived {
			t.Fatal("未收藏的已断开映射应被归档")
		}
	}
}

func Test活跃映射不能归档(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	ins := insertRunning(r, runningTunnel(19009, nowText()), spawnDummy(t))
	if err := r.SetArchived(ins.ID, true); !errors.Is(err, &Error{Kind: ErrTunnelStillActive}) {
		t.Fatalf("got %v", err)
	}
	r.ShutdownAll()
}

// 归档状态要跨重启保留；重新建立映射会自动取消归档（即「从历史恢复」）。
func Test归档状态跨重启保留且重连会取消归档(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	id := addStopped(r, 19010, nowText())
	r.SetFavorite(id, true)
	r.SetTags(id, []string{"常用"})
	r.SetArchived(id, true)

	re := newTestRegistry(t, dir)
	old := re.List()[0]
	if !old.Archived {
		t.Fatal("归档应跨重启保留")
	}
	got, err := re.Establish(19010, nil, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Archived || !got.Favorite || !slices.Equal(got.Tags, []string{"常用"}) || got.ID != old.ID {
		t.Fatalf("重连应取消归档并保留收藏与标签：%+v", got)
	}
	if len(re.List()) != 1 {
		t.Fatal("复用条目不应新增一行")
	}
	re.ShutdownAll()
}

// 移除记录后不应再出现在落盘状态中。
func Test移除的记录不再落盘(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	ins := insertRunning(r, runningTunnel(19012, nowText()), spawnDummy(t))
	if err := r.Remove(ins.ID); err != nil {
		t.Fatal(err)
	}
	if len(newTestRegistry(t, dir).List()) != 0 {
		t.Fatal("移除的记录不应再落盘")
	}
	if err := r.Remove(ins.ID); KindOf(err) != ErrTunnelNotFound {
		t.Fatal("重复移除应报不存在")
	}
}

// ---- 建立路径：用假引擎走与 cloudflared 相同的 stderr 解析 ----

func Test建立隧道能取到链接与指标端口(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	tun, err := r.Create(3000, ptr("dev"), ptr(uint32(30)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.ShutdownAll()
	if tun.PublicURL == nil || *tun.PublicURL != "https://fake-quick-tunnel.trycloudflare.com" {
		t.Fatalf("链接错误：%v", tun.PublicURL)
	}
	if tun.ExpiresAt == nil {
		t.Fatal("给了定时应带到期时刻")
	}
	r.mu.Lock()
	mp := r.entries[tun.ID].proc.metricsPort
	r.mu.Unlock()
	if mp != 55216 {
		t.Fatalf("指标端口错误：%d", mp)
	}
	if _, err := r.Create(3000, nil, nil); KindOf(err) != ErrPortAlreadyMapped {
		t.Fatalf("同端口重复映射应被拒：%v", err)
	}
}

func Test端口没有服务时拒绝建立(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	r.isListening = func(uint16) bool { return false }
	if _, err := r.Create(3000, nil, nil); KindOf(err) != ErrPortNotListening {
		t.Fatalf("got %v", err)
	}
}

// 失败的条目留在列表里写明原因：建立一开始就占了位，失败后转失败态、可一键重试，而不是静默消失。
func Test引擎没给链接就退出时报启动失败并留下失败态(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	r.provider = fakeProvider{mode: "exit-early"}
	if _, err := r.Create(3000, nil, nil); KindOf(err) != ErrSpawnFailed {
		t.Fatalf("got %v", err)
	}
	list := r.List()
	if len(list) != 1 || list[0].Status.Kind != StatusFailed || !strings.Contains(list[0].Status.Message, "未输出公网链接") {
		t.Fatalf("失败应留下失败态并写明原因：%+v", list)
	}
	if r.Counts().TotalCreated != 0 || r.Counts().Active != 0 {
		t.Fatalf("失败不计入累计与活跃：%+v", r.Counts())
	}
}

func Test恢复失败的条目留在列表并标注原因(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	id := addStopped(r, 3000, "2026-01-01T00:00:00Z")
	r.SetAutoStart(id, true)
	r.isListening = func(uint16) bool { return false }

	out := r.Restore()
	if len(out) != 1 || out[0].OK || out[0].Error == nil {
		t.Fatalf("got %+v", out)
	}
	if r.List()[0].Status.Kind != StatusFailed {
		t.Fatal("失败的条目应标注失败态")
	}
}

func Test找不到引擎时报未安装(t *testing.T) {
	SetSidecar("")
	t.Setenv("PATH", t.TempDir())
	_, err := Cloudflared{}.Spawn(context.Background(), 3000)
	if KindOf(err) != ErrEngineMissing {
		t.Fatalf("got %v", err)
	}
}
