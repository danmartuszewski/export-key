package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeOp puts an op script with the given body first in PATH and isolates the
// cache. The script logs its arguments to $EK_TEST_DIR/log.
func fakeOp(t testing.TB, body string) (op *OnePassword, dir string) {
	t.Helper()
	dir = t.TempDir()
	script := "#!/bin/sh\necho \"$*\" >> \"$EK_TEST_DIR/log\"\n" + body
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("EK_TEST_DIR", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("OP_ACCOUNT", "")
	return NewOnePassword("CLI", "credential"), dir
}

func BenchmarkOnePasswordCachedItems(b *testing.B) {
	for _, n := range []int{32, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			op, _ := fakeOp(b, "exit 1\n")
			titles := make([]string, n)
			for i := range titles {
				titles[i] = fmt.Sprintf("KEY_%d-project", i)
			}
			op.writeCache(titles)
			b.ReportAllocs()
			for b.Loop() {
				got, _, ok := op.CachedItems()
				if !ok || len(got) != n {
					b.Fatalf("cache returned %d titles", len(got))
				}
			}
		})
	}
}

func BenchmarkParseFields(b *testing.B) {
	data := []byte(`{"id":"credential","value":"dummy-value"}`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parseFields(data); err != nil {
			b.Fatal(err)
		}
	}
}

