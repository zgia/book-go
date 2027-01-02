package route

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"

	jwt "github.com/appleboy/gin-jwt/v2"
	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/pprof"
	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/covers"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/middleware"
	models "zgia.net/book/internal/models"
)

var g *gin.Engine

func callerFuncName() string {
	counter, _, _, success := runtime.Caller(2)

	if !success {
		return "success"
	}

	return strings.Replace(runtime.FuncForPC(counter).Name(), "zgia.net/book/", "", 1)
}

func Json401(c *gin.Context, msg string) {
	c.JSON(http.StatusUnauthorized, gin.H{
		"code": http.StatusUnauthorized,
		"msg":  msg,
	})
}

func Json400(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{
		"code": http.StatusBadRequest,
		"msg":  msg,
	})
}

func Json403(c *gin.Context, msg string) {
	c.JSON(http.StatusForbidden, gin.H{
		"code": http.StatusForbidden,
		"msg":  msg,
	})
}

func Json404(c *gin.Context, msg string) {
	c.JSON(http.StatusNotFound, gin.H{
		"code": http.StatusNotFound,
		"msg":  msg,
	})
}

func Json500(c *gin.Context, msg string) {
	c.JSON(http.StatusInternalServerError, gin.H{
		"code": http.StatusInternalServerError,
		"msg":  msg,
	})
}

func Json200(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"msg":  callerFuncName(),
		"data": data,
	})
}

func auth() *jwt.GinJWTMiddleware {
	authMiddleware, err := middleware.JwtMiddleware()
	if err != nil {
		panic("JWT new instance error: " + err.Error())
	}

	return authMiddleware
}

func routerAuth(authMiddleware *jwt.GinJWTMiddleware) {

	auth := g.Group("/auth")
	{
		// cin to get Token
		auth.POST("/login", authMiddleware.LoginHandler)

		// Refresh time can be longer than token timeout
		auth.GET("/refresh_token", authMiddleware.RefreshHandler)

		auth.Use(authMiddleware.MiddlewareFunc())
		{
			auth.GET("/user", UserInfo)
			auth.POST("/changepassword", ChangePassword)
			// test
			auth.GET("/hello", HelloHandler)
		}
	}
}

func routerConfig(authMiddleware *jwt.GinJWTMiddleware) {
	config := g.Group("/cnf", authMiddleware.MiddlewareFunc(), middleware.RequireAdmin())
	config.GET("/categories", ListCategories)
	config.POST("/category/:category_id", UpdateCategory)
	config.DELETE("/category/:category_id", DeleteCategory)
}

func routerBook(authMiddleware *jwt.GinJWTMiddleware) {
	book := g.Group("/book")
	{
		book.Use(authMiddleware.MiddlewareFunc())
		{
			book.GET("/books", middleware.RequirePermission(db.PermissionRead), ListBooks)
			book.GET("/books/size", middleware.RequireAdmin(), GetBooksSize)
			book.GET("/:book_id", middleware.RequirePermission(db.PermissionRead), GetBook)
			book.POST("/:book_id", middleware.RequirePermission(db.PermissionBookEdit), UpdateBook)
			book.DELETE("/:book_id", middleware.RequirePermission(db.PermissionBookDelete), DeleteBook)

			book.POST("/:book_id/download", middleware.RequirePermission(db.PermissionBookDownload), DownloadBook)
			book.POST("/:book_id/summary/generate", middleware.RequirePermission(db.PermissionBookEdit), GenerateBookSummary)
			book.POST("/:book_id/finish", middleware.RequirePermission(db.PermissionBookEdit), FinishBook)

			// 封面：上传/删除需要编辑权限，读取需要只读权限
			book.GET("/:book_id/cover", middleware.RequirePermission(db.PermissionRead), GetBookCover)
			book.POST("/:book_id/cover", middleware.RequirePermission(db.PermissionBookEdit), UploadBookCover)
			book.DELETE("/:book_id/cover", middleware.RequirePermission(db.PermissionBookEdit), DeleteBookCover)

			book.GET("/:book_id/chapters", middleware.RequirePermission(db.PermissionRead), ListChapters)
			book.GET("/:book_id/reading", middleware.RequirePermission(db.PermissionRead), GetBookReading)
			book.POST("/:book_id/reading/position", middleware.RequirePermission(db.PermissionRead), SetBookReadingPosition)
			book.POST("/:book_id/reading/bookmarks", middleware.RequirePermission(db.PermissionRead), AddBookReadingBookmark)
			book.DELETE("/:book_id/reading/bookmarks/:bookmark_id", middleware.RequirePermission(db.PermissionRead), DeleteBookReadingBookmark)
			book.GET("/:book_id/chapter/:chapter_id", middleware.RequirePermission(db.PermissionRead), GetChapter)
			book.POST("/:book_id/chapter/:chapter_id/ask", middleware.RequirePermission(db.PermissionRead), AskChapter)
			book.POST("/:book_id/chapter/:chapter_id", middleware.RequirePermission(db.PermissionBookEdit), UpdateChapter)
			book.DELETE("/:book_id/chapter/:chapter_id", middleware.RequirePermission(db.PermissionBookDelete), DeleteChapter)

			// 评论：任何能阅读章节的登录用户都可以发表；删除由处理函数按作者/权限校验。
			book.GET("/:book_id/chapter/:chapter_id/comments", middleware.RequirePermission(db.PermissionRead), ListChapterComments)
			book.POST("/:book_id/chapter/:chapter_id/comments", middleware.RequirePermission(db.PermissionCommentCreate), CreateChapterComment)
			book.DELETE("/:book_id/chapter/:chapter_id/comments/:comment_id", middleware.RequirePermission(db.PermissionRead), DeleteChapterComment)
			book.GET("/:book_id/volchapters/:volume_id", middleware.RequirePermission(db.PermissionRead), GetVolumeChapters)

			book.GET("/:book_id/volumes", middleware.RequirePermission(db.PermissionRead), ListVolumes)
			book.GET("/:book_id/volume/:volume_id", middleware.RequirePermission(db.PermissionRead), GetVolume)
			book.POST("/:book_id/volume/:volume_id", middleware.RequirePermission(db.PermissionBookEdit), UpdateVolume)
			book.DELETE("/:book_id/volume/:volume_id", middleware.RequirePermission(db.PermissionBookDelete), DeleteVolume)

			book.GET("/:book_id/volume/:volume_id/cover", middleware.RequirePermission(db.PermissionRead), GetVolumeCover)
			book.POST("/:book_id/volume/:volume_id/cover", middleware.RequirePermission(db.PermissionBookEdit), UploadVolumeCover)
			book.DELETE("/:book_id/volume/:volume_id/cover", middleware.RequirePermission(db.PermissionBookEdit), DeleteVolumeCover)

			// 卷插画：浏览/原图需要只读权限，增删改需要编辑权限
			book.GET("/:book_id/volume/:volume_id/illustrations", middleware.RequirePermission(db.PermissionRead), ListIllustrations)
			book.POST("/:book_id/volume/:volume_id/illustrations", middleware.RequirePermission(db.PermissionBookEdit), UploadIllustrations)
			book.PATCH("/:book_id/volume/:volume_id/illustrations/:illust_id", middleware.RequirePermission(db.PermissionBookEdit), UpdateIllustration)
			book.DELETE("/:book_id/volume/:volume_id/illustrations/:illust_id", middleware.RequirePermission(db.PermissionBookEdit), DeleteIllustration)
			book.POST("/:book_id/volume/:volume_id/illustrations/:illust_id/cover", middleware.RequirePermission(db.PermissionBookEdit), SetVolumeCover)
			book.GET("/:book_id/volume/:volume_id/illustrations/:illust_id/origin", middleware.RequirePermission(db.PermissionRead), DownloadIllustrationOrigin)
		}
	}
}

