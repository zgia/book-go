package db

import (
	"fmt"
	"time"

	"zgia.net/book/internal/conf"
	log "zgia.net/book/internal/logger"
)

// VolumeIllustration 是卷的插画。
//
// 每张插画有展示版（公开的 WebP，见 internal/illustrations）和原图（orig/）。
// FileID 是两份文件共用的文件名主体。
// volume.cover 保存该插画的展示图 URL，为空表示没有从插画里选封面。
type VolumeIllustration struct {
	Id        int64     `xorm:"pk autoincr"`
	BookID    int64     `xorm:"notnull default 0 index"`
	VolumeID  int64     `xorm:"notnull default 0 index"`
	FileID    string    `xorm:"notnull default '' index"`
	Title     string    `xorm:"notnull default ''"`
	Caption   string    `xorm:"null"`
	Width     int       `xorm:"notnull default 0"`
	Height    int       `xorm:"notnull default 0"`
	OrigSize  int64     `xorm:"notnull default 0"`
	DispSize  int64     `xorm:"notnull default 0"`
	CreatedAt time.Time `xorm:"created notnull"`
	UpdatedAt time.Time `xorm:"updated notnull"`
	DeletedAt time.Time `xorm:"deleted null"`
}

func (i *VolumeIllustration) String() string {
	return fmt.Sprintf("Illustration: %d, book_id: %d, volume_id: %d, file: %s", i.Id, i.BookID, i.VolumeID, i.FileID)
}

