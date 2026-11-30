// Package settings 保存本机运行期开关（数据源模式与知乎凭证）。
//
// 为什么单独一个包：这些值可以在界面里改、改完立即生效，和进程启动时读一次的
// config 不是一回事。凭证只存在本机文件里（0600），不经任何接口回传前端。
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 数据源模式。
const (
	ModeFixture = "fixture" // 离线快照（默认，断网可用）
	ModeZhihu   = "zhihu"   // 实时知乎开放平台
)

type file struct {
	SourceMode  string `json:"source_mode"`
	ZhihuSecret string `json:"zhihu_secret,omitempty"`
}

// Store 是并发安全的设置存储；写入时整文件替换，避免半截 JSON。
type Store struct {
	mu   sync.RWMutex
	path string
	data file
}

// Open 读取已有设置；文件不存在或损坏时退回默认（快照模式），不阻塞启动。
func Open(path, defaultMode string) *Store {
	if defaultMode != ModeZhihu {
		defaultMode = ModeFixture
	}
	s := &Store{path: path, data: file{SourceMode: defaultMode}}
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.data = file{SourceMode: defaultMode}
		}
		return s
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return s
	}
	if f.SourceMode != ModeZhihu {
		f.SourceMode = ModeFixture
	}
	s.data = f
	return s
}

func (s *Store) Mode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.SourceMode
}

func (s *Store) Secret() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.ZhihuSecret
}

func (s *Store) HasSecret() bool {
	return strings.TrimSpace(s.Secret()) != ""
}

// MaskedSecret 只回前 4 位，够用于"是不是这把钥匙"的判断，不足以还原。
func (s *Store) MaskedSecret() string {
	secret := s.Secret()
	if len(secret) <= 4 {
		return ""
	}
	return secret[:4] + "…"
}

// Update 切换模式并落盘。secret 传空表示保留原值。
func (s *Store) Update(mode, secret string) error {
	if mode != ModeFixture && mode != ModeZhihu {
		return fmt.Errorf("未知数据源模式：%s", mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data
	next.SourceMode = mode
	if strings.TrimSpace(secret) != "" {
		next.ZhihuSecret = strings.TrimSpace(secret)
	}
	if next.SourceMode == ModeZhihu && strings.TrimSpace(next.ZhihuSecret) == "" {
		return errors.New("切到实时数据源需要先填知乎 Access Secret")
	}
	if s.path != "" {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
			return fmt.Errorf("创建设置目录失败：%w", err)
		}
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		// POSIX 下 0600；Windows 上该位不生效，凭证的保护依赖
		// %LocalAppData% 本身的用户目录 ACL。
		if err := os.WriteFile(s.path, raw, 0o600); err != nil {
			return fmt.Errorf("保存设置失败：%w", err)
		}
	}
	s.data = next
	return nil
}
