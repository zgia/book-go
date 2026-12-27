package models

import (
	"bytes"
	"database/sql"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/db"
	"zgia.net/book/internal/illustrations"
	log "zgia.net/book/internal/logger"
)

func TestVolumeCoverUsesDisplayWithoutStandaloneFile(t *testing.T) {
	old := conf.Covers.RootPath
	conf.Covers.RootPath = t.TempDir()
	t.Cleanup(func() { conf.Covers.RootPath = old })
	vol := &db.Volume{BookID: 28, Id: 183}
	id := legacyCoverFileID("/images/covers/volume/28/1.jpg", 183)
	require.Equal(t, "183-1", id)
	vol.Cover = illustrations.DisplayURL(28, 183, id)
	require.Empty(t, volumeCoverPath(vol, true))
	path := illustrations.DisplayPath(28, 183, id)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte("display"), 0600))
	require.Equal(t, vol.Cover, volumeCoverPath(vol, true))
	vol.Cover = ""
	require.NoError(t, os.WriteFile(filepath.Join(conf.Covers.RootPath, "volume", "28", "183.jpg"), []byte("old"), 0600))
	require.Empty(t, volumeCoverPath(vol, true))
	require.Equal(t, "/images/covers/volume/28/183.jpg", volumeCoverPath(vol, false))
}

func TestUploadAndClearVolumeCover(t *testing.T) {
	dir := t.TempDir()
	ini := filepath.Join(dir, "custom", "conf", "app.ini")
	require.NoError(t, os.MkdirAll(filepath.Dir(ini), 0700))
	dbPath := filepath.Join(dir, "test.db")
	require.NoError(t, os.WriteFile(ini, []byte("[database]\nTYPE=sqlite3\nHOST="+dbPath+"\n[covers]\nROOT_PATH="+filepath.Join(dir, "covers")+"\n[log]\nMODE=console\nLEVEL=error\n"), 0600))
	conn, err := sql.Open("sqlite3", dbPath)
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Exec("CREATE TABLE volume (id INTEGER PRIMARY KEY, book_id INTEGER, cover TEXT, deleted_at DATETIME); INSERT INTO volume(id,book_id) VALUES(183,28)")
	require.NoError(t, err)
	conf.MustInit(ini)
	log.InitLogger(conf.File, conf.LogDir(), conf.Time.FormatLayout)
	require.NoError(t, db.NewEngine())
	require.NoError(t, db.MigrateIllustration())
	vol := &db.Volume{Id: 183, BookID: 28}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 40)), nil))
	data := buf.Bytes()
	require.NoError(t, SaveVolumeCover(vol, data[:512], bytes.NewReader(data[512:])))
	vol.Cover, err = db.QueryVolumeCover(28, 183)
	require.NoError(t, err)
	items, err := db.QueryVolumeIllustrations(183)
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0]
	require.Equal(t, illustrations.DisplayURL(28, 183, item.FileID), GetVolume(vol).Cover)
	require.NoFileExists(t, filepath.Join(dir, "covers", "volume", "28", "183.jpg"))
	orig, ok := illustrations.FindOrigin(28, 183, item.FileID)
	require.True(t, ok)
	saved, err := os.ReadFile(orig)
	require.NoError(t, err)
	require.Equal(t, data, saved)
	_, err = DeleteVolumeCover(vol)
	require.NoError(t, err)
	vol.Cover, err = db.QueryVolumeCover(28, 183)
	require.NoError(t, err)
	require.Empty(t, GetVolume(vol).Cover)
	require.FileExists(t, orig)
	require.NoError(t, DeleteVolumeIllustration(item, ""))
	require.NoFileExists(t, orig)
	require.NoFileExists(t, illustrations.DisplayPath(28, 183, item.FileID))
}
