// Package httpapi 是 radar 的 HTTP 面。
//
// 浏览器只与本服务通信；所有对 RFERP 的调用都在这里（服务端）完成，
// reef 的 token 也只存在本进程内存里，不下发前端。
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	webassets "github.com/rf-us/zhihai-radar/internal"
	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/reef"
	"github.com/rf-us/zhihai-radar/internal/service"
	"github.com/rf-us/zhihai-radar/internal/settings"
	"github.com/rf-us/zhihai-radar/internal/source"
	"github.com/rf-us/zhihai-radar/internal/store"
)

const (
	cookieName   = "radar_session"
	sessionTTL   = 8 * time.Hour
	loginTimeout = 20 * time.Second
	probeTimeout = 6 * time.Second
)

type session struct {
	token   string
	user    reef.User
	expires time.Time

	// reef 凭据仅存内存（与 token 同生命周期），用于 reef 返回 401 时自动
	// 重登一次：用户在浏览器代理里登录 RFERP 会顶掉本会话的 reef 会话
	// （同设备同账号的单会话规则），没有重登兜底的话采纳链路会假死。
	reefName string
	reefPass string

	// oauth 标记知乎体验会话：打开 ERP 时自动以演示账号登录。
	oauth bool

	dialogueOwner  string
	reefDatabaseID string
}

