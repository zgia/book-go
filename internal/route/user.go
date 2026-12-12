package route

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

// postPermissions 解析表单里的权限代码。
// 兼容三种写法：
//   - permissions=read,book_edit
//   - permissions=read&permissions=book_edit
//   - permissions[]=read&permissions[]=book_edit
func postPermissions(c *gin.Context) []string {
	raw := c.PostFormArray("permissions")
	if len(raw) == 0 {
		raw = c.PostFormArray("permissions[]")
	}

	codes := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			code := strings.TrimSpace(part)
			if code == "" || seen[code] {
				continue
			}
			seen[code] = true
			codes = append(codes, code)
		}
	}

	return codes
}

func ListUsers(c *gin.Context) {
	page := util.PageNum(c.Query("p"))
	words := strings.TrimSpace(c.Query("q"))

	data, err := models.ListUsers(page, words)
	if err != nil {
		Json500(c, "List users: "+err.Error())
		return
	}

	Json200(c, data)
}

func GetUser(c *gin.Context) {
	userid := util.ParamInt64(c.Param("user_id"))

	user, err := db.GetUserByID(userid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query user(%d): %s", userid, err.Error()))
		return
	}
	if user == nil {
		Json404(c, fmt.Sprintf("User(%d) not found", userid))
		return
	}

	permissions, err := db.QueryUserPermissions(userid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query user(%d) permissions: %s", userid, err.Error()))
		return
	}

	Json200(c, models.GetUser(user, permissions))
}

func UpdateUser(c *gin.Context) {
	userid := util.ParamInt64(c.Param("user_id"))

	username := strings.TrimSpace(c.PostForm("username"))
	realname := strings.TrimSpace(c.PostForm("realname"))
	mobile := strings.TrimSpace(c.PostForm("mobile"))
	// 前端提交的是 md5 后的密码；编辑时为空表示不修改
	password := strings.TrimSpace(c.PostForm("password"))

	if username == "" {
		Json500(c, "Username cannot be empty")
		return
	}
	if len([]rune(username)) > 32 {
		Json500(c, "Username is too long (max 32)")
		return
	}
	if mobile == "" {
		Json500(c, "Mobile cannot be empty")
		return
	}
	if len(mobile) > 16 {
		Json500(c, "Mobile is too long (max 16)")
		return
	}

	permissions := postPermissions(c)
	if err := db.ValidatePermissions(permissions); err != nil {
		Json400(c, err.Error())
		return
	}
	// 除只读外的权限都会自动带上只读；空列表表示无权限（不能登录）。
	permissions = db.NormalizePermissions(permissions)

	user := &db.User{
		Id:       userid,
		Username: username,
		Realname: realname,
		Mobile:   mobile,
	}

	if userid == 0 {
		if password == "" {
			Json500(c, "Password cannot be empty")
			return
		}

		newid, err := db.CreateUser(user, password, permissions)
		if err != nil {
			log.Errorf("Create user(%s) error: %v", username, err)
			Json500(c, "Create user: "+err.Error())
			return
		}
		userid = newid
	} else {
		old, err := db.GetUserByID(userid)
		if err != nil {
			Json500(c, fmt.Sprintf("Query user(%d): %s", userid, err.Error()))
			return
		}
		if old == nil {
			Json404(c, fmt.Sprintf("User(%d) not found", userid))
			return
		}

		// 内置管理员始终拥有全部权限
		if old.Id == db.AdminUserID {
			permissions = db.PermissionCodes
		}

		if err := db.UpdateUser(user, password, permissions); err != nil {
			log.Errorf("Update user(%s) error: %v", username, err)
			Json500(c, "Update user: "+err.Error())
			return
		}
	}

	updated, err := db.GetUserByID(userid)
	if err != nil || updated == nil {
		Json500(c, fmt.Sprintf("Query user(%d) after save: %v", userid, err))
		return
	}

	updatedPermissions, err := db.QueryUserPermissions(userid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query user(%d) permissions after save: %v", userid, err))
		return
	}

	Json200(c, models.GetUser(updated, updatedPermissions))
}

func DeleteUser(c *gin.Context) {
	userid := util.ParamInt64(c.Param("user_id"))
	if userid <= 0 {
		Json404(c, fmt.Sprintf("Invalid user id: %d", userid))
		return
	}

	if userid == db.AdminUserID {
		Json500(c, "内置管理员不能删除")
		return
	}

	user, err := db.GetUserByID(userid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query user(%d): %s", userid, err.Error()))
		return
	}
	if user == nil {
		Json404(c, fmt.Sprintf("User(%d) not found", userid))
		return
	}

	if _, err := db.DeleteUser(userid); err != nil {
		Json500(c, fmt.Sprintf("Delete user(%d): %s", userid, err.Error()))
		return
	}

	Json200(c, map[string]int64{"Id": userid})
}
