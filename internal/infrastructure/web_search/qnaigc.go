package web_search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// defaultQnaigcSearchURL 是七牛云 AI 推理服务的「全网搜索 API」地址（底层为百度搜索）。
	// 硬编码，不允许租户自定义，避免 SSRF。
	defaultQnaigcSearchURL = "https://api.qnaigc.com/v1/search/web"
	defaultQnaigcTimeout   = 15 * time.Second
	defaultQnaigcResults   = 5
	maxQnaigcResults       = 50
)

// QnaigcProvider implements web search using Qiniu AI (qnaigc) web search API.
type QnaigcProvider struct {
	client  *http.Client
	baseURL string
	apiKey  string
}

// NewQnaigcProvider creates a new Qiniu AI web search provider from parameters.
func NewQnaigcProvider(params types.WebSearchProviderParameters) (interfaces.WebSearchProvider, error) {
	if params.APIKey == "" {
		return nil, fmt.Errorf("API key is required for Qiniu AI provider")
	}
	client, err := NewSearchHTTPClient(defaultQnaigcTimeout, params.ProxyURL)
	if err != nil {
		return nil, err
	}
	return &QnaigcProvider{
		client:  client,
		baseURL: defaultQnaigcSearchURL,
		apiKey:  params.APIKey,
	}, nil
}

// Name returns the provider name.
func (p *QnaigcProvider) Name() string {
	return "qnaigc"
}

// Search performs a web search using Qiniu AI web search API.
func (p *QnaigcProvider) Search(
	ctx context.Context,
	query string,
	maxResults int,
	includeDate bool,
) ([]*types.WebSearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("query is empty")
	}
	if maxResults <= 0 {
		maxResults = defaultQnaigcResults
	}
	if maxResults > maxQnaigcResults {
		maxResults = maxQnaigcResults
	}

	logger.Infof(ctx, "[WebSearch][Qnaigc] query=%q maxResults=%d url=%s", query, maxResults, p.baseURL)

	reqBody := qnaigcSearchRequest{
		Query:      query,
		MaxResults: maxResults,
		SearchType: "web",
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", p.baseURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		preview := readErrorPreview(resp.Body)
		logger.Warnf(ctx, "[WebSearch][Qnaigc] API returned status %d: %s", resp.StatusCode, preview)
		return nil, fmt.Errorf("qnaigc API returned status %d: %s", resp.StatusCode, preview)
	}

	respBody, err := readCapped(resp.Body, maxJSONResponseBytes())
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var respData qnaigcSearchResponse
	if err := json.Unmarshal(respBody, &respData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	if !respData.Success {
		msg := respData.Message
		if msg == "" {
			msg = "unknown error"
		}
		return nil, fmt.Errorf("qnaigc search failed: %s", msg)
	}

	results := make([]*types.WebSearchResult, 0, len(respData.Data.Results))
	for _, item := range respData.Data.Results {
		result := &types.WebSearchResult{
			Title:   item.Title,
			URL:     item.URL,
			Snippet: item.Content,
			Source:  "qnaigc",
		}
		if includeDate && item.Date != "" {
			if t, err := time.ParseInLocation("2006-01-02 15:04:05", item.Date, time.Local); err == nil {
				result.PublishedAt = &t
			}
		}
		results = append(results, result)
	}
	logger.Infof(ctx, "[WebSearch][Qnaigc] returned %d results", len(results))
	return results, nil
}

// qnaigcSearchRequest defines the request body for Qiniu AI web search API.
type qnaigcSearchRequest struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
	SearchType string `json:"search_type"`
}

// qnaigcSearchResponse defines the response structure for Qiniu AI web search API.
type qnaigcSearchResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Query   string `json:"query"`
		Results []struct {
			Title   string  `json:"title"`
			URL     string  `json:"url"`
			Content string  `json:"content"`
			Date    string  `json:"date"`
			Source  string  `json:"source"`
			Score   float64 `json:"score"`
		} `json:"results"`
		Total     int    `json:"total"`
		RequestID string `json:"request_id"`
	} `json:"data"`
}
