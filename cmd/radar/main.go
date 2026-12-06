package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rf-us/zhihai-radar/internal/config"
	"github.com/rf-us/zhihai-radar/internal/httpapi"
	"github.com/rf-us/zhihai-radar/internal/reefhost"
	"github.com/rf-us/zhihai-radar/internal/store"
)

var version = "dev"

func main() {
	cfg := config.Load()
	addr := flag.String("addr", cfg.Addr, "HTTP listen address")
	flag.Parse()

	if err := cfg.Validate(); err != nil {
		log.Fatalf("配置有误：%v", err)
	}

	// 公网 ERP UI 的票据密钥：本机演示不需要；配置了公网域名时必须有。
	var ticketSecret []byte
	if cfg.ERPPublicBase != "" {
		if s := strings.TrimSpace(cfg.ERPTicketSecret); s != "" {
			ticketSecret = []byte(s)
		} else {
			ticketSecret = reefhost.NewRandomSecret()
			log.Printf("未配置 RADAR_ERP_TICKET_SECRET，已生成进程内随机票据密钥（多实例部署请显式配置）")
		}
	}

	// 托管模式：拉起运行环境、抓主机指纹、探活，再用实际地址与指纹覆盖配置。
	// 必须在 httpapi.New 之前完成，否则 reef.Client 会拿着旧 base/空指纹构造。
	var managed *reefhost.Managed
	if cfg.ReefManaged {
		// 数据目录必须显式给：否则运行环境会去读这台机器上既有的
		// %AppData%\RFERP 配置，连到别人的库，登录与数据都对不上。
		m, err := reefhost.Start(reefhost.Options{
			Bin:          cfg.ReefBin,
			Port:         cfg.ReefPort,
			DataDir:      filepath.Join(cfg.DataDir, "rferp"),
			UIUser:       cfg.ERPUIUser(),
			UIPass:       cfg.ERPUIPass(),
			TicketSecret: ticketSecret,
		})
		if err != nil {
			log.Fatalf("托管运行环境失败：%v", err)
		}
		managed = m
		// 手工指定的 REEF_DEVICE_ID 优先级更高：覆盖自动抓到的指纹，
		// 供"指纹抓取失败但人工知道"的现场救急。
		if cfg.ReefDeviceID == "" {
			cfg.ReefDeviceID = m.DeviceID()
		}
		cfg.ReefBase = m.Base()
		defer func() {
			if err := managed.Close(); err != nil {
				log.Printf("关闭运行环境失败：%v", err)
			}
		}()
	}

	st, err := store.Open(filepath.Join(cfg.DataDir, "radar.db"))
	if err != nil {
		log.Fatalf("打开数据库失败：%v", err)
	}
	defer st.Close()

	migrateCtx, cancelMigrate := context.WithTimeout(context.Background(), 20*time.Second)
	if err := st.Migrate(migrateCtx); err != nil {
		cancelMigrate()
		log.Fatalf("数据库迁移失败：%v", err)
	}
	cancelMigrate()

	opts := []func(*httpapi.Server){}
	if managed != nil {
		opts = append(opts, httpapi.WithReefStatus(func() map[string]any {
			st := managed.GetStatus()
			out := map[string]any{
				"managed":  st.Managed,
				"state":    st.State,
				"port":     st.Port,
				"deviceId": st.DeviceID, // 仅前 8 位
				"exitCode": st.ExitCode,
			}
			// 浏览器代理地址：前端「打开 ERP 界面」优先用它（代理注入主机指纹，
			// 浏览器才能登录进完整 RFERP web UI）。
			if st.UIPort > 0 {
				out["uiBase"] = fmt.Sprintf("http://127.0.0.1:%d/", st.UIPort)
			}
			return out
		}))
	}
	// 公网 ERP 域名依赖托管模式的 UI 代理；外部模式下没有代理，留空退回 REEF_BASE。
	if managed != nil && cfg.ERPPublicBase != "" {
		opts = append(opts, httpapi.WithERPAccess(cfg.ERPPublicBase, ticketSecret))
	} else if cfg.ERPPublicBase != "" {
		log.Printf("RADAR_ERP_PUBLIC_BASE 需要 REEF_MANAGED=1 的浏览器代理，当前已忽略")
	}
	apiServer := httpapi.NewWithOptions(cfg, st, opts...)
	// 首启建号在对外服务之前完成（仅 RADAR_AUTO_BOOTSTRAP=1 时生效）。
	if cfg.AutoBootstrap {
		provisionCtx, cancelProvision := context.WithTimeout(context.Background(), 20*time.Second)
		if err := apiServer.AutoProvision(provisionCtx); err != nil {
			log.Printf("首启自动创建演示账号失败（可在登录页手动创建）：%v", err)
		}
		cancelProvision()
	}
	handler := apiServer.Handler()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("zhihai-radar %s listening on %s (reef=%s, data=%s)",
			version, *addr, cfg.ReefBase, cfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出：%v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("关闭时出错：%v", err)
	}
	log.Println("bye")
}
