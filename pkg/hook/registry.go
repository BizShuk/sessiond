package hook

import (
	"context"
	"fmt"
	"io"
	"sort"
)

const (
	// Summarize is the JSONL turn ingestor invoked as `sessiond hook claude`
	// or `sessiond hook codex`. It has no script installer; project wiring
	// stays on `sessiond install`.
	Summarize = "summarize"
	// SessionIndex is the daily session index invoked as
	// `sessiond hook session-index [host]`.
	SessionIndex = "session-index"
)

// InstallOptions writes one hook's install artifact. Command replaces the
// hook's default command line; an empty Command keeps the default, which
// forwards extra arguments (`"$@"`) into `sessiond hook <name>`.
type InstallOptions struct {
	Apply   bool
	Command string
	Dir     string
	Binary  string
	Stdout  io.Writer
	Stderr  io.Writer
}

// Hook is one named entry point behind `sessiond hook <name> [param...]`.
// Params after the name are the hook parameters; the agent JSON payload
// stays on stdin. Run and Install may be nil when the command is wired
// elsewhere (summarize).
type Hook struct {
	Name    string
	Run     func(context.Context, []string) error
	Install func(InstallOptions) error
}

var registry = map[string]Hook{}

// Register adds a hook. A duplicate name is a programming error.
func Register(h Hook) {
	if h.Name == "" {
		panic("hook: empty name")
	}
	if _, ok := registry[h.Name]; ok {
		panic("hook: duplicate " + h.Name)
	}
	registry[h.Name] = h
}

// Known reports whether pause/resume may touch this hook.
func Known(name string) bool {
	_, ok := registry[name]
	return ok
}

// Names returns registered hook names in sorted order.
func Names() []string {
	out := make([]string, 0, len(registry))
	for name := range registry {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Dispatch runs a registered hook. The summarize agents are not dispatched
// here; the CLI calls RunContext for claude and codex.
func Dispatch(ctx context.Context, name string, args []string) error {
	h, ok := registry[name]
	if !ok || h.Run == nil {
		return fmt.Errorf("unknown hook %q (want %s)", name, listRunnable())
	}
	return h.Run(ctx, args)
}

// Install runs a hook's installer. Summarize has none.
func Install(name string, opts InstallOptions) error {
	h, ok := registry[name]
	if !ok || h.Install == nil {
		return fmt.Errorf("hook %q has no installer (want %s)", name, listInstallable())
	}
	return h.Install(opts)
}

func listRunnable() string {
	var names []string
	for _, name := range Names() {
		if registry[name].Run != nil {
			names = append(names, name)
		}
	}
	return joinOrNone(names)
}

func listInstallable() string {
	var names []string
	for _, name := range Names() {
		if registry[name].Install != nil {
			names = append(names, name)
		}
	}
	return joinOrNone(names)
}

func joinOrNone(names []string) string {
	if len(names) == 0 {
		return "(none)"
	}
	out := names[0]
	for _, name := range names[1:] {
		out += ", " + name
	}
	return out
}
