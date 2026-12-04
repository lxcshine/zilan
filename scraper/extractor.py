# -*- coding: utf-8 -*-
"""正文抽取管线。

流程：
1. 用 scrapling 的 Selector（0.5.x 的解析类，旧文档中的 Adaptor 已改名）做 CSS 元数据抽取；
2. 预清洗：借鉴 scrapling/core/shell.py 中 Convertor._strip_noise_tags / _sanitize_for_ai
   的思路，删除噪声标签与 CSS 隐藏元素，并清除零宽字符/控制字符，防提示注入；
3. 主路径：readability-lxml 取正文 HTML，再用 markdownify 转 Markdown；
4. 兜底：正文纯文本不足 200 字符时，改用 article/main/[role=main] 或整个 body。

本模块为纯函数实现，无共享可变状态，可在线程池中并发调用。
"""

import re
from copy import deepcopy
from typing import Optional

from lxml import html as lxml_html
from markdownify import markdownify as _to_markdown
from readability import Document
from scrapling.parser import Selector

# 噪声标签（在 scrapling _strip_noise_tags 的 script/style/noscript/svg 基础上补充 template/iframe）
_NOISE_TAGS = ("script", "style", "noscript", "svg", "template", "iframe")

# 零宽字符与 XML 不兼容控制字符（与 scrapling core/shell.py 的清洗规则一致）
_ZWC_PATTERN = re.compile(r"[\u200b\u200c\u200d\ufeff\u2060\u180e]")
_CONTROL_CHARS_PATTERN = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f]")

# 内联样式中的隐藏声明（display:none / visibility:hidden，忽略大小写与空白）
_HIDDEN_STYLE_PATTERN = re.compile(
    r"(?:^|;)\s*(?:display\s*:\s*none|visibility\s*:\s*hidden)\s*(?:!important)?\s*(?:;|$)",
    re.IGNORECASE,
)

# readability 正文纯文本低于该字符数时走兜底路径
_MIN_CONTENT_CHARS = 200


def _meta_content(page: Selector, css: str) -> str:
    """取第一个匹配 meta 标签的 content 属性值。"""
    el = page.css(css).first
    if el is None:
        return ""
    return str(el.attrib.get("content") or "").strip()


def _extract_metadata(page: Selector) -> dict:
    """用 Selector 的 CSS 能力抽取页面元数据。"""
    # 标题优先级：og:title -> <title> -> 首个 h1
    title = _meta_content(page, 'meta[property="og:title"]')
    if not title:
        el = page.css("title").first
        if el is not None:
            title = str(el.get_all_text(strip=True)).strip()
    if not title:
        el = page.css("h1").first
        if el is not None:
            title = str(el.get_all_text(strip=True)).strip()

    description = _meta_content(page, 'meta[name="description"]') or _meta_content(
        page, 'meta[property="og:description"]'
    )
    site_name = _meta_content(page, 'meta[property="og:site_name"]') or _meta_content(
        page, 'meta[name="application-name"]'
    )

    # 发布时间：常见 meta / time 声明，取第一个非空值
    published_at = ""
    for css in (
        'meta[property="article:published_time"]',
        'meta[name="pubdate"]',
        'meta[name="publishdate"]',
        'meta[name="weibo:article:create_at"]',
        'meta[itemprop="datePublished"]',
        "time[datetime]",
    ):
        el = page.css(css).first
        if el is not None:
            published_at = str(
                el.attrib.get("content") or el.attrib.get("datetime") or ""
            ).strip()
            if published_at:
                break

    lang = ""
    html_el = page.css("html").first
    if html_el is not None:
        lang = str(html_el.attrib.get("lang") or "").strip()

    return {
        "title": title,
        "description": description,
        "site_name": site_name,
        "published_at": published_at,
        "lang": lang,
    }


