package web

// 控制台的配置、运行态与生命周期。
//
// 特别端口刻意**不进 tunnel.Registry**：注册表的每个方法都是为
// 「用户的映射」写的（计数、归档、标签、分区），把控制台混进去会让每个
// 消费方都长出「除非它是特别的」判断，这种散落的例外分支正是 bug 的温床。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

// DefaultPort 是默认监听端口。选一个不常用的，减少与用户既有服务撞车的概率。
const DefaultPort uint16 = 17650

// StatusKind 是控制台运行状态的种类。
type StatusKind string

const (
	StatusStopped  StatusKind = "stopped"
	StatusStarting StatusKind = "starting"
	StatusRunning  StatusKind = "running"
	StatusFailed   StatusKind = "failed"
)

// Status 是控制台运行状态，JSON 形如 {"kind":"failed","message":"…"}。
type Status struct {
	Kind    StatusKind `json:"kind"`
	Message string     `json:"message,omitempty"`
}

// View 是回传给桌面端的视图。
//
// **刻意不含 token 哈希**：前端没有任何理由拿到它。
type View struct {
	Port  uint16  `json:"port"`
	Label *string `json:"label"`
	// HasToken：是否已设置 token。开启前必须为 true。
	HasToken bool   `json:"hasToken"`
	Status   Status `json:"status"`
	// PublicURL 仅运行时非空。**不落盘**（不变量 6）。
	PublicURL *string `json:"publicUrl"`
	AutoStart bool    `json:"autoStart"`
}

// consoleTunnel 是控制台自己的隧道进程。
type consoleTunnel struct {
	sp *tunnel.Spawned
	// expected 在主动关闭前置位，监视 goroutine 据此区分「关掉」与「崩了」。
	expected atomic.Bool
}

// Console 是控制台的完整状态。
type Console struct {
	mu        sync.Mutex
	port      uint16
	label     *string
	tokenHash *string
	autoStart bool
	status    Status
	publicURL *string
	server    *runningServer
	tun       *consoleTunnel

	// Auth 是会话与限速。自带锁，与配置分开：HTTP 请求会高频读它，
	// 不该和「改端口」这类低频操作抢同一把锁。
	Auth *AuthState
}

// NewConsole 从落盘状态恢复配置（不自动开启，开启由上层按 autoStart 决定）。
func NewConsole(p store.WebConsole) *Console {
	c := &Console{
		port:      DefaultPort,
		label:     p.Label,
		tokenHash: p.TokenHash,
		autoStart: p.AutoStart,
		status:    Status{Kind: StatusStopped},
		Auth:      NewAuthState(),
	}
	if p.Port != nil && *p.Port != 0 {
		c.port = *p.Port
	}
	return c
}

// Snapshot 返回可持久化部分；publicUrl 与 status 是运行态，不落盘。
func (c *Console) Snapshot() store.WebConsole {
	c.mu.Lock()
	defer c.mu.Unlock()
	port := c.port
	return store.WebConsole{Port: &port, Label: c.label, TokenHash: c.tokenHash, AutoStart: c.autoStart}
}

// View 返回桌面端视图。
func (c *Console) View() View {
	c.mu.Lock()
	defer c.mu.Unlock()
	return View{
		Port: c.port, Label: c.label, HasToken: c.tokenHash != nil,
		Status: c.status, PublicURL: c.publicURL, AutoStart: c.autoStart,
	}
}

// Port 返回当前配置的监听端口。
func (c *Console) Port() uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.port
}

// IsRunning 报告控制台是否在运行（含启动中）。
func (c *Console) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status.Kind == StatusRunning || c.status.Kind == StatusStarting
}

// TokenHash 取 token 哈希用于校验。只在鉴权路径内部使用。
func (c *Console) TokenHash() *string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokenHash
}

// SetPort 改监听端口。运行中不允许改——换端口意味着换 URL，
// 得先停再开，隐式重启会让用户措手不及。
func (c *Console) SetPort(port uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.Kind == StatusRunning || c.status.Kind == StatusStarting {
		return errors.New("请先关闭控制台再修改端口")
	}
	c.port = port
	return nil
}

// SetLabel 改备注；空白收敛为无备注。
func (c *Console) SetLabel(label *string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.label = nil
	if label != nil {
		if s := strings.TrimSpace(*label); s != "" {
			c.label = &s
		}
	}
}

