package models

import (
	"context"
	_ "embed"
	"errors"
	"strings"
	"unicode/utf8"
)

//go:embed summary_system.txt
var summarySystem string

//go:embed summary_task.txt
var summaryTask string

var ErrInvalidSummary = errors.New("invalid book summary")

// GenerateBookSummary 只有通过检查的完整草稿才会返回给编辑者。
func GenerateBookSummary(ctx context.Context, model, title, material string) (string, error) {
	return generateBookSummary(ctx, ollamaChatURL, model, title, material)
}

func generateBookSummary(ctx context.Context, url, model, title, material string) (string, error) {
	messages := []map[string]string{
		{"role": "system", "content": strings.TrimSpace(summarySystem)},
		{"role": "user", "content": "书名：" + title + "\n\n" + material + "\n\n" + strings.TrimSpace(summaryTask)},
	}
	for attempt := 0; attempt < 2; attempt++ {
		var draft strings.Builder
		err := streamOllama(ctx, url, model, messages, 16384, 1024, 0.25, func(part string) { draft.WriteString(part) })
		if err != nil {
			return "", err
		}
		text := strings.TrimSpace(draft.String())
		if strings.Contains(text, "材料不足") || strings.Contains(text, "<think>") {
			return "", ErrInvalidSummary
		}
		compact := strings.Join(strings.Fields(text), "")
		size := utf8.RuneCountInString(compact)
		if size >= 80 && size <= 250 && !repeatedSentence(compact) {
			return text, nil
		}
		change := "删去重复、具体场景和支线，只保留全书主要内容"
		if size < 80 {
			change = "补充原文可确认的人物关系或主题"
		}
		messages = append(messages, map[string]string{"role": "assistant", "content": text},
			map[string]string{"role": "user", "content": "上稿字数不符或有重复句，请" + change + "。用第三人称概括全书，约120字，只输出正文。"})
	}
	return "", ErrInvalidSummary
}

func repeatedSentence(text string) bool {
	seen := map[string]bool{}
	for _, sentence := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("。！？!?", r) }) {
		if utf8.RuneCountInString(sentence) < 16 {
			continue
		}
		if seen[sentence] {
			return true
		}
		seen[sentence] = true
	}
	return false
}
