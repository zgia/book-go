package covers

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/util"
)

func encodeJPEG(t *testing.T) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	require.NoError(t, jpeg.Encode(buf, img, nil))
	return buf.Bytes()
}

func encodePNG(t *testing.T) []byte {
	t.Helper()
	buf := &bytes.Buffer{}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	require.NoError(t, png.Encode(buf, img))
	return buf.Bytes()
}

// setup 把封面根目录指到临时目录，返回根目录。
func setup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := conf.Covers.RootPath
	conf.Covers.RootPath = root
	t.Cleanup(func() { conf.Covers.RootPath = old })
	return root
}

func TestRootAndDirs(t *testing.T) {
	root := setup(t)

	assert.Equal(t, root, Root())
	assert.Equal(t, filepath.Join(root, "book"), BookDir())
	assert.Equal(t, filepath.Join(root, "volume", "12"), VolumeDir(12))
	assert.Equal(t, "12.jpg", BookName(12, ExtJpg))
	assert.Equal(t, "34.png", VolumeName(34, ExtPng))
	assert.Equal(t, "/images/covers/book/12.jpg", Path("book", "12.jpg"))
	assert.Equal(t, "/images/covers/volume/12/34.png", Path("volume", "12", "34.png"))
}

func TestDetectExt(t *testing.T) {
	ext, err := DetectExt(encodeJPEG(t))
	require.NoError(t, err)
	assert.Equal(t, ExtJpg, ext)

	ext, err = DetectExt(encodePNG(t))
	require.NoError(t, err)
	assert.Equal(t, ExtPng, ext)

	// 内容不是图片，或是不支持的格式（gif / webp / svg），一律拒绝
	for _, data := range [][]byte{[]byte("<html></html>"), []byte("GIF89a\x01\x00"), []byte{}} {
		_, err = DetectExt(data)
		assert.Error(t, err)
	}
}

func TestSaveAndRemove(t *testing.T) {
	setup(t)
	dir := BookDir()
	name := BookName(7, "")

	// 先存 png，再存 jpg：旧格式应被清掉，同一张封面只留一个文件
	path, err := Save(dir, name, ExtPng, bytes.NewReader(encodePNG(t)))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "7.png"), path)
	assert.True(t, util.IsFile(path))

	path, err = Save(dir, name, ExtJpg, bytes.NewReader(encodeJPEG(t)))
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "7.jpg"), path)
	assert.False(t, util.IsFile(filepath.Join(dir, "7.png")))

	ext, ok := Find(dir, name)
	require.True(t, ok)
	assert.Equal(t, ExtJpg, ext)

	// 目录里不应残留临时文件
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	removed, err := Remove(dir, name)
	require.NoError(t, err)
	assert.Equal(t, []string{ExtJpg}, removed)
	entries, err = os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)

	_, ok = Find(dir, name)
	assert.False(t, ok)
}

func TestRemoveMissing(t *testing.T) {
	setup(t)
	removed, err := Remove(BookDir(), BookName(404, ""))
	require.NoError(t, err)
	assert.Empty(t, removed)
}
