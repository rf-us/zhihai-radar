//go:build windows

package reefhost

import (
	"os/exec"
	"syscall"
)

// CREATE_NO_WINDOW：控制台子进程不分配控制台窗口。
const createNoWindow = 0x08000000

// hideWindow 让运行环境子进程在后台跑，不弹出黑色控制台窗口。
//
// 运行环境是控制台程序（-H windowsgui 只作用于我们自己的客户端），
// exec.Command 默认会为它新建一个控制台；桌面端双击启动时，
// 用户会看到一个和产品无关的黑窗，很容易被当成出错。
func hideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}
