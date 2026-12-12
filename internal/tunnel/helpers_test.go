package tunnel

// 测试辅助：测试二进制按环境变量把自己当成别的程序再启动一次，
// 用来代替 cloudflared、充当被强杀的父进程等。不依赖本机装了 node / sleep。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/Zker67/easy-port/internal/store"
)

const helperEnv = "EASY_PORT_TEST_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "":
		os.Exit(m.Run())
	case "sleep":
		// 长睡的子进程，代替 cloudflared
		time.Sleep(10 * time.Minute)
	case "fake-engine":
		// 按 cloudflared 的真实输出顺序：先链接，后指标端口，然后一直活着
		fmt.Fprintln(os.Stderr, "INF Requesting new quick Tunnel on trycloudflare.com...")
		fmt.Fprintln(os.Stderr, "INF |  https://fake-quick-tunnel.trycloudflare.com  |")
		fmt.Fprintln(os.Stderr, "INF Starting metrics server on 127.0.0.1:55216/metrics")
		time.Sleep(10 * time.Minute)
	case "fake-named":
		// 按 Named Tunnel 的真实输出：没有链接，连上边缘后打印 Registered tunnel connection。
		// 运行 Token 必须经环境变量到达，命令行里不该有它
		if os.Getenv("TUNNEL_TOKEN") == "" {
			fmt.Fprintln(os.Stderr, "ERR no token")
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "INF Starting tunnel tunnelID=00000000-0000-0000-0000-000000000000")
		fmt.Fprintln(os.Stderr, "INF Starting metrics server on 127.0.0.1:55217/metrics")
		fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0 event=0 protocol=quic")
		time.Sleep(10 * time.Minute)
	case "exit-early":
		fmt.Fprintln(os.Stderr, "ERR failed to start")
		os.Exit(1)
	case "slow-engine":
		// 迟迟不给链接，给测试留出「建立中」的窗口去取消或并发再建
		time.Sleep(10 * time.Minute)
	case "job-probe":
		// 起一个长睡的子进程并绑进 Job，打印其 pid 后挂起，等测试从外部强杀本进程
		child := helperCommand("sleep")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		AssignJob(child.Process.Pid)
		fmt.Println(child.Process.Pid)
		time.Sleep(2 * time.Minute)
	}
	os.Exit(0)
}

// helperCommand 返回以指定模式启动测试二进制自身的命令。
func helperCommand(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), helperEnv+"="+mode)
	hideWindow(cmd)
	return cmd
}

// spawnDummy 拉起一个长睡的子进程，包装成 Spawned 交给注册表。
func spawnDummy(t *testing.T) *Spawned {
	t.Helper()
	cmd := helperCommand("sleep")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	return &Spawned{Cmd: cmd, PublicURL: "https://placeholder.trycloudflare.com"}
}

// fakeProvider 用测试二进制假扮引擎，走与真实 cloudflared 相同的 spawnProgram 路径。
type fakeProvider struct{ mode, namedMode string }

func (f fakeProvider) Spawn(ctx context.Context, _ uint16) (*Spawned, error) {
	mode := f.mode
	if mode == "" {
		mode = "fake-engine"
	}
	return spawnCmd(ctx, helperCommand(mode))
}

// SpawnNamed 用假引擎走与真实 SpawnNamed 相同的就绪判定；token 照真实方式经环境变量传入。
func (f fakeProvider) SpawnNamed(ctx context.Context, token, hostname string) (*Spawned, error) {
	mode := f.namedMode
	if mode == "" {
		mode = "fake-named"
	}
	cmd := helperCommand(mode)
	cmd.Env = append(cmd.Env, "TUNNEL_TOKEN="+token)
	return spawnNamedCmd(ctx, cmd, hostname)
}

// insertRunning 直接登记一条运行中的隧道，不经建立流程。
// 给只关心「已经在运行」之后行为（崩溃、断开、定时、归档）的测试用。
func insertRunning(r *Registry, t Tunnel, sp *Spawned) Tunnel {
	p := &process{cmd: sp.Cmd, metricsPort: sp.MetricsPort}
	r.mu.Lock()
	r.totalCreated++
	r.entries[t.ID] = &entry{tunnel: t, proc: p}
	r.mu.Unlock()
	r.watch(t.ID, p)
	r.persist()
	return t
}

func (fakeProvider) CheckEngine() EngineStatus { return EngineStatus{Engine: "fake"} }

// newTestRegistry 构造一个落盘到临时目录、不探测真实网络的注册表。
func newTestRegistry(t *testing.T, dir string) *Registry {
	t.Helper()
	r, _ := NewRegistry(store.InDir(dir), fakeProvider{})
	r.isListening = func(uint16) bool { return true }
	r.probeSite = func(uint16) *SiteInfo { return nil }
	return r
}

func runningTunnel(port uint16, createdAt string) Tunnel {
	u := "https://example.trycloudflare.com"
	l := "it"
	return Tunnel{ID: newID(), Port: port, Label: &l, PublicURL: &u, Status: Running, CreatedAt: createdAt, Tags: []string{}}
}

// addStopped 直接塞一条已断开的记录，不拉进程。
func addStopped(r *Registry, port uint16, createdAt string) string {
	t := runningTunnel(port, createdAt)
	t.Status = Stopped
	t.PublicURL = nil
	r.mu.Lock()
	r.entries[t.ID] = &entry{tunnel: t}
	r.mu.Unlock()
	return t.ID
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return cond()
}

func itoa(n int) string { return strconv.Itoa(n) }
