package reefhost

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/erpticket"
)

func TestInjectERPToken(t *testing.T) {
	var gotDevice string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/login" {
			http.NotFound(w, r)
			return
		}
		gotDevice = r.Header.Get("X-RFERP-Device-ID")
		_, _ = io.WriteString(w, `{"token":"reef-token","user":{"id":1,"username":"viewer","role":"viewer"}}`)
	}))
	defer fake.Close()

	ui := &uiSession{base: fake.URL, deviceID: "dev-1", user: "viewer", pass: "pw", hc: fake.Client()}
	resp := &http.Response{
		Request: &http.Request{Method: http.MethodGet, URL: &url.URL{Path: "/", RawQuery: "demo=1"}},
		Header:  http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:    io.NopCloser(strings.NewReader("<html><head></head><body>app</body></html>")),
	}
	injectERPToken(resp, ui)
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if gotDevice != "dev-1" {
		t.Fatalf("登录请求应带设备指纹，got %q", gotDevice)
	}
	if !strings.Contains(string(body), `window.__RADAR_ERP_TOKEN__="reef-token"`) {
		t.Fatalf("首页未注入 token：%s", body)
	}
	if !strings.Contains(string(body), "</head>") {
		t.Fatalf("注入后 HTML 不完整：%s", body)
	}
}

func TestInjectERPTokenSkippedWithoutDemoMarker(t *testing.T) {
	logins := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		logins++
		_, _ = io.WriteString(w, `{"token":"reef-token"}`)
	}))
	defer fake.Close()

	ui := &uiSession{base: fake.URL, user: "viewer", pass: "pw", hc: fake.Client()}
	resp := &http.Response{
		Request: &http.Request{Method: http.MethodGet, URL: &url.URL{Path: "/"}},
		Header:  http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:    io.NopCloser(strings.NewReader("<html><head></head><body>app</body></html>")),
	}
	injectERPToken(resp, ui)
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "__RADAR_ERP_TOKEN__") {
		t.Fatal("没有 demo 标记时不应注入 token")
	}
	if logins != 0 {
		t.Fatalf("没有 demo 标记时不应登录 ERP，got %d 次", logins)
	}
}

func TestRequireERPTicket(t *testing.T) {
	secret := []byte("secret")
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := requireERPTicket(secret, next)

	// 无票据 → 401
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无票据应 401，got %d", rec.Code)
	}

	// 带有效票据 → 302 + 种 Cookie
	token := erpticket.Sign(secret, "sid", time.Now(), time.Minute)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?t="+token+"&open=bom&product_id=42", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("有效票据应 302，got %d", rec.Code)
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal("应种访问 Cookie")
	}
	location := rec.Header().Get("Location")
	if location != "/?open=bom&product_id=42" {
		t.Fatalf("重定向应保留 BOM 目标并移除票据，got %q", location)
	}

	// 带有效 Cookie → 放行
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, location, nil)
	req.AddCookie(&http.Cookie{Name: erpTicketCookie, Value: token})
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("有效 Cookie 应放行，got %d", rec.Code)
	}
}
