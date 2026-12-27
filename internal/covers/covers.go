// Package covers 管理图书与卷的封面文件。
//
// 文件按约定的目录结构存放，前端以 "/images/covers/**" 访问：
//
//	图书封面  <root>/book/<book_id>.jpg|png|webp
//	旧版卷封面    <root>/volume/<book_id>/<volume_id>.jpg|png|webp
//
// 同一张封面只保留一种格式：上传新格式时会清掉旧格式的文件，
// 避免读图时在多个候选文件之间来回回退。
package covers

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/util"
)

const (
	// URLPrefix 是封面在 Web 上的访问前缀，与磁盘上的 Root() 目录一一对应。
	URLPrefix = "/images/covers/"

	// ExtJpg 与 ExtPng 是允许的封面格式。
	ExtJpg = ".jpg"
	ExtPng = ".png"
	// ExtWebp 是 WebP 封面的扩展名。
	ExtWebp = ".webp"
)

// Exts 列出了封面支持的全部扩展名，顺序即查找候选文件的顺序。
var Exts = []string{ExtJpg, ExtPng, ExtWebp}

var mimeTypes = map[string]string{
	ExtJpg:  "image/jpeg",
	ExtPng:  "image/png",
	ExtWebp: "image/webp",
}

// webpMagic 是 RIFF 容器里 WebP 的标识：文件头为 "RIFF" + 4 字节长度 + "WEBP"。
var (
	webpRiff = []byte("RIFF")
	webpTag  = []byte("WEBP")
)

// MaxSize 返回单个封面的字节上限。
func MaxSize() int64 {
	return int64(conf.Covers.MaxSize) * 1024
}

// MaxMemory 返回上传请求的字节上限。
func MaxMemory() int64 {
	return int64(conf.Covers.MaxMemory) << 20
}

// Root 返回封面根目录的绝对路径（不保证存在）。
func Root() string {
	return util.EnsureAbs(filepath.Clean(conf.Covers.RootPath))
}

// BookDir 返回图书封面的目录：<root>/book。
func BookDir() string {
	return filepath.Join(Root(), "book")
}

// VolumeDir 返回某一本书的卷封面目录：<root>/volume/<book_id>。
func VolumeDir(bookid int64) string {
	return filepath.Join(Root(), "volume", formatID(bookid))
}

// BookName 是图书封面的文件名：<book_id>.jpg。
func BookName(bookid int64, ext string) string {
	return formatID(bookid) + ext
}

// VolumeName 是卷封面的文件名：<volume_id>.jpg。
func VolumeName(volumeid int64, ext string) string {
	return formatID(volumeid) + ext
}

// Path 拼出封面的访问路径，例如 Path("book", "12.jpg") → /images/covers/book/12.jpg。
func Path(parts ...string) string {
	return URLPrefix + strings.Join(parts, "/")
}

// DetectExt 识别图片格式，只接受 jpg、png 与 webp。
// 以文件内容为准，而不是客户端给的扩展名或 Content-Type。
func DetectExt(head []byte) (string, error) {
	// WebP 不在 http.DetectContentType 的识别范围内，先单独判断容器头
	if isWebP(head) {
		return ExtWebp, nil
	}

	switch http.DetectContentType(head) {
	case "image/jpeg":
		return ExtJpg, nil
	case "image/png":
		return ExtPng, nil
	default:
		return "", fmt.Errorf("unsupported image type, only jpg, png and webp are allowed")
	}
}

// isWebP 判断文件头是否属于 WebP 容器。
func isWebP(head []byte) bool {
	return len(head) >= 12 && string(head[0:4]) == string(webpRiff) && string(head[8:12]) == string(webpTag)
}

// Find 在 dir 中按 name 查找已存在的封面，返回扩展名。
// 用 os.Stat 逐个候选尝试，文件名只由数字 ID 拼出，不会被外部输入注入路径。
func Find(dir, name string) (string, bool) {
	for _, ext := range Exts {
		if util.IsFile(filepath.Join(dir, name+ext)) {
			return ext, true
		}
	}
	return "", false
}

// Save 把 src 写为 <dir>/<name>.<ext>，并删除同名的其他格式文件。
// 先写临时文件再改名，避免读到半截图片。
func Save(dir, name, ext string, src io.Reader) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create cover dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return "", fmt.Errorf("create temp cover file: %w", err)
	}

	tmpName := tmp.Name()
	defer os.Remove(tmpName) // 改名成功后这里只是空操作

	if _, err = io.Copy(tmp, src); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write cover file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return "", fmt.Errorf("close cover file: %w", err)
	}
	if err = os.Chmod(tmpName, 0o644); err != nil {
		return "", fmt.Errorf("chmod cover file: %w", err)
	}

	target := filepath.Join(dir, name+ext)
	if err = os.Rename(tmpName, target); err != nil {
		return "", fmt.Errorf("rename cover file: %w", err)
	}

	// 新格式已就位，清掉旧格式；删除失败不影响本次上传。
	for _, other := range Exts {
		if other == ext {
			continue
		}
		if path := filepath.Join(dir, name+other); util.IsFile(path) {
			if err := os.Remove(path); err != nil {
				return target, fmt.Errorf("remove old cover %s: %w", path, err)
			}
		}
	}

	return target, nil
}

// Remove 删除 dir 下 name 的所有格式文件，返回被删除的扩展名。
func Remove(dir, name string) ([]string, error) {
	var removed []string
	for _, ext := range Exts {
		path := filepath.Join(dir, name+ext)
		if !util.IsFile(path) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return removed, fmt.Errorf("remove cover %s: %w", path, err)
		}
		removed = append(removed, ext)
	}
	return removed, nil
}

// formatID 只允许正整数参与文件名，杜绝 ../ 之类的路径穿越。
func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
