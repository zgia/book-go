package db

import (
	"context"
	"fmt"
	"time"

	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/util"
)

const (
	ChapterFormatText     = "text"
	ChapterFormatMarkdown = "markdown"
)

type Chapter struct {
	Id            int64 `xorm:"pk autoincr"`
	BookID        int64 `xorm:"notnull default 0"`
	VolumeID      int64 `xorm:"notnull default 0"`
	WordCount     int64 `xorm:"notnull default 0"`
	Title         string
	ContentFormat string    `json:"content_format,omitempty" xorm:"varchar(8) notnull default 'text'"`
	CreatedAt     time.Time `xorm:"created notnull"`
	UpdatedAt     time.Time `xorm:"updated notnull"`
	DeletedAt     time.Time `xorm:"deleted null"`
}

func MigrateChapterContentFormat() error {
	exists, err := x.IsTableExist(new(Chapter))
	if err != nil || !exists {
		return err
	}

	exists, err = x.Dialect().IsColumnExist(x.DB(), context.Background(), "chapter", "content_format")
	if err != nil || exists {
		return err
	}

	_, err = x.Exec("ALTER TABLE chapter ADD COLUMN content_format VARCHAR(8) NOT NULL DEFAULT 'text'")
	return err
}

type Content struct {
	ChapterID int64 `xorm:"pk autoincr"`
	Txt       string
}

func (b *Chapter) String() string {
	return fmt.Sprintf("Chapter: %v, book_id: %d, volume_id: %d", b.Title, b.BookID, b.VolumeID)
}

// CountChapters returns number of chapters.
func CountChapters() (int64, error) {
	count, err := x.Count(new(Chapter))
	return count, err
}

// ListChapters returns number of chapters in given page.
func QueryChapters(bookid int64) ([]*Chapter, error) {
	var chapters []*Chapter

	return chapters, x.Where("book_id=?", bookid).Asc("id").Find(&chapters)
}

// QueryChapter gets a chapter
func QueryChapter(bookid, chapterid int64, next int) (map[string]any, error) {
	chapter := &Chapter{
		Id:     chapterid,
		BookID: bookid,
	}

	has, err := x.Get(chapter)

	if err != nil {
		return nil, err
	}

	if !has {
		return nil, nil
	}

	log.Infof("QueryChapter: %#v", chapter)

	current := map[string]any{
		"id":             chapter.Id,
		"title":          chapter.Title,
		"created_at":     chapter.CreatedAt,
		"content_format": chapter.ContentFormat,
	}

	// 卷
	if chapter.VolumeID != 0 {
		volume := &Volume{Id: chapter.VolumeID}
		if has, err = x.Get(volume); has && err == nil {
			current["volumeTitle"] = volume.Title
			current["volume_id"] = volume.Id
		}
	}

	// 正文
	content := &Content{ChapterID: chapter.Id}
	if has, err = x.Get(content); has && err == nil {
		current["content"] = content.Txt
	}

	data := map[string]any{}

	data["current"] = current

	// 前一篇，后一篇，用于阅读时翻页
	if next != 0 {
		prev, following := &Chapter{}, &Chapter{}
		hasPrev, err := x.Where("id<? AND book_id=? AND volume_id=?", chapterid, bookid, chapter.VolumeID).Desc("id").Get(prev)
		if err != nil {
			return nil, err
		}
		hasNext, err := x.Where("id>? AND book_id=? AND volume_id=?", chapterid, bookid, chapter.VolumeID).Asc("id").Get(following)
		if err != nil {
			return nil, err
		}
		if chapter.VolumeID != 0 && (!hasPrev || !hasNext) {
			// 到卷首或卷末才查相邻卷，跳过尚未录入章节的卷。
			var volumes []*Volume
			err = x.Where("book_id=? AND id IN (SELECT volume_id FROM chapter WHERE book_id=? AND deleted_at IS NULL)", bookid, bookid).
				Cols("id").OrderBy(volumeOrder).Find(&volumes)
			if err != nil {
				return nil, err
			}
			prevID, nextID := util.GetPrevNextId(volumes, chapter.VolumeID)
			if !hasPrev && prevID != 0 {
				hasPrev, err = x.Where("book_id=? AND volume_id=?", bookid, prevID).Desc("id").Get(prev)
				if err != nil {
					return nil, err
				}
			}
			if !hasNext && nextID != 0 {
				hasNext, err = x.Where("book_id=? AND volume_id=?", bookid, nextID).Asc("id").Get(following)
				if err != nil {
					return nil, err
				}
			}
		}
		if hasPrev {
			data["prev"] = map[string]any{"id": prev.Id, "title": prev.Title}
		}
		if hasNext {
			data["next"] = map[string]any{"id": following.Id, "title": following.Title}
		}
	}

	return data, nil
}

