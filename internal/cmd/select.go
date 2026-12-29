package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/danmartuszewski/export-key/internal/backend"
	"github.com/danmartuszewski/export-key/internal/config"
	"github.com/danmartuszewski/export-key/internal/keyitem"
	"github.com/danmartuszewski/export-key/internal/shell"
	"github.com/danmartuszewski/export-key/internal/tui"
	"github.com/spf13/cobra"
)

var projectFlag string

var selectCmd = &cobra.Command{
	Use:   "select [query|number|.project]",
	Short: "Select and export an API key",
	Long:  "Select a key interactively or by query/number. Use .project to export all keys for a project.\nOutput is eval'd by the shell wrapper.",
	Args:  cobra.MaximumNArgs(1),
	RunE:  runSelect,
}

func init() {
	selectCmd.Flags().StringVarP(&projectFlag, "project", "p", "", "Export all keys for a project")
	rootCmd.AddCommand(selectCmd)
}

func runSelect(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	b, err := backend.New(cfg)
	if err != nil {
		return err
	}

	// Project mode: export all keys for a project. ek .myapp is a shortcut,
	// and a lone dot means the keys without a project.
	project, projectMode := projectFlag, projectFlag != ""
	if !projectMode && len(args) == 1 {
		project, projectMode = strings.CutPrefix(args[0], ".")
	}
	if projectMode {
		// Needs an up-to-date listing: a key missing from an outdated one
		// would be skipped without anyone noticing.
		titles, err := b.ListItems()
		if err != nil {
			return err
		}
		items := keyitem.ParseProject(titles, project)
		if len(items) == 0 {
			return fmt.Errorf("no keys found for project %q", project)
		}
		return export(b, items, " for project "+project)
	}

	titles, stale, err := loadTitles(b)
	if err != nil {
		return err
	}

	if len(args) == 1 {
		matches, err := match(titles, args[0])
		if stale && (err != nil || len(matches) == 0 || onlyProjectVariant(matches, args[0])) {
			// The key may be newer than the cached listing.
			titles, err = b.ListItems()
			if err != nil {
				return err
			}
			stale = false
			matches, err = match(titles, args[0])
		}
		if err != nil {
			return err
		}

		if len(matches) == 1 {
			if err := export(b, keyitem.ParseAll(matches), ""); err != nil {
				_, numErr := strconv.Atoi(args[0])
				if !stale || numErr == nil || !errors.Is(err, backend.ErrNotFound) {
					// A number may mean another key in a new listing.
					return err
				}
				// The key was renamed or deleted since the listing was cached.
				titles, refreshErr := b.ListItems()
				if refreshErr != nil {
					return refreshErr
				}
				matches, matchErr := match(titles, args[0])
				if matchErr != nil || len(matches) != 1 {
					return err
				}
				return export(b, keyitem.ParseAll(matches), "")
			}
			if stale {
				refreshInBackground()
			}
			return nil
		}
		if len(matches) > 1 {
			titles = matches
		}
		// If no matches, fall through to show all items in picker
	}

	return pick(b, titles, args, stale)
}

// loadTitles accepts an outdated listing. Defer parsing project tags until
// we know which titles will be exported or displayed.
func loadTitles(b backend.Backend) (titles []string, stale bool, err error) {
	if c, ok := b.(backend.Cached); ok {
		if titles, fresh, ok := c.CachedItems(); ok {
			return titles, !fresh, nil
		}
		titles, err = c.Refresh()
		return titles, false, err
	}
	titles, err = b.ListItems()
	return titles, false, err
}

// match returns the titles selected by arg: a 1-based number or a text query.
func match(titles []string, arg string) ([]string, error) {
	if num, err := strconv.Atoi(arg); err == nil {
		if num < 1 || num > len(titles) {
			return nil, fmt.Errorf("number %d out of range (1-%d)", num, len(titles))
		}
		return titles[num-1 : num], nil
	}

	query := []byte(strings.ToLower(arg))
	var matches []string
	scratch := make([]byte, 0, 64)
	for _, title := range titles {
		// The title starts with the env var name, so it covers both.
		scratch = lowerTitle(scratch[:0], title)
		if bytes.Contains(scratch, query) {
			matches = append(matches, title)
		}
	}
	return matches, nil
}

