package route

import (
	"context"

	"github.com/gin-gonic/gin"
	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	"zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

// 单本生成只返回草稿，允许对已有简介的书重新生成。保存仍走 UpdateBook。
func GenerateBookSummary(c *gin.Context) {
	id := util.ParamInt64(c.Param("book_id"))
	if id <= 0 {
		Json404(c, "Book not found")
		return
	}
	book := BookExists(c, id)
	if book == nil {
		return
	}
	model, ok := conf.OllamaModel("qwen3.5-huihui:9b")
	if !ok {
		model, ok = conf.OllamaModel("")
		if !ok {
			Json400(c, "未配置可用的本机模型")
			return
		}
	}
	sample, err := db.QuerySummarySample(c.Request.Context(), id)
	if err != nil {
		Json500(c, "读取图书正文失败")
		return
	}
	if sample == "" {
		Json400(c, "正文不足 1000 字，无法生成简介")
		return
	}
	streamAssistant(c, func(ctx context.Context, emit func(models.ChapterReply)) error {
		text, err := models.GenerateBookSummary(ctx, model, book.Title, sample)
		if err == nil {
			emit(models.ChapterReply{Content: text})
		}
		return err
	})
}
