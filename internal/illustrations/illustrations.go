// Package illustrations 管理卷插画的磁盘文件与展示版生成。
//
// 每张插画有两份文件：
//
//	展示版（公开）  <covers>/volume/<book_id>/<volume_id>/illustrations/<file_id>.webp
//	原图（私有）    <origin>/volume/<book_id>/<volume_id>/<file_id>.orig
//
// 展示版按长边 DISPLAY_EDGE 等比缩放并统一编码为 WebP，供列表和大图浏览使用；
// 原图原样保存，只能通过鉴权接口读取（nginx 不直接暴露 ORIGIN_PATH）。
package illustrations

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/chai2010/webp"
	"golang.org/x/image/draw"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/covers"
	"zgia.net/book/internal/util"

	// 注册解码器：image.Decode 只认显式导入过的格式
	_ "golang.org/x/image/webp"
	_ "image/jpeg"
	_ "image/png"
)

// 展示版与列表页用到的扩展名
const (
	// DisplayExt 是展示版的扩展名，统一为 webp。
	DisplayExt = ".webp"
	// OriginExt 是私有目录里原图的扩展名（保留原始格式，仅以此后缀存储）。
	OriginExt = ".orig"

	// DisplaysDir 是插画在卷目录下的子目录名。
	DisplaysDir = "illustrations"
)

// 使用 errors.Is 判断的错误
var (
	// ErrTooLarge 表示单张图片超过大小上限。
	ErrTooLarge = errors.New("image is too large")
	// ErrUnsupported 表示不是 jpg / png / webp。
	ErrUnsupported = errors.New("unsupported image type")
)

// MaxOriginSize 返回单张原图的字节上限。
func MaxOriginSize() int64 {
	return int64(conf.Illustrations.MaxOriginSize) * 1024
}

// MaxBatch 返回一次批量上传的数量上限。
func MaxBatch() int {
	return conf.Illustrations.MaxBatch
}

// MaxMemory 返回上传请求的字节上限。
func MaxMemory() int64 {
	return int64(conf.Illustrations.MaxMemory) << 20
}

// DisplayEdge 返回展示版长边像素。
func DisplayEdge() int {
	return conf.Illustrations.DisplayEdge
}

// Quality 返回展示版 WebP 质量。
func Quality() int {
	return conf.Illustrations.Quality
}

// OriginRoot 返回原图私有根目录（不保证存在）。
func OriginRoot() string {
	path := conf.Illustrations.OriginPath
	if path == "" {
		path = filepath.Join("private", "illustrations")
	}
	return util.EnsureAbs(filepath.Clean(path))
}

// VolumeDisplaysDir 返回某卷插画展示版目录：<covers>/volume/<book_id>/<volume_id>/illustrations。
func VolumeDisplaysDir(bookid, volumeid int64) string {
	return filepath.Join(volumeBase(bookid, volumeid), DisplaysDir)
}

// VolumeDir 返回某卷插画的卷目录：<covers>/volume/<book_id>/<volume_id>。
// 封面文件也放在这一层，与插画目录并列。
func volumeBase(bookid, volumeid int64) string {
	return filepath.Join(covers.Root(), "volume", formatID(bookid), formatID(volumeid))
}

// OriginDir 返回某卷原图的私有目录。
func OriginDir(bookid, volumeid int64) string {
	return filepath.Join(OriginRoot(), "volume", formatID(bookid), formatID(volumeid))
}

// DisplayPath 返回展示版文件的绝对路径。
func DisplayPath(bookid, volumeid int64, fileID string) string {
	return filepath.Join(VolumeDisplaysDir(bookid, volumeid), fileID+DisplayExt)
}

// OriginPathFor 返回原图文件的绝对路径。
func OriginPathFor(bookid, volumeid int64, fileID string) string {
	return filepath.Join(OriginDir(bookid, volumeid), fileID+OriginExt)
}

// DisplayURL 返回展示版的访问地址。
func DisplayURL(bookid, volumeid int64, fileID string) string {
	return covers.Path("volume", formatID(bookid), formatID(volumeid), DisplaysDir, fileID+DisplayExt)
}

// NewFileID 生成随机文件 ID，保证同一卷内的插画不会互相覆盖。
func NewFileID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate file id: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// SaveResult 是一次保存的结果。
type SaveResult struct {
	FileID   string
	Width    int
	Height   int
	OrigSize int64
	DispSize int64
}

