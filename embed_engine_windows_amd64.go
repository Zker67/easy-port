//go:build windows && amd64 && !noembed

package main

import _ "embed"

// embeddedEngine 是编进主程序的 cloudflared（不变量 4：单文件即可运行），zstd 压缩过：
// 原始约 53 MB，压缩后约 14 MB，第一次释放时再解压落盘。
//
// 文件缺失时编译直接失败——宁可不出包，也不要产出一个「装了却没有引擎」的版本。
// 先运行 `bun scripts/fetch-cloudflared.mjs` 获取（会顺带压缩）；
// 只换了原始二进制时跑 `bun scripts/pack-engine.mjs`。想要不含引擎的轻量版用 -tags noembed。
//
//go:embed binaries/cloudflared-windows-amd64.exe.zst
var embeddedEngine []byte
