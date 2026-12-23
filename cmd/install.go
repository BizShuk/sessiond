package cmd

import (
	"github.com/spf13/cobra"
)

// InstallCmd is the parent of `sessiond install hook <name>`.
var InstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install a named hook",
	Long:  "Installs one named hook. Run `sessiond install hook <name>`.",
}
