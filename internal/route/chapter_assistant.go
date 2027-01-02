package route

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	"zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

func AskChapter(c *gin.Context) {
	bookID := util.ParamInt64(c.Param("book_id"))
	chapterID := util.ParamInt64(c.Param("chapter_id"))
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	prompt := strings.TrimSpace(c.PostForm("prompt"))
	if prompt == "" || utf8.RuneCountInString(prompt) > 2000 {
		Json400(c, "请输入 1 至 2000 字的问题")
		return
	}
	model, ok := conf.OllamaModel(strings.TrimSpace(c.PostForm("model")))
	if !ok {
		Json400(c, "所选模型不可用，请刷新页面后重试")
		return
	}
	if bookID <= 0 || chapterID <= 0 {
		Json404(c, "Chapter not found")
		return
	}
	if BookExists(c, bookID) == nil {
		return
	}
	chapter, err := db.QueryReadingChapter(bookID, chapterID)
	if err != nil {
		Json500(c, "读取章节失败")
		return
	}
	if chapter == nil {
		Json404(c, "Chapter not found")
		return
	}
	content, err := db.QueryChapterContent(chapterID)
	if err != nil {
		Json500(c, "读取正文失败")
		return
	}
	if strings.TrimSpace(content) == "" {
		Json400(c, "本章没有正文")
		return
	}
	streamAssistant(c, func(ctx context.Context, emit func(models.ChapterReply)) error {
		return models.AskChapter(ctx, model, chapter.Title, content, prompt, emit)
	})
}

func streamAssistant(c *gin.Context, run func(context.Context, func(models.ChapterReply)) error) {
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	// 只为流式响应续期，覆盖服务器默认的 10 秒写超时。
	controller := http.NewResponseController(c.Writer)
	encoder := json.NewEncoder(c.Writer)
	send := func(event any) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(time.Minute))
		if encoder.Encode(event) != nil {
			return false
		}
		c.Writer.Flush()
		return true
	}
	if !send(gin.H{}) {
		return
	}

	replies := make(chan models.ChapterReply)
	finished := make(chan error, 1)
	go func() {
		finished <- run(ctx, func(reply models.ChapterReply) {
			select {
			case replies <- reply:
			case <-ctx.Done():
			}
		})
	}()

	// 模型加载和长章节预处理期间也保持反向代理连接活跃。
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !send(gin.H{}) {
				return
			}
		case reply := <-replies:
			if !send(reply) {
				return
			}
		case err := <-finished:
			switch err {
			case nil:
				send(gin.H{"done": true})
			case models.ErrModelUnavailable:
				send(gin.H{"error": "unavailable"})
			case models.ErrInvalidSummary:
				send(gin.H{"error": "invalid_summary"})
			case models.ErrModelLength:
				send(gin.H{"error": "length"})
			default:
				send(gin.H{"error": "interrupted"})
			}
			return
		}
	}
}