// Save 保存一张插画：原图原样写入私有目录，并生成展示版 WebP。
//
// src 的前 512 字节由调用方预读（用于识别格式），head 之后的内容从 rest 继续读。
func Save(bookid, volumeid int64, fileID string, head []byte, rest io.Reader) (*SaveResult, error) {
	ext, err := covers.DetectExt(head)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}

	// 原图：先落到临时文件，再改名，避免读到半截文件
	originDir := OriginDir(bookid, volumeid)
	if err := os.MkdirAll(originDir, 0o755); err != nil {
		return nil, fmt.Errorf("create origin dir: %w", err)
	}

	tmp, err := os.CreateTemp(originDir, ".upload-*")
	if err != nil {
		return nil, fmt.Errorf("create temp origin: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	written, err := io.Copy(tmp, io.MultiReader(bytes.NewReader(head), rest))
	if err != nil {
		tmp.Close()
		return nil, fmt.Errorf("write origin: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return nil, fmt.Errorf("close origin: %w", err)
	}

	originPath := OriginPathFor(bookid, volumeid, fileID)
	if err := os.Rename(tmpName, originPath); err != nil {
		return nil, fmt.Errorf("rename origin: %w", err)
	}
	_ = os.Chmod(originPath, 0o644)

	// 展示版：解码 → 等比缩放到长边 DisplayEdge → 编码 WebP
	img, err := decodeFile(originPath, ext)
	if err != nil {
		os.Remove(originPath)
		return nil, err
	}

	scaled := ScaleToEdge(img, DisplayEdge())
	dispDir := VolumeDisplaysDir(bookid, volumeid)
	if err := os.MkdirAll(dispDir, 0o755); err != nil {
		os.Remove(originPath)
		return nil, fmt.Errorf("create displays dir: %w", err)
	}

	var buf bytes.Buffer
	if err := webp.Encode(&buf, scaled, &webp.Options{Lossless: false, Quality: float32(Quality())}); err != nil {
		os.Remove(originPath)
		return nil, fmt.Errorf("encode webp: %w", err)
	}

	dispPath := DisplayPath(bookid, volumeid, fileID)
	if err := os.WriteFile(dispPath, buf.Bytes(), 0o644); err != nil {
		os.Remove(originPath)
		return nil, fmt.Errorf("write display: %w", err)
	}

	return &SaveResult{
		FileID:   fileID,
		Width:    scaled.Bounds().Dx(),
		Height:   scaled.Bounds().Dy(),
		OrigSize: written,
		DispSize: int64(buf.Len()),
	}, nil
}

// decodeFile 解码原图。webp 用 x/image/webp，其余交给标准库。
func decodeFile(path, ext string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open origin: %w", err)
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%w: decode %s: %v", ErrUnsupported, ext, err)
	}
	return img, nil
}

// ScaleToEdge 把图片等比缩放到长边不超过 edge；已经更小的图保持不变。
// 横图（宽 ≥ 高）以宽度为准，竖图以高度为准，与「跨页大图适应 1600 宽」的要求一致。
func ScaleToEdge(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || edge <= 0 {
		return img
	}

	longest := w
	if h > w {
		longest = h
	}
	if longest <= edge {
		return img
	}

	scale := float64(edge) / float64(longest)
	dw := int(float64(w)*scale + 0.5)
	dh := int(float64(h)*scale + 0.5)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// CatmullRom 缩小的质量明显好于最近邻/双线性，插画缩小后细节更干净
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// Remove 删除一张插画的展示版与原图，返回是否删除成功（文件不存在视为成功）。
func Remove(bookid, volumeid int64, fileID string) error {
	var firstErr error
	for _, path := range []string{
		DisplayPath(bookid, volumeid, fileID),
		OriginPathFor(bookid, volumeid, fileID),
	} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = fmt.Errorf("remove %s: %w", path, err)
		}
	}
	return firstErr
}

// RemoveVolume 删除某卷的全部插画文件（展示版目录 + 原图目录）。
func RemoveVolume(bookid, volumeid int64) {
	_ = os.RemoveAll(VolumeDisplaysDir(bookid, volumeid))

	originDir := OriginDir(bookid, volumeid)
	_ = os.RemoveAll(originDir)
	// 顺手清理可能已经空的上级目录
	_ = os.Remove(filepath.Dir(originDir))
}

// RemoveBook 删除一本书下所有卷的插画文件。
func RemoveBook(bookid int64) error {
	id := formatID(bookid)

	// 公开目录：<covers>/volume/<book_id>/ 下只有各卷目录与插画，整目录由封面清理负责；
	// 这里只清插画根目录，避免与 covers.RemoveBookCovers 互相影响。
	displayRoot := filepath.Join(covers.Root(), "volume", id)
	if err := walkDirRemove(displayRoot, DisplaysDir); err != nil {
		return err
	}

	originRoot := filepath.Join(OriginRoot(), "volume", id)
	if err := os.RemoveAll(originRoot); err != nil {
		return fmt.Errorf("remove origin dir %s: %w", originRoot, err)
	}
	_ = os.Remove(filepath.Dir(originRoot))
	return nil
}

// walkDirRemove 删除 root 下所有名为 name 的子目录（例如每个卷目录里的 illustrations）。
func walkDirRemove(root, name string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read %s: %w", root, err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		target := filepath.Join(root, entry.Name(), name)
		if err := os.RemoveAll(target); err != nil {
			return fmt.Errorf("remove %s: %w", target, err)
		}
	}
	return nil
}

// formatID 只允许正整数参与文件名，杜绝路径穿越。
func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