func routerAuthor(authMiddleware *jwt.GinJWTMiddleware) {
	author := g.Group("/author", authMiddleware.MiddlewareFunc(), middleware.RequireAdmin())
	author.GET("/index", ListAuthors)
	author.GET("/:author_id", GetAuthor)
	author.POST("/:author_id", UpdateAuthor)
	author.DELETE("/:author_id", DeleteAuthor)
}

// routerUser 用户管理，只有内置管理员（ID=1）可以访问。
func routerUser(authMiddleware *jwt.GinJWTMiddleware) {
	user := g.Group("/user")
	{
		user.Use(authMiddleware.MiddlewareFunc())
		user.Use(middleware.RequireAdmin())
		{
			user.GET("/index", ListUsers)
			user.GET("/:user_id", GetUser)
			user.POST("/:user_id", UpdateUser)
			user.DELETE("/:user_id", DeleteUser)
		}
	}
}

func routerApi(authMiddleware *jwt.GinJWTMiddleware) {
	g.GET("/", func(c *gin.Context) {
		Json200(c, nil)
	})

	// 搜索与全局选项也需要登录且具备只读权限
	g.GET("/search", authMiddleware.MiddlewareFunc(), middleware.RequirePermission(db.PermissionRead), SearchBooks)

	g.GET("/options", authMiddleware.MiddlewareFunc(), middleware.RequirePermission(db.PermissionRead), GlobalOptions)

	g.GET("/panic", func(c *gin.Context) {
		panic("It is a custom recovery from any panics.")
	})
}

// listen and serve on 0.0.0.0:6767 (for windows "localhost:6767")
func GoHttp() error {
	log.Debug("Route init")

	newGin()

	startRoutes()

	return models.StartServer(g)
}

func newGin() {
	if conf.IsProdMode() {
		gin.SetMode(gin.ReleaseMode)
	}

	g = gin.New()

	// pprof
	if conf.Server.EnablePprof {
		pprof.Register(g)
	}

	// GZIP
	if conf.Server.EnableGzip {
		g.Use(gzip.Gzip(gzip.DefaultCompression, gzip.WithExcludedPathsRegexs([]string{`^/book/[^/]+/chapter/[^/]+/ask$`, `^/book/[^/]+/summary/generate$`})))
	}

	// CORS
	corsCfg := cors.DefaultConfig()
	if len(conf.HTTP.AccessControlAllowOrigin) > 0 {
		corsCfg.AllowOrigins = strings.Split(conf.HTTP.AccessControlAllowOrigin, ",")
	} else {
		corsCfg.AllowOrigins = []string{"*"}
	}
	log.Debugf("CORS config: %#v", corsCfg)
	g.Use(cors.New(corsCfg))

	g.Use(log.ZapGinLogger())

	// 封面上传走 multipart：解析时超过该大小的部分落到临时文件，不占内存。
	g.MaxMultipartMemory = covers.MaxMemory()

	// Recovery middleware recovers from any panics and writes a 500 if there was one.
	g.Use(gin.CustomRecovery(func(c *gin.Context, recovered interface{}) {
		if err, ok := recovered.(string); ok {
			Json500(c, fmt.Sprintf("Server error: %s", err))
		}
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
}

func startRoutes() {
	g.NoRoute(func(c *gin.Context) {
		Json404(c, fmt.Sprintf("Route(%s) Not Found", c.Request.URL.Path))
	})

	authMiddleware := auth()
	routerAuth(authMiddleware)
	routerApi(authMiddleware)
	routerBook(authMiddleware)
	routerAuthor(authMiddleware)
	routerConfig(authMiddleware)
	routerUser(authMiddleware)
}
