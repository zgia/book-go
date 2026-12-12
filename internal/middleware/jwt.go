package middleware

import (
	"fmt"
	"net/http"
	"time"

	jwt "github.com/appleboy/gin-jwt/v2"
	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
)

type login struct {
	Username string `form:"username" json:"username" binding:"required"`
	Password string `form:"password" json:"password" binding:"required"`
}

const JwtIdentityKey = "book_zgia_net_user"

// loginUserKey 保存本次登录的用户，供 LoginResponse 使用；
// 不再用包级变量，避免并发登录互相覆盖。
const loginUserKey = "book_zgia_net_login_user"

// UserResult 是登录用户及其权限的接口表示。
// Permissions 是当前用户拥有的权限代码列表，代码定义见 db.PermissionCodes。
type UserResult struct {
	Id          int64    `json:"id"`
	Username    string   `json:"username"`
	Realname    string   `json:"realname"`
	Mobile      string   `json:"mobile"`
	Permissions []string `json:"permissions"`
	IsAdmin     bool     `json:"is_admin"`
}

// HasPermission 判断用户是否拥有某个权限，内置管理员始终返回 true。
func (u *UserResult) HasPermission(code string) bool {
	if u == nil {
		return false
	}
	if u.IsAdmin {
		return true
	}
	for _, item := range u.Permissions {
		if item == code {
			return true
		}
	}

	return false
}

// newUserResult 根据数据库中的最新用户资料与权限生成权限对象。
func newUserResult(u *db.User) (*UserResult, error) {
	isAdmin := u.Id == db.AdminUserID

	permissions, err := db.QueryUserPermissions(u.Id)
	if err != nil {
		return nil, err
	}
	if isAdmin {
		permissions = db.PermissionCodes
	}

	return &UserResult{
		Id:          u.Id,
		Username:    u.Username,
		Realname:    u.Realname,
		Mobile:      u.Mobile,
		Permissions: permissions,
		IsAdmin:     isAdmin,
	}, nil
}

// CurrentUser 从 gin 上下文中读取当前登录用户。
func CurrentUser(c *gin.Context) (*UserResult, bool) {
	value, exists := c.Get(JwtIdentityKey)
	if !exists {
		return nil, false
	}

	user, ok := value.(*UserResult)
	if !ok || user == nil {
		return nil, false
	}

	return user, true
}

// JwtMiddleware returns a new jwt instance
func JwtMiddleware() (*jwt.GinJWTMiddleware, error) {
	return jwt.New(&jwt.GinJWTMiddleware{
		Realm:       "book.neo.zgia.net",
		Key:         []byte(conf.HTTP.JwtSecretKey),
		IdentityKey: JwtIdentityKey,

		PayloadFunc:     payloadFunc,
		IdentityHandler: identityHandler,
		Authenticator:   authenticator,
		Authorizator:    authorizator,
		Unauthorized:    unauthorized,
		LoginResponse:   loginResponse,

		Timeout: 365 * 24 * time.Hour,
	})
}

// 检查前端传来的用户数据是否正确，验证正确后，再调用 @see payloadFunc
func authenticator(c *gin.Context) (interface{}, error) {
	var loginVals login
	if err := c.ShouldBind(&loginVals); err != nil {
		return "", jwt.ErrMissingLoginValues
	}
	username := loginVals.Username
	// md5 format
	password := loginVals.Password

	// Get user from DB
	u, uerr := db.GetUser(username, password)
	if uerr != nil {
		return nil, jwt.ErrFailedAuthentication
	}

	user, err := newUserResult(u)
	if err != nil {
		return nil, err
	}

	// 没有任何权限的账号不允许登录；内置管理员（ID=1）始终拥有全部权限。
	if !user.IsAdmin && len(user.Permissions) == 0 {
		return nil, fmt.Errorf("该账户没有登录权限")
	}

	c.Set(loginUserKey, user)

	return user, nil
}

// 用户登陆成功后，可以把更多信息写到Token里
// @see authMiddleware.LoginHandler
func payloadFunc(data interface{}) jwt.MapClaims {
	if v, ok := data.(*UserResult); ok {

		return jwt.MapClaims{
			JwtIdentityKey: v,
		}
	}
	return jwt.MapClaims{}
}

// 用于访问某个URL时的身份校验。
// 每次都从数据库读取最新资料与权限，管理员改动权限或禁用账号后立即生效。
func identityHandler(c *gin.Context) interface{} {
	claims := jwt.ExtractClaims(c)

	payload, ok := claims[JwtIdentityKey].(map[string]interface{})
	if !ok {
		return nil
	}

	id, ok := payload["id"].(float64)
	if !ok || id <= 0 {
		return nil
	}

	u, err := db.GetUserByID(int64(id))
	if err != nil || u == nil {
		return nil
	}

	result, err := newUserResult(u)
	if err != nil {
		return nil
	}

	return result
}

// 用于访问某个URL时的身份校验
// @see identityHandler
func authorizator(data interface{}, c *gin.Context) bool {
	v, ok := data.(*UserResult)
	if !ok || v.Id == 0 || v.Username == "" {
		return false
	}

	// 权限被全部收回后，旧 token 立即失效；管理员不受影响。
	return v.IsAdmin || len(v.Permissions) > 0
}

// RequirePermission 要求当前用户拥有指定权限（内置管理员直接放行）。
func RequirePermission(code string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := CurrentUser(c)
		if !ok || user.Id == 0 {
			abort(c, http.StatusUnauthorized, "Unauthorized")
			return
		}

		if user.HasPermission(code) {
			c.Next()
			return
		}

		abort(c, http.StatusForbidden, "没有执行该操作的权限")
	}
}

// RequireAdmin 只允许内置管理员访问。
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := CurrentUser(c)
		if !ok || user.Id == 0 {
			abort(c, http.StatusUnauthorized, "Unauthorized")
			return
		}

		if !user.IsAdmin {
			abort(c, http.StatusForbidden, "只有管理员可以执行该操作")
			return
		}

		c.Next()
	}
}

func abort(c *gin.Context, code int, msg string) {
	c.AbortWithStatusJSON(code, gin.H{"code": code, "msg": msg})
}

func unauthorized(c *gin.Context, code int, message string) {
	c.JSON(code, gin.H{"code": code, "msg": message})
}

func loginResponse(c *gin.Context, code int, token string, expire time.Time) {
	var user *UserResult
	if value, exists := c.Get(loginUserKey); exists {
		user, _ = value.(*UserResult)
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"msg":  "jwt.loginResponse",
		"data": map[string]any{
			"token":  token,
			"expire": expire.Format(time.RFC3339),
			"user":   user,
		},
	})
}
