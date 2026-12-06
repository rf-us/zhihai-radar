package reefhost

// 浏览器代理：把 RFERP web UI 完整地暴露给浏览器。
//
// 为什么需要它：RFERP 的 web UI 只由桌面客户端（cmd/desktop-wails）内嵌挂载，
// LAN server 的根路径只回 JSON 提示；而且未导入授权的 server 只允许"主机设备
// 指纹"登录，前端又从不自带设备头——纯浏览器直接访问 :8080 登录不进去。
// radar 在托管模式下手里正好有完整指纹，起一个只绑 127.0.0.1 的反向代理、
// 给每个请求注入 X-RFERP-Device-ID，浏览器就能走完整 UI（BOM、库存等）。
//
// 边界：
//   - 默认只绑 127.0.0.1：代理等于"拿着主机指纹说话"，不能裸露到公网。
//     公网部署时由 Caddy 反代到独立 ERP 域名，并强制校验 erpticket 票据。
//   - 同设备重登会踢会话：浏览器和雷达各自用不同演示账号（REEF_UI_USER /
//     REEF_DEMO_USER）时不会互相顶号；只有一个账号时 httpapi 侧有 401 重登兜底。
//   - 自动登录依赖随包 RFERP 的 radar 补丁：前端读取 __RADAR_ERP_TOKEN__ 并
//     用它换取内存会话。补丁不在时页面保持登录页，不会白屏。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rf-us/zhihai-radar/internal/erpticket"
)

const (
	uiProxyMinPort = 8085 // 托管子进程占 8080-8084，代理顺延
	uiProxyMaxPort = 8089

	erpTicketCookie = "radar_erp_ticket"
	erpDemoCookie   = "radar_erp_demo"
	erpTicketTTL    = time.Hour
)

// uiProxy 是一个已就绪的本地反向代理。
type uiProxy struct {
	port int
	srv  *http.Server
}

// uiSession 用共享演示账号换取 RFERP 会话 token，供 HTML 注入使用。
//
// 为什么不在每个请求上登录：RFERP 同设备重登会踢掉旧会话；缓存 token 并在
// 上游 401 时失效，下一次页面加载再换一次。token 只存在于本进程内存。
type uiSession struct {
	base     string
	deviceID string
	user     string
	pass     string
	hc       *http.Client

	mu    sync.Mutex
	token string
}

