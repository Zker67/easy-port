package tunnel

// 自有域名绑定的抽象。
//
// 注册表只依赖这里的接口，不知道 Cloudflare API 的细节（实现在 internal/cloudflare）。
// 云端资源（隧道、DNS 记录）的创建与删除都经由它，注册表负责「什么时候调」：
// 绑定、解绑、删除映射、清空历史四条路径。

import (
	"context"
	"errors"

	"github.com/Zker67/easy-port/internal/store"
)

// Zone 是账号下的一个域名。
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Active：域名已在 Cloudflare 生效（NS 已切过去），否则绑了也访问不到。
	Active bool `json:"active"`
}

// Domains 管理自有域名在云端的资源。
type Domains interface {
	// Configured 报告是否已有可用的账号凭据。
	Configured() bool
	// Zones 列出账号下的域名。
	Zones() ([]Zone, error)
	// Bind 在 zoneID 下为 sub.<域名> 建隧道、写转发规则（→ localhost:port）、建 DNS 记录。
	// 任一步失败须回滚已建的资源。主机名已有 DNS 记录时必须拒绝，不得覆盖。
	Bind(zoneID, sub string, port uint16) (store.Domain, error)
	// Unbind 删除 Bind 建的 DNS 记录与隧道。调用前进程必须已停。已不存在的资源视为删除成功。
	Unbind(d store.Domain) error
	// RunToken 取隧道的运行 Token，供 cloudflared 连接。
	RunToken(d store.Domain) (string, error)
}

func hostOf(d *store.Domain) *string {
	if d == nil {
		return nil
	}
	h := d.Hostname
	return &h
}

// domainsReady 返回可用的 Domains，未配置时返回 ErrDomainsNotConfigured。
func (r *Registry) domainsReady() (Domains, error) {
	r.mu.Lock()
	d := r.domains
	r.mu.Unlock()
	if d == nil || !d.Configured() {
		return nil, newErr(ErrDomainsNotConfigured)
	}
	return d, nil
}

// SetDomains 接入自有域名能力。不接入时绑定相关操作一律报「未配置」。
func (r *Registry) SetDomains(d Domains) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.domains = d
}

// SetCloudflareSnapshot 更新随快照一起落盘的 Cloudflare 配置，并立即写盘。理由同 SetWebSnapshot。
func (r *Registry) SetCloudflareSnapshot(c store.Cloudflare) {
	r.mu.Lock()
	r.cloudflare = c
	r.mu.Unlock()
	r.persist()
}

// CloudflareSnapshot 读回落盘的 Cloudflare 配置。
func (r *Registry) CloudflareSnapshot() store.Cloudflare {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cloudflare
}

// BoundCount 返回绑定了自有域名的条目数。移除 Token 前据此拒绝：
// 没了凭据，云端那些隧道和 DNS 记录就再也删不掉了。
func (r *Registry) BoundCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.entries {
		if e.domain != nil {
			n++
		}
	}
	return n
}

// BoundZoneIDs 返回已绑定条目用到的域名 ID（去重）。更换 Token 时据此确认新 Token 仍管得到它们。
func (r *Registry) BoundZoneIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, e := range r.entries {
		if e.domain != nil && !seen[e.domain.ZoneID] {
			seen[e.domain.ZoneID] = true
			out = append(out, e.domain.ZoneID)
		}
	}
	return out
}

// spawn 按条目是否绑定域名选择隧道形态。ctx 取消时放弃等待（见 Provider）。
func (r *Registry) spawn(ctx context.Context, port uint16, d *store.Domain) (*Spawned, error) {
	if d == nil {
		return r.provider.Spawn(ctx, port)
	}
	ds, err := r.domainsReady()
	if err != nil {
		return nil, err
	}
	token, err := ds.RunToken(*d)
	if err != nil {
		return nil, err
	}
	return r.provider.SpawnNamed(ctx, token, d.Hostname)
}

// get 返回条目快照；不存在时返回零值。
func (r *Registry) get(id string) Tunnel {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[id]; ok {
		t := e.tunnel
		t.Tags = append([]string{}, t.Tags...)
		return t
	}
	return Tunnel{}
}

