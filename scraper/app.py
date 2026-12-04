# -*- coding: utf-8 -*-
"""网页抓取微服务（供 Go 后端调用）。

- GET  /health  健康检查
- POST /fetch   抓取 + 正文抽取（静态 HTTP 路径，基于 scrapling AsyncFetcher / curl_cffi）

安全：
- X-Scraper-Token 鉴权（环境变量 SCRAPER_TOKEN 非空时启用）；
- Python 侧 SSRF 纵深防御：解析目标 host 全部 IP，拒绝私网/环回/链路本地/保留地址，
  SCRAPER_ALLOW_PRIVATE=1 时放行（仅限本地测试）；
- 单请求异常全部捕获，不会拖垮服务；日志输出到 stdout。
"""

import asyncio
import hmac
import ipaddress
import logging
import os
import re
import socket
import sys
import time
from typing import Optional
from urllib.parse import urlparse

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel, Field
from starlette.concurrency import run_in_threadpool

from curl_cffi.curl import CurlError
from scrapling.fetchers import AsyncFetcher

from extractor import extract

# 日志统一输出到 stdout
logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s %(levelname)s [%(name)s] %(message)s",
    stream=sys.stdout,
)
logger = logging.getLogger("scraper")

# 鉴权令牌与 SSRF 放行开关（环境变量）
SCRAPER_TOKEN = os.environ.get("SCRAPER_TOKEN", "")
ALLOW_PRIVATE = os.environ.get("SCRAPER_ALLOW_PRIVATE", "") == "1"

# 超时类 curl 错误码：28 = CURLE_OPERATION_TIMEDOUT
_CURL_TIMEOUT_CODE = 28


def _detect_browser() -> bool:
    """探测 patchright 的 Chromium 是否已安装（只查可执行文件，不启动页面）。

    缺依赖/无浏览器时返回 False，绝不抛异常。
    """
    try:
        from patchright.sync_api import sync_playwright

        with sync_playwright() as p:
            exe = p.chromium.executable_path
            return bool(exe) and os.path.exists(exe)
    except Exception:
        return False


BROWSER_AVAILABLE = _detect_browser()

app = FastAPI(title="Zilan Scraper", version="1.0.0")


class FetchRequest(BaseModel):
    """POST /fetch 请求体（与 Go 侧契约严格一致）。"""

    url: str
    timeout: int = Field(default=30, ge=1, le=120)
    proxy: Optional[str] = None
    max_chars: int = Field(default=120000, ge=1, le=500000)
    render: bool = False


def _err(status: int, code: str, message: str) -> JSONResponse:
    """统一失败响应体。"""
    return JSONResponse(
        status_code=status,
        content={"success": False, "error": message, "error_code": code},
    )


@app.exception_handler(RequestValidationError)
async def _validation_handler(request: Request, exc: RequestValidationError):
    """参数校验失败 -> 400 bad_request。"""
    first = exc.errors()[0] if exc.errors() else {}
    loc = ".".join(str(x) for x in first.get("loc", []))
    return _err(400, "bad_request", f"参数错误: {loc} {first.get('msg', '')}".strip())


@app.exception_handler(Exception)
async def _unhandled_handler(request: Request, exc: Exception):
    """兜底：任何未处理异常都返回 502，而不是让服务崩溃。"""
    logger.exception("未处理异常: %s %s", request.method, request.url.path)
    return _err(502, "fetch_failed", "服务内部错误")


def _check_url(url: str) -> Optional[JSONResponse]:
    """scheme/host 基础校验 + SSRF 校验。通过返回 None，否则返回错误响应。"""
    try:
        parsed = urlparse(url)
    except ValueError:
        return _err(400, "bad_request", "URL 无法解析")
    if parsed.scheme not in ("http", "https"):
        return _err(400, "bad_request", "仅支持 http/https 协议")
    host = parsed.hostname
    if not host:
        return _err(400, "bad_request", "URL 缺少主机名")

    if ALLOW_PRIVATE:
        return None

    # 解析目标 host 的所有 IP，任一落在受限范围即拒绝
    try:
        infos = socket.getaddrinfo(
            host, parsed.port or (443 if parsed.scheme == "https" else 80),
            proto=socket.IPPROTO_TCP,
        )
    except socket.gaierror:
        # 域名解析失败留给抓取阶段报错（502），这里不拦截
        return None
    for info in infos:
        try:
            ip = ipaddress.ip_address(info[4][0])
        except ValueError:
            return _err(400, "ssrf_blocked", "目标地址无法解析为合法 IP")
        # IPv4-mapped IPv6 地址按映射后的 IPv4 判断
        if ip.version == 6 and ip.ipv4_mapped is not None:
            ip = ip.ipv4_mapped
        if (
            ip.is_private
            or ip.is_loopback
            or ip.is_link_local
            or ip.is_reserved
            or ip.is_multicast
            or ip.is_unspecified
        ):
            return _err(400, "ssrf_blocked", f"目标地址属于内网/保留地址: {ip}")
    return None


