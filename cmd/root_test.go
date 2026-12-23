package cmd

import (
	"testing"
)

func TestRootOmitsSummarizeInstall(t *testing.T) {
	root := NewRootCmd()
	if root.Version != "0.2.0" {
		t.Fatalf("version = %q, want 0.2.0", root.Version)
	}
	if _, _, err := root.Find([]string{"uninstall"}); err == nil {
		t.Fatal("uninstall still registered")
	}
	command, _, err := root.Find([]string{"install"})
	if err != nil {
		t.Fatal(err)
	}
	if command.RunE != nil || command.Run != nil {
		t.Fatal("install still writes the summarize project hook")
	}
}

func TestRootIncludesPauseAndResume(t *testing.T) {
	root := NewRootCmd()
	for _, name := range []string{"pause", "resume"} {
		command, _, err := root.Find([]string{name})
		if err != nil {
			t.Fatal(err)
		}
		if command.Name() != name {
			t.Fatalf("got command %q, want %q", command.Name(), name)
		}
		if err := command.Args(command, nil); err == nil {
			t.Errorf("%s accepted no hook name", name)
		}
		if err := command.Args(command, []string{"session-index"}); err != nil {
			t.Errorf("%s rejected hook name: %v", name, err)
		}
	}
	command, _, err := root.Find([]string{"stop"})
	if err == nil && command.Name() == "stop" {
		t.Fatal("root still includes stop")
	}
}
