package route

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	"zgia.net/book/internal/middleware"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

// 评论正文的最大长度（字符数）。
const commentMaxRunes = 2000

// commentViewer 读取当前登录用户及其评论管理权限。
// 发表评论由路由上的 comment_create 权限控制；
// 删除评论允许作者本人、管理员或拥有 comment_delete 权限的用户。
func commentViewer(c *gin.Context) (userID int64, canModerate bool, ok bool) {
	user, exists := middleware.CurrentUser(c)
	if !exists || user == nil || user.Id == 0 {
		return 0, false, false
	}

	return user.Id, user.HasPermission(db.PermissionCommentDelete), true
}

// ListChapterComments 返回某一章的全部评论（整章评论与段落评论）。
func ListChapterComments(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	chapterid := util.ParamInt64(c.Param("chapter_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	if chapterid <= 0 {
		Json404(c, fmt.Sprintf("Invalid chapter id: %d", chapterid))
		return
	}

	if chapter := ChapterExists(c, bookid, chapterid); chapter == nil {
		return
	}

	userID, canModerate, ok := commentViewer(c)
	if !ok {
		Json401(c, "Unauthorized")
		return
	}

	data, err := models.ListChapterComments(bookid, chapterid, userID, canModerate)
	if err != nil {
		Json500(c, fmt.Sprintf("List chapter(%d) comments: %s", chapterid, err.Error()))
		return
	}

	Json200(c, data)
}

// CreateChapterComment 给整章（paragraph=0）或某个段落（paragraph>=1）添加评论。
func CreateChapterComment(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	chapterid := util.ParamInt64(c.Param("chapter_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	if chapterid <= 0 {
		Json404(c, fmt.Sprintf("Invalid chapter id: %d", chapterid))
		return
	}

	if chapter := ChapterExists(c, bookid, chapterid); chapter == nil {
		return
	}

	userID, canModerate, ok := commentViewer(c)
	if !ok {
		Json401(c, "Unauthorized")
		return
	}

	paragraph := util.ParamInt(c.PostForm("paragraph"))
	if paragraph < 0 {
		Json400(c, "段落序号不正确")
		return
	}

	content := strings.TrimSpace(c.PostForm("content"))
	if content == "" {
		Json400(c, "评论内容不能为空")
		return
	}
	if len([]rune(content)) > commentMaxRunes {
		Json400(c, fmt.Sprintf("评论内容不能超过 %d 字", commentMaxRunes))
		return
	}

	// 段落评论：按章节正文的当前内容定位段落，并保存原文快照。
	// 段号规则与前端一致：按回车换行切分，从 1 开始；空行不能评论。
	quote := ""
	if paragraph > 0 {
		txt, err := db.QueryChapterContent(chapterid)
		if err != nil {
			Json500(c, fmt.Sprintf("Read chapter(%d) content: %s", chapterid, err.Error()))
			return
		}

		lines := db.SplitParagraphs(txt)
		if paragraph > len(lines) {
			Json400(c, "段落已不存在，请刷新页面后重试")
			return
		}

		quote = db.TrimQuote(lines[paragraph-1])
		if quote == "" {
			Json400(c, "空段落不能评论")
			return
		}
	}

	comment := &db.Comment{
		BookID:    bookid,
		ChapterID: chapterid,
		UserID:    userID,
		Paragraph: paragraph,
		Quote:     quote,
		Txt:       content,
	}

	if err := db.CreateComment(comment); err != nil {
		Json500(c, fmt.Sprintf("Create chapter(%d) comment: %s", chapterid, err.Error()))
		return
	}

	result, err := models.NewCommentResult(comment, userID, canModerate)
	if err != nil {
		Json500(c, fmt.Sprintf("Build chapter(%d) comment result: %s", chapterid, err.Error()))
		return
	}

	Json200(c, result)
}

// DeleteChapterComment 删除评论：评论作者本人、管理员或拥有删除权限的用户可以删除。
func DeleteChapterComment(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	chapterid := util.ParamInt64(c.Param("chapter_id"))
	commentid := util.ParamInt64(c.Param("comment_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	userID, canModerate, ok := commentViewer(c)
	if !ok {
		Json401(c, "Unauthorized")
		return
	}

	comment, err := db.QueryComment(commentid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query comment(%d): %s", commentid, err.Error()))
		return
	}

	if comment == nil || comment.BookID != bookid || comment.ChapterID != chapterid {
		Json404(c, fmt.Sprintf("Comment(%d) not found", commentid))
		return
	}

	if comment.UserID != userID && !canModerate {
		Json403(c, "只能删除自己的评论")
		return
	}

	if _, err := db.DeleteComment(comment.Id); err != nil {
		Json500(c, fmt.Sprintf("Delete comment(%d): %s", comment.Id, err.Error()))
		return
	}

	Json200(c, map[string]int64{"id": comment.Id})
}
