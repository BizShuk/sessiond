package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	gosdkcfg "github.com/bizshuk/gosdk/v2/config"
	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/hook"
)

var (
	installApply       bool
	installHookCommand string
)

// InstallHookCmd implements `sessiond install hook <name>`.
var InstallHookCmd = &cobra.Command{
	Use:   "hook <name>",
	Short: "Install one named hook",
	Long: "Installs one named hook. Each hook supplies its own default artifact; " +
		"--command replaces that default with one shell line.\n\n" +
		"session-index writes <config>/hooks/session-index.sh. The script runs " +
		"`sessiond hook session-index` and forwards extra arguments with \"$@\". " +
		"That argument is the host:\n\n" +
		"  <script>       auto-detects grok or claude\n" +
		"  <script> agy   records the line as agy\n\n" +
		"redact writes <config>/hooks/redact.sh, and prints the settings that wire it into Claude Code.\n\n" +
		"Dry-run by default; pass --apply to write the script.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		configDir := gosdkcfg.GetAppConfigDir()
		if configDir == "" {
			return fmt.Errorf("app config dir is empty")
		}
		bin, err := os.Executable()
		if err != nil {
			return err
		}
		if resolved, err := filepath.EvalSymlinks(bin); err == nil {
			bin = resolved
		}
		return hook.Install(args[0], hook.InstallOptions{
			Apply:   installApply,
			Command: installHookCommand,
			Dir:     filepath.Join(configDir, "hooks"),
			Binary:  bin,
			Stdout:  cmd.OutOrStdout(),
			Stderr:  cmd.ErrOrStderr(),
		})
	},
}

func init() {
	InstallCmd.AddCommand(InstallHookCmd)
	InstallHookCmd.Flags().BoolVar(&installApply, "apply", false, "write the hook script (default: dry-run)")
	InstallHookCmd.Flags().StringVar(&installHookCommand, "command", "", "shell command line written into the script instead of the default")
}