// BindDomain 给一条映射绑定自有域名 sub.<zone>。
//
// 正在运行的映射会断开后用新域名重连（链接随之改变）；已断开的只记下绑定，下次建立时生效。
// 云端资源建好后才写入条目，失败时什么都不留。
func (r *Registry) BindDomain(id, zoneID, sub string) (Tunnel, error) {
	ds, err := r.domainsReady()
	if err != nil {
		return Tunnel{}, err
	}
	r.mu.Lock()
	e, ok := r.entries[id]
	switch {
	case !ok:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrTunnelNotFound)
	case e.domain != nil:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrAlreadyBound)
	case e.busy:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrBusy)
	case e.attempt != nil:
		// 正在拉起的进程用的是旧形态，此时改绑会让云端配置与进程对不上
		r.mu.Unlock()
		return Tunnel{}, &Error{Kind: ErrStarting, Port: e.tunnel.Port}
	}
	e.busy = true
	port, label := e.tunnel.Port, e.tunnel.Label
	r.mu.Unlock()

	d, err := ds.Bind(zoneID, sub, port)

	r.mu.Lock()
	// busy 期间 Remove / Purge 会跳过本条，因此条目一定还在
	e.busy = false
	if err != nil {
		r.mu.Unlock()
		return Tunnel{}, err
	}
	e.domain = &d
	e.tunnel.Hostname = hostOf(&d)
	wasActive := e.proc != nil
	r.mu.Unlock()
	r.persist()

	if !wasActive {
		return r.get(id), nil
	}
	return r.reconnect(id, port, label, "域名已绑定，但切换到新域名失败：")
}

// UnbindDomain 解绑自有域名：先停进程，再删云端的 DNS 记录与隧道。
//
// 删除失败时保留绑定（进程已停），用户可以再试一次，不会留下 Easy Port 管不到的云端资源。
// 解绑前在运行的，成功后改用随机链接重连。
func (r *Registry) UnbindDomain(id string) (Tunnel, error) {
	ds, err := r.domainsReady()
	if err != nil {
		return Tunnel{}, err
	}
	r.mu.Lock()
	e, ok := r.entries[id]
	switch {
	case !ok:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrTunnelNotFound)
	case e.domain == nil:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrNotBound)
	case e.busy:
		r.mu.Unlock()
		return Tunnel{}, newErr(ErrBusy)
	case e.attempt != nil:
		r.mu.Unlock()
		return Tunnel{}, &Error{Kind: ErrStarting, Port: e.tunnel.Port}
	}
	e.busy = true
	d := *e.domain
	wasActive := e.proc != nil
	port, label := e.tunnel.Port, e.tunnel.Label
	stopLocked(e)
	r.mu.Unlock()

	err = ds.Unbind(d)

	r.mu.Lock()
	e.busy = false
	if err != nil {
		r.mu.Unlock()
		r.persist()
		return r.get(id), errors.New("解绑没完成，映射已断开、绑定仍保留，可以再试一次：" + err.Error())
	}
	e.domain = nil
	e.tunnel.Hostname = nil
	r.mu.Unlock()
	r.persist()

	if !wasActive {
		return r.get(id), nil
	}
	t, err := r.Establish(port, label, id)
	if err != nil {
		msg := "已解绑，但改回随机链接失败：" + err.Error()
		if !superseded(err) {
			r.MarkFailed(id, msg)
		}
		return r.get(id), errors.New(msg)
	}
	return t, nil
}

// reconnect 断开后按条目当前的形态重新建立，失败时把原因写到条目上。
func (r *Registry) reconnect(id string, port uint16, label *string, prefix string) (Tunnel, error) {
	r.Stop(id)
	t, err := r.Establish(port, label, id)
	if err != nil {
		msg := prefix + err.Error()
		if !superseded(err) {
			r.MarkFailed(id, msg)
		}
		return r.get(id), errors.New(msg)
	}
	return t, nil
}

// releaseDomain 删除一条绑定在云端的资源，供删除映射与清空历史使用。
func (r *Registry) releaseDomain(d store.Domain) error {
	ds, err := r.domainsReady()
	if err != nil {
		return err
	}
	if err := ds.Unbind(d); err != nil {
		return &Error{Kind: ErrDomainCleanup, Detail: err.Error()}
	}
	return nil
}

// stopLocked 停掉条目的进程（建立中的就取消建立）并置为已断开，调用方持有 r.mu。
func stopLocked(e *entry) {
	e.abortStart()
	if e.proc != nil {
		e.proc.kill()
		e.proc = nil
	}
	e.cancelExpiry()
	e.tunnel.Status = Stopped
	e.tunnel.PublicURL = nil
}
