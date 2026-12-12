// Package store 负责隧道配置与计数的落盘。
//
// 见 AGENTS.md 不变量 3：持久化数据量极小，用单个 JSON 文件，不引入数据库。
//
// 关键设计（勿改成缓存 URL）：**公网链接不落盘**。
// cloudflared Quick Tunnel 的域名由边缘在进程存活期间临时分配，进程退出即失效且
// 不可复用，缓存下来只会得到一条打不开的死链；同时不变量 6 要求链接不留存。
// 因此这里只存用户**意图**（端口 / 备注 / 是否自动重连 / 收藏 / 归档），恢复时重新 spawn 拿新链接。
//
// 唯一的例外是 Site（站点标题与图标）：它落盘只为让列表启动即有名字可认，
// 且每次启动都会重新探测校验、不一致就覆盖，因此不属于「缓存失效数据」。
//
// 自有域名（Tunnel.Domain）也不属于「缓存的链接」：它是用户选定、重启后仍然有效的地址，
// 本身就是用户意图，因此落盘。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Version 是落盘格式版本号，预留迁移位。
const Version = 1

// FileName 是状态文件名。
const FileName = "state.json"

// SiteInfo 是被映射的本机服务的站点信息。
type SiteInfo struct {
	// Title 是网页标题（<title>），取不到时为 nil。
	Title *string `json:"title"`
	// Icon 是 favicon 的 data URI，取不到时为 nil。
	Icon *string `json:"icon"`
}

// Equal 用于启动后重新探测时比对新旧结果，只在真正变化时才覆盖落盘值。
func (s *SiteInfo) Equal(o *SiteInfo) bool {
	if s == nil || o == nil {
		return s == nil && o == nil
	}
	return eqPtr(s.Title, o.Title) && eqPtr(s.Icon, o.Icon)
}

func eqPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Tunnel 是单条隧道的可持久化部分。
//
// 刻意不含 id（每次运行重新生成）、publicUrl、status（都是运行态）。
// 新增字段缺失时按零值读取，因此加字段不必递增 Version。
type Tunnel struct {
	Port  uint16  `json:"port"`
	Label *string `json:"label"`
	// AutoStart：下次启动时是否自动重新建立。
	AutoStart bool `json:"autoStart"`
	// Archived：归档后从「映射」页隐藏，但仍保留在「历史」页。
	Archived bool `json:"archived"`
	// Favorite：收藏的映射在「映射」页置顶成独立分区。
	Favorite bool `json:"favorite"`
	// Site 是上次探测到的站点标题与图标。落盘只为启动即有名字可认，
	// 每次重新建立映射都会再探测一次，结果不同就覆盖。
	Site *SiteInfo `json:"site"`
	// Tags 是人工分类标签。与 Label（备注）不同，可有多个且跨端口复用。
	Tags []string `json:"tags"`
	// Domain 是绑定的自有域名，nil 表示用随机链接（Quick Tunnel）。
	//
	// 与随机链接不同，它是用户选定的、重启后不变的地址，因此**要落盘**（2026-12-07 用户确认）；
	// 云端资源 ID 也一并存下，解绑和删除时才能精确删掉 Easy Port 自己建的那几样。
	Domain *Domain `json:"domain,omitempty"`
}

// Domain 是一条映射绑定的自有域名及其在 Cloudflare 上对应的资源。
//
// 刻意不存隧道的运行 Token：每次建立时用 API 现取，落盘的敏感信息越少越好。
type Domain struct {
	// Hostname 是完整主机名，如 demo.example.com。
	Hostname    string `json:"hostname"`
	ZoneID      string `json:"zoneId"`
	AccountID   string `json:"accountId"`
	TunnelID    string `json:"tunnelId"`
	DNSRecordID string `json:"dnsRecordId"`
}

// Cloudflare 是自有域名功能的账号配置。
type Cloudflare struct {
	// TokenEnc 是用 DPAPI 加密后的 API Token（见 internal/secret），**从不存明文**。
	TokenEnc *string `json:"tokenEnc,omitempty"`
}

