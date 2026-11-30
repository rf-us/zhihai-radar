//go:build !windows

package reefhost

import "os/exec"

// hideWindow 在非 Windows 平台无需处理（子进程本来就不会新开控制台窗口）。
func hideWindow(*exec.Cmd) {}
