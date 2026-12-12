package tunnel

// cloudflared 的具体实现：Quick Tunnel（随机链接，Spawn）与远程管理的 Named Tunnel（自有域名，SpawnNamed）。
//
// 关键事实（踩坑点，勿改）：
//  1. cloudflared 把公网链接打印在 **stderr**，不是 stdout。
//  2. Quick Tunnel 无需 Cloudflare 账号或 token。
//  3. Windows 下必须设置 CREATE_NO_WINDOW，否则每条隧道会弹一个黑色控制台窗口。
//
// 可执行文件来源：内嵌释放 → 主程序同级 → PATH。
// 回退 PATH 不可省：关掉内嵌（-tags noembed）的构建与用户自行安装的场景都依赖它（不变量 4）。

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// URLTimeoutSecs 是等待公网链接的最长时间（秒）。cloudflared 正常在 2~5 秒内给出链接。
//
// 前端等待提示与超时错误文案都引用这个值，改动它会同步反映到界面上。
const URLTimeoutSecs = 30

// metricsPortTimeout：拿到链接后再等指标端口的时间。实测两者相隔不到 1 秒，
// 给 3 秒余量；等不到就放弃，不让附加功能拖慢主流程。
const metricsPortTimeout = 3 * time.Second

// urlRe 匹配 Quick Tunnel 分配的链接，形如 https://xxx-yyy-zzz.trycloudflare.com
var urlRe = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

var (
	engineMu sync.RWMutex
	// embedded 是编译期嵌入的 cloudflared（zstd 压缩），由 main 包注入；-tags noembed 时为 nil。
	embedded []byte
	// embeddedSize 是解压后的字节数，取自 zstd 帧头；帧头没写时为 0。
	embeddedSize uint64
	// sidecar 是实际使用的 cloudflared 路径，启动时解析后写入；空串表示回退 PATH。
	sidecar string
)

// SetEmbedded 登记内嵌的 cloudflared（zstd 压缩后的字节）。仅在启动时调用。
func SetEmbedded(b []byte) {
	var size uint64
	if b != nil {
		var h zstd.Header
		if err := h.Decode(b); err == nil && h.HasFCS {
			size = h.FrameContentSize
		}
	}
	engineMu.Lock()
	defer engineMu.Unlock()
	embedded = b
	embeddedSize = size
}

// SetSidecar 登记 cloudflared 路径；文件不存在时等价于不登记（回退 PATH）。
func SetSidecar(path string) {
	if path != "" {
		if st, err := os.Stat(path); err != nil || st.IsDir() {
			path = ""
		}
	}
	engineMu.Lock()
	defer engineMu.Unlock()
	sidecar = path
}

// ExeName 是 cloudflared 可执行文件名。
func ExeName() string {
	if runtime.GOOS == "windows" {
		return "cloudflared.exe"
	}
	return "cloudflared"
}

// ExtractEmbedded 把内嵌的 cloudflared 释放到 dir，返回其路径。
//
// Windows 无法直接从内存执行，必须落盘一次。已存在且与解压后大小一致时跳过，
// 避免每次启动都解压、写 53 MB（也避免覆盖正在运行的进程映像）。
// 解压是边读边写，不在内存里攒一整份。
func ExtractEmbedded(dir string) (string, error) {
	engineMu.RLock()
	data, size := embedded, embeddedSize
	engineMu.RUnlock()
	if data == nil {
		return "", errors.New("这个构建没有内嵌 cloudflared")
	}

	target := filepath.Join(dir, ExeName())
	if st, err := os.Stat(target); err == nil && size > 0 && uint64(st.Size()) == size {
		return target, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// 先写临时文件再 rename：中途失败不会留下半个二进制。
	tmp := target + ".tmp"
	if err := unpack(data, size, tmp); err != nil {
		os.Remove(tmp)
		return "", err
	}
	// Windows 下目标若被占用会失败，此时沿用已有文件。
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		if st, statErr := os.Stat(target); statErr != nil || st.IsDir() {
			return "", errors.New("无法释放内置 cloudflared")
		}
	}
	return target, nil
}

// unpack 把 zstd 数据解压写到 path；帧头写了大小时校验写出的字节数。
func unpack(data []byte, size uint64, path string) error {
	dec, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderConcurrency(1))
	if err != nil {
		return err
	}
	defer dec.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, dec)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.New("解压内置 cloudflared 失败：" + err.Error())
	}
	if size > 0 && uint64(n) != size {
		return errors.New("解压内置 cloudflared 失败：大小不符")
	}
	return nil
}

