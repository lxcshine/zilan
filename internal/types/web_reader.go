package types

// WebReaderRequest 是"网页摘要"（URL 阅读管线）的入参。
// 流程：SSRF 校验 → Scrapling 抓取服务抓取+正文抽取 → 内置 LLM 摘要 →
// 可选把正文写入会话临时知识库并持久化问答消息，供后续追问引用。
type WebReaderRequest struct {
	// URL 待阅读的网页地址（必填，http/https）
	URL string `json:"url" binding:"required"`
	// SessionID 可选：传入时把正文入临时知识库并持久化问答消息，支持会话内追问
	SessionID string `json:"session_id"`
	// Focus 可选：用户希望摘要重点关注的问题/角度
	Focus string `json:"focus"`
	// ModelID 可选：指定摘要使用的 KnowledgeQA 模型；缺省用租户首个可用对话模型
	ModelID string `json:"model_id"`
}

// WebReaderResult 是"网页摘要"的返回结果。
type WebReaderResult struct {
	// URL 最终抓取的地址（可能经过重定向）
	URL string `json:"url"`
	// Title 网页标题
	Title string `json:"title"`
	// Summary LLM 生成的摘要（Markdown）
	Summary string `json:"summary"`
	// Markdown 抽取出的正文 Markdown（截断后），供前端展示原文
	Markdown string `json:"markdown"`
	// ContentLength 正文 Markdown 字符数（截断前）
	ContentLength int `json:"content_length"`
	// FetchMethod 抓取方式：scrapling / local_fallback
	FetchMethod string `json:"fetch_method"`
	// Extraction 正文抽取方式：readability / fallback_body
	Extraction string `json:"extraction"`
	// SiteName 站点名（og:site_name，可空）
	SiteName string `json:"site_name,omitempty"`
	// PublishedAt 网页发布时间（可空）
	PublishedAt string `json:"published_at,omitempty"`
	// SessionID 绑定的会话 ID（入参带 session_id 时回传）
	SessionID string `json:"session_id,omitempty"`
	// KnowledgeID 正文写入临时知识库后的知识条目 ID（入库成功时回传）
	KnowledgeID string `json:"knowledge_id,omitempty"`
	// ModelID 实际使用的摘要模型 ID
	ModelID string `json:"model_id,omitempty"`
}