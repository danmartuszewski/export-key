package cmd

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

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
		items := keyitem.FilterByProject(keyitem.ParseAll(titles), project)
		if len(items) == 0 {
			return fmt.Errorf("no keys found for project %q", project)
		}
		return export(b, items, " for project "+project)
	}

	items, stale, err := loadItems(b)
	if err != nil {
		return err
	}

	if len(args) == 1 {
		matches, err := match(items, args[0])
		if stale && (err != nil || len(matches) == 0 || onlyProjectVariant(matches, args[0])) {
			// The key may be newer than the cached listing.
			titles, refreshErr := b.ListItems()
			if refreshErr != nil {
				return refreshErr
			}
			items, stale = keyitem.ParseAll(titles), false
			matches, err = match(items, args[0])
		}
		if err != nil {
			return err
		}

		if len(matches) == 1 {
			if err := export(b, matches, ""); err != nil {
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
				matches, matchErr := match(keyitem.ParseAll(titles), args[0])
				if matchErr != nil || len(matches) != 1 {
					return err
				}
				return export(b, matches, "")
			}
			if stale {
				refreshInBackground()
			}
			return nil
		}
		if len(matches) > 1 {
			items = matches
		}
		// If no matches, fall through to show all items in picker
	}

	return pick(b, items, args, stale)
}

// loadItems returns the items to choose from. If only an outdated listing is
// available it is returned right away, with stale set.
func loadItems(b backend.Backend) (items []keyitem.KeyItem, stale bool, err error) {
	if c, ok := b.(backend.Cached); ok {
		if titles, fresh, ok := c.CachedItems(); ok {
			return keyitem.ParseAll(titles), !fresh, nil
		}
	}
	titles, err := b.ListItems()
	if err != nil {
		return nil, false, err
	}
	return keyitem.ParseAll(titles), false, nil
}

// match returns the items selected by arg: a 1-based number or a text query.
func match(items []keyitem.KeyItem, arg string) ([]keyitem.KeyItem, error) {
	if num, err := strconv.Atoi(arg); err == nil {
		if num < 1 || num > len(items) {
			return nil, fmt.Errorf("number %d out of range (1-%d)", num, len(items))
		}
		return items[num-1 : num], nil
	}

	query := strings.ToLower(arg)
	var matches []keyitem.KeyItem
	for _, item := range items {
		// The title starts with the env var name, so it covers both.
		if strings.Contains(strings.ToLower(item.Title), query) {
			matches = append(matches, item)
		}
	}
	return matches, nil
}

// onlyProjectVariant reports whether arg names the env var of the single match
// but not its full title: FOO matching only FOO-app. A plain FOO, which would be
// the better match, may exist by now.
func onlyProjectVariant(matches []keyitem.KeyItem, arg string) bool {
	return len(matches) == 1 && strings.EqualFold(matches[0].EnvVar, arg) && !strings.EqualFold(matches[0].Title, arg)
}

// pick lets the user choose from items and exports the choice. An outdated
// listing is refreshed while the picker is open.
func pick(b backend.Backend, items []keyitem.KeyItem, args []string, stale bool) error {
	var refresh func() ([]keyitem.KeyItem, error)
	var refreshed atomic.Bool
	if c, ok := b.(backend.Cached); ok && stale {
		refresh = func() ([]keyitem.KeyItem, error) {
			titles, err := c.Refresh()
			if err != nil {
				return nil, err
			}
			refreshed.Store(true)
			all := keyitem.ParseAll(titles)
			if len(args) == 1 {
				if matches, err := match(all, args[0]); err == nil && len(matches) > 0 {
					return matches, nil
				}
			}
			return all, nil
		}
	}

	result, err := tui.RunPicker(items, "v"+Version, refresh)
	if err != nil {
		// Typically there is no terminal, so say why a picker was needed.
		return fmt.Errorf("%s, and the picker can't open: %w", pickReason(items, args), err)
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
func pickReason(items []keyitem.KeyItem, args []string) string {
	if len(args) != 1 {
		return "no single key given"
	}
	matches, _ := match(items, args[0])
	if len(matches) == 0 {
		return fmt.Sprintf("no key matches %q", args[0])
	}
	titles := make([]string, len(matches))
	for i, item := range matches {
		titles[i] = item.Title
	}
	return fmt.Sprintf("%d keys match %q (%s)", len(matches), args[0], strings.Join(titles, ", "))
}

// export fetches the secrets and prints export statements to stdout for eval.
// Feedback goes to stderr so the user sees it but it doesn't get eval'd.
func export(b backend.Backend, items []keyitem.KeyItem, suffix string) error {
	var valid []keyitem.KeyItem
	var titles []string
	for _, item := range items {
		if !shell.ValidName(item.EnvVar) {
			fmt.Fprintf(os.Stderr, "Skipping %q: %q is not a valid environment variable name\n", item.Title, item.EnvVar)
			continue
		}
		valid = append(valid, item)
		titles = append(titles, item.Title)
	}
	if len(valid) == 0 {
		return errors.New("nothing to export")
	}
	items = valid

	secrets, err := b.GetSecrets(titles)
	if err != nil {
		return err
	}

	for i, item := range items {
		fmt.Printf("export %s=%s\n", item.EnvVar, shell.Quote(secrets[i]))
	}

	switch {
	case len(items) > 1 || suffix != "":
		fmt.Fprintf(os.Stderr, "Exported %d keys%s: %s\n",
			len(items), suffix, strings.Join(keyitem.EnvVarNames(items), ", "))
	case items[0].HasProject():
		fmt.Fprintf(os.Stderr, "Exported %s [%s]\n", items[0].EnvVar, items[0].ProjectString())
	default:
		fmt.Fprintf(os.Stderr, "Exported %s\n", items[0].EnvVar)
	}
	return nil
}
