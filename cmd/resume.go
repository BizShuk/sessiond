package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// ResumeCmd implements `sessiond resume <hook>`.
var ResumeCmd = &cobra.Command{
	Use:   "resume <hook>",
	Short: "Resume one hook",
	Long:  "Sets sessiond.hooks.<hook>.paused to false in ~/.config/superset/settings.json. Events ignored while the hook was paused are not replayed.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path, err := setHookPaused(args[0], false)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s resumed: %s\n", args[0], path)
		return nil
	},
}
