// Package tunnel 是隧道领域逻辑。
//
// 分层：provider.go 定义引擎无关类型与 Provider 接口，cloudflared.go 是当前唯一实现，
// registry.go 持有进程句柄并提供计数。上层只依赖本文件的类型与 Registry。
//
// 见 AGENTS.md 不变量 1：cloudflared 特有逻辑不得散落到绑定层或 UI 层，
// 以便后续接入 frp / ngrok。
package tunnel

import (
	"context"
	"fmt"
	"os/exec"

	"github.com/Zker67/easy-port/internal/store"
)

// SiteInfo 是被映射的本机服务的站点信息，与落盘结构同形。
type SiteInfo = store.SiteInfo

// StatusKind 是隧道状态的种类。
type StatusKind string

const (
	// StatusStarting：已进入建立流程、占住了端口，正在等 cloudflared 给出链接。可取消。
	StatusStarting StatusKind = "starting"
	// StatusRunning：已拿到公网链接，可对外访问。
	StatusRunning StatusKind = "running"
	// StatusStopped：已被用户停止或进程自行退出。
	StatusStopped StatusKind = "stopped"
	// StatusFailed：出错，Message 是面向用户的原因。
	StatusFailed StatusKind = "failed"
)

// Status 是隧道当前状态。JSON 形如 {"kind":"failed","message":"…"}，
// message 只在 failed 时出现，与前端的判别联合类型一一对应。
type Status struct {
	Kind    StatusKind `json:"kind"`
	Message string     `json:"message,omitempty"`
}

// Running 等便捷构造。
var (
	Starting = Status{Kind: StatusStarting}
	Running  = Status{Kind: StatusRunning}
	Stopped  = Status{Kind: StatusStopped}
)

// Failed 构造失败状态。
func Failed(msg string) Status { return Status{Kind: StatusFailed, Message: msg} }

// Active 报告该状态是否仍占用进程（starting / running）。
func (s Status) Active() bool { return s.Kind == StatusStarting || s.Kind == StatusRunning }

// Tunnel 是一条隧道的完整对外快照，直接序列化给前端。
type Tunnel struct {
	ID string `json:"id"`
	// Port 是被映射的本机端口。
	Port uint16 `json:"port"`
	// Label 是用户备注，可为空。
	Label *string `json:"label"`
	// PublicURL 仅在 running 时非空。
	PublicURL *string `json:"publicUrl"`
	// Hostname 是绑定的自有域名（如 demo.example.com），nil 表示用随机链接。
	// 与 PublicURL 不同，它跨重启保留：断开时也在，供界面显示「重连后还是这个地址」。
	Hostname *string `json:"hostname"`
	Status   Status  `json:"status"`
	// CreatedAt 是 RFC 3339 时间；恢复出的条目为 restored-NNNN。
	CreatedAt string `json:"createdAt"`
	// ExpiresAt 是定时关闭的到期时刻（RFC 3339），纯运行态、不落盘。
	ExpiresAt *string `json:"expiresAt"`
	// Archived：归档后从「映射」页隐藏，但仍保留在「历史」页。
	// 已断开的映射默认**不**归档，仍留在映射页方便一键重连。
	Archived bool `json:"archived"`
	// Favorite：收藏的映射在「映射」页置顶成独立分区。
	Favorite bool `json:"favorite"`
	// Site 会落盘让列表启动即有名字可认，但每次启动都重新探测校验
	// （见 Registry.SpawnSiteRefresh）。与 PublicURL 不同：旧链接是死链，旧标题只是过时。
	Site *SiteInfo `json:"site"`
	// Tags 是人工分类标签，跨端口复用；与 Label（每端口一条的自由文本）是两种东西。
	Tags []string `json:"tags"`
}

// EngineStatus 是引擎可用性检查结果。
type EngineStatus struct {
	Available bool `json:"available"`
	// Version 可用时给出版本号，便于排查。
	Version *string `json:"version"`
	// Engine 是引擎名，当前恒为 "cloudflared"。
	Engine string `json:"engine"`
	// Path 是可执行文件所在路径，供引擎页展示「从哪里找到的」。
	Path *string `json:"path"`
	// Bundled：本次运行是否在用随包释放出来的那一份。
	// 为 false 只说明「这次没用上」，可能是没内嵌，也可能是释放失败回退到了 PATH，
	// 必须靠 Embedded 区分。
	Bundled bool `json:"bundled"`
	// Embedded：这个构建里到底有没有编进 cloudflared（编译期事实）。
	Embedded bool `json:"embedded"`
	// EmbeddedSize 是内嵌副本的字节数，没有内嵌时为 nil。
	EmbeddedSize *uint64 `json:"embeddedSize"`
}

