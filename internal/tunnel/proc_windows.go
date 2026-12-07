//go:build windows

package tunnel

import (
	"os/exec"
	"syscall"
)

// createNoWindow：不为子进程创建控制台窗口，否则每条隧道会弹一个黑色控制台窗口。
const createNoWindow = 0x08000000

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
