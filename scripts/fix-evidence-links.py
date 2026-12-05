"""把 demo/replay.json 里的证据链接换成真实知乎问答链接。

数据来自 assets/evidence_links.json（知乎官方接口采集，只保留 question 问答）。
每条证据只保留真实问答；某品类采集到多少条就用多少条（不足 30 就截断列表）。

脚本可重复执行：同一数据得到同一结果。

用法：PYTHONUTF8=1 python scripts/fix-evidence-links.py
"""

from __future__ import annotations

import json
from pathlib import Path

from evidence_links import links_for

ROOT = Path(__file__).resolve().parent.parent
TARGET = ROOT / "demo" / "data" / "replay.json"


def apply_links(items: list, links: list[tuple[str, str]]) -> int:
    if not links:
        return 0
    keep = min(len(items), len(links))
    for i in range(keep):
        ev = items[i]
        if not isinstance(ev, dict):
            continue
        title, url = links[i]
        ev["title"] = title
        ev["url"] = url
    del items[keep:]
    return keep


def main() -> None:
    data = json.loads(TARGET.read_text(encoding="utf-8"))
    changed = 0
    missing = []
    for cat in data["categories"]:
        keyword = cat.get("keyword", "")
        links = links_for(keyword)
        if not links:
            missing.append(keyword)
            continue
        for key in ("detail", "detail_after_cost"):
            detail = cat.get(key)
            if isinstance(detail, dict):
                changed += apply_links(detail.get("evidence") or [], links)
        for key in ("after_turn", "done"):
            snap = cat.get(key)
            if isinstance(snap, dict):
                changed += apply_links(snap.get("evidence") or [], links)
    # 与仓库现有格式保持一致：压缩单行（capture_replay.py 产物）。
    tmp = TARGET.with_suffix(".json.tmp")
    tmp.write_text(
        json.dumps(data, ensure_ascii=False, separators=(",", ":")),
        encoding="utf-8",
    )
    tmp.replace(TARGET)
    print(f"已更新 {changed} 条证据链接，品类 {len(data['categories'])} 个")
    if missing:
        print(f"缺链接的品类 {len(missing)} 个：{'、'.join(missing[:10])}")


if __name__ == "__main__":
    main()
