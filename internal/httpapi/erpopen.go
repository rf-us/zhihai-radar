package httpapi

// 在系统默认浏览器里打开 RFERP web UI。
//
// 为什么放在后端：桌面端跑在 Wails/WebView2 里，前端 window.open 会被弹窗
// 拦截或困在 WebView 内嵌窗口；由后端调系统默认浏览器才稳定。静态回放站
// 不走这里（demo/replay.js 的 __RADAR_ERP_URL__ 钩子直接开模拟页）。

import (
	"context"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/rf-us/zhihai-radar/internal/erpticket"
)

const erpAccessTicketTTL = 5 * time.Minute

// erpUIURL 解析要打开的地址：
//   - 配置了公网 ERP 域名时，返回带一次性票据的公网地址（远程浏览器可达）；
//   - 否则优先本机代理 uiBase（注入主机指纹），再退回运行环境地址。
func (s *Server) erpUIURL(sid string, demo bool) string {
	if base := strings.TrimSpace(s.erpPublicBase); base != "" && len(s.erpTicketSecret) > 0 {
		ticket := erpticket.Sign(s.erpTicketSecret, sid, time.Now(), erpAccessTicketTTL)
		return strings.TrimRight(base, "/") + "/?t=" + url.QueryEscape(ticket)
	}
	if s.reefStatus != nil {
		if st := s.reefStatus(); st != nil {
			if v, ok := st["uiBase"].(string); ok && strings.TrimSpace(v) != "" {
				base := strings.TrimSpace(v)
				if demo {
					sep := "?"
					if strings.Contains(base, "?") {
						sep = "&"
					}
					base += sep + "demo=1"
				}
				return base
			}
		}
	}
	return s.cfg.ReefBase
}

// handleERPUIURL GET /api/reef/ui-url：只返回 ERP 地址（含 OAuth demo 标记/公网票据），
// 不打开浏览器。新版决策页把它渲染成链接，由用户自己的浏览器打开。
func (s *Server) handleERPUIURL(w http.ResponseWriter, r *http.Request, sess *session) {
	sid := ""
	if c, err := r.Cookie(cookieName); err == nil {
		sid = c.Value
	}
	url := strings.TrimSpace(s.erpUIURL(sid, sess.oauth))
	if url == "" {
		writeErr(w, http.StatusServiceUnavailable, "未配置运行环境地址，无法打开 ERP 界面")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": url})
}

// handleOpenERPUI POST /api/reef/open-ui
func (s *Server) handleOpenERPUI(w http.ResponseWriter, r *http.Request, sess *session) {
	sid := ""
	if c, err := r.Cookie(cookieName); err == nil {
		sid = c.Value
	}
	url := strings.TrimSpace(s.erpUIURL(sid, sess.oauth))
	if url == "" {
		writeErr(w, http.StatusServiceUnavailable, "未配置运行环境地址，无法打开 ERP 界面")
		return
	}
	// 公网 ERP 域名必须交给用户自己的浏览器打开：后端 openInBrowser 只会在
	// 服务器上起浏览器，远程访客看不到。本机代理/外部地址仍由后端打开（桌面端
	// WebView 里 window.open 不可靠）。
	if strings.TrimSpace(s.erpPublicBase) != "" && len(s.erpTicketSecret) > 0 {
		writeJSON(w, http.StatusOK, map[string]any{"opened": url, "clientOpen": true})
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
