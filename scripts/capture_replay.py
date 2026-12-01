#!/usr/bin/env python3
"""采集静态回放数据：跑真实服务（fixture 模式），把 100 个品类的完整会话
录成 demo/data/replay.json + 每品类一份真实生成的报告 PDF。

前置（由调用方准备好，见仓库根的采集命令）：
  1. go build -o .tmp/capture/radar-server.exe ./cmd/radar
  2. 环境变量指向该服务（本脚本读 RADAR_BASE）：
       RADAR_SOURCE=fixture  RADAR_FIXTURE_DIR=fixtures
       REEF_MANAGED=1  REEF_BIN=<rferp-server.exe>  REEF_PORT=18080
       RADAR_ADDR=127.0.0.1:18081  RADAR_DATA_DIR=<临时目录>
       RADAR_AUTO_BOOTSTRAP=1
  3. 服务已启动并通过 /readyz。

流程（每个品类）：开对话 → 发一句完整描述 → 等分析完成 → 建供应商/报价/
比价/选定 → 存成本 → 下载报告 PDF → 采纳预检 + 采纳写回。

脚本不实现任何业务规则：所有数据都来自服务端响应原样入库。
"""
from __future__ import annotations

import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BASE = os.environ.get("RADAR_BASE", "http://127.0.0.1:18081")
CATALOG = ROOT / "assets/catalog.json"
OUT_DATA = ROOT / "demo/data"
ADMIN = ("admin", "zhihai2026")  # 与 internal/httpapi/setup.go 预置一致

TIMEOUT = 60


class Client:
    def __init__(self) -> None:
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(), urllib.request.ProxyHandler({}))

    def req(self, method: str, path: str, body: dict | None = None, raw: bool = False):
        r = urllib.request.Request(BASE + path, method=method)
        data = None
        if body is not None:
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            r.add_header("Content-Type", "application/json")
        try:
            resp = self.opener.open(r, data=data, timeout=TIMEOUT)
        except urllib.error.HTTPError as e:
            raise RuntimeError(f"{method} {path} -> {e.code}: {e.read().decode('utf-8', 'replace')[:300]}") from None
        payload = resp.read()
        if raw:
            return payload
        return json.loads(payload.decode("utf-8")) if payload else {}


def slugify(keyword: str) -> str:
    # PDF 文件名确定性：md5(关键词) 前 8 位 + ASCII 词干。不能用内置 hash()
    # ——Python 进程间随机化会导致每次采集产出不同文件名，堆积孤儿文件。
    stem = "".join(c.lower() for c in keyword if c.isascii() and c.isalnum())
    digest = hashlib.md5(keyword.encode("utf-8")).hexdigest()[:8]
    return (stem or "p") + "-" + digest


