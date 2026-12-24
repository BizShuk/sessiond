package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/bizshuk/securitysdk/svc/redact"

	sessiondcfg "github.com/bizshuk/sessiond/config"
	"github.com/bizshuk/sessiond/svc/sanitize"
)

func init() {
	Register(Hook{Name: Redact, Run: runRedact, Install: installRedact})
}

// runRedact is the CLI entry. Like every hook it returns nil: a failure must not stop the agent.
func runRedact(_ context.Context, _ []string) error {
	paused, err := sessiondcfg.HookPaused(Redact)
	if err == nil && !paused {
		err = RunRedact(os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "redact: %v\n", err)
	}
	return nil
}

type redactInput struct {
	Event    string          `json:"hook_event_name"`
	Prompt   string          `json:"prompt"`
	Response json.RawMessage `json:"tool_response"`
}

type redactOutput struct {
	Decision string         `json:"decision,omitempty"`
	Reason   string         `json:"reason,omitempty"`
	Specific redactSpecific `json:"hookSpecificOutput"`
}

type redactSpecific struct {
	Event          string          `json:"hookEventName"`
	SuppressPrompt bool            `json:"suppressOriginalPrompt,omitempty"`
	Context        string          `json:"additionalContext,omitempty"`
	ToolOutput     json.RawMessage `json:"updatedToolOutput,omitempty"`
}

// toolNote keeps the agent from writing a placeholder over the value it stands for.
const toolNote = "Secrets in this tool output were replaced by placeholders such as [API_KEY_1]. " +
	"The real values are unchanged on disk. Never write a placeholder into a file or command in place of the value; " +
	"edit around it, or refer to the variable by name."

// RunRedact handles one Claude Code hook event, and prints nothing when there is no secret.
//
//	PostToolUse       the tool output is replaced before the model sees it
//	UserPromptSubmit  the prompt is blocked, since a hook cannot change it; the reason has the
//	                  redacted prompt, ready to be sent instead
func RunRedact(stdin io.Reader, stdout io.Writer) error {
	var in redactInput
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return fmt.Errorf("read hook input: %w", err)
	}
	if in.Event != "PostToolUse" && in.Event != "UserPromptSubmit" {
		return nil
	}
	filter, err := redact.New(redact.WithCategories(sanitize.DefaultCategories...))
	if err != nil {
		return err
	}
	out := redactOutput{Specific: redactSpecific{Event: in.Event}}
	if in.Event == "UserPromptSubmit" {
		safe, res := sanitize.Text(filter, []byte(in.Prompt))
		if len(res.Findings) == 0 {
			return nil
		}
		out.Decision = "block"
		out.Reason = "這則訊息含有密碼或憑證, 沒有送出. 遮蔽後的版本如下, 可複製後重送:\n\n" + string(safe)
		out.Specific.SuppressPrompt = true
	} else {
		if len(in.Response) == 0 {
			return nil
		}
		safe, res, err := sanitize.JSON(filter, in.Response)
		if err != nil {
			return err
		}
		if len(res.Findings) == 0 {
			return nil
		}
		out.Specific.ToolOutput, out.Specific.Context = safe, toolNote
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

func installRedact(opts InstallOptions) error {
	return installScript(Redact, opts, func(path string) string {
		return fmt.Sprintf(`  add to "hooks" in the Claude Code settings:
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": %[1]q}]}],
    "PostToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": %[1]q}]}]
`, path)
	})
}
