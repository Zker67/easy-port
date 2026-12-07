//go:build noembed || !(windows && amd64)

package main

// embeddedEngine 为 nil：轻量版构建（-tags noembed）或尚未提供内嵌引擎的平台，
// 运行时回退到主程序同级目录或 PATH 上的 cloudflared。
var embeddedEngine []byte
