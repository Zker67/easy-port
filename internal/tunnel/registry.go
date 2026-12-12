package tunnel

// 活跃隧道注册表：进程句柄的唯一持有者，也是计数的唯一来源。
//
// 见 AGENTS.md 不变量 5：所有 spawn 必须经由本注册表登记，
// 保证应用退出时能遍历清理，不留孤儿 cloudflared 进程。
//
// 进程监视：每条隧道起一个 goroutine 等 cmd.Wait()，进程退出后回写状态；
// 用户主动 stop / remove 会先置 expected 标记，监视 goroutine 据此区分
// 「正常断开」与「意外崩溃」。Go 的 Process.Kill 与 Wait 可并发调用，
// 因此不需要「存 pid 再发系统信号」的绕法。

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zker67/easy-port/internal/store"
)

// MaxTagsPerTunnel 是单条映射的标签数量上限。
//
// 存在上限只为防止误操作把卡片撑爆（例如粘贴一整段文本）；
// 正常分类用途下 5 个已经足够。
const MaxTagsPerTunnel = 5

// timeLayout 是固定宽度的 RFC 3339：创建时间要按字符串排序，
// 可变长的纳秒部分会让字典序与时间顺序不一致。
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Counts 是计数快照，前端只读展示，不在 UI 层维护第二份。
type Counts struct {
	// Active 是当前活跃（starting + running）数量。
	Active uint32 `json:"active"`
	// TotalCreated 是历史累计创建成功的数量（跨重启累加，来自落盘状态）。
	TotalCreated uint64 `json:"totalCreated"`
}

// RestoreOutcome 是单条自动重建的结果。
type RestoreOutcome struct {
	Port uint16 `json:"port"`
	OK   bool   `json:"ok"`
	// Error 是失败原因，成功时为 nil。
	Error *string `json:"error"`
}

// process 是正在运行的进程及其「预期退出」标记。
type process struct {
	cmd *exec.Cmd
	// expected 由 stop / remove / shutdown 在杀进程前置位，供监视 goroutine 区分退出原因。
	expected atomic.Bool
	// metricsPort 随进程存亡：进程没了端口也就没了，所以放在这里而不是 entry。
	metricsPort uint16
}

// kill 先置预期退出标记再终止进程，避免监视 goroutine 误报为崩溃。
func (p *process) kill() {
	p.expected.Store(true)
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
}

type entry struct {
	tunnel Tunnel
	// proc 为 nil 时条目保留记录但不再持有进程（stopped / failed）。
	proc *process
	// autoStart：下次启动时是否自动重建。
	autoStart bool
	// expiry 是定时关闭的计时器；expiryGen 每次改期 / 作废都递增，
	// 计时器触发时核对代数，旧计时器到点不会误杀重建后的同 id 隧道。
	expiry    *time.Timer
	expiryGen uint64
	// domain 是绑定的自有域名，nil 为随机链接。tunnel.Hostname 是它的对外投影。
	domain *store.Domain
	// busy：正在绑定 / 解绑 / 删除云端资源。期间不允许再建立、删除或改绑，
	// 否则网络调用回来时条目可能已面目全非。
	busy bool
	// attempt 是进行中的建立，只在 starting 期间非 nil。
	// 停止、删除、标失败、退出都经 abortStart 取消它；complete 回来发现条目上的
	// attempt 已不是自己，就知道这次建立作废了，自己回收刚拉起的进程。
	attempt *attempt
}

// attempt 是一次建立：begin 放下占位时创建，complete 收尾时清掉。
// 指针本身就是身份——条目被复用、重新建立后，旧的 attempt 不会被误认。
type attempt struct {
	id     string
	port   uint16
	domain *store.Domain
	ctx    context.Context
	cancel context.CancelFunc
}

// abortStart 取消进行中的建立（若有）。调用方持有 r.mu。
func (e *entry) abortStart() {
	if e.attempt != nil {
		e.attempt.cancel()
		e.attempt = nil
	}
}

// cancelExpiry 作废定时器。stop、remove、崩溃、复用条目四条路径都必须调用。
func (e *entry) cancelExpiry() {
	if e.expiry != nil {
		e.expiry.Stop()
		e.expiry = nil
	}
	e.expiryGen++
	e.tunnel.ExpiresAt = nil
}

