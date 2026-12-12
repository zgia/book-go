package db

import (
	"os"
	"path/filepath"
	"testing"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

// setupCommentTestDB 准备一个临时 SQLite 库，并建好评论相关的表。
func setupCommentTestDB(t *testing.T) {
	t.Helper()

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

	if err := x.Sync2(new(Chapter), new(Content)); err != nil {
		t.Fatal(err)
	}

	// 迁移应当可以重复执行。
	for i := 0; i < 2; i++ {
		if err := MigrateComment(); err != nil {
			t.Fatalf("第 %d 次迁移 comment 表失败：%v", i+1, err)
		}
	}
}

func TestSplitParagraphs(t *testing.T) {
	cases := []struct {
		txt  string
		want int
	}{
		{"第一段\n第二段", 2},
		{"第一段\r\n第二段", 2},
		{"第一段\n\n第三段", 3},
		{"", 1},
	}

	for _, c := range cases {
		if got := len(SplitParagraphs(c.txt)); got != c.want {
			t.Fatalf("SplitParagraphs(%q) 得到 %d 段，期望 %d 段", c.txt, got, c.want)
		}
	}

	if got := SplitParagraphs("a\n\nb")[2]; got != "b" {
		t.Fatalf("第 3 段应为 b，实际 %q", got)
	}
}

func TestCommentCRUD(t *testing.T) {
	setupCommentTestDB(t)

	bookID := int64(1)
	chapter := &Chapter{BookID: bookID, Title: "第一章"}
	if _, err := x.Insert(chapter); err != nil {
		t.Fatal(err)
	}

	content := &Content{ChapterID: chapter.Id, Txt: "第一段\n\n第三段"}
	if _, err := x.Insert(content); err != nil {
		t.Fatal(err)
	}

	if txt, err := QueryChapterContent(chapter.Id); err != nil || txt != "第一段\n\n第三段" {
		t.Fatalf("读取章节正文失败：%q, %v", txt, err)
	}

	chapterComment := &Comment{
		BookID:    bookID,
		ChapterID: chapter.Id,
		UserID:    1,
		Paragraph: 0,
		Txt:       "整章评论",
	}
	if err := CreateComment(chapterComment); err != nil {
		t.Fatal(err)
	}

	paragraphComment := &Comment{
		BookID:    bookID,
		ChapterID: chapter.Id,
		UserID:    2,
		Paragraph: 3,
		Quote:     "第三段",
		Txt:       "段落评论",
	}
	if err := CreateComment(paragraphComment); err != nil {
		t.Fatal(err)
	}

	comments, err := QueryChapterComments(bookID, chapter.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 2 {
		t.Fatalf("期望 2 条评论，实际 %d 条", len(comments))
	}
	if comments[0].Id != chapterComment.Id {
		t.Fatalf("整章评论应排在最前，实际第一条是评论 %d", comments[0].Id)
	}
	if comments[1].Paragraph != 3 || comments[1].Quote != "第三段" {
		t.Fatalf("段落评论数据不正确：%#v", comments[1])
	}

	// 评论只属于自己所属的章节。
	if got, _ := QueryChapterComments(bookID, chapter.Id+1); len(got) != 0 {
		t.Fatalf("其他章节不应查到评论，实际 %d 条", len(got))
	}

	if got, err := QueryComment(paragraphComment.Id); err != nil || got == nil || got.Txt != "段落评论" {
		t.Fatalf("按 id 查询评论失败：%#v, %v", got, err)
	}

	if _, err := DeleteComment(paragraphComment.Id); err != nil {
		t.Fatal(err)
	}

	comments, err = QueryChapterComments(bookID, chapter.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 {
		t.Fatalf("删除后应只剩 1 条评论，实际 %d 条", len(comments))
	}

	if got, err := QueryComment(paragraphComment.Id); err != nil || got != nil {
		t.Fatalf("已删除评论不应被查到：%#v, %v", got, err)
	}
}

func TestTrimQuote(t *testing.T) {
	if got := TrimQuote("  段落原文  "); got != "段落原文" {
		t.Fatalf("TrimQuote 结果不正确：%q", got)
	}

	long := make([]rune, commentQuoteMaxRunes+50)
	for i := range long {
		long[i] = '字'
	}
	if got := len([]rune(TrimQuote(string(long)))); got != commentQuoteMaxRunes {
		t.Fatalf("超长段落应截断到 %d 字，实际 %d 字", commentQuoteMaxRunes, got)
	}
}
