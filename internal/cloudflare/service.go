package cloudflare

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

// labelRe 是单段子域名前缀：字母数字开头结尾，中间可有连字符，最长 63。
//
// **只允许一段**（demo，不允许 a.b）：Cloudflare 免费的 Universal SSL 证书只覆盖
// *.example.com 这一级，多级子域名绑上去 HTTPS 会报证书错误。
var labelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// tunnelDeleteAttempts：进程刚停时边缘上可能还挂着连接，删隧道会被拒，稍等重试。
const tunnelDeleteAttempts = 4

// Service 持有解密后的 API Token，实现 tunnel.Domains。
//
// Token 明文只在内存里；落盘的是 DPAPI 密文，由上层（app.go）负责加解密与写盘。
type Service struct {
	mu    sync.Mutex
	token string
	base  string
	http  *http.Client
	// retryDelay 是删隧道重试的间隔，测试里调短。
	retryDelay time.Duration
}

var _ tunnel.Domains = (*Service)(nil)

// NewService 构造服务；base 为空时用 DefaultBaseURL。
func NewService(base string) *Service {
	if base == "" {
		base = DefaultBaseURL
	}
	return &Service{
		base:       strings.TrimRight(base, "/"),
		http:       &http.Client{Timeout: requestTimeout},
		retryDelay: 1500 * time.Millisecond,
	}
}

func (s *Service) clientFor(token string) *client {
	return &client{base: s.base, token: token, http: s.http}
}

// current 返回带当前 Token 的客户端；未配置时报错。
func (s *Service) current() (*client, error) {
	s.mu.Lock()
	t := s.token
	s.mu.Unlock()
	if t == "" {
		return nil, &tunnel.Error{Kind: tunnel.ErrDomainsNotConfigured}
	}
	return s.clientFor(t), nil
}

// Configured 报告是否已有 Token。
func (s *Service) Configured() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token != ""
}

// Use 启用一个（已验证过的）Token。
func (s *Service) Use(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = token
}

// Clear 丢弃内存中的 Token。
func (s *Service) Clear() { s.Use("") }

// Verify 校验一个新 Token：能列出域名，且对域名所在账号有隧道权限。
// 只读，不改任何云端资源。通过时返回域名列表。
func (s *Service) Verify(token string) ([]tunnel.Zone, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("请粘贴 Cloudflare API Token")
	}
	c := s.clientFor(token)
	zs, err := c.zones()
	if err != nil {
		return nil, err
	}
	if len(zs) == 0 {
		return nil, errors.New("这个 Token 看不到任何域名：请确认授予了 Zone 读取权限，并且范围包含你的域名")
	}
	// 域名可能分属多个账号，逐个账号检查一次隧道权限
	checked := map[string]bool{}
	for _, z := range zs {
		if checked[z.Account.ID] {
			continue
		}
		checked[z.Account.ID] = true
		if err := c.tunnelAccess(z.Account.ID); err != nil {
			if isForbidden(err) {
				return nil, errors.New("这个 Token 缺少「Cloudflare Tunnel 编辑」权限，请在 Cloudflare 后台给它加上")
			}
			return nil, err
		}
	}
	return toZones(zs), nil
}

func toZones(zs []zone) []tunnel.Zone {
	out := make([]tunnel.Zone, 0, len(zs))
	for _, z := range zs {
		out = append(out, tunnel.Zone{ID: z.ID, Name: z.Name, Active: z.Status == "active"})
	}
	slices.SortFunc(out, func(a, b tunnel.Zone) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Zones 列出账号下的域名，按名称排序。
func (s *Service) Zones() ([]tunnel.Zone, error) {
	c, err := s.current()
	if err != nil {
		return nil, err
	}
	zs, err := c.zones()
	if err != nil {
		return nil, err
	}
	return toZones(zs), nil
}

// Record 是域名下一条占用主机名的记录，供「域名」页展示哪些子域名已被占用。
type Record struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
	// Tunnel：CNAME 指向某条 Cloudflare Tunnel（不一定是 Easy Port 建的）。
	Tunnel bool `json:"tunnel"`
}

// hostTypes 是「占用一个主机名、指向某个服务」的记录类型。
// MX / TXT / CAA 等是邮件与验证用的，不代表子域名被某个服务占用，不列出。
var hostTypes = map[string]bool{"A": true, "AAAA": true, "CNAME": true}

// Records 列出域名下的 A / AAAA / CNAME 记录，按主机名排序。只读。
func (s *Service) Records(zoneID string) ([]Record, error) {
	c, err := s.current()
	if err != nil {
		return nil, err
	}
	recs, err := c.allRecords(zoneID)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, r := range recs {
		if !hostTypes[strings.ToUpper(r.Type)] {
			continue
		}
		out = append(out, Record{
			ID: r.ID, Type: r.Type, Name: r.Name, Content: r.Content, Proxied: r.Proxied,
			Tunnel: strings.EqualFold(r.Type, "CNAME") && strings.HasSuffix(strings.ToLower(r.Content), ".cfargotunnel.com"),
		})
	}
	slices.SortFunc(out, func(a, b Record) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Type, b.Type)
	})
	return out, nil
}

