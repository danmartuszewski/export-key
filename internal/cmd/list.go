package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/danmartuszewski/export-key/internal/backend"
	"github.com/danmartuszewski/export-key/internal/config"
	"github.com/danmartuszewski/export-key/internal/keyitem"
	"github.com/danmartuszewski/export-key/internal/tui"
	"github.com/spf13/cobra"
)

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List available keys",
	Long:  "List available keys. The list goes to stderr, so use 2>&1 to filter it:\n  export-key list 2>&1 | grep -i openai",
	RunE:  runList,
}

func init() {
	rootCmd.AddCommand(listCmd)
}

func runList(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	b, err := backend.New(cfg)
	if err != nil {
		return err
	}

	titles, err := b.ListItems()
	if err != nil {
		return err
	}

	// Detect colors once. Repeating detection in tmux can spawn a process
	// for every print.
	profile := colorprofile.Detect(os.Stderr, os.Environ())
	return writeList(os.Stderr, profile, keyitem.ParseAll(titles))
}

func writeList(w io.Writer, profile colorprofile.Profile, items []keyitem.KeyItem) error {
	// Calculate column widths
	maxNum := len(strconv.Itoa(len(items)))
	maxEnv := 0
	maxTitle := 0
	for _, item := range items {
		if len(item.EnvVar) > maxEnv {
			maxEnv = len(item.EnvVar)
		}
		if len(item.Title) > maxTitle {
			maxTitle = len(item.Title)
		}
	}

	out := bufio.NewWriter(w)
	styled := &colorprofile.Writer{Forward: out, Profile: profile}

	// Header
	numPad := fmt.Sprintf("%-*s", maxNum+1, "#")
	envPad := fmt.Sprintf("%-*s", maxEnv, "ENV VAR")
	titlePad := fmt.Sprintf("%-*s", maxTitle, "TITLE")
	_, _ = fmt.Fprintf(styled, "  %s  %s  %s  %s\n",
		tui.ListHeaderStyle.Render(numPad),
		tui.ListHeaderStyle.Render(envPad),
		tui.ListHeaderStyle.Render(titlePad),
		tui.ListHeaderStyle.Render("PROJECT"),
	)

	// Separator
	sep := strings.Repeat("─", maxNum+1+maxEnv+maxTitle+20)
	_, _ = fmt.Fprintf(styled, "  %s\n", tui.ListSeparatorStyle.Render(sep))

	// The same five styles are reused for every row.
	number := listColumn(out, profile, tui.ListNumberStyle)
	env := listColumn(out, profile, tui.ListEnvVarStyle)
	title := listColumn(out, profile, tui.ListTitleStyle)
	suffix := listColumn(out, profile, tui.ListTitleSuffixStyle)
	project := listColumn(out, profile, tui.ListProjectTagStyle)
	for i, item := range items {
		_, _ = out.WriteString("  ")
		number(strconv.Itoa(i+1)+")", maxNum+1)
		_, _ = out.WriteString("  ")
		env(item.EnvVar, maxEnv)
		_, _ = out.WriteString("  ")
		if item.HasProject() {
			projects := item.ProjectString()
			title(item.EnvVar, 0)
			suffix("-"+projects, 0)
			_, _ = out.WriteString(strings.Repeat(" ", maxTitle-len(item.Title)+2))
			project(projects, 0)
		} else {
			title(item.Title, maxTitle)
			_, _ = out.WriteString("  ")
		}
		_ = out.WriteByte('\n')
	}

	_ = out.WriteByte('\n')
	return out.Flush()
}

// listColumn renders the formatting around a placeholder once per column,
// including color conversion for the destination terminal.
func listColumn(out *bufio.Writer, profile colorprofile.Profile, style lipgloss.Style) func(string, int) {
	var cell strings.Builder
	styled := &colorprofile.Writer{Forward: &cell, Profile: profile}
	_, _ = styled.WriteString(style.Render("|"))
	prefix, suffix, _ := strings.Cut(cell.String(), "|")
	styled.Forward = out

	return func(text string, width int) {
		// Let Lip Gloss handle Unicode, tabs, line breaks and escape codes.
		for i := 0; i < len(text); i++ {
			if text[i] < ' ' || text[i] > '~' {
				_, _ = styled.WriteString(style.Render(fmt.Sprintf("%-*s", width, text)))
				return
			}
		}
		_, _ = out.WriteString(prefix)
		_, _ = out.WriteString(text)
		if width > len(text) {
			_, _ = out.WriteString(strings.Repeat(" ", width-len(text)))
		}
		_, _ = out.WriteString(suffix)
	}
}
