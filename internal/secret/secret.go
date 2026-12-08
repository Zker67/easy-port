// Package secret 负责把敏感字符串加密后落盘。
//
// Windows 上用 DPAPI（当前用户范围）：密文只有同一台机器上的同一个 Windows 用户能解开，
// 把 state.json 拷到别处也读不出明文。不自己管理密钥，也就没有「密钥放哪」的问题。
//
// 其他系统暂无对应实现，Protect / Unprotect 直接返回 ErrUnsupported，
// 调用方据此拒绝保存，而不是退化成明文落盘。
package secret

import "errors"

// ErrUnsupported 表示当前系统没有可用的安全存储。
var ErrUnsupported = errors.New("当前系统不支持安全保存凭据")
