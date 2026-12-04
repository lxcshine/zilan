package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
)

// WebReaderHandler 网页阅读（网页摘要）HTTP 入口。
type WebReaderHandler struct {
	service *service.WebReaderService
}

// NewWebReaderHandler 创建网页阅读 handler。
func NewWebReaderHandler(svc *service.WebReaderService) *WebReaderHandler {
	return &WebReaderHandler{service: svc}
}

// Summarize godoc
// @Summary      网页摘要（URL 阅读管线）
// @Description  抓取网页正文（Scrapling 抓取服务，本地兜底）并用内置 LLM 生成摘要；
// @Description  传 session_id 时把正文写入会话临时知识库并持久化问答消息，支持后续追问。
// @Tags         网页阅读
// @Accept       json
// @Produce      json
// @Param        request  body  types.WebReaderRequest  true  "网页阅读请求"
// @Success      200  {object}  map[string]interface{}
// @Security     Bearer
// @Router       /web-reader/summarize [post]
func (h *WebReaderHandler) Summarize(c *gin.Context) {
	var req types.WebReaderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("请求参数无效：url 必填"))
		return
	}

	result, err := h.service.Summarize(c.Request.Context(), &req)
	if err != nil {
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			c.Error(appErr)
		} else {
			c.Error(apperrors.NewInternalServerError(err.Error()))
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}