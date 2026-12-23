package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/pkg/hook"
)

// HookCmd implements `sessiond hook <name> [param...]`.
//
// claude and codex keep the transcript ingestor and take no parameters.
// Every other name is a registered hook. Arguments after the name are that
// hook's parameters; the agent JSON payload stays on stdin. session-index's
// parameter is the host:
//
//	sessiond hook session-index [claude|grok|agy|antigravity]
var HookCmd = &cobra.Command{
	Use:   "hook <claude|codex|name> [param...]",
	Short: "Run a hook (called by the agent, not by users)",
	Long: "claude and codex ingest a transcript and append turn summaries; they take no parameters. " +
		"Any other name runs that hook. Arguments after the name are the hook parameters and the agent JSON stays on stdin. " +
		"session-index takes one optional host (claude, grok, agy, antigravity). " +
		"Omit it to auto-detect: grok when GROK_HOOK_EVENT is set, otherwise claude.",
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		switch args[0] {
		case "claude", "codex":
			if len(args) != 1 {
				return fmt.Errorf("hook %s takes no parameters", args[0])
			}
			hook.RunContext(cmd.Context(), hook.RunOptions{Agent: args[0]})
			return nil
		default:
			return hook.Dispatch(cmd.Context(), args[0], args[1:])
		}
	},
}
