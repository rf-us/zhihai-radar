package httpapi

// 在系统默认浏览器里打开 RFERP web UI。
//
// 为什么放在后端：桌面端跑在 Wails/WebView2 里，前端 window.open 会被弹窗
// 拦截或困在 WebView 内嵌窗口；由后端调系统默认浏览器才稳定。静态回放站
// 不走这里（demo/replay.js 的 __RADAR_ERP_URL__ 钩子直接开模拟页）。

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// erpUIURL 解析要打开的地址：托管模式优先浏览器代理（uiBase，注入主机指纹），
// 外部模式退回运行环境地址。
func (s *Server) erpUIURL() string {
	if s.reefStatus != nil {
		if st := s.reefStatus(); st != nil {
			if v, ok := st["uiBase"].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
	}
	return s.cfg.ReefBase
}

// handleOpenERPUI POST /api/reef/open-ui
//
// 优先唤起 RFERP 桌面客户端（与雷达共用同一个数据库与主机，采纳结果直接可见）；
// 找不到客户端时退回浏览器打开代理 UI——两种形态看到的是同一份数据。
func (s *Server) handleOpenERPUI(w http.ResponseWriter, _ *http.Request, _ *session) {
	if exe := s.rferpDesktopExe(); exe != "" {
		err := launchProcess(exe, filepath.Dir(exe), s.cfg.DataDir)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"opened": "desktop", "exe": exe})
			return
		}
		log.Printf("唤起 RFERP 客户端失败，回退浏览器：%v", err)
	}
	url := strings.TrimSpace(s.erpUIURL())
	if url == "" {
		writeErr(w, http.StatusServiceUnavailable, "未配置运行环境地址，无法打开 ERP 界面")
		return
	}
	if err := openInBrowser(url); err != nil {
		writeErr(w, http.StatusInternalServerError, "打开浏览器失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opened": url})
}

// rferpDesktopExe 找 RFERP 桌面客户端，找不到返回空串。
//
// 查找顺序（部署时用第一条文件指针即可，无需改环境变量）：
//  1. RADAR_RFERP_EXE 显式指定；
//  2. 雷达程序同目录的 RFERP.exe（捆绑包布局）；
//  3. 数据目录下的 erp-desktop.txt 第一行（本机部署指针）。
func (s *Server) rferpDesktopExe() string {
	if v := strings.TrimSpace(os.Getenv("RADAR_RFERP_EXE")); v != "" {
		if _, err := os.Stat(v); err == nil {
			return v
		}
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "RFERP.exe")
		if _, statErr := os.Stat(cand); statErr == nil {
			return cand
		}
	}
	if s.cfg.DataDir != "" {
		if raw, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "erp-desktop.txt")); err == nil {
			line := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
			if line != "" {
				if _, statErr := os.Stat(line); statErr == nil {
					return line
				}
			}
		}
	}
	return ""
}

// launchProcess 拉起桌面程序，并确认它没有立刻退出。
//
// GUI 程序 Start() 成功不代表能跑起来（缺依赖、单实例争抢、无桌面会话都会
// 瞬间退出）。这里等 1.5 秒：提前退出就把 stderr 带回去，由调用方退回浏览器。
func launchProcess(exe string, dir string, logDir string) error {
	logPath := filepath.Join(logDir, "rferp-launch.log")
	logFile, _ := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)

	cmd := exec.Command(exe)
	cmd.Dir = dir
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case waitErr := <-done:
		detail := ""
		if logFile != nil {
			_ = logFile.Close()
			if raw, err := os.ReadFile(logPath); err == nil {
				lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
				if n := len(lines); n > 0 {
					detail = "：" + lines[n-1]
				}
			}
		}
		if waitErr != nil {
			return fmt.Errorf("客户端提前退出（%v）%s", waitErr, detail)
		}
		return fmt.Errorf("客户端启动后立即退出%s", detail)
	case <-time.After(1500 * time.Millisecond):
		if logFile != nil {
			_ = logFile.Close()
		}
		go func() { <-done }()
		return nil
	}
}

// openInBrowser 用系统默认浏览器打开 URL。
//
// 不走 shell：rundll32/xdg-open/open 都直接吃 URL 参数，避免拼命令行带来的
// 转义问题（URL 来自自身配置与托管状态，不接受用户输入）。
func openInBrowser(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	// 打开动作不需要等待结果，Start 成功即视为已交给系统。
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // 回收子进程，避免僵尸
	return nil
}
