//go:build windows && amd64 && !noembed

package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/Zker67/easy-port/internal/tunnel"
)

// 真正编进程序的那份 .zst 必须在帧头写明解压后大小，
// 否则每次启动都会重新解压、重写 53 MB 的引擎。
func Test内嵌引擎带有解压后大小(t *testing.T) {
	defer tunnel.SetEmbedded(nil)
	tunnel.SetEmbedded(embeddedEngine)
	n := tunnel.EmbeddedSize()
	if n == nil || *n < 10<<20 {
		t.Fatalf("内嵌引擎的解压后大小不对：%v", n)
	}
}

// 用真正编进程序的数据走一遍释放：解压出来的必须和 binaries/ 里的原始二进制逐字节一致。
func Test内嵌引擎解压后与原始二进制一致(t *testing.T) {
	raw, err := os.ReadFile("binaries/cloudflared-windows-amd64.exe")
	if err != nil {
		t.Skip("没有原始二进制可比对：", err)
	}
	defer tunnel.SetEmbedded(nil)
	tunnel.SetEmbedded(embeddedEngine)
	p, err := tunnel.ExtractEmbedded(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Fatalf("解压结果与原始二进制不一致：%d vs %d 字节", len(got), len(raw))
	}
}
