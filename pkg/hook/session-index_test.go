package hook

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func indexOpts(t *testing.T, stdin string, args ...string) (IndexOptions, string, *bytes.Buffer) {
	t.Helper()
	var stdout bytes.Buffer
	dir := t.TempDir()
	return IndexOptions{
		Args:    args,
		Stdin:   strings.NewReader(stdin),
		Stdout:  &stdout,
		Stderr:  &bytes.Buffer{},
		DataDir: dir,
		Home:    t.TempDir(),
		Now:     func() time.Time { return time.Date(2026, 8, 2, 3, 4, 5, 0, time.UTC) },
		Getenv:  func(string) string { return "" },
		Paused:  func() (bool, error) { return false, nil },
		Query:   func(string, string) (string, error) { return "", nil },
	}, dir, &stdout
}

func TestSessionIndexClaudeUpsertKeepsKnownFields(t *testing.T) {
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	body := strings.Join([]string{
		`{"type":"user","cwd":"/work/app"}`,
		`{"type":"ai-title","aiTitle":"first title"}`,
		`{"type":"custom-title","customTitle":"renamed"}`,
	}, "\n")
	if err := os.WriteFile(transcript, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := `{"session_id":"s1","cwd":"","transcript_path":"` + transcript + `"}`
	opts, dir, _ := indexOpts(t, payload)
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "claude", "claude.2026-08-02.md")
	got := mustRead(t, path)
	if got != "- s1 | /work/app | renamed\n" {
		t.Fatalf("line = %q", got)
	}

	opts.Stdin = strings.NewReader(`{"session_id":"s1","transcript_path":"/missing"}`)
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if again := mustRead(t, path); again != got {
		t.Fatalf("kept line = %q, want %q", again, got)
	}
}

func TestSessionIndexPausedWritesNothing(t *testing.T) {
	opts, dir, stdout := indexOpts(t, `{"session_id":"s1","cwd":"/work"}`, "agy")
	opts.Paused = func() (bool, error) { return true, nil }
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "{}\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("paused wrote %d files", len(entries))
	}
}

func TestSessionIndexGrokSkipsShutdownAndReadsSummary(t *testing.T) {
	opts, dir, _ := indexOpts(t, `{"reason":"shutdown","session_id":"s1"}`)
	opts.Getenv = func(key string) string {
		if key == "GROK_HOOK_EVENT" {
			return "stop"
		}
		return ""
	}
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "grok", "grok.2026-08-02.md")); !os.IsNotExist(err) {
		t.Fatalf("shutdown wrote a file: %v", err)
	}

	summaryDir := filepath.Join(opts.Home, ".grok", "sessions", "proj", "s2")
	if err := os.MkdirAll(summaryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	summary := `{"generated_title":"grok title","info":{"cwd":"/from/summary"}}`
	if err := os.WriteFile(filepath.Join(summaryDir, "summary.json"), []byte(summary), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Stdin = strings.NewReader(`{"session_id":"s2"}`)
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	got := mustRead(t, filepath.Join(dir, "grok", "grok.2026-08-02.md"))
	if got != "- s2 | /from/summary | grok title\n" {
		t.Fatalf("line = %q", got)
	}
}

func TestSessionIndexAgyUsesQueryAndBrainID(t *testing.T) {
	opts, dir, stdout := indexOpts(t, `{
		"transcriptPath":"/Users/x/.gemini/antigravity/brain/01234567-89ab-cdef-0123-456789abcdef/conv.json",
		"cwd":""
	}`, "agy")
	db := filepath.Join(opts.Home, ".gemini", "antigravity", "conversation_summaries.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, []byte("not a real db"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Query = func(_, query string) (string, error) {
		switch {
		case strings.HasPrefix(query, "select title"):
			return "agy title", nil
		case strings.HasPrefix(query, "select workspace_uris"):
			return `["file:///work/a%20b"]`, nil
		default:
			return "antigravity", nil
		}
	}
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "{}\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
	got := mustRead(t, filepath.Join(dir, "antigravity", "antigravity.2026-08-02.md"))
	want := "- 01234567-89ab-cdef-0123-456789abcdef | /work/a b | agy title\n"
	if got != want {
		t.Fatalf("line = %q", got)
	}
}

func TestSessionIndexPrunesOldFiles(t *testing.T) {
	opts, dir, _ := indexOpts(t, `{"session_id":"s1","cwd":"/work"}`)
	old := filepath.Join(dir, "claude", "claude.2020-01-01.md")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("- old | /x | y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := opts.Now().Add(-40 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old file still present: %v", err)
	}
}

func TestSessionIndexUnknownHost(t *testing.T) {
	opts, dir, _ := indexOpts(t, `{"session_id":"s1"}`, "nope")
	if err := RunSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("unknown host wrote files")
	}
}

func TestInstallSessionIndexScript(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	opts := InstallOptions{Dir: dir, Binary: "/usr/local/bin/sessiond", Stdout: &out}
	if err := installSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "session-index.sh")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote the script")
	}
	if !strings.Contains(out.String(), "would write") {
		t.Fatalf("stdout = %q", out.String())
	}

	opts.Apply = true
	out.Reset()
	if err := installSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "session-index.sh")
	body := mustRead(t, path)
	if !strings.Contains(body, `exec '/usr/local/bin/sessiond' hook session-index "$@"`) {
		t.Fatalf("script = %q", body)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&0o111 == 0 {
		t.Fatalf("mode = %o, want executable", info.Mode())
	}

	opts.Command = "sessiond hook session-index grok"
	if err := installSessionIndex(opts); err != nil {
		t.Fatal(err)
	}
	custom := mustRead(t, path)
	if !strings.Contains(custom, "sessiond hook session-index grok\n") {
		t.Fatalf("custom script = %q", custom)
	}
	if strings.Contains(custom, "exec ") {
		t.Fatalf("custom script still execs the default: %q", custom)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