// Registry 是隧道注册表。
type Registry struct {
	mu           sync.Mutex
	entries      map[string]*entry
	totalCreated uint64
	// web 是 Web 控制台的落盘配置。注册表不管理它，只是在重写整个 state.json 时
	// 原样带上，避免把别人的那一段抹掉。由上层通过 SetWebSnapshot 更新。
	web store.WebConsole
	// prefs 是应用级偏好，与 web 同理：只为重写 state.json 时原样带上。
	prefs store.Prefs
	// cloudflare 是自有域名的账号配置（加密的 Token），与 web 同理。
	cloudflare store.Cloudflare
	// domains 是自有域名能力，nil 表示未接入（见 domain.go）。
	domains Domains

	// saveMu 串行化落盘，保证后取的快照后写，不会被旧快照覆盖。
	saveMu sync.Mutex
	store  *store.Store

	provider Provider
	// isListening 与 probeSite 可替换，便于测试不依赖真实网络服务。
	isListening func(port uint16) bool
	probeSite   func(port uint16) *SiteInfo
}

// NewRegistry 用落盘状态构造：恢复历史累计计数与隧道条目（条目均为已断开态）。
//
// 返回读取过程中的告警（若有，否则为空串），由上层转达用户。
func NewRegistry(s *store.Store, p Provider) (*Registry, string) {
	st, warning := s.Load()
	r := &Registry{
		entries:      make(map[string]*entry, len(st.Tunnels)),
		totalCreated: st.TotalCreated,
		web:          st.Web,
		prefs:        st.Prefs,
		cloudflare:   st.Cloudflare,
		store:        s,
		provider:     p,
		isListening:  isPortListening,
		probeSite:    ProbeSite,
	}
	for i, pt := range st.Tunnels {
		id := newID()
		r.entries[id] = &entry{
			tunnel: Tunnel{
				ID:    id,
				Port:  pt.Port,
				Label: pt.Label,
				// 链接不可恢复：旧域名随进程退出即失效。
				Status: Stopped,
				// 无原始时间戳，用序号占位保持列表顺序稳定。
				CreatedAt: fmt.Sprintf("restored-%04d", i),
				Archived:  pt.Archived,
				Favorite:  pt.Favorite,
				// 沿用上次探测结果，让列表启动即有名字可认；重新建立时再探测，不一致才覆盖。
				Site: pt.Site,
				Tags: slices.Clone(pt.Tags),
				// 自有域名重启后不变，断开态也显示出来
				Hostname: hostOf(pt.Domain),
			},
			autoStart: pt.AutoStart,
			domain:    pt.Domain,
		}
	}
	return r, warning
}

// newID 生成 UUID v4。
func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func nowText() string { return time.Now().UTC().Format(timeLayout) }

// isPortListening 探测本机端口是否有服务在监听。
//
// 只做提示性校验：连不上时给出更准确的错误，避免用户拿到一条打不开的链接。
// 127.0.0.1 与 ::1 都算（见 loopbackHost）。
func isPortListening(port uint16) bool { return loopbackHost(port) != "" }

// snapshotLocked 生成落盘快照。只取可持久化字段，链接与运行态一律不落盘。
func (r *Registry) snapshotLocked() store.State {
	items := make([]*entry, 0, len(r.entries))
	for _, e := range r.entries {
		items = append(items, e)
	}
	// map 迭代顺序不稳定，按创建时间排序保证落盘内容可预测。
	slices.SortFunc(items, func(a, b *entry) int { return strings.Compare(a.tunnel.CreatedAt, b.tunnel.CreatedAt) })

	st := store.State{
		Version:      store.Version,
		TotalCreated: r.totalCreated,
		Tunnels:      make([]store.Tunnel, 0, len(items)),
		// 注册表不拥有这一段，但 Save 会重写整个文件——
		// 必须原样带上，否则每次隧道变动都会把 Web 控制台的配置抹掉。
		Web:        r.web,
		Prefs:      r.prefs,
		Cloudflare: r.cloudflare,
	}
	for _, e := range items {
		st.Tunnels = append(st.Tunnels, store.Tunnel{
			Port:      e.tunnel.Port,
			Label:     e.tunnel.Label,
			AutoStart: e.autoStart,
			Archived:  e.tunnel.Archived,
			Favorite:  e.tunnel.Favorite,
			Site:      e.tunnel.Site,
			Tags:      slices.Clone(e.tunnel.Tags),
			Domain:    e.domain,
		})
	}
	return st
}

