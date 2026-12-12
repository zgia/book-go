package db

import (
	"fmt"
	"time"

	"xorm.io/xorm"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

// 权限代码。一个用户可以有任意多个权限；只有至少一个权限的账号才能登录。
//
// 约定：除只读外的任何权限都需要同时具备只读权限（NormalizePermissions 会自动补上），
// 否则用户虽然能登录，却无法打开任何内容页面。
const (
	PermissionRead          = "read"           // 只读：浏览图书、章节、作者、分类、评论
	PermissionBookDownload  = "book_download"  // 下载图书
	PermissionBookEdit      = "book_edit"      // 添加/编辑图书及其章节、卷、作者、分类
	PermissionBookDelete    = "book_delete"    // 删除图书及其章节、卷、作者、分类
	PermissionCommentCreate = "comment_create" // 允许发表评论
	PermissionCommentDelete = "comment_delete" // 删除评论
)

// PermissionCodes 是所有权限的规范顺序，接口返回与表单展示都按此顺序。
var PermissionCodes = []string{
	PermissionRead,
	PermissionBookDownload,
	PermissionBookEdit,
	PermissionBookDelete,
	PermissionCommentCreate,
	PermissionCommentDelete,
}

// UserPermission 是用户与权限的多对多关系。
type UserPermission struct {
	UserID     int64     `xorm:"pk notnull"`
	Permission string    `xorm:"pk varchar(32) notnull"`
	CreatedAt  time.Time `xorm:"created notnull"`
}

func IsValidPermission(code string) bool {
	for _, item := range PermissionCodes {
		if item == code {
			return true
		}
	}

	return false
}

// ValidatePermissions 校验权限代码，任何一个非法代码都会返回错误。
func ValidatePermissions(codes []string) error {
	for _, code := range codes {
		if !IsValidPermission(code) {
			return fmt.Errorf("invalid permission: %s", code)
		}
	}

	return nil
}

// NormalizePermissions 去重、按规范顺序排序，并在存在其他权限时自动补上只读。
func NormalizePermissions(codes []string) []string {
	wanted := make(map[string]bool, len(codes))
	for _, code := range codes {
		if IsValidPermission(code) {
			wanted[code] = true
		}
	}

	if len(wanted) > 0 && !wanted[PermissionRead] {
		wanted[PermissionRead] = true
	}

	result := make([]string, 0, len(wanted))
	for _, code := range PermissionCodes {
		if wanted[code] {
			result = append(result, code)
		}
	}

	return result
}

// QueryUserPermissions 返回用户的权限代码（已规范化）。
func QueryUserPermissions(userID int64) ([]string, error) {
	rows := make([]*UserPermission, 0)
	if err := x.Where("user_id = ?", userID).Find(&rows); err != nil {
		return nil, err
	}

	codes := make([]string, 0, len(rows))
	for _, row := range rows {
		codes = append(codes, row.Permission)
	}

	return NormalizePermissions(codes), nil
}

// QueryPermissionsByUserIDs 批量返回用户的权限，避免用户列表逐条查询。
func QueryPermissionsByUserIDs(userIDs []int64) (map[int64][]string, error) {
	result := make(map[int64][]string, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}

	rows := make([]*UserPermission, 0)
	if err := x.In("user_id", userIDs).Find(&rows); err != nil {
		return nil, err
	}

	grouped := make(map[int64][]string, len(userIDs))
	for _, row := range rows {
		grouped[row.UserID] = append(grouped[row.UserID], row.Permission)
	}

	for userID, codes := range grouped {
		result[userID] = NormalizePermissions(codes)
	}

	return result, nil
}

// replaceUserPermissions 在给定事务内重写用户权限。
func replaceUserPermissions(sess *xorm.Session, userID int64, codes []string) error {
	codes = NormalizePermissions(codes)

	if _, err := sess.Exec("DELETE FROM `user_permission` WHERE `user_id` = ?", userID); err != nil {
		return err
	}

	if len(codes) == 0 {
		return nil
	}

	rows := make([]UserPermission, 0, len(codes))
	for _, code := range codes {
		rows = append(rows, UserPermission{UserID: userID, Permission: code})
	}

	_, err := sess.Insert(&rows)
	return err
}

// ReplaceUserPermissions 重写某个用户的全部权限。
func ReplaceUserPermissions(userID int64, codes []string) error {
	sess := x.NewSession()
	defer sess.Close()

	if err := sess.Begin(); err != nil {
		return err
	}

	if err := replaceUserPermissions(sess, userID, codes); err != nil {
		return err
	}

	return sess.Commit()
}

// legacyUserPermissionColumn 判断旧库是否还保留 user.permission 列。
func legacyUserPermissionColumn() (bool, error) {
	if conf.UseSQLite {
		rows, err := x.QueryString(`PRAGMA table_info('user')`)
		if err != nil {
			return false, err
		}
		for _, row := range rows {
			if row["name"] == "permission" {
				return true, nil
			}
		}
		return false, nil
	}

	rows, err := x.QueryString("SHOW COLUMNS FROM `user` LIKE 'permission'")
	if err != nil {
		return false, err
	}

	return len(rows) > 0, nil
}

func createUserPermissionTable() error {
	sqliteDDL := `CREATE TABLE IF NOT EXISTS ` + "`user_permission`" + ` (
		` + "`user_id`" + ` INTEGER NOT NULL,
		` + "`permission`" + ` VARCHAR(32) NOT NULL,
		` + "`created_at`" + ` DATETIME NOT NULL DEFAULT (datetime('now', 'localtime')),
		PRIMARY KEY (` + "`user_id`" + `, ` + "`permission`" + `)
	)`
	mysqlDDL := `CREATE TABLE IF NOT EXISTS ` + "`user_permission`" + ` (
		` + "`user_id`" + ` BIGINT NOT NULL,
		` + "`permission`" + ` VARCHAR(32) NOT NULL,
		` + "`created_at`" + ` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (` + "`user_id`" + `, ` + "`permission`" + `),
		KEY ` + "`idx_user_permission_user`" + ` (` + "`user_id`" + `)
	) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci`

	ddl := mysqlDDL
	if conf.UseSQLite {
		ddl = sqliteDDL
	}

	if _, err := x.Exec(ddl); err != nil {
		return fmt.Errorf("create user_permission table: %w", err)
	}

	log.Infof("数据库迁移：已创建 user_permission 表")

	return nil
}

// MigrateUserPermission 把旧的 user.permission 分级字段迁移到 user_permission 表。
//
// 迁移步骤（幂等）：
//  1. 创建 user_permission 表；
//  2. 若旧库仍有 user.permission 列，把 1/2/3 映射为 read/book_edit/book_delete；
//  3. 内置管理员始终写入全部权限；
//  4. 尝试删除旧的 user.permission 列，失败只记日志（不影响使用）。
func MigrateUserPermission() error {
	userExists, err := x.IsTableExist(new(User))
	if err != nil {
		return err
	}
	if !userExists {
		return nil
	}

	if exists, err := x.IsTableExist(new(UserPermission)); err != nil {
		return err
	} else if !exists {
		if err := createUserPermissionTable(); err != nil {
			return err
		}
	}

	hasLegacyColumn, err := legacyUserPermissionColumn()
	if err != nil {
		return err
	}

	if hasLegacyColumn {
		type legacyRow struct {
			Id         int64 `xorm:"id"`
			Permission int   `xorm:"permission"`
		}

		rows := make([]legacyRow, 0)
		if err := x.Table("user").Select("id, permission").Find(&rows); err != nil {
			return fmt.Errorf("read legacy user.permission: %w", err)
		}

		for _, row := range rows {
			if row.Id == AdminUserID {
				continue
			}

			count, err := x.Where("user_id = ?", row.Id).Count(new(UserPermission))
			if err != nil {
				return err
			}
			if count > 0 {
				continue
			}

			codes := make([]string, 0, 3)
			if row.Permission >= 1 {
				codes = append(codes, PermissionRead)
			}
			if row.Permission >= 2 {
				codes = append(codes, PermissionBookEdit)
			}
			if row.Permission >= 3 {
				codes = append(codes, PermissionBookDelete)
			}

			if err := ReplaceUserPermissions(row.Id, codes); err != nil {
				return fmt.Errorf("migrate user(%d) permissions: %w", row.Id, err)
			}
		}
	}

	// 内置管理员始终拥有全部权限。
	if admin, err := GetUserByID(AdminUserID); err != nil {
		return err
	} else if admin != nil {
		if err := ReplaceUserPermissions(AdminUserID, PermissionCodes); err != nil {
			return fmt.Errorf("set admin permissions: %w", err)
		}
	}

	if hasLegacyColumn {
		if _, err := x.Exec("ALTER TABLE `user` DROP COLUMN `permission`"); err != nil {
			log.Warnf("删除旧的 user.permission 列失败（已忽略）：%v", err)
		} else {
			log.Infof("数据库迁移：已删除旧的 user.permission 列")
		}
	}

	return nil
}