// WebConsole 是 Web 控制台的可持久化部分。
//
// publicUrl 与 status 是运行态，不落盘。
// TokenHash 落盘是必要的（否则每次重启都要重配），但**只存哈希不存明文**。
type WebConsole struct {
	Port      *uint16 `json:"port"`
	Label     *string `json:"label"`
	TokenHash *string `json:"tokenHash"`
	// AutoStart：开机自动开启。**默认关闭**：开着意味着开机即在公网挂一个控制入口。
	AutoStart bool `json:"autoStart"`
}

// State 是落盘状态整体。
type State struct {
	Version int `json:"version"`
	// TotalCreated 是历史累计创建成功数量（跨重启累加）。
	TotalCreated uint64   `json:"totalCreated"`
	Tunnels      []Tunnel `json:"tunnels"`
	// Web 是 Web 控制台的配置；旧文件缺这一段也能读。
	Web WebConsole `json:"web"`
	// Prefs 是应用级偏好；旧文件缺这一段也能读。
	Prefs Prefs `json:"prefs"`
	// Cloudflare 是自有域名功能的账号配置；旧文件缺这一段也能读。
	Cloudflare Cloudflare `json:"cloudflare"`
}

// Prefs 是应用级偏好。取值由读取方校验，认不出的按默认处理，
// 因此这里只管原样存取。
type Prefs struct {
	// Theme 是外观：system / light / dark，缺省按 system。
	Theme string `json:"theme,omitempty"`
	// UpdateCheck 是自动检查更新的方式：off / launch / interval，缺省按 launch。
	UpdateCheck string `json:"updateCheck,omitempty"`
	// UpdateInterval 是定时检查的间隔小时数：1 / 6 / 24，缺省按 24。
	UpdateInterval int `json:"updateInterval,omitempty"`
	// CloseAction 是关闭主窗口时的行为：tray（缩到托盘，映射继续运行）/ quit（退出），缺省按 quit。
	CloseAction string `json:"closeAction,omitempty"`
}

// Default 返回空状态。
func Default() State {
	return State{Version: Version, Tunnels: []Tunnel{}}
}

// Store 是状态文件的读写器。
//
// path 为空时（无法确定配置目录）降级为纯内存运行：
// 读返回默认值，写静默跳过，不阻断应用可用性。
type Store struct {
	path string
}

// New 用给定文件路径构造；path 为空即内存模式。
func New(path string) *Store { return &Store{path: path} }

// InDir 基于配置目录构造。
func InDir(dir string) *Store { return New(filepath.Join(dir, FileName)) }

// Path 返回状态文件路径，内存模式为空。
func (s *Store) Path() string { return s.path }

// Load 读取落盘状态。
//
// 任何失败（文件不存在 / JSON 损坏 / 版本不认识）都退回默认值，
// 只在返回值里附带一条面向用户的告警，绝不阻断启动。
func (s *Store) Load() (State, string) {
	if s.path == "" {
		return Default(), "无法定位配置目录，本次运行不会保存隧道配置"
	}

	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		// 首次运行没有文件属正常情况，不告警。
		return Default(), ""
	}
	if err != nil {
		return Default(), fmt.Sprintf("读取配置失败，已从空列表启动：%v", err)
	}

	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return Default(), fmt.Sprintf("配置文件已损坏，已从空列表启动：%v", err)
	}
	if st.Version != Version {
		// 版本不认识时不猜测字段含义，保守退回默认值。
		return Default(), fmt.Sprintf("配置版本 %d 不受支持（当前 %d），已从空列表启动", st.Version, Version)
	}
	if st.Tunnels == nil {
		st.Tunnels = []Tunnel{}
	}
	for i := range st.Tunnels {
		if st.Tunnels[i].Tags == nil {
			st.Tunnels[i].Tags = []string{}
		}
	}
	return st, ""
}

// Save 原子写入：先写临时文件再 rename，避免中途失败留下半个 JSON。
func (s *Store) Save(st State) error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if st.Tunnels == nil {
		st.Tunnels = []Tunnel{}
	}
	for i := range st.Tunnels {
		if st.Tunnels[i].Tags == nil {
			st.Tunnels[i].Tags = []string{}
		}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	// Go 在 Windows 上用 MoveFileEx(MOVEFILE_REPLACE_EXISTING)，目标已存在也能覆盖。
	return os.Rename(tmp, s.path)
}
