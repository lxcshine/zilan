# -*- coding: utf-8 -*-
"""本地实测脚本：对运行中的抓取微服务（127.0.0.1:8000）逐用例验证。

用例：
1. /health 健康检查
2. https://example.com 简单页
3. 真实中文新闻页（中新网，正文丰富；失败时自动换备选）
4. SSRF 拦截：http://127.0.0.1:8080/ -> 400 ssrf_blocked
5. 不存在域名 -> 502/504，服务不崩溃
附加：render=true -> 400 render_unavailable；非法参数 -> 400 bad_request

仅用标准库，直接运行：python test_local.py
"""

import json
import os
import re
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("SCRAPER_BASE", "http://127.0.0.1:8000")
TOKEN = os.environ.get("SCRAPER_TOKEN", "")

# 中文新闻页候选（实测可访问的中新网文章，备选防单篇失效）
CN_ARTICLES = [
    "https://www.chinanews.com.cn/gn/2026/12-03/10741949.shtml",
    "https://www.chinanews.com.cn/gn/2026/12-03/10741895.shtml",
    "https://www.chinanews.com.cn/cj/2026/12-03/10742056.shtml",
    "https://www.chinanews.com.cn/sh/2026/12-03/10741954.shtml",
]

_RESULTS = []


def _call(method, path, payload=None):
    """发请求，返回 (HTTP状态码, JSON字典)。"""
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if TOKEN:
        req.add_header("X-Scraper-Token", TOKEN)
    try:
        with urllib.request.urlopen(req, timeout=180) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8", errors="replace")
        try:
            return e.code, json.loads(body)
        except ValueError:
            return e.code, {"raw": body}


def check(name, ok, detail=""):
    """记录并打印单个断言结果。"""
    _RESULTS.append(ok)
    print(f"[{'PASS' if ok else 'FAIL'}] {name}" + (f" | {detail}" if detail else ""))


def case_health():
    print("\n== 用例1: /health ==")
    st, body = _call("GET", "/health")
    check("health 返回 200", st == 200, f"status={st}")
    check("status=ok", body.get("status") == "ok", str(body))
    check("browser_available=false（未装浏览器）", body.get("browser_available") is False)


def case_example():
    print("\n== 用例2: example.com 简单页 ==")
    st, body = _call("POST", "/fetch", {"url": "https://example.com", "timeout": 30})
    check("返回 200", st == 200, f"status={st} body_keys={list(body)[:6]}")
    if st != 200:
        print("  响应:", json.dumps(body, ensure_ascii=False)[:300])
        return
    check("success=true", body.get("success") is True)
    check("fetch_method=static", body.get("fetch_method") == "static")
    check("status=200", body.get("status") == 200)
    md = body.get("markdown", "")
    check("正文含 Example Domain", "Example Domain" in md)
    check("content_length 与 markdown 一致", body.get("content_length") == len(md))
    check("text 非空", len(body.get("text", "")) > 0)
    check("无脚本残留", "<script" not in md.lower())
    print(f"  title={body.get('title')!r} extraction={body.get('extraction')} "
          f"elapsed={body.get('elapsed_ms')}md_chars={len(md)}")
    print("  markdown 预览:", md[:160].replace("\n", " "))


def case_cn_article():
    print("\n== 用例3: 真实中文新闻页 ==")
    body = None
    for url in CN_ARTICLES:
        st, b = _call("POST", "/fetch", {"url": url, "timeout": 40})
        print(f"  尝试 {url} -> HTTP {st}")
        if st == 200 and b.get("success"):
            body = b
            break
        print("    失败:", json.dumps(b, ensure_ascii=False)[:200])
    if body is None:
        check("中文新闻页抓取成功", False, "所有候选均失败（可能网络不可达）")
        return
    md = body.get("markdown", "")
    text = body.get("text", "")
    check("中文新闻页抓取成功", True, f"url={body.get('url')}")
    check("标题非空", bool(body.get("title")), f"title={body.get('title')!r}")
    check("正文 markdown > 300 字符", len(md) > 300, f"len={len(md)}")
    check("正文含中文", bool(re.search(r"[\u4e00-\u9fff]{10,}", md)))
    check("无脚本/样式残留", "<script" not in md.lower() and "<style" not in md.lower())
    check("导航噪声较少（链接行占比低）",
          sum(1 for ln in md.splitlines() if ln.strip().startswith("[")) < max(5, len(md.splitlines()) // 3))
    check("保留标题（# 开头）", md.lstrip().startswith("#") or bool(body.get("title")))
    print(f"  extraction={body.get('extraction')} lang={body.get('lang')!r} "
          f"published_at={body.get('published_at')!r} elapsed={body.get('elapsed_ms')}ms")
    print("  markdown 开头预览:\n" + "\n".join("    " + ln for ln in md[:400].splitlines()))


def case_ssrf():
    print("\n== 用例4: SSRF 拦截 ==")
    st, body = _call("POST", "/fetch", {"url": "http://127.0.0.1:8080/"})
    check("返回 400", st == 400, f"status={st}")
    check("error_code=ssrf_blocked", body.get("error_code") == "ssrf_blocked", str(body))
    check("success=false", body.get("success") is False)


def case_bad_domain():
    print("\n== 用例5: 不存在域名 ==")
    st, body = _call("POST", "/fetch", {
        "url": "https://nonexistent-domain-zilan-test-98765.example-invalid/",
        "timeout": 15,
    })
    check("返回 502/504", st in (502, 504), f"status={st}")
    check("error_code=fetch_failed/timeout", body.get("error_code") in ("fetch_failed", "timeout"), str(body))
    # 服务仍存活
    st2, b2 = _call("GET", "/health")
    check("错误请求后服务仍存活", st2 == 200 and b2.get("status") == "ok")


def case_extra():
    print("\n== 附加: render 与参数校验 ==")
    st, body = _call("POST", "/fetch", {"url": "https://example.com", "render": True})
    check("render=true -> 400 render_unavailable", st == 400 and body.get("error_code") == "render_unavailable",
          f"status={st} body={body}")
    st, body = _call("POST", "/fetch", {"url": "https://example.com", "timeout": 999})
    check("timeout 超限 -> 400 bad_request", st == 400 and body.get("error_code") == "bad_request",
          f"status={st}")
    st, body = _call("POST", "/fetch", {"url": "ftp://example.com"})
    check("非 http scheme -> 400 bad_request", st == 400 and body.get("error_code") == "bad_request",
          f"status={st}")


def main():
    print(f"目标服务: {BASE}")
    case_health()
    case_example()
    case_cn_article()
    case_ssrf()
    case_bad_domain()
    case_extra()
    passed = sum(_RESULTS)
    total = len(_RESULTS)
    print(f"\n===== 结果: {passed}/{total} 通过 =====")
    sys.exit(0 if passed == total else 1)


if __name__ == "__main__":
    main()