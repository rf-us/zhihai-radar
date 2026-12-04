"""把 fixtures/*.json 离线快照里的链接换成真实知乎问答链接。

数据来自 assets/evidence_links.json（知乎官方接口采集）。快照里的 zhihu/global/hot
三组都改指向真实问答；分组结构保留，条目数按采集到的链接数调整，避免重复。

脚本可重复执行。

用法：PYTHONUTF8=1 python scripts/fix-fixture-links.py
"""

from __future__ import annotations

import json
from pathlib import Path

from evidence_links import links_for

ROOT = Path(__file__).resolve().parent.parent
FIXTURES = ROOT / "fixtures"


def fill(items: list, links: list[tuple[str, str]]) -> int:
    """把 links 依次填进 items；多余的 items 删除，多余的 links 由调用方切分。"""
    keep = min(len(items), len(links))
    for i in range(keep):
        item = items[i]
        if not isinstance(item, dict):
            continue
        title, url = links[i]
        item["title"] = title
        item["url"] = url
    del items[keep:]
    return keep


def fix_one(path: Path) -> tuple[int, bool]:
    data = json.loads(path.read_text(encoding="utf-8"))
    kw = data.get("keyword") or path.stem
    links = links_for(kw)
    if not links:
        return 0, False

    changed = 0
    pos = 0

    zhihu = data.get("zhihu") or []
    n = fill(zhihu, links[pos:])
    pos += n
    changed += n

    for key in ("global", "hot"):
        items = data.get(key) or []
        n = fill(items, links[pos:])
        pos += n
        data[key] = items
        changed += n

    # answer 是 JSON 字符串：pain_points.evidence_url 必须落在本快照 zhihu 列表里。
    zhihu_urls = [item.get("url") for item in zhihu if isinstance(item, dict)]
    answer_raw = data.get("answer")
    if isinstance(answer_raw, str) and answer_raw.strip():
        answer = json.loads(answer_raw)
        for i, pp in enumerate(answer.get("pain_points") or []):
            if not isinstance(pp, dict):
                continue
            if zhihu_urls:
                pp["evidence_url"] = zhihu_urls[i % len(zhihu_urls)]
                changed += 1
        data["answer"] = json.dumps(answer, ensure_ascii=False)

    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return changed, True


def main() -> None:
    files = sorted(FIXTURES.glob("*.json"))
    total = 0
    skipped = []
    for path in files:
        changed, ok = fix_one(path)
        total += changed
        if not ok:
            skipped.append(path.stem)
    print(f"已更新 {total} 条链接，fixtures {len(files)} 个")
    if skipped:
        print(f"缺链接、未改动的快照 {len(skipped)} 个：{'、'.join(skipped[:10])}")


if __name__ == "__main__":
    main()