// NormalizeSub 规范化并校验子域名前缀。
func NormalizeSub(sub string) (string, error) {
	sub = strings.ToLower(strings.TrimSpace(sub))
	if sub == "" {
		return "", errors.New("请填写子域名前缀，例如 demo")
	}
	if strings.Contains(sub, ".") {
		return "", errors.New("子域名只能有一段（例如 demo），不能带点：Cloudflare 免费证书不覆盖多级子域名")
	}
	if !labelRe.MatchString(sub) {
		return "", errors.New("子域名只能用小写字母、数字和连字符，且不能以连字符开头或结尾，最长 63 个字符")
	}
	return sub, nil
}

// cnameTarget 是指向隧道的 CNAME 目标。
func cnameTarget(tunnelID string) string { return tunnelID + ".cfargotunnel.com" }

// Bind 建隧道 → 写转发规则 → 建 CNAME。任一步失败都删掉已建的隧道。
//
// 主机名上已有任何记录时拒绝：那可能是用户已在用的服务（例如指向 VPS 的 A 记录）。
func (s *Service) Bind(zoneID, sub string, port uint16) (store.Domain, error) {
	c, err := s.current()
	if err != nil {
		return store.Domain{}, err
	}
	sub, err = NormalizeSub(sub)
	if err != nil {
		return store.Domain{}, err
	}
	z, err := c.zone(zoneID)
	if err != nil {
		return store.Domain{}, err
	}
	if z.Status != "active" {
		return store.Domain{}, fmt.Errorf("域名 %s 还没在 Cloudflare 生效（状态 %s），生效后再绑定", z.Name, z.Status)
	}
	hostname := sub + "." + z.Name

	existing, err := c.recordsNamed(z.ID, hostname)
	if err != nil {
		return store.Domain{}, err
	}
	if len(existing) > 0 {
		return store.Domain{}, fmt.Errorf("%s 已有一条 %s 记录，Easy Port 不会覆盖它。换个子域名，或先到 Cloudflare 删掉那条记录", hostname, existing[0].Type)
	}

	name := tunnelName(hostname)
	tunnelID, err := c.createTunnel(z.Account.ID, name)
	if err != nil {
		return store.Domain{}, err
	}
	// 回滚：后续任一步失败都删掉刚建的隧道，不留半成品
	fail := func(cause error) (store.Domain, error) {
		if rbErr := s.deleteTunnel(c, z.Account.ID, tunnelID); rbErr != nil {
			return store.Domain{}, fmt.Errorf("%v；另外清理刚建的隧道失败，请到 Cloudflare Zero Trust → 网络 → 隧道 手动删除「%s」", cause, name)
		}
		return store.Domain{}, cause
	}
	if err := c.putIngress(z.Account.ID, tunnelID, hostname, port); err != nil {
		return fail(err)
	}
	recordID, err := c.createCNAME(z.ID, hostname, cnameTarget(tunnelID), fmt.Sprintf("Easy Port 创建，映射 localhost:%d", port))
	if err != nil {
		return fail(err)
	}
	return store.Domain{
		Hostname:    hostname,
		ZoneID:      z.ID,
		AccountID:   z.Account.ID,
		TunnelID:    tunnelID,
		DNSRecordID: recordID,
	}, nil
}

// tunnelName 生成隧道名：带上主机名便于在 Cloudflare 后台认出来，加随机后缀避免与残留的同名隧道冲突。
func tunnelName(hostname string) string {
	var b [3]byte
	rand.Read(b[:])
	return "easy-port-" + strings.ReplaceAll(hostname, ".", "-") + "-" + hex.EncodeToString(b[:])
}

// Unbind 删 DNS 记录与隧道。已不存在的视为已删除。
//
// DNS 记录只在**仍指向本隧道**时才删：用户若在 Cloudflare 后台把它改作他用，就不该被我们删掉。
func (s *Service) Unbind(d store.Domain) error {
	c, err := s.current()
	if err != nil {
		return err
	}
	if d.DNSRecordID != "" {
		rec, err := c.record(d.ZoneID, d.DNSRecordID)
		if err != nil {
			return err
		}
		if rec != nil && strings.EqualFold(rec.Type, "CNAME") && strings.EqualFold(rec.Content, cnameTarget(d.TunnelID)) {
			if err := c.deleteRecord(d.ZoneID, d.DNSRecordID); err != nil && !isNotFound(err) {
				return err
			}
		}
	}
	return s.deleteTunnel(c, d.AccountID, d.TunnelID)
}

// deleteTunnel 先清掉残留连接再删隧道；边缘上连接未断干净时会被拒，稍等重试。
func (s *Service) deleteTunnel(c *client, accountID, tunnelID string) error {
	var err error
	for i := range tunnelDeleteAttempts {
		if i > 0 {
			time.Sleep(s.retryDelay)
		}
		if cErr := c.cleanupConnections(accountID, tunnelID); cErr != nil && isNotFound(cErr) {
			return nil
		}
		err = c.deleteTunnel(accountID, tunnelID)
		if err == nil || isNotFound(err) {
			return nil
		}
		if isForbidden(err) {
			return err
		}
	}
	return err
}

// RunToken 取隧道的运行 Token。
func (s *Service) RunToken(d store.Domain) (string, error) {
	c, err := s.current()
	if err != nil {
		return "", err
	}
	t, err := c.tunnelToken(d.AccountID, d.TunnelID)
	if isNotFound(err) {
		return "", fmt.Errorf("Cloudflare 上找不到 %s 对应的隧道（可能在后台被删了），请解绑后重新绑定", d.Hostname)
	}
	return t, err
}
