package shell

import (
	"regexp"
	"strings"
)

var validName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ValidName reports whether name can be used as an environment variable name.
// Export output is eval'd, so anything else must not reach it.
func ValidName(name string) bool {
	return validName.MatchString(name)
}

// Quote returns s as a literal shell word for zsh, bash and fish.
//
// Single quotes suppress all expansion. Quotes and backslashes are written
// outside of them, since fish treats backslashes in single quotes as escapes.
func Quote(s string) string {
	return "'" + strings.NewReplacer(`'`, `'\''`, `\`, `'\\'`).Replace(s) + "'"
}
