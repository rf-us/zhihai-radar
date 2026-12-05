package httpapi

// 在系统默认浏览器里打开 RFERP web UI。
//
// 为什么放在后端：桌面端跑在 Wails/WebView2 里，前端 window.open 会被弹窗
// 拦截或困在 WebView 内嵌窗口；由后端调系统默认浏览器才稳定。静态回放站
// 不走这里（demo/replay.js 的 __RADAR_ERP_URL__ 钩子直接开模拟页）。

import (
	"context"
	"net/http"
	"os/exec"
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
func (s *Server) handleOpenERPUI(w http.ResponseWriter, _ *http.Request, _ *session) {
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

// openInBrowser 用系统默认浏览器打开 URL。
//
// 不走 shell：rundll32/xdg-open/open 都直接吃 URL 参数，避免拼命令行带来的
// 转义问题（URL 来自自身配置与托管状态，不接受用户输入）。
func openInBrowser(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)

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
		cancel()
		return err
	}
	go func() {
		defer cancel()
		_ = cmd.Wait()
	}()
	return nil
}
