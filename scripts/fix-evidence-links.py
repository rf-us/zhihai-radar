"""把 demo/replay.json 里的合成知乎假链替换成真实可点开的链接。

背景（issue #46）：fixtures 的 url 是 question/1001 这类合成假链，404。
方案：
- 真实品类（便携咖啡机/折叠露营灯/宠物饮水机）：用人工从知乎搜索页采集的
  真实 question/answer 链接（见 REAL_LINKS，来源是 ego 浏览器实测搜索结果）。
- 其余派生品类：用真实知乎搜索页 URL（type=content&q=品类），
  点开是相关内容页；这是 issue 备注允许的折中。

脚本可重复执行：只改 url/title，不动其他字段。

用法：PYTHONUTF8=1 python scripts/fix-evidence-links.py
"""

from __future__ import annotations

import io
import json
from pathlib import Path
from urllib.parse import quote

ROOT = Path(__file__).resolve().parent.parent
TARGET = ROOT / "demo" / "data" / "replay.json"

# 真实链接：2026-12-01 从知乎搜索页采集（ego 实测），标题与 href 对应。
REAL_LINKS: dict[str, list[tuple[str, str]]] = {
    "便携咖啡机": [
        ("想入手第一台便携咖啡机，有没有过来人给点避坑建议？",
         "https://www.zhihu.com/question/2068339891134583203/answer/2068797193234945338"),
        ("便携式的咖啡机真的靠谱吗？",
         "https://www.zhihu.com/question/1921985214990782832/answer/2019142349545026886"),
        ("关于便携式电动咖啡机的原理结构？",
         "https://www.zhihu.com/question/1994714196328325653/answer/1994903719477805838"),
    ],
    "折叠露营灯": [
        ("有什么好看实用的能提升「氛围感」的露营灯推荐？",
         "https://www.zhihu.com/question/482859818/answer/2625826272"),
        ("有什么适合野外露营用的露营灯推荐？",
         "https://www.zhihu.com/question/488691458/answer/2631153070"),
    ],
    "宠物饮水机": [
        ("宠物饮水机是智商税吗？真的有必要买吗？",
         "https://www.zhihu.com/question/2044014497740887793/answer/2052835811100570817"),
        ("智能宠物饮水机值得购买吗？和普通饮水机区别大不大？",
         "https://www.zhihu.com/question/2019734082683183881/answer/2110092968153592176"),
        ("宠物饮水机真的能让宠物多喝水吗？",
         "https://www.zhihu.com/question/2010313782887478821/answer/2067569461226378880"),
    ],
}


# 不同角度的搜索词：让同一品类的每条证据指向不同结果页。
# 必须不少于单个列表的最大长度（当前 30 条），否则 i 会绕回产生重复 URL。
ANGLES = [
    "", " 避坑", " 推荐", " 测评", " 价格", " 选购", " 真实体验", " 好用吗", " 对比", " 怎么选",
    " 值得买吗", " 使用感受", " 优缺点", " 开箱", " 评测", " 排行", " 口碑", " 质量问题", " 售后", " 耗材",
    " 清洗", " 维修", " 品牌", " 国产品牌", " 进口", " 平替", " 学生党", " 上班族", " 家用推荐", " 送礼",
]


def search_url(keyword: str, i: int = 0) -> str:
    angle = ANGLES[i % len(ANGLES)]
    return "https://www.zhihu.com/search?type=content&q=" + quote(keyword + angle)


def fix_evidence(items: list, keyword: str) -> None:
    real = REAL_LINKS.get(keyword)
    for i, ev in enumerate(items):
        if not isinstance(ev, dict):
            continue
        if real and i < len(real):
            title, url = real[i]
        else:
            # 其余条目指向真实知乎搜索页；标题如实写成搜索词，
            # 避免旧合成标题与落地页不符造成「点进去看不到」的错觉。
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