// persist 取快照并落盘。快照在锁内取，IO 在锁外做。
func (r *Registry) persist() {
	r.saveMu.Lock()
	defer r.saveMu.Unlock()
	r.mu.Lock()
	st := r.snapshotLocked()
	r.mu.Unlock()
	if err := r.store.Save(st); err != nil {
		// 保存失败不影响当前会话可用性，只记录。
		log.Printf("[easy-port] 保存配置失败：%v", err)
	}
}

// FindByPort 返回该端口已有记录（含已断开）的 id，没有则为空串。
//
// 用于复用恢复出来的条目，避免同一端口重连后出现两行。
func (r *Registry) FindByPort(port uint16) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, e := range r.entries {
		if e.tunnel.Port == port {
			return id
		}
	}
	return ""
}

// SetWebSnapshot 更新随快照一起落盘的 Web 控制台配置，并立即写盘。
//
// 存在的原因：Save 重写整个 state.json，两段配置必须由同一个写入者持有，
// 否则后写的一方会覆盖先写的一方。
func (r *Registry) SetWebSnapshot(w store.WebConsole) {
	r.mu.Lock()
	r.web = w
	r.mu.Unlock()
	r.persist()
}

// WebSnapshot 读回落盘的 Web 控制台配置，供启动时恢复。
func (r *Registry) WebSnapshot() store.WebConsole {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.web
}

// UpdatePrefs 修改随快照一起落盘的应用级偏好，并立即写盘。理由同 SetWebSnapshot。
func (r *Registry) UpdatePrefs(change func(*store.Prefs)) {
	r.mu.Lock()
	change(&r.prefs)
	r.mu.Unlock()
	r.persist()
}

// Prefs 读回落盘的应用级偏好。
func (r *Registry) Prefs() store.Prefs {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.prefs
}

// FindPortByID 按 id 取端口与备注。供 Web 控制台「开启已有映射」使用：
// 它只允许操作**已存在**的条目，不能凭端口号凭空新建。
func (r *Registry) FindPortByID(id string) (port uint16, label *string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return 0, nil, false
	}
	return e.tunnel.Port, e.tunnel.Label, true
}

// Establish 是建立隧道的共用路径：校验并占位（begin）→ 拉起并登记（complete），阻塞到结果出来。
//
// existingID 非空时复用既有条目（自动重连场景），避免同端口出现两行记录。
// Web 控制台的「开启已有映射」、启动时自动重连、域名重连都走这里——几条建立路径迟早会漂移，
// 而漏掉的很可能正是端口监听、同端口互斥这类校验。
func (r *Registry) Establish(port uint16, label *string, existingID string) (Tunnel, error) {
	a, err := r.begin(port, label, existingID)
	if err != nil {
		return Tunnel{}, err
	}
	return r.complete(a)
}

// Create 为指定本机端口创建一条公网映射，阻塞到建立完成。
//
// 该端口若已有历史记录（已断开），复用它而不是新增一行。
// expireMinutes 非 nil 且大于 0 时同时设定定时关闭；设定失败不回滚隧道。
func (r *Registry) Create(port uint16, label *string, expireMinutes *uint32) (Tunnel, error) {
	t, err := r.Establish(port, label, r.FindByPort(port))
	if err != nil {
		return Tunnel{}, err
	}
	if deadline := r.applyExpiry(t.ID, expireMinutes); deadline != nil {
		t.ExpiresAt = deadline
	}
	return t, nil
}

// CreateInBackground 与 Create 相同，但校验并占位后立即返回建立中的条目，cloudflared 在后台拉起。
//
// 桌面端的「映射」按钮用它：条目马上出现在列表里，等待期间可以取消（Stop）。
// 后台建立失败时原因写在条目的失败态上；被取消时由取消方写好状态。
func (r *Registry) CreateInBackground(port uint16, label *string, expireMinutes *uint32) (Tunnel, error) {
	a, err := r.begin(port, label, r.FindByPort(port))
	if err != nil {
		return Tunnel{}, err
	}
	go func() {
		if t, err := r.complete(a); err == nil {
			r.applyExpiry(t.ID, expireMinutes)
		}
	}()
	return r.get(a.id), nil
}