// program 解析实际要执行的 cloudflared：优先已登记路径，回退 PATH 上的同名命令。
func program() string {
	engineMu.RLock()
	defer engineMu.RUnlock()
	if sidecar != "" {
		return sidecar
	}
	return "cloudflared"
}

// IsBundled 报告当前是否在用随包分发的二进制。
func IsBundled() bool {
	engineMu.RLock()
	defer engineMu.RUnlock()
	return sidecar != ""
}

// IsEmbedded 报告这个构建里是否编进了 cloudflared。
//
// 与 IsBundled 不同：这是**编译期事实**，与本次运行是否用上了它无关。
// 界面要靠它区分「轻量版，本来就得装」和「一体版但释放失败了」。
func IsEmbedded() bool {
	engineMu.RLock()
	defer engineMu.RUnlock()
	return embedded != nil
}

// EmbeddedSize 返回内嵌引擎解压后的字节数；未内嵌或帧头没写大小时为 nil。
func EmbeddedSize() *uint64 {
	engineMu.RLock()
	defer engineMu.RUnlock()
	if embedded == nil || embeddedSize == 0 {
		return nil
	}
	n := embeddedSize
	return &n
}

func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	return cmd
}

// locateExecutable 定位 cloudflared 可执行文件，供引擎页展示来源。
func locateExecutable() *string {
	if IsBundled() {
		p := program()
		return &p
	}
	p, err := exec.LookPath("cloudflared")
	if err != nil {
		return nil
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return &p
}

// Cloudflared 是 Provider 的 cloudflared 实现。
type Cloudflared struct{}

var _ Provider = Cloudflared{}

// CheckEngine 检查本机是否有可用的 cloudflared。
func (Cloudflared) CheckEngine() EngineStatus {
	st := EngineStatus{
		Engine:       "cloudflared",
		Bundled:      IsBundled(),
		Embedded:     IsEmbedded(),
		EmbeddedSize: EmbeddedSize(),
	}
	out, err := command(program(), "--version").Output()
	if err != nil {
		return st
	}
	st.Available = true
	// 形如 "cloudflared version 2026.9.0 (built …)"，取第三段
	if f := strings.Fields(string(out)); len(f) > 2 {
		st.Version = &f[2]
	}
	st.Path = locateExecutable()
	return st
}

// Spawn 为指定本机端口拉起一条 Quick Tunnel，等待并返回公网链接。
//
// 失败或 ctx 取消时会确保子进程被回收，不留孤儿进程（不变量 5）。
// 成功时调用方负责 Wait（由注册表的监视 goroutine 承担）。
func (Cloudflared) Spawn(ctx context.Context, port uint16) (*Spawned, error) {
	return spawnCmd(ctx, command(program(),
		"tunnel",
		"--url", "http://localhost:"+strconv.Itoa(int(port)),
		// 关掉自动更新，避免运行期间进程被替换
		"--no-autoupdate",
		// 指标端口交给系统分配：默认只在 20241~20245 里挑，撑不住 5 条以上映射。
		// 实际端口由 cloudflared 打印在 stderr，下面顺带解析出来。
		"--metrics", "127.0.0.1:0",
	))
}

// SpawnNamed 用运行 Token 拉起一条远程管理的 Named Tunnel（自有域名）。
//
// 转发规则（hostname → localhost:端口）已在绑定时写到云端，这里只负责连上边缘。
// Token 经环境变量 TUNNEL_TOKEN 传入而不是 --token：命令行在任务管理器等处人人可见，环境变量不会。
// Named Tunnel 不打印链接，以 stderr 出现 "Registered tunnel connection" 视为可用。
func (Cloudflared) SpawnNamed(ctx context.Context, token, hostname string) (*Spawned, error) {
	cmd := command(program(),
		"tunnel",
		"--no-autoupdate",
		"--metrics", "127.0.0.1:0",
		"run",
	)
	cmd.Env = append(os.Environ(), "TUNNEL_TOKEN="+token)
	return spawnNamedCmd(ctx, cmd, hostname)
}

// namedReadyMarker 是 cloudflared 与边缘建立首条连接时打印的日志片段。
const namedReadyMarker = "Registered tunnel connection"

// spawnNamedCmd 是 SpawnNamed 的通用部分，便于测试用假引擎驱动。
func spawnNamedCmd(ctx context.Context, cmd *exec.Cmd, hostname string) (*Spawned, error) {
	u := "https://" + hostname
	return spawnWith(ctx, cmd, func(line string) (string, bool) {
		if strings.Contains(line, namedReadyMarker) {
			return u, true
		}
		return "", false
	}, "cloudflared 未能连上隧道即退出。Token 可能已失效，可解绑后重新绑定", ErrConnectTimeout)
}

// spawnCmd 是 Spawn 的通用部分：拉起进程、绑 Job、从 stderr 等链接。
// 独立出来便于测试用假引擎驱动同一条路径。
func spawnCmd(ctx context.Context, cmd *exec.Cmd) (*Spawned, error) {
	return spawnWith(ctx, cmd, func(line string) (string, bool) {
		m := urlRe.FindString(line)
		return m, m != ""
	}, "cloudflared 未输出公网链接即退出", ErrURLTimeout)
}

// spawnWith 拉起进程、绑 Job，逐行读 stderr 直到 ready 认出「可用」并给出链接。
// exitMsg 是进程提前退出时的说明，timeoutKind 是超时时的错误种类。
//
// ctx 只管「等待」这一段：等链接、等指标端口期间取消就杀掉进程返回 ErrCancelled；
// 返回成功之后再取消 ctx 不影响进程，进程归注册表管。
func spawnWith(ctx context.Context, cmd *exec.Cmd, ready func(line string) (string, bool), exitMsg string, timeoutKind ErrorKind) (*Spawned, error) {
	if ctx.Err() != nil {
		return nil, newErr(ErrCancelled)
	}
	// stdout 交给 exec 内部丢弃，防止管道写满导致子进程阻塞。
	cmd.Stdout = io.Discard
	// stderr 用自己的管道：exec 的 StderrPipe 会在 Wait 时被关闭，
	// 而 Wait 由注册表的监视 goroutine 调用，两者会抢。
	r, w, err := os.Pipe()
	if err != nil {
		return nil, &Error{Kind: ErrSpawnFailed, Detail: err.Error()}
	}
	cmd.Stderr = w

	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return nil, newErr(ErrEngineMissing)
		}
		return nil, &Error{Kind: ErrSpawnFailed, Detail: err.Error()}
	}
	w.Close()

	// 立刻绑进 Job Object：应用被强杀时没有任何退出代码能运行，
	// 只有内核层面的作业对象能兜住，否则 cloudflared 会变成孤儿继续挂着隧道。
	AssignJob(cmd.Process.Pid)

	// 两样东西都在 stderr 上，且**链接先于指标端口出现**（实测：链接在第 5 行，
	// "Starting metrics server" 在第 20 行）。所以不能取到链接就停止读取，
	// 也不能为了等端口而让建立隧道变慢——两者分成两条通道各送各的。
	urlCh := make(chan string, 1)
	portCh := make(chan uint16, 1)
	go func() {
		defer r.Close()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		urlSent, portSent := false, false
		for sc.Scan() {
			line := sc.Text()
			if !urlSent {
				if m, ok := ready(line); ok {
					urlCh <- m
					urlSent = true
					continue
				}
			}
			if !portSent {
				if p, ok := ParseMetricsPort(line); ok {
					portCh <- p
					portSent = true
				}
			}
			// 两样都拿到后仍继续读：stderr 必须被消费，否则管道写满会把 cloudflared 卡死
		}
		if !urlSent {
			close(urlCh)
		}
	}()

	// 放弃时先杀再 Wait：Wait 会回收进程句柄，也让上面的读取 goroutine 读到 EOF 退出。
	abandon := func(err error) (*Spawned, error) {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, err
	}

	timer := time.NewTimer(URLTimeoutSecs * time.Second)
	defer timer.Stop()
	select {
	case u, ok := <-urlCh:
		if !ok {
			return abandon(&Error{Kind: ErrSpawnFailed, Detail: exitMsg})
		}
		sp := &Spawned{Cmd: cmd, PublicURL: u}
		// 端口在链接之后才打印，这里短暂再等一下。
		// 等不到也照常返回：指标只是附加信息，不该拖慢或阻断建立隧道。
		select {
		case p := <-portCh:
			sp.MetricsPort = p
		case <-time.After(metricsPortTimeout):
		case <-ctx.Done():
			return abandon(newErr(ErrCancelled))
		}
		return sp, nil
	case <-timer.C:
		return abandon(&Error{Kind: timeoutKind, Secs: URLTimeoutSecs})
	case <-ctx.Done():
		return abandon(newErr(ErrCancelled))
	}
}
