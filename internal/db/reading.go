package db

import (
	"crypto/sha256"
	"fmt"

	"zgia.net/book/internal/conf"
)

// ReadingPosition tracks the last rendered paragraph of a chapter or volume.
// Paragraph -1 represents the beginning of the page.
type ReadingPosition struct {
	UserID     int64  `xorm:"pk" json:"-"`
	BookID     int64  `xorm:"pk" json:"-"`
	Kind       string `xorm:"varchar(8) notnull" json:"kind"`
	TargetID   int64  `xorm:"notnull" json:"id"`
	Paragraph  int    `xorm:"notnull" json:"paragraph"`
	ObservedAt int64  `xorm:"notnull" json:"observedAt"`
}

type ReadingBookmark struct {
	Id           int64  `xorm:"pk autoincr" json:"id"`
	UserID       int64  `xorm:"notnull unique(anchor)" json:"-"`
	BookID       int64  `xorm:"notnull unique(anchor)" json:"-"`
	ChapterID    int64  `xorm:"notnull unique(anchor)" json:"chapterId"`
	Paragraph    int    `xorm:"notnull unique(anchor)" json:"paragraph"`
	ExcerptHash  string `xorm:"char(64) notnull unique(anchor)" json:"-"`
	ChapterTitle string `xorm:"notnull" json:"chapterTitle"`
	Excerpt      string `xorm:"varchar(100) notnull" json:"excerpt"`
	IsRemoved    bool   `xorm:"notnull default false" json:"-"`
}

func MigrateReading() error {
	return x.Sync2(new(ReadingPosition), new(ReadingBookmark))
}

func QueryReadingPosition(userID, bookID int64) (*ReadingPosition, error) {
	var position ReadingPosition
	found, err := x.Where("user_id = ? AND book_id = ?", userID, bookID).Get(&position)
	if !found || err != nil {
		return nil, err
	}
	return &position, nil
}

func SaveReadingPosition(position ReadingPosition, onlyIfMissing bool) error {
	query := "INSERT INTO reading_position (user_id, book_id, kind, target_id, paragraph, observed_at) VALUES (?, ?, ?, ?, ?, ?) "
	if conf.UseSQLite {
		if onlyIfMissing {
			query += "ON CONFLICT (user_id, book_id) DO NOTHING"
		} else {
			query += `ON CONFLICT (user_id, book_id) DO UPDATE SET kind = excluded.kind,
				target_id = excluded.target_id, paragraph = excluded.paragraph, observed_at = excluded.observed_at
				WHERE excluded.observed_at > reading_position.observed_at`
		}
	} else if onlyIfMissing {
		query += "ON DUPLICATE KEY UPDATE observed_at = observed_at"
	} else {
		// MySQL evaluates assignments from left to right. Compare the old timestamp
		// in every assignment before updating it.
		query += `ON DUPLICATE KEY UPDATE kind = IF(VALUES(observed_at) > observed_at, VALUES(kind), kind),
			target_id = IF(VALUES(observed_at) > observed_at, VALUES(target_id), target_id),
			paragraph = IF(VALUES(observed_at) > observed_at, VALUES(paragraph), paragraph),
			observed_at = GREATEST(observed_at, VALUES(observed_at))`
	}
	_, err := x.Exec(query, position.UserID, position.BookID, position.Kind, position.TargetID, position.Paragraph, position.ObservedAt)
	return err
}

func QueryReadingBookmarks(userID, bookID int64) ([]ReadingBookmark, error) {
	bookmarks := make([]ReadingBookmark, 0)
	err := x.Where("user_id = ? AND book_id = ? AND is_removed = ?", userID, bookID, false).
		Desc("id").Find(&bookmarks)
	return bookmarks, err
}

func SaveReadingBookmark(bookmark ReadingBookmark, importing bool) error {
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(bookmark.Excerpt)))
	query := `INSERT INTO reading_bookmark
		(user_id, book_id, chapter_id, paragraph, excerpt_hash, chapter_title, excerpt)
		VALUES (?, ?, ?, ?, ?, ?, ?) `
	if conf.UseSQLite {
		query += "ON CONFLICT (user_id, book_id, chapter_id, paragraph, excerpt_hash) "
		if importing {
			query += "DO NOTHING"
		} else {
			query += "DO UPDATE SET is_removed = FALSE, chapter_title = excluded.chapter_title"
		}
	} else if importing {
		query += "ON DUPLICATE KEY UPDATE id = id"
	} else {
		query += "ON DUPLICATE KEY UPDATE is_removed = FALSE, chapter_title = VALUES(chapter_title)"
	}
	_, err := x.Exec(query, bookmark.UserID, bookmark.BookID, bookmark.ChapterID, bookmark.Paragraph, hash, bookmark.ChapterTitle, bookmark.Excerpt)
	return err
}

func RemoveReadingBookmark(userID, bookID, bookmarkID int64) error {
	// Keep a tombstone so a different browser cannot reimport a deleted bookmark.
	_, err := x.Exec("UPDATE reading_bookmark SET is_removed = ? WHERE id = ? AND user_id = ? AND book_id = ?", true, bookmarkID, userID, bookID)
	return err
}

func QueryReadingChapter(bookID, chapterID int64) (*Chapter, error) {
	chapter := &Chapter{Id: chapterID, BookID: bookID}
	found, err := x.Get(chapter)
	if !found || err != nil {
		return nil, err
	}
	return chapter, nil
}
