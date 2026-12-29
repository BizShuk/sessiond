// Package move relocates an agent session to a different project path.
package move

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// quiet is how long a session must have been left alone before it is moved:
// a running agent writes to its session files.
const quiet = 10 * time.Minute

var supportedAgents = []string{"claude", "grok"}

// Agents lists the agents whose sessions can be moved to another project path.
func Agents() []string {
	return slices.Clone(supportedAgents)
}

// Options describes a session move request.
type Options struct {
	Home    string
	Agent   string // optional: claude or grok; auto-detected when empty
	Session string
	NewPath string
	Now     time.Time
}

// FileMove is one file or directory rename.
type FileMove struct {
	From string
	To   string
}

// Plan describes every change needed to move a session.
type Plan struct {
	Agent      string
	Session    string
	OldProject string
	NewProject string
	Moves      []FileMove
	Updates    []string // metadata files whose project/cwd fields will be updated

	// internal fields populated by agent planners
	home        string
	lastMod     time.Time
	claudeFiles []string // moved JSONL files to update cwd in (relative to new location)
	claudeHist  string
	grokSummary string
	grokContext string
}

// BuildPlan locates the session and computes the move plan without modifying disk.
func BuildPlan(opts Options) (*Plan, error) {
	if opts.Session == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	if strings.ContainsAny(opts.Session, `/\`) || opts.Session == "." || opts.Session == ".." {
		return nil, fmt.Errorf("invalid session ID %q", opts.Session)
	}
	if opts.NewPath == "" {
		return nil, fmt.Errorf("new project path is required")
	}
	if opts.Agent != "" && !slices.Contains(supportedAgents, opts.Agent) {
		return nil, fmt.Errorf("unknown agent %q (want %s)", opts.Agent, strings.Join(supportedAgents, ", "))
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}

	newPath, err := filepath.Abs(opts.NewPath)
	if err != nil {
		return nil, fmt.Errorf("resolve new project path: %w", err)
	}
	newPath = filepath.Clean(newPath)

	var found []*Plan
	var searchAgents []string
	if opts.Agent != "" {
		searchAgents = []string{opts.Agent}
	} else {
		searchAgents = supportedAgents
	}

	for _, agent := range searchAgents {
		var p *Plan
		switch agent {
		case "claude":
			p, err = planClaude(opts.Home, opts.Session, newPath)
		case "grok":
			p, err = planGrok(opts.Home, opts.Session, newPath)
		}
		if err != nil {
			return nil, err
		}
		if p != nil {
			found = append(found, p)
		}
	}

	if len(found) == 0 {
		if opts.Agent != "" {
			return nil, fmt.Errorf("%s session %q not found", opts.Agent, opts.Session)
		}
		return nil, fmt.Errorf("session %q not found in %s", opts.Session, strings.Join(supportedAgents, ", "))
	}
	if len(found) > 1 {
		names := make([]string, len(found))
		for i, p := range found {
			names[i] = p.Agent
		}
		return nil, fmt.Errorf("session %q found in multiple agents (%s); specify --agent", opts.Session, strings.Join(names, ", "))
	}

	plan := found[0]
	plan.home = opts.Home
	if opts.Now.Sub(plan.lastMod) < quiet {
		return nil, fmt.Errorf("%s session %q is in use (modified %s ago)", plan.Agent, plan.Session, opts.Now.Sub(plan.lastMod).Truncate(time.Second))
	}
	if plan.OldProject != "" && filepath.Clean(plan.OldProject) == newPath {
		return nil, fmt.Errorf("%s session %q is already at %s", plan.Agent, plan.Session, newPath)
	}
	for _, m := range plan.Moves {
		if filepath.Clean(m.From) == filepath.Clean(m.To) {
			return nil, fmt.Errorf("source and destination are identical: %s", m.From)
		}
		if _, err := os.Lstat(m.To); err == nil {
			return nil, fmt.Errorf("destination already exists: %s", m.To)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("stat destination %s: %w", m.To, err)
		}
	}
	return plan, nil
}

// Apply executes the move plan.
func Apply(plan *Plan) error {
	if plan == nil {
		return fmt.Errorf("nil plan")
	}
	// Ensure destination parent directories exist.
	for _, m := range plan.Moves {
		if err := os.MkdirAll(filepath.Dir(m.To), 0o700); err != nil {
			return fmt.Errorf("create destination directory: %w", err)
		}
	}
	// Rename all session files/directories.
	var moved []FileMove
	for _, m := range plan.Moves {
		if err := os.Rename(m.From, m.To); err != nil {
			// Best-effort rollback for already-moved items.
			for i := len(moved) - 1; i >= 0; i-- {
				_ = os.Rename(moved[i].To, moved[i].From)
			}
			return fmt.Errorf("move %s -> %s: %w", m.From, m.To, err)
		}
		moved = append(moved, m)
	}

	switch plan.Agent {
	case "claude":
		return applyClaudeUpdates(plan)
	case "grok":
		return applyGrokUpdates(plan)
	default:
		return fmt.Errorf("unsupported agent %q", plan.Agent)
	}
}

// latestMod returns the newest ModTime across a file or directory tree.
func latestMod(path string) (time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, err
	}
	latest := info.ModTime()
	if !info.IsDir() {
		return latest, nil
	}
	err = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.ModTime().After(latest) {
			latest = fi.ModTime()
		}
		return nil
	})
	return latest, err
}

// writeAtomic replaces path in place while preserving file permissions and mod time.
func writeAtomic(path string, data []byte, mode fs.FileMode, mod time.Time) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sessiond-move-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	if err := os.Chtimes(tmp.Name(), mod, mod); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
