package reef

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// SetupStatus 是运行环境"是否已初始化"的答案。
//
// 全新安装的运行环境里一个账号都没有，此时登录接口必然失败；客户端必须先问这个，
// 否则用户会盯着登录框输什么都进不去。
type SetupStatus struct {
	NeedsSetup    bool `json:"needsSetup"`
	TokenRequired bool `json:"tokenRequired"`
}

// SetupStatus 查询运行环境首启状态（无需鉴权）。
func (c *Client) SetupStatus(ctx context.Context) (SetupStatus, error) {
	var out SetupStatus
	raw, err := c.do(ctx, "setup status", http.MethodGet, "/api/setup/status", "", nil)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("reef: decode setup status: %w", err)
	}
	return out, nil
}

// BootstrapAdmin 在未初始化的运行环境上创建第一个管理员。
//
// token 是运行环境首启时写进数据目录的一次性令牌；运行环境没配令牌时传空即可。
func (c *Client) BootstrapAdmin(ctx context.Context, token, username, password, displayName string) error {
	body := map[string]string{"username": username, "password": password}
	if displayName != "" {
		body["display_name"] = displayName
	}
	var headers map[string]string
	if token != "" {
		headers = map[string]string{"X-Bootstrap-Token": token}
	}
	if _, err := c.doWith(ctx, "bootstrap admin", http.MethodPost, "/api/bootstrap-admin", "", body, headers); err != nil {
		return err
	}
	return nil
}
