package secret

import (
	"encoding/base64"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// entropy 是附加熵：其他程序即使以同一用户身份调用 DPAPI，不带它也解不开。
// 它不是密钥（就写在程序里），只是把「同用户的任意程序」收窄到「知道这串值的程序」。
var entropy = []byte("easy-port/cloudflare-token/v1")

// Protect 加密明文，返回 base64 密文。
func Protect(plain string) (string, error) {
	if plain == "" {
		return "", errors.New("内容为空")
	}
	out, err := crypt([]byte(plain), true)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

// Unprotect 解密 Protect 的结果。换了机器或 Windows 用户时会失败。
func Unprotect(enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) == 0 {
		return "", errors.New("密文格式不对")
	}
	out, err := crypt(raw, false)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func crypt(data []byte, protect bool) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	// CRYPTPROTECT_UI_FORBIDDEN：任何情况下都不弹系统对话框
	const flags = windows.CRYPTPROTECT_UI_FORBIDDEN
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, &ent, 0, nil, flags, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &ent, 0, nil, flags, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
