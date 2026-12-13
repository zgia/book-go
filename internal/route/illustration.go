package route

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	"zgia.net/book/internal/illustrations"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

// volumeCoverFileID 从卷的 cover 列解析出所选插画的 file_id。
//
// 封面有两种来源：
//   - 从插画里选：cover = /images/covers/volume/<bid>/<vid>/illustrations/<file_id>.webp
//   - 旧数据：cover = /images/covers/volume/<bid>/<vid>.jpg（迁移后会变成 legacy-<vid> 插画）
//
// 解析不出来时返回空串，表示当前封面不对应任何插画。
func volumeCoverFileID(cover string) string {
	clean := filepath.ToSlash(strings.SplitN(cover, "?", 2)[0])
	if !strings.Contains(clean, "/"+illustrations.DisplaysDir+"/") {
		return ""
	}
	base := filepath.Base(clean)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// stringsHasForm 判断表单里是否带了该字段。
func stringsHasForm(c *gin.Context, key string) bool {
	if _, ok := c.GetPostForm(key); ok {
		return true
	}
	return false
}

// 卷插画接口。
//
//	GET    /book/:book_id/volume/:volume_id/illustrations            列表
//	POST   /book/:book_id/volume/:volume_id/illustrations            批量上传（multipart，字段 files）
//	PATCH  /book/:book_id/volume/:volume_id/illustrations/:illust_id 改标题/说明
//	DELETE /book/:book_id/volume/:volume_id/illustrations/:illust_id 删除
//	GET    /book/:book_id/volume/:volume_id/illustrations/:illust_id/origin 原图（鉴权）
//	POST   /book/:book_id/volume/:volume_id/illustrations/:illust_id/cover  设为封面

// ListIllustrations 返回某卷全部插画（自然顺序）。
func ListIllustrations(c *gin.Context) {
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

	items, err := models.ListIllustrations(bookid, volumeid, volumeCoverFileID(volume.Cover))
	if err != nil {
		Json500(c, fmt.Sprintf("List illustrations of volume(%d): %s", volumeid, err.Error()))
		return
	}

	Json200(c, gin.H{"items": items, "total": len(items)})
}

// UploadIllustrations 批量上传插画：multipart 字段 files 可重复。
//
// 每张图独立处理，单张失败不影响其他图，响应里分别返回成功与失败明细。
func UploadIllustrations(c *gin.Context) {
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

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, illustrations.MaxMemory())

	form, err := c.MultipartForm()
	if err != nil {
		if isTooLarge(err) {
			Json400(c, fmt.Sprintf("Upload is too large, the limit is %d MB", illustrations.MaxMemory()>>20))
		} else {
			Json400(c, fmt.Sprintf("Parse upload: %s", err.Error()))
		}
		return
	}
	defer form.RemoveAll()

	files := form.File["files"]
	if len(files) == 0 {
		Json400(c, `Missing illustration files in field "files"`)
		return
	}
	if len(files) > illustrations.MaxBatch() {
		Json400(c, fmt.Sprintf("Too many files: %d, the limit is %d per upload", len(files), illustrations.MaxBatch()))
		return
	}

	// 标题与文件按顺序对应：titles 可以比 files 少，缺少的视为空
	titles := form.Value["titles"]

	created := make([]*models.IllustrationResult, 0, len(files))
	failed := make([]gin.H, 0)

	for idx, fh := range files {
		title := ""
		if idx < len(titles) {
			title = titles[idx]
		}

		item, reason, err := saveOneIllustration(bookid, volumeid, fh, title)
		if err != nil {
			failed = append(failed, gin.H{"name": fh.Filename, "reason": reason})
			continue
		}
		created = append(created, models.GetIllustration(item, ""))
	}

	Json200(c, gin.H{
		"items":   created,
		"failed":  failed,
		"created": len(created),
	})
}

