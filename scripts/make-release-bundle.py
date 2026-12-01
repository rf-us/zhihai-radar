"""打一个可直接挂 GitHub Release 的捆绑包：知海雷达 + RFERP（限定功能）+ 演示数据。

用法（Git Bash，仓库根目录）：
    PYTHONUTF8=1 python scripts/make-release-bundle.py

前置：
  - cd web && npm run build
  - go build -tags "desktop,production" -trimpath -ldflags "-H windowsgui -s -w" -o bin/zhihai-radar.exe ./cmd/desktop
  - 把 RFERP 运行环境二进制放到 bin/rferp-server.exe（只发二进制，不发源码）
  - 演示快照从 demo/data 自动带上

产物：release/zhihai-radar-bundle-<版本>.zip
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


def read_version() -> str:
    txt = (ROOT / "wails.json").read_text(encoding="utf-8")
    m = re.search(r'"productVersion"\s*:\s*"([^"]+)"', txt)
    return m.group(1) if m else VERSION


def main() -> None:
    version = read_version()
    OUT_DIR.mkdir(exist_ok=True)
    target = OUT_DIR / f"zhihai-radar-bundle-v{version}.zip"

    required = [RADAR_EXE, REEF_EXE]
    missing = [str(p.relative_to(ROOT)) for p in required if not p.exists()]
    if missing:
        raise SystemExit("缺少打包文件：\n  " + "\n  ".join(missing) +
                         "\n先按脚本顶部说明构建 / 放置二进制。")

    with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
        z.write(RADAR_EXE, "zhihai-radar.exe")
        z.write(REEF_EXE, "rferp-server.exe")
        z.writestr("README.txt",
                   "知海选品雷达 + RFERP 演示捆绑包\n"
                   "1. 解压到任意目录\n"
                   "2. 双击 zhihai-radar.exe 启动\n"
                   "3. 需要网络时可连知乎开放平台；离线时用内置快照演示\n"
                   "本产品基于 RFERP 的能力构建，出自同一团队：https://www.rferp.cn/\n"
                   "网页体验版：https://rf-us.github.io/zhihai-radar/demo/\n")
        for p in sorted((ROOT / "demo" / "data").glob("*.json")):
            z.write(p, "data/" + p.name)
        for p in sorted((ROOT / "demo" / "data").glob("*.pdf")):
            z.write(p, "data/" + p.name)
    print(f"已生成 {target.relative_to(ROOT)} ({target.stat().st_size // 1024} KB)")


if __name__ == "__main__":
    main()
