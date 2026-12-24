package cmd

import (
	"fmt"
	"strconv"
	"strings"

	gosdkconfig "github.com/bizshuk/gosdk/v2/cmd/config"
	"github.com/spf13/cobra"

	"github.com/bizshuk/sessiond/svc/hook"
)

// PauseCmd implements `sessiond pause <hook>`.
var PauseCmd = &cobra.Command{
	Use:   "pause <hook>",
	Short: "Pause one hook",
	Long:  "Sets sessiond.hooks.<hook>.paused to true in ~/.config/superset/settings.json. The hook returns without recording. Missed events are not replayed by resume. Project .claude and .codex files are left untouched.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path, err := setHookPaused(args[0], true)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s paused: %s\n", args[0], path)
		return nil
	},
}

// setHookPaused writes one hook's pause flag into settings.json and returns
// the file it landed in. gosdk owns the file; sessiond only names the key.
func setHookPaused(name string, paused bool) (string, error) {
	if !hook.Known(name) {
		return "", fmt.Errorf("unknown hook %q (want %s)", name, strings.Join(hook.Names(), ", "))
	}
	report, err := gosdkconfig.Update(
		[]string{"sessiond.hooks." + name + ".paused=" + strconv.FormatBool(paused)},
		gosdkconfig.WriteOptions{File: gosdkconfig.DEFAULT_CONFIG_FILE},
	)
	if err != nil {
		return "", err
	}
	return report.Path, nil
}
