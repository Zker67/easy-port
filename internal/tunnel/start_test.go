package tunnel

// 建立流程：同端口互斥、建立中占位与取消、后台建立。
// 用测试二进制假扮 cloudflared，走与真实引擎相同的 spawnWith 路径。

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zker67/easy-port/internal/store"
)

// recordingProvider 记下每次拉起的进程，测试据此确认进程数与是否已被回收。
type recordingProvider struct {
	mode string
	mu   sync.Mutex
	cmds []*exec.Cmd
}

func (p *recordingProvider) Spawn(ctx context.Context, _ uint16) (*Spawned, error) {
	cmd := helperCommand(p.mode)
	p.mu.Lock()
	p.cmds = append(p.cmds, cmd)
	p.mu.Unlock()
	return spawnCmd(ctx, cmd)
}

func (p *recordingProvider) SpawnNamed(context.Context, string, string) (*Spawned, error) {
	return nil, errors.New("测试不走自有域名")
}

func (p *recordingProvider) CheckEngine() EngineStatus { return EngineStatus{Engine: "fake"} }

func (p *recordingProvider) spawned() []*exec.Cmd {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*exec.Cmd(nil), p.cmds...)
}

// reaped 报告进程是否已退出并被 Wait 回收。
func reaped(cmd *exec.Cmd) bool { return cmd.ProcessState != nil }

// startingID 等到列表里出现建立中的条目，返回其 id。
func startingID(t *testing.T, r *Registry) string {
	t.Helper()
	var id string
	ok := waitFor(t, 5*time.Second, func() bool {
		for _, x := range r.List() {
			if x.Status.Kind == StatusStarting {
				id = x.ID
				return true
			}
		}
		return false
	})
	if !ok {
		t.Fatal("等不到建立中的条目")
	}
	return id
}

// 桌面重连、Web 控制台、启动时自动重连可能同时对同一端口发起建立：
// 只能起一个 cloudflared，其余请求被拒，不能留下界面上看不见的孤儿进程。
func Test同端口并发建立只会起一个进程(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	p := &recordingProvider{mode: "fake-engine"}
	r.provider = p
	defer r.ShutdownAll()
	id := addStopped(r, 3000, "2026-01-01T00:00:00Z")

	const n = 8
	var (
		wg      sync.WaitGroup
		gate    = make(chan struct{})
		success atomic.Int32
		errs    = make(chan error, n)
	)
	for i := range n {
		wg.Go(func() {
			<-gate
			var err error
			if i%2 == 0 {
				_, err = r.Establish(3000, nil, id) // 复用已有条目：重连、Web 控制台、自动重连
			} else {
				_, err = r.Create(3000, nil, nil) // 桌面输入条：按端口找条目
			}
			if err == nil {
				success.Add(1)
			} else {
				errs <- err
			}
		})
	}
	close(gate)
	wg.Wait()
	close(errs)

	if got := success.Load(); got != 1 {
		t.Fatalf("应只有 1 次成功，实际 %d", got)
	}
	for err := range errs {
		if k := KindOf(err); k != ErrStarting && k != ErrPortAlreadyMapped {
			t.Fatalf("其余请求应因端口已占用被拒，得到：%v", err)
		}
	}
	if got := len(p.spawned()); got != 1 {
		t.Fatalf("应只拉起 1 个进程，实际 %d", got)
	}
	if len(r.List()) != 1 || r.Counts().Active != 1 {
		t.Fatalf("应只有一条活跃记录：%+v", r.List())
	}
}

// 建立中的条目会出现在列表里；此时断开就是取消：进程被回收，建立方拿到 ErrCancelled。
func Test建立中断开会取消并回收进程(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	p := &recordingProvider{mode: "slow-engine"}
	r.provider = p
	done := make(chan error, 1)
	go func() {
		_, err := r.Establish(3000, ptr("dev"), "")
		done <- err
	}()

	id := startingID(t, r)
	if r.Counts().Active != 1 {
		t.Fatal("建立中也算活跃，侧栏计数要能看到")
	}
	if err := r.Stop(id); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if KindOf(err) != ErrCancelled {
			t.Fatalf("取消后应返回 ErrCancelled，得到 %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消后建立方没有返回")
	}
	cmds := p.spawned()
	if len(cmds) != 1 || !reaped(cmds[0]) {
		t.Fatal("取消后子进程必须已被回收")
	}
	got := r.List()[0]
	if got.Status.Kind != StatusStopped || got.PublicURL != nil {
		t.Fatalf("取消后应为已断开：%+v", got)
	}
	// 取消不是失败：不计入累计，也能马上重新建立
	if r.Counts().TotalCreated != 0 {
		t.Fatal("取消的建立不计入累计")
	}
}

