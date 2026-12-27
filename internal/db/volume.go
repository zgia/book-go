package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"xorm.io/xorm"

	"zgia.net/book/internal/conf"
)

// 未指定位置的卷按 ID 追加。旧书首次调序前无需回写任何卷。
const volumeOrder = "volume.sort_order = 0, volume.sort_order, volume.id"

var ErrVolumePosition = errors.New("volume position out of range")

type Volume struct {
	Id        int64 `xorm:"pk autoincr"`
	BookID    int64 `xorm:"notnull default 0"`
	SortOrder int   `xorm:"notnull default 0"`
	Title     string
	Summary   string
	Cover     string
	CreatedAt time.Time `xorm:"created notnull"`
	UpdatedAt time.Time `xorm:"updated notnull"`
	DeletedAt time.Time `xorm:"deleted null"`
}

func MigrateVolumeOrder() error {
	exists, err := x.IsTableExist(new(Volume))
	if err != nil || !exists {
		return err
	}
	exists, err = x.Dialect().IsColumnExist(x.DB(), context.Background(), "volume", "sort_order")
	if err != nil || exists {
		return err
	}
	_, err = x.Exec("ALTER TABLE volume ADD COLUMN sort_order INT NOT NULL DEFAULT 0")
	return err
}

func (v *Volume) GetID() int64 {
	return v.Id
}

func (b *Volume) String() string {
	return fmt.Sprintf("Volume: %v, book_id: %d, %v", b.Title, b.BookID, b.Summary)
}

// QueryVolumes returns volumes in reading order.
func QueryVolumes(bookid int64) ([]*Volume, error) {
	var volumes []*Volume
	return volumes, x.Where("book_id=?", bookid).OrderBy(volumeOrder).Find(&volumes)
}

func QueryVolume(volumeid int64) (*Volume, error) {
	volume := &Volume{Id: volumeid}
	has, err := x.Get(volume)

	if err != nil {
		return nil, err
	}

	if !has {
		return nil, nil
	}

	return volume, nil
}

// position 从 1 开始。省略时（0）新卷追加，已有卷保留原位。
func UpdateVolume(volumeid int64, volume *Volume, position int) (int64, error) {
	_, err := x.Transaction(func(sess *xorm.Session) (any, error) {
		if volumeid == 0 {
			if _, err := sess.Insert(volume); err != nil {
				return nil, err
			}
			volumeid = volume.Id
		} else {
			if _, err := sess.ID(volumeid).Where("book_id=?", volume.BookID).
				Cols("title", "summary").Update(volume); err != nil {
				return nil, err
			}
		}
		if position == 0 {
			return nil, nil
		}
		return nil, moveVolume(sess, volume.BookID, volumeid, position)
	})
	if err != nil {
		return 0, err
	}
	return volumeid, nil
}

func moveVolume(sess *xorm.Session, bookID, volumeID int64, position int) error {
	var volumes []*Volume
	if conf.UseMySQL {
		sess.ForUpdate()
	}
	if err := sess.Where("book_id=?", bookID).Cols("id", "sort_order").
		OrderBy(volumeOrder).Find(&volumes); err != nil {
		return err
	}
	if position < 1 || position > len(volumes) {
		return ErrVolumePosition
	}

	// 按可见列表的位置插入，删除过卷留下的序号空缺不影响目标位置。
	from := -1
	for i, v := range volumes {
		if v.Id == volumeID {
			from = i
			break
		}
	}
	if from < 0 {
		return ErrVolumePosition
	}
	to := position - 1
	moved := volumes[from]
	if from < to {
		copy(volumes[from:to], volumes[from+1:to+1])
	} else {
		copy(volumes[to+1:from+1], volumes[to:from])
	}
	volumes[to] = moved
	for i, v := range volumes {
		if v.SortOrder != i+1 {
			if _, err := sess.Exec("UPDATE volume SET sort_order=? WHERE book_id=? AND id=? AND deleted_at IS NULL", i+1, bookID, v.Id); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteVolume deletes a Volume
func DeleteVolume(volumeid int64) (int64, error) {
	return x.Delete(Volume{Id: volumeid})
}

// UpdateVolumeCover 只更新 volume.cover 列（封面路径），空串表示没有封面。
func UpdateVolumeCover(volumeid int64, cover string) error {
	_, err := x.Exec("UPDATE volume SET cover=? WHERE id=?", cover, volumeid)
	return err
}
