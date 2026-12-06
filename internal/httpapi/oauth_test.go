package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/reef"
	"github.com/rf-us/zhihai-radar/internal/store"
)

func TestAuthConfigHiddenWhenNotConfigured(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	s := New(config.Config{Source: "fixture"}, st)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/config", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "false") {
		t.Fatalf("未配置应隐藏入口：%d %s", rec.Code, rec.Body.String())
	}
}

func TestAuthConfigVisibleWhenConfigured(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	cfg := config.Config{
		Source: "fixture", ZhihuOAuthAppID: "id", ZhihuOAuthAppKey: "key", ZhihuOAuthRedirectURI: "http://localhost/cb",
		ReefDemoUser: "radar-demo", ReefDemoPass: "pw",
	}
	s := New(cfg, st)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/config", nil))
	if !strings.Contains(rec.Body.String(), "true") {
		t.Fatalf("配置齐全应显示入口：%s", rec.Body.String())
	}
}

func TestAuthConfigHiddenWithoutDemoAccount(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	cfg := config.Config{Source: "fixture", ZhihuOAuthAppID: "id", ZhihuOAuthAppKey: "key", ZhihuOAuthRedirectURI: "http://localhost/cb"}
	s := New(cfg, st)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/config", nil))
	if !strings.Contains(rec.Body.String(), "false") {
		t.Fatalf("没有演示 ERP 账号时不应展示入口：%s", rec.Body.String())
	}
}

func TestOAuthSessionCannotChangeSourceSettings(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/settings/source", strings.NewReader(`{"mode":"zhihu"}`))
	s.handleUpdateSourceSettings(rec, req, &session{oauth: true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("OAuth 会话不应修改全局数据源：%d %s", rec.Code, rec.Body.String())
	}
}

func TestZhihuAuthStartRedirects(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	cfg := config.Config{Source: "fixture", ZhihuOAuthAppID: "id", ZhihuOAuthAppKey: "key", ZhihuOAuthRedirectURI: "http://localhost/cb"}
	s := New(cfg, st)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/zhihu/start", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("应 302，got %d %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.Contains(loc, "app_id=id") || !strings.Contains(loc, "state=") {
		t.Fatalf("授权 URL 不完整：%s", loc)
	}
}

func TestZhihuAuthCallbackWithFakeEndpoints(t *testing.T) {
	// 假知乎服务：换 token + 取用户。
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/access_token":
			fmt.Fprint(w, `{"access_token":"tok"}`)
		case "/user":
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("用户接口应带 Bearer token")
			}
			fmt.Fprint(w, `{"uid":123,"fullname":"评委用户"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	fakeReef := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/serverinfo" {
			fmt.Fprint(w, `{"appVersion":"test","apiVersion":1,"databaseId":"db-test","storage":"sqlite"}`)
			return
		}
		if r.URL.Path != "/api/login" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Username != "radar-demo" || body.Password != "pw" {
			http.Error(w, `{"error":"bad credentials"}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"token":"reef-token","user":{"id":7,"username":"radar-demo","display_name":"演示管理员","role":"admin"}}`)
	}))
	defer fakeReef.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "radar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeTestStore(t, st)
	_ = st.Migrate(context.Background())
	cfg := config.Config{
		Source: "fixture", ReefBase: fakeReef.URL,
		ZhihuOAuthAppID: "id", ZhihuOAuthAppKey: "key", ZhihuOAuthRedirectURI: "http://localhost/cb",
		ReefDemoUser: "radar-demo", ReefDemoPass: "pw",
	}
	s := NewWithOptions(cfg, st, WithOAuthEndpoints(fake.URL+"/authorize", fake.URL+"/access_token", fake.URL+"/user"))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/auth/zhihu/callback?authorization_code=abc&state=xyz", nil)
	req.AddCookie(&http.Cookie{Name: stateCookieName, Value: "xyz"})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("回调应回首页：%d %s", rec.Code, rec.Header().Get("Location"))
	}
	// 会话应建立，并持有共享演示 ERP 账号的 reef token。
	var sess *session
	for _, v := range s.sessions {
		if strings.Contains(v.user.DisplayName, "评委用户") {
			sess = v
		}
	}
	if sess == nil {
		t.Fatal("OAuth 会话未建立")
	}
	if sess.token != "reef-token" {
		t.Fatalf("OAuth 会话应持有 reef token，got %q", sess.token)
	}
	if sess.user.Role != reef.RoleAdmin || !s.canAdopt(sess) {
		t.Fatalf("OAuth 演示会话应可采纳：%+v", sess.user)
	}
	if sess.reefName != "radar-demo" || sess.reefPass != "pw" {
		t.Fatalf("应保存演示账号用于 401 重登：%+v", sess)
	}
	if !strings.Contains(sess.user.DisplayName, "知乎体验") {
		t.Fatalf("展示名应标注知乎体验：%q", sess.user.DisplayName)
	}
}