// SetAutoStart 设置开机是否自动开启。
func (c *Console) SetAutoStart(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.autoStart = on
}

// SetTokenHash 写入新 token 的哈希，并作废所有已有会话。
//
// 作废会话是**必须**的：否则旧设备仍持有有效 cookie，换 token 形同虚设。
func (c *Console) SetTokenHash(hash string) {
	c.mu.Lock()
	c.tokenHash = &hash
	c.mu.Unlock()
	c.Auth.RevokeAll()
}

// setStatus 改状态；离开运行态时清掉链接，留着会显示一条打不开的死链。
func (c *Console) setStatus(s Status) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setStatusLocked(s)
}

func (c *Console) setStatusLocked(s Status) {
	if s.Kind != StatusRunning {
		c.publicURL = nil
	}
	c.status = s
}

// Service 把控制台、注册表与引擎组合成桌面端可调用的操作。
//
// 这些操作**只在桌面端可用**：Web 端不能改控制台自身的配置
// （端口 / token / 自启），否则攻破一次即可把 token 改成攻击者的，永久驻留。
type Service struct {
	Console  *Console
	registry *tunnel.Registry
	provider tunnel.Provider
	assets   fs.FS
	// startMu 串行化开启 / 关闭，避免并发点击起两个服务。
	startMu sync.Mutex
}

// NewService 组装控制台服务；assets 是 Web 端构建产物（dist-web/ 的内容）。
func NewService(registry *tunnel.Registry, provider tunnel.Provider, assets fs.FS) *Service {
	return &Service{
		Console:  NewConsole(registry.WebSnapshot()),
		registry: registry,
		provider: provider,
		assets:   assets,
	}
}

// persist 配置变更后立即落盘。与隧道配置共用一个 state.json，
// 因此交给注册表统一写入，否则两边各写各的会互相覆盖。
func (s *Service) persist() { s.registry.SetWebSnapshot(s.Console.Snapshot()) }

// SetPort 改监听端口；与已有映射撞端口会被拒。
func (s *Service) SetPort(port uint16) error {
	if port == 0 {
		return errors.New("端口需在 1–65535 之间")
	}
	// 与普通映射撞端口会让两者互相踩，开启前就拦下比开启后报错好
	if s.registry.FindByPort(port) != "" {
		return fmt.Errorf("端口 %d 已被一条映射占用，请换一个", port)
	}
	if err := s.Console.SetPort(port); err != nil {
		return err
	}
	s.persist()
	return nil
}

// SetLabel 改备注。
func (s *Service) SetLabel(label *string) {
	s.Console.SetLabel(label)
	s.persist()
}

// SetAutoStart 设置开机是否自动开启。**默认关闭**。
func (s *Service) SetAutoStart(on bool) {
	s.Console.SetAutoStart(on)
	s.persist()
}

// RegenerateToken 生成新 token，**明文只在此刻返回一次**。
//
// 之后只存哈希，无法再查看，只能重新生成。同时作废所有已有会话。
func (s *Service) RegenerateToken() (string, error) {
	token, err := GenerateSecret()
	if err != nil {
		return "", err
	}
	hash, err := HashToken(token)
	if err != nil {
		return "", err
	}
	s.Console.SetTokenHash(hash)
	s.persist()
	return token, nil
}

// Start 开启控制台：起 HTTP 服务 → 建立隧道。
func (s *Service) Start() (View, error) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	c := s.Console
	if c.IsRunning() {
		return View{}, errors.New("控制台已在运行")
	}
	// 没有 token 就开启，等于把控制面裸奔在公网上
	if c.TokenHash() == nil {
		return View{}, errors.New("请先生成访问 token，再开启控制台")
	}
	port := c.Port()
	c.setStatus(Status{Kind: StatusStarting})

	srv, err := serve(port, NewHandler(c, s.registry, s.assets))
	if err != nil {
		c.setStatus(Status{Kind: StatusFailed, Message: err.Error()})
		return View{}, err
	}
	c.mu.Lock()
	c.server = srv
	c.mu.Unlock()

	sp, err := s.provider.Spawn(context.Background(), port)
	if err != nil {
		// 隧道建立失败时必须把刚起的服务停掉，
		// 否则会留下一个「监听着但外部访问不到」的半死状态
		msg := err.Error()
		s.shutdown()
		c.setStatus(Status{Kind: StatusFailed, Message: msg})
		return View{}, errors.New(msg)
	}
	ct := &consoleTunnel{sp: sp}
	c.mu.Lock()
	c.tun = ct
	u := sp.PublicURL
	c.publicURL = &u
	c.status = Status{Kind: StatusRunning}
	c.mu.Unlock()
	s.watch(ct)
	return c.View(), nil
}

