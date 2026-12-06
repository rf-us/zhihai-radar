package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// 首启向导：全新安装的运行环境里没有任何账号，登录必然失败。
// radar 在这里补两件事——告诉前端"需要初始化"，以及在用户填完账号后
// 用运行环境自己写进数据目录的一次性令牌完成建号，并直接登录。

// setupTimeout 比普通请求短：首启判断卡住时，登录入口必须仍然可用。
const setupTimeout = 6 * time.Second

// tokenLine 匹配运行环境写入的令牌行（形如 C2GQ62E8），跳过文件里的说明文字。
var tokenLine = regexp.MustCompile(`^[A-Z0-9]{6,16}$`)

// handleSetupStatus GET /api/setup/status
//
// 运行环境还没起来（桌面端启动竞态）时不报错：返回 reachable=false，
// 前端据此保留登录入口，而不是把用户挡在"初始化"页。
func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), setupTimeout)
	defer cancel()

	status, err := s.reef.SetupStatus(ctx)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"reachable": false, "needsSetup": false})
		return
	}
	out := map[string]any{
		"reachable":     true,
		"needsSetup":    status.NeedsSetup,
		"tokenRequired": status.TokenRequired,
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetupAdmin POST /api/setup/admin
//
// 只在运行环境未初始化时可用；建号成功后直接换取会话，用户不用再登一次。
func (s *Server) handleSetupAdmin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	body.DisplayName = strings.TrimSpace(body.DisplayName)
	if msg := validateAdminAccount(body.Username, body.Password); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), setupTimeout+4*time.Second)
	defer cancel()

	status, err := s.reef.SetupStatus(ctx)
	if err != nil {
		writeReefErr(w, err)
		return
	}
	if !status.NeedsSetup {
		writeErr(w, http.StatusConflict, "这台机器已经初始化过，请直接登录")
		return
	}

	token := s.bootstrapToken()
	if status.TokenRequired && token == "" {
		writeErr(w, http.StatusInternalServerError,
			"找不到初始化令牌：请确认运行环境数据目录里的 '初始化令牌.txt' 存在，或用 REEF_BOOTSTRAP_TOKEN 指定")
		return
	}
	if err := s.reef.BootstrapAdmin(ctx, token, body.Username, body.Password, body.DisplayName); err != nil {
		writeReefErr(w, err)
		return
	}

	// 建号成功即登录：少一步输入，也避免刚设的密码又打错。
	s.loginAndRespond(w, r, body.Username, body.Password)
}

// loginAndRespond 登录并写会话 cookie，登录与首启建号共用。
func (s *Server) loginAndRespond(w http.ResponseWriter, r *http.Request, username, password string) {
	ctx, cancel := context.WithTimeout(r.Context(), loginTimeout)
	defer cancel()

	databaseID, err := s.reefDatabaseID(ctx)
	if err != nil {
		writeReefErr(w, err)
		return
	}
	res, err := s.reef.Login(ctx, username, password)
	if err != nil {
		writeReefErr(w, err)
		return
	}
	if databaseID != "" {
		if err := s.checkReefDatabase(ctx, databaseID); err != nil {
			writeReefErr(w, err)
			return
		}
	}
	id, err := newSessionID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "session unavailable")
		return
	}
	s.mu.Lock()
	s.sessions[id] = &session{token: res.Token, user: res.User, expires: s.now().Add(sessionTTL),
		reefName: username, reefPass: password, reefDatabaseID: databaseID,
		dialogueOwner: reefDialogueOwner(databaseID, res.User.ID)}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": res.User, "reefBase": s.cfg.ReefBase})
}

// bootstrapToken 依次从环境变量、显式文件、运行环境数据目录取一次性令牌。
//
// 令牌只在服务端进程内使用，不通过任何接口下发前端。
func (s *Server) bootstrapToken() string {
	if v := strings.TrimSpace(os.Getenv("REEF_BOOTSTRAP_TOKEN")); v != "" {
		return v
	}
	var paths []string
	if p := strings.TrimSpace(os.Getenv("REEF_TOKEN_FILE")); p != "" {
		paths = append(paths, p)
	}
	if s.cfg.DataDir != "" {
		paths = append(paths, filepath.Join(s.cfg.DataDir, "rferp", "初始化令牌.txt"))
	}
	for _, path := range paths {
		if tok := readTokenFile(path); tok != "" {
			return tok
		}
	}
	return ""
}

// readTokenFile 从令牌文件里挑出真正的那一行，忽略标题与说明。
func readTokenFile(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if tokenLine.MatchString(line) {
			return line
		}
	}
	return ""
}

// validateAdminAccount 给出可操作的校验提示，而不是笼统的"格式错误"。
func validateAdminAccount(username, password string) string {
	switch {
	case len(username) < 3 || len(username) > 32:
		return "用户名需 3–32 个字符"
	case strings.ContainsAny(username, " \t"):
		return "用户名不能包含空格"
	case len(password) < 8:
		return "密码至少 8 位"
	case len(password) > 72:
		return "密码最多 72 位"
	}
	return ""
}

// AutoProvision 在首次启动时自动创建演示管理员。
//
// 只在 AutoBootstrap 打开（桌面端）且运行环境确实没有账号时执行；
// 失败不阻塞启动——登录页仍可手动创建，只是多一步。
func (s *Server) AutoProvision(ctx context.Context) error {
	password := os.Getenv("RADAR_BOOTSTRAP_PASSWORD")
	if !s.cfg.AutoBootstrap || password == "" {
		return nil
	}
	const username = "admin"
	if msg := validateAdminAccount(username, password); msg != "" {
		return fmt.Errorf("RADAR_BOOTSTRAP_PASSWORD: %s", msg)
	}
	status, err := s.reef.SetupStatus(ctx)
	if err != nil {
		return err
	}
	if !status.NeedsSetup {
		return nil
	}
	token := s.bootstrapToken()
	if status.TokenRequired && token == "" {
		return fmt.Errorf("找不到初始化令牌，无法创建演示账号")
	}
	if err := s.reef.BootstrapAdmin(ctx, token, username, password, "演示管理员"); err != nil {
		return err
	}
	log.Printf("首启：已创建演示管理员 %s", username)
	return nil
}
