// Command easy-port 把本机任意端口映射到一条公网 HTTPS 链接，
// 穿透能力由 cloudflared Quick Tunnel 提供。
package main

import (
	"log"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/Zker67/easy-port/internal/cloudflare"
	"github.com/Zker67/easy-port/internal/secret"
	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
	"github.com/Zker67/easy-port/internal/web"
)

// titleBarHeight 与 src/components/titlebar.tsx 的 h-10 对齐。
const titleBarHeight = 40

func main() {
	a := &app{}
	mygo.Bind(&Tunnels{a: a}, &System{a: a}, &Updates{a: a}, &Cloudflare{a: a})
	mygo.BindAs("WebConsole", &WebConsole{a: a})

	// 只跑一个实例：缩在托盘时再双击程序，应把已有窗口叫回来，而不是再起一个进程争同一份 state.json。
	// `mygo generate` 时 MyGo 自己会放行。
	if !mygo.App.RequestSingleInstanceLock() {
		return // 运行中的实例会把自己的窗口叫到前台
	}
	mygo.App.OnSecondInstance(func([]string, string) { a.showMain() })

	// 不变量 5：应用退出前必须回收所有 cloudflared 子进程。
	// 关闭最后一个窗口（「关闭窗口时：退出」）、托盘菜单「退出」、更新重启、注销关机都走到这里——
	// 因此**不要注册 OnWindowAllClosed**，缩到托盘靠隐藏窗口实现（tray.go）。
	// 监听器在主线程上同步执行（注销 / 关机时也是），杀进程是同步的系统调用，很快；
	// 漏掉的由 Job Object 在进程退出时兜底。quitting 先置位，主窗口的 OnClose 据此放行而不是缩到托盘。
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting.Store(true)
		a.shutdown()
	})
	mygo.App.OnQuitCanceled(func() { a.quitting.Store(false) })
	mygo.App.WhenReady(func() {
		a.start()
		a.initUpdates()
		// 开窗前套用上次选的外观，首屏就是对的颜色，不先闪一下系统色
		mygo.Theme.SetSource(mygo.ThemeSource(normalizeTheme(a.registry.Prefs().Theme)))
		a.main = mygo.NewWindow(mygo.WindowOptions{
			Title:          "Easy Port",
			URL:            "/",
			Width:          960,
			Height:         680,
			MinWidth:       720,
			MinHeight:      520,
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: titleBarHeight,
		})
		a.guardClose(a.main)
		a.makeTray()
		go a.watchUpdates()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// app 持有运行期的全部状态。启动期的副作用（释放引擎、读配置）放在 start 里，
// 由 WhenReady 调用：`mygo generate` 只跑到 App.Run 就返回，不该碰用户数据。
type app struct {
	registry       *tunnel.Registry
	console        *web.Service
	domains        *cloudflare.Service // 自有域名（Cloudflare API）
	startupWarning string
	upd            updates // 检查更新与自动更新（updates.go）

	main     *mygo.Window // 主窗口，WhenReady 里创建后不再变
	quitting atomic.Bool  // 退出已开始：主窗口的关闭不再改成缩到托盘（tray.go）
	hasTray  atomic.Bool  // 托盘图标建好了；没建好时「缩到托盘」按退出处理，免得窗口找不回来
}

// start 释放引擎、读取配置、组装注册表与控制台。
func (a *app) start() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Printf("[easy-port] 无法定位配置目录：%v", err)
		dir = ""
	}

	tunnel.SetEmbedded(embeddedEngine)
	tunnel.SetSidecar(resolveEngine(dir))

	// 配置目录取不到时降级为内存模式，不阻断启动。
	st := store.New("")
	if dir != "" {
		st = store.InDir(dir)
	}
	provider := tunnel.Cloudflared{}
	a.registry, a.startupWarning = tunnel.NewRegistry(st, provider)
	a.console = web.NewService(a.registry, provider, webAssets())

	a.domains = cloudflare.NewService("")
	a.registry.SetDomains(a.domains)
	if enc := a.registry.CloudflareSnapshot().TokenEnc; enc != nil {
		if token, err := secret.Unprotect(*enc); err == nil {
			a.domains.Use(token)
		} else {
			// 换了电脑或 Windows 用户时 DPAPI 解不开；不阻断启动，提示重新填写
			a.addWarning("Cloudflare API Token 无法解密（可能换了电脑或 Windows 用户），绑定了自有域名的映射暂时连不上，请到「设置」重新填写")
		}
	}
}

// addWarning 追加一条启动告警，与读配置的告警合并成一条提示。
func (a *app) addWarning(msg string) {
	if a.startupWarning != "" {
		a.startupWarning += "；"
	}
	a.startupWarning += msg
}

// resolveEngine 解析可用的 cloudflared 路径。
//
// 顺序：内嵌释放（发布形态）→ 主程序同级 → 空串（运行时回退到 PATH）。
func resolveEngine(dataDir string) string {
	// 1. 内嵌：释放到配置目录。失败不阻断启动，继续往下找。
	if tunnel.IsEmbedded() && dataDir != "" {
		p, err := tunnel.ExtractEmbedded(filepath.Join(dataDir, "engine"))
		if err == nil {
			return p
		}
		log.Printf("[easy-port] 释放内置 cloudflared 失败：%v", err)
	}
	// 2. 主程序同级（用户手动放置）
	if exe, err := os.Executable(); err == nil {
		beside := filepath.Join(filepath.Dir(exe), tunnel.ExeName())
		if st, err := os.Stat(beside); err == nil && !st.IsDir() {
			return beside
		}
	}
	// 3. 回退到 PATH
	return ""
}

// shutdown 回收所有子进程。控制台的隧道不在注册表里，必须单独收——
// 漏掉会在退出后留下孤儿 cloudflared 进程。
func (a *app) shutdown() {
	if a.registry != nil {
		a.registry.ShutdownAll()
	}
	if a.console != nil {
		a.console.Shutdown()
	}
}
