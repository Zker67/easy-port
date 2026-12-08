package secret

import (
	"runtime"
	"strings"
	"testing"
)

func TestProtect往返且密文不含明文(t *testing.T) {
	if runtime.GOOS != "windows" {
		if _, err := Protect("x"); err != ErrUnsupported {
			t.Fatalf("非 Windows 应明确报不支持，得到 %v", err)
		}
		return
	}
	const plain = "cf-token-abcdefghijklmnopqrstuvwxyz0123456789"
	enc, err := Protect(plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, plain) {
		t.Fatal("密文里出现了明文")
	}
	got, err := Unprotect(enc)
	if err != nil || got != plain {
		t.Fatalf("解密结果不符：%q %v", got, err)
	}
	if _, err := Unprotect("bm90LWRwYXBp"); err == nil {
		t.Fatal("伪造的密文应解不开")
	}
	if _, err := Protect(""); err == nil {
		t.Fatal("空串不应加密")
	}
}
