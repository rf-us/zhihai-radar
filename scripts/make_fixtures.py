#!/usr/bin/env python3
"""由 assets/catalog.json 生成 fixtures/<keyword>.json 离线快照。

三个首发品类（便携咖啡机/折叠露营灯/宠物饮水机）保留仓库里的真实录制快照，
其余目录品类各生成一份结构一致、内容按品类定制的示例快照。

生成是确定性的：同一目录跑两次结果一致（种子 = 品类关键词哈希），
便于评审 diff 稳定。结果入库，CI 与评委环境都不需要再跑本脚本。

用法（仓库根目录）：
    PYTHONUTF8=1 python scripts/make_fixtures.py
"""
from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path

# 与 fix-fixture-links.py 共用同一套链接生成规则，避免重新生成时又写回合成假链。
sys.path.insert(0, str(Path(__file__).resolve().parent))
from evidence_links import links_for  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
CATALOG = ROOT / "assets/catalog.json"
FIXTURES = ROOT / "fixtures"

# 真实录制快照：不覆盖。
REAL = {"便携咖啡机", "折叠露营灯", "宠物饮水机"}

ZH_Q = [
    "{kw}值得买吗？",
    "有哪些买了不后悔的{cat}？",
    "{kw}怎么选不踩坑？",
    "为什么{kw}突然火了？",
    "新手入手{kw}有什么建议？",
    "{kw}百元档和高端档差距大吗？",
]
ZH_POS = [
    "{kw}用了半年，{good}。日常完全够用。",
    "优点是{good}，但{pain}确实要注意。",
    "对比了三款，最后留了{kw}——{good}。{pain}这点被吐槽最多。",
    "值不值看需求，{good}是真的，{pain}也是真的。",
    "最近{kw}讨论度很高，{good}；不过评论区都在说{pain}。",
    "第二台了，{good}没让我失望，唯独{pain}希望下一代改掉。",
]
ZH_PROS = [
    "做工和用料对得起价格",
    "细节设计比同价位用心",
    "包装完整，到货体验好",
    "上手简单，老人也会用",
    "售后响应快，换新不扯皮",
]
GL_EN = [
    ("Best {en} 2026", "Top pick under ${price} — hands-on review and long-term notes."),
    ("{en} comparison", "Five models compared on build quality, price and reliability."),
    ("Is a {en} worth it?", "What buyers praise and complain about after 6 months."),
    ("{en} buying guide", "Specs that matter, red flags to avoid, price bands explained."),
]
HOT_ZH = [
    "{kw}成热销新宠",
    "{kw}销量翻倍，{cat}赛道升温",
    "年轻人为什么都在买{kw}",
]

MARKETS = {"na": "北美", "eu": "欧洲", "jp": "日本", "sea": "东南亚"}
SUPPLY_TEXT = {
    "own": "自有工厂",
    "oem": "长期代工",
    "none": "还没有固定供应商",
}
CONCERN_TEXT = {
    "competition": "竞争太卷",
    "certification": "认证门槛",
    "logistics": "物流成本",
    "aftersales": "售后与退换",
}

# 品类 → 英文名（global 检索用）
EN = {
    "家居小家电": "home appliance", "户外装备": "outdoor gear", "宠物用品": "pet supply",
    "个护健康": "personal care device", "消费电子": "gadget", "厨房电器": "kitchen appliance",
    "家居纺织": "home textile", "母婴用品": "baby product", "手机配件": "phone accessory",
    "运动健身": "fitness gear", "旅行用品": "travel gear", "家居收纳": "storage organizer",
    "家居香氛": "home fragrance", "厨房用具": "kitchenware", "玩具": "toy",
    "家居照明": "lighting", "园艺": "garden tool", "办公家具": "office furniture",
    "服饰配件": "apparel accessory", "箱包": "bag", "家居装饰": "home decor",
    "美妆个护": "beauty tool", "食品": "food", "车品": "car accessory",
}


def h(text: str) -> int:
    return int(hashlib.sha256(text.encode("utf-8")).hexdigest(), 16)


def pick(seq, seed, n):
    """按种子从序列里确定性挑选 n 个不重复元素。"""
    order = sorted(range(len(seq)), key=lambda i: h(f"{seed}:{i}"))
    return [seq[i] for i in order[:n]]


