// Package cloudflare 用 Cloudflare API 管理自有域名绑定所需的云端资源：
// 远程管理的 Named Tunnel、它的转发规则，以及指向它的 DNS CNAME 记录。
//
// 只用标准库 net/http，不引入官方 SDK：用到的接口只有十个左右，SDK 会带进大量依赖。
// 本包实现 tunnel.Domains，注册表通过接口调用，不知道这里的细节（不变量 1）。
//
// 安全约定：API Token 只出现在 Authorization 请求头里，不进 URL、日志与错误信息。
package cloudflare

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL 是 Cloudflare API v4 的地址。测试用 httptest 地址替换。
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// requestTimeout 是单次 API 调用的上限。Cloudflare 正常在 1 秒内响应。
const requestTimeout = 20 * time.Second

// PermissionsHint 是 Token 需要的权限，错误文案与界面说明共用这一处。
const PermissionsHint = "Cloudflare Tunnel 编辑、DNS 编辑、Zone 读取"

// client 是带 Token 的一次性 API 客户端。
type client struct {
	base  string
	token string
	http  *http.Client
}

type apiMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type envelope struct {
	Success    bool            `json:"success"`
	Errors     []apiMessage    `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo *struct {
		Page       int `json:"page"`
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
}

// APIError 是 Cloudflare 返回的失败响应。
type APIError struct {
	Status int
	Codes  []int
	Msg    string
}

// authCodes 是「Token 无效 / 权限不足」类错误码。
var authCodes = map[int]bool{9106: true, 9109: true, 10000: true, 10001: true}

func (e *APIError) Error() string {
	if e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden || e.auth() {
		return "Cloudflare 拒绝了请求：Token 无效或权限不足（需要 " + PermissionsHint + "）"
	}
	if e.Msg == "" {
		return fmt.Sprintf("Cloudflare 返回错误（HTTP %d），请稍后重试", e.Status)
	}
	return "Cloudflare 返回错误：" + e.Msg
}

func (e *APIError) auth() bool {
	for _, c := range e.Codes {
		if authCodes[c] {
			return true
		}
	}
	return false
}

// isNotFound 报告错误是否为「资源不存在」。删除路径把它当成功：要删的东西已经没了。
func isNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

func isForbidden(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == http.StatusForbidden || ae.Status == http.StatusUnauthorized || ae.auth())
}

// do 发起请求并解出 result。out 为 nil 时丢弃 result。
func (c *client) do(method, path string, query url.Values, body, out any) (*envelope, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// 不回显 err 原文：它带着完整 URL，对用户没有帮助
		return nil, errors.New("连不上 Cloudflare API，请检查网络后重试")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, errors.New("读取 Cloudflare 响应失败，请稍后重试")
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, &APIError{Status: resp.StatusCode}
	}
	if resp.StatusCode >= 300 || !env.Success {
		ae := &APIError{Status: resp.StatusCode}
		msgs := make([]string, 0, len(env.Errors))
		for _, m := range env.Errors {
			ae.Codes = append(ae.Codes, m.Code)
			msgs = append(msgs, m.Message)
		}
		ae.Msg = strings.Join(msgs, "；")
		return nil, ae
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return nil, errors.New("Cloudflare 响应格式不认识，请稍后重试")
		}
	}
	return &env, nil
}

type zone struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Account struct {
		ID string `json:"id"`
	} `json:"account"`
}

// zones 列出 Token 可见的全部域名（自动翻页）。
func (c *client) zones() ([]zone, error) {
	var all []zone
	for page := 1; ; page++ {
		var batch []zone
		q := url.Values{"per_page": {"50"}, "page": {strconv.Itoa(page)}}
		env, err := c.do(http.MethodGet, "/zones", q, nil, &batch)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(batch) == 0 {
			return all, nil
		}
	}
}

func (c *client) zone(id string) (zone, error) {
	var z zone
	_, err := c.do(http.MethodGet, "/zones/"+url.PathEscape(id), nil, nil, &z)
	return z, err
}

// tunnelAccess 用一次只读列举验证 Token 有没有该账号的隧道权限。
func (c *client) tunnelAccess(accountID string) error {
	q := url.Values{"per_page": {"1"}, "is_deleted": {"false"}}
	_, err := c.do(http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel", q, nil, nil)
	return err
}

func (c *client) createTunnel(accountID, name string) (string, error) {
	var res struct {
		ID string `json:"id"`
	}
	body := map[string]any{"name": name, "config_src": "cloudflare"}
	if _, err := c.do(http.MethodPost, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel", nil, body, &res); err != nil {
		return "", err
	}
	if res.ID == "" {
		return "", errors.New("Cloudflare 没有返回隧道 ID，请稍后重试")
	}
	return res.ID, nil
}

func tunnelPath(accountID, tunnelID string) string {
	return "/accounts/" + url.PathEscape(accountID) + "/cfd_tunnel/" + url.PathEscape(tunnelID)
}

// putIngress 写转发规则：hostname → 本机端口，其余一律 404。
func (c *client) putIngress(accountID, tunnelID, hostname string, port uint16) error {
	body := map[string]any{"config": map[string]any{"ingress": []map[string]any{
		{"hostname": hostname, "service": "http://localhost:" + strconv.Itoa(int(port))},
		{"service": "http_status:404"},
	}}}
	_, err := c.do(http.MethodPut, tunnelPath(accountID, tunnelID)+"/configurations", nil, body, nil)
	return err
}

func (c *client) tunnelToken(accountID, tunnelID string) (string, error) {
	var token string
	if _, err := c.do(http.MethodGet, tunnelPath(accountID, tunnelID)+"/token", nil, nil, &token); err != nil {
		return "", err
	}
	if token == "" {
		return "", errors.New("Cloudflare 没有返回隧道 Token，请稍后重试")
	}
	return token, nil
}

func (c *client) cleanupConnections(accountID, tunnelID string) error {
	_, err := c.do(http.MethodDelete, tunnelPath(accountID, tunnelID)+"/connections", nil, nil, nil)
	return err
}

func (c *client) deleteTunnel(accountID, tunnelID string) error {
	_, err := c.do(http.MethodDelete, tunnelPath(accountID, tunnelID), nil, nil, nil)
	return err
}

type dnsRecord struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

func dnsPath(zoneID string) string { return "/zones/" + url.PathEscape(zoneID) + "/dns_records" }

// recordsNamed 列出该主机名上的全部记录（任意类型），用于绑定前的冲突检查。
func (c *client) recordsNamed(zoneID, name string) ([]dnsRecord, error) {
	var recs []dnsRecord
	q := url.Values{"name": {name}, "per_page": {"50"}}
	_, err := c.do(http.MethodGet, dnsPath(zoneID), q, nil, &recs)
	return recs, err
}

// allRecords 列出域名下的全部记录（自动翻页）。
func (c *client) allRecords(zoneID string) ([]dnsRecord, error) {
	var all []dnsRecord
	for page := 1; ; page++ {
		var batch []dnsRecord
		q := url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}
		env, err := c.do(http.MethodGet, dnsPath(zoneID), q, nil, &batch)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if env.ResultInfo == nil || page >= env.ResultInfo.TotalPages || len(batch) == 0 {
			return all, nil
		}
	}
}

// record 取一条记录；不存在时返回 nil, nil。
func (c *client) record(zoneID, id string) (*dnsRecord, error) {
	var rec dnsRecord
	_, err := c.do(http.MethodGet, dnsPath(zoneID)+"/"+url.PathEscape(id), nil, nil, &rec)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (c *client) createCNAME(zoneID, name, target, comment string) (string, error) {
	var rec dnsRecord
	body := map[string]any{
		"type": "CNAME", "name": name, "content": target,
		// 必须走代理：tunnel 的 CNAME 不开代理就解析到一个不可访问的地址
		"proxied": true, "ttl": 1, "comment": comment,
	}
	if _, err := c.do(http.MethodPost, dnsPath(zoneID), nil, body, &rec); err != nil {
		return "", err
	}
	if rec.ID == "" {
		return "", errors.New("Cloudflare 没有返回 DNS 记录 ID，请稍后重试")
	}
	return rec.ID, nil
}

func (c *client) deleteRecord(zoneID, id string) error {
	_, err := c.do(http.MethodDelete, dnsPath(zoneID)+"/"+url.PathEscape(id), nil, nil, nil)
	return err
}