// applyExpiry 在建立成功后设定定时关闭，返回到期时刻；没要求或设定失败时返回 nil，不回滚隧道。
func (r *Registry) applyExpiry(id string, minutes *uint32) *string {
	if minutes == nil || *minutes == 0 {
		return nil
	}
	deadline, err := r.SetExpiry(id, minutes)
	if err != nil {
		log.Printf("[easy-port] 设定定时关闭失败：%v", err)
		return nil
	}
	return deadline
}

// begin 校验并占位：同一把锁里确认端口没有在建立或运行，并把条目置为 starting。
//
// 「检查」和「占位」必须在同一把锁里完成：以前是先查端口、等 cloudflared 拿到链接后才登记，
// 两个入口同时建立同一端口时都能通过检查，起两个 cloudflared，后登记的把前一个顶掉，
// 前一个就成了界面上看不见、断不掉、链接却仍能公网访问的孤儿进程。
func (r *Registry) begin(port uint16, label *string, existingID string) (*attempt, error) {
	if err := r.checkPortFree(port); err != nil {
		return nil, err
	}
	// 端口探测要几百毫秒，放在锁外；真正的互斥由下面锁内的再次检查保证。
	if !r.isListening(port) {
		return nil, &Error{Kind: ErrPortNotListening, Port: port}
	}

	r.mu.Lock()
	if err := r.portFreeLocked(port); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &attempt{port: port, ctx: ctx, cancel: cancel}
	if e, ok := r.entries[existingID]; ok && existingID != "" {
		if e.busy {
			r.mu.Unlock()
			cancel()
			return nil, newErr(ErrBusy)
		}
		// 复用旧条目：沿用其 id、创建时间、收藏、标签与自动重连设置——那些是用户意图，重连不该清掉。
		// 站点信息也先顶着，避免重连瞬间标题闪没；随后的探测不一致时会覆盖它。
		// 旧定时器必须作废，否则会在到点时误杀这条新隧道。
		e.cancelExpiry()
		e.tunnel.Label = label
		e.tunnel.Status = Starting
		e.tunnel.PublicURL = nil
		// 重新建立即视为「恢复到映射页」，必须取消归档，否则从历史恢复的映射会跑起来却看不见。
		e.tunnel.Archived = false
		// 绑定了自有域名的用它重连（链接不变）
		e.tunnel.Hostname = hostOf(e.domain)
		e.attempt = a
		a.id, a.domain = existingID, e.domain
	} else {
		t := Tunnel{
			ID:        newID(),
			Port:      port,
			Label:     label,
			Status:    Starting,
			CreatedAt: nowText(),
			Tags:      []string{},
		}
		r.entries[t.ID] = &entry{tunnel: t, attempt: a}
		a.id = t.ID
	}
	r.mu.Unlock()

	// 站点信息只读本机端口，等 cloudflared 的同时就去取，建立中的卡片也能认出是哪个服务。
	r.SpawnSiteProbe(a.id, port)
	r.persist()
	return a, nil
}

// checkPortFree 是 begin 的锁外预检：端口已在建立或运行时，先于端口探测报出更贴切的原因。
func (r *Registry) checkPortFree(port uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.portFreeLocked(port)
}

// portFreeLocked 报告端口能否开始建立，调用方持有 r.mu。
func (r *Registry) portFreeLocked(port uint16) error {
	for _, e := range r.entries {
		if e.tunnel.Port != port {
			continue
		}
		switch e.tunnel.Status.Kind {
		case StatusStarting:
			return &Error{Kind: ErrStarting, Port: port}
		case StatusRunning:
			return &Error{Kind: ErrPortAlreadyMapped, Port: port}
		}
	}
	return nil
}

// complete 拉起 cloudflared 并把占位转为运行中，阻塞到结果出来。
//
// 回来时先核对条目上的 attempt 仍是自己：建立期间被断开、删除、标失败或应用退出，
// 这次结果就作废——刚拉起的进程立刻回收（不变量 5），条目状态以取消方写的为准。
func (r *Registry) complete(a *attempt) (Tunnel, error) {
	// 到这里子进程要么已登记、要么已回收，释放 context 不会影响它
	defer a.cancel()
	sp, err := r.spawn(a.ctx, a.port, a.domain)

	r.mu.Lock()
	e, ok := r.entries[a.id]
	if !ok || e.attempt != a {
		r.mu.Unlock()
		if err == nil {
			sp.Cmd.Process.Kill()
			sp.Cmd.Wait()
		}
		return Tunnel{}, newErr(ErrCancelled)
	}
	e.attempt = nil
	if err != nil {
		// 占位转为失败态并写明原因，卡片上能看到、能一键重试，而不是静默消失
		e.tunnel.Status = Failed(err.Error())
		// 等待期间可能设了定时关闭，进程没起来，定时器也就没有意义
		e.cancelExpiry()
		r.mu.Unlock()
		return Tunnel{}, err
	}
	p := &process{cmd: sp.Cmd, metricsPort: sp.MetricsPort}
	u := sp.PublicURL
	e.proc = p
	e.tunnel.PublicURL = &u
	e.tunnel.Status = Running
	r.totalCreated++
	t := e.tunnel
	t.Tags = append([]string{}, t.Tags...)
	r.mu.Unlock()

	r.watch(a.id, p)
	r.persist()
	return t, nil
}

