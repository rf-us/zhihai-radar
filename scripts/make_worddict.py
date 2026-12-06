#!/usr/bin/env python3
"""生成报告分词用的中文词表（assets/words.txt.gz）。

数据源是结巴中文分词的 dict.txt（MIT；本仓库生成时使用 jieba 0.42.1），
再补上目录里的品类词、痛点短语、BOM 零件名和电商属性词。生成结果入库，
运行时不依赖 Python/结巴。

用法（仓库根目录）：
    python scripts/make_worddict.py --jieba-dict /path/to/jieba/dict.txt
"""
from __future__ import annotations

import argparse
import gzip
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "internal/report/assets/words.txt.gz"

# 电商/报告里常见、但结巴词频很低或没有的属性词。人工整理，稳定可解释。
DOMAIN_TERMS = """
便携 轻便 好清洗 易清洗 好用的 实用 性价比 便宜 耐用 保温 快速 方便 小巧 稳定
质感 难清洗 清洗麻烦 难拆 漏水 故障 太重 偏大 噪音 不耐用 烫手 异味 退货 售后
充不进 坏了 不稳定 做工 用料 细节 设计 包装 客服 物流 认证 竞争 续航 吸力 尘杯
地刷 滤网 水箱 电池 功率 材质 密封 安装 拆洗 清洗 尺寸 重量 价格 质量 品牌 口碑
""".split()

MIN_FREQ = 10
MIN_DOMAIN_FREQ = 5000


def is_han(s: str) -> bool:
    return bool(s) and all("\u4e00" <= c <= "\u9fff" for c in s)


def han_runs(text: str) -> list[str]:
    return [p for p in re.split(r"[^\u4e00-\u9fff]+", text) if p]


def clauses(text: str) -> list[str]:
    """按标点/空白切句；带数字/英文的句子不整句收词，避免「续航标」这种残片。"""
    return [p for p in re.split(r"[，,。；;、\s]+", text) if p]


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--jieba-dict", required=True, help="结巴 dict.txt 路径")
    ap.add_argument("--top", type=int, default=100000, help="按词频保留的通用词数")
    args = ap.parse_args()

    # 全量词表：只保留 2–8 字全汉字词，同时记录词频。
    full: dict[str, int] = {}
    for line in Path(args.jieba_dict).read_text(encoding="utf-8").splitlines():
        parts = line.split()
        if len(parts) < 2:
            continue
        word, freq = parts[0], int(parts[1])
        if 2 <= len(word) <= 8 and is_han(word):
            full[word] = max(full.get(word, 0), freq)

    # 通用高频词：取词频最高的一批。
    ranked = sorted(full.items(), key=lambda kv: (-kv[1], kv[0]))[: args.top]
    words: dict[str, int] = dict(ranked)

    # 目录词：完整品类名/痛点/零件名直接作为词，并补上其中在结巴词表里的子词。
    catalog = json.loads((ROOT / "assets/catalog.json").read_text(encoding="utf-8"))
    whole_terms: set[str] = set()

    def add_subwords(text: str) -> None:
        for run in han_runs(text):
            for i in range(len(run)):
                for n in range(2, min(8, len(run) - i) + 1):
                    sub = run[i : i + n]
                    if sub in full:
                        words[sub] = max(words.get(sub, 0), MIN_DOMAIN_FREQ)

    def add_clause_terms(text: str) -> None:
        for clause in clauses(text):
            if is_han(clause) and 2 <= len(clause) <= 12:
                whole_terms.add(clause)
            add_subwords(clause)

    for p in catalog["products"]:
        add_clause_terms(p["keyword"])
        for pain in p.get("pain_points", []):
            # 带数字/英文的痛点（「续航标 40 分钟实得 18」）后半句会被切成
            # 「续航标」「分钟实得」这种不存在的词，只收其中已知的子词。
            if re.search(r"[0-9A-Za-z%$]", pain):
                add_subwords(pain)
            else:
                add_clause_terms(pain)
        for bom in p.get("bom", []):
            add_clause_terms(bom["part_name"])
        add_clause_terms(p.get("category", ""))
        add_clause_terms(p.get("hint", ""))

    # 完整品类名与痛点短语优先成词，避免被切碎。
    for term in whole_terms:
        words[term] = max(words.get(term, 0), 200000)
    for p in catalog["products"]:
        words[p["keyword"]] = max(words.get(p["keyword"], 0), 1000000)

    for term in DOMAIN_TERMS:
        if is_han(term):
            words[term] = max(words.get(term, 0), 100000)

    OUT.parent.mkdir(parents=True, exist_ok=True)
    lines = [f"{w}\t{f}\n" for w, f in sorted(words.items(), key=lambda kv: kv[0])]
    raw = "".join(lines).encode("utf-8")
    with gzip.GzipFile(filename="", mode="wb", fileobj=open(OUT, "wb"), mtime=0) as gz:
        gz.write(raw)
    print(f"写入 {OUT.relative_to(ROOT)}：{len(words)} 词，{len(raw)} 字节（压缩后 {OUT.stat().st_size} 字节）")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
