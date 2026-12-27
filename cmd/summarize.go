package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/summarize"
)

// SummarizeCmd implements `sessiond summarize <path>`.
var SummarizeCmd = &cobra.Command{
	Use:   "summarize <path>",
	Short: "Render a single session file or folder as a Markdown summary",
	Long: "Parses a single local session file or session folder (claude, grok, antigravity, codex) " +
		"and writes its Markdown summary to stdout.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		rec, err := summarize.ReadSession(args[0], home)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), summarize.RenderMarkdown(rec))
		return err
	},
}