// superseded 报告建立失败是否因为别的路径已经接手：被取消，或同一端口已在建立 / 运行。
// 这类失败不能再把条目标成失败态——那会盖掉、甚至取消别人正在做的事。
func superseded(err error) bool {
	switch KindOf(err) {
	case ErrCancelled, ErrStarting, ErrPortAlreadyMapped:
		return true
	}
	return false
}

// watch 监视子进程退出。非预期退出时把条目标为失败态，避免 UI 上留下「运行中」的死链。
func (r *Registry) watch(id string, p *process) {
	go func() {
		err := p.cmd.Wait()
		if p.expected.Load() {
			return // 用户主动断开，状态已由 stop/remove 写好。
		}
		reason := "隧道进程意外退出"
		if err != nil {
			reason = fmt.Sprintf("隧道进程意外退出（%v）", err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		// 只覆盖仍由这个进程持有的活跃条目，不回退已被主动改写的状态。
		if e, ok := r.entries[id]; ok && e.proc == p && e.tunnel.Status.Active() {
			e.tunnel.Status = Failed(reason)
			e.tunnel.PublicURL = nil
			e.proc = nil
			// 进程已死，定时器再触发也只是空转，直接作废。
			e.cancelExpiry()
		}
	}()
}

// Stop 停止指定隧道并杀掉其子进程；建立中的就取消建立。
func (r *Registry) Stop(id string) error {
	r.mu.Lock()
	e, ok := r.entries[id]
	if !ok {
		r.mu.Unlock()
		return newErr(ErrTunnelNotFound)
	}
	// 定时器已无意义（可能就是它触发的本次 stop，作废自身是安全的）。
	stopLocked(e)
	r.mu.Unlock()
	r.persist()
	return nil
}

// Remove 移除一条记录（同时回收进程）。
//
// 绑定了自有域名的，先删掉云端的隧道与 DNS 记录；删不掉就保留记录（已断开）并报错，
// 不留下 Easy Port 再也管不到的云端资源。
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	e, ok := r.entries[id]
	if !ok {
		r.mu.Unlock()
		return newErr(ErrTunnelNotFound)
	}
	if e.busy {
		r.mu.Unlock()
		return newErr(ErrBusy)
	}
	if e.domain != nil {
		d := *e.domain
		e.busy = true
		stopLocked(e)
		r.mu.Unlock()
		err := r.releaseDomain(d)
		r.mu.Lock()
		e.busy = false
		if err == nil {
			delete(r.entries, id)
		}
		r.mu.Unlock()
		r.persist()
		return err
	}
	delete(r.entries, id)
	e.abortStart()
	if e.proc != nil {
		e.proc.kill()
		e.proc = nil
	}
	e.cancelExpiry()
	r.mu.Unlock()
	r.persist()
	return nil
}

// update 在锁内修改一条记录并落盘，记录不存在时返回 TunnelNotFound。
func (r *Registry) update(id string, fn func(e *entry) error) error {
	r.mu.Lock()
	e, ok := r.entries[id]
	if !ok {
		r.mu.Unlock()
		return newErr(ErrTunnelNotFound)
	}
	if err := fn(e); err != nil {
		r.mu.Unlock()
		return err
	}
	r.mu.Unlock()
	r.persist()
	return nil
}

// SetAutoStart 设置某条隧道是否在下次启动时自动重建。
func (r *Registry) SetAutoStart(id string, enabled bool) error {
	return r.update(id, func(e *entry) error { e.autoStart = enabled; return nil })
}

type target struct {
	id    string
	port  uint16
	label *string
}

// autoStartTargets 列出需要自动重建的条目，只返回当前非活跃的，避免重复建立。
func (r *Registry) autoStartTargets() []target {
	r.mu.Lock()
	defer r.mu.Unlock()
	type item struct {
		created string
		target
	}
	var items []item
	for id, e := range r.entries {
		if e.autoStart && !e.tunnel.Status.Active() {
			items = append(items, item{e.tunnel.CreatedAt, target{id, e.tunnel.Port, e.tunnel.Label}})
		}
	}
	slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.created, b.created) })
	out := make([]target, len(items))
	for i, it := range items {
		out[i] = it.target
	}
	return out
}

