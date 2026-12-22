package cmd

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/danmartuszewski/export-key/internal/backend"
	"github.com/danmartuszewski/export-key/internal/config"
	"github.com/spf13/cobra"
)

var refreshCmd = &cobra.Command{
	Use:   "refresh",
	Short: "Refresh the cached key list",
	Long:  "Refresh the cached list of key names now. This normally happens automatically.\nSecret values are never cached.",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		b, err := backend.New(cfg)
		if err != nil {
			return err
		}
		c, ok := b.(backend.Cached)
		if !ok {
			return nil // nothing is cached
		}
		_, err = c.Refresh()
		return err
	},
}

func init() {
	rootCmd.AddCommand(refreshCmd)
}

// refreshInBackground updates the cached key list for the next run without
// making this one wait. The child's output is discarded; in particular it must
// not hold on to stdout, or the shell wrapper would wait for it.
//
// Call it only once op has answered a fetch, so it won't ask for authorization. It
// stays in the terminal session, which is what 1Password authorizes.
//
// It is a variable so that tests don't start their own binary.
var refreshInBackground = func() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	_ = exec.Command(exe, "refresh").Start() // best effort
}
