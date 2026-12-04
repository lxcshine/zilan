package web_scraper

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestClientFetchIntegration 验证 Go client 与抓取微服务的真实通信契约。
// 设置 ZILAN_SCRAPER_INTEGRATION=http://127.0.0.1:8000 启用（默认 skip）；
// 抓取服务需已在本机运行（scraper/app.py）。
func TestClientFetchIntegration(t *testing.T) {
	base := os.Getenv("ZILAN_SCRAPER_INTEGRATION")
	if base == "" {
		t.Skip("set ZILAN_SCRAPER_INTEGRATION=http://127.0.0.1:8000 to run")
	}
	c := NewClient(base, "", 60*time.Second)
	if !c.Available() {
		t.Fatal("client unavailable")
	}
	ctx := context.Background()

	// 1) 正常抓取
	res, err := c.Fetch(ctx, &FetchRequest{URL: "https://example.com", Timeout: 30, MaxChars: 10000})
	if err != nil {
		t.Fatalf("fetch example.com: %v", err)
	}
	if !res.Success || res.Title != "Example Domain" || res.Markdown == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.FetchMethod != "static" {
		t.Fatalf("fetch_method = %s, want static", res.FetchMethod)
	}

	// 2) SSRF 拦截（Python 侧纵深防御）
	_, err = c.Fetch(ctx, &FetchRequest{URL: "http://127.0.0.1:8080/"})
	if err == nil {
		t.Fatal("expected ssrf_blocked error, got nil")
	}
	if !strings.Contains(err.Error(), "ssrf_blocked") {
		t.Fatalf("expected ssrf_blocked in error, got: %v", err)
	}

	// 3) 抓取失败（不存在域名）
	_, err = c.Fetch(ctx, &FetchRequest{URL: "https://nonexistent-domain-zilan-test-98765.example-invalid/", Timeout: 10})
	if err == nil {
		t.Fatal("expected fetch error for bad domain, got nil")
	}
}