// Restore 启动时重建所有标记了自动重连的隧道。
//
// 注意：随机链接**不是**恢复的，而是重新分配的新链接（旧的随进程退出即失效）；
// 绑定了自有域名的条目则连回同一个域名。
// 由前端在确认引擎可用后触发一次，以便逐条回报失败原因。
func (r *Registry) Restore() []RestoreOutcome {
	// 顺带校验落盘的站点标题与图标是否仍然准确。
	// 它只读本机端口，与下面的重建互不依赖，失败也不影响重建结果。
	r.SpawnSiteRefresh()

	outcomes := []RestoreOutcome{}
	// 串行重建：并发拉起多个 cloudflared 会同时争抢网络且难以归因失败。
	for _, t := range r.autoStartTargets() {
		if _, err := r.Establish(t.port, t.label, t.id); err != nil {
			// 串行重建要一条条等，轮到这条时用户可能已经手动开了或取消了它：
			// 那不算自动重连失败，也不能把条目标成失败态。
			if superseded(err) {
				continue
			}
			msg := err.Error()
			// 失败的条目留在列表里并标注原因，而不是静默消失。
			r.MarkFailed(t.id, msg)
			outcomes = append(outcomes, RestoreOutcome{Port: t.port, Error: &msg})
			continue
		}
		outcomes = append(outcomes, RestoreOutcome{Port: t.port, OK: true})
	}
	return outcomes
}

// SetExpiry 为指定隧道设定定时关闭；minutes 为 nil 或 0 时取消已有定时。
//
// 返回到期时刻（RFC 3339），取消时为 nil。
func (r *Registry) SetExpiry(id string, minutes *uint32) (*string, error) {
	var d time.Duration
	if minutes != nil {
		d = time.Duration(*minutes) * time.Minute
	}
	return r.SetExpiryAfter(id, d)
}

// SetExpiryAfter 以任意时长设定定时关闭，d <= 0 表示取消。
// 是 SetExpiry 的实现，同时供测试用短时限验证真实触发。
//
// 只能对活跃隧道设定。到期后走与用户主动断开相同的 Stop 路径，
// 因此同样会置 expected 标记，不会被监视 goroutine 误报为崩溃。
func (r *Registry) SetExpiryAfter(id string, d time.Duration) (*string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, newErr(ErrTunnelNotFound)
	}
	if !e.tunnel.Status.Active() {
		return nil, newErr(ErrTunnelNotActive)
	}
	// 改期或取消前先废掉旧定时器，避免两个定时器同时存在。
	e.cancelExpiry()
	if d <= 0 {
		return nil, nil
	}
	deadline := time.Now().Add(d).UTC().Format(timeLayout)
	e.tunnel.ExpiresAt = &deadline
	gen := e.expiryGen
	e.expiry = time.AfterFunc(d, func() {
		r.mu.Lock()
		cur, ok := r.entries[id]
		stale := !ok || cur.expiryGen != gen
		r.mu.Unlock()
		if !stale {
			// 走正常 stop 路径：杀进程、置状态、落盘一次完成。
			r.Stop(id)
		}
	})
	return &deadline, nil
}

// SetLabel 设置备注。空串按「清除备注」处理，存为 nil 而不是 ""。
//
// 与运行状态无关：已断开、已归档的条目同样可以改。
func (r *Registry) SetLabel(id string, label *string) error {
	var cleaned *string
	if label != nil {
		if s := strings.TrimSpace(*label); s != "" {
			cleaned = &s
		}
	}
	return r.update(id, func(e *entry) error { e.tunnel.Label = cleaned; return nil })
}

