package web

import (
	"strings"
	"testing"
	"time"
)

func Test生成的secret长度足够且每次不同(t *testing.T) {
	a, _ := GenerateSecret()
	b, _ := GenerateSecret()
	// 32 字节 base64url 无填充 = 43 字符
	if len(a) != 43 || a == b {
		t.Fatalf("a=%d 字符，a==b:%v", len(a), a == b)
	}
}

func Test正确的token能通过校验(t *testing.T) {
	token, _ := GenerateSecret()
	phc, err := HashToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyToken(token, phc) || VerifyToken("wrong-token", phc) {
		t.Fatal("校验结果错误")
	}
}

func Test哈希不包含token明文(t *testing.T) {
	token, _ := GenerateSecret()
	phc, _ := HashToken(token)
	// 落盘的是 PHC 串，其中绝不能出现明文
	if strings.Contains(phc, token) || !strings.HasPrefix(phc, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("PHC 格式错误：%s", phc)
	}
}

func Test损坏的哈希一律判为不匹配(t *testing.T) {
	// 关键行为：解析失败时必须拒绝，而不是放行
	for _, bad := range []string{"not-a-phc-string", "", "$argon2id$v=19$x", "$argon2i$v=19$m=1,t=1,p=1$AA$AA"} {
		if VerifyToken("any", bad) {
			t.Fatalf("损坏的哈希被放行：%q", bad)
		}
	}
}

func Test篡改为天价参数的哈希被拒绝(t *testing.T) {
	if VerifyToken("any", "$argon2id$v=19$m=4194304,t=1,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA") {
		t.Fatal("应拒绝")
	}
}

func Test会话可签发校验与作废(t *testing.T) {
	a := NewAuthState()
	id, _ := a.CreateSession()
	if !a.IsValidSession(id) || a.IsValidSession("不存在的-session") {
		t.Fatal("会话校验错误")
	}
	a.RevokeSession(id)
	if a.IsValidSession(id) {
		t.Fatal("作废后应失效")
	}
}

func Test会话过期后失效(t *testing.T) {
	a := NewAuthState()
	now := time.Now()
	a.now = func() time.Time { return now }
	id, _ := a.CreateSession()
	now = now.Add(SessionTTL + time.Second)
	if a.IsValidSession(id) {
		t.Fatal("过期会话应失效")
	}
}

func Test重新生成token会踢掉所有已登录设备(t *testing.T) {
	a := NewAuthState()
	x, _ := a.CreateSession()
	y, _ := a.CreateSession()
	a.RevokeAll()
	if a.IsValidSession(x) || a.IsValidSession(y) {
		t.Fatal("应全部失效")
	}
}

func Test连续失败会锁定该来源(t *testing.T) {
	a := NewAuthState()
	for range maxFailuresPerSource {
		if a.IsRateLimited("1.2.3.4") {
			t.Fatal("未达阈值不应锁定")
		}
		a.RecordFailure("1.2.3.4")
	}
	if !a.IsRateLimited("1.2.3.4") {
		t.Fatal("达到阈值后应锁定")
	}
	// 其他来源不受牵连
	if a.IsRateLimited("5.6.7.8") {
		t.Fatal("其他来源不应受牵连")
	}
}

func Test锁定期过后从头计数(t *testing.T) {
	a := NewAuthState()
	now := time.Now()
	a.now = func() time.Time { return now }
	for range maxFailuresPerSource {
		a.RecordFailure("1.2.3.4")
	}
	now = now.Add(lockout + time.Second)
	if a.IsRateLimited("1.2.3.4") {
		t.Fatal("锁定期过后应解锁")
	}
	a.RecordFailure("1.2.3.4")
	if a.IsRateLimited("1.2.3.4") {
		t.Fatal("解锁后应从头计数")
	}
}

func Test成功登录会清掉失败计数(t *testing.T) {
	a := NewAuthState()
	a.RecordFailure("1.2.3.4")
	a.RecordFailure("1.2.3.4")
	a.RecordSuccess("1.2.3.4")
	for range maxFailuresPerSource - 1 {
		a.RecordFailure("1.2.3.4")
	}
	if a.IsRateLimited("1.2.3.4") {
		t.Fatal("计数应已被重置")
	}
}

func Test全局兜底能拦住伪造来源的枚举(t *testing.T) {
	a := NewAuthState()
	// 每次换一个「IP」，按来源的锁定完全绕开
	for i := range maxGlobalAttempts {
		ip := "10.0.0." + string(rune('a'+i))
		if a.IsRateLimited(ip) {
			t.Fatal("未达全局上限不应拦")
		}
		a.RecordAttempt()
		a.RecordFailure(ip)
	}
	// 但全局窗口拦得住——这正是它存在的意义
	if !a.IsRateLimited("10.0.0.254") {
		t.Fatal("换 IP 也应被全局兜底拦下")
	}
}
