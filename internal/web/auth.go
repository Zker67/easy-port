// Package web 是 Web 远程控制台：内嵌 HTTP 服务 + 特别端口。
//
// 与普通映射的本质区别：普通映射暴露的是**用户自己的服务**，
// 这里暴露的是 **Easy Port 自己的控制面**——拿到 URL 与 token 的人
// 能在本机开关任意端口的公网映射（不变量 11）。安全设计见
// plans/2026-09-10-web-console/02-security.md，**删改任何一条前先读那份文档**。
package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	// secretBytes：token 与 session id 的随机字节数。32 字节 → 43 字符 base64url。
	secretBytes = 32
	// SessionTTL 是会话有效期：手机上不必频繁重登，但也不无限期。
	SessionTTL = 12 * time.Hour
	// maxFailuresPerSource：同一来源连续失败几次后锁定。
	maxFailuresPerSource = 5
	// lockout 是来源被锁定的时长。
	lockout = 15 * time.Minute
	// 全局兜底：每个窗口最多这么多次登录尝试，不依赖任何请求头，伪造来源绕不过去。
	maxGlobalAttempts = 30
	globalWindow      = time.Minute
)

// Argon2id 参数。m=19 MiB、t=2、p=1 是 OWASP 推荐值，也是 Rust 版所用 argon2 crate 的默认值。
const (
	argonMemory  = 19 * 1024
	argonTime    = 2
	argonThreads = 1
	argonSaltLen = 16
	argonKeyLen  = 32
)

var b64 = base64.RawStdEncoding

// GenerateSecret 生成高熵随机串，用作访问 token 与 session id。
//
// **不提供「自定义 token」**：用户自己设的密码几乎必然弱于随机串，
// 而「好记」的价值远低于它带来的风险。
// 直接取操作系统的 CSPRNG，中间层越少越好。
func GenerateSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成随机数失败：%w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken 计算 token 的 Argon2id 哈希（PHC 字符串，自带盐与参数）。
//
// 存哈希而非明文，是因为 state.json 是明文 JSON：
// 用户可能备份、同步到网盘、贴进 issue 求助。
func HashToken(token string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("处理 token 失败：%w", err)
	}
	key := argon2.IDKey([]byte(token), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// parsePHC 解析 $argon2id$v=19$m=…,t=…,p=…$salt$hash。
func parsePHC(phc string) (m uint32, t uint32, p uint8, salt, key []byte, err error) {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, errors.New("不是 argon2id 哈希")
	}
	var v int
	if _, err = fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return 0, 0, 0, nil, nil, errors.New("版本不受支持")
	}
	if _, err = fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 {
		return 0, 0, 0, nil, nil, errors.New("参数无效")
	}
	if salt, err = b64.DecodeString(parts[4]); err != nil || len(salt) == 0 {
		return 0, 0, 0, nil, nil, errors.New("盐无效")
	}
	if key, err = b64.DecodeString(parts[5]); err != nil || len(key) == 0 {
		return 0, 0, 0, nil, nil, errors.New("哈希无效")
	}
	return m, t, p, salt, key, nil
}

// VerifyToken 校验 token 是否与哈希匹配。
//
// 比对走 subtle.ConstantTimeCompare。**绝不能改成 == 比对**——
// 逐字节短路会泄漏前缀匹配长度，配合可重复请求足以逐位还原。
// 哈希本身损坏时一律判为不匹配，而不是放行。
func VerifyToken(token, phc string) bool {
	m, t, p, salt, key, err := parsePHC(phc)
	if err != nil {
		return false
	}
	// 防止被篡改的哈希串用天价参数拖垮进程
	if m > 1<<20 || t > 16 {
		return false
	}
	got := argon2.IDKey([]byte(token), salt, t, m, p, uint32(len(key)))
	return subtle.ConstantTimeCompare(got, key) == 1
}

type failure struct {
	count       int
	lockedUntil time.Time
}

// AuthState 是会话与限速的内存状态，自带锁，可并发调用。
//
// 刻意**不落盘**：应用重启后需要重新登录是可接受的代价，
// 换来「重启即全部失效」的确定性。
type AuthState struct {
	mu       sync.Mutex
	sessions map[string]time.Time
	failures map[string]*failure
	global   []time.Time
	now      func() time.Time
}

// NewAuthState 构造空状态。
func NewAuthState() *AuthState {
	return &AuthState{sessions: map[string]time.Time{}, failures: map[string]*failure{}, now: time.Now}
}

// CreateSession 签发会话，返回 session id。
func (a *AuthState) CreateSession() (string, error) {
	id, err := GenerateSecret()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions[id] = a.now().Add(SessionTTL)
	return id, nil
}

// IsValidSession 报告会话是否有效；顺带清理过期项。
func (a *AuthState) IsValidSession(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, exp := range a.sessions {
		if !exp.After(now) {
			delete(a.sessions, k)
		}
	}
	_, ok := a.sessions[id]
	return ok
}

// RevokeSession 作废单个会话。
func (a *AuthState) RevokeSession(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, id)
}

// RevokeAll 作废全部会话。重新生成 token 时必须调用：
// 否则旧设备仍持有有效 cookie，换 token 形同虚设。
func (a *AuthState) RevokeAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.sessions)
}

// IsRateLimited 报告本次登录尝试是否被限速拦下。两道闸：按来源锁定 + 全局窗口计数。
func (a *AuthState) IsRateLimited(source string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	kept := a.global[:0]
	for _, t := range a.global {
		if now.Sub(t) < globalWindow {
			kept = append(kept, t)
		}
	}
	a.global = kept
	if len(a.global) >= maxGlobalAttempts {
		return true
	}
	f, ok := a.failures[source]
	return ok && f.lockedUntil.After(now)
}

// RecordAttempt 登记一次尝试（无论成败），用于全局窗口计数。
func (a *AuthState) RecordAttempt() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.global = append(a.global, a.now())
}

// RecordFailure 登记一次失败。
func (a *AuthState) RecordFailure(source string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	f, ok := a.failures[source]
	if !ok {
		f = &failure{}
		a.failures[source] = f
	}
	// 锁定期已过则从头计数，不让用户永久背着历史失败次数。
	if !f.lockedUntil.IsZero() && !f.lockedUntil.After(now) {
		f.count = 0
		f.lockedUntil = time.Time{}
	}
	f.count++
	if f.count >= maxFailuresPerSource {
		f.lockedUntil = now.Add(lockout)
	}
}

// RecordSuccess 清掉该来源的失败计数。
func (a *AuthState) RecordSuccess(source string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failures, source)
}
