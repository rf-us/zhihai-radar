package config

import (
	"os"
	"testing"
)

func TestLoadReadsDemoSwitches(t *testing.T) {
	t.Setenv("RADAR_AUTO_BOOTSTRAP", "1")
	t.Setenv("RADAR_READONLY", "1")
	t.Setenv("REEF_MANAGED", "1")

	cfg := Load()
	if !cfg.AutoBootstrap {
		t.Fatal("RADAR_AUTO_BOOTSTRAP=1 应打开自动建号")
	}
	if !cfg.ReadOnly {
		t.Fatal("RADAR_READONLY=1 应打开只读")
	}
	if !cfg.ReefManaged {
		t.Fatal("REEF_MANAGED=1 应打开托管")
	}
}

func TestLoadDefaultsToSafeValues(t *testing.T) {
	for _, key := range []string{"RADAR_AUTO_BOOTSTRAP", "RADAR_READONLY", "REEF_MANAGED"} {
		t.Setenv(key, "")
	}
	cfg := Load()
	if cfg.AutoBootstrap || cfg.ReadOnly || cfg.ReefManaged {
		t.Fatalf("默认应为关闭：autoBootstrap=%v readonly=%v managed=%v",
			cfg.AutoBootstrap, cfg.ReadOnly, cfg.ReefManaged)
	}
}

func TestLoadReefBinFromEnv(t *testing.T) {
	t.Setenv("REEF_BIN", `C:\tools\rferp-server.exe`)
	if got := Load().ReefBin; got != `C:\tools\rferp-server.exe` {
		t.Fatalf("REEF_BIN 未读到：%q", got)
	}
	_ = os.Unsetenv("REEF_BIN")
}

func TestOAuthDemoRequiresERPAccount(t *testing.T) {
	cfg := Config{ZhihuOAuthAppID: "id", ZhihuOAuthAppKey: "key", ZhihuOAuthRedirectURI: "https://x/cb"}
	if cfg.OAuthEnabled() != true || cfg.OAuthDemoReady() {
		t.Fatal("只有 OAuth 钩子时不应视为可用的知乎体验入口")
	}
	cfg.ReefDemoUser = "demo"
	if cfg.OAuthDemoReady() {
		t.Fatal("缺少密码时不应就绪")
	}
	cfg.ReefDemoPass = "pw"
	if !cfg.OAuthDemoReady() {
		t.Fatal("OAuth 与演示账号齐全时应就绪")
	}
	if cfg.ERPUIUser() != "demo" || cfg.ERPUIPass() != "pw" {
		t.Fatal("未单独配置 UI 账号时应复用演示账号")
	}
	cfg.ReefUIUser = "viewer"
	cfg.ReefUIPass = "vpw"
	if cfg.ERPUIUser() != "viewer" || cfg.ERPUIPass() != "vpw" {
		t.Fatal("UI 账号应优先")
	}
}

func TestValidateRejectsPartialCredentials(t *testing.T) {
	base := Config{ReefBase: "http://127.0.0.1:8080", Source: "fixture", Addr: ":8090"}
	bad := base
	bad.ReefDemoUser = "demo"
	if err := bad.Validate(); err == nil {
		t.Fatal("只配置 REEF_DEMO_USER 应报错")
	}
	bad = base
	bad.ReefUIUser = "viewer"
	if err := bad.Validate(); err == nil {
		t.Fatal("只配置 REEF_UI_USER 应报错")
	}
	bad = base
	bad.ERPPublicBase = "http://erp.example.com/"
	if err := bad.Validate(); err == nil {
		t.Fatal("公网 ERP 必须是 https")
	}
}