// Spawned 是已拉起的引擎进程及其公网链接。
type Spawned struct {
	Cmd       *exec.Cmd
	PublicURL string
	// MetricsPort 是本地指标端口，解析失败时为 0（不影响隧道可用性）。
	MetricsPort uint16
}

// Provider 是穿透引擎的抽象。
type Provider interface {
	// Spawn 为本机端口拉起一条隧道，等待并返回公网链接。
	// ctx 取消时放弃等待、返回 ErrCancelled。失败（含取消）时必须确保子进程已被回收（不变量 5）。
	Spawn(ctx context.Context, port uint16) (*Spawned, error)
	// SpawnNamed 用运行 Token 拉起一条已在云端配置好转发规则的隧道，
	// 连上边缘后返回，链接为 https://<hostname>。取消与失败时同样必须回收子进程。
	SpawnNamed(ctx context.Context, token, hostname string) (*Spawned, error)
	// CheckEngine 检查引擎是否可用。
	CheckEngine() EngineStatus
}

// ErrorKind 区分错误种类，供调用方与测试判断。
type ErrorKind int

const (
	ErrEngineMissing ErrorKind = iota + 1
	ErrPortNotListening
	ErrPortAlreadyMapped
	ErrTunnelNotFound
	ErrTunnelNotActive
	ErrTunnelStillActive
	ErrSpawnFailed
	ErrURLTimeout
	ErrIO
	ErrDomainsNotConfigured
	ErrAlreadyBound
	ErrNotBound
	ErrBusy
	ErrDomainCleanup
	ErrConnectTimeout
	ErrCancelled
	ErrStarting
)

// Error 是 provider 无关的错误。
//
// 文案约定：每条错误都要回答「我现在该做什么」，只陈述现象不给下一步的文案视为缺陷。
type Error struct {
	Kind   ErrorKind
	Port   uint16
	Secs   int
	Detail string
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrEngineMissing:
		return "未找到 cloudflared，请先安装后重试"
	case ErrPortNotListening:
		// 探测只连本机回环，服务若仅绑定局域网网卡会误判；文案需诚实说明探测范围。
		return fmt.Sprintf("端口 %d 上没有检测到服务（已探测 127.0.0.1 与 ::1）。请先启动本机服务；若它只监听了局域网地址，请改为监听 localhost", e.Port)
	case ErrPortAlreadyMapped:
		return fmt.Sprintf("端口 %d 已在映射中，可在下方列表中找到它", e.Port)
	case ErrTunnelNotFound:
		return "隧道不存在或已关闭，请刷新后重试"
	case ErrTunnelNotActive:
		return "该映射未在运行，无法设定定时关闭"
	case ErrTunnelStillActive:
		return "该映射正在运行，请先断开再归档"
	case ErrSpawnFailed:
		return "启动隧道失败：" + e.Detail
	case ErrURLTimeout:
		// 秒数由 URLTimeoutSecs 传入，避免文案与实际超时漂移。
		return fmt.Sprintf("%d 秒内未能获取公网链接。请检查网络能否访问 Cloudflare，稍后重试", e.Secs)
	case ErrConnectTimeout:
		return fmt.Sprintf("%d 秒内没能连上 Cloudflare。请检查网络后重试；若一直失败，可解绑后重新绑定", e.Secs)
	case ErrDomainsNotConfigured:
		return "还没有填写 Cloudflare API Token，请先到「设置」里填写"
	case ErrAlreadyBound:
		return "这条映射已经绑定了域名，请先解绑再换"
	case ErrNotBound:
		return "这条映射没有绑定域名"
	case ErrBusy:
		return "这条映射正在绑定或解绑域名，请稍候再试"
	case ErrDomainCleanup:
		return "映射已断开，但 Cloudflare 上的隧道或 DNS 记录没删掉（" + e.Detail + "）。记录已保留，稍后再删一次即可"
	case ErrCancelled:
		return "已取消建立"
	case ErrStarting:
		return fmt.Sprintf("端口 %d 正在建立映射，请等它连上或取消后再试", e.Port)
	default:
		return e.Detail
	}
}

// Is 让 errors.Is 按种类比较。
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Kind == e.Kind
}

func newErr(kind ErrorKind) *Error { return &Error{Kind: kind} }

// KindOf 返回错误种类，非本包错误返回 0。
func KindOf(err error) ErrorKind {
	if e, ok := err.(*Error); ok {
		return e.Kind
	}
	return 0
}
