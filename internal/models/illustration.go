package models

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"zgia.net/book/internal/covers"
	"zgia.net/book/internal/db"
	"zgia.net/book/internal/illustrations"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/util"
)

// IllustrationResult 是接口返回的插画信息。
type IllustrationResult struct {
	Id       int64  `json:"id"`
	FileID   string `json:"file_id"`
	Title    string `json:"title"`
	Caption  string `json:"caption"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	DispSize int64  `json:"display_size"`
	OrigSize int64  `json:"origin_size"`
	// Display 是展示版（WebP）地址，列表与大图浏览默认用它
	Display string `json:"display"`
	// Origin 是原图地址，需要带 Authorization 请求该接口取 blob
	Origin string `json:"origin"`
	// IsCover 表示这张插画被选为卷封面
	IsCover   bool   `json:"is_cover"`
	CreatedAt string `json:"created_at"`
}

// GetIllustration 把数据库记录转成接口结构。
func GetIllustration(item *db.VolumeIllustration, coverFileID string) *IllustrationResult {
	return &IllustrationResult{
		Id:       item.Id,
		FileID:   item.FileID,
		Title:    item.Title,
		Caption:  item.Caption,
		Width:    item.Width,
		Height:   item.Height,
		DispSize: item.DispSize,
		OrigSize: item.OrigSize,
		Display:  illustrations.DisplayURL(item.BookID, item.VolumeID, item.FileID),
		Origin: fmt.Sprintf("/book/%d/volume/%d/illustrations/%d/origin",
			item.BookID, item.VolumeID, item.Id),
		IsCover:   coverFileID != "" && coverFileID == item.FileID,
		CreatedAt: item.CreatedAt.Format("2006-01-02 15:04:05"),
	}
}

// getIllustrationList 把一组插画记录转成接口结构；coverFileID 用于标记哪张是封面。
func getIllustrationList(items []*db.VolumeIllustration, cover string) []*IllustrationResult {
	if len(items) == 0 {
		return nil
	}

	fileID := volumeCoverFileIDFromPath(cover)
	results := make([]*IllustrationResult, 0, len(items))
	for _, item := range items {
		results = append(results, GetIllustration(item, fileID))
	}
	return results
}

// volumeCoverFileIDFromPath 从封面路径里取出所选插画的 file_id（不是插画路径时返回空）。
func volumeCoverFileIDFromPath(cover string) string {
	if !isIllustrationPath(cover) {
		return ""
	}
	base := filepath.Base(filepath.ToSlash(strings.SplitN(cover, "?", 2)[0]))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// ListIllustrations 返回某卷全部插画（自然顺序）。
func ListIllustrations(bookid, volumeid int64, coverFileID string) ([]*IllustrationResult, error) {
	items, err := db.QueryVolumeIllustrations(volumeid)
	if err != nil {
		return nil, err
	}

	results := make([]*IllustrationResult, 0, len(items))
	for _, item := range items {
		results = append(results, GetIllustration(item, coverFileID))
	}
	return results, nil
}

// UploadIllustration 保存一张插画：写文件 + 写记录。
// 调用方负责读文件头并判断大小；head 之后的内容从 rest 继续读。
func UploadIllustration(bookid, volumeid int64, head []byte, rest io.Reader, title, caption string) (*db.VolumeIllustration, *illustrations.SaveResult, error) {
	fileID, err := illustrations.NewFileID()
	if err != nil {
		return nil, nil, err
	}

	result, err := illustrations.Save(bookid, volumeid, fileID, head, rest)
	if err != nil {
		return nil, nil, err
	}

	item := &db.VolumeIllustration{
		BookID:   bookid,
		VolumeID: volumeid,
		FileID:   fileID,
		Title:    strings.TrimSpace(title),
		Caption:  strings.TrimSpace(caption),
		Width:    result.Width,
		Height:   result.Height,
		OrigSize: result.OrigSize,
		DispSize: result.DispSize,
	}
	if err := db.InsertIllustration(item); err != nil {
		// 记录写失败时清掉刚落的文件，避免留下孤儿文件
		_ = illustrations.Remove(bookid, volumeid, fileID)
		return nil, nil, err
	}

	return item, result, nil
}

// DeleteVolumeIllustration 删除一张插画及其文件；如果它是封面，同时清空封面。
func DeleteVolumeIllustration(item *db.VolumeIllustration, coverFileID string) error {
	if err := db.DeleteIllustration(item.Id); err != nil {
		return err
	}

	if coverFileID != "" && coverFileID == item.FileID {
		if err := db.ClearVolumeCover(item.VolumeID); err != nil {
			return err
		}
	}

	// 记录已删除，文件删除失败只记录日志，不阻塞用户操作
	if err := illustrations.Remove(item.BookID, item.VolumeID, item.FileID); err != nil {
		log.Warnf("remove illustration files of %v: %v", item, err)
	}

	return nil
}

// SetVolumeCoverFromIllustration 把某张插画设为卷封面，写回 volume.cover。
func SetVolumeCoverFromIllustration(volume *db.Volume, item *db.VolumeIllustration) (string, error) {
	// 封面存的是插画的访问路径，读图时与插画列表用同一个地址，便于浏览器缓存复用
	path := illustrations.DisplayURL(item.BookID, item.VolumeID, item.FileID)
	if err := db.UpdateVolumeCover(volume.Id, path); err != nil {
		return "", err
	}
	return path, nil
}

// RemoveVolumeIllustrations 删除某卷的全部插画记录与文件，卷或图书被删除时调用。
func RemoveVolumeIllustrations(bookid, volumeid int64) {
	illustrations.RemoveVolume(bookid, volumeid)
}

// RemoveAllVolumeIllustrations 删除一本书下所有卷的插画文件（图书被删除时调用）。
func RemoveAllVolumeIllustrations(bookid int64) {
	if err := illustrations.RemoveBook(bookid); err != nil {
		log.Warnf("remove illustrations of book(%d): %v", bookid, err)
	}
}

// errCoverFileMissing 表示库里记录了封面路径，但磁盘上没有对应文件。
var errCoverFileMissing = errors.New("cover file not found")

// ImportResult 是旧封面迁移的统计结果。
type ImportResult struct {
	Imported int
	Skipped  int
	Failed   int
}

// MigrateVolumeCoverToIllustration 把已有的卷封面文件导入为「无标题插画」。
//
// 封面文件（volume/<book_id>/<volume_id>.jpg|png|webp）本身不动，只复制一份到插画的
// 展示版目录并登记记录，因此旧页面的封面地址继续有效；volume.cover 保持不变，
// 前端按「是否等于某张插画的展示版地址」判断是否已选封面。
//
// 幂等：同一卷已登记过同名文件时跳过，重启不会重复导入。
func MigrateVolumeCoverToIllustration() error {
	roots, err := db.QueryBookIDsWithVolumeCovers()
	if err != nil {
		return err
	}

	total := ImportResult{}
	for _, root := range roots {
		bookid, volumeid := root.BookID, root.VolumeID

		stored, err := db.QueryVolumeCover(bookid, volumeid)
		if err != nil || stored == "" {
			continue
		}

		// 已经指向插画展示版的封面说明迁移过了，不能重复导入
		if isIllustrationPath(stored) {
			total.Skipped++
			continue
		}

		fileID := legacyCoverFileID(stored, volumeid)
		if fileID == "" {
			total.Skipped++
			continue
		}

		exists, err := db.IllustrationExists(bookid, fileID)
		if err != nil {
			return err
		}
		if exists {
			total.Skipped++
			continue
		}

		err = importLegacyCover(bookid, volumeid, stored, fileID)
		if errors.Is(err, errCoverFileMissing) {
			// 库里有封面路径、磁盘上却没有文件（历史脏数据），跳过即可
			total.Skipped++
			continue
		}
		if err != nil {
			log.Warnf("import legacy cover of book(%d) volume(%d): %v", bookid, volumeid, err)
			total.Failed++
			continue
		}
		total.Imported++
	}

	if total.Imported > 0 || total.Failed > 0 {
		log.Infof("旧卷封面导入插画：成功 %d，跳过 %d，失败 %d", total.Imported, total.Skipped, total.Failed)
	}
	return nil
}

// legacyCoverFileID 为旧封面生成稳定的 file_id，保证重复导入时能识别。
//
// file_id 必须带上卷 ID：历史数据里存在多个卷共用同一张 cover 的情况，
// 只按文件名生成会让后来的卷被判成「已导入」而丢图。
// 例如 /images/covers/volume/16/33.jpg + 卷 33 → legacy-33-33。
func legacyCoverFileID(stored string, volumeid int64) string {
	base := filepath.Base(filepath.ToSlash(stored))
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if name == "" {
		return ""
	}
	return fmt.Sprintf("legacy-%d-%s", volumeid, name)
}

// isIllustrationPath 判断封面路径是否已经是插画的展示版。
func isIllustrationPath(cover string) bool {
	return strings.Contains(filepath.ToSlash(strings.SplitN(cover, "?", 2)[0]),
		"/"+illustrations.DisplaysDir+"/")
}

// importLegacyCover 把一张旧封面复制成插画（展示版统一转 WebP，原图不复制）。
func importLegacyCover(bookid, volumeid int64, stored, fileID string) error {
	// 旧封面在公开目录里，路径形如 /images/covers/volume/16/33.jpg
	rel := strings.TrimPrefix(filepath.ToSlash(stored), covers.URLPrefix)
	src := filepath.Join(covers.Root(), filepath.FromSlash(rel))
	if !util.IsFile(src) {
		return fmt.Errorf("%w: %s", errCoverFileMissing, src)
	}

	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}

	head := data
	if len(head) > 512 {
		head = head[:512]
	}

	// 复用插画保存逻辑生成展示版；原图按同一内容复制保存
	result, err := illustrations.Save(bookid, volumeid, fileID, head, bytes.NewReader(data[len(head):]))
	if err != nil {
		return err
	}

	if err := db.InsertIllustration(&db.VolumeIllustration{
		BookID:   bookid,
		VolumeID: volumeid,
		FileID:   fileID,
		Title:    "",
		Width:    result.Width,
		Height:   result.Height,
		OrigSize: result.OrigSize,
		DispSize: result.DispSize,
	}); err != nil {
		_ = illustrations.Remove(bookid, volumeid, fileID)
		return err
	}

	// 让卷封面指向这张插画的展示版：之后封面就由插画统一管理，
	// 用户在插画里换封面时不会再和旧文件产生歧义。
	if err := db.UpdateVolumeCover(volumeid, illustrations.DisplayURL(bookid, volumeid, fileID)); err != nil {
		return err
	}

	return nil
}
