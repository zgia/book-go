package models

import (
	"zgia.net/book/internal/db"
)

// 接口返回
type VolumeResult struct {
	Id      int64  `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Cover   string `json:"cover"`
	// Illustrations 是卷插画；目录接口会带上，卷列表接口不带
	Illustrations []*IllustrationResult `json:"illustrations,omitempty"`
}

func ListVolumes(book *db.Book) (map[string]any, error) {

	volumes, err := db.QueryVolumes(book.Id)

	if err != nil {
		return nil, err
	}

	vr := make([]*VolumeResult, len(volumes))

	// 是否需要按「有插画」的严格模式解析封面：
	// 一卷有插画后，cover 列为空就表示没选封面，不能回退到旧文件。
	ids := make([]int64, 0, len(volumes))
	for _, v := range volumes {
		ids = append(ids, v.Id)
	}
	counts, err := db.CountIllustrationsByVolumeIDs(ids)
	if err != nil {
		return nil, err
	}

	for i, v := range volumes {
		vr[i] = getVolumeWithIllustrations(v, counts[v.Id] > 0)
	}

	dt := map[string]any{
		"items": vr,
		"book":  map[string]string{"title": book.Title},
	}

	return dt, nil
}

// GetVolume 返回单卷的接口结构。该卷已有插画时，封面以 cover 列为准。
func GetVolume(vol *db.Volume) *VolumeResult {
	total, err := db.CountVolumeIllustrations(vol.Id)
	return getVolumeWithIllustrations(vol, err == nil && total > 0)
}

// getVolumeWithIllustrations 组装卷的返回结构；hasIllustrations 表示该卷已有插画记录。
func getVolumeWithIllustrations(vol *db.Volume, hasIllustrations bool) *VolumeResult {
	cover := VolumeCoverPath(vol)
	if hasIllustrations {
		cover = VolumeCoverPathStrict(vol)
	}

	return &VolumeResult{
		Id:      vol.Id,
		Title:   vol.Title,
		Summary: vol.Summary,
		Cover:   cover,
	}
}
