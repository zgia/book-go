package db

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChapterContentFormat(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Book)))
	book := &Book{Title: "图书"}
	_, err := x.Insert(book)
	require.NoError(t, err)

	// Simulate an existing database and chapter from before the migration.
	_, err = x.Exec("ALTER TABLE chapter DROP COLUMN content_format")
	require.NoError(t, err)
	_, err = x.Exec("INSERT INTO chapter (id, book_id, title, created_at, updated_at) VALUES (1, ?, '旧章节', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)", book.Id)
	require.NoError(t, err)
	require.NoError(t, MigrateChapterContentFormat())
	require.NoError(t, MigrateChapterContentFormat())

	current, err := QueryChapter(book.Id, 1, 0)
	require.NoError(t, err)
	require.Equal(t, ChapterFormatText, current["current"].(map[string]any)["content_format"])

	const markdown = "# 介绍\n\n- 一\n\n    缩进\n"
	chapter := &Chapter{BookID: book.Id, Title: "卷首", ContentFormat: ChapterFormatMarkdown}
	id, err := UpdateChapter(0, chapter, &Content{Txt: markdown})
	require.NoError(t, err)
	assertFormat := func(format string) {
		t.Helper()
		result, err := QueryChapter(book.Id, id, 0)
		require.NoError(t, err)
		current := result["current"].(map[string]any)
		require.Equal(t, format, current["content_format"])
		require.Equal(t, markdown, current["content"])
	}
	assertFormat(ChapterFormatMarkdown)

	// An old client can edit the content without sending the format.
	chapter = &Chapter{BookID: book.Id, Title: "介绍"}
	_, err = UpdateChapter(id, chapter, &Content{Txt: markdown})
	require.NoError(t, err)
	assertFormat(ChapterFormatMarkdown)

	items, err := QueryVolumeChapters(book.Id, 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, ChapterFormatMarkdown, items[0]["content_format"])

	chapter.ContentFormat = ChapterFormatText
	_, err = UpdateChapter(id, chapter, &Content{Txt: markdown})
	require.NoError(t, err)
	assertFormat(ChapterFormatText)
}
