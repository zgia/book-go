package illustrations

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
)

func setup(t *testing.T) string {
	t.Helper()
	oldCover, oldSettings := conf.Covers, conf.Illustrations
	conf.Covers.RootPath = t.TempDir()
	conf.Illustrations.DisplayEdge = 1600
	conf.Illustrations.Quality = 82
	t.Cleanup(func() { conf.Covers, conf.Illustrations = oldCover, oldSettings })
	return conf.Covers.RootPath
}

// split 把数据切成文件头（最多 512 字节）与剩余部分，模拟上传时的分块读取。
func split(data []byte) ([]byte, *bytes.Reader) {
	n := len(data)
	if n > 512 {
		n = 512
	}
	return data[:n], bytes.NewReader(data[n:])
}

func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(1, 1, color.RGBA{G: 200, A: 255})
	buf := &bytes.Buffer{}
	require.NoError(t, jpeg.Encode(buf, img, nil))
	return buf.Bytes()
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(2, 2, color.RGBA{B: 200, A: 255})
	buf := &bytes.Buffer{}
	require.NoError(t, png.Encode(buf, img))
	return buf.Bytes()
}

func TestScaleToEdge(t *testing.T) {
	cases := []struct {
		name       string
		w, h, edge int
		wantW      int
		wantH      int
	}{
		// 横图/跨页大图：宽度缩到 1600
		{"跨页横图", 3000, 1200, 1600, 1600, 640},
		{"正方形", 2000, 2000, 1600, 1600, 1600},
		// 竖图：高度缩到 1600
		{"竖图", 1200, 2400, 1600, 800, 1600},
		// 本来就小：不放大
		{"小图不改", 800, 600, 1600, 800, 600},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := image.NewRGBA(image.Rect(0, 0, tc.w, tc.h))
			got := ScaleToEdge(src, tc.edge)
			assert.Equal(t, tc.wantW, got.Bounds().Dx())
			assert.Equal(t, tc.wantH, got.Bounds().Dy())
		})
	}
}

func TestSaveCreatesWebPDisplayAndOrigin(t *testing.T) {
	root := setup(t)

	data := encodeJPEG(t, 2400, 1800)
	head := data[:512]

	result, err := Save(3, 7, "abc123", head, bytes.NewReader(data[512:]))
	require.NoError(t, err)

	// 展示版：长边 1600，格式 webp
	assert.Equal(t, 1600, result.Width)
	assert.Equal(t, 1200, result.Height)
	assert.Positive(t, result.DispSize)

	disp := DisplayPath(3, 7, "abc123")
	require.True(t, fileExists(disp))
	dispData, err := os.ReadFile(disp)
	require.NoError(t, err)
	assert.Equal(t, "RIFF", string(dispData[:4]))
	assert.Equal(t, "WEBP", string(dispData[8:12]))

	// 原图：原样保存，字节一致
	origin, ok := FindOrigin(3, 7, "abc123")
	require.True(t, ok)
	require.Equal(t, filepath.Join(root, "volume", "3", "7", "orig", "abc123.jpg"), origin)
	origData, err := os.ReadFile(origin)
	require.NoError(t, err)
	assert.Equal(t, len(data), len(origData))
	assert.True(t, bytes.Equal(data, origData))

	// 目录结构符合约定
	assert.Equal(t, filepath.Join(root, "volume", "3", "7", "orig"), OriginDir(3, 7))
	assert.Equal(t, "/images/covers/volume/3/7/illustrations/abc123.webp", DisplayURL(3, 7, "abc123"))
}

func TestSaveRejectsNonImage(t *testing.T) {
	setup(t)

	_, err := Save(1, 2, "x", []byte("<html>not an image</html>"), bytes.NewReader(nil))
	assert.ErrorIs(t, err, ErrUnsupported)
	_, ok := FindOrigin(1, 2, "x")
	assert.False(t, ok)
}

// 三种格式都必须能解码：jpeg/png 靠标准库导入，webp 靠 x/image/webp。
func TestSaveDecodesAllSupportedFormats(t *testing.T) {
	setup(t)

	jpegData := encodeJPEG(t, 200, 100)
	head, rest := split(jpegData)
	_, err := Save(1, 1, "seed", head, rest)
	require.NoError(t, err)
	webpData, err := os.ReadFile(DisplayPath(1, 1, "seed"))
	require.NoError(t, err)
	for name, data := range map[string][]byte{
		"webp": webpData,
		"jpg":  jpegData,
		"png":  encodePNG(t, 200, 100),
	} {
		head, rest := split(data)
		_, err := Save(1, 1, name, head, rest)
		require.NoError(t, err, "%s 应该能解码", name)
		assert.True(t, fileExists(DisplayPath(1, 1, name)))
		original, ok := FindOrigin(1, 1, name)
		require.True(t, ok)
		require.Equal(t, "."+name, filepath.Ext(original))
		saved, e := os.ReadFile(original)
		require.NoError(t, e)
		require.Equal(t, data, saved)
	}
	RemoveVolume(1, 1)
	require.NoDirExists(t, OriginDir(1, 1))
	require.NoDirExists(t, VolumeDisplaysDir(1, 1))
}

func TestRemove(t *testing.T) {
	setup(t)

	data := encodeJPEG(t, 100, 100)
	_, err := Save(1, 2, "k1", data[:512], bytes.NewReader(data[min(512, len(data)):]))
	require.NoError(t, err)

	require.NoError(t, Remove(1, 2, "k1"))
	assert.False(t, fileExists(DisplayPath(1, 2, "k1")))
	_, ok := FindOrigin(1, 2, "k1")
	assert.False(t, ok)

	// 重复删除视为成功
	assert.NoError(t, Remove(1, 2, "k1"))
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