func (s *Server) reefDatabaseID(ctx context.Context) (string, error) {
	info, err := s.reef.Probe(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(info.DatabaseID), nil
}

func (s *Server) checkReefDatabase(ctx context.Context, expected string) error {
	actual, err := s.reefDatabaseID(ctx)
	if err != nil {
		return err
	}
	if actual == "" || expected == "" {
		return errors.New("无法确认 ERP 数据库身份，请重新连接")
	}
	if actual != expected {
		return errors.New("ERP 数据库已切换，请重新登录")
	}
	return nil
}

// retryReef 在 reef 返回 401 时用会话里保存的凭据重登一次再重试。
// 没存凭据（理论上不会发生）或重登仍失败时原样返回首次错误。
func (s *Server) retryReef(sess *session, call func() error) error {
	err := call()
	if err == nil {
		return nil
	}
	var apiErr *reef.APIError
	if !errors.As(err, &apiErr) || !apiErr.IsUnauthorized() || sess.reefName == "" {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	defer cancel()
	if err := s.checkReefDatabase(ctx, sess.reefDatabaseID); err != nil {
		return err
	}
	res, loginErr := s.reef.Login(ctx, sess.reefName, sess.reefPass)
	if loginErr != nil {
		return err // 登录失败时展示原始错误更贴近现场
	}
	if res.User.ID != sess.user.ID || res.User.Role != sess.user.Role {
		return errors.New("ERP 账号或权限已变更，请重新登录")
	}
	if err := s.checkReefDatabase(ctx, sess.reefDatabaseID); err != nil {
		return err
	}
	s.mu.Lock()
	sess.token = res.Token
	s.mu.Unlock()
	return call()
}

func (s *Server) reefToken(sess *session) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sess.token
}

type Server struct {
	cfg      config.Config
	st       *store.Store
	reef     *reef.Client
	analyzer *service.Analyzer

	// src 是真正被分析器使用的数据源：有 DataDir 时是"快照/实时"双源。
	src     source.Source
	sets    *settings.Store
	fixture *source.Fixture

	// reefStatus 由托管模式注入，供 /api/reef/status 展示子进程状态（down/exitCode）。
	// 外部模式为 nil，此时状态只探测 reef 连通性。
	reefStatus func() map[string]any

	mu               sync.Mutex
	sessions         map[string]*session
	limiter          *rateLimiter
	dialogueMu       sync.Mutex
	runningDialogues map[string]*dialogueSession
	adoptLocks       [64]sync.Mutex

	now func() time.Time

	// OAuth 端点：默认官方地址，测试用 WithOAuthEndpoints 注入假服务。
	oauthAuthorizeURL string
	oauthTokenURL     string
	oauthUserURL      string

	// 公网 ERP UI：publicBase 非空时，open-ui 返回带一次性票据的公网地址；
	// ticketSecret 由 main 生成/配置，与 reefhost 代理共享。
	erpPublicBase   string
	erpTicketSecret []byte
}

// WithERPAccess 注入公网 ERP 地址与票据密钥（本机演示可留空）。
func WithERPAccess(publicBase string, secret []byte) func(*Server) {
	return func(s *Server) {
		s.erpPublicBase = strings.TrimSpace(publicBase)
		s.erpTicketSecret = secret
	}
}

// WithOAuthEndpoints 替换知乎 OAuth 端点，供单测用本地假服务。
func WithOAuthEndpoints(authorize, token, user string) func(*Server) {
	return func(s *Server) {
		s.oauthAuthorizeURL = authorize
		s.oauthTokenURL = token
		s.oauthUserURL = user
	}
}

// WithReefStatus 注入托管运行状态（仅 main 在托管模式调用）。
func WithReefStatus(f func() map[string]any) func(*Server) {
	return func(s *Server) { s.reefStatus = f }
}

// NewWithOptions 在 New 基础上应用可选装配；测试与 main 都可用。
func NewWithOptions(cfg config.Config, st *store.Store, opts ...func(*Server)) *Server {
	s := New(cfg, st)
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func New(cfg config.Config, st *store.Store) *Server {
	s := &Server{
		cfg:               cfg,
		st:                st,
		reef:              reef.New(cfg.ReefBase).WithDevice(cfg.ReefDeviceID),
		sessions:          make(map[string]*session),
		now:               time.Now,
		limiter:           newRateLimiter(time.Now),
		runningDialogues:  make(map[string]*dialogueSession),
		oauthAuthorizeURL: defaultAuthorizeURL,
		oauthTokenURL:     defaultTokenURL,
		oauthUserURL:      defaultUserURL,
	}
	s.src = buildSource(cfg)
	// 有数据目录才有"可切换的数据源"：设置要落盘，测试环境（无 DataDir）保持静态源。
	if cfg.DataDir != "" {
		mode := settings.ModeFixture
		if cfg.Source == "zhihu" {
			mode = settings.ModeZhihu
		}
		s.sets = settings.Open(filepath.Join(cfg.DataDir, "settings.json"), mode)
		s.src = s.buildDynamic(cfg)
	}
	s.analyzer = service.NewAnalyzer(s.src, st)
	return s
}

// buildDynamic 组装"快照 + 实时"双源：模式改一次立即生效，不用重启。
func (s *Server) buildDynamic(cfg config.Config) source.Source {
	fallback := source.Source(source.Unavailable{Reason: "离线快照未加载"})
	if fixture, err := source.LoadFixtureDir(cfg.FixtureDir()); err == nil {
		s.fixture = fixture
		fallback = fixture
	} else {
		log.Printf("离线快照加载失败：%v（实时模式仍可用）", err)
	}
	return &source.Dynamic{
		Fixture: fallback,
		Live: func() source.Source {
			secret := s.sets.Secret()
			if secret == "" {
				secret = cfg.ZhihuSecret
			}
			if secret == "" {
				return source.Unavailable{Reason: "未配置知乎 Access Secret"}
			}
			return source.NewZhihu(cfg.ZhihuBase(), secret)
		},
		Mode: s.sets.Mode,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// 知乎 OAuth（可选；未配置 App ID/Key 时入口隐藏）
	mux.HandleFunc("GET /api/auth/config", s.handleAuthConfig)
	mux.HandleFunc("GET /api/auth/zhihu/start", s.handleZhihuAuthStart)
	mux.HandleFunc("GET /api/auth/zhihu/callback", s.handleZhihuAuthCallback)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /api/settings/source", s.requireSession(s.handleGetSourceSettings))
	mux.HandleFunc("PUT /api/settings/source", s.requireSession(s.handleUpdateSourceSettings))
	mux.HandleFunc("GET /api/setup/status", s.handleSetupStatus)
	mux.HandleFunc("POST /api/setup/admin", s.handleSetupAdmin)
	mux.HandleFunc("POST /api/session", s.handleLogin)
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("DELETE /api/session", s.handleLogout)
	mux.HandleFunc("GET /api/reef/status", s.requireSession(s.handleReefStatus))
	mux.HandleFunc("GET /api/reef/ui-url", s.requireSession(s.handleERPUIURL))
	mux.HandleFunc("POST /api/reef/open-ui", s.requireSession(s.handleOpenERPUI))
	mux.HandleFunc("GET /api/reef/parts", s.requireSession(s.handleParts))
	mux.HandleFunc("POST /api/analyze", s.withAnalyzeRateLimit(s.requireSession(s.handleAnalyze)))
	mux.HandleFunc("POST /api/dialogue/sessions", s.requireSession(s.openDialogue))
	mux.HandleFunc("GET /api/dialogue/sessions", s.requireSession(s.listDialogues))
	mux.HandleFunc("GET /api/dialogue/opportunities/{id}", s.requireSession(s.reportDialogue))
	mux.HandleFunc("POST /api/dialogue/opportunities/{id}", s.requireSession(s.reportDialogue))
	mux.HandleFunc("GET /api/dialogue/sessions/{id}", s.requireSession(s.withDialogue(s.readDialogue)))
	mux.HandleFunc("POST /api/dialogue/sessions/{id}/turns", s.requireSession(s.withDialogue(s.turnDialogue)))
	mux.HandleFunc("PUT /api/dialogue/sessions/{id}/slots/{slot}", s.requireSession(s.withDialogue(s.editDialogue)))
	mux.HandleFunc("POST /api/dialogue/sessions/{id}/analyze", s.requireSession(s.withDialogue(s.startDialogueAnalysis)))
	mux.HandleFunc("POST /api/dialogue/sessions/{id}/cancel", s.requireSession(s.withDialogue(s.cancelDialogueAnalysis)))
	mux.HandleFunc("POST /api/dialogue/sessions/{id}/reset", s.requireSession(s.withDialogue(s.resetDialogue)))
	mux.HandleFunc("PUT /api/dialogue/sessions/{id}/draft", s.requireSession(s.withDialogue(s.draftDialogue)))
	mux.HandleFunc("POST /api/dialogue/sessions/{id}/next", s.requireSession(s.withDialogue(s.nextDialogue)))
	mux.HandleFunc("GET /api/opportunities", s.requireSession(s.handleListOpportunities))
	mux.HandleFunc("GET /api/opportunity", s.requireSession(s.handleGetOpportunity))
	// 供应链比价（issue #4）
	mux.HandleFunc("GET /api/suppliers", s.requireSession(s.handleListSuppliers))
	mux.HandleFunc("POST /api/suppliers", s.requireSession(s.handleCreateSupplier))
	mux.HandleFunc("DELETE /api/suppliers", s.requireSession(s.handleDeleteSupplier))
	mux.HandleFunc("GET /api/opportunities/{id}/quotes", s.requireSession(s.handleListQuotes))
	mux.HandleFunc("POST /api/opportunities/{id}/quotes", s.requireSession(s.handleCreateQuote))
	mux.HandleFunc("GET /api/opportunities/{id}/quotes/compare", s.requireSession(s.handleCompareQuotes))
	mux.HandleFunc("POST /api/opportunities/{id}/quotes/{qid}/select", s.requireSession(s.handleSelectQuote))
	// 成本测算与 D5 回写（issue #5）
	mux.HandleFunc("GET /api/opportunities/{id}/cost", s.requireSession(s.handleGetCost))
	mux.HandleFunc("POST /api/opportunities/{id}/cost", s.requireSession(s.handleSaveCost))
	mux.HandleFunc("DELETE /api/opportunities/{id}/cost", s.requireSession(s.handleDeleteCost))
	// 报告导出（issue #8）
	mux.HandleFunc("GET /api/opportunities/{id}/report", s.requireSession(s.handleExportReport))
	// 采纳写回 RFERP（issue #6：建零件 + 写供应商）
	mux.HandleFunc("POST /api/opportunities/{id}/adopt/preview", s.requireSession(s.handleAdoptPreview))
	mux.HandleFunc("POST /api/opportunities/{id}/adopt", s.requireSession(s.handleAdopt))
	mux.HandleFunc("GET /api/opportunities/{id}/adoption", s.requireSession(s.handleAdoptionReceipt))
	// 静态资源与前端 history 路由（来自前端骨架）：保留上面所有 API 路由，
	// 静态服务用前端的 newStaticHandler 以支持 / 直达、未构建回退与 JSON 404。
	indexHTML, _ := webassets.IndexHTML()
	mux.Handle("/", newStaticHandler(webassets.FS(), indexHTML, webassets.Fallback()))
	return s.withLogging(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"time":     s.now().UTC().Format(time.RFC3339),
		"reefBase": s.cfg.ReefBase,
	})
}

// handleReady 回答"能不能干活"：探测运行环境是否连上。
// 与 healthz 分开——进程活着不代表 RFERP 就绪，部署监控需要后者。
func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()
	if _, err := s.reef.Probe(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unavailable", "reason": err.Error(),
		})
		return
	}
	out := map[string]any{"status": "ready"}
	if s.reefStatus != nil {
		for k, v := range s.reefStatus() {
			out[k] = v
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if body.Username == "" || body.Password == "" {
		writeErr(w, http.StatusBadRequest, "用户名和密码不能为空")
		return
	}

	s.loginAndRespond(w, r, body.Username, body.Password)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.session(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": sess.user, "reefBase": s.cfg.ReefBase})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReefStatus(w http.ResponseWriter, r *http.Request, sess *session) {
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()

	out := map[string]any{
		"connected": false,
		"user":      sess.user,
		"canAdopt":  s.canAdopt(sess),
		"reefBase":  s.cfg.ReefBase,
	}
	// 托管模式：先把子进程状态放进去；下面连通性结果会覆盖 connected/message。
	// 指纹只由注入函数给前 8 位，这里不再拼完整值。
	if s.reefStatus != nil {
		for k, v := range s.reefStatus() {
			out[k] = v
		}
	}
	info, err := s.reef.Probe(ctx)
	if err != nil {
		out["message"] = "无法连接 RFERP：" + err.Error()
		writeJSON(w, http.StatusOK, out)
		return
	}
	out["connected"] = true
	out["reef"] = info
	out["compatible"] = info.APIVersion == reef.SupportedAPIVersion
	if info.APIVersion != reef.SupportedAPIVersion {
		out["message"] = fmt.Sprintf("RFERP 接口版本为 %d，本工具只验证过 %d，可能不兼容",
			info.APIVersion, reef.SupportedAPIVersion)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleParts(w http.ResponseWriter, r *http.Request, sess *session) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var parts []reef.Part
	err := s.retryReef(sess, func() error {
		var callErr error
		parts, callErr = s.reef.ListParts(ctx, s.reefToken(sess))
		return callErr
	})
	if err != nil {
		writeReefErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, parts)
}

func (s *Server) requireSession(next func(http.ResponseWriter, *http.Request, *session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := s.session(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r, sess)
	}
}

func (s *Server) session(r *http.Request) (*session, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[c.Value]
	if !ok {
		return nil, false
	}
	if s.now().After(sess.expires) {
		delete(s.sessions, c.Value)
		return nil, false
	}
	return sess, true
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		next.ServeHTTP(w, r)
		// 不记录请求体与 token；只留方法与路径，便于排查。
		log.Printf("%s %s %s", r.Method, r.URL.Path, s.now().Sub(start).Round(time.Millisecond))
	})
}

func newSessionID() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// writeReefErr 把 RFERP 的失败翻译成 HTTP。401/403 原样透出：
// 前端据此提示"会话失效"或"需要管理员账号"，比笼统的 500 有用。
func writeReefErr(w http.ResponseWriter, err error) {
	var apiErr *reef.APIError
	switch {
	case errors.As(err, &apiErr):
		writeErr(w, apiErr.Status, apiErr.Message)
	case errors.Is(err, reef.ErrUnreachable):
		writeErr(w, http.StatusBadGateway, "无法连接 RFERP："+err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

// buildSource 选择数据源。真实知乎客户端尚未接入（需要 access secret 与官方路径），
// 当前只支持离线快照；未配置时返回明确的"不可用"，而不是空数据。
func buildSource(cfg config.Config) source.Source {
	if cfg.Source != "fixture" {
		if cfg.ZhihuSecret != "" {
			return source.NewZhihu(cfg.ZhihuBase(), cfg.ZhihuSecret)
		}
		return source.Unavailable{Reason: "未配置 ZHIHU_ACCESS_SECRET，且未指定 RADAR_SOURCE=fixture"}
	}
	f, err := source.LoadFixtureDir(cfg.FixtureDir())
	if err != nil {
		log.Printf("离线快照加载失败：%v，改试真实知乎接口", err)
		if cfg.ZhihuSecret != "" {
			return source.NewZhihu(cfg.ZhihuBase(), cfg.ZhihuSecret)
		}
		return source.Unavailable{Reason: "离线快照加载失败：" + err.Error()}
	}
	return f
}

// writeServerErr 记录内部错误，只向客户端回通用信息，避免泄露 SQL 与表名。
func writeServerErr(w http.ResponseWriter, err error) {
	log.Printf("api: internal error: %v", err)
	writeErr(w, http.StatusInternalServerError, "internal error")
}
