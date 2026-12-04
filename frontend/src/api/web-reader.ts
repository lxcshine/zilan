import { post } from '@/utils/request'

// 网页摘要（URL 阅读管线）返回结果，与后端 types.WebReaderResult 对应
export interface WebReaderResult {
  url: string
  title: string
  summary: string
  markdown: string
  content_length: number
  fetch_method: string
  extraction: string
  site_name?: string
  published_at?: string
  session_id?: string
  knowledge_id?: string
  model_id?: string
}

export interface WebReaderParams {
  url: string
  session_id?: string
  focus?: string
  model_id?: string
}

// 网页摘要：抓取 + 正文抽取 + LLM 摘要为同步长耗时请求（抓取最长 120s + 模型生成），
// 不受实例默认 30s 超时约束，单独放宽到 3 分钟。
export function summarizeWebPage(data: WebReaderParams) {
  return post<{ success: boolean; data: WebReaderResult }>(
    '/api/v1/web-reader/summarize',
    data,
    { timeout: 180000 },
  )
}