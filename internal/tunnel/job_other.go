//go:build !windows

package tunnel

// AssignJob 在非 Windows 平台为空实现：那里靠正常退出路径清理，
// orphan 行为不同，不在本项目当前范围内。
func AssignJob(int) {}
