"""生成 Windows 体验 ZIP：知海选品雷达、RFERP 运行环境和离线快照。

用法（Git Bash，仓库根目录）：
    PYTHONUTF8=1 python scripts/make-release-bundle.py

前置：
  - cd web && npm run build
  - go build -tags "desktop,production" -trimpath -ldflags "-H windowsgui -s -w" -o bin/zhihai-radar.exe ./cmd/desktop
  - 把 RFERP 运行环境二进制放到 bin/rferp-server.exe（只发二进制，不发源码）
  - 离线快照从 fixtures/*.json 自动带上

产物：release/zhihai-radar-bundle-v<版本>.zip
脚本不上传、不创建 Release —— 发版由人确认后再做。
"""

from __future__ import annotations

import re
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
VERSION = "0.1.0"
OUT_DIR = ROOT / "release"

RADAR_EXE = ROOT / "bin" / "zhihai-radar.exe"
REEF_EXE = ROOT / "bin" / "rferp-server.exe"
FIXTURE_DIR = ROOT / "fixtures"


def read_version() -> str:
    txt = (ROOT / "wails.json").read_text(encoding="utf-8")
    m = re.search(r'"productVersion"\s*:\s*"([^"]+)"', txt)
    return m.group(1) if m else VERSION


def main() -> None:
    version = read_version()
    target = OUT_DIR / f"zhihai-radar-bundle-v{version}.zip"

    required = [RADAR_EXE, REEF_EXE]
    missing = [str(path.relative_to(ROOT)) for path in required if not path.is_file()]
    if missing:
        raise SystemExit("缺少打包文件：\n  " + "\n  ".join(missing) +
                         "\n先按脚本顶部说明构建 / 放置二进制。")

    fixtures = sorted(path for path in FIXTURE_DIR.glob("*.json") if path.is_file())
    if not fixtures:
        raise SystemExit("缺少离线快照 fixtures/*.json，请从完整源码目录打包。")

    OUT_DIR.mkdir(exist_ok=True)
    with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as bundle:
        for path in required:
            bundle.write(path, path.name)
        bundle.writestr("README.txt",
                        "知海选品雷达 · Windows 体验包\n"
                        "\n"
                        "zhihai-radar.exe　知海选品雷达桌面客户端\n"
                        "rferp-server.exe　由客户端启动的本地 RFERP 运行环境\n"
                        "fixtures/　　　　离线分析所用的品类快照\n"
                        "\n"
                        "完整解压 ZIP，保留两个程序与 fixtures 文件夹的相对位置。\n"
                        "双击 zhihai-radar.exe，使用首次启动预填的本地演示账号登录。\n"
                        "选一个示例品类即可离线分析，无需知乎账号或 Access Secret。\n"
                        "\n"
                        "知海选品雷达基于 RFERP 的能力构建，两者由同一团队开发。\n"
                        "RFERP 官网：https://www.rferp.cn/\n"
                        "浏览器录制回放：https://rf-us.github.io/zhihai-radar/demo/\n")
        for path in fixtures:
            bundle.write(path, f"fixtures/{path.name}")
    print(f"已生成 {target.relative_to(ROOT)} ({target.stat().st_size // 1024} KB)")


if __name__ == "__main__":
    main()
