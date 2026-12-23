package cmd

import (
	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/hook"
)

// HookCmd implements `sessiond hook <name> [param...]`.
//
// Arguments after the name are that hook's parameters; the agent JSON payload
// stays on stdin. session-index's parameter is the host:
//
//	sessiond hook session-index [claude|grok|agy|antigravity]
var HookCmd = &cobra.Command{
	Use:   "hook <name> [param...]",
	Short: "Run a hook (called by the agent, not by users)",
	Long: "Runs one registered hook. Arguments after the name are the hook parameters and the agent JSON stays on stdin. " +
		"session-index takes one optional host (claude, grok, agy, antigravity). " +
		"Omit it to auto-detect: grok when GROK_HOOK_EVENT is set, otherwise claude.",
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return hook.Dispatch(cmd.Context(), args[0], args[1:])
	},
}