def _clean_root(root):
    """预清洗 lxml 树（深拷贝，不改原树）。

    借鉴 scrapling Convertor._strip_noise_tags / _sanitize_for_ai：
    先收集再删除，避免迭代中摘除节点导致游标进入已脱离子树。
    """
    clean = deepcopy(root)

    # 1) 噪声标签整体移除
    for el in list(clean.iter(*_NOISE_TAGS)):
        if el.getparent() is not None:
            el.drop_tree()

    # 2) 隐藏元素移除：aria-hidden / hidden 属性 / 内联 display:none、visibility:hidden
    for el in list(clean.iter()):
        if not isinstance(el.tag, str):  # 跳过注释/PI 节点
            continue
        if el.getparent() is None:
            continue
        if el.get("aria-hidden") == "true" or el.get("hidden") is not None:
            el.drop_tree()
            continue
        style = el.get("style") or ""
        if style and _HIDDEN_STYLE_PATTERN.search(style):
            # 部分站点（如微信公众号 #js_content）先用 visibility:hidden/opacity:0
            # 隐藏正文容器，再由 JS 揭示。节点文本较长时按正文处理，只清除隐藏
            # 声明而不删除节点，避免整篇正文被当噪声丢弃；短文本隐藏块仍直接移除。
            if len(el.text_content().strip()) >= _MIN_CONTENT_CHARS:
                el.set("style", _HIDDEN_STYLE_PATTERN.sub("", style).strip(" ;"))
            else:
                el.drop_tree()

    # 3) 清除零宽字符与控制字符（防提示注入）
    for el in clean.iter():
        if el.text:
            el.text = _CONTROL_CHARS_PATTERN.sub("", _ZWC_PATTERN.sub("", el.text))
        if el.tail:
            el.tail = _CONTROL_CHARS_PATTERN.sub("", _ZWC_PATTERN.sub("", el.tail))
    return clean


def _html_to_text(fragment: str) -> str:
    """HTML 片段 -> 干净纯文本（折叠空白、保留段落换行）。"""
    if not fragment or not fragment.strip():
        return ""
    sel = Selector(content=fragment)
    text = str(sel.get_all_text(separator="\n", strip=True))
    text = re.sub(r"[^\S\n]+", " ", text)  # 水平空白折叠为单个空格
    text = re.sub(r" *\n *", "\n", text)  # 去掉行首行尾空格
    text = re.sub(r"\n{3,}", "\n\n", text)  # 连续空行最多保留一个
    return text.strip()


def _tidy_markdown(md: str) -> str:
    """整理 markdownify 输出：去掉行尾空格、压缩多余空行。"""
    md = re.sub(r"[ \t]+\n", "\n", md)
    md = re.sub(r"\n{3,}", "\n\n", md)
    return md.strip()


def _fallback_content(clean_page: Selector) -> str:
    """兜底正文 HTML：优先 article/main/[role=main] 中文本最长者，否则整个 body。"""
    best_html = ""
    best_len = -1
    for el in clean_page.css("article, main, [role=main]"):
        length = len(el.get_all_text(strip=True))
        if length > best_len:
            best_len = length
            best_html = str(el.html_content)
    if best_len >= _MIN_CONTENT_CHARS:
        return best_html
    body = clean_page.css("body").first or clean_page
    return str(body.html_content)


def extract(html: str, url: str, max_chars: int) -> dict:
    """抽取管线入口。

    :param html: 已正确解码的页面 HTML 文本
    :param url: 最终页面 URL（用于相对链接解析）
    :param max_chars: markdown/text 的最大字符数
    :return: 含 title/description/site_name/published_at/lang/markdown/text/extraction 的字典
    """
    page = Selector(content=html, url=url)
    meta = _extract_metadata(page)

    # 预清洗后再交给 readability，避免脚本/隐藏注入内容进入正文
    clean_root = _clean_root(page._root)
    cleaned_html = lxml_html.tostring(clean_root, encoding="unicode", method="html")

    extraction = "readability"
    summary_html = ""
    try:
        doc = Document(cleaned_html, url=url)
        summary_html = doc.summary(html_partial=True)
    except Exception:
        # readability 解析失败不致命，直接走兜底
        summary_html = ""

    content_text = _html_to_text(summary_html)
    if len(content_text) < _MIN_CONTENT_CHARS:
        # 兜底：用清洗后的树做 CSS 定位（等价于 Response.markdown 的 main_content_only 思路）
        clean_page = Selector(root=clean_root, url=url)
        summary_html = _fallback_content(clean_page)
        content_text = _html_to_text(summary_html)
        extraction = "fallback_body"

    # 转 Markdown：ATX 标题；图片对摘要无意义，直接去掉
    markdown = _to_markdown(summary_html, heading_style="ATX", strip=["img"])
    markdown = _tidy_markdown(markdown)

    # 若正文未包含标题（部分站点标题在正文容器外），补一个一级标题
    title = meta["title"]
    if title and title not in markdown[:300]:
        markdown = f"# {title}\n\n{markdown}"

    markdown = markdown[:max_chars]
    text = content_text[:max_chars]

    return {
        "title": title,
        "description": meta["description"],
        "site_name": meta["site_name"],
        "published_at": meta["published_at"],
        "lang": meta["lang"],
        "markdown": markdown,
        "text": text,
        "extraction": extraction,
    }