// saveOneIllustration 校验并保存单张插画，返回失败原因（已本地化前的英文短句）。
func saveOneIllustration(bookid, volumeid int64, fh *multipart.FileHeader, title string) (*db.VolumeIllustration, string, error) {
	if fh.Size > illustrations.MaxOriginSize() {
		return nil, fmt.Sprintf("larger than %d MB", illustrations.MaxOriginSize()>>20), fmt.Errorf("too large")
	}

	file, err := fh.Open()
	if err != nil {
		return nil, "open failed", err
	}
	defer file.Close()

	head := make([]byte, 512)
	n, rerr := io.ReadFull(file, head)
	if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) && !errors.Is(rerr, io.EOF) {
		return nil, "read failed", rerr
	}
	head = head[:n]

	item, _, err := models.UploadIllustration(bookid, volumeid, head, file, title, "")
	if err != nil {
		if errors.Is(err, illustrations.ErrUnsupported) {
			return nil, "not a supported image (jpg/png/webp)", err
		}
		return nil, err.Error(), err
	}

	return item, "", nil
}

// UpdateIllustration 修改插画的标题与说明。
func UpdateIllustration(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))
	illustid := util.ParamInt64(c.Param("illust_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	item, err := db.QueryIllustration(bookid, volumeid, illustid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query illustration(%d): %s", illustid, err.Error()))
		return
	}

	var title, caption string
	if stringsHasForm(c, "title") {
		title = c.PostForm("title")
	} else {
		title = item.Title
	}
	if stringsHasForm(c, "caption") {
		caption = c.PostForm("caption")
	} else {
		caption = item.Caption
	}

	if err := db.UpdateIllustrationMeta(illustid, title, caption); err != nil {
		Json500(c, fmt.Sprintf("Update illustration(%d): %s", illustid, err.Error()))
		return
	}

	item.Title = title
	item.Caption = caption

	Json200(c, models.GetIllustration(item, volumeCoverFileID(volume.Cover)))
}

// DeleteIllustration 删除一张插画及其文件。
func DeleteIllustration(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))
	illustid := util.ParamInt64(c.Param("illust_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	item, err := db.QueryIllustration(bookid, volumeid, illustid)
	if err != nil {
		Json500(c, fmt.Sprintf("Query illustration(%d): %s", illustid, err.Error()))
		return
	}

	if err := models.DeleteVolumeIllustration(item, volumeCoverFileID(volume.Cover)); err != nil {
		Json500(c, fmt.Sprintf("Delete illustration(%d): %s", illustid, err.Error()))
		return
	}

	Json200(c, gin.H{"id": illustid})
}

// SetVolumeCover 把某张插画设为卷封面。
func SetVolumeCover(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))
	illustid := util.ParamInt64(c.Param("illust_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	item, err := db.QueryIllustration(bookid, volumeid, illustid)
	if err != nil || item == nil {
		Json404(c, fmt.Sprintf("Illustration(%d) not found in volume(%d)", illustid, volumeid))
		return
	}

	path, err := models.SetVolumeCoverFromIllustration(volume, item)
	if err != nil {
		Json500(c, fmt.Sprintf("Set cover of volume(%d): %s", volumeid, err.Error()))
		return
	}

	Json200(c, gin.H{"cover": path, "id": illustid})
}

// DownloadIllustrationOrigin 返回插画原图。
//
// 原图放在 nginx 不直接服务的私有目录，必须登录且具备 read 权限才能取。
// 前端需要带 Authorization 请求，拿到 blob 后再显示。
func DownloadIllustrationOrigin(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))
	volumeid := util.ParamInt64(c.Param("volume_id"))
	illustid := util.ParamInt64(c.Param("illust_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	item, err := db.QueryIllustration(bookid, volumeid, illustid)
	if err != nil || item == nil {
		Json404(c, fmt.Sprintf("Illustration(%d) not found in volume(%d)", illustid, volumeid))
		return
	}

	path := illustrations.OriginPathFor(bookid, volumeid, item.FileID)
	if _, statErr := os.Stat(path); statErr != nil {
		Json404(c, "Origin image is not available")
		return
	}

	c.Header("Cache-Control", "private, max-age=86400")
	c.Header("Content-Disposition", `inline; filename="origin-`+item.FileID+`"`)
	c.File(path)
}
