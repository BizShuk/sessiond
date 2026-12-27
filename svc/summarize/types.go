// Package summarize reads a single local agent CLI session file and renders
// it as a Markdown summary document (ported from superset/src/sessions).
package summarize

const (
	AgentClaude      = "claude"
	AgentCodex       = "codex"
	AgentGrok        = "grok"
	AgentAntigravity = "antigravity"
)

// Resume describes how to reopen a session in a terminal.
type Resume struct {
	Kind    string
	Command string
	Cwd     string
}

// Meta holds unified metadata shared by every supported agent session.
type Meta struct {
	Agent         string
	SessionID     string
	WorkspacePath string
	Title         string
	Resume        *Resume
	CreatedAt     string
}

// ToolCall is an optional per-turn tool invocation rendered under a round.
type ToolCall struct {
	Name       string
	Input      string
	Result     string
	Status     string
	DurationMs *int64
}

// Turn is one user prompt / assistant response round.
type Turn struct {
	Index   int
	Event   string
	User    string
	Summary string
	Source  string
	Status  string
	At      string
	Tools   []ToolCall
}

// Record is a fully parsed single session.
type Record struct {
	Meta           Meta
	Turns          []Turn
	FilePath       string
	SizeBytes      int64
	LastActiveMs   int64
	MalformedLines int
}
