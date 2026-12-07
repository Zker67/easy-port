//go:build windows && amd64 && !noembed

package main

import _ "embed"

// embeddedEngine 是编进主程序的 cloudflared（不变量 4：单文件即可运行）。
//
// 文件缺失时编译直接失败——宁可不出包，也不要产出一个「装了却没有引擎」的版本。
// 先运行 `bun scripts/fetch-cloudflared.mjs` 获取；想要不含引擎的轻量版用 -tags noembed。
//
//go:embed binaries/cloudflared-windows-amd64.exe
var embeddedEngine []byte
