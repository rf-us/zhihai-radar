"""证据链接共享定义：真实知乎链接、搜索角度与 URL 生成。

被 fix-evidence-links.py（demo 回放数据）、fix-fixture-links.py（离线快照）
和 make_fixtures.py（快照生成器）共用，避免三处各写一份导致漂移。

真实链接：2026-12-01 从知乎搜索页采集（ego 实测），标题与 href 对应。
"""

from __future__ import annotations

from urllib.parse import quote

# 真实链接：品类 -> [(标题, URL), ...]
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
# 必须不少于单个列表的最大长度（当前 30 条），否则索引会绕回产生重复 URL。
ANGLES = [
    "", " 避坑", " 推荐", " 测评", " 价格", " 选购", " 真实体验", " 好用吗", " 对比", " 怎么选",
    " 值得买吗", " 使用感受", " 优缺点", " 开箱", " 评测", " 排行", " 口碑", " 质量问题", " 售后", " 耗材",
    " 清洗", " 维修", " 品牌", " 国产品牌", " 进口", " 平替", " 学生党", " 上班族", " 家用推荐", " 送礼",
]


def search_url(keyword: str, i: int = 0) -> str:
    return "https://www.zhihu.com/search?type=content&q=" + quote(keyword + ANGLES[i % len(ANGLES)])


def search_query(query: str) -> str:
    """按任意查询词生成知乎搜索页。"""
    return "https://www.zhihu.com/search?type=content&q=" + quote(query)


def bing_url(query: str) -> str:
    """全网搜索用必应结果页：真实可点开，不依赖登录。"""
    return "https://www.bing.com/search?q=" + quote(query)


def is_synthetic(url: str) -> bool:
    """判断是否为历史遗留的合成假链。"""
    if not isinstance(url, str) or not url:
        return True
    if "example.com" in url:
        return True
    # 合成短号 question（真实 question id 都是十几位以上）
    import re
    if re.search(r"/question/\d{1,6}(?:/|$)", url):
        return True
    # 合成热搜 id
    if re.search(r"/hot/\d+", url):
        return True
    return False
