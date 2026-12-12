package route

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"xorm.io/core"
	"xorm.io/xorm"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/middleware"
)

func TestBookDownloadPermission(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "book.db")
	engine, err := xorm.NewEngine("sqlite3", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = engine.Close() })
	engine.SetMapper(core.GonicMapper{})
	require.NoError(t, engine.Sync2(
		new(db.User), new(db.UserPermission), new(db.Book), new(db.Author),
		new(db.Volume), new(db.Chapter), new(db.Content),
	))

	reader := &db.User{Id: 2, Username: "reader", Mobile: "13800000002"}
	admin := &db.User{Id: db.AdminUserID, Username: "admin", Mobile: "13800000001"}
	book := &db.Book{Id: 1, Title: "Download test"}
	_, err = engine.Insert(reader, admin, book)
	require.NoError(t, err)

	confPath := filepath.Join(dir, "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[database]\nTYPE = sqlite3\nHOST = "+dbPath+"\n[log]\nMODE = console\nLEVEL = error\n"), 0o600))
	conf.MustInit(confPath)
	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)
	require.NoError(t, db.NewEngine())
	require.NoError(t, db.ReplaceUserPermissions(reader.Id, []string{db.PermissionRead}))

	authMiddleware := auth()
	previousRouter := g
	t.Cleanup(func() { g = previousRouter })
	g = gin.New()
	routerBook(authMiddleware)

	tokenFor := func(user *db.User) string {
		t.Helper()
		token, _, err := authMiddleware.TokenGenerator(&middleware.UserResult{Id: user.Id})
		require.NoError(t, err)
		return token
	}
	download := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/book/1/download", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		g.ServeHTTP(resp, req)
		return resp
	}
	assertDownload := func(resp *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		require.Contains(t, resp.Header().Get("Content-Disposition"), "attachment;")
		require.True(t, bytes.HasPrefix(resp.Body.Bytes(), []byte("PK\x03\x04")), "expected a ZIP file")
	}

	token := tokenFor(reader)
	resp := download(token)
	require.Equal(t, http.StatusForbidden, resp.Code)

	require.NoError(t, db.ReplaceUserPermissions(reader.Id, []string{"book_download"}))
	assertDownload(download(token))

	require.NoError(t, db.ReplaceUserPermissions(reader.Id, []string{db.PermissionRead}))
	require.Equal(t, http.StatusForbidden, download(token).Code)

	assertDownload(download(tokenFor(admin)))
}
