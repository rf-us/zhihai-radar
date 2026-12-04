"""把 fixtures/*.json 离线快照里的合成假链替换成可点开的真实链接。

背景：桌面端 fixture 模式直接读这些快照。旧链接是 question/8701、example.com、
zhihu.com/hot/2801 这类合成地址，点开 404/不存在（本地示例快照“评论点不开”）。

方案（与 demo 回放数据一致）：
- zhihu 条目：首发三品类用实测采集的 question/answer 链接；其余保持原题面，
  链接指向真实知乎搜索页（按条目序号取不同角度）。
- global 条目：标题不变，链接指向必应搜索结果页。
- hot 条目：标题不变，链接指向该话题的知乎搜索页。
- answer 里的 pain_points.evidence_url 同步映射到新的 zhihu 链接，保持自洽。

脚本可重复执行（同一输入得到同一输出）。

用法：PYTHONUTF8=1 python scripts/fix-fixture-links.py
"""

from __future__ import annotations

import json
from pathlib import Path

from evidence_links import REAL_LINKS, bing_url, search_query, search_url

ROOT = Path(__file__).resolve().parent.parent
FIXTURES = ROOT / "fixtures"


def fix_one(path: Path) -> int:
    data = json.loads(path.read_text(encoding="utf-8"))
    kw = data.get("keyword") or path.stem
    changed = 0

    zhihu = data.get("zhihu") or []
    old_zhihu_urls = [item.get("url") for item in zhihu if isinstance(item, dict)]
    real = REAL_LINKS.get(kw)
    for i, item in enumerate(zhihu):
        if not isinstance(item, dict):
            continue
        if real and i < len(real):
            item["title"], item["url"] = real[i]
        else:
            item["url"] = search_url(kw, i)
        changed += 1

    for i, item in enumerate(data.get("global") or []):
        if isinstance(item, dict):
            item["url"] = bing_url(item.get("title") or f"{kw} review")
            changed += 1

    for item in data.get("hot") or []:
        if isinstance(item, dict):
            item["url"] = search_query(item.get("title") or kw)
            changed += 1

    # answer 是 JSON 字符串：把 evidence_url 从旧 zhihu 链接映射到新链接。
    answer_raw = data.get("answer")
    if isinstance(answer_raw, str) and answer_raw.strip():
        answer = json.loads(answer_raw)
        points = answer.get("pain_points") or []
        new_zhihu_urls = [item.get("url") for item in zhihu if isinstance(item, dict)]
        url_map = {}
        for old, new in zip(old_zhihu_urls, new_zhihu_urls):
            if isinstance(old, str):
                url_map[old] = new
        for i, pp in enumerate(points):
            if not isinstance(pp, dict):
                continue
            old = pp.get("evidence_url")
            if old in url_map:
                pp["evidence_url"] = url_map[old]
            elif new_zhihu_urls:
                pp["evidence_url"] = new_zhihu_urls[i % len(new_zhihu_urls)]
            changed += 1
        data["answer"] = json.dumps(answer, ensure_ascii=False)

    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return changed


def main() -> None:
    files = sorted(FIXTURES.glob("*.json"))
    total = 0
    for path in files:
        total += fix_one(path)
    print(f"已更新 {total} 条链接，fixtures {len(files)} 个")


if __name__ == "__main__":
    main()
