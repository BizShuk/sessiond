package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMoveCommandRegisteredAndDryRun(t *testing.T) {
	root := NewRootCmd()
	command, _, err := root.Find([]string{"move"})
	if err != nil {
		t.Fatal(err)
	}
	if command.Name() != "move" {
		t.Fatalf("got command %q, want move", command.Name())
	}
	if err := command.Args(command, []string{"only-one"}); err == nil {
		t.Fatal("move accepted only 1 arg")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	oldProj := "/Users/shuk/projects/from"
	newProj := "/Users/shuk/projects/to"
	sid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	src := filepath.Join(home, ".claude", "projects", "-Users-shuk-projects-from", sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(src), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte(`{"cwd":"`+oldProj+`","sessionId":"`+sid+`"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(src, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	moveAgent, moveApply = "", false
	root.SetArgs([]string{"move", sid, newProj})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "dry-run only") {
		t.Fatalf("expected dry-run notice, got:\n%s", out.String())
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source should still exist after dry-run: %v", err)
	}
}
