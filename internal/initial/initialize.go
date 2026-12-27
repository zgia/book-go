package initial

import (
	"fmt"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/models"
)

// Get global configuration.
func Initialize(customConf string) error {
	if err := conf.Init(customConf); err != nil {
		return err
	}

	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)

	if err := db.NewEngine(); err != nil {
		return fmt.Errorf("init XORM: %v", err)
	}

	// 旧库的 user.permission 分级字段迁移到 user_permission 表。
	if err := db.MigrateUserPermission(); err != nil {
		return fmt.Errorf("migrate user permission: %v", err)
	}

	// 旧库补 comment 表（评论功能）；新库按 book.sql 建表。
	if err := db.MigrateComment(); err != nil {
		return fmt.Errorf("migrate comment table: %v", err)
	}
	if err := db.MigrateReading(); err != nil {
		return fmt.Errorf("migrate reading tables: %w", err)
	}

	if err := db.MigrateVolumeOrder(); err != nil {
		return fmt.Errorf("migrate volume order: %w", err)
	}
	if err := db.MigrateBookSummaryFormat(); err != nil {
		return fmt.Errorf("migrate book summary format: %w", err)
	}
	if err := db.MigrateChapterContentFormat(); err != nil {
		return fmt.Errorf("migrate chapter content format: %w", err)
	}

	// 旧库补 volume_illustration 表（卷插画）；并把已有的卷封面导入为无标题插画。
	if err := db.MigrateIllustration(); err != nil {
		return fmt.Errorf("migrate illustration table: %v", err)
	}
	if err := models.MigrateVolumeCoverToIllustration(); err != nil {
		return fmt.Errorf("import volume covers as illustrations: %v", err)
	}

	// 探测正文全文索引；不可用时搜索自动回退 LIKE，不影响启动。
	db.InitFTS()

	return nil
}