// 建立中删除记录：进程同样要回收，记录不再落盘。
func Test建立中删除记录会回收进程(t *testing.T) {
	dir := t.TempDir()
	r := newTestRegistry(t, dir)
	p := &recordingProvider{mode: "slow-engine"}
	r.provider = p
	done := make(chan error, 1)
	go func() {
		_, err := r.Establish(3000, nil, "")
		done <- err
	}()

	if err := r.Remove(startingID(t, r)); err != nil {
		t.Fatal(err)
	}
	if err := <-done; KindOf(err) != ErrCancelled {
		t.Fatalf("got %v", err)
	}
	if cmds := p.spawned(); len(cmds) != 1 || !reaped(cmds[0]) {
		t.Fatal("删除后子进程必须已被回收")
	}
	if len(r.List()) != 0 || len(newTestRegistry(t, dir).List()) != 0 {
		t.Fatal("删除的记录不应再出现或落盘")
	}
}

// 应用退出时还在建立中的，也要回收进程（不变量 5）。
func Test退出时建立中的进程也会被回收(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	p := &recordingProvider{mode: "slow-engine"}
	r.provider = p
	done := make(chan error, 1)
	go func() {
		_, err := r.Establish(3000, nil, "")
		done <- err
	}()
	startingID(t, r)

	r.ShutdownAll()
	if err := <-done; KindOf(err) != ErrCancelled {
		t.Fatalf("got %v", err)
	}
	if cmds := p.spawned(); len(cmds) != 1 || !reaped(cmds[0]) {
		t.Fatal("退出后子进程必须已被回收")
	}
}

// 桌面「映射」按钮：立即拿到建立中的条目，随后在后台转为运行中，定时关闭在成功后生效。
func Test后台建立立即返回建立中随后转为运行(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	defer r.ShutdownAll()
	tun, err := r.CreateInBackground(3000, ptr("dev"), ptr(uint32(30)))
	if err != nil {
		t.Fatal(err)
	}
	if tun.Status.Kind != StatusStarting || tun.PublicURL != nil || tun.ID == "" {
		t.Fatalf("应立即返回建立中的条目：%+v", tun)
	}
	ok := waitFor(t, 5*time.Second, func() bool {
		x := r.get(tun.ID)
		return x.Status.Kind == StatusRunning && x.ExpiresAt != nil
	})
	if !ok {
		t.Fatalf("应转为运行中并带上定时：%+v", r.get(tun.ID))
	}
	if u := r.get(tun.ID).PublicURL; u == nil || *u != "https://fake-quick-tunnel.trycloudflare.com" {
		t.Fatalf("链接错误：%v", u)
	}
	if _, err := r.CreateInBackground(3000, nil, nil); KindOf(err) != ErrPortAlreadyMapped {
		t.Fatalf("运行中的端口再建应被拒：%v", err)
	}
}

func Test后台建立失败时条目转为失败态(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	r.provider = fakeProvider{mode: "exit-early"}
	tun, err := r.CreateInBackground(3000, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !waitFor(t, 5*time.Second, func() bool { return r.get(tun.ID).Status.Kind == StatusFailed }) {
		t.Fatalf("应转为失败态：%+v", r.get(tun.ID))
	}
	// 校验类错误仍同步返回、不留条目
	r.isListening = func(uint16) bool { return false }
	if _, err := r.CreateInBackground(4000, nil, nil); KindOf(err) != ErrPortNotListening {
		t.Fatalf("got %v", err)
	}
	if len(r.List()) != 1 {
		t.Fatal("没通过校验的不应留下条目")
	}
}

// 正在建立的同一端口再点一次，提示「正在建立」而不是「已在映射」。
func Test建立中的端口再建提示正在建立(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	r.provider = fakeProvider{mode: "slow-engine"}
	defer r.ShutdownAll()
	if _, err := r.CreateInBackground(3000, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateInBackground(3000, nil, nil); KindOf(err) != ErrStarting {
		t.Fatalf("got %v", err)
	}
}

// stubDomains 只为让「已配置 Token」的前置检查通过；绑定本身不应被调用。
type stubDomains struct{}

func (stubDomains) Configured() bool          { return true }
func (stubDomains) Zones() ([]Zone, error)    { return nil, nil }
func (stubDomains) Unbind(store.Domain) error { return nil }
func (stubDomains) RunToken(store.Domain) (string, error) {
	return "", errors.New("测试不该走到这里")
}
func (stubDomains) Bind(string, string, uint16) (store.Domain, error) {
	return store.Domain{}, errors.New("建立中不该开始绑定")
}

// 建立中改绑域名会让云端配置与正在拉起的进程对不上，必须拒绝。
func Test建立中不能绑定域名(t *testing.T) {
	r := newTestRegistry(t, t.TempDir())
	r.provider = fakeProvider{mode: "slow-engine"}
	r.SetDomains(stubDomains{})
	defer r.ShutdownAll()
	tun, err := r.CreateInBackground(3000, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.BindDomain(tun.ID, "zone", "demo"); KindOf(err) != ErrStarting {
		t.Fatalf("got %v", err)
	}
}
