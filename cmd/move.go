package cmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/move"
)

var (
	moveAgent string
	moveApply bool
)

// MoveCmd implements `sessiond move <session-id> <new-path>`.
var MoveCmd = &cobra.Command{
	Use:   "move <session-id> <new-path>",
	Short: "Move an agent session to a different project path",
	Long: "Moves a Claude Code or Grok session into the project directory for <new-path> " +
		"and updates its project/cwd metadata.\n\n" +
		"Dry-run by default; pass --apply to move files and update metadata. " +
		"Sessions used in the last 10 minutes are refused.",
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		plan, err := move.BuildPlan(move.Options{
			Home:    home,
			Agent:   moveAgent,
			Session: args[0],
			NewPath: args[1],
			Now:     time.Now(),
		})
		if err != nil {
			return err
		}
		printMovePlan(cmd, plan, moveApply)
		if !moveApply {
			return nil
		}
		if err := move.Apply(plan); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "moved %s session %s to %s\n", plan.Agent, plan.Session, plan.NewProject)
		return nil
	},
}

func printMovePlan(cmd *cobra.Command, plan *move.Plan, apply bool) {
	out := cmd.OutOrStdout()
	oldProj := plan.OldProject
	if oldProj == "" {
		oldProj = "(unknown)"
	}
	fmt.Fprintf(out, "agent:   %s\n", plan.Agent)
	fmt.Fprintf(out, "session: %s\n", plan.Session)
	fmt.Fprintf(out, "project: %s -> %s\n", oldProj, plan.NewProject)
	for _, m := range plan.Moves {
		fmt.Fprintf(out, "move:    %s -> %s\n", m.From, m.To)
	}
	for _, u := range plan.Updates {
		fmt.Fprintf(out, "update:  %s\n", u)
	}
	if !apply {
		fmt.Fprintln(out, "dry-run only: pass --apply to execute the move")
	}
}

func init() {
	MoveCmd.Flags().StringVar(&moveAgent, "agent", "", "agent owning the session: "+strings.Join(move.Agents(), ", ")+" (default: auto-detect)")
	MoveCmd.Flags().BoolVar(&moveApply, "apply", false, "move the session files and update metadata (default: dry-run)")
}
