package route

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

func SearchBooks(c *gin.Context) {
	words := c.Query("q")
	bookid := util.ParamInt64(c.Query("book_id"))

	books, err := models.SearchBooks(words, bookid)
	if err != nil {
		Json500(c, fmt.Sprintf("Search books: %s", err.Error()))
		return
	}

	Json200(c, books)
}

func ListBooks(c *gin.Context) {
	page := util.PageNum(c.Query("p"))
	words := c.Query("q")
	searchMode := c.Query("sm")
	// 排序字段
	orderby := c.Query("ob")
	// 'descending' | 'ascending' | null
	direction := c.Query("dt")
	// 5 | 5,4,3
	rate := c.Query("rate")

	books, err := models.ListBooks(page, words, searchMode, orderby, direction, rate)

	if err != nil {
		Json500(c, "List books: "+err.Error())
		return
	}

	Json200(c, books)
}

func GetBooksSize(c *gin.Context) {
	result, err := models.GetBooksSize()
	if err != nil {
		Json500(c, fmt.Sprintf("Get books size: %s", err.Error()))
		return
	}

	Json200(c, result)
}

func BookExists(c *gin.Context, bookid int64) *db.Book {
	book, err := db.QueryBook(bookid)

	if err != nil {
		Json500(c, fmt.Sprintf("Query book(%d): %s", bookid, err.Error()))
		return nil
	}

	if book == nil {
		Json404(c, fmt.Sprintf("Book(%d) not found", bookid))
		return nil
	}

	return book
}

func GetBook(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	Json200(c, models.GetBook(book))
}

// DownloadBook downloads book to plain text file
func DownloadBook(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	chapters, err := db.QueryAllChapters(bookid)
	if err != nil {
		Json500(c, fmt.Sprintf("Download book(%d): %s", bookid, err.Error()))
		return
	}

	fpath := models.WriteToFile(book, chapters)

	filesize := 0
	if fs, err := os.Stat(fpath); err == nil {
		filesize = int(fs.Size())
	}

	// 下载后，删除临时文件
	defer func() {
		if err := os.RemoveAll(filepath.Dir(fpath)); err != nil {
			log.Errorf(fmt.Sprintf("Remove file(%s) for book(%d) error, %s", fpath, book.Id, err.Error()))
		}
	}()

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filepath.Base(fpath)))
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Cache-Control", "no-cache")
	c.Header("Expires", "0")
	c.Header("Pragma", "public")
	c.Header("Content-Length", fmt.Sprintf("%d", filesize))

	c.File(fpath)
}

// FinishBook finishes the book
func FinishBook(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		Json500(c, fmt.Sprintf("Finish the book(%d): not exist.", bookid))
		return
	}

	if book.IsFinished == 1 {
		Json200(c, models.GetBook(book))
		return
	}

	book.IsFinished = 1
	_, err := db.UpdateBook(book, bookid)
	if err != nil {
		Json500(c, fmt.Sprintf("Finish the book(%v): %s", book.Title, err.Error()))
		return
	}

	Json200(c, models.GetBook(book))
}

func UpdateBook(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	summaryFormat, provided := c.GetPostForm("summary_format")
	if provided && summaryFormat != db.ContentFormatText && summaryFormat != db.ContentFormatMarkdown {
		Json400(c, "Invalid book summary_format")
		return
	}

	book := &db.Book{
		CategoryID:    util.ParamInt64(c.PostForm("category_id")),
		Title:         c.PostForm("title"),
		Author:        c.PostForm("author"),
		Alias:         c.PostForm("alias"),
		Summary:       c.PostForm("summary"),
		SummaryFormat: summaryFormat,
		Source:        c.PostForm("source"),
		Rate:          util.ParamInt64(c.PostForm("rate")),
	}

	// 给图书评分，独立的功能，且只传输了参数 rate
	if book.Rate != 0 && book.Title == "" {
		old, _ := db.QueryBook(bookid)
		old.Rate = book.Rate
		book = old
	}

	bookid, err := db.UpdateBook(book, bookid)
	if err != nil {
		Json500(c, fmt.Sprintf("Update book(%v): %s", book.Title, err.Error()))
		return
	}
	book.Id = bookid

	// 请求体只包含编辑表单的字段（没有 word_count 等派生值），
	// 重新从库里取一次，保证返回给前端的是真实、完整的图书数据。
	if updated, qerr := db.QueryBook(bookid); qerr == nil && updated != nil {
		book = updated
	}

	Json200(c, models.GetBook(book))
}

func DeleteBook(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	_, err := db.DeleteBook(bookid)

	if err != nil {
		Json500(c, fmt.Sprintf("Delete Book(%d): %s", bookid, err.Error()))
		return
	}

	// 图书删除后，顺带清掉它的封面及其所有卷的封面文件
	models.RemoveBookCovers(bookid)

	Json200(c, map[string]int64{"Id": bookid})
}
