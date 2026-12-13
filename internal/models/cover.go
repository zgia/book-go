package models

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"zgia.net/book/internal/covers"
	"zgia.net/book/internal/db"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/util"
)

// book 表与 volume 表都有 cover 列，存放封面的访问路径（如 /images/covers/book/12.jpg），
// 为空表示没有封面。上传后把真实路径写回该列，前端直接拿 cover 渲染图片。

// CoverSource 是待保存的封面数据。
type CoverSource struct {
	// FileName 是客户端上传的原始文件名，仅用于日志。
	FileName string
	// Reader 提供图片内容，由调用方负责关闭。
	Reader interface {
		Read(p []byte) (n int, err error)
	}
}

// BookCover 是图书封面的读写操作结果。
type BookCover struct {
	BookID int64  `json:"book_id"`
	Cover  string `json:"cover"`
	Exists bool   `json:"exists"`
}

// BookCoverPath 返回图书封面当前的访问路径（可能为空）。
func BookCoverPath(book *db.Book) string {
	ext, ok := covers.Find(covers.BookDir(), covers.BookName(book.Id, ""))
	if !ok {
		return ""
	}
	return coverURL(book.Cover, covers.Path("book", covers.BookName(book.Id, ext)))
}

// VolumeCoverPath 返回卷封面当前的访问路径。
func VolumeCoverPath(volume *db.Volume) string {
	return VolumeCoverURL(volume.BookID, volume.Id, volume.Cover)
}

// VolumeCoverPathStrict 是启用插画之后的封面解析：
// 卷有插画记录时，cover 列就是唯一依据（空表示没选封面），
// 不再回退到约定命名的旧文件，否则删掉插画封面后旧图又会冒出来。
func VolumeCoverPathStrict(volume *db.Volume) string {
	total, err := db.CountVolumeIllustrations(volume.Id)
	if err != nil || total == 0 {
		// 没有插画（或查询失败）时保持旧行为，兼容手工放置的封面文件
		return VolumeCoverPath(volume)
	}

	if volume.Cover == "" {
		return ""
	}
	return filepath.ToSlash(strings.SplitN(volume.Cover, "?", 2)[0])
}

// VolumeCoverURL 根据库里的 cover 列与磁盘上的实际文件决定卷封面路径。
func VolumeCoverURL(bookid, volumeid int64, stored string) string {
	ext, ok := covers.Find(covers.VolumeDir(bookid), covers.VolumeName(volumeid, ""))
	if !ok {
		return ""
	}
	return coverURL(stored, covers.Path("volume", strconv.FormatInt(bookid, 10), covers.VolumeName(volumeid, ext)))
}

// coverURL 优先使用库中记录的路径（目录或前缀可迁移），
// 库中为空时退回按约定拼出的路径；文件是否存在已由调用方确认。
func coverURL(stored, expected string) string {
	if stored != "" {
		return filepath.ToSlash(stored)
	}
	return expected
}

// SaveBookCover 保存图书封面，并把路径写回 book.cover。
func SaveBookCover(book *db.Book, head []byte, r interface {
	Read(p []byte) (n int, err error)
}) (*BookCover, error) {
	ext, err := covers.DetectExt(head)
	if err != nil {
		return nil, err
	}

	name := covers.BookName(book.Id, "")
	path, err := covers.Save(covers.BookDir(), name, ext, r)
	if err != nil {
		return nil, err
	}
	log.Infof("save book(%d) cover: %s", book.Id, path)

	url := covers.Path("book", filepath.Base(path))
	if err := db.UpdateBookCover(book.Id, url); err != nil {
		return nil, err
	}

	return &BookCover{BookID: book.Id, Cover: url, Exists: true}, nil
}

// DeleteBookCover 删除图书封面，并清空 book.cover。
func DeleteBookCover(book *db.Book) (*BookCover, error) {
	if _, err := covers.Remove(covers.BookDir(), covers.BookName(book.Id, "")); err != nil {
		return nil, err
	}
	if err := db.UpdateBookCover(book.Id, ""); err != nil {
		return nil, err
	}

	return &BookCover{BookID: book.Id}, nil
}

// SaveVolumeCover 保存卷封面，并把路径写回 volume.cover。
func SaveVolumeCover(volume *db.Volume, head []byte, r interface {
	Read(p []byte) (n int, err error)
}) (*VolumeCover, error) {
	ext, err := covers.DetectExt(head)
	if err != nil {
		return nil, err
	}

	dir := covers.VolumeDir(volume.BookID)
	name := covers.VolumeName(volume.Id, "")
	path, err := covers.Save(dir, name, ext, r)
	if err != nil {
		return nil, err
	}
	log.Infof("save volume(%d) of book(%d) cover: %s", volume.Id, volume.BookID, path)

	url := covers.Path("volume", strconv.FormatInt(volume.BookID, 10), filepath.Base(path))
	if err := db.UpdateVolumeCover(volume.Id, url); err != nil {
		return nil, err
	}

	return &VolumeCover{BookID: volume.BookID, VolumeID: volume.Id, Cover: url, Exists: true}, nil
}

// DeleteVolumeCover 删除卷封面，并清空 volume.cover。
func DeleteVolumeCover(volume *db.Volume) (*VolumeCover, error) {
	if _, err := covers.Remove(covers.VolumeDir(volume.BookID), covers.VolumeName(volume.Id, "")); err != nil {
		return nil, err
	}
	if err := db.UpdateVolumeCover(volume.Id, ""); err != nil {
		return nil, err
	}

	return &VolumeCover{BookID: volume.BookID, VolumeID: volume.Id}, nil
}

// VolumeCover 是卷封面的读写操作结果。
type VolumeCover struct {
	BookID   int64  `json:"book_id"`
	VolumeID int64  `json:"volume_id"`
	Cover    string `json:"cover"`
	Exists   bool   `json:"exists"`
}

func (c *VolumeCover) String() string {
	return fmt.Sprintf("volume(%d) of book(%d) cover: %s", c.VolumeID, c.BookID, c.Cover)
}

// RemoveVolumeCoverFiles 删除一本卷的全部封面文件（不涉及数据库）。
// 卷被删除后调用，清理残留图片。
func RemoveVolumeCoverFiles(bookid, volumeid int64) {
	if _, err := covers.Remove(covers.VolumeDir(bookid), covers.VolumeName(volumeid, "")); err != nil {
		log.Warnf("remove cover of volume(%d) of book(%d): %v", volumeid, bookid, err)
	}
}

// RemoveBookCovers 删除一本书的封面以及它所有卷的封面文件（不涉及数据库）。
// 图书被删除后调用；数据库行已删除，这里只做磁盘清理。
func RemoveBookCovers(bookid int64) {
	if _, err := covers.Remove(covers.BookDir(), covers.BookName(bookid, "")); err != nil {
		log.Warnf("remove cover of book(%d): %v", bookid, err)
	}

	// 卷插画的展示版在卷目录下，原图在私有目录，两边都要清
	RemoveAllVolumeIllustrations(bookid)

	dir := covers.VolumeDir(bookid)
	if !util.IsDir(dir) {
		return
	}

	// 卷目录下只有 <volume_id>.jpg|png，整目录删除即可
	if err := os.RemoveAll(dir); err != nil {
		log.Warnf("remove volume covers of book(%d): %v", bookid, err)
		return
	}

	// 顺手清掉可能为空的 volume 目录
	_ = os.Remove(filepath.Dir(dir))
}
