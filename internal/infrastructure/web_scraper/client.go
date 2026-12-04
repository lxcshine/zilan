// Package web_scraper 封装对 Scrapling 抓取微服务（scraper/）的 HTTP 调用。
// 抓取服务负责：TLS 指纹伪装抓取（curl_cffi）、readability 正文抽取、
// HTML→Markdown 去噪转换。Go 侧在调用前必须已完成 SSRF 校验。
//
// 本包刻意只依赖标准库（不 import internal/config），保持基础设施层可独立测试。
package web_scraper

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// FetchRequest 与抓取服务 POST /fetch 的请求体一一对应。
type FetchRequest struct {
	URL      string `json:"url"`
	Timeout  int    `json:"timeout,omitempty"`  // 秒
	Proxy    string `json:"proxy,omitempty"`    // 出站代理（可选）
	MaxChars int    `json:"max_chars,omitempty"` // 返回正文 Markdown 上限
	Render   bool   `json:"render,omitempty"`   // JS 渲染（默认关闭）
}

// FetchResult 与抓取服务 POST /fetch 的成功响应一一对应。
type FetchResult struct {
	Success       bool   `json:"success"`
	URL           string `json:"url"`
	Status        int    `json:"status"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	SiteName      string `json:"site_name"`
	PublishedAt   string `json:"published_at"`
	Lang          string `json:"lang"`
	Markdown      string `json:"markdown"`
	Text          string `json:"text"`
	ContentLength int    `json:"content_length"`
	Extraction    string `json:"extraction"`
	FetchMethod   string `json:"fetch_method"`
	ElapsedMs     int    `json:"elapsed_ms"`
}

// fetchError 是抓取服务的错误响应体。
type fetchError struct {
	Success   bool   `json:"success"`
	Error     string `json:"error"`
	ErrorCode string `json:"error_code"`
}

// Client 是抓取微服务客户端。baseURL 为空表示未配置（调用方应走本地兜底）。
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

// NewClient 创建抓取服务客户端。timeout 是单次调用总超时（含抓取+抽取）。
func NewClient(baseURL, token string, timeout time.Duration) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// NewClientFromSettings 依据环境变量与显式配置值构建客户端；未配置时返回 nil。
// 环境变量 SCRAPER_SERVICE_URL / SCRAPER_SERVICE_TOKEN 优先于调用方传入的
// config.yaml 值，并兼容未被替换的 ${ENV} 占位符（视为未配置）。
// timeoutSec 为单次调用总超时（秒），<=0 时取默认 90s。
func NewClientFromSettings(cfgURL, cfgToken string, timeoutSec int) *Client {
	url := os.Getenv("SCRAPER_SERVICE_URL")
	token := os.Getenv("SCRAPER_SERVICE_TOKEN")
	if url == "" {
		url = cfgURL
	}
	if token == "" {
		token = cfgToken
	}
	timeout := 90 * time.Second
	if timeoutSec > 0 {
		timeout = time.Duration(timeoutSec) * time.Second
	}
	if strings.HasPrefix(url, "${") {
		url = ""
	}
	if strings.HasPrefix(token, "${") {
		token = ""
	}
	return NewClient(url, token, timeout)
}

// Available 报告抓取服务是否已配置。
func (c *Client) Available() bool {
	return c != nil && c.baseURL != ""
}

// OutboundProxyFor 复用现有出站代理基础设施（HTTP_PROXY/HTTPS_PROXY 环境变量），
// 按目标 scheme 选择代理传给抓取服务。
func OutboundProxyFor(rawURL string) string {
	if strings.HasPrefix(rawURL, "https://") {
		if p := firstNonEmpty(os.Getenv("HTTPS_PROXY"), os.Getenv("https_proxy")); p != "" {
			return p
		}
	} else if p := firstNonEmpty(os.Getenv("HTTP_PROXY"), os.Getenv("http_proxy")); p != "" {
		return p
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Fetch 调用抓取服务抓取并抽取网页正文。
// 返回的 error 已携带服务端 error_code 信息；调用方可据此决定兜底策略。
func (c *Client) Fetch(ctx context.Context, req *FetchRequest) (*FetchResult, error) {
	if !c.Available() {
		return nil, fmt.Errorf("scraper service not configured")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal fetch request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/fetch", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build fetch request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		httpReq.Header.Set("X-Scraper-Token", c.token)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("scraper request failed: %w", err)
	}
	defer resp.Body.Close()

	// 响应体上限 8MB：正文 Markdown 最大 50 万字符，留足余量。
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read scraper response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var fe fetchError
		if json.Unmarshal(raw, &fe) == nil && fe.Error != "" {
			return nil, fmt.Errorf("scraper error [%s]: %s", fe.ErrorCode, fe.Error)
		}
		return nil, fmt.Errorf("scraper returned HTTP %d", resp.StatusCode)
	}

	var result FetchResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode scraper response: %w", err)
	}
	if !result.Success {
		return nil, fmt.Errorf("scraper reported failure")
	}
	return &result, nil
}