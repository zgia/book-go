package models

import (
	"zgia.net/book/internal/db"
)

// 接口返回
type CategoryResult struct {
	Id        int64  `json:"id"`
	ParentID  int64  `json:"parent_id"`
	Title     string `json:"title"`
	BookCount int64  `json:"book_count"`
	IsHidden  int64  `json:"is_hidden"`
}

func ListCategories() ([]*CategoryResult, int64, error) {

	categories, err := db.QueryCategories()

	if err != nil {
		return nil, 0, err
	}

	count, err := db.QueryCountsByCategory()
	if err != nil {
		return nil, 0, err
	}

	// Include books without a matching category in the overall count.
	var total int64
	for _, n := range count {
		total += n
	}

	vr := make([]*CategoryResult, len(categories))

	for i, v := range categories {
		vr[i] = &CategoryResult{
			Id:        v.Id,
			ParentID:  v.ParentID,
			Title:     v.Title,
			BookCount: count[v.Id],
			IsHidden:  v.IsHidden,
		}
	}

	return vr, total, nil
}
