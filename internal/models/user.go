package models

import (
	"time"

	"zgia.net/book/internal/db"
)

// 用户管理接口返回
type UserResult struct {
	Id          int64     `json:"id"`
	Username    string    `json:"username"`
	Realname    string    `json:"realname"`
	Mobile      string    `json:"mobile"`
	Permissions []string  `json:"permissions"`
	IsAdmin     bool      `json:"is_admin"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func GetUser(user *db.User, permissions []string) *UserResult {
	isAdmin := user.Id == db.AdminUserID
	if isAdmin {
		permissions = db.PermissionCodes
	}
	if permissions == nil {
		permissions = []string{}
	}

	return &UserResult{
		Id:          user.Id,
		Username:    user.Username,
		Realname:    user.Realname,
		Mobile:      user.Mobile,
		Permissions: permissions,
		IsAdmin:     isAdmin,
		CreatedAt:   user.CreatedAt,
		UpdatedAt:   user.UpdatedAt,
	}
}

func ListUsers(page int, words string) (map[string]any, error) {
	users, err := db.QueryUsers(page, words)
	if err != nil {
		return nil, err
	}

	total, err := db.CountUsersByWords(words)
	if err != nil {
		return nil, err
	}

	ids := make([]int64, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.Id)
	}

	permissionMap, err := db.QueryPermissionsByUserIDs(ids)
	if err != nil {
		return nil, err
	}

	items := make([]*UserResult, 0, len(users))
	for _, user := range users {
		items = append(items, GetUser(user, permissionMap[user.Id]))
	}

	return map[string]any{
		"total": total,
		"items": items,
	}, nil
}
