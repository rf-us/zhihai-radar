# Radar 随包 Reef

Radar 安装包和体验 ZIP 使用 `bin/rferp-server.exe`。将这些补丁应用到隔离的 Reef 源码副本，构建 Windows 服务端，并将产物交给 Radar 打包脚本。发布时记录 Reef 源码提交、补丁版本和二进制 SHA-256。

## 0001-server-mount-embedded-web-ui.patch

给 Reef LAN 服务端 `cmd/server` 挂载 React Web UI。先在 Reef 的 `web/` 中安装锁定依赖并构建前端，将 `web/dist` 的内容放进 `internal/webassets/dist`，再构建服务端。

Radar 通过本地浏览器代理打开同一托管服务端。代理注入主机设备指纹，浏览器通过正常登录流程访问隔离库。桌面客户端需要单独验证 LAN 客户端模式与主机绑定后才可作为交付入口。

## 0002-radar-demo-edition.patch

补丁新增选品演示版，构建命令为 `go build -ldflags "-X main.editionCode=radar" ./cmd/server`。该版本开放产品、零件、BOM 和概览，受模式限制的接口应返回 `403 business_mode_disabled`。随包前用隔离库核对权限和采纳写回。

选品演示版在权限点层禁用库存写操作，涵盖零件入库、总量盘点、入库批次盘点和成品批次盘点。目录写入与库存查询仍按角色权限执行。

演示账户通过隔离库的首次初始化流程创建。构建前端时保持登录表单的上游默认行为，账号密码由体验者在登录页输入。
