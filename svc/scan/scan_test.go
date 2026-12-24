package scan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bizshuk/securitysdk/svc/redact"

	"github.com/bizshuk/sessiond/svc/sanitize"
)

const line = `{"type":"user","message":{"content":"password: hunter22"}}` + "\n"

// home builds a home folder with one file per path, all changed at the given time.
func home(t *testing.T, at time.Time, paths ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, p := range paths {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func run(t *testing.T, opts Options) Report {
	t.Helper()
	f, err := redact.New(redact.WithCategories(sanitize.DefaultCategories...))
	if err != nil {
		t.Fatal(err)
	}
	opts.Filter = f
	rep, err := Run(opts)
	if err != nil || len(rep.Failed) > 0 {
		t.Fatal(err, rep.Failed)
	}
	return rep
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReportThenApply(t *testing.T) {
	now := time.Now()
	at := now.Add(-time.Hour).Truncate(time.Second)
	main := ".claude/projects/-work/s1.jsonl"
	records := []string{main, ".claude/projects/-work/s1/subagents/a.jsonl", ".claude/projects/-work/s1/tool-results/b.txt",
		".grok/sessions/%2Fwork/g1/updates.jsonl", ".gemini/antigravity-cli/brain/x1/.system_generated/logs/transcript.jsonl"}
	other := []string{".claude/projects/-work/memory/note.txt", ".claude/settings.json", ".gemini/antigravity-cli/brain/x1/scratch/app.json"}
	dir := home(t, at, append(records, other...)...)

	rep := run(t, Options{Home: dir, Now: now})
	if len(rep.Hits) != len(records) {
		t.Fatalf("hits: %+v", rep.Hits)
	}
	if read(t, filepath.Join(dir, main)) != line {
		t.Fatal("a report must not change files")
	}

	for _, h := range run(t, Options{Home: dir, Now: now, Apply: true}).Hits {
		if !h.Replaced {
			t.Errorf("%s: %s", h.Path, h.Skipped)
		}
	}
	for _, p := range records {
		if got := read(t, filepath.Join(dir, p)); strings.Contains(got, "hunter22") || !strings.Contains(got, "[PASSWORD_1]") {
			t.Errorf("%s: %s", p, got)
		}
	}
	for _, p := range other {
		if read(t, filepath.Join(dir, p)) != line {
			t.Errorf("%s is not a session record and must stay", p)
		}
	}
	info, _ := os.Stat(filepath.Join(dir, main))
	if info.Mode().Perm() != 0o600 || !info.ModTime().Equal(at) {
		t.Errorf("mode %v, time %v", info.Mode(), info.ModTime())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".claude/projects/-work/.sessiond-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
	if rep := run(t, Options{Home: dir, Now: now}); len(rep.Hits) != 0 {
		t.Errorf("second scan: %+v", rep.Hits)
	}
}

func TestShow(t *testing.T) {
	now := time.Now()
	dir := home(t, now.Add(-time.Hour), ".claude/projects/-work/s1.jsonl")
	if h := run(t, Options{Home: dir, Now: now}).Hits[0]; h.Values != nil {
		t.Errorf("values without Show: %v", h.Values)
	}
	h := run(t, Options{Home: dir, Now: now, Show: true}).Hits[0]
	if len(h.Values) != 1 || h.Values[0].Text != "hunter22" || h.Values[0].Placeholder != "[PASSWORD_1]" {
		t.Errorf("values: %+v", h.Values)
	}
}

// While a subagent writes, the main file of its session is in use as well.
func TestApplyLeavesActiveSession(t *testing.T) {
	now := time.Now()
	main, sub := ".claude/projects/-work/s1.jsonl", ".claude/projects/-work/s1/subagents/a.jsonl"
	dir := home(t, now.Add(-time.Hour), main, sub)
	recent := now.Add(-time.Minute)
	if err := os.Chtimes(filepath.Join(dir, sub), recent, recent); err != nil {
		t.Fatal(err)
	}
	for _, h := range run(t, Options{Home: dir, Now: now, Apply: true}).Hits {
		if h.Replaced || h.Skipped != "in use" {
			t.Errorf("%+v", h)
		}
	}
	if read(t, filepath.Join(dir, main)) != line {
		t.Error("the active session was changed")
	}
}

func TestSelection(t *testing.T) {
	now := time.Now()
	dir := home(t, now.AddDate(0, 0, -5), ".claude/projects/-work/s1.jsonl", ".claude/projects/-work/s2.jsonl", ".grok/sessions/w/g1/updates.jsonl")
	for name, c := range map[string]struct {
		opts Options
		want int
	}{
		"all":     {Options{}, 3},
		"recent":  {Options{Since: now.AddDate(0, 0, -1)}, 0},
		"agent":   {Options{Agents: []string{"grok"}}, 1},
		"session": {Options{Session: "s2", Since: now.AddDate(0, 0, -1)}, 1},
	} {
		c.opts.Home, c.opts.Now = dir, now
		if rep := run(t, c.opts); len(rep.Hits) != c.want {
			t.Errorf("%s: %d hits, want %d", name, len(rep.Hits), c.want)
		}
	}
}

func TestShowReplaced(t *testing.T) {
	now := time.Now()
	for _, full := range []bool{false, true} {
		dir := home(t, now.Add(-time.Hour), ".claude/projects/-work/s1.jsonl")
		opts := Options{Home: dir, Now: now, Show: true, Full: full, Apply: true}
		if h := run(t, opts).Hits[0]; !h.Replaced || (len(h.Values) == 1) != full {
			t.Errorf("full %v, just replaced: %+v", full, h)
		}
		hits := run(t, opts).Hits
		if !full && len(hits) != 0 {
			t.Errorf("replaced earlier, without full: %+v", hits)
		}
		if full && (len(hits) != 1 || hits[0].Replaced || len(hits[0].Earlier) != 1 || !slices.Equal(hits[0].Earlier[0].Keys, []string{"password"})) {
			t.Errorf("replaced earlier, with full: %+v", hits)
		}
	}
}
