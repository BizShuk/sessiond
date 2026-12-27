package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSummarizeCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	sessionFile := filepath.Join(home, ".claude", "projects", "p", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(sessionFile), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"type":"user","timestamp":"2026-12-25T10:00:00Z","sessionId":"s1","cwd":"/p","message":{"content":"Hi"}}` + "\n"
	if err := os.WriteFile(sessionFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	root := NewRootCmd()
	root.SetOut(&out)
	root.SetArgs([]string{"summarize", sessionFile})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "# Hi") {
		t.Fatalf("unexpected output:\n%s", out.String())
	}
}
