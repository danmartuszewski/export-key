package shell

import "strings"

// ValidName reports whether name can be used as an environment variable name.
// Export output is eval'd, so anything else must not reach it.
func ValidName(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || i > 0 && '0' <= c && c <= '9' {
			continue
		}
		return false
	}
	return name != ""
}

var escapes = strings.NewReplacer(`'`, `'\''`, `\`, `'\\'`)

// Quote returns s as a literal shell word for zsh, bash and fish.
//
// Single quotes suppress all expansion. Quotes and backslashes are written
// outside of them, since fish treats backslashes in single quotes as escapes.
func Quote(s string) string {
	if strings.ContainsAny(s, `'\`) {
		s = escapes.Replace(s)
	}
	return "'" + s + "'"
}