// watch 监视控制台隧道的子进程。
//
// 隧道死了但 HTTP 服务还活着，会留下一个「本机监听着、外部访问不到」的
// 半死状态——用户看到「运行中」却打不开。因此在隧道意外退出时
// **主动把服务一并停掉**，状态转失败。
func (s *Service) watch(ct *consoleTunnel) {
	go func() {
		ct.sp.Cmd.Wait()
		if ct.expected.Load() {
			return // 主动关闭，Stop 路径已处理好一切
		}
		s.startMu.Lock()
		defer s.startMu.Unlock()
		s.Console.mu.Lock()
		current := s.Console.tun == ct
		s.Console.mu.Unlock()
		if !current {
			return
		}
		s.shutdown()
		s.Console.setStatus(Status{Kind: StatusFailed, Message: "隧道进程意外退出，控制台已停止。重新开启即可"})
	}()
}

// Restore 启动时按 autoStart 决定是否自动开启，返回是否真的开了。
//
// 失败只记录不抛错——控制台起不来不该阻断整个应用。
func (s *Service) Restore() bool {
	c := s.Console
	c.mu.Lock()
	want := c.autoStart && c.tokenHash != nil
	c.mu.Unlock()
	if !want {
		return false
	}
	if _, err := s.Start(); err != nil {
		log.Printf("[easy-port] Web 控制台自动开启失败：%v", err)
		return false
	}
	return true
}

// Stop 停服 + 杀隧道 + 作废会话。
func (s *Service) Stop() {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.shutdown()
	s.Console.setStatus(Status{Kind: StatusStopped})
}

// Shutdown 是应用退出时的清理入口。控制台的隧道不在注册表里，
// ShutdownAll 收不到它，漏掉这一步会在退出后留下孤儿 cloudflared（不变量 5）。
func (s *Service) Shutdown() { s.Stop() }

// shutdown 关闭控制台：停服 + 杀隧道 + 作废会话。三条关闭路径共用
// （用户手动、应用退出、隧道崩溃）。取出即置空：重复调用不会重复杀。
// 调用方须持有 startMu。
func (s *Service) shutdown() {
	c := s.Console
	c.mu.Lock()
	srv, ct := c.server, c.tun
	c.server, c.tun = nil, nil
	c.mu.Unlock()

	if ct != nil {
		ct.expected.Store(true)
		ct.sp.Cmd.Process.Kill()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if err := srv.http.Shutdown(ctx); err != nil {
			srv.http.Close()
		}
		cancel()
		// Shutdown 只关 Serve 已登记的 listener；Serve 在另一个 goroutine 里，
		// 刚起就关时可能还没登记，端口会晚一拍才释放。这里自己再关一次，保证返回时端口已空出。
		srv.ln.Close()
	}
	c.Auth.RevokeAll()
}

// runningServer 是正在运行的内嵌服务及其 listener。
type runningServer struct {
	http *http.Server
	ln   net.Listener
}

// serve 在 127.0.0.1:port 上起服务。
//
// 只监听 127.0.0.1：对外暴露完全交给 cloudflared，
// 绑 0.0.0.0 会让同局域网的任何人都能直接摸到控制台。
func serve(port uint16, h http.Handler) (*runningServer, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port))))
	if err != nil {
		return nil, fmt.Errorf("无法监听本机 %d 端口：%v。换一个端口再试", port, err)
	}
	return &runningServer{http: ServeOn(ln, h), ln: ln}, nil
}

// ServeOn 在已绑定的 listener 上起服务。供测试用端口 0 拿系统分配的空闲端口——
// 「先 bind 探测端口再关掉重来」有竞态，换个进程可能抢先占用。
func ServeOn(ln net.Listener, h http.Handler) *http.Server {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[easy-port] Web 控制台服务退出：%v", err)
		}
	}()
	return srv
}
