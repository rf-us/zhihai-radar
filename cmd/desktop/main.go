package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var version = "dev"

func main() {
	app := NewApp(version)

	err := wails.Run(&options.App{
		Title:     "知海选品雷达 " + version,
		Width:     1280,
		Height:    800,
		MinWidth:  1024,
		MinHeight: 700,
		// 窗口里的页面由内嵌服务提供，与 /api 同源。
		// 这样前端只有 internal/webassets 一份产物，桌面壳不再单独拷一份。
		AssetServer: &assetserver.Options{
			Handler: app.Handler(),
		},
		BackgroundColour: options.NewRGB(247, 247, 245),
		Windows: &windows.Options{
			Theme: windows.Light,
			CustomTheme: &windows.ThemeSettings{
				LightModeTitleBar:          windows.RGB(247, 247, 245),
				LightModeTitleBarInactive:  windows.RGB(247, 247, 245),
				LightModeTitleText:         windows.RGB(31, 31, 29),
				LightModeTitleTextInactive: windows.RGB(107, 107, 102),
				LightModeBorder:            windows.RGB(190, 190, 181),
				LightModeBorderInactive:    windows.RGB(214, 214, 208),
			},
		},
		OnStartup: func(ctx context.Context) {
			app.SetContext(ctx)
			app.Startup()
		},
		// 关窗即清理：否则运行环境子进程会留在后台，卸载时还会因为文件占用删不掉。
		OnShutdown: func(context.Context) {
			app.Cleanup()
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "zhihai-radar-desktop",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				// 重复启动只聚焦已有窗口，不起第二个进程/服务（issue #15）。
				ctx := app.Context()
				if ctx != nil {
					runtime.WindowUnminimise(ctx)
					runtime.WindowShow(ctx)
				}
			},
		},
		Bind: []interface{}{app},
	})
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "webview") || strings.Contains(msg, "edge") {
			log.Printf("本程序需要 Microsoft Edge WebView2 运行时。请先安装：https://developer.microsoft.com/microsoft-edge/webview2/（原始错误：%v）", err)
		} else {
			log.Printf("desktop: %v", err)
		}
		os.Exit(1)
	}
}
