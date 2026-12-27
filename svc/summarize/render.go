package summarize

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxToolBlockChars = 1200
	maxHeadlineChars  = 60
)

// RenderMarkdown renders a parsed session into the fixed-heading Markdown
// summary contract shared with superset:
//   - `#`   whole session title
//   - `##`  one round (turn)
//   - `###` one tool execution + its result inside that round
func RenderMarkdown(rec *Record) string {
	var out []string
	title := rec.Meta.Title
	if title == "" {
		title = rec.Meta.SessionID
	}

	out = append(out, "# "+title, "", renderMetaTable(rec), "")

	if len(rec.Turns) == 0 {
		out = append(out, "> 尚無 turn 記錄 (no turns recorded yet)。", "")
	}

	for _, turn := range rec.Turns {
		out = append(out, renderTurn(turn)...)
	}

	if rec.MalformedLines > 0 {
		out = append(out,
			"---",
			"",
			fmt.Sprintf("> ⚠️ %d 行無法解析 (malformed lines skipped)。", rec.MalformedLines),
			"",
		)
	}

	if rec.Meta.Resume != nil && rec.Meta.Resume.Command != "" {
		cwd := rec.Meta.Resume.Cwd
		if cwd == "" {
			cwd = rec.Meta.WorkspacePath
		}
		out = append(out,
			"---",
			"",
			"## Resume",
			"",
			"```bash",
			"cd "+cwd,
			rec.Meta.Resume.Command,
			"```",
			"",
		)
	}

	return strings.Join(out, "\n")
}

func renderMetaTable(rec *Record) string {
	rows := [][2]string{
		{"agent", fmt.Sprintf("`%s`", rec.Meta.Agent)},
		{"session", fmt.Sprintf("`%s`", rec.Meta.SessionID)},
		{"workspace", fmt.Sprintf("`%s`", rec.Meta.WorkspacePath)},
		{"turns", fmt.Sprintf("%d", len(rec.Turns))},
		{"started", formatStamp(rec.Meta.CreatedAt)},
		{"size", formatBytes(rec.SizeBytes)},
	}
	lines := make([]string, 0, len(rows)+2)
	lines = append(lines, "| | |", "| --- | --- |")
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("| %s | %s |", r[0], r[1]))
	}
	return strings.Join(lines, "\n")
}

func renderTurn(turn Turn) []string {
	headlineSrc := turn.User
	if headlineSrc == "" {
		headlineSrc = turn.Summary
	}
	if headlineSrc == "" {
		headlineSrc = fmt.Sprintf("turn %d", turn.Index)
	}
	headline := clipHeadline(headlineSrc)
	flag := ""
	if turn.Status == "error" {
		flag = " ❌"
	}

	out := []string{
		fmt.Sprintf("## Round %d — %s%s", turn.Index, headline, flag),
		"",
		fmt.Sprintf("`%s` · `%s` · summary source `%s`", formatStamp(turn.At), turn.Event, turn.Source),
		"",
	}

	if turn.User != "" {
		out = append(out, "Prompt:", "", quote(turn.User), "")
	}
	if turn.Summary != "" {
		out = append(out, turn.Summary, "")
	}
	for _, tool := range turn.Tools {
		out = append(out, renderTool(tool)...)
	}
	return out
}

func renderTool(tool ToolCall) []string {
	mark := "🔧"
	if tool.Status == "error" {
		mark = "❌"
	}
	took := ""
	if tool.DurationMs != nil {
		took = fmt.Sprintf(" · %dms", *tool.DurationMs)
	}
	out := []string{
		fmt.Sprintf("### %s %s%s", mark, tool.Name, took),
		"",
	}
	if tool.Input != "" {
		out = append(out, "```sh", clamp(tool.Input), "```", "")
	}
	if tool.Result != "" {
		out = append(out, "```text", clamp(tool.Result), "```", "")
	}
	return out
}

func quote(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}

func clipHeadline(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	line := strings.TrimSpace(first)
	if utf8.RuneCountInString(line) <= maxHeadlineChars {
		return line
	}
	return string([]rune(line)[:maxHeadlineChars]) + "…"
}

func clamp(text string) string {
	if utf8.RuneCountInString(text) <= maxToolBlockChars {
		return text
	}
	return string([]rune(text)[:maxToolBlockChars]) + "\n… (truncated)"
}

func formatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func formatStamp(iso string) string {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, iso); err == nil {
			return t.UTC().Format("2006-01-02 15:04")
		}
	}
	if iso == "" {
		return "—"
	}
	return iso
}
