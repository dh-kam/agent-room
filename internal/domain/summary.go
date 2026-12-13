package domain

import "strings"

// Batch 7: message summaries for chat bubbles. The web UI shows the summary
// by default (high-level status scan) and expands to the full Markdown body
// on demand. The server computes the summary so every client agrees.

const SummaryMaxRunes = 140

type MessageSummary struct {
	Summary    string
	Truncated  bool // summary does not carry the whole body
	Expandable bool // full body is worth an expand toggle (multi-line/long/markdown)
	Lines      int
	Chars      int
	HasCode    bool
}

func SummarizeMessage(text string) MessageSummary {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	trimmed := strings.TrimSpace(normalized)
	lines := []string{}
	for _, l := range strings.Split(normalized, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	out := MessageSummary{Lines: len(lines), Chars: len([]rune(trimmed)),
		HasCode: strings.Contains(normalized, "```")}
	if trimmed == "" {
		out.Summary = "(빈 메시지)"
		return out
	}
	first := strings.TrimSpace(lines[0])
	if strings.HasPrefix(first, "```") {
		lang := strings.TrimSpace(strings.TrimPrefix(first, "```"))
		if lang != "" {
			out.Summary = "코드 블록 (" + lang + ")"
		} else {
			out.Summary = "코드 블록"
		}
		out.Truncated = true
		out.Expandable = true
		return out
	}
	// Strip lightweight markdown markers from the headline line.
	first = strings.TrimLeft(first, "#> ")
	first = strings.TrimPrefix(first, "- ")
	first = strings.TrimPrefix(first, "* ")
	first = strings.ReplaceAll(first, "**", "")
	first = strings.ReplaceAll(first, "`", "")
	runes := []rune(first)
	if len(runes) > SummaryMaxRunes {
		first = string(runes[:SummaryMaxRunes]) + "…"
		out.Truncated = true
	}
	if len(lines) > 1 {
		out.Truncated = true
	}
	out.Summary = first
	out.Expandable = out.Truncated || out.HasCode ||
		strings.Contains(normalized, "**") || strings.Contains(normalized, "](") ||
		strings.Contains(normalized, "`") || strings.HasPrefix(trimmed, "#")
	return out
}

func (s MessageSummary) Fields() map[string]any {
	return map[string]any{
		"summary": s.Summary, "summary_truncated": s.Truncated,
		"expandable": s.Expandable, "line_count": s.Lines,
		"char_count": s.Chars, "has_code": s.HasCode,
	}
}