// CleanTags 逐个裁空白、去重（大小写不敏感，保留首次出现的写法）、丢弃空串、截断到上限。
//
// 大小写不敏感是因为「Dev」和「dev」在用户眼里是同一个分类，
// 允许两者共存会让筛选栏出现看起来重复的标签。
func CleanTags(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		k := strings.ToLower(t)
		if t == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
		if len(out) == MaxTagsPerTunnel {
			break
		}
	}
	return out
}

// SetTags 覆盖式设置标签。
func (r *Registry) SetTags(id string, tags []string) error {
	cleaned := CleanTags(tags)
	return r.update(id, func(e *entry) error { e.tunnel.Tags = cleaned; return nil })
}

// AllTags 返回当前用到的全部标签，按名称排序（大小写不敏感）。
//
// 「随用随建」模式下没有独立的标签表——标签的存在性完全由「是否有端口在用」
// 决定，因此这里从条目里现算。最后一个端口移除某标签后，它自然从列表消失。
func (r *Registry) AllTags() []string {
	r.mu.Lock()
	items := make([]*entry, 0, len(r.entries))
	for _, e := range r.entries {
		items = append(items, e)
	}
	r.mu.Unlock()
	// map 无序：先按创建时间排，保证「保留首次出现的写法」是确定的
	slices.SortFunc(items, func(a, b *entry) int { return strings.Compare(a.tunnel.CreatedAt, b.tunnel.CreatedAt) })

	r.mu.Lock()
	seen := map[string]bool{}
	tags := []string{}
	for _, e := range items {
		for _, t := range e.tunnel.Tags {
			if k := strings.ToLower(t); !seen[k] {
				seen[k] = true
				tags = append(tags, t)
			}
		}
	}
	r.mu.Unlock()
	slices.SortFunc(tags, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return tags
}

// SetFavorite 设置收藏状态。收藏与运行状态无关，已断开的也能收藏。
func (r *Registry) SetFavorite(id string, favorite bool) error {
	return r.update(id, func(e *entry) error { e.tunnel.Favorite = favorite; return nil })
}

// SetSite 写入探测到的站点信息，变化时落盘。
//
// 条目已不存在时静默忽略（探测是异步的，可能已被删除）。
// 返回是否真的发生了变化——相同结果不重复写盘，避免每次重连都改写 state.json。
func (r *Registry) SetSite(id string, site *SiteInfo) bool {
	r.mu.Lock()
	e, ok := r.entries[id]
	changed := ok && !e.tunnel.Site.Equal(site)
	if changed {
		e.tunnel.Site = site
	}
	r.mu.Unlock()
	if changed {
		r.persist()
	}
	return changed
}

// SpawnSiteProbe 后台探测本机服务的标题与图标，完成后写回条目。
//
// **探测失败时保留旧值**：目标服务可能只是还没起来或响应慢，
// 此时把上次的标题清成空白，列表会退化成一排端口号，反而更糟。
func (r *Registry) SpawnSiteProbe(id string, port uint16) {
	go func() {
		if site := r.probeSite(port); site != nil {
			r.SetSite(id, site)
		}
	}()
}

// SpawnSiteRefresh 启动时校验落盘的站点信息是否仍然准确。
//
// 对每条存有站点信息的条目重新探测本机端口：拿到不同的结果就更新，
// 探测不到则**保留旧值**。与自动重连相互独立：没开自动重连的条目也会被校验。
func (r *Registry) SpawnSiteRefresh() {
	r.mu.Lock()
	var targets []target
	for id, e := range r.entries {
		if e.tunnel.Site != nil {
			targets = append(targets, target{id: id, port: e.tunnel.Port})
		}
	}
	r.mu.Unlock()
	go func() {
		for _, t := range targets {
			if site := r.probeSite(t.port); site != nil {
				r.SetSite(t.id, site)
			}
		}
	}()
}

// SetArchived 设置单条记录的归档状态。
//
// 归档 = 从「映射」页隐藏，但记录仍在（「历史」页可见、可恢复）。
// 活跃的映射不允许归档：它还在跑，藏起来会让用户失去断开入口。
func (r *Registry) SetArchived(id string, archived bool) error {
	return r.update(id, func(e *entry) error {
		if archived && e.tunnel.Status.Active() {
			return newErr(ErrTunnelStillActive)
		}
		e.tunnel.Archived = archived
		return nil
	})
}

// ArchiveInactive 归档所有非活跃、未收藏的条目，返回归档条数。
//
// 与删除的区别：记录仍保留在「历史」页，只是不再出现在「映射」页。
// **跳过收藏项**：收藏的映射即使已断开也留在收藏区，这是用户的明确意图
// （2026-12-07 经用户确认；Rust 版曾漏了这一条，与文档不符）。
func (r *Registry) ArchiveInactive() int {
	r.mu.Lock()
	n := 0
	for _, e := range r.entries {
		if !e.tunnel.Status.Active() && !e.tunnel.Archived && !e.tunnel.Favorite {
			e.tunnel.Archived = true
			n++
		}
	}
	r.mu.Unlock()
	if n > 0 {
		r.persist()
	}
	return n
}

// PurgeArchived 彻底删除所有已归档的记录，返回删除条数。供「历史」页清空使用。
//
// 绑定了自有域名的记录要先删云端资源，删不掉的留在历史里并在 error 中说明，其余照删。
func (r *Registry) PurgeArchived() (int, error) {
	r.mu.Lock()
	n := 0
	bound := map[string]store.Domain{}
	for id, e := range r.entries {
		if !e.tunnel.Archived || e.busy {
			continue
		}
		if e.domain != nil {
			e.busy = true
			stopLocked(e)
			bound[id] = *e.domain
			continue
		}
		if e.proc != nil {
			e.proc.kill()
		}
		e.cancelExpiry()
		delete(r.entries, id)
		n++
	}
	r.mu.Unlock()

	// 云端删除逐条串行：条数很少，并发反而难以归因失败
	failed := 0
	var firstErr error
	for id, d := range bound {
		err := r.releaseDomain(d)
		r.mu.Lock()
		if e, ok := r.entries[id]; ok {
			e.busy = false
			if err == nil {
				delete(r.entries, id)
				n++
			}
		}
		r.mu.Unlock()
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if n > 0 || len(bound) > 0 {
		r.persist()
	}
	if failed > 0 {
		return n, fmt.Errorf("有 %d 条绑定了自有域名的记录没删掉，已留在历史里：%v", failed, firstErr)
	}
	return n, nil
}

// MarkFailed 把某条隧道标记为失败态（用于恢复失败等场景）。
func (r *Registry) MarkFailed(id, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[id]; ok {
		e.abortStart()
		e.tunnel.Status = Failed(reason)
		e.tunnel.PublicURL = nil
		if e.proc != nil {
			e.proc.kill()
			e.proc = nil
		}
		e.cancelExpiry()
	}
}

// List 列出全部隧道，按创建时间倒序。
func (r *Registry) List() []Tunnel {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := make([]Tunnel, 0, len(r.entries))
	for _, e := range r.entries {
		t := e.tunnel
		// 标签恒为数组而非 null，前端不必判空
		t.Tags = append([]string{}, t.Tags...)
		items = append(items, t)
	}
	slices.SortFunc(items, func(a, b Tunnel) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
	return items
}

// AutoStartFlags 返回各条隧道是否开启了自动重连，键为隧道 id。
func (r *Registry) AutoStartFlags() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]bool, len(r.entries))
	for id, e := range r.entries {
		out[id] = e.autoStart
	}
	return out
}

