package db

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSummarySampleReadingOrder(t *testing.T) {
	setupCommentTestDB(t)
	require.NoError(t, x.Sync2(new(Volume)))
	_, err := x.Insert(&Volume{Id: 1, BookID: 8}, &Volume{Id: 2, BookID: 8, SortOrder: 1}, &Volume{Id: 3, BookID: 8})
	require.NoError(t, err)
	for i, body := range []string{strings.Repeat("乙", 1000000), strings.Repeat("甲", 3000), "删除卷", "删除章", "另一本书"} {
		id := int64(i + 1)
		book := int64(8)
		if id == 5 {
			book = 9
		}
		_, err = x.Insert(&Chapter{Id: id, BookID: book, VolumeID: []int64{1, 2, 3, 2, 0}[i]}, &Content{ChapterID: id, Txt: body})
		require.NoError(t, err)
	}
	_, err = x.ID(3).Delete(new(Volume))
	require.NoError(t, err)
	_, err = x.ID(4).Delete(new(Chapter))
	require.NoError(t, err)
	sample, err := QuerySummarySample(context.Background(), 8)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(sample, "正文约 0.0% 处：\n甲"))
	require.Equal(t, 3000, strings.Count(sample, "甲"))
	require.Equal(t, 9000, strings.Count(sample, "乙"))
	require.Contains(t, sample, "80.0%")
	require.NotContains(t, sample, "删除")
	require.NotContains(t, sample, "另一本书")
	sample, err = QuerySummarySample(context.Background(), 9)
	require.NoError(t, err)
	require.Empty(t, sample)
}
