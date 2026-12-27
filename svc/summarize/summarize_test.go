package summarize

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectAgent(t *testing.T) {
	home := t.TempDir()
	cases := []struct {
		rel  string
		want string
	}{
		{".claude/projects/foo/s1.jsonl", AgentClaude},
		{".grok/sessions/proj/s1/chat_history.jsonl", AgentGrok},
		{".gemini/antigravity-cli/brain/id/.system_generated/logs/transcript.jsonl", AgentAntigravity},
		{".gemini/antigravity/brain/id/.system_generated/logs/transcript.jsonl", AgentAntigravity},
		{".codex/sessions/2026/12/25/rollout-1.jsonl", AgentCodex},
		{"other/session.jsonl", ""},
	}
	for _, tc := range cases {
		got := DetectAgent(filepath.Join(home, tc.rel), home)
		if got != tc.want {
			t.Errorf("DetectAgent(%s) = %q, want %q", tc.rel, got, tc.want)
		}
	}
}

func TestClaudeSessionSummary(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".claude", "projects", "proj", "abc.jsonl")
	writeFile(t, p, strings.Join([]string{
		`{"type":"custom-title","customTitle":"Fix auth bug","sessionId":"s-1","cwd":"/repo"}`,
		`{"type":"user","timestamp":"2026-12-25T10:00:00Z","message":{"content":"Please fix login"}}`,
		`{"type":"user","timestamp":"2026-12-25T10:00:01Z","message":{"content":[{"type":"tool_result","content":"ignored"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Working on it"},{"type":"tool_use","name":"Read","input":{"path":"a.go"}}]}}`,
		`not json`,
	}, "\n")+"\n")

	rec, err := ReadSession(p, home)
	if err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(rec)
	for _, want := range []string{
		"# Fix auth bug",
		"| agent | `claude` |",
		"| session | `s-1` |",
		"| workspace | `/repo` |",
		"| turns | 1 |",
		"## Round 1 — Please fix login",
		"> Please fix login",
		"Working on it",
		"### 🔧 Read",
		`{"path":"a.go"}`,
		"1 行無法解析",
		"claude --resume s-1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestGrokSessionSummary(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".grok", "sessions", "proj", "g-1")
	writeFile(t, filepath.Join(dir, "summary.json"), `{
		"info": {"id": "g-1", "cwd": "/work"},
		"generated_title": "Grok Title",
		"created_at": "2026-12-25T08:00:00Z",
		"last_active_at": "2026-12-25T09:00:00Z"
	}`)
	chat := filepath.Join(dir, "chat_history.jsonl")
	writeFile(t, chat, strings.Join([]string{
		`{"type":"user","content":"<user_query>Hello Grok</user_query>"}`,
		`{"type":"assistant","content":"Hi there","tool_calls":[{"function":{"name":"bash","arguments":"ls"}}]}`,
	}, "\n")+"\n")

	rec, err := ReadSession(chat, home)
	if err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(rec)
	for _, want := range []string{
		"# Grok Title",
		"| agent | `grok` |",
		"## Round 1 — Hello Grok",
		"Hi there",
		"### 🔧 bash",
		"grok --resume g-1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestAgyTranscriptSummary(t *testing.T) {
	home := t.TempDir()
	agyRoot := filepath.Join(home, ".gemini", "antigravity-cli")
	writeFile(t, filepath.Join(agyRoot, "history.jsonl"),
		`{"conversationId":"conv-1","workspace":"/ws","display":"Build CLI","timestamp":1766656800000}`+"\n")
	transcript := filepath.Join(agyRoot, "brain", "conv-1", ".system_generated", "logs", "transcript.jsonl")
	writeFile(t, transcript, strings.Join([]string{
		`{"type":"USER_INPUT","created_at":"2026-12-25T10:00:00Z","content":"<USER_REQUEST>Build CLI</USER_REQUEST>\n<ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}`,
		`{"type":"PLANNER_RESPONSE","content":"Done building","tool_calls":[{"name":"run_command","args":{"cmd":"go test"}}]}`,
	}, "\n")+"\n")

	rec, err := ReadSession(transcript, home)
	if err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(rec)
	for _, want := range []string{
		"# Build CLI",
		"| agent | `antigravity` |",
		"| workspace | `/ws` |",
		"## Round 1 — Build CLI",
		"Done building",
		"### 🔧 run_command",
		"agy --resume conv-1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestCodexSessionSummary(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".codex", "sessions", "2026", "12", "25", "rollout-1.jsonl")
	writeFile(t, p, strings.Join([]string{
		`{"type":"session_meta","timestamp":"2026-12-25T10:00:00Z","payload":{"id":"cx-1","cwd":"/codex"}}`,
		`{"type":"response_item","timestamp":"2026-12-25T10:01:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Explain code"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-25T10:02:00Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Here is how it works"}]}}`,
	}, "\n")+"\n")

	rec, err := ReadSession(p, home)
	if err != nil {
		t.Fatal(err)
	}
	md := RenderMarkdown(rec)
	for _, want := range []string{
		"# Explain code",
		"| agent | `codex` |",
		"| session | `cx-1` |",
		"Here is how it works",
		"codex resume cx-1",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestReadSessionFromFolder(t *testing.T) {
	home := t.TempDir()

	// Grok session folder
	grokDir := filepath.Join(home, ".grok", "sessions", "proj", "g-dir")
	writeFile(t, filepath.Join(grokDir, "summary.json"), `{"info":{"id":"g-dir","cwd":"/w"},"generated_title":"Grok Folder"}`)
	writeFile(t, filepath.Join(grokDir, "chat_history.jsonl"), `{"type":"user","content":"Hello"}`+"\n")
	rec, err := ReadSession(grokDir, home)
	if err != nil {
		t.Fatalf("grok folder: %v", err)
	}
	if rec.Meta.Title != "Grok Folder" || len(rec.Turns) != 1 {
		t.Fatalf("unexpected grok record: %+v", rec)
	}

	// Antigravity brain folder
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "conv-dir")
	writeFile(t, filepath.Join(agyDir, ".system_generated", "logs", "transcript.jsonl"),
		`{"type":"USER_INPUT","created_at":"2026-12-25T10:00:00Z","content":"<USER_REQUEST>Agy Folder</USER_REQUEST>"}`+"\n")
	rec, err = ReadSession(agyDir, home)
	if err != nil {
		t.Fatalf("agy folder: %v", err)
	}
	if rec.Meta.Title != "Agy Folder" || rec.Meta.SessionID != "conv-dir" {
		t.Fatalf("unexpected agy record: %+v", rec)
	}

	// Claude companion folder resolves to sibling <session>.jsonl
	claudeDir := filepath.Join(home, ".claude", "projects", "proj", "c-dir")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, claudeDir+".jsonl", `{"type":"user","sessionId":"c-dir","message":{"content":"Claude Folder"}}`+"\n")
	rec, err = ReadSession(claudeDir, home)
	if err != nil {
		t.Fatalf("claude folder: %v", err)
	}
	if rec.Meta.Title != "Claude Folder" {
		t.Fatalf("unexpected claude record: %+v", rec)
	}

	// Empty folder fails clearly
	empty := filepath.Join(home, ".grok", "sessions", "proj", "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSession(empty, home); err == nil {
		t.Fatal("expected error for empty folder")
	}
}

func TestUnsupportedPath(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, "other", "random.jsonl")
	writeFile(t, p, "{}\n")
	if _, err := ReadSession(p, home); err == nil {
		t.Fatal("expected error for unsupported path")
	}
}