// Reuse a buffer across ASCII titles instead of allocating a lowercase
// copy for each key. Use the standard Unicode mapping for other titles.
func lowerTitle(dst []byte, title string) []byte {
	for i := 0; i < len(title); i++ {
		c := title[i]
		if c >= utf8.RuneSelf {
			return append(dst, strings.ToLower(title[i:])...)
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst = append(dst, c)
	}
	return dst
}

// onlyProjectVariant reports whether arg names the env var of the single match
// but not its full title: FOO matching only FOO-app. A plain FOO, which would be
// the better match, may exist by now.
func onlyProjectVariant(matches []string, arg string) bool {
	if len(matches) != 1 || strings.EqualFold(matches[0], arg) {
		return false
	}
	return strings.EqualFold(keyitem.Parse(matches[0]).EnvVar, arg)
}

// pick lets the user choose from items and exports the choice. An outdated
// listing is refreshed while the picker is open.
func pick(b backend.Backend, titles []string, args []string, stale bool) error {
	var refresh func() ([]keyitem.KeyItem, error)
	var refreshed atomic.Bool
	if c, ok := b.(backend.Cached); ok && stale {
		refresh = func() ([]keyitem.KeyItem, error) {
			titles, err := c.Refresh()
			if err != nil {
				return nil, err
			}
			refreshed.Store(true)
			if len(args) == 1 {
				if matches, err := match(titles, args[0]); err == nil && len(matches) > 0 {
					titles = matches
				}
			}
			return keyitem.ParseAll(titles), nil
		}
	}

	result, err := tui.RunPicker(keyitem.ParseAll(titles), "v"+Version, refresh)
	if err != nil {
		// Typically there is no terminal, so say why a picker was needed.
		return fmt.Errorf("%s, and the picker can't open: %w", pickReason(titles, args), err)
	}
	if result.Canceled {
		// An error, so that "ek KEY && command" doesn't run without the key.
		return errors.New("canceled, nothing exported")
	}

	chosen := result.Items
	if len(chosen) == 0 {
		chosen = []keyitem.KeyItem{result.Item}
	}
	err = export(b, chosen, "")
	if stale && !refreshed.Load() && (err == nil || errors.Is(err, backend.ErrNotFound)) {
		refreshInBackground()
	}
	return err
}

// pickReason says why the arguments don't identify a single key.
func pickReason(titles []string, args []string) string {
	if len(args) != 1 {
		return "no single key given"
	}
	matches, _ := match(titles, args[0])
	if len(matches) == 0 {
		return fmt.Sprintf("no key matches %q", args[0])
	}
	return fmt.Sprintf("%d keys match %q (%s)", len(matches), args[0], strings.Join(matches, ", "))
}

// export fetches the secrets and prints export statements to stdout for eval.
// Feedback goes to stderr so the user sees it but it doesn't get eval'd.
func export(b backend.Backend, items []keyitem.KeyItem, suffix string) error {
	titles := make([]string, 0, len(items))
	names := make([]string, 0, len(items))
	var first keyitem.KeyItem
	for _, item := range items {
		if !shell.ValidName(item.EnvVar) {
			fmt.Fprintf(os.Stderr, "Skipping %q: %q is not a valid environment variable name\n", item.Title, item.EnvVar)
			continue
		}
		if len(titles) == 0 {
			first = item
		}
		titles = append(titles, item.Title)
		names = append(names, item.EnvVar)
	}
	if len(titles) == 0 {
		return errors.New("nothing to export")
	}

	secrets, err := b.GetSecrets(titles)
	if err != nil {
		return err
	}
	if err := writeExports(names, secrets); err != nil {
		return err
	}

	switch {
	case len(names) > 1 || suffix != "":
		fmt.Fprintf(os.Stderr, "Exported %d keys%s: %s\n", len(names), suffix, strings.Join(names, ", "))
	case first.HasProject():
		fmt.Fprintf(os.Stderr, "Exported %s [%s]\n", first.EnvVar, first.ProjectString())
	default:
		fmt.Fprintf(os.Stderr, "Exported %s\n", first.EnvVar)
	}
	return nil
}

// Buffer batches so the shell pipe doesn't need a write per key. A single
// export already fits in one write and doesn't need a buffer.
func writeExports(names, secrets []string) error {
	if len(names) == 1 {
		_, err := fmt.Fprintf(os.Stdout, "export %s=%s\n", names[0], shell.Quote(secrets[0]))
		return err
	}
	out := bufio.NewWriter(os.Stdout)
	for i, name := range names {
		_, _ = out.WriteString("export ")
		_, _ = out.WriteString(name)
		_ = out.WriteByte('=')
		_, _ = out.WriteString(shell.Quote(secrets[i]))
		_ = out.WriteByte('\n')
	}
	return out.Flush()
}
