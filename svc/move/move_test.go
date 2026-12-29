package move

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeOldFile(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestEncodeClaudeProject(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"/Users/shuk/projects/tools/sessiond", "-Users-shuk-projects-tools-sessiond"},
		{"/Users/shuk/projects/tools/ocr_agent", "-Users-shuk-projects-tools-ocr-agent"},
		{"/Users/shuk/projects/product/bizshuk.github.io", "-Users-shuk-projects-product-bizshuk-github-io"},
	}
	for _, tc := range tests {
		if got := encodeClaudeProject(tc.in); got != tc.want {
			t.Errorf("encodeClaudeProject(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMoveClaudeSession(t *testing.T) {
	home := t.TempDir()
	oldProj := "/Users/shuk/projects/old_app"
	newProj := "/Users/shuk/projects/new.app"
	sid := "11111111-2222-3333-4444-555555555555"
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-time.Hour)

	srcDir := filepath.Join(home, ".claude", "projects", encodeClaudeProject(oldProj))
	srcJSONL := filepath.Join(srcDir, sid+".jsonl")
	srcSub := filepath.Join(srcDir, sid, "subagents", "sub1.jsonl")
	histPath := filepath.Join(home, ".claude", "history.jsonl")

	writeOldFile(t, srcJSONL,
		`{"type":"user","sessionId":"`+sid+`","cwd":"`+oldProj+`","message":{"role":"user","content":"hi"}}`+"\n"+
			`{"type":"assistant","sessionId":"`+sid+`","cwd":"`+oldProj+`"}`+"\n",
		oldTime,
	)
	writeOldFile(t, srcSub,
		`{"type":"user","sessionId":"`+sid+`","cwd":"`+oldProj+`"}`+"\n",
		oldTime,
	)
	writeOldFile(t, histPath,
		`{"display":"hi","project":"`+oldProj+`","sessionId":"`+sid+`"}`+"\n"+
			`{"display":"other","project":"`+oldProj+`","sessionId":"other-id"}`+"\n",
		oldTime,
	)

	plan, err := BuildPlan(Options{
		Home:    home,
		Session: sid,
		NewPath: newProj,
		Now:     now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Agent != "claude" {
		t.Fatalf("agent = %q, want claude", plan.Agent)
	}
	if plan.OldProject != oldProj || plan.NewProject != newProj {
		t.Fatalf("project = %q -> %q", plan.OldProject, plan.NewProject)
	}
	if len(plan.Moves) != 2 {
		t.Fatalf("moves = %d, want 2", len(plan.Moves))
	}

	// Dry-run must not move anything.
	if _, err := os.Stat(srcJSONL); err != nil {
		t.Fatalf("source jsonl disappeared before Apply: %v", err)
	}

	if err := Apply(plan); err != nil {
		t.Fatal(err)
	}

	dstDir := filepath.Join(home, ".claude", "projects", encodeClaudeProject(newProj))
	dstJSONL := filepath.Join(dstDir, sid+".jsonl")
	dstSub := filepath.Join(dstDir, sid, "subagents", "sub1.jsonl")

	if _, err := os.Stat(srcJSONL); !os.IsNotExist(err) {
		t.Fatalf("source jsonl still exists after Apply")
	}
	raw, err := os.ReadFile(dstJSONL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cwd":"`+newProj+`"`) || strings.Contains(string(raw), oldProj) {
		t.Fatalf("unexpected dst jsonl content: %s", raw)
	}

	subRaw, err := os.ReadFile(dstSub)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(subRaw), `"cwd":"`+newProj+`"`) {
		t.Fatalf("subagent cwd not updated: %s", subRaw)
	}

	histRaw, err := os.ReadFile(histPath)
	if err != nil {
		t.Fatal(err)
	}
	histLines := strings.Split(strings.TrimSpace(string(histRaw)), "\n")
	if len(histLines) != 2 {
		t.Fatalf("history lines = %d, want 2", len(histLines))
	}
	if !strings.Contains(histLines[0], newProj) {
		t.Fatalf("target history line not updated: %s", histLines[0])
	}
	if !strings.Contains(histLines[1], oldProj) {
		t.Fatalf("unrelated history line was modified: %s", histLines[1])
	}
}

func TestMoveGrokSession(t *testing.T) {
	home := t.TempDir()
	oldProj := "/Users/shuk/projects/data/old"
	newProj := "/Users/shuk/projects/data/new"
	sid := "01a28c33-2a45-7783-a0e5-457864c4cbbe"
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-time.Hour)

	srcSession := filepath.Join(home, ".grok", "sessions", url.PathEscape(oldProj), sid)
	writeOldFile(t, filepath.Join(srcSession, "summary.json"),
		`{"info":{"id":"`+sid+`","cwd":"`+oldProj+`"},"git_root_dir":"`+oldProj+`","generated_title":"test"}`+"\n",
		oldTime,
	)
	writeOldFile(t, filepath.Join(srcSession, "prompt_context.json"),
		`{"working_directory":"`+oldProj+`"}`+"\n",
		oldTime,
	)

	plan, err := BuildPlan(Options{
		Home:    home,
		Session: sid,
		NewPath: newProj,
		Now:     now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Agent != "grok" {
		t.Fatalf("agent = %q, want grok", plan.Agent)
	}
	if err := Apply(plan); err != nil {
		t.Fatal(err)
	}

	dstSession := filepath.Join(home, ".grok", "sessions", url.PathEscape(newProj), sid)
	if _, err := os.Stat(srcSession); !os.IsNotExist(err) {
		t.Fatalf("source grok session still exists")
	}

	var summary struct {
		Info struct {
			CWD string `json:"cwd"`
		} `json:"info"`
		GitRootDir string `json:"git_root_dir"`
	}
	data, err := os.ReadFile(filepath.Join(dstSession, "summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Info.CWD != newProj || summary.GitRootDir != newProj {
		t.Fatalf("summary not updated: %+v", summary)
	}

	var ctx struct {
		WorkingDirectory string `json:"working_directory"`
	}
	data, err = os.ReadFile(filepath.Join(dstSession, "prompt_context.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.WorkingDirectory != newProj {
		t.Fatalf("working_directory = %q, want %q", ctx.WorkingDirectory, newProj)
	}
}

func TestBuildPlanRejectsInUseAndCollision(t *testing.T) {
	home := t.TempDir()
	oldProj := "/Users/shuk/projects/a"
	newProj := "/Users/shuk/projects/b"
	sid := "sess-1"
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	srcJSONL := filepath.Join(home, ".claude", "projects", encodeClaudeProject(oldProj), sid+".jsonl")
	writeOldFile(t, srcJSONL, `{"cwd":"`+oldProj+`"}`+"\n", now.Add(-2*time.Minute))

	if _, err := BuildPlan(Options{Home: home, Session: sid, NewPath: newProj, Now: now}); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("expected in-use error, got %v", err)
	}

	// Age the source, create destination collision.
	oldTime := now.Add(-time.Hour)
	if err := os.Chtimes(srcJSONL, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	dstJSONL := filepath.Join(home, ".claude", "projects", encodeClaudeProject(newProj), sid+".jsonl")
	writeOldFile(t, dstJSONL, `{"cwd":"`+newProj+`"}`+"\n", oldTime)

	if _, err := BuildPlan(Options{Home: home, Session: sid, NewPath: newProj, Now: now}); err == nil || !strings.Contains(err.Error(), "multiple projects") {
		t.Fatalf("expected duplicate session error, got %v", err)
	}
}

func TestBuildPlanAmbiguousAgent(t *testing.T) {
	home := t.TempDir()
	oldProj := "/Users/shuk/projects/a"
	newProj := "/Users/shuk/projects/b"
	sid := "shared-id"
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-time.Hour)

	writeOldFile(t, filepath.Join(home, ".claude", "projects", encodeClaudeProject(oldProj), sid+".jsonl"), `{"cwd":"`+oldProj+`"}`+"\n", oldTime)
	writeOldFile(t, filepath.Join(home, ".grok", "sessions", url.PathEscape(oldProj), sid, "summary.json"), `{"info":{"cwd":"`+oldProj+`"}}`+"\n", oldTime)

	if _, err := BuildPlan(Options{Home: home, Session: sid, NewPath: newProj, Now: now}); err == nil || !strings.Contains(err.Error(), "multiple agents") {
		t.Fatalf("expected ambiguous agent error, got %v", err)
	}
}
