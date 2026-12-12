package db

import (
	"fmt"
	"strings"
	"time"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

// 评论引用的段落快照最大长度（字符数）。段落通常很短，截断只用于极长的行。
const commentQuoteMaxRunes = 300

// Comment 是读者对章节或章节内某个段落的评论。
//
//	Paragraph == 0 表示针对整章的评论；
//	Paragraph > 0  表示按换行切分后的段号，从 1 开始。
//
// Quote 是发表评论时该段落的原文快照：章节正文被编辑后，
// 仍能展示评论当时针对的原文。
type Comment struct {
	Id        int64     `xorm:"pk autoincr"`
	BookID    int64     `xorm:"notnull default 0 index"`
	ChapterID int64     `xorm:"notnull default 0 index"`
	UserID    int64     `xorm:"notnull default 0 index"`
	Paragraph int       `xorm:"notnull default 0"`
	Quote     string    `xorm:"notnull default ''"`
	Txt       string    `xorm:"notnull"`
	CreatedAt time.Time `xorm:"created notnull"`
	UpdatedAt time.Time `xorm:"updated notnull"`
	DeletedAt time.Time `xorm:"deleted null"`
}

func (c *Comment) String() string {
	return fmt.Sprintf("Comment: %d, book_id: %d, chapter_id: %d, paragraph: %d", c.Id, c.BookID, c.ChapterID, c.Paragraph)
}

// SplitParagraphs 把章节正文按回车换行切分为段落。
// 与前端展示保持一致：段号从 1 开始，空行也占一个段号。
func SplitParagraphs(txt string) []string {
	txt = strings.ReplaceAll(txt, "\r\n", "\n")
	txt = strings.ReplaceAll(txt, "\r", "\n")

	return strings.Split(txt, "\n")
}

// TrimQuote 返回用于保存的段落快照，去掉首尾空白并限制长度。
func TrimQuote(txt string) string {
	quote := strings.TrimSpace(txt)
	runes := []rune(quote)
	if len(runes) > commentQuoteMaxRunes {
		quote = string(runes[:commentQuoteMaxRunes])
	}

	return quote
}

// QueryChapterComments 查询某一章的全部有效评论，整章评论在前，段落评论按段号排序。
func QueryChapterComments(bookid, chapterid int64) ([]*Comment, error) {
	comments := make([]*Comment, 0)

	return comments, x.Where("book_id = ? AND chapter_id = ?", bookid, chapterid).
		Asc("paragraph").Asc("id").Find(&comments)
}

// QueryComment 按主键查询一条未删除的评论，不存在时返回 (nil, nil)。
func QueryComment(id int64) (*Comment, error) {
	comment := &Comment{Id: id}
	has, err := x.Get(comment)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}

	return comment, nil
}

// CreateComment 保存一条新评论。
func CreateComment(comment *Comment) error {
	_, err := x.Insert(comment)
	return err
}

// DeleteComment 软删除一条评论。
func DeleteComment(id int64) (int64, error) {
	return x.ID(id).Delete(new(Comment))
}

// QueryUsersMap 批量读取用户，用于给评论补上作者名字；已删除的用户不会出现。
func QueryUsersMap(ids []int64) (map[int64]*User, error) {
	users := make(map[int64]*User)
	if len(ids) == 0 {
		return users, nil
	}

	list := make([]*User, 0, len(ids))
	if err := x.In("id", ids).Find(&list); err != nil {
		return nil, err
	}
	for _, user := range list {
		users[user.Id] = user
	}

	return users, nil
}

// MigrateComment 为旧库创建 comment 表（新库按 book.sql 建表，无需处理）。
// 只做一次性的向前兼容：表不存在时创建，已存在时直接跳过。
func MigrateComment() error {
	exists, err := x.IsTableExist(new(Comment))
	if err != nil || exists {
		return err
	}

	ddl := []string{}
	if conf.UseSQLite {
		ddl = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`comment`" + ` (
				` + "`id`" + ` INTEGER PRIMARY KEY AUTOINCREMENT,
				` + "`book_id`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`chapter_id`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`user_id`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`paragraph`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`quote`" + ` VARCHAR(300) NOT NULL DEFAULT '',
				` + "`txt`" + ` TEXT NULL,
				` + "`created_at`" + ` DATETIME NOT NULL DEFAULT (datetime('now', 'localtime')),
				` + "`updated_at`" + ` DATETIME NOT NULL DEFAULT (datetime('now', 'localtime')),
				` + "`deleted_at`" + ` DATETIME DEFAULT NULL
			)`,
			"CREATE INDEX IF NOT EXISTS `idx_comment_chapter` ON `comment` (`chapter_id`)",
			"CREATE INDEX IF NOT EXISTS `idx_comment_book` ON `comment` (`book_id`)",
			"CREATE INDEX IF NOT EXISTS `idx_comment_user` ON `comment` (`user_id`)",
			`CREATE TRIGGER IF NOT EXISTS ` + "`trg_comment_updated_at`" + `
				AFTER UPDATE ON ` + "`comment`" + ` FOR EACH ROW
				WHEN NEW.` + "`updated_at`" + ` IS OLD.` + "`updated_at`" + `
				BEGIN
					UPDATE ` + "`comment`" + ` SET ` + "`updated_at`" + ` = datetime('now', 'localtime') WHERE ` + "`id`" + ` = NEW.` + "`id`" + `;
				END`,
		}
	} else {
		ddl = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`comment`" + ` (
				` + "`id`" + ` BIGINT NOT NULL AUTO_INCREMENT,
				` + "`book_id`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`chapter_id`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`user_id`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`paragraph`" + ` INT NOT NULL DEFAULT 0,
				` + "`quote`" + ` VARCHAR(300) NOT NULL DEFAULT '',
				` + "`txt`" + ` TEXT NULL,
				` + "`created_at`" + ` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
				` + "`updated_at`" + ` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
				` + "`deleted_at`" + ` DATETIME NULL DEFAULT NULL,
				PRIMARY KEY (` + "`id`" + `),
				KEY ` + "`idx_comment_chapter`" + ` (` + "`chapter_id`" + `),
				KEY ` + "`idx_comment_book`" + ` (` + "`book_id`" + `),
				KEY ` + "`idx_comment_user`" + ` (` + "`user_id`" + `)
			) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci`,
		}
	}

	for _, stmt := range ddl {
		if _, err := x.Exec(stmt); err != nil {
			return fmt.Errorf("create comment table: %w", err)
		}
	}

	log.Infof("数据库迁移：已创建 comment 表")

	return nil
}
