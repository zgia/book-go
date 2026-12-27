package db

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVolumePosition(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Volume)))
	_, err := x.Exec("ALTER TABLE volume DROP COLUMN sort_order")
	require.NoError(t, err)
	_, err = x.Exec("INSERT INTO volume (id, book_id, title, created_at, updated_at) VALUES (1, 1, 'A', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP), (2, 2, 'X', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP), (3, 1, 'C', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)")
	require.NoError(t, err)
	require.NoError(t, MigrateVolumeOrder())

	check := func(want ...string) {
		t.Helper()
		rows, err := QueryVolumes(1)
		require.NoError(t, err)
		var got []string
		for _, row := range rows {
			got = append(got, row.Title)
		}
		require.Equal(t, want, got)
	}
	save := func(id int64, title string, position int) int64 {
		t.Helper()
		id, err := UpdateVolume(id, &Volume{BookID: 1, Title: title}, position)
		require.NoError(t, err)
		return id
	}
	check("A", "C")
	b := save(0, "B", 2)
	check("A", "B", "C")
	save(b, "B", 3)
	check("A", "C", "B")
	save(b, "B", 1)
	save(b, "B2", 0)
	save(0, "D", 0)
	require.NoError(t, MigrateVolumeOrder())
	check("B2", "A", "C", "D")
	_, err = DeleteVolume(1)
	require.NoError(t, err)
	save(0, "E", 2)
	check("B2", "E", "C", "D")
	for _, id := range []int64{0, b} {
		_, err = UpdateVolume(id, &Volume{BookID: 1, Title: "invalid"}, 6)
		require.ErrorIs(t, err, ErrVolumePosition)
	}
	check("B2", "E", "C", "D")
	other, err := QueryVolume(2)
	require.NoError(t, err)
	require.Zero(t, other.SortOrder)
}

func TestVolumeReadingOrder(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Volume)))
	_, err := x.Insert(
		&Volume{Id: 1, BookID: 1, Title: "A"},
		&Volume{Id: 2, BookID: 1, Title: "C"},
		&Volume{Id: 3, BookID: 1, Title: "B"},
	)
	require.NoError(t, err)
	_, err = UpdateVolume(3, &Volume{BookID: 1, Title: "B"}, 2)
	require.NoError(t, err)
	add := func(id, volumeID int64, title string) {
		t.Helper()
		_, err := x.Insert(&Chapter{Id: id, BookID: 1, VolumeID: volumeID, Title: title}, &Content{ChapterID: id, Txt: title})
		require.NoError(t, err)
	}
	add(1, 1, "a")
	add(2, 2, "c")
	add(3, 3, "deleted")
	_, err = DeleteChapter(3)
	require.NoError(t, err)
	checkPair := func(left, right int64) {
		t.Helper()
		first, err := QueryChapter(1, left, 1)
		require.NoError(t, err)
		require.Equal(t, right, first["next"].(map[string]any)["id"])
		second, err := QueryChapter(1, right, 1)
		require.NoError(t, err)
		require.Equal(t, left, second["prev"].(map[string]any)["id"])
	}
	checkPair(1, 2)
	add(4, 3, "b1")
	add(5, 3, "b2")
	checkPair(1, 4)
	checkPair(4, 5)
	checkPair(5, 2)
	exported, err := QueryAllChapters(1)
	require.NoError(t, err)
	var titles []string
	for _, row := range exported {
		titles = append(titles, row["title"])
	}
	require.Equal(t, []string{"a", "b1", "b2", "c"}, titles)
}
