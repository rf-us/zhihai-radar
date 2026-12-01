//go:build windows

package main

import "syscall"

// 双保险：即使构建时漏了 -H windowsgui，启动也把附带的控制台窗口隐藏掉。
// 正式构建仍应保留 -ldflags "-H windowsgui"（见 installer/zhihai-radar.iss）。
func hideConsoleWindow() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	user32 := syscall.NewLazyDLL("user32.dll")
	getConsoleWindow := kernel32.NewProc("GetConsoleWindow")
	showWindow := user32.NewProc("ShowWindow")
	hwnd, _, _ := getConsoleWindow.Call()
	if hwnd == 0 {
		return
	}
	// SW_HIDE = 0
	showWindow.Call(hwnd, 0)
}
