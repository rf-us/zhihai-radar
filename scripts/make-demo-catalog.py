"""把 demo/data/replay.json 从 3 个品类扩到 100 个演示品类。

原理：保留原有 3 个品类（它们的快照是真实运行录制的），其余 97 个
从名字模板派生，复用某个真实品类的整套快照，只替换 keyword、展示名
和 opportunity id —— 静态站只需要能演示交互，不假装有真实数据。

用法：PYTHONUTF8=1 python scripts/make-demo-catalog.py
"""

from __future__ import annotations

import copy
import io
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TARGET = ROOT / "demo" / "data" / "replay.json"

# 品类词 × 修饰词：组合出 100 个不同名字，避免"产品 1..97"这种占位感。
KINDS = [
    "咖啡机", "露营灯", "饮水机", "空气炸锅", "筋膜枪", "加湿器", "扫地机", "投影仪",
    "蓝牙耳机", "电动牙刷", "电煮锅", "养生壶", "吹风机", "吸尘器", "榨汁杯", "烤箱",
]
MODIFIERS = [
    "便携", "折叠", "迷你", "智能", "无线", "静音", "速热", "多功能",
    "户外", "家用", "旅行", "桌面", "充电", "恒温",
]
MARKETS = ["北美", "欧洲", "日本", "东南亚"]

# 保留的真实品类 id（快照来自真实运行，不能被派生覆盖）。
REAL_IDS = {"coffee", "lamp", "pet"}


def build() -> dict:
    data = json.loads(TARGET.read_text(encoding="utf-8"))
    real = list(data["categories"])
    assert len(real) >= 3, "至少要保留 3 个真实录制品类"

    # 先恢复成只有真实品类的基线（脚本可重复执行）。
    base = [c for c in real if c["id"] in REAL_IDS]

    # 派生名字不能和真实品类重名（否则顶部出现两个"便携咖啡机"）。
    existing = {c["keyword"] for c in base}
    names = product_names(100 - len(base) + len(existing))
    templates = [n for n in names if n[0] not in existing][: 100 - len(base)]
    for i, (name, market) in enumerate(templates):
        # 派生品类共享同一份快照引用：前端 snapshotFor 会深拷贝后再用，
        # 不会改原始对象；100 条完整快照会让 replay.json 膨胀到 3MB。
        template = base[i % 3]
        src = {
            key: value for key, value in template.items()
            if key not in ("detail", "detail_after_cost", "cost", "quotes", "compare", "suppliers")
        }
        for key in ("detail", "detail_after_cost", "cost", "quotes", "compare", "suppliers"):
            src[key] = template[key]
        oid = 1000 + i  # 演示用机会 id，不与真实 4/5/6 冲突
        src["id"] = f"demo-{i:03d}"
        src["keyword"] = name
        src["sentence"] = f"{name}卖到{market}，想验证一下。"
        src["slots_filled"] = 4
        set_opportunity_id(src, oid)
        base.append(src)

    data["categories"] = base
    data["generated_at"] = "2026-12-01T00:00:00Z"
    data["demo_catalog"] = True
    return data


def product_names(count: int) -> list[tuple[str, str]]:
    out: list[tuple[str, str]] = []
    for mod in MODIFIERS:
        for kind in KINDS:
            if len(out) >= count:
                return out
            out.append((mod + kind, MARKETS[len(out) % len(MARKETS)]))
    # 模板用完还差时，加数字后缀补齐（理论上不会走到）。
    n = 1
    while len(out) < count:
        out.append((f"{MODIFIERS[0]}{KINDS[0]}{n}", MARKETS[n % len(MARKETS)]))
        n += 1
    return out


def set_opportunity_id(cat: dict, oid: int) -> None:
    for key in ("detail", "detail_after_cost"):
        if isinstance(cat.get(key), dict):
            # 浅拷贝 detail，避免改到共享模板的 opportunity id。
            cat[key] = copy.deepcopy(cat[key])
            opp = cat[key].get("opportunity")
            if isinstance(opp, dict):
                opp["id"] = oid
    for key in ("start", "after_turn", "done"):
        snap = cat.get(key)
        if isinstance(snap, dict) and "opportunity_id" in snap:
            snap["opportunity_id"] = oid


def main() -> None:
    data = build()
    tmp = TARGET.with_suffix(".json.tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(TARGET)
    print(f"demo catalog: {len(data['categories'])} products -> {TARGET}")


if __name__ == "__main__":
    main()
