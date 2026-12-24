package cmd

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/bizshuk/securitysdk/svc/redact"
	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/sanitize"
	"github.com/bizshuk/sessiond/svc/scan"
)

var (
	scanApply  bool
	scanShow   bool
	scanDays   int
	scanAgents []string
	scanOnly   []string
)

// ScanCmd implements `sessiond scan [session-id]`.
var ScanCmd = &cobra.Command{
	Use:   "scan [session-id]",
	Short: "Find secrets in session files and replace them with placeholders",
	Long: "Scans the session files of claude, grok, antigravity and agy for credentials and passwords, " +
		"and lists the files with counts. The values are printed only with --show; " +
		"run that in your own terminal, because an agent that runs it records them in its session.\n\n" +
		"Reports only by default; pass --apply to replace the values in the files. That cannot be undone " +
		"and no backup is kept. Sessions used in the last 10 minutes are left alone.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		for _, a := range scanAgents {
			if !slices.Contains(scan.Agents(), a) {
				return fmt.Errorf("unknown agent %q (want %s)", a, strings.Join(scan.Agents(), ", "))
			}
		}
		if scanDays < 0 {
			return fmt.Errorf("--days must be 0 (all) or more")
		}
		categories := sanitize.DefaultCategories
		if len(scanOnly) > 0 {
			categories = nil
			for _, c := range scanOnly {
				categories = append(categories, redact.Category(c))
			}
		}
		filter, err := redact.New(redact.WithCategories(categories...))
		if err != nil {
			return err
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		opts := scan.Options{Home: home, Agents: scanAgents, Filter: filter, Apply: scanApply, Show: scanShow, Now: time.Now()}
		if len(args) == 1 {
			opts.Session = args[0]
		}
		if scanDays > 0 {
			opts.Since = opts.Now.AddDate(0, 0, -scanDays)
		}
		rep, err := scan.Run(opts)
		if err != nil {
			return err
		}
		return printReport(cmd, rep)
	},
}

func printReport(cmd *cobra.Command, rep scan.Report) error {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	replaced := 0
	for _, h := range rep.Hits {
		state := "found"
		if h.Replaced {
			state = "replaced"
			replaced++
		} else if h.Skipped != "" {
			state = "skipped: " + h.Skipped
		}
		var counts []string
		for _, k := range slices.Sorted(maps.Keys(h.Counts)) {
			counts = append(counts, fmt.Sprintf("%s=%d", k, h.Counts[k]))
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", state, h.Agent, strings.Join(counts, " "), h.Path)
		for _, v := range h.Values {
			fmt.Fprintf(w, "    %s %q\n", v.Placeholder, v.Text)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%d files, %d MB scanned: %d with secrets, %d replaced\n", rep.Files, rep.Bytes/1e6, len(rep.Hits), replaced)
	if !scanApply && len(rep.Hits) > 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "report only: pass --apply to replace them, which cannot be undone")
	}
	for _, err := range rep.Failed {
		fmt.Fprintln(cmd.ErrOrStderr(), "sessiond:", err)
	}
	if len(rep.Failed) > 0 {
		return fmt.Errorf("%d files could not be processed", len(rep.Failed))
	}
	return nil
}

func init() {
	ScanCmd.Flags().BoolVar(&scanApply, "apply", false, "replace the values in the files (default: report only)")
	ScanCmd.Flags().BoolVar(&scanShow, "show", false, "print the found values in plain text")
	ScanCmd.Flags().IntVar(&scanDays, "days", 1, "files changed in the last N days, 0 = all; ignored with a session ID")
	ScanCmd.Flags().StringSliceVar(&scanAgents, "agent", nil, "agents to scan: claude, grok, antigravity, agy (default all)")
	ScanCmd.Flags().StringSliceVar(&scanOnly, "only", nil, "categories: credential, password, pii (default credential,password)")
}
