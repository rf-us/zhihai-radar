# reef 上游补丁

radar 捆绑的 rferp-server.exe 在纯净 reef 源码上叠加的本地补丁。
合并捆绑包前重新应用：`cd reef && git apply patches/reef/0001-*.patch`，
再按 demo/README.md 构建 rferp-server.exe。

## 0001-server-mount-embedded-web-ui.patch

给 LAN server（cmd/server）挂载内嵌 web UI（`api.WithStaticFS`）。

- 背景：web UI 此前只由桌面客户端内嵌，server 根路径只回 JSON 提示；
  评委从 radar「打开 ERP 界面」进浏览器看到一片空白（BOM 等界面打不开）。
- 浏览器登录依赖 radar 侧的本地代理（internal/reefhost/proxy.go）注入
  主机设备指纹——未导入授权的 server 只放行主机指纹，浏览器自己没有设备头。
- 该改动应上游到 rf-us/reef（对桌面客户端形态无影响：desktop-wails 本来
  就挂同一份 dist）。

## 0002-radar-demo-edition.patch

新增「选品演示版」（构建代号 `radar`，业务模式 `radar`）：只开放目录域
（产品/零件/BOM）与只读概览，销售/采购/财务/生产/委外/设备/系统等模块的
入口与接口一并上锁（issue #45「用不到的功能上锁，直接关闭接口」）。

- 前端不需要改：导航由 /api/me/permissions 的 modules 驱动，后端返回
  none 的模块自动隐藏
- 构建：`go build -ldflags "-X main.editionCode=radar" ./cmd/server`
- 被锁接口返回 403 `business_mode_disabled`（与其他版本模式同一契约）

## 0003-demo-login-prefill.patch

构建期演示凭据预填：`VITE_DEMO_LOGIN="admin:zhihai2026"` 时登录页
（桌面客户端与浏览器版同一个 dist）自动填好账号密码，评委只需点「登录」。
生产构建不设该变量，行为与上游一致。

构建：
```
cd web && VITE_DEMO_LOGIN="admin:zhihai2026" npm run build
cp -r web/dist internal/webassets/dist
```
