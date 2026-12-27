package db

import (
	"context"
	"fmt"
)

const (
	ContentFormatText     = "text"
	ContentFormatMarkdown = "markdown"
)

func MigrateChapterContentFormat() error {
	return migrateContentFormat("chapter", "content_format")
}

func MigrateBookSummaryFormat() error {
	return migrateContentFormat("book", "summary_format")
}

// 表名和列名仅使用上面迁移函数中的固定值。
func migrateContentFormat(table, column string) error {
	exists, err := x.IsTableExist(table)
	if err != nil || !exists {
		return err
	}

	exists, err = x.Dialect().IsColumnExist(x.DB(), context.Background(), table, column)
	if err != nil || exists {
		return err
	}

	_, err = x.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s VARCHAR(8) NOT NULL DEFAULT 'text'", table, column))
	return err
}