def main() -> int:
    catalog = json.loads(CATALOG.read_text(encoding="utf-8"))
    FIXTURES.mkdir(exist_ok=True)
    made, skipped = [], []
    for p in catalog["products"]:
        kw, cat = p["keyword"], p["category"]
        if kw in REAL or (FIXTURES / f"{kw}.json").exists():
            skipped.append(kw)
            continue
        seed = h(kw)
        pains = p["pain_points"]
        pros = pick(ZH_PROS, seed, 2)
        good = pros[0]

        links = links_for(kw)
        if not links:
            raise SystemExit(f"缺少 {kw} 的真实问答链接，请先跑 scripts/collect_zhihu_links.py")

        n_posts = 4 if seed % 3 else 3
        zhihu = []
        pos = 0
        for i in range(min(n_posts, len(links))):
            title, url = links[pos]
            pos += 1
            body = ZH_POS[(seed + i) % len(ZH_POS)]
            snippet = body.format(kw=kw, cat=cat, good=good, pain=pains[i % len(pains)])
            zhihu.append({
                "title": title,
                "snippet": snippet,
                # 链接来自知乎官方接口采集的真实问答。
                "url": url,
                "votes": 120 + (seed >> (i * 3)) % 480,
                "comments": 25 + (seed >> (i * 2)) % 130,
                "authority": 2 + (seed >> i) % 2,
                "published_at": f"2026-{9 + i // 2:02d}-{(seed % 20) + 3 + i:02d}T00:00:00Z",
            })

        en = EN.get(cat, "product")
        global_posts = []
        for i, (t, s) in enumerate(pick(GL_EN, seed + 2, 3)):
            if pos >= len(links):
                break
            title, url = links[pos]
            pos += 1
            global_posts.append({
                "title": title,
                "snippet": s.format(price=p["price_usd"]),
                "url": url,
                "votes": 0, "comments": 0, "authority": 1,
                "published_at": f"2026-11-{(seed % 18) + 2 + i:02d}T00:00:00Z",
            })

        hot = []
        if pos < len(links):
            hot_title, hot_url = links[pos]
            hot = [{
                "title": hot_title,
                "snippet": f"{p['market']}市场带动，{CONCERN_TEXT[p['concerns'][0]]}是买家讨论重点。",
                "url": hot_url,
                "votes": 0, "comments": 0, "authority": 1,
                "published_at": "2026-11-24T00:00:00Z",
            }]

        # 直答：痛点引用知乎帖 URL，保证证据链自洽。
        pp = []
        for i, text in enumerate(pains[:3]):
            src = zhihu[i % len(zhihu)]
            pp.append({
                "text": text,
                "severity": 3 + (seed >> (i * 2)) % 3,  # 3–5
                "evidence_url": src["url"],
            })
        answer = json.dumps({"pain_points": pp}, ensure_ascii=False)

        fixture = {
            "_note": "示例数据，用于离线演示与测试；按 assets/catalog.json 生成，不是真实抓取的知乎内容。",
            "keyword": kw,
            "zhihu": zhihu,
            "global": global_posts,
            "hot": hot,
            "answer": answer,
            "collected_at": "2026-11-26",
        }
        (FIXTURES / f"{kw}.json").write_text(
            json.dumps(fixture, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        made.append(kw)

    print(f"生成 {len(made)} 份快照，跳过 {len(skipped)} 份（真实录制/已存在）")
    if len(made) + len(skipped) != len(catalog["products"]):
        print("目录与快照数量不一致", file=sys.stderr)
        return 1

    # 同步生成题库目录（internal/dialogue 内嵌用）：keyword/category/hint 三元组。
    out = {
        "_note": "由 scripts/make_fixtures.py 从 assets/catalog.json 生成，勿手改。",
        "products": [
            {"keyword": p["keyword"], "category": p["category"], "hint": p["hint"]}
            for p in catalog["products"]
        ],
    }
    gen = ROOT / "internal/dialogue/catalog.generated.json"
    gen.write_text(json.dumps(out, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    print(f"生成 {gen.relative_to(ROOT)}（{len(out['products'])} 条）")

    # 同步生成前端目录（对话页示例问句 + 换一批用）：含完整示例句。
    ts = ROOT / "web/src/data/catalog.generated.ts"
    ts.parent.mkdir(exist_ok=True)
    lines = [
        "// 由 scripts/make_fixtures.py 从 assets/catalog.json 生成，勿手改。",
        "// 对话页示例问句与「换一批」的数据源；demo 回放按 keyword 匹配品类。",
        "export type CatalogEntry = {",
        "  keyword: string",
        "  category: string",
        "  hint: string",
        "  sentence: string",
        "}",
        "",
        "export const CATALOG: CatalogEntry[] = [",
    ]
    for p in catalog["products"]:
        esc = lambda s: s.replace("\\", "\\\\").replace("'", "\\'")
        lines.append(
            "  { keyword: '%s', category: '%s', hint: '%s', sentence: '%s' }," % (
                esc(p["keyword"]), esc(p["category"]), esc(p["hint"]), esc(p["sentence"]))
        )
    lines.append("]")
    lines.append("")
    ts.write_text("\n".join(lines), encoding="utf-8")
    print(f"生成 {ts.relative_to(ROOT)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