func calls(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

const listAndEcho = `case "$2" in
list) echo '[{"id":"id1","title":"A"},{"id":"id2","title":"B-x"},{"id":"id3","title":"DUP"},{"id":"id4","title":"DUP"}]' ;;
get) echo "{\"value\":\"secret-$3\"}" ;;
esac
`

func TestOnePasswordListIsCached(t *testing.T) {
	op, dir := fakeOp(t, listAndEcho)
	want := []string{"A", "B-x", "DUP", "DUP"}
	for range 2 {
		got, err := op.ListItems()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if n := len(calls(t, dir)); n != 1 {
		t.Errorf("op called %d times, want 1", n)
	}
}

func TestOnePasswordCacheAge(t *testing.T) {
	op, dir := fakeOp(t, listAndEcho)
	if _, _, ok := op.CachedItems(); ok {
		t.Error("cache reported before the first listing")
	}
	if _, err := op.Refresh(); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		age       time.Duration
		fresh, ok bool
	}{
		{0, true, true},
		{time.Hour, false, true},
		{listMaxAge + time.Hour, false, false},
	} {
		mtime := time.Now().Add(-tt.age)
		if err := os.Chtimes(op.cachePath(), mtime, mtime); err != nil {
			t.Fatal(err)
		}
		if _, fresh, ok := op.CachedItems(); fresh != tt.fresh || ok != tt.ok {
			t.Errorf("age %v: fresh=%v ok=%v, want %v %v", tt.age, fresh, ok, tt.fresh, tt.ok)
		}
	}

	// The last age is unusable, so listing has to ask op again.
	if _, err := op.ListItems(); err != nil {
		t.Fatal(err)
	}
	if n := len(calls(t, dir)); n != 2 {
		t.Errorf("op called %d times, want 2", n)
	}
}

func TestOnePasswordIgnoresInvalidCache(t *testing.T) {
	op, _ := fakeOp(t, listAndEcho)
	if err := os.MkdirAll(filepath.Dir(op.cachePath()), 0700); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{`[{"id":"id1","title":"OLD"}]`, `["partial",`, `["title"] trailing`} {
		if err := os.WriteFile(op.cachePath(), []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, ok := op.CachedItems(); ok {
			t.Errorf("cache %s should be ignored", invalid)
		}
	}
}

func TestOnePasswordCachedEscapedTitles(t *testing.T) {
	op, _ := fakeOp(t, "exit 1\n")
	want := []string{"", `TITLE-"a","b"`, "KEY-a,☕", "A\nB"}
	op.writeCache(want)
	got, fresh, ok := op.CachedItems()
	if !ok || !fresh || !slices.Equal(got, want) {
		t.Fatalf("got %q, fresh=%v, ok=%v", got, fresh, ok)
	}
}

func TestOnePasswordCacheGrowsBeyondInitialCapacity(t *testing.T) {
	op, _ := fakeOp(t, "exit 1\n")
	want := make([]string, 9000)
	title := strings.Repeat("x", 128)
	for i := range want {
		want[i] = title
	}
	op.writeCache(want)
	got, _, ok := op.CachedItems()
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("got %d titles, want %d", len(got), len(want))
	}
}

func TestOnePasswordDeduplicatesWithinEachBatch(t *testing.T) {
	op, dir := fakeOp(t, listAndEcho)
	for range 2 {
		got, err := op.GetSecrets([]string{"A", "B", "A", "B"})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"secret-A", "secret-B", "secret-A", "secret-B"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if n := len(calls(t, dir)); n != 4 {
		t.Errorf("got %d calls, want two per batch", n)
	}
}

func TestOnePasswordGetsByID(t *testing.T) {
	op, dir := fakeOp(t, listAndEcho)
	if _, err := op.ListItems(); err != nil {
		t.Fatal(err)
	}
	got, err := op.GetSecrets([]string{"B-x", "A", "DUP"})
	if err != nil {
		t.Fatal(err)
	}
	// An ambiguous title is left for op to resolve or reject.
	if want := []string{"secret-id2", "secret-id1", "secret-DUP"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	cache, err := os.ReadFile(op.cachePath())
	if err != nil {
		t.Fatal(err)
	}
	if string(cache) != `["A","B-x","DUP","DUP"]` {
		t.Errorf("cache is %s, want only titles", cache)
	}
	if last := calls(t, dir)[1]; !strings.HasSuffix(last, "--vault CLI") {
		t.Errorf("get not scoped to the vault: %s", last)
	}
}

// Another item may have taken over the title since the listing was cached.
func TestOnePasswordCachedListingGetsByTitle(t *testing.T) {
	op, _ := fakeOp(t, listAndEcho)
	if _, err := op.ListItems(); err != nil {
		t.Fatal(err)
	}

	op = NewOnePassword("CLI", "credential")
	if _, err := op.ListItems(); err != nil {
		t.Fatal(err)
	}
	got, err := op.GetSecrets([]string{"A"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "secret-A" {
		t.Errorf("got %q, want the item looked up by title", got[0])
	}
}

func TestOnePasswordOutdatedID(t *testing.T) {
	op, _ := fakeOp(t, `case "$2" in
list) echo '[{"id":"gone","title":"A"}]' ;;
get) [ "$3" = gone ] && { echo '"gone" isn'"'"'t an item in the "CLI" vault' >&2; exit 1; }
  echo '{"value":"new"}' ;;
esac
`)
	if _, err := op.ListItems(); err != nil {
		t.Fatal(err)
	}
	got, err := op.GetSecrets([]string{"A"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "new" {
		t.Errorf("got %q, want the value found by title", got[0])
	}
}

// The first call has to run alone; the others only succeed once all three of
// them are running.
func TestOnePasswordParallelAfterFirst(t *testing.T) {
	op, _ := fakeOp(t, `cd "$EK_TEST_DIR"
if [ "$3" = A ]; then
  sleep 0.2
  ls run-* >/dev/null 2>&1 && { echo "not alone" >&2; exit 1; }
else
  : > "run-$3"
  i=0
  while [ "$(ls run-* | wc -l)" -lt 3 ]; do
    i=$((i+1)); [ $i -gt 100 ] && { echo "not parallel" >&2; exit 1; }
    sleep 0.05
  done
fi
echo "{\"value\":\"$3\"}"
`)
	titles := []string{"A", "B", "C", "D"}
	got, err := op.GetSecrets(titles)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, titles) {
		t.Errorf("got %v, want %v", got, titles)
	}
}

func TestOnePasswordStopsWhenFirstFails(t *testing.T) {
	op, dir := fakeOp(t, "echo 'authorization denied' >&2; exit 1\n")
	_, err := op.GetSecrets([]string{"A", "B", "C"})
	if err == nil || !strings.Contains(err.Error(), "authorization denied") {
		t.Errorf("got error %v, want op's message", err)
	}
	if n := len(calls(t, dir)); n != 1 {
		t.Errorf("op called %d times, want 1", n)
	}
}

func TestParseFields(t *testing.T) {
	for in, want := range map[string]string{
		`{"id":"credential","value":"a\"b,c\nd\n"}`: "a\"b,c\nd",
		"\n \t" + `{"value":"  dummy "}`:            "dummy",
		`[{"value":"user"},{"value":"pass"}]`:       "user,pass",
	} {
		got, err := parseFields([]byte(in))
		if err != nil || got != want {
			t.Errorf("parseFields(%s) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, invalid := range []string{"", "s3cret", `{"value":s3cret}`, `[{"value":s3cret}]`} {
		if _, err := parseFields([]byte(invalid)); err == nil || strings.Contains(err.Error(), "s3") {
			t.Errorf("got error %v, want one that does not quote the output", err)
		}
	}
}
