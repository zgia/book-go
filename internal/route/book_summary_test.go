package route

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/core"
	"xorm.io/xorm"
	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/middleware"
)

type summaryTransport func(*http.Request) (*http.Response, error)

func (f summaryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSummaryGenerationPreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.db")
	engine, err := xorm.NewEngine("sqlite3", path)
	require.NoError(t, err)
	defer engine.Close()
	engine.SetMapper(core.GonicMapper{})
	require.NoError(t, engine.Sync2(new(db.Book), new(db.Author), new(db.Volume), new(db.Chapter), new(db.Content), new(db.User), new(db.UserPermission)))
	book := &db.Book{Id: 1, Title: "故事", Summary: "原来的简介", SummaryFormat: "markdown"}
	_, err = engine.Insert(book, &db.Book{Id: 2, Title: "无正文"}, &db.Chapter{Id: 1, BookID: 1}, &db.Content{ChapterID: 1, Txt: strings.Repeat("内容", 800)})
	require.NoError(t, err)
	ini := filepath.Join(dir, "app.ini")
	require.NoError(t, os.WriteFile(ini, []byte("[database]\nTYPE=sqlite3\nHOST="+path+"\n[log]\nMODE=console\nLEVEL=error\n[ollama]\nMODELS=test:4b,qwen3.5-huihui:9b\n"), 0600))
	conf.MustInit(ini)
	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)
	require.NoError(t, db.NewEngine())

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	valid := strings.Repeat("简介", 45)
	http.DefaultTransport = summaryTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, "http://127.0.0.1:11434/api/chat", r.URL.String())
		var req struct {
			Model    string
			Messages []struct{ Content string }
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, "qwen3.5-huihui:9b", req.Model)
		if assert.GreaterOrEqual(t, len(req.Messages), 2) {
			assert.Contains(t, req.Messages[0].Content, "叙述者的口吻")
			assert.Contains(t, req.Messages[1].Content, "内容")
			assert.NotContains(t, req.Messages[1].Content, book.Summary)
		}
		if len(req.Messages) == 4 {
			assert.Contains(t, req.Messages[3].Content, "沿用原文的人称和语气")
		}
		reply := "太短"
		switch calls {
		case 1:
			reply = "故事以京城为背景，围绕两家人的争端展开。" + valid
		case 2:
			reply = valid
		case 4:
			reply = "小说描写了" + valid
		}
		body := fmt.Sprintf(`{"message":{"content":%q},"done":true,"done_reason":"stop"}`, reply)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	_, err = engine.Insert(&db.User{Id: 2, Username: "editor"})
	require.NoError(t, err)
	require.NoError(t, db.ReplaceUserPermissions(2, []string{db.PermissionRead}))
	prevRouter := g
	t.Cleanup(func() { g = prevRouter })
	g = gin.New()
	jwt := auth()
	routerBook(jwt)
	token, _, err := jwt.TokenGenerator(&middleware.UserResult{Id: 2})
	require.NoError(t, err)
	request := func(id, token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/book/"+id+"/summary/generate", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		g.ServeHTTP(w, req)
		return w
	}
	require.Equal(t, 401, request("1", "").Code)
	require.Equal(t, 403, request("1", token).Code)
	require.NoError(t, db.ReplaceUserPermissions(2, []string{db.PermissionBookEdit}))
	require.Equal(t, 404, request("0", token).Code)
	require.Equal(t, 400, request("2", token).Code)
	require.Zero(t, calls)
	res := request("1", token)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, 2, calls)
	require.NotContains(t, res.Body.String(), "故事以")
	require.Contains(t, res.Body.String(), valid)
	require.NotContains(t, res.Body.String(), "太短")
	require.Contains(t, res.Body.String(), `"done":true`)
	res = request("1", token)
	require.Equal(t, 4, calls)
	require.Contains(t, res.Body.String(), `"error":"invalid_summary"`)
	require.NotContains(t, res.Body.String(), "太短")
	after, err := db.QueryBook(1)
	require.NoError(t, err)
	require.Equal(t, book.Summary, after.Summary)
	require.Equal(t, book.SummaryFormat, after.SummaryFormat)

	// 审核后的保存是另一次请求，沿用图书编辑权限，且以编辑者修改的内容为准。
	reviewed := valid + "审核后补充。"
	save := func() int {
		form := url.Values{"title": {book.Title}, "summary": {reviewed}, "summary_format": {"markdown"}}
		req := httptest.NewRequest(http.MethodPost, "/book/1", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		return w.Code
	}
	require.NoError(t, db.ReplaceUserPermissions(2, []string{db.PermissionRead}))
	require.Equal(t, 403, save())
	require.NoError(t, db.ReplaceUserPermissions(2, []string{db.PermissionBookEdit}))
	require.Equal(t, 200, save())
	after, err = db.QueryBook(1)
	require.NoError(t, err)
	require.Equal(t, reviewed, after.Summary)
	require.Equal(t, "markdown", after.SummaryFormat)
}
