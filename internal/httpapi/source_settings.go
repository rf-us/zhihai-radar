package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/rf-us/zhihai-radar/internal/settings"
	"github.com/rf-us/zhihai-radar/internal/source"
)

// 数据源设置：界面里切换"离线快照 / 实时知乎"。
//
// 凭证只进不出——GET 只回"是否配过 + 前 4 位"，明文永远不下发前端。

// sourceProbeTimeout 是切换前试打一次实时接口的超时。宁可多花 10 秒，
// 也不要把一把坏钥匙存下来、等用户分析到一半才发现。
const sourceProbeTimeout = 15 * time.Second

// handleGetSourceSettings GET /api/settings/source
func (s *Server) handleGetSourceSettings(w http.ResponseWriter, r *http.Request, _ *session) {
	if s.sets == nil {
		writeErr(w, http.StatusNotImplemented, "当前部署不支持运行时切换数据源")
		return
	}
	writeJSON(w, http.StatusOK, s.sourceSettings())
}

// handleUpdateSourceSettings PUT /api/settings/source
func (s *Server) handleUpdateSourceSettings(w http.ResponseWriter, r *http.Request, sess *session) {
	// 数据源与 Access Secret 是全局的；知乎体验账号不能替所有人改。
	if sess.oauth {
		writeErr(w, http.StatusForbidden, "知乎体验账号不能修改全局数据源")
		return
	}
	if s.sets == nil {
		writeErr(w, http.StatusNotImplemented, "当前部署不支持运行时切换数据源")
		return
	}
	var body struct {
		Mode   string `json:"mode"`
		Secret string `json:"secret"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Mode = strings.TrimSpace(body.Mode)
	body.Secret = strings.TrimSpace(body.Secret)
	if body.Mode != settings.ModeFixture && body.Mode != settings.ModeZhihu {
		writeErr(w, http.StatusBadRequest, "mode 只能是 fixture 或 zhihu")
		return
	}

	if body.Mode == settings.ModeZhihu {
		secret := body.Secret
		if secret == "" {
			secret = s.sets.Secret()
		}
		if secret == "" {
			secret = s.cfg.ZhihuSecret
		}
		if secret == "" {
			writeErr(w, http.StatusBadRequest, "切到实时数据源前，请先填知乎 Access Secret")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), sourceProbeTimeout)
		defer cancel()
		// 试打一次：凭证错、网络不通、配额耗尽在这里就暴露。
		if _, err := source.NewZhihu(s.cfg.ZhihuBase(), secret).SearchZhihu(ctx, "咖啡机", 1); err != nil {
			writeErr(w, http.StatusBadRequest, "凭证不可用："+sourceErrText(err))
			return
		}
	}

	if err := s.sets.Update(body.Mode, body.Secret); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.sourceSettings())
}

// sourceSettings 是给前端的状态快照（不含明文凭证）。
func (s *Server) sourceSettings() map[string]any {
	keywords := []string{}
	if s.fixture != nil {
		keywords = s.fixture.Keywords()
	}
	out := map[string]any{
		"mode":            s.sets.Mode(),
		"builtinKeywords": keywords,
		"fixtureReady":    s.fixture != nil,
	}
	if hint := s.sets.MaskedSecret(); hint != "" {
		out["secretHint"] = hint
		out["hasSecret"] = true
	} else if s.cfg.ZhihuSecret != "" {
		out["hasSecret"] = true
		out["secretFromEnv"] = true
	} else {
		out["hasSecret"] = false
	}
	return out
}

// sourceErrText 把上游错误翻成一句人话，语气与分析的失败原因保持一致。
func sourceErrText(err error) string {
	switch {
	case errors.Is(err, source.ErrUnauthorized):
		return "凭证无效或已过期"
	case errors.Is(err, source.ErrQuotaExhausted):
		return "当日配额已用完"
	case errors.Is(err, source.ErrRateLimited):
		return "触发频率限制，稍后再试"
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时"
	case errors.Is(err, source.ErrUnavailable):
		return "上游不可用"
	}
	return err.Error()
}
