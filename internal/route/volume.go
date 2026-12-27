package route

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"zgia.net/book/internal/db"
	models "zgia.net/book/internal/models"
	"zgia.net/book/internal/util"
)

func ListVolumes(c *gin.Context) {
	bookid := util.ParamInt64(c.Param("book_id"))

	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volumes, err := models.ListVolumes(book)
	if err != nil {
		Json500(c, fmt.Sprintf("List <%d,%v> volumes: %s", bookid, book.Title, err.Error()))
		return
	}

	Json200(c, volumes)
}

func VolumeExists(c *gin.Context, bookid, volumeid int64) *db.Volume {
	volume, err := db.QueryVolume(volumeid)

	if err != nil {
		Json500(c, fmt.Sprintf("Query volume(%d): %s", volumeid, err.Error()))
		return nil
	}

	if volume == nil {
		Json404(c, fmt.Sprintf("Volume(%d) not found", volumeid))
		return nil
	}

	// 检查volume是否属于指定的书籍
	if volume.BookID != bookid {
		Json404(c, fmt.Sprintf("Volume(%d) does not belong to book(%d)", volumeid, bookid))
		return nil
	}

	return volume
}

func GetVolume(c *gin.Context) {
	volumeid := util.ParamInt64(c.Param("volume_id"))
	bookid := util.ParamInt64(c.Param("book_id"))

	if volumeid <= 0 {
		Json404(c, fmt.Sprintf("Invalid volume id: %d", volumeid))
		return
	}

	// 检查书籍是否存在
	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	Json200(c, models.GetVolume(volume))
}

// UpdateVolume updates/creates a volume
func UpdateVolume(c *gin.Context) {
	volumeid := util.ParamInt64(c.Param("volume_id"))
	bookid := util.ParamInt64(c.Param("book_id"))

	// 检查书籍是否存在
	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	title := c.PostForm("title")
	if title == "" {
		Json500(c, "Volume title cannot be empty")
		return
	}

	// 检查volume是否存在（更新时）
	if volumeid > 0 {
		volume := VolumeExists(c, bookid, volumeid)
		if volume == nil {
			return
		}
	}

	volume := &db.Volume{
		Title:   title,
		BookID:  bookid,
		Summary: c.PostForm("summary"),
	}

	var position int
	if raw, ok := c.GetPostForm("position"); ok {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			Json400(c, "Volume position must be a positive integer")
			return
		}
		position = n
	}

	volumeid, err := db.UpdateVolume(volumeid, volume, position)
	if errors.Is(err, db.ErrVolumePosition) {
		Json400(c, "Volume position out of range")
		return
	}
	if err != nil {
		Json500(c, fmt.Sprintf("Update volume(%v): %s", volume.Title, err.Error()))
		return
	}
	volume.Id = volumeid

	Json200(c, map[string]int64{"id": volume.Id})
}

// DeleteVolume deletes a volume
func DeleteVolume(c *gin.Context) {
	volumeid := util.ParamInt64(c.Param("volume_id"))
	bookid := util.ParamInt64(c.Param("book_id"))

	if volumeid <= 0 {
		Json404(c, fmt.Sprintf("Invalid volume id: %d", volumeid))
		return
	}

	// 检查书籍是否存在
	book := BookExists(c, bookid)
	if book == nil {
		return
	}

	// 检查volume是否存在
	volume := VolumeExists(c, bookid, volumeid)
	if volume == nil {
		return
	}

	_, err := db.DeleteVolume(volumeid)
	if err != nil {
		Json500(c, fmt.Sprintf("Delete volume(%d): %s", volumeid, err.Error()))
		return
	}

	// 卷删除后，顺带清掉卷封面文件
	models.RemoveVolumeCoverFiles(bookid, volumeid)
	// 以及这一卷的全部插画（展示版 + 原图）
	models.RemoveVolumeIllustrations(bookid, volumeid)

	data := map[string]int64{"Id": volumeid}

	Json200(c, data)
}
