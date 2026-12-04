"""把 demo/replay.json 里的合成知乎假链替换成真实可点开的链接。

背景（issue #46）：replay 数据里的 url 是 question/1001 这类合成假链，404。
方案：
- 真实品类（便携咖啡机/折叠露营灯/宠物饮水机）：用人工从知乎搜索页采集的
  真实 question/answer 链接（见 REAL_LINKS，来源是 ego 浏览器实测搜索结果）。
- 其余派生品类：用真实知乎搜索页 URL，点开是相关内容页。

脚本可重复执行：只改 url/title，不动其他字段。

用法：PYTHONUTF8=1 python scripts/fix-evidence-links.py
"""

from __future__ import annotations

import json
from pathlib import Path

from evidence_links import ANGLES, REAL_LINKS, search_url

ROOT = Path(__file__).resolve().parent.parent
TARGET = ROOT / "demo" / "data" / "replay.json"


def fix_evidence(items: list, keyword: str) -> None:
    real = REAL_LINKS.get(keyword)
    for i, ev in enumerate(items):
        if not isinstance(ev, dict):
            continue
        if real and i < len(real):
            title, url = real[i]
        else:
            angle = ANGLES[i % len(ANGLES)]
            title = f"{keyword}{angle} · 知乎搜索"
            url = search_url(keyword, i)
        ev["url"] = url
        ev["title"] = title


def main() -> None:
    data = json.loads(TARGET.read_text(encoding="utf-8"))
    changed = 0
    for cat in data["categories"]:
        keyword = cat.get("keyword", "")
        for key in ("detail", "detail_after_cost"):
            detail = cat.get(key)
            if isinstance(detail, dict):
                fix_evidence(detail.get("evidence", []), keyword)
                changed += len(detail.get("evidence", []))
        # 对话快照里的 evidence 也一起换（若存在）
        for key in ("after_turn", "done"):
            snap = cat.get(key)
            if isinstance(snap, dict):
                items = snap.get("evidence") or []
                for i, ev in enumerate(items):
                    if isinstance(ev, dict):
                        ev["url"] = search_url(keyword, i)
                        ev["title"] = f"{keyword}{ANGLES[i % len(ANGLES)]} · 知乎搜索"
                        changed += 1
    # 与仓库现有格式保持一致：压缩单行（capture_replay.py 产物），
    # 避免一次链接替换把整个文件重排成 indent=2 造成几十万行 diff。
    tmp = TARGET.with_suffix(".json.tmp")
    tmp.write_text(
        json.dumps(data, ensure_ascii=False, separators=(",", ":")),
        encoding="utf-8",
    )
    tmp.replace(TARGET)
    print(f"已更新 {changed} 条证据链接，品类 {len(data['categories'])} 个")


if __name__ == "__main__":
    main()
