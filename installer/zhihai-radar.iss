; 知海选品雷达 · Inno Setup 6 安装包
; 目标：评委双击安装、免管理员、卸载时程序与数据分离。
;
; 构建前置：仓库根目录先执行（desktop,production 标签用于 Wails 正式启动）
;   go build -tags "desktop,production" -trimpath ^
;     -ldflags "-H windowsgui -s -w -X main.version=0.1.0" ^
;     -o installer/stage/zhihai-radar.exe ./cmd/desktop
;   -H windowsgui 必须保留：否则双击桌面快捷方式会弹出一个黑色命令行窗口。
;   把 rferp-server.exe 放到 installer/stage/rferp-server.exe（运行环境，只发二进制）
;   把离线快照复制到 installer/stage/fixtures/（三个品类）
; 然后：ISCC installer/zhihai-radar.iss

#define MyAppName "知海选品雷达"
#define MyAppVersion "0.1.0"
#define MyAppPublisher "rf-us"
#define MyAppExeName "zhihai-radar.exe"
#define MyAppDataDir "{localappdata}\zhihai-radar"
#define MyProgramDir "{localappdata}\Programs\zhihai-radar"

[Setup]
AppId={{A1B2C3D4-E5F6-7890-ABCD-EF1234567890}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={#MyProgramDir}
DefaultGroupName={#MyAppName}
; 免管理员：写 LocalAppData，不弹 UAC
PrivilegesRequired=lowest
OutputDir=Output
OutputBaseFilename=Setup-ZhihaiRadar-{#MyAppVersion}
Compression=lzma2
SolidCompression=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
; 卸载程序也放程序目录，避免写 System32
Uninstallable=yes
CreateAppDir=yes
; 安装程序/卸载程序图标（与 Wails 窗口、favicon 同一套，见 build/appicon.png 源）
SetupIconFile="..\build\windows\icon.ico"

[Languages]
Name: "chinese"; MessagesFile: ".\ChineseSimplified.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "快捷方式:"; Flags: unchecked
Name: "removedata"; Description: "卸载时同时删除演示数据与缓存"; GroupDescription: "卸载选项:"; Flags: unchecked

[Files]
; 白名单：只放必要文件，不打包源码 / .pdb / go.mod
Source: "stage\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "stage\rferp-server.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "stage\fixtures\*"; DestDir: "{app}\fixtures"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\THIRD-PARTY-NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
; 字体许可（Noto Sans SC 为 OFL）：随源码发布，安装包只带声明文件
Source: "..\docs\FONT-LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; Tasks: desktopicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "立即运行 {#MyAppName}"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; 程序目录由 Inno 自动清空；用户数据默认保留，只有勾选才删。
Type: filesandordirs; Name: "{#MyAppDataDir}"; Tasks: removedata

[Code]
// 刻意不在安装时创建 {#MyAppDataDir}。
//
// 原因：安装器创建过的目录会被卸载器记在心里，卸载时可能连带清掉——而这里
// 放的是用户的雷达库与运行环境数据，属于"程序删了数据还在"的承诺范围。
// 数据目录由客户端首次启动时自己创建，卸载器就不会碰它。

