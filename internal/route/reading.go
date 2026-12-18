package route

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	"zgia.net/book/internal/middleware"
	"zgia.net/book/internal/util"
)

func readingOwner(c *gin.Context) (userID, bookID int64, ok bool) {
	user, found := middleware.CurrentUser(c)
	if !found || user.Id <= 0 {
		Json401(c, "Unauthorized")
		return 0, 0, false
	}
	bookID = util.ParamInt64(c.Param("book_id"))
	if bookID <= 0 {
		Json404(c, "Book not found")
		return 0, 0, false
	}
	return user.Id, bookID, true
}

func GetBookReading(c *gin.Context) {
	userID, bookID, ok := readingOwner(c)
	if !ok || BookExists(c, bookID) == nil {
		return
	}
	position, err := db.QueryReadingPosition(userID, bookID)
	if err != nil {
		Json500(c, fmt.Sprintf("Read position: %v", err))
		return
	}
	bookmarks, err := db.QueryReadingBookmarks(userID, bookID)
	if err != nil {
		Json500(c, fmt.Sprintf("Read bookmarks: %v", err))
		return
	}
	Json200(c, gin.H{"position": position, "bookmarks": bookmarks})
}

func SetBookReadingPosition(c *gin.Context) {
	userID, bookID, ok := readingOwner(c)
	if !ok {
		return
	}
	kind := c.PostForm("kind")
	targetID := util.ParamInt64(c.PostForm("id"))
	paragraph, paragraphErr := strconv.ParseInt(c.PostForm("paragraph"), 10, 32)
	observedAt, timeErr := strconv.ParseInt(c.PostForm("observedAt"), 10, 64)
	if paragraphErr != nil || paragraph < -1 || timeErr != nil || observedAt < 0 || targetID <= 0 ||
		(kind != "chapter" && kind != "volume") {
		Json400(c, "Invalid reading position")
		return
	}
	if kind == "chapter" {
		chapter, err := db.QueryReadingChapter(bookID, targetID)
		if err != nil {
			Json500(c, fmt.Sprintf("Read chapter: %v", err))
			return
		}
		if chapter == nil {
			Json404(c, "Chapter not found")
			return
		}
	} else {
		volume, err := db.QueryVolume(targetID)
		if err != nil {
			Json500(c, fmt.Sprintf("Read volume: %v", err))
			return
		}
		if volume == nil || volume.BookID != bookID {
			Json404(c, "Volume not found")
			return
		}
	}
	if now := time.Now().UnixMilli(); observedAt > now {
		observedAt = now
	}
	importing := c.PostForm("importing") == "1"
	position := db.ReadingPosition{
		UserID: userID, BookID: bookID, Kind: kind, TargetID: targetID,
		Paragraph: int(paragraph), ObservedAt: observedAt,
	}
	if err := db.SaveReadingPosition(position, importing); err != nil {
		Json500(c, fmt.Sprintf("Save position: %v", err))
		return
	}
	Json200(c, nil)
}

func AddBookReadingBookmark(c *gin.Context) {
	userID, bookID, ok := readingOwner(c)
	if !ok {
		return
	}
	chapterID := util.ParamInt64(c.PostForm("chapterId"))
	paragraph, err := strconv.ParseInt(c.PostForm("paragraph"), 10, 32)
	excerpt := strings.TrimSpace(c.PostForm("excerpt"))
	if chapterID <= 0 || err != nil || paragraph < 0 || excerpt == "" || utf8.RuneCountInString(excerpt) > 100 {
		Json400(c, "Invalid bookmark")
		return
	}
	chapter, err := db.QueryReadingChapter(bookID, chapterID)
	if err != nil {
		Json500(c, fmt.Sprintf("Read chapter: %v", err))
		return
	}
	if chapter == nil {
		Json404(c, "Chapter not found")
		return
	}
	bookmark := db.ReadingBookmark{
		UserID: userID, BookID: bookID, ChapterID: chapterID, ChapterTitle: chapter.Title,
		Paragraph: int(paragraph), Excerpt: excerpt,
	}
	if err := db.SaveReadingBookmark(bookmark, c.PostForm("importing") == "1"); err != nil {
		Json500(c, fmt.Sprintf("Save bookmark: %v", err))
		return
	}
	Json200(c, nil)
}

func DeleteBookReadingBookmark(c *gin.Context) {
	userID, bookID, ok := readingOwner(c)
	if !ok {
		return
	}
	bookmarkID := util.ParamInt64(c.Param("bookmark_id"))
	if bookmarkID <= 0 {
		Json404(c, "Bookmark not found")
		return
	}
	if err := db.RemoveReadingBookmark(userID, bookID, bookmarkID); err != nil {
		Json500(c, fmt.Sprintf("Remove bookmark: %v", err))
		return
	}
	Json200(c, nil)
}
