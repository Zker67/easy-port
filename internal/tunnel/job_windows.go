//go:build windows

package tunnel

// Windows Job Object：应用被**强制结束**时连带干掉所有 cloudflared 子进程。
//
// 为什么需要它（不变量 5 的最后一道兜底）：
//
// 正常退出走 OnBeforeQuit → ShutdownAll，那条路径是好的。
// 但强杀（任务管理器结束任务、taskkill /F、进程崩溃）不会给进程
// 任何执行代码的机会，退出钩子与 defer 都不会运行。
//
// 而 Windows 默认**不**把子进程绑定到父进程生命周期，于是 cloudflared
// 变成孤儿继续在公网上挂着隧道——用户反馈过的正是这个现象。
//
// Job Object 把这件事交给内核：所有子进程加入同一个作业对象，
// 作业设了 JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE，当持有它的最后一个句柄
// 关闭时（进程无论怎么死，内核都会关掉它的句柄），系统自动终止作业内
// 全部进程。这是唯一不依赖「被杀进程还能执行代码」的方案。

import (
	"log"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	jobOnce   sync.Once
	jobHandle windows.Handle
)

// job 创建全局作业对象。进程生命周期内只建一次，失败返回 0（不阻断启动）。
// 句柄刻意永不关闭：它随进程退出由内核关闭，那一刻正是要触发 KILL_ON_JOB_CLOSE。
func job() windows.Handle {
	jobOnce.Do(func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			log.Printf("[easy-port] 创建 Job Object 失败，强杀时可能残留子进程：%v", err)
			return
		}
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			log.Printf("[easy-port] 配置 Job Object 失败，强杀时可能残留子进程：%v", err)
			windows.CloseHandle(h)
			return
		}
		jobHandle = h
	})
	return jobHandle
}

// AssignJob 把子进程加入作业对象。
//
// 失败只打日志不返回错误：隧道本身是好的，没必要因为兜底机制不可用
// 就让用户建不了映射——正常退出路径依然会清理。
func AssignJob(pid int) {
	j := job()
	if j == 0 {
		return
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		log.Printf("[easy-port] 无法打开子进程 %d，跳过 Job 绑定：%v", pid, err)
		return
	}
	defer windows.CloseHandle(p)
	if err := windows.AssignProcessToJobObject(j, p); err != nil {
		log.Printf("[easy-port] 子进程 %d 加入 Job 失败：%v", pid, err)
	}
}
