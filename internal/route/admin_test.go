package route

import (
	"net/http"
	"net/http/httptest"
	"testing"

	jwt "github.com/appleboy/gin-jwt/v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"zgia.net/book/internal/db"
	"zgia.net/book/internal/middleware"
)

func TestManagementRoutesRequireAdmin(t *testing.T) {
	// Even an ordinary user with every book permission cannot manage the library.
	user := &middleware.UserResult{Id: 2, Permissions: db.PermissionCodes}
	authMiddleware, err := jwt.New(&jwt.GinJWTMiddleware{
		Key:             []byte("test-key"),
		IdentityKey:     middleware.JwtIdentityKey,
		IdentityHandler: func(*gin.Context) interface{} { return user },
	})
	require.NoError(t, err)
	token, _, err := authMiddleware.TokenGenerator(nil)
	require.NoError(t, err)

	previousRouter := g
	t.Cleanup(func() { g = previousRouter })
	g = gin.New()
	routerAuthor(authMiddleware)
	routerConfig(authMiddleware)
	routerUser(authMiddleware)
	routerBook(authMiddleware)

	request := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp := httptest.NewRecorder()
		g.ServeHTTP(resp, req)
		return resp
	}
	for _, route := range []struct{ method, path string }{
		{"POST", "/author/0"},
		{"GET", "/author/index"},
		{"GET", "/author/1"},
		{"DELETE", "/author/1"},
		{"GET", "/cnf/categories"},
		{"POST", "/cnf/category/0"},
		{"DELETE", "/cnf/category/1"},
		{"GET", "/book/books/size"},
		{"GET", "/user/index"},
	} {
		t.Run(route.method+route.path, func(t *testing.T) {
			resp := request(route.method, route.path)
			require.Equal(t, http.StatusForbidden, resp.Code, resp.Body.String())
		})
	}

	t.Run("admin reaches the author handler", func(t *testing.T) {
		user = &middleware.UserResult{Id: db.AdminUserID, IsAdmin: true}
		resp := request(http.MethodPost, "/author/0")
		require.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	})
}