// MigrateIllustration 幂等地创建 volume_illustration 表。
func MigrateIllustration() error {
	var ddl []string

	if conf.UseSQLite {
		ddl = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`volume_illustration`" + ` (
				` + "`id`" + ` INTEGER PRIMARY KEY AUTOINCREMENT,
				` + "`book_id`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`volume_id`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`file_id`" + ` VARCHAR(32) NOT NULL DEFAULT '',
				` + "`title`" + ` VARCHAR(255) NOT NULL DEFAULT '',
				` + "`caption`" + ` TEXT NULL,
				` + "`width`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`height`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`orig_size`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`disp_size`" + ` INTEGER NOT NULL DEFAULT 0,
				` + "`created_at`" + ` DATETIME NOT NULL DEFAULT (datetime('now', 'localtime')),
				` + "`updated_at`" + ` DATETIME NOT NULL DEFAULT (datetime('now', 'localtime')),
				` + "`deleted_at`" + ` DATETIME DEFAULT NULL
			)`,
			"CREATE INDEX IF NOT EXISTS `idx_illu_volume` ON `volume_illustration` (`volume_id`)",
			"CREATE INDEX IF NOT EXISTS `idx_illu_book` ON `volume_illustration` (`book_id`)",
			"CREATE UNIQUE INDEX IF NOT EXISTS `idx_illu_file` ON `volume_illustration` (`book_id`, `file_id`)",
			`CREATE TRIGGER IF NOT EXISTS ` + "`trg_illu_updated_at`" + `
				AFTER UPDATE ON ` + "`volume_illustration`" + ` FOR EACH ROW
				WHEN NEW.` + "`updated_at`" + ` IS OLD.` + "`updated_at`" + `
				BEGIN
					UPDATE ` + "`volume_illustration`" + ` SET ` + "`updated_at`" + ` = datetime('now', 'localtime') WHERE ` + "`id`" + ` = NEW.` + "`id`" + `;
				END`,
		}
	} else {
		ddl = []string{
			`CREATE TABLE IF NOT EXISTS ` + "`volume_illustration`" + ` (
				` + "`id`" + ` BIGINT NOT NULL AUTO_INCREMENT,
				` + "`book_id`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`volume_id`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`file_id`" + ` VARCHAR(32) NOT NULL DEFAULT '',
				` + "`title`" + ` VARCHAR(255) NOT NULL DEFAULT '',
				` + "`caption`" + ` TEXT NULL,
				` + "`width`" + ` INT NOT NULL DEFAULT 0,
				` + "`height`" + ` INT NOT NULL DEFAULT 0,
				` + "`orig_size`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`disp_size`" + ` BIGINT NOT NULL DEFAULT 0,
				` + "`created_at`" + ` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
				` + "`updated_at`" + ` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
				` + "`deleted_at`" + ` DATETIME NULL DEFAULT NULL,
				PRIMARY KEY (` + "`id`" + `),
				KEY ` + "`idx_illu_volume`" + ` (` + "`volume_id`" + `),
				KEY ` + "`idx_illu_book`" + ` (` + "`book_id`" + `),
				UNIQUE KEY ` + "`idx_illu_file`" + ` (` + "`book_id`" + `, ` + "`file_id`" + `)
			) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci`,
		}
	}

	for _, stmt := range ddl {
		if _, err := x.Exec(stmt); err != nil {
			return fmt.Errorf("create volume_illustration table: %w", err)
		}
	}

	log.Infof("数据库迁移：已创建 volume_illustration 表")

	return nil
}

// QueryVolumeIllustrations 返回某卷的全部插画，按插入顺序（自然顺序）。
func QueryVolumeIllustrations(volumeid int64) ([]*VolumeIllustration, error) {
	var items []*VolumeIllustration
	err := x.Where("volume_id=?", volumeid).Asc("id").Find(&items)
	return items, err
}

// QueryIllustration 按 ID 与卷查询一张插画，不存在时返回 nil。
func QueryIllustration(bookid, volumeid, illustid int64) (*VolumeIllustration, error) {
	item := &VolumeIllustration{Id: illustid}
	has, err := x.Where("book_id=? AND volume_id=?", bookid, volumeid).Get(item)
	if err != nil || !has {
		return nil, err
	}
	return item, nil
}

// InsertIllustration 上传卷封面时，在同一事务内新增插画并设置封面。
func InsertIllustration(item *VolumeIllustration, cover string) error {
	if cover == "" {
		_, err := x.Insert(item)
		return err
	}
	sess := x.NewSession()
	defer sess.Close()
	if err := sess.Begin(); err != nil {
		return err
	}
	defer sess.Rollback()
	if _, err := sess.Insert(item); err != nil {
		return err
	}
	result, err := sess.Exec("UPDATE volume SET cover=? WHERE id=? AND book_id=? AND deleted_at IS NULL", cover, item.VolumeID, item.BookID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("volume %d not found", item.VolumeID)
	}
	return sess.Commit()
}

// UpdateIllustrationMeta 只更新标题与说明。
func UpdateIllustrationMeta(illustid int64, title, caption string) error {
	_, err := x.Exec("UPDATE volume_illustration SET title=?, caption=? WHERE id=?", title, caption, illustid)
	return err
}

// DeleteIllustration 删除一张插画记录（硬删除：对应的文件也会一起删掉）。
func DeleteIllustration(illustid int64) error {
	_, err := x.Exec("DELETE FROM volume_illustration WHERE id=?", illustid)
	return err
}

// CountVolumeIllustrations 返回某卷的插画数量。
func CountVolumeIllustrations(volumeid int64) (int64, error) {
	return x.Where("volume_id=?", volumeid).Count(&VolumeIllustration{})
}

// ClearVolumeCover 把卷封面清空（选中的插画被删除时调用）。
func ClearVolumeCover(volumeid int64) error {
	return UpdateVolumeCover(volumeid, "")
}

// CountIllustrationsByVolumeIDs 返回一组卷各自的插画数量，用于列表一次性取数。
func CountIllustrationsByVolumeIDs(volumeids []int64) (map[int64]int, error) {
	result := make(map[int64]int, len(volumeids))
	if len(volumeids) == 0 {
		return result, nil
	}

	var rows []struct {
		VolumeID int64 `xorm:"volume_id"`
		Total    int   `xorm:"total"`
	}
	err := x.Table("volume_illustration").
		Select("volume_id, COUNT(*) AS total").
		In("volume_id", volumeids).
		GroupBy("volume_id").
		Find(&rows)
	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		result[row.VolumeID] = row.Total
	}
	return result, nil
}

// QueryIllustrationGroups 一次性取出多卷的插画，按 volume_id 分组（每卷内部按 id 升序）。
func QueryIllustrationGroups(volumeids []int64) (map[int64][]*VolumeIllustration, error) {
	result := make(map[int64][]*VolumeIllustration, len(volumeids))
	if len(volumeids) == 0 {
		return result, nil
	}

	var items []*VolumeIllustration
	if err := x.In("volume_id", volumeids).Asc("id").Find(&items); err != nil {
		return nil, err
	}
	for _, item := range items {
		result[item.VolumeID] = append(result[item.VolumeID], item)
	}
	return result, nil
}

// IllustrationExists 判断某本书下是否已登记过该 file_id 的插画（迁移去重用）。
func IllustrationExists(bookid int64, fileID string) (bool, error) {
	return x.Where("book_id=? AND file_id=?", bookid, fileID).Exist(&VolumeIllustration{})
}

// QueryVolumeCover 返回某卷的 cover 列，不存在时返回空串。
func QueryVolumeCover(bookid, volumeid int64) (string, error) {
	type row struct {
		Cover string `xorm:"cover"`
	}
	var rows []row
	err := x.Table("volume").Select("cover").
		Where("id=? AND book_id=?", volumeid, bookid).
		Limit(1).Find(&rows)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0].Cover, nil
}

// VolumeCoverRef 是带封面引用的卷，供旧封面迁移遍历。
type VolumeCoverRef struct {
	BookID   int64 `xorm:"book_id"`
	VolumeID int64 `xorm:"id"`
}

// QueryBookIDsWithVolumeCovers 返回所有设置了封面的卷（book_id + volume_id）。
func QueryBookIDsWithVolumeCovers() ([]VolumeCoverRef, error) {
	var refs []VolumeCoverRef
	err := x.Table("volume").Select("book_id, id").
		Where("cover <> ''").
		Find(&refs)
	return refs, err
}
