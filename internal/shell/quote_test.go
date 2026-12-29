package shell

import (
	"os/exec"
	"strings"
	"testing"
)

func TestQuoteRoundTrip(t *testing.T) {
	values := []string{
		"", "plain", "two words", "a$HOME", "$(echo pwned)", "`echo pwned`",
		`it's`, `"double"`, `back\slash`, `trailing\`, `\'`, "a!b*c?", "line1\nline2",
	}
	for _, sh := range []string{"bash", "zsh", "fish"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			t.Logf("%s not installed, skipping", sh)
			continue
		}
		for _, v := range values {
			out, err := exec.Command(path, "-c", "export EK_T="+Quote(v)+"\nprintf %s \"$EK_T\"").Output()
			if err != nil {
				t.Errorf("%s: %q: %v", sh, v, err)
			} else if string(out) != v {
				t.Errorf("%s: got %q, want %q", sh, out, v)
			}
		}
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"API_KEY": true, "_x1": true, "": false, "1A": false, "MY KEY": false, "A;rm": false, "A\n": false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func BenchmarkQuote(b *testing.B) {
	for _, input := range []string{"plain-value-123456", "quoted'with\\escapes"} {
		b.Run(input, func(b *testing.B) {
			for b.Loop() {
				Quote(input)
			}
		})
	}
}

func TestValidNameAcceptsOnlyASCIIIdentifiers(t *testing.T) {
	const initial = "_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const rest = initial + "0123456789"
	for i := range 256 {
		c := string([]byte{byte(i)})
		if ValidName(c+"Z") != strings.Contains(initial, c) || ValidName("A"+c) != strings.Contains(rest, c) {
			t.Errorf("unexpected identifier check for byte %#x", i)
		}
	}
}
