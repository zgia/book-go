package models

import (
	"time"

	"zgia.net/book/internal/db"
)

// CommentResult 是评论的接口表示。
// Paragraph 为 0 表示整章评论，大于 0 表示第 N 段（按回车换行切分，从 1 开始）。
type CommentResult struct {
	Id        int64     `json:"id"`
	BookId    int64     `json:"book_id"`
	ChapterId int64     `json:"chapter_id"`
	Paragraph int       `json:"paragraph"`
	Quote     string    `json:"quote"`
	Content   string    `json:"content"`
	UserId    int64     `json:"user_id"`
	Username  string    `json:"username"`
	Realname  string    `json:"realname"`
	Mine      bool      `json:"mine"`
	CanDelete bool      `json:"can_delete"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func commentResult(comment *db.Comment, user *db.User, viewerID int64, canModerate bool) *CommentResult {
	result := &CommentResult{
		Id:        comment.Id,
		BookId:    comment.BookID,
		ChapterId: comment.ChapterID,
		Paragraph: comment.Paragraph,
		Quote:     comment.Quote,
		Content:   comment.Txt,
		UserId:    comment.UserID,
		Mine:      comment.UserID == viewerID,
		CanDelete: comment.UserID == viewerID || canModerate,
		CreatedAt: comment.CreatedAt,
		UpdatedAt: comment.UpdatedAt,
	}

	if user != nil {
		result.Username = user.Username
		result.Realname = user.Realname
	}

	return result
}

// ListChapterComments 返回某一章的全部评论，并补上作者信息与当前用户的权限。
func ListChapterComments(bookid, chapterid, viewerID int64, canModerate bool) (map[string]any, error) {
	comments, err := db.QueryChapterComments(bookid, chapterid)
	if err != nil {
		return nil, err
	}

	ids := make([]int64, 0, len(comments))
	seen := make(map[int64]bool, len(comments))
	for _, comment := range comments {
		if !seen[comment.UserID] {
			seen[comment.UserID] = true
			ids = append(ids, comment.UserID)
		}
	}

	users, err := db.QueryUsersMap(ids)
	if err != nil {
		return nil, err
	}

	items := make([]*CommentResult, 0, len(comments))
	for _, comment := range comments {
		items = append(items, commentResult(comment, users[comment.UserID], viewerID, canModerate))
	}

	return map[string]any{
		"total": len(items),
		"items": items,
	}, nil
}

// NewCommentResult 把一条刚写入的评论转成接口表示。
func NewCommentResult(comment *db.Comment, viewerID int64, canModerate bool) (*CommentResult, error) {
	user, err := db.GetUserByID(comment.UserID)
	if err != nil {
		return nil, err
	}

	return commentResult(comment, user, viewerID, canModerate), nil
}
