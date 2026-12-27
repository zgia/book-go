package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

func TestBookListLatestVolume(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Book), new(Author), new(Volume)))
	_, err := x.Insert(
		&Book{Id: 1, Title: "单卷", Latest: "后记"},
		&Book{Id: 2, Title: "多卷", Latest: "后记"},
		&Book{Id: 3, Title: "完本", Latest: "后记", IsFinished: 1},
		&Book{Id: 4, Title: "已删除图书", Latest: "后记"},
		&Volume{Id: 1, BookID: 1, Title: "自定义卷名"},
		&Volume{Id: 2, BookID: 1, Title: "已删除卷"},
		&Volume{Id: 3, BookID: 2, Title: "第一卷"},
		&Volume{Id: 4, BookID: 2, Title: "第二卷"},
		&Volume{Id: 5, BookID: 2, Title: "空卷"},
		&Volume{Id: 6, BookID: 3, Title: "上卷"},
		&Volume{Id: 7, BookID: 3, Title: "下卷"},
		&Chapter{Id: 1, BookID: 1, VolumeID: 1, Title: "后记"},
		&Chapter{Id: 2, BookID: 2, VolumeID: 3, Title: "后记"},
		&Chapter{Id: 3, BookID: 2, VolumeID: 4, Title: "后记"},
		&Chapter{Id: 4, BookID: 2, VolumeID: 3, Title: "后记"},
		&Chapter{Id: 5, BookID: 3, VolumeID: 7, Title: "后记"},
	)
	require.NoError(t, err)
	_, err = x.ID(2).Delete(new(Volume))
	require.NoError(t, err)
	_, err = x.ID(4).Delete(new(Chapter))
	require.NoError(t, err)
	_, err = x.ID(4).Delete(new(Book))
	require.NoError(t, err)

	books, err := QueryBooks(1, "", "", "id", "ascending", "")
	require.NoError(t, err)
	require.Len(t, books, 3)
	require.Empty(t, books[0].LatestVolumeTitle)
	require.Equal(t, "第二卷", books[1].LatestVolumeTitle)
	require.Equal(t, "后记", books[1].Latest)
	require.Empty(t, books[2].LatestVolumeTitle)
}

// 临时复现用例：编辑图书（只提交表单里的字段）后，字数不应被清空。
func TestUpdateBookKeepsWordCount(t *testing.T) {
	dir := t.TempDir()
	iniDir := filepath.Join(dir, "custom", "conf")
	if err := os.MkdirAll(iniDir, 0o755); err != nil {
		t.Fatal(err)
	}

	confPath := filepath.Join(iniDir, "app.ini")
	ini := `[database]
TYPE = sqlite3
HOST = ` + filepath.Join(dir, "test.db") + `
MAX_OPEN_CONNS = 1
MAX_IDLE_CONNS = 1

[log]
ROOT_PATH = ` + filepath.Join(dir, "log") + `
MODE = console
LEVEL = error
`
	if err := os.WriteFile(confPath, []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}

	conf.MustInit(confPath)
	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)

	if err := NewEngine(); err != nil {
		t.Fatal(err)
	}
	if err := x.Sync2(new(Book), new(Author)); err != nil {
		t.Fatal(err)
	}

	old := &Book{Title: "旧书名", WordCount: 12345}
	if _, err := x.Insert(old); err != nil {
		t.Fatal(err)
	}

	// 模拟前端编辑表单提交：只带 dialogs 里的字段，没有 word_count。
	form := &Book{
		CategoryID: 1,
		Title:      "新书名",
		Alias:      "别名",
		Summary:    "简介",
		Source:     "来源",
		Rate:       3,
	}
	if _, err := UpdateBook(form, old.Id); err != nil {
		t.Fatal(err)
	}

	got, err := QueryBook(old.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got.WordCount != 12345 {
		t.Fatalf("编辑图书后字数被改写：期望 12345，实际 %d", got.WordCount)
	}
}

func TestBookSummaryFormat(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Book), new(Author), new(Volume)))
	_, err := x.Exec("ALTER TABLE book DROP COLUMN summary_format")
	require.NoError(t, err)
	_, err = x.Exec("INSERT INTO book (title, summary, created_at, updated_at) VALUES ('旧书', '**原文**', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)")
	require.NoError(t, err)
	require.NoError(t, MigrateBookSummaryFormat())
	require.NoError(t, MigrateBookSummaryFormat())

	old, err := QueryBook(1)
	require.NoError(t, err)
	require.Equal(t, ContentFormatText, old.SummaryFormat)
	require.Equal(t, "**原文**", old.Summary)

	const summary = "## 简介\n\n**主角：**小明  \n- 一\n- 二\n"
	book := &Book{Title: "新书", Summary: summary, SummaryFormat: ContentFormatMarkdown}
	id, err := UpdateBook(book, 0)
	require.NoError(t, err)
	checkFormat := func(format string) {
		t.Helper()
		got, err := QueryBook(id)
		require.NoError(t, err)
		require.Equal(t, format, got.SummaryFormat)
		require.Equal(t, summary, got.Summary)
	}
	checkFormat(ContentFormatMarkdown)
	items, err := QueryBooks(1, "新书", "", "id", "ascending", "")
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, ContentFormatMarkdown, items[0].SummaryFormat)

	book.IsFinished = 1
	_, err = UpdateBook(book, id)
	require.NoError(t, err)
	book = &Book{Title: "新书", Summary: summary}
	_, err = UpdateBook(book, id)
	require.NoError(t, err)
	checkFormat(ContentFormatMarkdown)
	book.SummaryFormat = ContentFormatText
	_, err = UpdateBook(book, id)
	require.NoError(t, err)
	checkFormat(ContentFormatText)
	updated, err := QueryBook(id)
	require.NoError(t, err)
	require.EqualValues(t, 1, updated.IsFinished)
}
