package main

// 检查更新与自动更新，照搬 vibe-atlas 的 updates.go（行为一致，见 plans/2026-12-07-auto-update）。
//
// 更新包在 GitHub Releases，用 mygo keygen 生成的私钥签名，程序只接受内置公钥能验证的包。
// 装好后 App.Relaunch 重启：它走正常退出，OnBeforeQuit 照常回收 cloudflared（不变量 5）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"

	"github.com/Zker67/easy-port/internal/store"
)

// UpdateChanged 在检查和安装的每一步广播给页面。
var UpdateChanged = mygo.NewEvent[UpdateState]("updateChanged")

// UpdatePhase 是更新进行到哪一步。
type UpdatePhase string

// 各个阶段。
const (
	UpdateIdle        UpdatePhase = "idle"        // 已是最新，或还没检查
	UpdateChecking    UpdatePhase = "checking"    // 正在问 GitHub 有没有新版本
	UpdateAvailable   UpdatePhase = "available"   // 有新版本
	UpdateDownloading UpdatePhase = "downloading" // 正在下载安装
	UpdateRestarting  UpdatePhase = "restarting"  // 装好了，马上重启
	UpdateFailed      UpdatePhase = "failed"      // 安装失败
)

// UpdateState 是页面要显示的更新状态。
type UpdateState struct {
	// Version 是正在运行的版本。
	Version string `json:"version"`
	// Enabled 表示这一份能不能自己更新：带签名打包、且程序所在文件夹可写。开发版不能。
	Enabled bool        `json:"enabled"`
	Phase   UpdatePhase `json:"phase"`
	// Available 是发现的新版本，没有时为 ""。
	Available string `json:"available"`
	// Progress 是下载进度，0 到 1。
	Progress float64 `json:"progress"`
	// Error 是安装失败的原因，只在 failed 阶段有值。
	Error string `json:"error"`
}

// UpdateCheck 是自动检查更新的方式。
type UpdateCheck string

// 三种方式。
const (
	UpdateCheckOff      UpdateCheck = "off"      // 不自动检查
	UpdateCheckLaunch   UpdateCheck = "launch"   // 启动时检查
	UpdateCheckInterval UpdateCheck = "interval" // 定时检查：启动时一次，之后每隔 Interval 小时
)

// UpdateSchedule 是自动检查更新的设置。
type UpdateSchedule struct {
	Check UpdateCheck `json:"check"`
	// Interval 是定时检查的间隔小时数：1、6 或 24。
	Interval int `json:"interval"`
}

// 可选的间隔小时数，与默认值。
var updateIntervals = []int{1, 6, 24}

const defaultUpdateInterval = 24

// 启动后第一次检查前等一会儿，避开启动；单次检查的超时。
const (
	updateCheckDelay   = 3 * time.Second
	updateCheckTimeout = 30 * time.Second
)

// 检查和下载失败时按越来越长的间隔重试：去 GitHub 的代理会间歇性返回 504，
// 出口 IP 的 API 配额也可能被别人用完。
var updateRetryWaits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

var errUpdatesDisabled = errors.New("这个版本不能自动更新：开发版本，或者程序所在的文件夹不能写入。可以到 GitHub 下载新版")

// updates 是 app 里管更新的那部分状态。
type updates struct {
	mu     sync.Mutex // 保护下面的字段；调用 MyGo 时不持有
	state  UpdateState
	found  *mygo.Update
	checkM sync.Mutex // 同一时间只做一次检查
	// wake 通知 watchUpdates 检查计划变了。
	wake chan struct{}
}

// updateRepo 是放更新包的仓库，与 mygo.config.ts 的 updates.github 一致。
const updateRepo = "Zker67/easy-port"

