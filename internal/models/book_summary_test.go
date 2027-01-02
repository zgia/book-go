package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNarratorHint(t *testing.T) {
	for _, quote := range []string{"「」", "『』", "“”", `""`} {
		marks := []rune(quote)
		dialogue := string(marks[0]) + strings.Repeat("我", 50) + string(marks[1])
		require.Contains(t, narratorHint(strings.Repeat("他看见她。", 6)+dialogue), "用第三人称")
	}
	require.Contains(t, narratorHint(strings.Repeat("我说。“他来了。”", 12)), "用第一人称")
	require.Empty(t, narratorHint(strings.Repeat("我看她。", 20)))
	require.Empty(t, narratorHint("我说。"))
}
