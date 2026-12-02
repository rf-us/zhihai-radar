package reefhost

// 浏览器代理：把 RFERP web UI 完整地暴露给本机浏览器。
//
// 为什么需要它：RFERP 的 web UI 只由桌面客户端（cmd/desktop-wails）内嵌挂载，
// LAN server 的根路径只回 JSON 提示；而且未导入授权的 server 只允许"主机设备
// 指纹"登录，前端又从不自带设备头——纯浏览器直接访问 :8080 登录不进去。
// radar 在托管模式下手里正好有完整指纹，起一个只绑 127.0.0.1 的反向代理、
// 给每个请求注入 X-RFERP-Device-ID，浏览器就能走完整 UI（BOM、库存等）。
//
// 边界：
//   - 只绑 127.0.0.1：代理等于"拿着主机指纹说话"，绝不能暴露到局域网；
//   - 同设备重登会踢会话：用户在浏览器里登录会顶掉 radar 自己的 reef 会话，
//     httpapi 侧已做"401 自动重登一次"兜底（见 server.go 的 retryReef）。

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"time"
)

const (
	uiProxyMinPort = 8085 // 托管子进程占 8080-8084，代理顺延
	uiProxyMaxPort = 8089
)

// uiProxy 是一个已就绪的本地反向代理。
type uiProxy struct {
	port int
	srv  *http.Server
}

// startUIProxy 在 127.0.0.1 上挑一个空闲端口起代理。
// deviceID 为主机设备指纹（64 位十六进制），每个代理请求都会携带。
func startUIProxy(base string, deviceID string) (*uiProxy, error) {
	target, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("解析运行环境地址失败：%w", err)
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			// 浏览器没有设备标识，设备门禁只认主机指纹；统一由代理注入。
			r.Out.Header.Set("X-RFERP-Device-ID", deviceID)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("ui 代理请求 %s 失败：%v", r.URL.Path, err)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("运行环境无响应"))
		},
	}

	var lastErr error
	for port := uiProxyMinPort; port <= uiProxyMaxPort; port++ {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			lastErr = err
			continue
		}
		srv := &http.Server{
			Handler:           proxy,
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			if serveErr := srv.Serve(l); serveErr != nil && serveErr != http.ErrServerClosed {
				log.Printf("ui 代理退出：%v", serveErr)
			}
		}()
		return &uiProxy{port: port, srv: srv}, nil
	}
	return nil, fmt.Errorf("8085-8089 无空闲端口：%w", lastErr)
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