// useUpdateSource 设定更新从哪里读：默认是 GitHub 最新 Release（githubFeed）；
// 设了 EASY_PORT_UPDATE_DIR 时读本地文件夹（`mygo build` 的输出目录），用于测试。
// 两种来源的更新包都要过公钥校验。
func useUpdateSource() {
	if dir := os.Getenv("EASY_PORT_UPDATE_DIR"); dir != "" {
		mygo.Updater.SetSource(dirSource(dir))
		return
	}
	mygo.Updater.SetSource(githubFeed{
		site: "https://github.com/" + updateRepo,
		api:  "https://api.github.com/repos/" + updateRepo,
	})
}

// githubFeed 按 MyGo 的方式读 GitHub Releases，有两处改动：
// 取最新清单时加一个没被缓存过的查询参数——GitHub 用跳转指向最新 Release，
// 中间缓存会把旧跳转留一阵，刚发布后一两分钟内还看到上一个版本；
// github.com 给不出文件时（代理下载超时 504）改走 GitHub API 取同一个文件。
// Release 里的文件不会变，两条路拿到的一样。
type githubFeed struct {
	site string // https://github.com/<repo>
	api  string // https://api.github.com/repos/<repo>
}

func (f githubFeed) Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error) {
	name := "update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json"
	rc, err := updateGet(ctx, connections(siteWait), f.site+"/releases/latest/download/"+name+"?t="+fresh(), "")
	if err == nil {
		return rc, nil
	}
	rc, apiErr := f.fromAPI(ctx, "latest", name)
	if apiErr == nil {
		log.Println("[easy-port] 更新清单改走 GitHub API：", err)
		return rc, nil
	}
	return nil, errors.Join(err, apiErr)
}

func (f githubFeed) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	rc, err := updateGet(ctx, connections(siteWait), url, "")
	if err == nil {
		return rc, nil
	}
	// https://github.com/<repo>/releases/download/<tag>/<name>
	tag, name, ok := strings.Cut(strings.TrimPrefix(url, f.site+"/releases/download/"), "/")
	if !ok || !strings.HasPrefix(url, f.site+"/releases/download/") || strings.Contains(name, "/") {
		return nil, err
	}
	rc, apiErr := f.fromAPI(ctx, "tags/"+tag, name)
	if apiErr == nil {
		log.Println("[easy-port] 更新包改走 GitHub API：", err)
		return rc, nil
	}
	return nil, errors.Join(err, apiErr)
}

