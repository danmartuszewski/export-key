package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danmartuszewski/export-key/internal/backend"
	"github.com/danmartuszewski/export-key/internal/keyitem"
)

// fakeOp serves a vault that maps titles to values from $EK_TEST_DIR/vault,
// with one "title value" pair per line. IDs are made up from the titles.
const fakeOp = `#!/bin/sh
case "$2" in
list)
  sep='['
  while read -r title value; do
    printf '%s{"id":"id-%s","title":"%s"}' "$sep" "$value" "$title"; sep=,
  done < "$EK_TEST_DIR/vault"
  echo ']' ;;
get)
  while read -r title value; do
    [ "$3" = "$title" ] || [ "$3" = "id-$value" ] || continue
    echo "{\"value\":\"$value\"}"; exit 0
  done < "$EK_TEST_DIR/vault"
  echo "\"$3\" isn't an item in the vault" >&2; exit 1 ;;
esac
`

func write(t *testing.T, path, data string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}

// staleVault caches the listing of the vault before, marks it as outdated and
// changes the vault to after. It returns a counter of background refreshes.
func staleVault(t *testing.T, before, after string) *int {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "op"), fakeOp, 0755)
	write(t, filepath.Join(dir, "vault"), before, 0600)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("EK_TEST_DIR", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("OP_ACCOUNT", "")
	t.Setenv("EK_BACKEND", "1password")
	t.Setenv("EK_VAULT", "")
	t.Setenv("EK_FIELD", "")

	refreshes := new(int)
	original := refreshInBackground
	refreshInBackground = func() { *refreshes++ }
	t.Cleanup(func() { refreshInBackground = original })

	if err := refreshCmd.RunE(refreshCmd, nil); err != nil {
		t.Fatal(err)
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	caches, _ := filepath.Glob(filepath.Join(cacheDir, "export-key", "items-*.json"))
	if len(caches) != 1 {
		t.Fatalf("found caches %v, want one", caches)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(caches[0], old, old); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "vault"), after, 0600)
	return refreshes
}

// selectOutput runs the select command and returns what it printed to stdout.
func selectOutput(t *testing.T, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	runErr := runSelect(selectCmd, args)
	os.Stdout = stdout
	_ = w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), runErr
}

func TestSelectWithStaleListing(t *testing.T) {
	for _, tt := range []struct {
		name, before, after, query, want string
		refreshes                        int
	}{
		{"unchanged", "FOO v1\n", "FOO v1\n", "foo", "export FOO='v1'\n", 1},
		{"title taken over by a new item", "FOO v1\n", "FOO-old v1\nFOO v2\n", "FOO", "export FOO='v2'\n", 1},
		{"renamed", "FOO-a v1\n", "FOO-b v2\n", "FOO", "export FOO='v2'\n", 0},
		{"added", "BAR v1\n", "BAR v1\nFOO v2\n", "FOO", "export FOO='v2'\n", 0},
		{"full title given", "FOO-app v1\n", "FOO-app v1\nFOO v2\n", "FOO-app", "export FOO='v1'\n", 1},
		{"project variant is still the only match", "FOO-app v1\n", "FOO-app v1\n", "FOO", "export FOO='v1'\n", 0},
		{"project", "FOO-app v1\n", "FOO-app v1\nBAR-app v2\n", ".app", "export FOO='v1'\nexport BAR='v2'\n", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refreshes := staleVault(t, tt.before, tt.after)
			got, err := selectOutput(t, tt.query)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if *refreshes != tt.refreshes {
				t.Errorf("%d background refreshes, want %d", *refreshes, tt.refreshes)
			}
		})
	}
}

func TestSelectDeletedKeyFails(t *testing.T) {
	for _, query := range []string{"FOO", "1"} {
		staleVault(t, "FOO v1\nBAR v2\n", "BAR v2\n")
		if out, err := selectOutput(t, query); err == nil || out != "" {
			t.Errorf("%s: got output %q and error %v, want only an error", query, out, err)
		}
	}
}

func TestSelectAsksWhenPlainKeyWasAdded(t *testing.T) {
	staleVault(t, "FOO-app v1\n", "FOO-app v1\nFOO v2\n")
	b := backend.NewOnePassword("CLI", "credential")
	items, stale, err := loadItems(b)
	if err != nil || !stale {
		t.Fatalf("stale=%v err=%v, want a stale listing", stale, err)
	}
	matches, err := match(items, "foo")
	if err != nil || !onlyProjectVariant(matches, "foo") {
		t.Errorf("FOO matching only %v should need a new listing", matches)
	}
}

func TestPickReason(t *testing.T) {
	items := keyitem.ParseAll([]string{"FOO-a", "FOO-b", "BAR"})
	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, "no single key given"},
		{[]string{"nope"}, `no key matches "nope"`},
		{[]string{"foo"}, "FOO-a, FOO-b"},
	} {
		if got := pickReason(items, tt.args); !strings.Contains(got, tt.want) {
			t.Errorf("pickReason(%v) = %q, want it to contain %q", tt.args, got, tt.want)
		}
	}
}
