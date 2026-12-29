// Package cmd wires sessiond's cobra commands. It follows the conventional
// Go "cmd/" layout so that each subcommand lives in its own file and the test
// binary can introspect the tree without touching os.Exit.
package cmd

import (
	gosdkcmd "github.com/bizshuk/gosdk/v2/cmd"
	"github.com/spf13/cobra"
)

// NewRootCmd builds the sessiond CLI. main.go calls Execute on it.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "sessiond",
		Short:         "Agent lifecycle hooks",
		Long:          "Runs named agent hooks, and scans session files for secrets. session-index records one line per session under ~/.config/sessiond/data/; redact takes secrets out of prompts and tool output.",
		SilenceUsage:  true, // do not dump usage on run-time errors
		SilenceErrors: true, // root prints errors itself with a clean format
		Version:       "0.2.0",
	}
	root.SetVersionTemplate("sessiond {{.Version}}\n")

	root.AddCommand(gosdkcmd.ConfigCmd)
	root.AddCommand(HookCmd)
	root.AddCommand(InstallCmd)
	root.AddCommand(MoveCmd)
	root.AddCommand(PauseCmd)
	root.AddCommand(ResumeCmd)
	root.AddCommand(ScanCmd)
	root.AddCommand(SummarizeCmd)

	return root
}
