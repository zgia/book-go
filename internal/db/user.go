package db

import (
	"fmt"
	"time"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/util"
)

// AdminUserID 是内置管理员的用户 ID，拥有所有权限（含用户管理）。
const AdminUserID int64 = 1

type User struct {
	Id         int64  `xorm:"pk autoincr"`
	Username   string `xorm:"unique notnull index"`
	Realname   string `xorm:"notnull"`
	Mobile     string `xorm:"unique notnull"`
	Password   string `xorm:"notnull"`
	Salt       string `xorm:"notnull"`
	LastIP     string
	LastRealIP string
	CreatedAt  time.Time `xorm:"created notnull"`
	UpdatedAt  time.Time `xorm:"updated notnull"`
	DeletedAt  time.Time `xorm:"deleted null"`
}

func (user *User) String() string {
	return fmt.Sprintf("Username: %v, mobile: %v", user.Username, user.Mobile)
}

// CountUsers returns number of users.
func CountUsers() int64 {
	count, _ := x.Count(new(User))
	return count
}

// ListUsers returns number of users in given page.
func ListUsers(page, pageSize int) ([]*User, error) {
	users := make([]*User, 0, pageSize)
	return users, x.Limit(pageSize, (page-1)*pageSize).Asc("id").Find(&users)
}

// QueryUsers 按页码返回用户，words 会在账号、姓名、手机号上做模糊匹配。
func QueryUsers(page int, words string) ([]*User, error) {
	if page < 1 {
		page = 1
	}
	pageSize := conf.PageSize(0)
	users := make([]*User, 0, pageSize)

	session := x.NewSession()
	defer session.Close()

	if words != "" {
		kw := "%" + words + "%"
		session.Where("username LIKE ? OR realname LIKE ? OR mobile LIKE ?", kw, kw, kw)
	}

	return users, session.Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&users)
}

// CountUsersByWords 返回匹配 words 的用户数。
func CountUsersByWords(words string) (int64, error) {
	session := x.NewSession()
	defer session.Close()

	if words != "" {
		kw := "%" + words + "%"
		session.Where("username LIKE ? OR realname LIKE ? OR mobile LIKE ?", kw, kw, kw)
	}

	return session.Count(new(User))
}

// GetUserByID 按主键查询未删除的用户，不存在时返回 (nil, nil)。
func GetUserByID(id int64) (*User, error) {
	user := &User{Id: id}
	has, err := x.Get(user)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return user, nil
}

// CreateUser 创建新用户并写入权限；password 为前端 md5 后的密码。
func CreateUser(user *User, password string, permissions []string) (int64, error) {
	user.Salt = util.RandStr(4, "cl")
	user.Password = util.EncodePassword(password, user.Salt)

	sess := x.NewSession()
	defer sess.Close()

	if err := sess.Begin(); err != nil {
		return 0, err
	}

	if _, err := sess.Insert(user); err != nil {
		return 0, err
	}

	if err := replaceUserPermissions(sess, user.Id, permissions); err != nil {
		return 0, err
	}

	if err := sess.Commit(); err != nil {
		return 0, err
	}

	return user.Id, nil
}

// UpdateUser 更新用户资料与权限；password 为空表示不修改密码。
func UpdateUser(user *User, password string, permissions []string) error {
	cols := []string{"username", "realname", "mobile"}

	if password != "" {
		user.Salt = util.RandStr(4, "cl")
		user.Password = util.EncodePassword(password, user.Salt)
		cols = append(cols, "password", "salt")
	}

	sess := x.NewSession()
	defer sess.Close()

	if err := sess.Begin(); err != nil {
		return err
	}

	if _, err := sess.ID(user.Id).Cols(cols...).Update(user); err != nil {
		return err
	}

	if err := replaceUserPermissions(sess, user.Id, permissions); err != nil {
		return err
	}

	if err := sess.Commit(); err != nil {
		return err
	}

	return nil
}

// DeleteUser 物理删除用户及其权限（软删除会让 username/mobile 的唯一索引无法复用）。
func DeleteUser(id int64) (int64, error) {
	sess := x.NewSession()
	defer sess.Close()

	if err := sess.Begin(); err != nil {
		return 0, err
	}

	if _, err := sess.Exec("DELETE FROM `user_permission` WHERE `user_id` = ?", id); err != nil {
		return 0, err
	}

	res, err := sess.Exec("DELETE FROM `user` WHERE `id` = ?", id)
	if err != nil {
		return 0, err
	}

	if err := sess.Commit(); err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

// GetUser 按账号（用户名或手机号）和密码校验用户。
func GetUser(account string, password string) (*User, error) {
	user := &User{}
	has, err := x.Where("username = ? OR mobile = ?", account, account).Get(user)

	if err != nil {
		// do nothing
	} else if !has {
		err = fmt.Errorf("user not found: %v", account)
	} else {
		pwd := util.EncodePassword(password, user.Salt)

		if pwd != user.Password {
			err = fmt.Errorf("password not matched: %v", account)
		}
	}

	if err != nil {
		return nil, err
	}

	return user, nil
}

func ChangeUserPassword(user *User, password string) error {
	var err error

	sess := x.NewSession()
	defer sess.Close()

	if err = sess.Begin(); err != nil {
		return err
	}

	u := &User{Password: util.EncodePassword(password, user.Salt)}
	if _, err = sess.ID(user.Id).Cols("password").Update(u); err != nil {
		return err
	}

	if err = sess.Commit(); err != nil {
		return err
	}

	return nil
}