def _decode_body(resp) -> str:
    """把响应字节解码为 HTML 文本。

    响应头未声明 charset 时嗅探 HTML meta 声明，避免中文站点（gb2312/gbk）乱码。
    """
    raw = resp.body or b""
    enc = (resp.encoding or "utf-8").lower()
    content_type = (resp.headers.get("content-type") or "").lower()
    if "charset" not in content_type:
        head = raw[:4096].decode("ascii", errors="ignore").lower()
        m = re.search(r'charset\s*=\s*["\']?\s*([a-z0-9_\-]+)', head)
        if m:
            enc = m.group(1)
    if enc in ("gb2312", "gbk"):
        enc = "gb18030"  # 超集，兼容性更好
    try:
        return raw.decode(enc, errors="replace")
    except LookupError:
        return raw.decode("utf-8", errors="replace")


def _is_timeout(exc: Exception) -> bool:
    """判断异常是否为超时。"""
    if isinstance(exc, (asyncio.TimeoutError, TimeoutError)):
        return True
    if isinstance(exc, CurlError):
        if getattr(exc, "code", None) == _CURL_TIMEOUT_CODE:
            return True
        msg = str(exc).lower()
        return "timed out" in msg or "timeout" in msg
    return False


async def _fetch_rendered(req: FetchRequest) -> JSONResponse:
    """浏览器渲染接入位置（默认不启用）。

    仅在检测到 patchright Chromium 时才会走到这里；
    启用时在此调用 StealthyFetcher.async_fetch(url, headless=True, ...)，
    并把返回的 Response 交给 extract()。import 必须 guard，缺依赖不能崩。
    """
    try:
        from scrapling.fetchers import StealthyFetcher  # noqa: F401  guarded import
    except Exception:
        return _err(400, "render_unavailable", "浏览器渲染依赖缺失")
    # TODO: 在此接入 StealthyFetcher.async_fetch 实现动态渲染抓取
    return _err(400, "render_unavailable", "浏览器渲染未启用（当前仅静态抓取路径）")


@app.get("/health")
async def health():
    """健康检查。"""
    return {"status": "ok", "browser_available": BROWSER_AVAILABLE}


@app.post("/fetch")
async def fetch(req: FetchRequest, request: Request):
    """抓取网页并抽取正文。"""
    # 1) 鉴权（SCRAPER_TOKEN 为空则不校验）
    if SCRAPER_TOKEN:
        token = request.headers.get("X-Scraper-Token", "")
        if not hmac.compare_digest(token, SCRAPER_TOKEN):
            return _err(401, "unauthorized", "unauthorized")

    url = req.url.strip()
    if not url:
        return _err(400, "bad_request", "url 不能为空")

    # 2) SSRF / 参数校验
    blocked = _check_url(url)
    if blocked is not None:
        return blocked

    # 3) 渲染路径（默认不启用）
    if req.render:
        if not BROWSER_AVAILABLE:
            return _err(400, "render_unavailable", "浏览器渲染不可用：未安装 patchright Chromium")
        return await _fetch_rendered(req)

    # 4) 静态抓取：scrapling AsyncFetcher（curl_cffi，模拟 Chrome 指纹）
    start = time.perf_counter()
    try:
        resp = await asyncio.wait_for(
            AsyncFetcher.get(
                url,
                impersonate="chrome",
                stealthy_headers=True,
                retries=2,
                follow_redirects="safe",  # 跟随重定向但拒绝跳向内网（scrapling/curl_cffi 内置 SSRF 防护）
                timeout=req.timeout,
                proxy=req.proxy or None,
            ),
            # 整体兜底时限：重试与重定向也不允许无限拖长
            timeout=req.timeout + 15,
        )
    except Exception as exc:
        elapsed = int((time.perf_counter() - start) * 1000)
        if _is_timeout(exc):
            logger.warning("抓取超时 url=%s elapsed=%dms: %s", url, elapsed, exc)
            return _err(504, "timeout", f"抓取超时: {exc}")
        logger.warning("抓取失败 url=%s elapsed=%dms: %s", url, elapsed, exc)
        return _err(502, "fetch_failed", f"抓取失败: {exc}")

    # 5) 响应状态与内容类型检查
    if not (200 <= resp.status < 300):
        return _err(502, "fetch_failed", f"目标返回 HTTP {resp.status}")
    content_type = (resp.headers.get("content-type") or "").lower()
    if content_type and "html" not in content_type and not content_type.startswith("text/"):
        return _err(502, "fetch_failed", f"非 HTML 内容: {content_type}")

    # 6) 正文抽取（CPU 密集，放线程池避免阻塞事件循环；并发安全）
    try:
        html = _decode_body(resp)
        data = await run_in_threadpool(extract, html, resp.url, req.max_chars)
    except Exception:
        logger.exception("正文抽取失败 url=%s", url)
        return _err(502, "fetch_failed", "正文抽取失败")

    elapsed = int((time.perf_counter() - start) * 1000)
    logger.info(
        "抓取成功 url=%s status=%d extraction=%s markdown=%d字符 elapsed=%dms",
        resp.url, resp.status, data["extraction"], len(data["markdown"]), elapsed,
    )
    return {
        "success": True,
        "url": resp.url,
        "status": resp.status,
        "title": data["title"],
        "description": data["description"],
        "site_name": data["site_name"],
        "published_at": data["published_at"],
        "lang": data["lang"],
        "markdown": data["markdown"],
        "text": data["text"],
        "content_length": len(data["markdown"]),
        "extraction": data["extraction"],
        "fetch_method": "static",
        "elapsed_ms": elapsed,
    }


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=8000)