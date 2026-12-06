package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/httpapi"
	"github.com/rf-us/zhihai-radar/internal/reefhost"
	"github.com/rf-us/zhihai-radar/internal/store"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 是桌面壳的绑定对象：前端只通过它拿到服务状态，不直接碰 RFERP。
type App struct {
	ctx context.Context

	mu      sync.Mutex
	server  *http.Server
	handler http.Handler
	managed *reefhost.Managed
	st      *store.Store
	baseURL string
	version string
	ready   bool
	errMsg  string
}

func NewApp(version string) *App { return &App{version: version} }

// Handler 返回内嵌服务的入口，供 Wails 当作 AssetServer 使用。
//
// 窗口里的页面与 /api 请求走同一个 handler，天然同源：前端产物只保留一份
// （internal/webassets 里那份），不需要拷到桌面壳，也不需要给内嵌服务加 CORS。
func (a *App) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 首帧可能早于 Startup 完成，给最多 15 秒宽限，避免 WebView 先拿到 404。
		deadline := time.Now().Add(15 * time.Second)
		for {
			a.mu.Lock()
			h, ready, msg := a.handler, a.ready, a.errMsg
			a.mu.Unlock()
			if ready && h != nil {
				h.ServeHTTP(w, r)
				return
			}
			if msg != "" || !time.Now().Before(deadline) {
				if msg == "" {
					msg = "内嵌服务启动超时"
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>启动失败</title>
<body style="font-family:system-ui,-apple-system,'Segoe UI',sans-serif;padding:48px;line-height:1.7">
<h2>启动失败</h2><p>%s</p><p style="color:#666">数据目录：%s</p></body>`,
					html.EscapeString(msg), html.EscapeString(desktopDataDir()))
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// startupResult 是前端启动页拿到的状态。
type startupResult struct {
	Ready   bool   `json:"ready"`
	BaseURL string `json:"base_url"`
	Version string `json:"version"`
	Port    int    `json:"port"`
	Message string `json:"message,omitempty"`
}

// Startup 在窗口创建后调用：拉起运行环境 → 起内嵌 radar 服务 → 返回就绪状态。
// 任何失败都返回可操作信息，不让前端卡在白屏。
func (a *App) Startup() startupResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ready {
		return a.snapshot()
	}

	cfg := config.Load()
	// 桌面端固定用本地数据目录，与服务端部署区分。
	dir := desktopDataDir()
	// 数据目录由客户端自己建：安装包刻意不创建它，免得卸载器把它当成
	// "安装器创建的目录"而在卸载时一并清理。
	if err := os.MkdirAll(dir, 0o755); err != nil {
		a.errMsg = "创建数据目录失败：" + err.Error()
		return a.snapshot()
	}
	cfg.DataDir = dir
	// 桌面端默认 fixture（断网可用）；用户可设 RADAR_SOURCE=zhihu。
	if os.Getenv("RADAR_SOURCE") == "" {
		cfg.Source = "fixture"
	}
	// 快照跟着程序走：从快捷方式或资源管理器启动时，工作目录不是程序目录，
	// "./fixtures" 会指向别处，表现为四路数据源全部取不到数据。
	if cfg.FixtureDirPath == "" && os.Getenv("RADAR_FIXTURE_DIR") == "" {
		if exe, err := os.Executable(); err == nil {
			cfg.FixtureDirPath = filepath.Join(filepath.Dir(exe), "fixtures")
		}
	}
	// 桌面端托管运行环境（#2）；没有配置二进制时不强制，允许纯离线演示。
	cfg.ReefManaged = cfg.ReefManaged || os.Getenv("REEF_BIN") != ""
	// 安装包把 rferp-server.exe 放在客户端同目录：不做任何配置也能自动托管，
	// 否则评委会看到一个只有前端、点采纳就报错的界面。
	if !cfg.ReefManaged {
		if exe, err := os.Executable(); err == nil {
			cand := filepath.Join(filepath.Dir(exe), "rferp-server.exe")
			if _, statErr := os.Stat(cand); statErr == nil {
				cfg.ReefManaged = true
				cfg.ReefBin = cand
			}
		}
	}

	var ticketSecret []byte
	if cfg.ERPPublicBase != "" {
		if cfg.ERPTicketSecret != "" {
			ticketSecret = []byte(cfg.ERPTicketSecret)
		} else {
			ticketSecret = reefhost.NewRandomSecret()
		}
	}
	if cfg.ReefManaged {
		m, err := reefhost.Start(reefhost.Options{
			Bin:          cfg.ReefBin,
			Port:         cfg.ReefPort,
			DataDir:      filepath.Join(dir, "rferp"),
			UIUser:       cfg.ERPUIUser(),
			UIPass:       cfg.ERPUIPass(),
			TicketSecret: ticketSecret,
		})
		if err != nil {
			a.errMsg = "运行环境启动失败：" + err.Error()
			log.Println(a.errMsg)
			return a.snapshot()
		}
		a.managed = m
		if cfg.ReefDeviceID == "" {
			cfg.ReefDeviceID = m.DeviceID()
		}
		cfg.ReefBase = m.Base()
	}

	st, err := store.Open(filepath.Join(dir, "radar.db"))
	if err != nil {
		a.errMsg = "打开数据库失败：" + err.Error()
		return a.snapshot()
	}
	a.st = st
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := st.Migrate(ctx); err != nil {
		a.errMsg = "数据库迁移失败：" + err.Error()
		return a.snapshot()
	}

	// 随机端口：只绑 127.0.0.1，避免与并排打开的服务端冲突。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		a.errMsg = "端口分配失败：" + err.Error()
		return a.snapshot()
	}
	port := ln.Addr().(*net.TCPAddr).Port
	a.baseURL = "http://127.0.0.1:" + strconv.Itoa(port)
	opts := []func(*httpapi.Server){}
	if a.managed != nil {
		opts = append(opts, httpapi.WithReefStatus(func() map[string]any {
			st := a.managed.GetStatus()
			out := map[string]any{
				"managed":  st.Managed,
				"state":    st.State,
				"port":     st.Port,
				"deviceId": st.DeviceID,
				"exitCode": st.ExitCode,
			}
			if st.UIPort > 0 {
				out["uiBase"] = fmt.Sprintf("http://127.0.0.1:%d/", st.UIPort)
			}
			return out
		}))
		if cfg.ERPPublicBase != "" {
			opts = append(opts, httpapi.WithERPAccess(cfg.ERPPublicBase, ticketSecret))
		}
	}
	apiServer := httpapi.NewWithOptions(cfg, st, opts...)
	// 首启建号必须在开始对外服务之前完成：否则第一帧页面拿到的是 needsSetup，
	// 用户会看到"创建管理员"表单一闪而过。
	if cfg.AutoBootstrap {
		provisionCtx, cancelProvision := context.WithTimeout(context.Background(), 20*time.Second)
		if err := apiServer.AutoProvision(provisionCtx); err != nil {
			log.Printf("首启自动创建演示账号失败（登录页仍可手动创建）：%v", err)
		}
		cancelProvision()
	}
	h := apiServer.Handler()
	a.handler = h
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	a.server = srv
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("内嵌服务异常：%v", err)
		}
	}()

	a.ready = true
	return a.snapshot()
}

func (a *App) snapshot() startupResult {
	out := startupResult{Ready: a.ready, BaseURL: a.baseURL, Version: a.version, Message: a.errMsg}
	if a.managed != nil {
		out.Port = a.managed.Port()
	}
	return out
}

// Status 供前端轮询启动状态。
func (a *App) Status() startupResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.snapshot()
}

// BaseURL 返回内嵌服务地址；前端所有请求走它 + 相对路径。
func (a *App) BaseURL() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.baseURL
}

// Cleanup 释放资源：关服务、关库、终止运行环境子进程。
//
// 与 Quit 分开是因为退出有两条路：前端点"退出"走 Quit（清理 + 退进程），
// 用户直接关窗走 Wails 的 OnShutdown（只能清理，进程由框架接管）。
// 早先只实现了前者，导致关窗后 rferp-server 变成孤儿进程。
func (a *App) Cleanup() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.server.Shutdown(ctx)
		cancel()
	}
	if a.st != nil {
		_ = a.st.Close()
	}
	if a.managed != nil {
		if err := a.managed.Close(); err != nil {
			log.Printf("关闭运行环境失败：%v", err)
		}
	}
}

// Quit 由前端退出时调用：先清理，再让 Wails 退出进程。
func (a *App) Quit() {
	a.Cleanup()
	// 只有 Wails 注入过生命周期 context 才能调 runtime.Quit；
	// 单测里没有 GUI context，此时只清理资源，不退出进程。
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

// desktopDataDir 是 %LocalAppData%\zhihai-radar，覆盖安装不丢数据。
func desktopDataDir() string {
	if v := os.Getenv("RADAR_DATA_DIR"); v != "" {
		return v
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Local")
	}
	return filepath.Join(base, "zhihai-radar")
}

// SetContext 由 main 在 Wails 启动时注入。
func (a *App) SetContext(ctx context.Context) { a.ctx = ctx }

// Version 供标题栏显示。
func (a *App) Version() string { return fmt.Sprintf("v%s", a.version) }

// OpenExternal 用系统默认浏览器打开外部链接。
//
// Wails 的 WebView 不处理 target="_blank"（官方视为设计行为，见 wails#2783），
// 证据链等外部链接点了没反应。前端把 http/https 链接交给这里，统一走系统浏览器。
// 只允许 http/https，避免 file:// 或自定义 scheme 被带进浏览器。
func (a *App) OpenExternal(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("链接格式不正确")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("只允许打开 http/https 链接")
	}
	if a.ctx != nil {
		wailsruntime.BrowserOpenURL(a.ctx, u.String())
	}
	return nil
}

// Context 返回 Wails 注入的上下文，供单实例回调聚焦窗口使用。
func (a *App) Context() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ctx
}
