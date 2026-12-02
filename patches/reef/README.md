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
