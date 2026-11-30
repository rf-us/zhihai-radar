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
