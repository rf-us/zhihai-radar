package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/store"
)

// newSetupTestServer 起一个假的运行环境，模拟"未初始化 → 用令牌建号 → 可登录"。
func newSetupTestServer(t *testing.T, needsSetup bool) (*httptest.Server, *Server, string) {
	t.Helper()

	var gotToken string
	initialized := !needsSetup
	reefSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/setup/status":
			writeTestJSON(w, map[string]any{"needsSetup": !initialized, "tokenRequired": true})
		case "/api/bootstrap-admin":
			gotToken = r.Header.Get("X-Bootstrap-Token")
			if gotToken == "" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"token required"}`))
				return
			}
			initialized = true
			writeTestJSON(w, map[string]any{"id": 1, "username": "owner", "role": "admin"})
		case "/api/login":
			writeTestJSON(w, map[string]any{
				"token": "reef-token",
				"user":  map[string]any{"id": 1, "username": "owner", "role": "admin"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(reefSrv.Close)

	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "rferp", "初始化令牌.txt")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o755); err != nil {
		t.Fatal(err)
	}
	// 与运行环境真实写法一致：标题 + 说明 + 令牌行。
	content := "RFERP 首次初始化令牌\n\nC2GQ62E8\n\n用途：在第一台客户端上「创建管理员」时输入。\n"
	if err := os.WriteFile(tokenPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeTestStore(t, st) })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}

	s := New(config.Config{Source: "fixture", ReefBase: reefSrv.URL, DataDir: dir}, st)
	return httptest.NewServer(s.Handler()), s, tokenPath
}

func writeTestJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestSetupStatusReportsNeedsSetup(t *testing.T) {
	ts, _, _ := newSetupTestServer(t, true)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/setup/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var out struct {
		Reachable  bool `json:"reachable"`
		NeedsSetup bool `json:"needsSetup"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.Reachable || !out.NeedsSetup {
		t.Fatalf("应返回 reachable=true needsSetup=true，得到 %+v", out)
	}
}

func TestSetupAdminUsesTokenAndLogsIn(t *testing.T) {
	ts, s, _ := newSetupTestServer(t, true)
	defer ts.Close()

	body := `{"username":"owner","password":"strong-pass","display_name":"Owner"}`
	resp, err := http.Post(ts.URL+"/api/setup/admin", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("建号应成功，得到 %d", resp.StatusCode)
	}
	if len(s.sessions) != 1 {
		t.Fatalf("建号后应直接登录（写一个会话），得到 %d 个", len(s.sessions))
	}
	cookies := resp.Cookies()
	if len(cookies) == 0 || cookies[0].Name != cookieName {
		t.Fatalf("应下发会话 cookie，得到 %+v", cookies)
	}
}

func TestSetupAdminRejectsWhenAlreadyInitialized(t *testing.T) {
	ts, _, _ := newSetupTestServer(t, false)
	defer ts.Close()

	body := `{"username":"owner","password":"strong-pass"}`
	resp, err := http.Post(ts.URL+"/api/setup/admin", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("已初始化时应返回 409，得到 %d", resp.StatusCode)
	}
}

func TestSetupAdminValidatesAccount(t *testing.T) {
	ts, _, _ := newSetupTestServer(t, true)
	defer ts.Close()

	cases := map[string]string{
		"用户名过短":  `{"username":"ab","password":"strong-pass"}`,
		"密码过短":   `{"username":"owner","password":"short"}`,
		"用户名带空格": `{"username":"own er","password":"strong-pass"}`,
	}
	for name, body := range cases {
		resp, err := http.Post(ts.URL+"/api/setup/admin", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s 应返回 400，得到 %d", name, resp.StatusCode)
		}
	}
}

func TestReadTokenFileSkipsProse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "初始化令牌.txt")
	content := "RFERP 首次初始化令牌\n\nF6REXP29\n\n用途：在第一台客户端上「创建管理员」时输入。\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readTokenFile(path); got != "F6REXP29" {
		t.Fatalf("应读到 F6REXP29，得到 %q", got)
	}
	if got := readTokenFile(filepath.Join(dir, "missing.txt")); got != "" {
		t.Fatalf("文件不存在时应返回空，得到 %q", got)
	}
}

func TestAutoProvisionCreatesDemoAdminAndExposesIt(t *testing.T) {
	ts, s, _ := newSetupTestServer(t, true)
	defer ts.Close()
	s.cfg.AutoBootstrap = true

	if err := s.AutoProvision(context.Background()); err != nil {
		t.Fatalf("自动建号失败：%v", err)
	}

	resp, err := http.Get(ts.URL + "/api/setup/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		NeedsSetup  bool `json:"needsSetup"`
		DemoAccount *struct {
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"demoAccount"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.NeedsSetup {
		t.Fatal("建号后不应再要求初始化")
	}
	if out.DemoAccount == nil || out.DemoAccount.Username != DemoUsername || out.DemoAccount.Password != DemoPassword {
		t.Fatalf("应返回预置演示账号，得到 %+v", out.DemoAccount)
	}
}

func TestAutoProvisionSkippedWhenDisabled(t *testing.T) {
	_, s, _ := newSetupTestServer(t, true)
	s.cfg.AutoBootstrap = false
	if err := s.AutoProvision(context.Background()); err != nil {
		t.Fatalf("开关关闭时不应报错：%v", err)
	}
}
