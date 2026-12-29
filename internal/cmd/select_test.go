package cmd

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/danmartuszewski/export-key/internal/backend"
	"github.com/danmartuszewski/export-key/internal/keyitem"
	"github.com/danmartuszewski/export-key/internal/tui"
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
	// A large project can fill a pipe before runSelect returns.
	w, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	runErr := runSelect(selectCmd, args)
	os.Stdout = stdout
	_ = w.Close()
	out, err := os.ReadFile(w.Name())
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
	items, stale, err := loadTitles(b)
	if err != nil || !stale {
		t.Fatalf("stale=%v err=%v, want a stale listing", stale, err)
	}
	matches, err := match(items, "foo")
	if err != nil || !onlyProjectVariant(matches, "foo") {
		t.Errorf("FOO matching only %v should need a new listing", matches)
	}
}

func TestPickReason(t *testing.T) {
	items := []string{"FOO-a", "FOO-b", "BAR"}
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

func TestMatchTitles(t *testing.T) {
	long := strings.Repeat("X", 200) + "-Web,API"
	titles := []string{"FOO", "FOO-app", "KEY-ŻÓŁĆ", long, "BAR-web"}
	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"1", []string{"FOO"}},
		{"5", []string{"BAR-web"}},
		{"FOo", []string{"FOO", "FOO-app"}},
		{"WeB", []string{long, "BAR-web"}},
		{"y-żóŁ", []string{"KEY-ŻÓŁĆ"}},
		{"missing", nil},
		{"", titles},
	} {
		got, err := match(titles, tt.query)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("match(%q) = %q, %v, want %q", tt.query, got, err, tt.want)
		}
	}
	for _, query := range []string{"0", "-1", "6"} {
		if _, err := match(titles, query); err == nil {
			t.Errorf("match(%q) should report an invalid number", query)
		}
	}
}

func TestProjectExportSkipsInvalidNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "keys")
	value := strings.Repeat("x", 35_000)
	write(t, path, "9BAD-app=skip\nONE-app="+value+"\nTWO-invalid=other\nNOT VALID-app=skip\nTHREE-app,web=last"+value+"\n", 0600)
	t.Setenv("HOME", dir)
	t.Setenv("EK_BACKEND", "dotenv")
	t.Setenv("EK_DOTENV_PATHS", path)
	got, err := selectOutput(t, ".app")
	if want := "export ONE='" + value + "'\nexport THREE='last" + value + "'\n"; err != nil || got != want {
		t.Fatalf("unexpected project output (%d bytes), error %v", len(got), err)
	}
}

func TestProjectFetchErrorWritesNothing(t *testing.T) {
	staleVault(t, "ONE-app first\n", "ONE-app first\nTWO-app second\n")
	if err := refreshCmd.RunE(refreshCmd, nil); err != nil {
		t.Fatal(err)
	}
	// The second item disappears between listing and fetching.
	write(t, filepath.Join(os.Getenv("EK_TEST_DIR"), "vault"), "ONE-app first\n", 0600)
	if got, err := selectOutput(t, ".app"); err == nil || got != "" {
		t.Fatalf("got output %q, error %v, want only an error", got, err)
	}
}

func TestListTable(t *testing.T) {
	items := keyitem.ParseAll([]string{"KEY-app", "DEMO", "ABC-web, api"})
	var out strings.Builder
	if err := writeList(&out, colorprofile.NoTTY, items); err != nil {
		t.Fatal(err)
	}
	want := "  #   ENV VAR  TITLE         PROJECT\n" +
		"  " + strings.Repeat("─", 38) + "\n" +
		"  1)  KEY   KEY-app        app \n" +
		"  2)  DEMO  DEMO          \n" +
		"  3)  ABC   ABC-web,api   web,api \n\n"
	if got := out.String(); got != want {
		t.Errorf("table = %q, want %q", got, want)
	}
}

func TestListReportsWriteFailure(t *testing.T) {
	reader, writer := io.Pipe()
	_ = reader.Close()
	defer func() { _ = writer.Close() }()
	if err := writeList(writer, colorprofile.NoTTY, nil); err != io.ErrClosedPipe {
		t.Errorf("writeList returned %v, want %v", err, io.ErrClosedPipe)
	}
}

func TestListColumnMatchesLipGloss(t *testing.T) {
	profiles := []colorprofile.Profile{
		colorprofile.NoTTY, colorprofile.ASCII, colorprofile.ANSI, colorprofile.ANSI256, colorprofile.TrueColor,
	}
	styles := []lipgloss.Style{
		tui.ListNumberStyle, tui.ListEnvVarStyle, tui.ListTitleStyle, tui.ListTitleSuffixStyle, tui.ListProjectTagStyle,
	}
	for _, profile := range profiles {
		for _, style := range styles {
			var got, want strings.Builder
			out := bufio.NewWriter(&got)
			column := listColumn(out, profile, style)
			reference := &colorprofile.Writer{Forward: &want, Profile: profile}
			for _, text := range []string{"", "1)", "API_KEY", "-web,api", "a|b", "café", "A\tB", "A\nB", "\x1b[31mred\x1b[m"} {
				for _, width := range []int{0, 8} {
					column(text, width)
					_, _ = reference.WriteString(style.Render(fmt.Sprintf("%-*s", width, text)))
				}
			}
			if err := out.Flush(); err != nil {
				t.Fatal(err)
			}
			if got.String() != want.String() {
				t.Errorf("%s column = %q, want %q", profile, got.String(), want.String())
			}
		}
	}
}

// Exercise the full command, including the cost of loading a fresh backend
// and writing the result. Use synthetic data and no personal configuration.
func benchmarkCLI(b *testing.B, count int) {
	b.Helper()
	dir := b.TempDir()
	path := filepath.Join(dir, "keys")
	var data strings.Builder
	tags := []string{"", "-proj", "-web,proj", "-api", "-prod"}
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&data, "DEMO_TOKEN_%05d%s=dummy-value-%05d\n", i, tags[i%len(tags)], i)
	}
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		b.Fatal(err)
	}
	b.Setenv("HOME", dir)
	b.Setenv("EK_BACKEND", "dotenv")
	b.Setenv("EK_DOTENV_PATHS", path)
	b.Setenv("CLICOLOR_FORCE", "")
	b.Setenv("TTY_FORCE", "")

	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		b.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = devNull, devNull
	b.Cleanup(func() {
		os.Stdout, os.Stderr = stdout, stderr
		_ = devNull.Close()
	})
	b.ReportAllocs()
}

func BenchmarkList(b *testing.B) {
	benchmarkCLI(b, 1000)
	for b.Loop() {
		if err := runList(listCmd, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSelect(b *testing.B) {
	for _, query := range []string{"1", "token_00003", ".proj"} {
		b.Run(query, func(b *testing.B) {
			benchmarkCLI(b, 1000)
			for b.Loop() {
				if err := runSelect(selectCmd, []string{query}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
