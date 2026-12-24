package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// host is where one agent keeps its sessions.
type host struct {
	name string
	dir  string // under the home folder
	// id returns the session a file belongs to; ok is false for files that are not session records.
	// parts is the path below dir.
	id func(parts []string) (id string, ok bool)
}

var hosts = []host{
	{"claude", ".claude/projects", func(p []string) (string, bool) {
		if len(p) == 2 { // <project>/<session>.jsonl
			return strings.TrimSuffix(p[1], ".jsonl"), strings.HasSuffix(p[1], ".jsonl")
		}
		// <project>/<session>/{subagents,tool-results}/...
		return at(p, 1), len(p) > 3 && (p[2] == "subagents" || p[2] == "tool-results")
	}},
	{"grok", ".grok/sessions", func(p []string) (string, bool) { return at(p, 1), len(p) > 2 }},
	{"antigravity", ".gemini/antigravity/brain", brain},
	{"agy", ".gemini/antigravity-cli/brain", brain},
}

// brain keeps to the records: the rest of a brain folder is what the agent made for the user.
func brain(p []string) (string, bool) { return at(p, 0), len(p) > 2 && p[1] == ".system_generated" }

func at(p []string, i int) string {
	if i < len(p) {
		return p[i]
	}
	return ""
}

// Agents lists the agents whose sessions can be scanned.
func Agents() []string {
	out := make([]string, len(hosts))
	for i, h := range hosts {
		out[i] = h.name
	}
	return out
}

// file is one session record.
type file struct {
	agent, session, path string
	size                 int64
	mod                  time.Time
	mode                 fs.FileMode
}

// find lists the records that opts asks for.
func find(home string, opts Options) ([]file, error) {
	var out []file
	for _, h := range hosts {
		if len(opts.Agents) > 0 && !slices.Contains(opts.Agents, h.name) {
			continue
		}
		root := filepath.Join(home, h.dir)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if os.IsNotExist(err) { // an agent that is not installed, or a session removed meanwhile
				return nil
			}
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() || !slices.Contains([]string{".jsonl", ".json", ".txt", ".log"}, filepath.Ext(path)) {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			id, ok := h.id(strings.Split(filepath.ToSlash(rel), "/"))
			if !ok || opts.Session != "" && id != opts.Session {
				return nil
			}
			info, err := d.Info()
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if opts.Session == "" && info.ModTime().Before(opts.Since) {
				return nil
			}
			out = append(out, file{h.name, id, path, info.Size(), info.ModTime(), info.Mode().Perm()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
