package db

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadingSync(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, MigrateReading())
	require.NoError(t, MigrateReading())

	position := ReadingPosition{UserID: 1, BookID: 2, Kind: "chapter", TargetID: 3, Paragraph: -1, ObservedAt: 100}
	require.NoError(t, SaveReadingPosition(position, false))
	newer := position
	newer.Paragraph = 0
	newer.ObservedAt = 200
	require.NoError(t, SaveReadingPosition(newer, false))
	require.NoError(t, SaveReadingPosition(position, false))
	position.ObservedAt = 300
	require.NoError(t, SaveReadingPosition(position, true))
	got, err := QueryReadingPosition(1, 2)
	require.NoError(t, err)
	require.Equal(t, &newer, got)
	other, err := QueryReadingPosition(2, 2)
	require.NoError(t, err)
	require.Nil(t, other)

	bookmark := ReadingBookmark{
		UserID: 1, BookID: 2, ChapterID: 3, Paragraph: 0,
		ChapterTitle: "第一章", Excerpt: "第一段",
	}
	require.NoError(t, SaveReadingBookmark(bookmark, false))
	require.NoError(t, SaveReadingBookmark(bookmark, true))
	require.NoError(t, SaveReadingBookmark(bookmark, false))
	items, err := QueryReadingBookmarks(1, 2)
	require.NoError(t, err)
	require.Len(t, items, 1)
	id := items[0].Id
	require.NoError(t, RemoveReadingBookmark(2, 2, id))
	require.NoError(t, RemoveReadingBookmark(1, 3, id))
	items, err = QueryReadingBookmarks(1, 2)
	require.NoError(t, err)
	require.Len(t, items, 1)
	foreign, err := QueryReadingBookmarks(2, 2)
	require.NoError(t, err)
	require.Empty(t, foreign)

	require.NoError(t, RemoveReadingBookmark(1, 2, id))
	require.NoError(t, SaveReadingBookmark(bookmark, true))
	items, err = QueryReadingBookmarks(1, 2)
	require.NoError(t, err)
	require.Empty(t, items)
	require.NoError(t, SaveReadingBookmark(bookmark, false))
	items, err = QueryReadingBookmarks(1, 2)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, id, items[0].Id)
}