// fromAPI 经 GitHub API 下载某个 Release（"latest" 或 "tags/<tag>"）里的文件 name。
// 用自己的连接：代理可能每条连接走不同出口，配额用完的那条会一直用完。
func (f githubFeed) fromAPI(ctx context.Context, release, name string) (io.ReadCloser, error) {
	rt := connections(0)
	rc, err := updateGet(ctx, rt, f.api+"/releases/"+release+"?t="+fresh(), "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var r struct {
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"assets"`
	}
	err = json.NewDecoder(io.LimitReader(rc, 4<<20)).Decode(&r)
	rc.Close()
	if err != nil {
		return nil, fmt.Errorf("the release %s: %w", release, err)
	}
	for _, a := range r.Assets {
		if a.Name == name {
			return updateGet(ctx, rt, a.URL, "application/octet-stream")
		}
	}
	return nil, fmt.Errorf("the release %s has no %s", release, name)
}

// siteWait 是 github.com 开始响应前最多等多久，超过就改问 API：
// 下载超时的代理大约 12 秒后才回 504。
var siteWait = 6 * time.Second // 测试会改短

// fresh 返回一个没被缓存过的查询值。
func fresh() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

// updateTransport 承载更新请求：按系统代理设置或 HTTPS_PROXY 走，与 MyGo 自己的一致。测试会替换。
var updateTransport = func() http.RoundTripper { return netproxy.Transport() }

// connections 返回一个连接独立的 transport；wait 不为 0 时，响应头在 wait 内没开始就放弃，正文可以更久。
func connections(wait time.Duration) http.RoundTripper {
	rt := updateTransport()
	if t, ok := rt.(*http.Transport); ok {
		t = t.Clone()
		t.ResponseHeaderTimeout = wait
		rt = t
	}
	return rt
}

// updateGet 经 rt 用 HTTPS 下载一个更新文件。错误文本与 MyGo 的一致
// （"GET <url>: 504 Gateway Time-out"），statusOf 据此读出状态码。
func updateGet(ctx context.Context, rt http.RoundTripper, rawURL, accept string) (io.ReadCloser, error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, fmt.Errorf("refusing to download %s: updates need HTTPS", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// 必须是 ASCII：GitHub 的文件存储拒绝其他 User-Agent。
	req.Header.Set("User-Agent", "mygo-updater")
	req.Header.Set("Cache-Control", "no-cache")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := (&http.Client{Transport: rt}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	return resp.Body, nil
}

// dirSource 从一个文件夹提供更新：当前平台的清单，以及清单里各文件（按 URL 最后一段取名）。
type dirSource string

func (d dirSource) Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error) {
	return os.Open(filepath.Join(string(d), "update-"+runtime.GOOS+"-"+runtime.GOARCH+".json"))
}

func (d dirSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	name := path.Base(url)
	if name == "." || name == "/" || name == ".." {
		return nil, fmt.Errorf("not a file of the update: %s", url)
	}
	return os.Open(filepath.Join(string(d), name))
}

// initUpdates 在启动时填好更新状态。
func (a *app) initUpdates() {
	useUpdateSource()
	s := UpdateState{Version: mygo.App.Version(), Enabled: mygo.Updater.Enabled(), Phase: UpdateIdle}
	a.upd.mu.Lock()
	a.upd.state = s
	a.upd.wake = make(chan struct{}, 1)
	a.upd.mu.Unlock()
}

// rescheduleUpdates 让 watchUpdates 立即按新计划走。
func (a *app) rescheduleUpdates() {
	a.upd.mu.Lock()
	wake := a.upd.wake
	a.upd.mu.Unlock()
	if wake == nil {
		return
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (a *app) updateState() UpdateState {
	a.upd.mu.Lock()
	defer a.upd.mu.Unlock()
	return a.upd.state
}

// setUpdate 修改更新状态并通知页面；change 返回是否真的改了。
func (a *app) setUpdate(change func(*UpdateState) bool) bool {
	a.upd.mu.Lock()
	changed := change(&a.upd.state)
	s := a.upd.state
	a.upd.mu.Unlock()
	if changed {
		_ = UpdateChanged.Broadcast(s)
	}
	return changed
}

// busy 表示这个阶段检查不去打扰。
func (p UpdatePhase) busy() bool {
	return p == UpdateDownloading || p == UpdateRestarting
}

// errInstalling 在已经在安装时返回。
var errInstalling = errors.New("正在更新")

// watchUpdates 按用户选的方式自动检查：启动后不久一次，定时检查时之后每隔几小时，或者从不。
// 改了计划立即生效；切到定时检查时，上次检查已经超过间隔就马上检查。
func (a *app) watchUpdates() {
	if !a.updateState().Enabled {
		return
	}
	time.Sleep(updateCheckDelay)
	a.upd.mu.Lock()
	wake := a.upd.wake
	a.upd.mu.Unlock()
	var last time.Time
	launched := false
	for {
		sched := a.updateSchedule()
		every := time.Duration(sched.Interval) * time.Hour
		due := false
		switch sched.Check {
		case UpdateCheckLaunch:
			due = !launched
		case UpdateCheckInterval:
			due = !launched || time.Since(last) >= every
		}
		launched = true
		if due {
			last = time.Now()
			if err := a.checkUpdates(context.Background()); err != nil {
				log.Println("[easy-port] 检查更新：", err)
			}
		}
		var next <-chan time.Time
		if sched.Check == UpdateCheckInterval {
			next = time.After(time.Until(last.Add(every)))
		}
		select {
		case <-next:
		case <-wake:
		}
	}
}

// retry 反复执行 try，直到成功、遇到重试也没用的错误，或已试 len(updateRetryWaits)+1 次。
func retry(ctx context.Context, try func() error) error {
	err := try()
	for _, wait := range updateRetryWaits {
		if err == nil || !transient(err) {
			return err
		}
		log.Println("[easy-port] 重试：", err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		err = try()
	}
	return err
}

// httpStatus 从 MyGo 更新器的错误里找出失败请求的状态码（"GET <url>: 504 Gateway Time-out"）。
var httpStatus = regexp.MustCompile(`GET \S+: (\d{3}) `)

func statusOf(err error) int {
	if m := httpStatus.FindStringSubmatch(err.Error()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// transient 表示 err 重试后可能消失：网络问题，或服务器、代理忙。
func transient(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	n := statusOf(err)
	return n == 429 || n >= 500
}

// updateProblem 用一句话说明访问更新为什么失败。
func updateProblem(err error) string {
	var ne net.Error
	switch n := statusOf(err); {
	case n == 404:
		return "GitHub 上找不到更新文件，稍后再试"
	case n == 403 || n == 429:
		return fmt.Sprintf("GitHub 限制了访问频率（%d），过一会儿再试", n)
	case n >= 500:
		return fmt.Sprintf("GitHub 暂时没有响应（%d），稍后再试；开着代理时，确认代理能访问 GitHub", n)
	case n != 0:
		return fmt.Sprintf("GitHub 拒绝了请求（%d），稍后再试", n)
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "连接 GitHub 超时，检查网络后再试；开着代理时，确认代理能访问 GitHub"
	case errors.As(err, &ne):
		return "连不上 GitHub，检查网络后再试；开着代理时，确认代理能访问 GitHub"
	}
	return "更新文件不对（内容或签名没有通过校验），或者写不进程序所在的文件夹"
}

// scheduleOf 把落盘的偏好收敛成合法的检查计划，认不出的按默认处理。
func scheduleOf(p store.Prefs) UpdateSchedule {
	s := UpdateSchedule{Check: UpdateCheckLaunch, Interval: defaultUpdateInterval}
	switch c := UpdateCheck(p.UpdateCheck); c {
	case UpdateCheckOff, UpdateCheckInterval:
		s.Check = c
	}
	if slices.Contains(updateIntervals, p.UpdateInterval) {
		s.Interval = p.UpdateInterval
	}
	return s
}

// updateSchedule 返回当前的检查计划。
func (a *app) updateSchedule() UpdateSchedule {
	if a.registry == nil {
		return scheduleOf(store.Prefs{})
	}
	return scheduleOf(a.registry.Prefs())
}

// checkUpdates 问一次有没有新版本；正在下载安装时不打扰。
func (a *app) checkUpdates(ctx context.Context) error {
	if !a.updateState().Enabled {
		return errUpdatesDisabled
	}
	a.upd.checkM.Lock()
	defer a.upd.checkM.Unlock()

	var prev UpdatePhase
	if !a.setUpdate(func(s *UpdateState) bool {
		if s.Phase.busy() {
			return false
		}
		prev, s.Phase = s.Phase, UpdateChecking
		return true
	}) {
		return nil
	}
	var up *mygo.Update
	err := retry(ctx, func() error {
		ctx, cancel := context.WithTimeout(ctx, updateCheckTimeout)
		defer cancel()
		var err error
		up, err = mygo.Updater.Check(ctx)
		return err
	})
	a.setUpdate(func(s *UpdateState) bool {
		if s.Phase != UpdateChecking {
			return false
		}
		switch {
		case err != nil:
			s.Phase = prev
		case up == nil:
			s.Phase, s.Available, s.Error = UpdateIdle, "", ""
			a.upd.found = nil
		default:
			s.Phase, s.Available, s.Progress, s.Error = UpdateAvailable, up.Version, 0, ""
			a.upd.found = up
		}
		return true
	})
	return err
}

// installUpdate 下载找到的新版本并替换当前程序，边下边告诉页面进度。
// 当前程序照常运行，重启后才是新版本。
func (a *app) installUpdate(ctx context.Context) error {
	var up *mygo.Update
	busy := false
	a.setUpdate(func(s *UpdateState) bool {
		up, busy = a.upd.found, s.Phase.busy() || s.Phase == UpdateChecking
		if up == nil || busy {
			return false
		}
		s.Phase, s.Progress, s.Error = UpdateDownloading, 0, ""
		return true
	})
	if up == nil {
		return errNoUpdate
	}
	if busy {
		return errInstalling
	}
	var last time.Time
	err := retry(ctx, func() error {
		return up.Install(ctx, func(downloaded, total int64) {
			if total <= 0 || (time.Since(last) < 100*time.Millisecond && downloaded < total) {
				return
			}
			last = time.Now()
			p := float64(downloaded) / float64(total)
			a.setUpdate(func(s *UpdateState) bool { s.Progress = p; return true })
		})
	})
	if err != nil {
		log.Println("[easy-port] 安装更新：", err)
		a.setUpdate(func(s *UpdateState) bool {
			s.Phase, s.Error = UpdateFailed, "没有更新成功，原来的版本没有改动："+updateProblem(err)+"。"
			return true
		})
		return err
	}
	a.setUpdate(func(s *UpdateState) bool { s.Phase, s.Progress = UpdateRestarting, 1; return true })
	return nil
}

var errNoUpdate = errors.New("还没有找到新版本，先检查更新")

// Updates 是绑定给前端的更新操作。
type Updates struct{ a *app }

// State 返回当前的更新状态。
func (u *Updates) State() UpdateState { return u.a.updateState() }

// Check 应用户要求立即检查一次。
func (u *Updates) Check(ctx context.Context) (UpdateState, error) {
	if err := u.a.checkUpdates(ctx); err != nil {
		if errors.Is(err, errUpdatesDisabled) {
			return u.a.updateState(), err
		}
		return u.a.updateState(), errors.New("检查更新失败：" + updateProblem(err))
	}
	return u.a.updateState(), nil
}

// Install 下载找到的新版本并重启进去。立即返回，进度经 updateChanged 事件通知。
// 重启会断开所有映射；标了「下次启动时自动映射」的会重建，但链接是新的。
func (u *Updates) Install() error {
	u.a.upd.mu.Lock()
	found := u.a.upd.found != nil
	u.a.upd.mu.Unlock()
	if !found {
		return errNoUpdate
	}
	go func() {
		if u.a.installUpdate(context.Background()) != nil {
			return
		}
		// 先让页面显示「马上重新打开」再退出。
		time.Sleep(400 * time.Millisecond)
		mygo.App.Relaunch()
	}()
	return nil
}

// Schedule 返回自动检查更新的设置。
func (u *Updates) Schedule() UpdateSchedule { return u.a.updateSchedule() }

// SetSchedule 设定自动检查更新：不自动检查、启动时检查，或启动时检查并每隔 hours 小时
// （1、6 或 24）检查。hours 不论哪种方式都会保存。
func (u *Updates) SetSchedule(check UpdateCheck, hours int) (UpdateSchedule, error) {
	switch check {
	case UpdateCheckOff, UpdateCheckLaunch, UpdateCheckInterval:
	default:
		return UpdateSchedule{}, fmt.Errorf("不认识的检查方式：%s", check)
	}
	if !slices.Contains(updateIntervals, hours) {
		return UpdateSchedule{}, errors.New("检查间隔只能是 1、6 或 24 小时")
	}
	u.a.registry.UpdatePrefs(func(p *store.Prefs) {
		p.UpdateCheck, p.UpdateInterval = string(check), hours
	})
	u.a.rescheduleUpdates()
	return u.a.updateSchedule(), nil
}
