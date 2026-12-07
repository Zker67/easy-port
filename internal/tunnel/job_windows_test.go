//go:build windows

package tunnel

// 验证「应用被强制结束时，子进程被连带终止」（不变量 5 的兜底）。
//
// 这条路径无法在测试进程内覆盖：要验的正是「进程没机会执行任何代码」的情形。
// 因此把测试二进制以 job-probe 模式再启动一次：它绑好子进程后挂起，
// 由本测试从外部强杀，再检查子进程是否被系统连带终止。
//
// 用户实测反馈过「强制退出软件之后映射还在」——这个测试就是那次回归的守门人，**别删**。

import (
	"bufio"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// alive 报告进程是否仍在运行。
func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}

func killPid(pid int) {
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
		windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
	}
}

func Test父进程被强杀后子进程不会变成孤儿(t *testing.T) {
	probe := helperCommand("job-probe")
	out, err := probe.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	// probe 打印子进程 pid 后才挂起，读到即说明绑定已完成
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		probe.Process.Kill()
		t.Fatalf("读不到 probe 输出：%v", err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		probe.Process.Kill()
		t.Fatalf("probe 输出的不是 pid：%q", line)
	}
	if !alive(child) {
		t.Fatal("前提不成立：子进程应当已经起来了")
	}

	// 强杀父进程（TerminateProcess，等同 taskkill /F）：不给它任何执行清理代码的机会
	probe.Process.Kill()
	probe.Wait()

	for range 40 {
		time.Sleep(100 * time.Millisecond)
		if !alive(child) {
			return
		}
	}
	// 别把孤儿留给后续测试和用户的机器
	killPid(child)
	t.Fatalf("子进程 %d 在父进程被强杀后仍存活——Job Object 没生效，"+
		"这会让用户强制退出应用后隧道继续挂在公网上", child)
}