// Counts 返回当前计数快照。
func (r *Registry) Counts() Counts {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := Counts{TotalCreated: r.totalCreated}
	for _, e := range r.entries {
		if e.tunnel.Status.Active() {
			c.Active++
		}
	}
	return c
}

// AllMetrics 并发抓取各条活跃映射的访问统计，键为隧道 id。
//
// 端口在锁内取、HTTP 在锁外抓：抓取期间不能卡住整个列表。
// 抓不到的条目直接缺席，前端按「无数据」处理。
func (r *Registry) AllMetrics() map[string]Metrics {
	r.mu.Lock()
	ports := map[string]uint16{}
	for id, e := range r.entries {
		if e.proc != nil && e.proc.metricsPort != 0 {
			ports[id] = e.proc.metricsPort
		}
	}
	r.mu.Unlock()

	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		out = map[string]Metrics{}
	)
	for id, port := range ports {
		wg.Go(func() {
			if m := FetchMetrics(port); m != nil {
				mu.Lock()
				out[id] = *m
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out
}

// ShutdownAll 是应用退出时的兜底清理：杀掉所有仍存活的子进程。
func (r *Registry) ShutdownAll() {
	// 退出前先落盘，保证最后一次配置变更不丢。
	r.persist()

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		stopLocked(e)
	}
}
