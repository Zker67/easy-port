package main

// 托盘与关窗行为（AGENTS.md 不变量 5 的延伸）。
//
// 关窗时缩到托盘还是退出，由设置决定（Prefs.CloseAction，缺省退出）。缩到托盘靠隐藏窗口实现，
// 窗口和应用都还在。**不注册 OnWindowAllClosed**：「退出」模式下关窗仍走默认的
// 「最后一个窗口关闭即退出」→ OnBeforeQuit → shutdown，清理路径与以前完全一样；
// 托盘菜单的「退出」走 mygo.App.Quit()，同样先经 OnBeforeQuit 清理。

import (
	_ "embed"
	"fmt"
	"log"

	"github.com/egoist/mygo"
)

// trayIcon 由 resources/icon.png 缩成 32×32。编进主程序，不复制到程序旁边（不变量 4，见 mygo.config.ts）。
//
//go:embed resources/tray.png
var trayIcon []byte

const (
	closeToTray = "tray"
	closeToQuit = "quit"
)

// normalizeCloseAction 把落盘值收敛到两种行为之一，认不出的按退出处理（即以前的行为）。
func normalizeCloseAction(action string) string {
	if action == closeToTray {
		return closeToTray
	}
	return closeToQuit
}

// guardClose 在「缩到托盘」时把关窗改成隐藏。应用退出引起的关闭不拦（OnBeforeQuit 先置 quitting）；
// 托盘没建起来时也不拦，否则窗口藏起来就找不回了。
func (a *app) guardClose(w *mygo.Window) {
	w.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting.Load() || !a.hasTray.Load() ||
			normalizeCloseAction(a.registry.Prefs().CloseAction) != closeToTray {
			return
		}
		e.PreventDefault()
		w.Hide()
	})
}

// makeTray 建托盘图标：单击打开主窗口，右键菜单显示运行数、打开与退出。
func (a *app) makeTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: trayIcon, ToolTip: "Easy Port"})
	if err != nil {
		log.Printf("[easy-port] 创建托盘图标失败：%v", err)
		return
	}
	a.hasTray.Store(true)
	tray.OnClick(a.showMain)
	tray.OnRightClick(func() {
		// 菜单每次现建：第一行是此刻的运行数，缩在托盘里也看得到还有链接开在公网上
		status := "没有运行中的映射"
		if n := a.registry.Counts().Active; n > 0 {
			status = fmt.Sprintf("%d 条映射运行中", n)
		}
		tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Label: status, Disabled: true},
			mygo.Separator(),
			{Label: "打开 Easy Port", Click: func(*mygo.MenuItem, *mygo.Window) { a.showMain() }},
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}))
		tray.PopUpMenu()
		// 清掉菜单，单击才会到 OnClick 而不是弹菜单
		tray.SetMenu(nil)
	})
}

// showMain 把主窗口带回前台：托盘单击、菜单「打开」、再次启动程序都走这里。
func (a *app) showMain() {
	w := a.main
	if w == nil {
		return
	}
	w.Show()
	if w.IsMinimized() {
		w.Restore()
	}
	w.Focus()
}
