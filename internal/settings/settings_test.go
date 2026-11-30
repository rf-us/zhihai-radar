package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOpenDefaultsToFixture(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "settings.json"), ModeFixture)
	if s.Mode() != ModeFixture {
		t.Fatalf("默认应为快照模式，得到 %q", s.Mode())
	}
	if s.HasSecret() {
		t.Fatal("默认不应有凭证")
	}
}

func TestUpdatePersistsAndMasksSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Open(path, ModeFixture)

	if err := s.Update(ModeZhihu, "abcdef123456"); err != nil {
		t.Fatalf("切换实时模式：%v", err)
	}
	if s.Mode() != ModeZhihu {
		t.Fatalf("模式未切换：%q", s.Mode())
	}
	if got := s.MaskedSecret(); got != "abcd…" {
		t.Fatalf("掩码应为 abcd…，得到 %q", got)
	}

	// 重新打开应读回同样的值
	again := Open(path, ModeFixture)
	if again.Mode() != ModeZhihu || again.Secret() != "abcdef123456" {
		t.Fatalf("落盘未生效：mode=%q secret=%q", again.Mode(), again.Secret())
	}

	// 文件权限：POSIX 下必须是 0600。Windows 上 0600 不生效，
	// 保护来自 %LocalAppData% 的用户目录 ACL，这里跳过。
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("凭证文件权限过宽：%v", perm)
	}
}

func TestUpdateRequiresSecretForZhihu(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "settings.json"), ModeFixture)
	if err := s.Update(ModeZhihu, ""); err == nil {
		t.Fatal("没有凭证时切实时模式应报错")
	}
	if s.Mode() != ModeFixture {
		t.Fatalf("失败后模式不应变化，得到 %q", s.Mode())
	}
}

func TestUpdateKeepsSecretWhenEmpty(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "settings.json"), ModeFixture)
	if err := s.Update(ModeZhihu, "keep-me-1234"); err != nil {
		t.Fatal(err)
	}
	// 切回快照再切回实时，不传 secret 应保留原值
	if err := s.Update(ModeFixture, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ModeZhihu, ""); err != nil {
		t.Fatalf("留空表示不改，应沿用已存凭证：%v", err)
	}
	if s.Secret() != "keep-me-1234" {
		t.Fatalf("凭证被清空了：%q", s.Secret())
	}
}

func TestUpdateRejectsUnknownMode(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "settings.json"), ModeFixture)
	if err := s.Update("crawl", ""); err == nil {
		t.Fatal("未知模式应报错")
	}
}
