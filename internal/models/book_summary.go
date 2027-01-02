package models

import (
	"context"
	_ "embed"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

//go:embed summary_system.txt
var summarySystem string

//go:embed summary_task.txt
var summaryTask string

//go:embed summary_rewrite.txt
var summaryRewrite string

//go:embed summary_first.txt
var summaryFirst string

//go:embed summary_third.txt
var summaryThird string

var summaryDialogue = regexp.MustCompile(`[「『“"].*?[」』”"\n]`)

// 只在叙述文字里有明显倾向时给出单一示例，避免对白中的“我”误导模型。
func narratorHint(material string) string {
	narration := summaryDialogue.ReplaceAllString(material, "")
	first := strings.Count(narration, "我")
	third := strings.Count(narration, "他") + strings.Count(narration, "她")
	switch {
	case first >= 10 && first >= 2*third:
		return strings.TrimSpace(summaryFirst)
	case third >= 10 && third >= 2*first:
		return strings.TrimSpace(summaryThird)
	default:
		return ""
	}
}

// 只检查模型生成的草稿，手工编辑和已保存的简介不受影响。
var summaryCommentary = regexp.MustCompile(`(小说|故事|本书|本文|作品)(主要)?(以|围绕|描写了?|讲述了?|讲的是|聚焦于|通过|展现了)|围绕[^。！？]{1,60}展开|穿插了`)

var ErrInvalidSummary = errors.New("invalid book summary")

// GenerateBookSummary 只有通过检查的完整草稿才会返回给编辑者。
func GenerateBookSummary(ctx context.Context, model, title, material string) (string, error) {
	return generateBookSummary(ctx, ollamaChatURL, model, title, material)
}

func generateBookSummary(ctx context.Context, url, model, title, material string) (string, error) {
	messages := []map[string]string{
		{"role": "system", "content": strings.TrimSpace(summarySystem)},
		{"role": "user", "content": strings.Join([]string{"书名：" + title, material, narratorHint(material), strings.TrimSpace(summaryTask)}, "\n\n")},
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
		if size >= 80 && size <= 250 && !repeatedSentence(compact) && !summaryCommentary.MatchString(compact) {
			return text, nil
		}
		if attempt == 0 {
			messages = append(messages, map[string]string{"role": "assistant", "content": text},
				map[string]string{"role": "user", "content": strings.TrimSpace(summaryRewrite)})
		}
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