// QueryChapterContent 返回章节正文；章节没有正文时返回空字符串。
func QueryChapterContent(chapterid int64) (string, error) {
	content := &Content{ChapterID: chapterid}

	has, err := x.Get(content)
	if err != nil {
		return "", err
	}
	if !has {
		return "", nil
	}

	return content.Txt, nil
}

// UpdateChapter updates/creates a chapter
func UpdateChapter(chapterid int64, chapter *Chapter, content *Content) (int64, error) {
	var err error

	sess := x.NewSession()
	defer sess.Close()

	if err = sess.Begin(); err != nil {
		return 0, err
	}

	cols := "word_count"
	book := &Book{}

	if chapterid == 0 {
		if chapter.ContentFormat == "" {
			chapter.ContentFormat = ChapterFormatText
		}
		_, err = sess.Insert(chapter)
		if err != nil {
			sess.Rollback()
			return 0, err
		}

		content.ChapterID = chapter.Id
		// content 表没有主键约束（真实库即为 chapterid BIGINT + txt TEXT），
		// xorm 在 Insert 后会把 ChapterID 回填成 content 表的隐式 rowid，
		// 所以先存一份真正的章 id 给索引用。
		newChapterID := content.ChapterID
		_, err = sess.Insert(content)
		if err != nil {
			sess.Rollback()
			return 0, err
		}

		// 同步正文索引；索引只是加速层，失败时告警但不阻断章节保存。
		if err = ftsUpsert(sess, newChapterID, content.Txt); err != nil {
			log.Warnf("写入章 %d 的正文索引失败：%v", newChapterID, err)
		}

		// 最新章节
		book.Latest = chapter.Title
		cols = "latest," + cols

		chapterid = chapter.Id
	} else {
		// 更新正文前先取旧内容：contentless 索引删除时必须提供原始 gram 文本。
		old := &Content{ChapterID: chapterid}
		if has, gerr := sess.Get(old); gerr != nil {
			log.Warnf("读取章 %d 的旧正文失败（索引可能残留）：%v", chapterid, gerr)
		} else if has {
			if err = ftsRemove(sess, chapterid, old.Txt); err != nil {
				log.Warnf("清理章 %d 的旧正文索引失败：%v", chapterid, err)
			}
		}

		if _, err = sess.ID(chapterid).Update(chapter); err != nil {
			sess.Rollback()
			return 0, err
		}

		_, err = sess.Update(content, &Content{ChapterID: chapterid})
		if err != nil {
			sess.Rollback()
			return 0, err
		}

		if err = ftsUpsert(sess, chapterid, content.Txt); err != nil {
			log.Warnf("更新章 %d 的正文索引失败：%v", chapterid, err)
		}
	}

	// 更新Book字数
	total, err := sess.Where("book_id=?", chapter.BookID).SumInt(new(Chapter), "word_count")
	if err != nil {
		sess.Rollback()
		return 0, err
	}
	book.WordCount = total

	if _, err = sess.ID(chapter.BookID).Cols(cols).Update(book); err != nil {
		sess.Rollback()
		return 0, err
	}

	if err = sess.Commit(); err != nil {
		sess.Rollback()
		return 0, err
	}

	return chapterid, nil
}

// DeleteChapter deletes a Chapter
func DeleteChapter(chapterid int64) (int64, error) {
	return x.Delete(Chapter{Id: chapterid})
}
