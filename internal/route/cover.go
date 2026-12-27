package route

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/covers"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

// 封面文件按约定存放，由前端静态服务（nginx / vite）以 /images/covers/** 提供：
//
//	图书封面  /images/covers/book/<book_id>.jpg|png|webp
//	卷封面    /images/covers/volume/<book_id>/<volume_id>/illustrations/<file_id>.webp
//
// 上传成功后把真实路径写回 book.cover / volume.cover，接口返回完整的图书或卷，
// 前端可以直接用返回值刷新封面，不必再请求一次。

// partFile 读出 multipart 文件的开头若干字节并保留剩余内容。
type partFile struct {
	name string
	head []byte
	rest io.ReadCloser
}

// close 释放上传文件的句柄。
func (p *partFile) close() {
	if p != nil && p.rest != nil {
		p.rest.Close()
	}
}

// read 拼回完整内容：文件头 + 剩余部分。
func (p *partFile) read() io.Reader {
	return io.MultiReader(bytes.NewReader(p.head), p.rest)
}

// readCoverFile 解析封面上传请求（multipart 字段名 file），
// 失败时已写好 JSON 响应，调用方拿到 err 直接返回即可。
func readCoverFile(c *gin.Context) (*partFile, error) {
	// 限制整个请求体的大小（非文件字段、边界等也计入）；
	// 只多留 1MB 给请求头之外的开销，超过即拒绝。
	maxBody := covers.MaxSize() + (1 << 20)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)

	fh, err := c.FormFile("file")
	if err != nil {
		if isTooLarge(err) {
			Json400(c, fmt.Sprintf("Cover is too large, the limit is %d KB", covers.MaxSize()>>10))
		} else {
			Json400(c, "Missing cover file in field \"file\"")
		}
		return nil, err
	}

	if fh.Size > covers.MaxSize() {
		Json400(c, fmt.Sprintf("Cover is too large, the limit is %d KB", covers.MaxSize()>>10))
		return nil, fmt.Errorf("cover %q is %d bytes, limit is %d", fh.Filename, fh.Size, covers.MaxSize())
	}

	file, err := fh.Open()
	if err != nil {
		Json500(c, fmt.Sprintf("Open uploaded cover: %s", err.Error()))
		return nil, err
	}

	// 只预读文件头用于识别格式，剩余内容流式写盘，不会把整张图放进内存。
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil // 文件不足 512 字节，按实际长度识别即可
	}
	if err != nil && !errors.Is(err, io.EOF) {
		file.Close()
		Json500(c, fmt.Sprintf("Read uploaded cover: %s", err.Error()))
		return nil, err
	}

	return &partFile{name: fh.Filename, head: head[:n], rest: file}, nil
}

// isTooLarge 判断错误是否来自 http.MaxBytesReader。
func isTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge) || errors.Is(err, multipart.ErrMessageTooLarge)
}

// UploadBookCover 上传图书封面：POST /book/:book_id/cover（multipart，字段 file）。
func UploadBookCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	file, err := readCoverFile(c)
	if err != nil {
		return
	}
	defer file.close()

	if _, err = models.SaveBookCover(book, file.head, file.read()); err != nil {
		Json400(c, fmt.Sprintf("Save cover(%s) of book(%d): %s", file.name, bookid, err.Error()))
		return
	}

	// 重新查询，返回带封面路径的完整图书
	if book = BookExists(c, bookid); book == nil {
		return
	}

	Json200(c, models.GetBook(book))
}

// GetBookCover 返回图书封面信息：GET /book/:book_id/cover。
func GetBookCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	cover := models.BookCoverPath(book)
	Json200(c, models.BookCover{BookID: bookid, Cover: cover, Exists: cover != ""})
}

// DeleteBookCover 删除图书封面：DELETE /book/:book_id/cover。
func DeleteBookCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	result, err := models.DeleteBookCover(book)
	if err != nil {
		Json500(c, fmt.Sprintf("Delete cover of book(%d): %s", bookid, err.Error()))
		return
	}

	Json200(c, result)
}

// UploadVolumeCover 上传卷封面：POST /book/:book_id/volume/:volume_id/cover（multipart，字段 file）。
func UploadVolumeCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	file, err := readCoverFile(c)
	if err != nil {
		return
	}
	defer file.close()

	if err = models.SaveVolumeCover(volume, file.head, file.rest); err != nil {
		Json400(c, fmt.Sprintf("Save cover(%s) of volume(%d): %s", file.name, volumeid, err.Error()))
		return
	}

	if volume = VolumeExists(c, bookid, volumeid); volume == nil {
		return
	}

	Json200(c, models.GetVolume(volume))
}

// GetVolumeCover 返回卷封面信息：GET /book/:book_id/volume/:volume_id/cover。
func GetVolumeCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	cover := models.GetVolume(volume).Cover
	Json200(c, models.VolumeCover{BookID: bookid, VolumeID: volumeid, Cover: cover, Exists: cover != ""})
}

// DeleteVolumeCover 删除卷封面：DELETE /book/:book_id/volume/:volume_id/cover。
func DeleteVolumeCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	result, err := models.DeleteVolumeCover(volume)
	if err != nil {
		Json500(c, fmt.Sprintf("Delete cover of volume(%d): %s", volumeid, err.Error()))
		return
	}

	Json200(c, result)
}
