"""用知乎官方开放接口采集 100 个品类的真实问答链接。

接口单次 Count 上限 10，且结果混合问答/专栏；这里用多角度查询 + 4 路并发补足，
只保留 zhihu.com/question 问答。最终每个品类能拿到多少条就用多少条。

数据源：ZHIHU_ACCESS_SECRET 或应用设置 %LOCALAPPDATA%/zhihai-radar/settings.json。
密钥只读不打印。

用法（仓库根目录）：
    PYTHONUTF8=1 python -u scripts/collect_zhihu_links.py
"""

from __future__ import annotations

import json
import os
import sys
import time
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "assets" / "evidence_links.json"
API = "https://developer.zhihu.com/api/v1/content/zhihu_search"
ANGLES = ["", " 推荐", " 测评", " 避坑", " 价格", " 选购"]
PER_QUERY = 10  # 接口上限
TARGET = 24
WORKERS = 4


def secret() -> str:
    s = os.environ.get("ZHIHU_ACCESS_SECRET", "").strip()
    if s:
        return s
    p = Path(os.path.expandvars(r"%LOCALAPPDATA%\zhihai-radar\settings.json"))
    if p.exists():
        data = json.loads(p.read_text(encoding="utf-8"))
        return str(data.get("zhihu_secret") or "").strip()
    return ""


def api_get(sec: str, query: str) -> list[dict]:
    qs = urllib.parse.urlencode({"Query": query, "Count": PER_QUERY})
    req = urllib.request.Request(
        f"{API}?{qs}",
        headers={
            "Authorization": "Bearer " + sec,
            "X-Request-Timestamp": str(int(time.time())),
            "Content-Type": "application/json",
        },
    )
    for attempt in range(2):
        try:
            with urllib.request.urlopen(req, timeout=25) as resp:
                body = json.loads(resp.read().decode("utf-8"))
            return (body.get("Data") or {}).get("Items") or []
        except Exception:
            if attempt == 1:
                return []
            time.sleep(2.0)
    return []


def is_qa(url: str) -> bool:
    try:
        u = urllib.parse.urlparse(url)
    except ValueError:
        return False
    return u.hostname in ("www.zhihu.com", "zhihu.com") and u.path.startswith("/question/")


def main() -> None:
    sec = secret()
    if not sec:
        print("缺少 ZHIHU_ACCESS_SECRET（或应用设置里的 zhihu_secret）", file=sys.stderr)
        sys.exit(1)

    catalog = json.loads((ROOT / "assets" / "catalog.json").read_text(encoding="utf-8"))
    keywords = [p["keyword"] for p in catalog["products"]]

    jobs = [(kw, angle) for kw in keywords for angle in ANGLES]
    results: dict[str, dict[str, dict]] = {kw: {} for kw in keywords}

    done = 0
    with ThreadPoolExecutor(max_workers=WORKERS) as pool:
        futures = {pool.submit(api_get, sec, kw + angle): (kw, angle) for kw, angle in jobs}
        for fut in as_completed(futures):
            kw, _angle = futures[fut]
            done += 1
            for it in fut.result():
                url = str(it.get("Url") or "").split("?")[0]
                if not is_qa(url) or url in results[kw]:
                    continue
                results[kw][url] = {
                    "title": str(it.get("Title") or "").strip()[:120],
                    "url": url,
                    "votes": int(it.get("VoteUpCount") or 0),
                    "comments": int(it.get("CommentCount") or 0),
                }
            if done % 50 == 0:
                covered = sum(1 for v in results.values() if v)
                print(f"进度 {done}/{len(jobs)}，已有结果品类 {covered}", flush=True)

    out = {kw: list(v.values())[:TARGET] for kw, v in results.items()}
    OUT.write_text(
        json.dumps(
            {
                "generated_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
                "source": "知乎数据开放平台 zhihu_search（仅 question 问答）",
                "categories": out,
            },
            ensure_ascii=False,
            indent=1,
        ),
        encoding="utf-8",
    )
    counts = sorted(len(v) for v in out.values())
    print(f"已写入 {OUT}：{len(out)} 个品类、{sum(counts)} 条问答；"
          f"每品类 min={counts[0]} median={counts[len(counts)//2]} max={counts[-1]}")


if __name__ == "__main__":
    main()
