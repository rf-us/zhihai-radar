"""证据链接共享定义：真实问答链接、搜索角度与 URL 判断。

被 fix-evidence-links.py（demo 回放数据）、fix-fixture-links.py（离线快照）
和 make_fixtures.py（快照生成器）共用。

链接数据库：assets/evidence_links.json（scripts/collect_zhihu_links.py 通过
知乎官方接口采集，只保留 zhihu.com/question 问答）。REAL_LINKS 是首批人工
实测的三品类链接，作为兜底并优先排在列表前面。
"""

from __future__ import annotations

import json
import re
from pathlib import Path
from urllib.parse import quote

ROOT = Path(__file__).resolve().parent.parent
LINKS_DB = ROOT / "assets" / "evidence_links.json"

# 首批实测链接（2026-12-01，ego 从知乎搜索页采集），作为兜底。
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

# 不同角度的搜索词（仅历史脚本兜底用；当前数据已全部改为真实问答链接）。
ANGLES = [
    "", " 避坑", " 推荐", " 测评", " 价格", " 选购", " 真实体验", " 好用吗", " 对比", " 怎么选",
    " 值得买吗", " 使用感受", " 优缺点", " 开箱", " 评测", " 排行", " 口碑", " 质量问题", " 售后", " 耗材",
    " 清洗", " 维修", " 品牌", " 国产品牌", " 进口", " 平替", " 学生党", " 上班族", " 家用推荐", " 送礼",
]

_QA_RE = re.compile(r"^https://(?:www\.)?zhihu\.com/question/\d{6,}(?:/answer/\d+)?$")


def is_qa_url(url: str) -> bool:
    return bool(_QA_RE.match(url or ""))


def search_url(keyword: str, i: int = 0) -> str:
    return "https://www.zhihu.com/search?type=content&q=" + quote(keyword + ANGLES[i % len(ANGLES)])


def _load_db() -> dict[str, list[dict]]:
    if not LINKS_DB.exists():
        return {}
    data = json.loads(LINKS_DB.read_text(encoding="utf-8"))
    return data.get("categories") or {}


_DB = _load_db()


def links_for(keyword: str) -> list[tuple[str, str]]:
    """返回该品类的真实问答链接 (标题, URL)，实测链接优先且去重。"""
    out: list[tuple[str, str]] = []
    seen = set()
    for title, url in REAL_LINKS.get(keyword, []):
        if url not in seen:
            seen.add(url)
            out.append((title, url))
    for item in _DB.get(keyword, []):
        url = item.get("url") or ""
        if not is_qa_url(url) or url in seen:
            continue
        seen.add(url)
        out.append((item.get("title") or "知乎问答", url))
    return out


def is_synthetic(url: str) -> bool:
    """判断是否为历史遗留的合成假链。"""
    if not isinstance(url, str) or not url:
        return True
    if "example.com" in url:
        return True
    if re.search(r"/question/\d{1,6}(?:/|$)", url):
        return True
    if re.search(r"/hot/\d+", url):
        return True
    return False
