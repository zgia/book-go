package db

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInsertIllustrationWithCover(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, MigrateIllustration())
	_, err := x.Exec("CREATE TABLE volume (id INTEGER PRIMARY KEY, book_id INTEGER, cover TEXT, deleted_at DATETIME)")
	require.NoError(t, err)
	_, err = x.Exec("INSERT INTO volume(id,book_id) VALUES(3,2)")
	require.NoError(t, err)
	cover := "/images/covers/volume/2/3/illustrations/sample.webp"
	require.NoError(t, InsertIllustration(&VolumeIllustration{BookID: 2, VolumeID: 3, FileID: "sample"}, cover))
	stored, err := QueryVolumeCover(2, 3)
	require.NoError(t, err)
	require.Equal(t, cover, stored)
	require.Error(t, InsertIllustration(&VolumeIllustration{BookID: 1, VolumeID: 3, FileID: "wrong-book"}, cover))
	items, err := QueryVolumeIllustrations(3)
	require.NoError(t, err)
	require.Len(t, items, 1)
}
