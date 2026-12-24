// Package scan looks for secrets in the session files of AI agents and replaces them in place.
package scan

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/bizshuk/securitysdk/svc/redact"

	"github.com/bizshuk/sessiond/svc/sanitize"
)

// quiet is how long a session must have been left alone before its files are replaced: a running
// agent appends to them.
const quiet = 10 * time.Minute

// workers bounds the files in memory at a time.
const workers = 4

// Options says what to scan.
type Options struct {
	Home    string
	Agents  []string  // empty = all
	Session string    // one session ID; Since does not apply then
	Since   time.Time // files changed after this
	Filter  *redact.Filter
	Apply   bool // replace; otherwise only report
	Show    bool // keep the values that are still in the files in the hits
	Full    bool // with Show: also those replaced now or by an earlier scan
	Now     time.Time
}

// Hit is one file with secrets, or with Options.Full one that had them. It holds the values only when Options.Show is set.
type Hit struct {
	Agent, Session, Path string
	Counts               map[string]int // by "<category>.<kind>"
	Values               []sanitize.Value
	Earlier              []sanitize.Value // replaced before this scan; only the placeholders are left
	Replaced             bool
	Skipped              string // why Apply left the file alone
}

// Report is the outcome of a scan.
type Report struct {
	Files  int
	Bytes  int64
	Hits   []Hit
	Failed []error // files that could not be read, parsed or written
}

// Run scans, and replaces when opts.Apply is set. No backup is kept: it would keep the secrets.
func Run(opts Options) (Report, error) {
	files, err := find(opts.Home, opts)
	if err != nil {
		return Report{}, fmt.Errorf("scan: %w", err)
	}
	// A session is active as a whole: its subagents write while the main file waits.
	last := map[string]time.Time{}
	for _, f := range files {
		if k := f.agent + "/" + f.session; f.mod.After(last[k]) {
			last[k] = f.mod
		}
	}
	rep := Report{Files: len(files)}
	var mu sync.Mutex
	var wg sync.WaitGroup
	queue := make(chan file)
	for range workers {
		wg.Go(func() {
			for f := range queue {
				active := opts.Now.Sub(last[f.agent+"/"+f.session]) < quiet
				hit, err := process(f, opts, active)
				mu.Lock()
				if err != nil {
					rep.Failed = append(rep.Failed, fmt.Errorf("%s: %w", f.path, err))
				}
				if hit != nil {
					rep.Hits = append(rep.Hits, *hit)
				}
				mu.Unlock()
			}
		})
	}
	for _, f := range files {
		rep.Bytes += f.size
		queue <- f
	}
	close(queue)
	wg.Wait()
	slices.SortFunc(rep.Hits, func(a, b Hit) int { return cmp.Compare(a.Path, b.Path) })
	return rep, nil
}

// process scans one file; the hit is nil when it holds no secret.
func process(f file, opts Options, active bool) (*Hit, error) {
	src, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	var out []byte
	var res sanitize.Result
	switch filepath.Ext(f.path) {
	case ".jsonl":
		out, res, err = sanitize.JSONL(opts.Filter, src)
	case ".json":
		out, res, err = sanitize.JSON(opts.Filter, src)
	default:
		out, res = sanitize.Text(opts.Filter, src)
	}
	if err != nil {
		return nil, err
	}
	hit := &Hit{Agent: f.agent, Session: f.session, Path: f.path, Counts: res.Counts()}
	if opts.Show {
		hit.Values = res.Values()
		if opts.Full {
			hit.Earlier = res.Earlier()
		}
	}
	if len(res.Findings) == 0 && len(hit.Earlier) == 0 {
		return nil, nil
	}
	if !opts.Apply || len(res.Findings) == 0 {
		return hit, nil
	}
	if active {
		hit.Skipped = "in use"
		return hit, nil
	}
	if err := write(f, out); err != nil {
		hit.Skipped = "not written"
		return hit, err
	}
	hit.Replaced = true
	if !opts.Full {
		hit.Values = nil
	}
	return hit, nil
}

// write replaces f in one step. It keeps the mode, and the time agents sort and expire sessions by.
func write(f file, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(f.path), ".sessiond-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), f.mode)
	}
	if err == nil {
		err = os.Chtimes(tmp.Name(), f.mod, f.mod)
	}
	if err != nil {
		return err
	}
	now, err := os.Stat(f.path)
	if err != nil {
		return err
	}
	if now.Size() != f.size || !now.ModTime().Equal(f.mod) {
		return fmt.Errorf("changed during the scan, run it again")
	}
	return os.Rename(tmp.Name(), f.path)
}
