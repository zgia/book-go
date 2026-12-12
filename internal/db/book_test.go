package db

import (
	"os"
	"path/filepath"
	"testing"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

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
