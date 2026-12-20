package models

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAskLongChapter(t *testing.T) {
	first := strings.Repeat("春", chapterChunkSize-10) + "\n"
	last := strings.Repeat("秋", 50)
	require.Equal(t, []string{first, last}, chapterParts(first+last))
	unbroken := strings.Repeat("雨", 2*chapterChunkSize+1)
	assert.Equal(t, unbroken, strings.Join(chapterParts(unbroken), ""))

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model         string
			Stream, Think bool
			Messages      []struct{ Content string }
			Options       struct {
				Size int `json:"num_ctx"`
			}
		}
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) || !assert.Len(t, req.Messages, 2) {
			return
		}
		assert.Equal(t, "local/example:4B", req.Model)
		assert.True(t, req.Stream)
		assert.False(t, req.Think)
		input := req.Messages[1].Content
		assert.Contains(t, input, "季节")
		assert.Contains(t, input, "请概括")
		calls++
		switch calls {
		case 1, 2:
			assert.Contains(t, input, []string{first, last}[calls-1])
			if calls == 1 {
				assert.Equal(t, 32768, req.Options.Size)
			}
			fmt.Fprintf(w, `{"message":{"content":"笔记%d"},"done":true}`, calls)
		case 3:
			assert.Contains(t, input, "笔记1\n笔记2")
			fmt.Fprintln(w, `{"message":{"thinking":"略"}}`)
			fmt.Fprintln(w, `{"message":{"content":"春"}}`)
			fmt.Fprintln(w, `{"message":{"content":"秋"},"done":true}`)
		}
	}))
	defer server.Close()
	var got []ChapterReply
	err := chapterAssistant{url: server.URL, model: "local/example:4B"}.ask(context.Background(), "季节", first+last, "请概括", func(r ChapterReply) { got = append(got, r) })
	require.NoError(t, err)
	assert.Equal(t, []ChapterReply{{Part: 1, Total: 2}, {Part: 2, Total: 2}, {Content: "春"}, {Content: "秋"}}, got)
}

func TestAskChapterIncomplete(t *testing.T) {
	for _, tc := range []struct {
		data string
		want error
	}{
		{`{"message":{"content":"未完"}}`, ErrModelInterrupted},
		{`{"done":true}`, ErrModelInterrupted},
		{`{"error":"failed"}`, ErrModelInterrupted},
		{`{"done":true,"done_reason":"length"}`, ErrModelLength},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.data) }))
		err := chapterAssistant{url: server.URL, model: "local/example:4B"}.ask(context.Background(), "章", "文", "问", func(ChapterReply) {})
		server.Close()
		assert.ErrorIs(t, err, tc.want)
	}
}

func TestAskChapterCancelWhileStreaming(t *testing.T) {
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"message":{"content":"开头"}}`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(3 * time.Second):
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := chapterAssistant{url: server.URL, model: "local/example:4B"}.ask(ctx, "章", "文", "问", func(r ChapterReply) {
		assert.Equal(t, "开头", r.Content)
		cancel()
	})
	require.Error(t, err)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("request not canceled")
	}
}
