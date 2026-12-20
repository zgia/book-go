package conf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOllamaConfig(t *testing.T) {
	t.Setenv("BOOK_WORK_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "app.ini")
	load := func(value string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte("[ollama]\nMODELS = "+value+"\n"), 0600))
		require.NoError(t, Init(path))
	}

	load(" first:4b, org/second:4B , , first:4b ")
	require.Equal(t, []string{"first:4b", "org/second:4B"}, OllamaModels)
	for input, want := range map[string]string{"": "first:4b", "org/second:4B": "org/second:4B", "unknown": ""} {
		got, ok := OllamaModel(input)
		require.Equal(t, want, got)
		require.Equal(t, want != "", ok)
	}

	load("")
	require.Empty(t, OllamaModels)
	_, ok := OllamaModel("")
	require.False(t, ok)
}
