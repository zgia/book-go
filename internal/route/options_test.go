package route

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"xorm.io/core"
	"xorm.io/xorm"
	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
)

func TestGlobalOptionsCountsAllBooks(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "book.db")
	engine, err := xorm.NewEngine("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = engine.Close() })
	engine.SetMapper(core.GonicMapper{})
	require.NoError(t, engine.Sync2(new(db.Book), new(db.Author), new(db.Volume), new(db.Category)))
	category := &db.Category{Title: "小说"}
	_, err = engine.Insert(category)
	require.NoError(t, err)

	confPath := filepath.Join(dir, "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[database]\nTYPE = sqlite3\nHOST = "+dbPath+"\n[log]\nMODE = console\nLEVEL = error\n"), 0o600))
	conf.MustInit(confPath)
	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)
	require.NoError(t, db.NewEngine())

	router := gin.New()
	router.GET("/options", GlobalOptions)
	router.POST("/book/:book_id", UpdateBook)
	router.DELETE("/book/:book_id", DeleteBook)
	request := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		return res
	}
	assertCounts := func(total, categorized int64) {
		t.Helper()
		var options struct {
			Data struct {
				OllamaModels []string `json:"ollama_models"`
				BookCount    *int64   `json:"book_count"`
				Categories   []struct {
					BookCount int64 `json:"book_count"`
				} `json:"categories"`
			} `json:"data"`
		}
		res := request(http.MethodGet, "/options", nil)
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &options))
		require.Equal(t, []string{"qwen3.5:4b"}, options.Data.OllamaModels)
		require.NotNil(t, options.Data.BookCount, "响应缺少图书总数")
		require.Equal(t, total, *options.Data.BookCount)
		require.Len(t, options.Data.Categories, 1)
		require.Equal(t, categorized, options.Data.Categories[0].BookCount)
	}

	request(http.MethodPost, "/book/0", url.Values{"title": {"未分类图书"}})
	assertCounts(1, 0)

	request(http.MethodPost, "/book/0", url.Values{"title": {"已分类图书"}, "category_id": {"1"}})
	assertCounts(2, 1)
	request(http.MethodDelete, "/book/1", nil)
	assertCounts(1, 1)
}
