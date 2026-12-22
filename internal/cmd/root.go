package cmd

import (
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:           "export-key",
	Short:         "Export API keys from 1Password or dotenv as environment variables",
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	// Send help and usage output to stderr so it doesn't get eval'd
	// by the shell wrapper function.
	rootCmd.SetOut(os.Stderr)
	rootCmd.SetErr(os.Stderr)
}

func Execute() error {
	// The completion scripts read candidates from stdout.
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], "__complete") {
		rootCmd.SetOut(os.Stdout)
	}
	return rootCmd.Execute()
}
