package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr        string
	DataDir     string
	ReefBase    string
	ZhihuSecret string
	Source      string // zhihu | fixture

	// ReefDeviceID 是 RFERP 2.x 局域网版要求的设备指纹。
	// 未导入授权时，只有"主机"指纹能登录；与服务端同机部署时填 hosts 表里的那条。
	ReefDeviceID string

	// 托管模式：REEF_MANAGED=1 时由 radar 拉起并监管运行环境子进程，
	// 自动解析主机指纹、按 REEF_PORT 顺延端口。外部模式（默认）保持原行为。
	ReefManaged bool
	ReefBin     string
	ReefPort    int

	// ReadOnly 为 true 时禁止采纳写回（公网 Demo 默认只读，防被扫写脏 RFERP）。
	ReadOnly bool

	// AutoBootstrap 为 true 时，首次启动若运行环境还没账号，
	// 自动创建预置演示管理员（桌面端默认开，服务端部署默认关）。
	AutoBootstrap bool

	// FixtureDirPath 显式指定离线快照目录。留空时读 RADAR_FIXTURE_DIR，
	// 再退到 ./fixtures。桌面端必须显式给绝对路径：快捷方式启动时
	// 工作目录不是程序目录，相对路径会指向别处，表现为"四路数据源全空"。
	FixtureDirPath string

	// 知乎 OAuth（可选）：三者都配齐才启用，入口由 /api/auth/config 告知前端。
	ZhihuOAuthAppID       string
	ZhihuOAuthAppKey      string
	ZhihuOAuthRedirectURI string

	// OAuth 体验用的共享 ERP 账号。OAuth 会话用这对凭证登录 RFERP，
	// 从而拥有真实的 reef token，可以采纳写回。
	// 必须是管理员账号（演示版权限由随包 RFERP 的 editionCode 限制）。
	ReefDemoUser string
	ReefDemoPass string

	// 打开 ERP 网页时自动登录用的账号。留空时复用 ReefDemoUser/Pass。
	// 建议单独建一个 viewer 账号：雷达用管理员账号采纳，浏览器只读查看，
	// 两边不抢同一个 RFERP 会话。
	ReefUIUser string
	ReefUIPass string

	// ERPPublicBase 是公网 ERP UI 的 origin（例如 https://erp.example.com/）。
	// 留空时 open-ui 只返回本机代理地址，适合桌面/同机演示。
	ERPPublicBase string

	// ERPTicketSecret 用于签发公网 ERP UI 的一次性访问票据。
	// 留空时进程启动随机生成（单实例足够）；多实例部署必须显式配置。
	ERPTicketSecret string
}

// OAuthEnabled 表示钩子齐全，可以展示知乎登录入口。
func (c Config) OAuthEnabled() bool {
	return strings.TrimSpace(c.ZhihuOAuthAppID) != "" &&
		strings.TrimSpace(c.ZhihuOAuthAppKey) != "" &&
		strings.TrimSpace(c.ZhihuOAuthRedirectURI) != ""
}

// OAuthDemoReady 表示知乎登录后能拿到 ERP 会话。
// 没有共享演示账号时入口保持隐藏：否则用户能登录却走不到采纳，体验更差。
func (c Config) OAuthDemoReady() bool {
	return c.OAuthEnabled() &&
		strings.TrimSpace(c.ReefDemoUser) != "" &&
		strings.TrimSpace(c.ReefDemoPass) != ""
}

// ERPUIUser / ERPUIPass 返回浏览器自动登录账号；未单独配置时复用演示账号。
func (c Config) ERPUIUser() string {
	if strings.TrimSpace(c.ReefUIUser) != "" {
		return strings.TrimSpace(c.ReefUIUser)
	}
	return strings.TrimSpace(c.ReefDemoUser)
}

func (c Config) ERPUIPass() string {
	if strings.TrimSpace(c.ReefUIUser) != "" {
		return c.ReefUIPass
	}
	return c.ReefDemoPass
}

