package main

import (
	"testing"

	"github.com/Zker67/easy-port/internal/store"
	"github.com/Zker67/easy-port/internal/tunnel"
)

// 「关闭窗口时」缺省是退出（保持以前的行为）；设成缩到托盘后写进 state.json，重启后读得回来；
// 不认识的值被拒绝，落盘里认不出的值按退出处理。
func TestCloseAction(t *testing.T) {
	dir := t.TempDir()
	open := func() System {
		r, _ := tunnel.NewRegistry(store.InDir(dir), tunnel.Cloudflared{})
		return System{a: &app{registry: r}}
	}
	s := open()
	if got := s.CloseAction(); got != closeToQuit {
		t.Fatalf("缺省应为退出，得到 %q", got)
	}
	if err := s.SetCloseAction("minimize"); err == nil {
		t.Fatal("接受了不认识的关闭行为")
	}
	if err := s.SetCloseAction(closeToTray); err != nil {
		t.Fatal(err)
	}
	if got := open().CloseAction(); got != closeToTray {
		t.Fatalf("重启后 = %q", got)
	}
	if got := normalizeCloseAction("hide"); got != closeToQuit {
		t.Fatalf("认不出的落盘值应按退出处理，得到 %q", got)
	}
}