def capture_product(cli: Client, index: int, product: dict, prev_sid: str | None, prev_rev: int | None) -> tuple[dict, str, int]:
    kw = product["keyword"]
    print(f"[{index+1}/100] {kw}", flush=True)

    # 1. 开对话：同一登录会话复用 dialogue，先用 /next 开新会话（首个除外）
    if prev_sid:
        start = cli.req("POST", f"/api/dialogue/sessions/{prev_sid}/next", {"revision": prev_rev})
    else:
        start = cli.req("POST", "/api/dialogue/sessions")
    sid = start["session_id"]
    rev = start["revision"]

    # 2. 一句话填满槽位
    after_turn = cli.req("POST", f"/api/dialogue/sessions/{sid}/turns",
                         {"text": product["sentence"], "revision": rev})
    rev = after_turn["revision"]
    if after_turn.get("status") != "ready":
        missing = [m.get("text") for m in after_turn.get("messages", [])[-1:]]
        raise RuntimeError(f"{kw}: 轮次后未 ready（status={after_turn.get('status')}）{missing}")

    # 3. 分析并轮询到完成
    cli.req("POST", f"/api/dialogue/sessions/{sid}/analyze", {"revision": rev})
    done = None
    for _ in range(60):
        snap = cli.req("GET", f"/api/dialogue/sessions/{sid}")
        if snap.get("status") == "done":
            done = snap
            break
        time.sleep(0.4)
    if done is None:
        raise RuntimeError(f"{kw}: 分析超时")
    opp_id = done["opportunity_id"]

    # 4. 机会详情（成本前）
    detail = cli.req("GET", f"/api/opportunity?id={opp_id}")

    # 5. 供应商 ×2（共享池轮换，让供应商列表看起来是真实复用的）
    pool = SUPPLIERS[(index * 2) % len(SUPPLIERS):] + SUPPLIERS[: (index * 2) % len(SUPPLIERS)]
    sids = []
    for s in pool[:2]:
        created = cli.req("POST", "/api/suppliers", s)
        sids.append(created["id"])

    # 6. 首个 BOM 零件的报价 ×2（两家供应商各一）
    part = product["bom"][0]["part_name"]
    quote_ids = []
    for i, sup in enumerate(sids):
        q = cli.req("POST", f"/api/opportunities/{opp_id}/quotes", {
            "supplier_id": sup, "part_name": part,
            "unit_price": round(product["bom"][0]["unit_price"] * (0.92 if i == 1 else 1.0), 2),
            "currency": "CNY", "moq": 500 + (index % 5) * 100,
            "lead_time_days": 15 + (index + i * 7) % 15,
            "tiers": [{"min_qty": 500, "unit_price": product["bom"][0]["unit_price"]},
                      {"min_qty": 2000, "unit_price": round(product["bom"][0]["unit_price"] * 0.93, 2)}],
        })
        quote_ids.append(q["id"])

    # 7. 比价 + 选定（选总价最低的）
    compare = cli.req("GET", f"/api/opportunities/{opp_id}/quotes/compare?qty=1000")
    best = min(compare, key=lambda c: c["total"])
    best_qid = best["quote_id"]
    cli.req("POST", f"/api/opportunities/{opp_id}/quotes/{best_qid}/select")

    # 8. 存成本（POST 计算落库，GET 取回带 BOM 与 breakdown 的完整存档记录）
    target_cny = round(product["price_usd"] * 7.2, 2)
    cli.req("POST", f"/api/opportunities/{opp_id}/cost", {
        "bom": product["bom"],
        "target_price": target_cny,
        "extras": {"packaging": 6, "freight": 8, "commission_rate": 15},
    })
    cost = cli.req("GET", f"/api/opportunities/{opp_id}/cost")
    if not isinstance(cost, dict) or "bom" not in cost:
        raise RuntimeError(f"{kw}: 成本存档异常：{str(cost)[:120]}")
    detail_after_cost = cli.req("GET", f"/api/opportunity?id={opp_id}")

    # 9. 报告 PDF（真实管线渲染）
    slug = slugify(kw) or f"p{index}"
    report_name = f"report-{slug}-{index}.pdf"
    pdf = cli.req("GET", f"/api/opportunities/{opp_id}/report", raw=True)
    if not pdf.startswith(b"%PDF"):
        raise RuntimeError(f"{kw}: 报告不是 PDF")
    (OUT_DATA / report_name).write_bytes(pdf)

    # 10. 采纳预检 + 采纳写回（REEF_MANAGED 起的真实 RFERP）
    adopt_preview = cli.req("POST", f"/api/opportunities/{opp_id}/adopt/preview")
    adopt_result = cli.req("POST", f"/api/opportunities/{opp_id}/adopt")

    return {
        "id": kw,  # 用关键词做稳定 id：demo 布局与 URL 不依赖自增主键
        "keyword": kw,
        "sentence": product["sentence"],
        "slots_filled": sorted(after_turn.get("slots", {}).keys()),
        "start": start,
        "after_turn": after_turn,
        "done": done,
        "detail": detail,
        "detail_after_cost": detail_after_cost,
        "cost": cost,
        "suppliers": cli.req("GET", "/api/suppliers"),
        "quotes": cli.req("GET", f"/api/opportunities/{opp_id}/quotes"),
        "compare": compare,
        "adopt_preview": adopt_preview,
        "report": report_name,
        "adopt_result": adopt_result,
    }, sid, done["revision"]


SUPPLIERS = [
    {"name": "东莞精密五金", "region": "东莞", "contact": "李工", "payment_terms": "30% 预付 / 70% 见提单"},
    {"name": "宁波金属制品", "region": "宁波", "contact": "王经理", "payment_terms": "月结 30 天"},
    {"name": "佛山塑胶制品", "region": "佛山", "contact": "陈总", "payment_terms": "全款发货"},
    {"name": "苏州电子科技", "region": "苏州", "contact": "刘工", "payment_terms": "30% 预付 / 70% 见提单"},
    {"name": "青岛包装印刷", "region": "青岛", "contact": "赵经理", "payment_terms": "月结 45 天"},
    {"name": "深圳智造工厂", "region": "深圳", "contact": "黄工", "payment_terms": "50% 预付 / 50% 验货"},
]


def main() -> int:
    catalog = json.loads(CATALOG.read_text(encoding="utf-8"))
    products = catalog["products"]
    OUT_DATA.mkdir(parents=True, exist_ok=True)
    cli = Client()

    # 预检：登录 + reef 连通
    cli.req("POST", "/api/session", {"username": ADMIN[0], "password": ADMIN[1]})
    session = cli.req("GET", "/api/session")
    reef = cli.req("GET", "/api/reef/status")
    if not reef.get("connected"):
        raise SystemExit(f"RFERP 未连接：{reef.get('message')}")
    print(f"服务就绪 user={session['user']['username']} reef={reef.get('reef', {}).get('databaseId', '?')}", flush=True)

    # 报告文件名由「品类 slug + 序号」决定，同名覆盖写入；目录收缩时留下的
    # 孤儿 PDF 需手动清理，脚本不做批量删除。
    categories = []
    prev_sid, prev_rev = None, None
    for i, p in enumerate(products):
        entry, prev_sid, prev_rev = capture_product(cli, i, p, prev_sid, prev_rev)
        categories.append(entry)

    doc = {
        "generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "_note": "由 scripts/capture_replay.py 对真实服务（fixture 模式 + 托管 RFERP）逐品类采集，参数来自 assets/catalog.json。",
        "categories": categories,
    }
    out = OUT_DATA / "replay.json"
    out.write_text(json.dumps(doc, ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
    print(f"完成：{len(categories)} 个品类 -> {out}（{out.stat().st_size // 1024} KB）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
