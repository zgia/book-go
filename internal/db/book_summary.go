package db

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"zgia.net/book/internal/conf"
	"zgia.net/book/internal/util"
)

// QuerySummarySample 按目录顺序定位实际字符，只取命中的片段，不把整本书载入内存。
// 取样与 scripts/book_summaries.py 一致，不读取原简介，也不依赖可能过期的 word_count。
func QuerySummarySample(ctx context.Context, bookID int64) (string, error) {
	tx, err := x.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	length := "length(t.txt)"
	if conf.UseMySQL {
		length = "CHAR_LENGTH(t.txt)"
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.id, `+length+`
        FROM chapter c JOIN content t ON t.chapter_id=c.id
        LEFT JOIN volume ON volume.id=c.volume_id AND volume.book_id=c.book_id
        WHERE c.book_id=? AND c.deleted_at IS NULL AND t.txt IS NOT NULL
          AND (c.volume_id=0 OR (volume.id IS NOT NULL AND volume.deleted_at IS NULL))
        ORDER BY `+volumeOrder+", c.id", bookID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type chapter struct{ id, start, end int64 }
	var chapters []chapter
	var total int64
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return "", err
		}
		if n > 0 {
			chapters = append(chapters, chapter{id, total, total + n})
			total += n
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if total < 1000 {
		return "", nil
	}

	var sample strings.Builder
	var end int64
	chars := 0
	for _, pos := range []int64{0, 2, 50, 200, 400, 600, 800} {
		start := util.Max(end, total*pos/1000)
		if start >= total {
			break
		}
		end = start + 1500
		if pos == 0 {
			end = 3000
		}
		if sample.Len() > 0 {
			sample.WriteString("\n\n")
		}
		fmt.Fprintf(&sample, "正文约 %.1f%% 处：", 100*float64(start)/float64(total))
		for _, ch := range chapters {
			if ch.start >= end {
				break
			}
			if ch.end <= start {
				continue
			}
			left, right := util.Max(start, ch.start), util.Min(end, ch.end)
			var part string
			err = tx.QueryRowContext(ctx, `SELECT substr(txt,?,?) FROM content WHERE chapter_id=?`, left-ch.start+1, right-left, ch.id).Scan(&part)
			if err != nil {
				return "", err
			}
			part = strings.TrimSpace(part)
			if part != "" {
				sample.WriteByte('\n')
				sample.WriteString(part)
				chars += utf8.RuneCountInString(part)
			}
		}
	}
	if chars < 1000 {
		return "", nil
	}
	return sample.String(), nil
}
