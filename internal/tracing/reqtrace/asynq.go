package reqtrace

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

// AsynqMiddleware 为每个后台任务开一条独立链路。
//
// 为什么需要：文档解析、多模态富化、摘要生成这些任务会执行大量数据库写入
// （chunk 批量落库、状态流转、span 心跳），却完全没有 HTTP 请求归属。没有
// 这层包装，这些 SQL 只会进全局聚合排行，看不到"某个解析任务到底写了多久、
// 哪条语句最慢"。包一层之后，每次任务执行就是一条可查的链路。
//
// 与 Langfuse 中间件的分工不变：Langfuse 管 LLM 语义，这里管耗时与 SQL。
// 两者可同时挂在 mux 上，互不干扰。
//
// 关闭追踪时是纯透传，零开销。
func AsynqMiddleware() asynq.MiddlewareFunc {
	return func(next asynq.Handler) asynq.Handler {
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
			cfg := GlobalConfig()
			store := GlobalStore()
			if cfg == nil || !cfg.Enabled || store == nil {
				return next.ProcessTask(ctx, task)
			}

			t := newTrace(cfg, store, KindTask)
			t.Name = "task." + task.Type()
			if taskID, ok := asynq.GetTaskID(ctx); ok {
				t.RequestID = taskID
			}
			if queue, ok := asynq.GetQueueName(ctx); ok {
				t.Path = queue
			}

			taskCtx := IntoContext(ctx, t)
			// 任务级 span 包住整个 handler，便于在链路里看清"任务体"的边界；
			// 其内部的 SQL 通过 ParentID 挂在这段下面。
			taskCtx, root := StartSpan(taskCtx, KindTask, "handle "+task.Type())
			if taskID, ok := asynq.GetTaskID(taskCtx); ok {
				root.SetAttr("task_id", taskID)
			}
			if retry, ok := asynq.GetRetryCount(taskCtx); ok {
				root.SetAttr("retry", retry)
			}
			root.SetAttr("payload_bytes", len(task.Payload()))
			if tid, ok := tenantIDFromCtx(taskCtx); ok {
				t.TenantID = tid
			}
			err := next.ProcessTask(taskCtx, task)

			root.EndWithError(err)
			if err != nil {
				t.mu.Lock()
				if t.Error == "" {
					t.Error = truncate(err.Error(), cfg.MaxErrorLen)
				}
				t.mu.Unlock()
			}
			t.Finish()
			return err
		})
	}
}

func tenantIDFromCtx(ctx context.Context) (uint64, bool) {
	return types.TenantIDFromContext(ctx)
}