func Load() Config {
	return Config{
		Addr:        env("RADAR_ADDR", ":8090"),
		DataDir:     env("RADAR_DATA_DIR", "./data"),
		ReefBase:    env("REEF_BASE", "http://127.0.0.1:8080"),
		ZhihuSecret: os.Getenv("ZHIHU_ACCESS_SECRET"),
		Source:      env("RADAR_SOURCE", "zhihu"),

		ReefDeviceID: os.Getenv("REEF_DEVICE_ID"),

		ReefManaged: strings.EqualFold(strings.TrimSpace(os.Getenv("REEF_MANAGED")), "1"),
		ReefBin:     strings.TrimSpace(os.Getenv("REEF_BIN")),
		ReefPort:    envInt("REEF_PORT", 8080),

		ReadOnly: strings.EqualFold(strings.TrimSpace(os.Getenv("RADAR_READONLY")), "1"),

		// 服务端默认不自动建号；公网 Demo 需要显式打开。
		AutoBootstrap: strings.EqualFold(strings.TrimSpace(os.Getenv("RADAR_AUTO_BOOTSTRAP")), "1"),

		ZhihuOAuthAppID:       os.Getenv("ZHIHU_OAUTH_APP_ID"),
		ZhihuOAuthAppKey:      os.Getenv("ZHIHU_OAUTH_APP_KEY"),
		ZhihuOAuthRedirectURI: os.Getenv("ZHIHU_OAUTH_REDIRECT_URI"),

		ReefDemoUser: os.Getenv("REEF_DEMO_USER"),
		ReefDemoPass: os.Getenv("REEF_DEMO_PASS"),
		ReefUIUser:   os.Getenv("REEF_UI_USER"),
		ReefUIPass:   os.Getenv("REEF_UI_PASS"),

		ERPPublicBase:   strings.TrimSpace(os.Getenv("RADAR_ERP_PUBLIC_BASE")),
		ERPTicketSecret: os.Getenv("RADAR_ERP_TICKET_SECRET"),
	}
}

func (c Config) Validate() error {
	if !strings.HasPrefix(c.ReefBase, "http://") && !strings.HasPrefix(c.ReefBase, "https://") {
		return errors.New("REEF_BASE 必须以 http:// 或 https:// 开头")
	}
	switch c.Source {
	case "zhihu", "fixture":
	default:
		return errors.New("RADAR_SOURCE 只能是 zhihu 或 fixture")
	}
	if c.Addr == "" {
		return errors.New("RADAR_ADDR 不能为空")
	}
	if c.ReefManaged && c.ReefBin == "" {
		return errors.New("托管模式需要 REEF_BIN 指定运行环境可执行文件")
	}
	if (strings.TrimSpace(c.ReefDemoUser) == "") != (strings.TrimSpace(c.ReefDemoPass) == "") {
		return errors.New("REEF_DEMO_USER 与 REEF_DEMO_PASS 必须同时配置")
	}
	if (strings.TrimSpace(c.ReefUIUser) == "") != (strings.TrimSpace(c.ReefUIPass) == "") {
		return errors.New("REEF_UI_USER 与 REEF_UI_PASS 必须同时配置")
	}
	if base := strings.TrimSpace(c.ERPPublicBase); base != "" {
		if !strings.HasPrefix(base, "https://") {
			return errors.New("RADAR_ERP_PUBLIC_BASE 必须是 https:// 地址")
		}
	}
	return nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || n > 65535 {
		return fallback
	}
	return n
}

// FixtureDir 是离线快照目录（RADAR_SOURCE=fixture 时读取）。
func (c Config) FixtureDir() string {
	if c.FixtureDirPath != "" {
		return c.FixtureDirPath
	}
	return env("RADAR_FIXTURE_DIR", "./fixtures")
}

// ZhihuBase 允许指向本地假服务（测试/联调）；留空用官方域名。
func (c Config) ZhihuBase() string { return os.Getenv("ZHIHU_BASE") }