func (s *uiSession) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" {
		return s.token, nil
	}
	if strings.TrimSpace(s.user) == "" || s.pass == "" {
		return "", fmt.Errorf("未配置 ERP 自动登录账号")
	}
	body, _ := json.Marshal(map[string]string{"username": s.user, "password": s.pass})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.base, "/")+"/api/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.deviceID != "" {
		req.Header.Set("X-RFERP-Device-ID", s.deviceID)
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Token   string `json:"token"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK || out.Token == "" {
		return "", fmt.Errorf("演示账号登录失败：状态码 %d %s", resp.StatusCode, out.Message)
	}
	s.token = out.Token
	return s.token, nil
}

func (s *uiSession) invalidateAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = ""
}

// startUIProxy 在 127.0.0.1 上挑一个空闲端口起代理。
// deviceID 为主机设备指纹；uiUser/uiPass 用于自动登录（留空则保持登录页）；
// ticketSecret 非空时要求请求携带 erpticket 票据（公网 ERP 域名场景）。
func startUIProxy(base string, deviceID string, uiUser string, uiPass string, ticketSecret []byte) (*uiProxy, error) {
	target, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("解析运行环境地址失败：%w", err)
	}

	ui := &uiSession{
		base:     base,
		deviceID: deviceID,
		user:     uiUser,
		pass:     uiPass,
		hc:       &http.Client{Timeout: 10 * time.Second},
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			// 浏览器没有设备标识，设备门禁只认主机指纹；统一由代理注入。
			r.Out.Header.Set("X-RFERP-Device-ID", deviceID)
		},
		ModifyResponse: func(resp *http.Response) error {
			// 上游 401 说明演示账号 token 被顶掉/过期；下次加载首页重新登录。
			if resp.StatusCode == http.StatusUnauthorized {
				ui.invalidateAll()
			}
			injectERPToken(resp, ui)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("ui 代理请求 %s 失败：%v", r.URL.Path, err)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("运行环境无响应"))
		},
	}

	var handler http.Handler = proxy
	if len(ticketSecret) > 0 {
		handler = requireERPTicket(ticketSecret, handler)
	}

	var lastErr error
	for port := uiProxyMinPort; port <= uiProxyMaxPort; port++ {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			lastErr = err
			continue
		}
		srv := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			if serveErr := srv.Serve(l); serveErr != nil && serveErr != http.ErrServerClosed {
				log.Printf("ui 代理退出：%v", serveErr)
			}
		}()
		log.Printf("reefhost: ERP UI 自动登录账号 %s", uiUser)
		return &uiProxy{port: port, srv: srv}, nil
	}
	return nil, fmt.Errorf("8085-8089 无空闲端口：%w", lastErr)
}

// injectERPToken 把演示账号 token 注入 ERP 首页。
//
// RFERP 前端把 token 只放内存（刻意不写 localStorage），所以没法通过
// localStorage 预置；注入一个 window 全局，配合 reef 侧的小补丁在 App 启动时
// 换取会话。注入失败不阻塞页面，用户仍可看到登录页。
func injectERPToken(resp *http.Response, ui *uiSession) {
	if resp == nil || resp.Request == nil || resp.Request.Method != http.MethodGet {
		return
	}
	path := resp.Request.URL.Path
	if path != "/" && path != "/index.html" {
		return
	}
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return
	}
	// 只有从雷达「打开 ERP」带 demo 标记进来的请求才自动登录；
	// 管理员在本机直接打开代理时仍走正常登录页，不改变原有行为。
	demo := resp.Request.URL.Query().Get("demo") == "1"
	if !demo {
		if c, err := resp.Request.Cookie(erpDemoCookie); err == nil && c.Value == "1" {
			demo = true
		}
	}
	if !demo {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	token, err := ui.Token(ctx)
	if err != nil {
		log.Printf("ui 代理：%v（页面保持登录页）", err)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	_ = resp.Body.Close()
	if err != nil {
		return
	}
	js, _ := json.Marshal(token)
	snippet := []byte("<script>window.__RADAR_ERP_TOKEN__=" + string(js) + ";</script>")
	lower := bytes.ToLower(body)
	if idx := bytes.Index(lower, []byte("</head>")); idx >= 0 {
		body = append(append(append([]byte{}, body[:idx]...), snippet...), body[idx:]...)
	} else {
		body = append(snippet, body...)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.Header.Del("Content-Encoding")
	// 记住 demo 标记：后续刷新/重载不再依赖地址栏参数。
	resp.Header.Add("Set-Cookie", (&http.Cookie{
		Name: erpDemoCookie, Value: "1", Path: "/", HttpOnly: true,
		Secure:   isHTTPS(resp.Request),
		SameSite: http.SameSiteLaxMode, MaxAge: int(erpTicketTTL.Seconds()),
	}).String())
}

// requireERPTicket 校验公网 ERP 访问票据。
//
// 首次带 ?t= 进来：校验通过后种 HttpOnly Cookie 并 302 去掉 URL 里的票据，
// 避免票据留在地址栏/Referer 里；后续静态资源与 /api 请求凭 Cookie 放行。
func requireERPTicket(secret []byte, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raw := r.URL.Query().Get("t"); raw != "" {
			if sid, err := erpticket.Verify(secret, raw, time.Now()); err == nil {
				// URL 票据只活 5 分钟；换一张 1 小时的 Cookie 票据给页面内请求用。
				cookieTicket := erpticket.Sign(secret, sid, time.Now(), erpTicketTTL)
				http.SetCookie(w, &http.Cookie{
					Name: erpTicketCookie, Value: cookieTicket, Path: "/", HttpOnly: true,
					Secure:   isHTTPS(r),
					SameSite: http.SameSiteLaxMode, MaxAge: int(erpTicketTTL.Seconds()),
				})
				http.SetCookie(w, &http.Cookie{
					Name: erpDemoCookie, Value: "1", Path: "/", HttpOnly: true,
					Secure:   isHTTPS(r),
					SameSite: http.SameSiteLaxMode, MaxAge: int(erpTicketTTL.Seconds()),
				})
				u := *r.URL
				q := u.Query()
				q.Del("t")
				u.RawQuery = q.Encode()
				http.Redirect(w, r, u.RequestURI(), http.StatusFound)
				return
			}
		}
		if c, err := r.Cookie(erpTicketCookie); err == nil {
			if _, err := erpticket.Verify(secret, c.Value, time.Now()); err == nil {
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("ERP 访问票据无效或已过期，请从雷达重新打开"))
	})
}

// isHTTPS 判断浏览器侧是否走 HTTPS（Caddy 终止 TLS 后通过 X-Forwarded-Proto 告知）。
// 本机 HTTP 调试时返回 false，避免 Secure Cookie 发不出去。
func isHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// Base 代理对外地址。
func (u *uiProxy) Base() string {
	return fmt.Sprintf("http://127.0.0.1:%d/", u.port)
}

// shutdown 停止代理并等待在途请求收尾。
func (u *uiProxy) shutdown() {
	if u == nil || u.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = u.srv.Shutdown(ctx)
}

// NewRandomSecret 生成进程内随机密钥；多实例部署应改用显式配置。
func NewRandomSecret() []byte {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return []byte(hex.EncodeToString([]byte(time.Now().String())))
	}
	return buf
}
