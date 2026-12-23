// Command sessiond runs named agent lifecycle hooks. See ./cmd.
package main

import (
	"fmt"
	"os"

	"github.com/bizshuk/sessiond/cmd"
	sessiondcfg "github.com/bizshuk/sessiond/config"
)

func main() {
	sessiondcfg.Load()

	if err := cmd.NewRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "sessiond:", err)
		os.Exit(1)
	}
}
